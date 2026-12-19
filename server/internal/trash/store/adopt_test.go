package store_test

import (
	"errors"
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// micro is an instant as the catalog keeps it (DESIGN 6.2).
func micro(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }

func (w *world) asset(aid id.ID) assetstore.Asset {
	w.t.Helper()
	return view(w, db.Read[assetstore.Asset](func(q db.Query) (assetstore.Asset, error) {
		return (assetstore.Assets{}).ByID(q, aid)
	}))
}

// The one adopted trashed row of a Repository: its entry, Asset and retention.
func (w *world) adoptedRow(repo id.ID) store.Listed {
	w.t.Helper()
	rows := view(w, listings.Trashed(owner.System(), repo, store.Cursor{}, 10))
	if len(rows) != 1 {
		w.t.Fatalf("one trashed row: %+v", rows)
	}
	return rows[0]
}

// Amendment 541: an adoption writes the record's deleted_at wherever it writes
// a time on a row it inserts (legacy: scan/lifecycle.go:229-295), and the
// record's mtime as taken_time (:247), whatever the transaction's instant.
func TestAdoptWritesDeletedAt(t *testing.T) {
	w := newWorld(t)
	// Off UTC and below the microsecond: the catalog keeps it in UTC, truncated.
	deleted := time.Date(2020, 1, 2, 4, 4, 5, 123456789, time.FixedZone("CET", 3600))
	want := micro(deleted)
	rec := record(1, "deleted.jpg", "adopt-times", deleted)
	if got := must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{rec}})); got.Adopted != 1 {
		t.Fatalf("adopt %+v", got)
	}
	row := w.adoptedRow(w.r1)
	if !row.Retention.TrashedAt.Equal(want) {
		t.Fatalf("trashed_at %v, want %v", row.Retention.TrashedAt, want)
	}
	if e := w.entry(row.Candidate.Entry); !e.UpdatedAt.Equal(want) {
		t.Fatalf("entry updated_at %v, want %v", e.UpdatedAt, want)
	}
	taken := time.Unix(0, rec.MtimeNS).UTC()
	a := w.asset(row.Candidate.Asset)
	if !a.UploadTime.Equal(want) || !a.UpdatedAt.Equal(want) || a.TakenTime == nil || !a.TakenTime.Equal(taken) {
		t.Fatalf("Asset upload_time %v updated_at %v taken_time %v; want %v, %v", a.UploadTime, a.UpdatedAt, a.TakenTime, want, taken)
	}
	at := want.UnixMicro()
	if n := w.count("content_objects", "content_id = ?1 AND created_at = ?2", a.ContentID.String(), at); n != 1 {
		t.Fatal("the content row's created_at is deleted_at")
	}
	if n := w.count("media_items", "primary_asset_id = ?1 AND created_at = ?2 AND updated_at = ?2", a.ID.String(), at); n != 1 {
		t.Fatal("the media item's times are deleted_at")
	}
	if n := w.count("media_item_assets", "asset_id = ?1 AND created_at = ?2", a.ID.String(), at); n != 1 {
		t.Fatal("the original component's created_at is deleted_at")
	}
}

// An adopted record of content the owner already has binds to that Asset,
// which keeps its own times (legacy: scan/lifecycle.go:238-240); only the rows
// the adoption inserts take deleted_at.
func TestAdoptKeepsExistingAssetTimes(t *testing.T) {
	w := newWorld(t)
	have := w.named(w.alice, w.r2, "d/kept.jpg", "adopt-kept")
	before := w.asset(have.Asset)
	w.tick(72 * time.Hour)
	deleted := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{record(1, "kept.jpg", "adopt-kept", deleted)}}))
	row := w.adoptedRow(w.r1)
	if row.Candidate.Asset != have.Asset {
		t.Fatalf("bound %v, want the existing Asset %v", row.Candidate.Asset, have.Asset)
	}
	after := w.asset(have.Asset)
	if !after.UploadTime.Equal(before.UploadTime) || !after.UpdatedAt.Equal(before.UpdatedAt) || !timesEqual(after.TakenTime, before.TakenTime) {
		t.Fatalf("existing Asset times moved: before %v/%v/%v after %v/%v/%v",
			before.UploadTime, before.UpdatedAt, before.TakenTime, after.UploadTime, after.UpdatedAt, after.TakenTime)
	}
	if w.count("content_objects", "content_id = ?1 AND created_at = ?2", have.Content.String(), deleted.UnixMicro()) != 0 {
		t.Fatal("an existing content row keeps its created_at")
	}
	if !row.Retention.TrashedAt.Equal(deleted) || !w.entry(row.Candidate.Entry).UpdatedAt.Equal(deleted) {
		t.Fatal("the inserted entry and its retention take deleted_at")
	}
}

// A record without deleted_at is refused, and nothing is adopted at the
// transaction's instant in its place.
func TestAdoptRefusesZeroDeletedAt(t *testing.T) {
	w := newWorld(t)
	if _, err := do(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{record(1, "z.jpg", "adopt-z", time.Time{})}})); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("zero deleted_at: %v", err)
	}
	if n := w.count("assets", "1 = 1"); n != 0 {
		t.Fatalf("%d Assets written", n)
	}
}

// A record whose trash id an entry already names is skipped before its
// deleted_at is looked at (repository-entry C4; legacy: scan/lifecycle.go:217-223):
// a zero deleted_at there neither fails the batch nor writes anything.
func TestAdoptSkipsKnownZeroDeletedAt(t *testing.T) {
	w := newWorld(t)
	rec := record(1, "k.jpg", "adopt-k", w.now.Add(-time.Hour))
	must(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{rec}}))
	assets, entries := w.count("assets", "1 = 1"), w.count("repository_entries", "1 = 1")
	rec.DeletedAt = time.Time{}
	got, err := do(w, ret.Adopt(owner.System(), store.AdoptIn{Repository: w.r1, Owner: w.alice, Records: []store.AdoptRecord{rec}}))
	if err != nil {
		t.Fatalf("a known trash id with zero deleted_at: %v", err)
	}
	if got.Adopted != 0 || len(got.Known) != 1 || got.Known[0] != rec.TrashID {
		t.Fatalf("adopt %+v", got)
	}
	if w.count("assets", "1 = 1") != assets || w.count("repository_entries", "1 = 1") != entries {
		t.Fatal("a skipped record writes nothing")
	}
}

func timesEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
