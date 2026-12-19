package store_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Amendment 541 (DESIGN "The times of an adopted record"; legacy
// server/internal/storage/scan/lifecycle.go:229-295): an adoption's bind (C4)
// writes Binding.Stamp, in UTC truncated to the microsecond, for every time of
// a row it inserts; a zero Stamp writes the transaction's instant; existing
// rows keep their own; no other bind takes a Stamp.

var (
	txNow     = time.Date(2026, 12, 17, 8, 0, 0, 0, time.UTC)
	laterNow  = time.Date(2026, 12, 18, 9, 30, 0, 0, time.UTC)
	deletedAt = time.Date(2020, 1, 2, 3, 4, 5, 123456789, time.FixedZone("plus5", 5*3600))
)

// stamped is every time column an adoption's bind may insert.
type stamped struct {
	contentCreated, uploadTime, assetUpdated, itemCreated, itemUpdated, componentCreated, entryUpdated time.Time
}

func (w *world) instant(query string, args ...any) time.Time {
	w.t.Helper()
	return read(w, func(q db.Query) (time.Time, error) {
		var v db.Time
		if err := q.Row(query, args...).Scan(&v); err != nil {
			return time.Time{}, err
		}
		if !v.Valid {
			return time.Time{}, errors.New("NULL time")
		}
		return v.Time, nil
	})
}

func (w *world) stamped(content, aid, entry id.ID) stamped {
	w.t.Helper()
	return stamped{
		contentCreated:   w.instant(`SELECT created_at FROM content_objects WHERE content_id = ?1`, content.String()),
		uploadTime:       w.instant(`SELECT upload_time FROM assets WHERE asset_id = ?1`, aid.String()),
		assetUpdated:     w.instant(`SELECT updated_at FROM assets WHERE asset_id = ?1`, aid.String()),
		itemCreated:      w.instant(`SELECT m.created_at FROM media_items m JOIN media_item_assets c ON c.media_item_id = m.media_item_id WHERE c.asset_id = ?1`, aid.String()),
		itemUpdated:      w.instant(`SELECT m.updated_at FROM media_items m JOIN media_item_assets c ON c.media_item_id = m.media_item_id WHERE c.asset_id = ?1`, aid.String()),
		componentCreated: w.instant(`SELECT created_at FROM media_item_assets WHERE asset_id = ?1`, aid.String()),
		entryUpdated:     w.instant(`SELECT updated_at FROM repository_entries WHERE entry_id = ?1`, entry.String()),
	}
}

func every(t time.Time) stamped { return stamped{t, t, t, t, t, t, t} }

// adopt binds a trashed entry at path to the content of seed for user, with
// the stamp given (event C4, as Retention.Adopt does).
func (w *world) adopt(user owner.UserID, path, seed string, stamp time.Time) (store.Bound, error) {
	w.t.Helper()
	var out store.Bound
	err := w.write(func(tx db.Tx) error {
		var err error
		out, err = store.Bind(tx, store.Binding{
			Owner: user, Content: store.Content{FullHash: assetstoretest.Hash(seed), Size: 1000}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: path, TakenTime: time.Unix(0, 1_600_000_000_000_000_000), Stamp: stamp,
			New: &store.NewEntry{Event: asset.EntryOnC4AdoptInsert, Repository: w.r1, Path: path, PathKey: path, Kind: asset.File,
				Stat: stat(1000, 5), State: asset.EntryTrashed, TrashID: tx.NewID()},
		})
		return err
	})
	return out, err
}

func TestAdoptStampWritesEveryInsertedTime(t *testing.T) {
	w := newWorld(t)
	w.d.SetNow(txNow)
	out, err := w.adopt(w.alice, "deleted.jpg", "deleted", deletedAt)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if !out.Created || out.MediaItem.IsZero() {
		t.Fatalf("bound = %+v, want a new Asset and media item", out)
	}
	want := every(deletedAt.UTC().Truncate(time.Microsecond))
	if got := w.stamped(out.Content, out.Asset, out.Entry); got != want {
		t.Errorf("times = %+v, want %+v", got, want)
	}
	if got := w.asset(out.Asset).TakenTime; !got.Equal(time.Unix(0, 1_600_000_000_000_000_000)) {
		t.Errorf("taken_time = %v, want the record's mtime", got)
	}
}

func TestAdoptZeroStampWritesTransactionInstant(t *testing.T) {
	w := newWorld(t)
	w.d.SetNow(txNow)
	out, err := w.adopt(w.alice, "deleted.jpg", "deleted", time.Time{})
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if got, want := w.stamped(out.Content, out.Asset, out.Entry), every(txNow); got != want {
		t.Errorf("times = %+v, want %+v", got, want)
	}
}

// The owner's existing Asset, its media item and an existing content row keep
// their times; only the inserted entry records the stamp. Another owner's
// adoption of the same content makes a new Asset at the stamp over the
// existing content row.
func TestAdoptStampKeepsExistingRows(t *testing.T) {
	w := newWorld(t)
	w.d.SetNow(txNow)
	have := w.photo(w.alice, w.r1, "a.jpg")
	w.d.SetNow(laterNow)

	out, err := w.adopt(w.alice, "trashed-a.jpg", "a.jpg", deletedAt)
	if err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if out.Created || out.Asset != have.Asset || !out.MediaItem.IsZero() {
		t.Fatalf("bound = %+v, want the owner's existing Asset %s", out, have.Asset)
	}
	want := every(txNow)
	want.entryUpdated = deletedAt.UTC().Truncate(time.Microsecond)
	if got := w.stamped(out.Content, out.Asset, out.Entry); got != want {
		t.Errorf("existing Asset times = %+v, want %+v", got, want)
	}

	other, err := w.adopt(w.bob, "trashed-b.jpg", "a.jpg", deletedAt)
	if err != nil {
		t.Fatalf("adopt by another owner: %v", err)
	}
	if !other.Created || other.Content != have.Content {
		t.Fatalf("bound = %+v, want a new Asset of content %s", other, have.Content)
	}
	want = every(deletedAt.UTC().Truncate(time.Microsecond))
	want.contentCreated = txNow
	if got := w.stamped(other.Content, other.Asset, other.Entry); got != want {
		t.Errorf("new Asset over existing content times = %+v, want %+v", got, want)
	}
}

// A Stamp on any bind but C4 is refused before a statement: B1 (the hash
// pass), B4 (a known-content insert) and C1 (the trash commit's fallback row).
func TestStampOutsideAdoptIsInvalid(t *testing.T) {
	w := newWorld(t)
	pending := entryRow(t, w, "p.jpg")
	tables := []string{"assets", "content_objects", "repository_entries", "media_items", "media_item_assets"}
	counts := func() []int64 {
		var out []int64
		for _, table := range tables {
			out = append(out, w.count(`SELECT count(*) FROM `+table))
		}
		return out
	}
	before := counts()
	base := store.Binding{
		Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash("s"), Size: 1000}, Type: asset.Photo,
		MimeType: "image/jpeg", OriginalFilename: "p.jpg", Stamp: deletedAt,
	}
	cases := map[string]func(b *store.Binding, trash id.ID){
		"B1": func(b *store.Binding, _ id.ID) {
			b.Existing = &store.ExistingEntry{ID: pending.ID, Revision: pending.Revision, Stat: pending.Stat}
		},
		"B4": func(b *store.Binding, _ id.ID) {
			b.New = &store.NewEntry{Event: asset.EntryOnB4KnownContentBind, Repository: w.r1, Path: "k.jpg", PathKey: "k.jpg",
				Kind: asset.File, Stat: stat(1000, 5), State: asset.EntryPresent}
		},
		"C1": func(b *store.Binding, trash id.ID) {
			b.New = &store.NewEntry{Event: asset.EntryOnC1TrashCommit, Repository: w.r1, Path: "c.jpg", PathKey: "c.jpg",
				Kind: asset.File, Stat: stat(1000, 5), State: asset.EntryTrashed, TrashID: trash}
		},
	}
	for name, set := range cases {
		err := w.write(func(tx db.Tx) error {
			b := base
			set(&b, tx.NewID())
			_, err := store.Bind(tx, b)
			return err
		})
		if !errors.Is(err, store.ErrInvalid) {
			t.Errorf("%s with a stamp: err = %v, want ErrInvalid", name, err)
		}
	}
	if after := counts(); !slices.Equal(before, after) {
		t.Errorf("rows %v -> %v: a refused bind wrote", before, after)
	}
	if got := w.entry(pending.ID); got.State != asset.EntryPendingHash || got.Revision != pending.Revision {
		t.Errorf("pending entry = %+v, want it untouched", got)
	}
}
