package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

var (
	entries = store.Entries{}
	assets  = store.Assets{}
	items   = store.MediaItems{}
)

// A new file is inserted pending_hash, bound by a hash pass to a new Asset
// with its media item, and the Asset is active (B1, L5).
func TestBindCreatesAssetAndMediaItem(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	a := w.asset(in.Asset)
	if a.Lifecycle != asset.LifecycleActive || a.Owner != w.alice || a.Type != asset.Photo || a.Status != asset.DefaultStatus {
		t.Errorf("asset = %+v", a)
	}
	e := w.entry(in.Entry)
	if e.State != asset.EntryPresent || e.AssetID != in.Asset || e.ContentID != in.Content || e.Revision != 2 {
		t.Errorf("entry = %+v", e)
	}
	m := read(w, func(q db.Query) (store.MediaItem, error) {
		m, ok, err := items.ForAsset(q, in.Asset)
		if !ok && err == nil {
			t.Error("no media item")
		}
		return m, err
	})
	if m.Primary != in.Asset || m.Kind != asset.KindPhoto || m.Owner != w.alice || m.Repository != w.r1 || m.ID != in.MediaItem {
		t.Errorf("media item = %+v", m)
	}
}

// Invariant (INV-10, UNIQUE (owner_id, content_id)): one owner and one content
// have one Asset, however many files hold the bytes; another owner has its own.
func TestOneAssetPerOwnerAndContent(t *testing.T) {
	w := newWorld(t)
	a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "same"})
	b := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "copy.jpg", Seed: "same"})
	c := w.insert(assetstoretest.Fixture{Owner: w.bob, Repository: w.r1, Name: "bobs.jpg", Seed: "same"})
	if a.Asset != b.Asset || a.Entry == b.Entry {
		t.Errorf("a copy shares the Asset: %v %v", a, b)
	}
	if c.Asset == a.Asset || c.Content != a.Content {
		t.Errorf("another owner has its own Asset of the same content: %v %v", c, a)
	}
	if n := w.count("SELECT COUNT(*) FROM content_objects"); n != 1 {
		t.Errorf("content objects = %d", n)
	}
	if n := w.count("SELECT COUNT(*) FROM media_items WHERE owner_id = ?1", int64(w.alice)); n != 1 {
		t.Errorf("a copy makes no second media item: %d", n)
	}
}

// Lifecycle follows the entries in the writing transaction (INV-15, L1 to L3):
// sole copy vanishes -> missing, returns unchanged -> active, trashed ->
// trashed, restored -> active.
func TestLifecycleFollowsEntries(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	w.must(func(tx db.Tx) error {
		v, err := vanish(tx, in.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		if v.Deleted {
			t.Error("a sole copy is kept as missing, never deleted")
		}
		return err
	})
	if got := w.lifecycle(in.Asset); got != asset.LifecycleMissing {
		t.Fatalf("after vanish: %s", got)
	}
	e := w.entry(in.Entry)
	if e.State != asset.EntryMissing || e.MissingSince == nil || e.Stat.Cleared() {
		t.Errorf("a present row keeps its tuple when it goes missing: %+v", e)
	}

	// A4a: the file returned with its tuple: present again, no hash.
	w.must(func(tx db.Tx) error {
		_, err := entries.Observe(tx, in.Entry, e.Revision, asset.EntryOnA4aFileReturnedUnchanged, store.Observation{Stat: e.Stat})
		return err
	})
	if got := w.lifecycle(in.Asset); got != asset.LifecycleActive {
		t.Fatalf("after return: %s", got)
	}

	var outcome store.TrashOutcome
	w.must(func(tx db.Tx) error {
		var err error
		outcome, err = assetstoretest.Trash(tx, in)
		return err
	})
	if outcome != store.Trashed || w.lifecycle(in.Asset) != asset.LifecycleTrashed {
		t.Fatalf("trash: %v %s", outcome, w.lifecycle(in.Asset))
	}
	tr := w.entry(in.Entry)
	if tr.State != asset.EntryTrashed || tr.TrashID.IsZero() {
		t.Errorf("trashed entry = %+v", tr)
	}
	// The primary of the media item stays: no component is active.
	m := read(w, func(q db.Query) (store.MediaItem, error) { return items.ByID(q, in.MediaItem) })
	if m.Primary != in.Asset {
		t.Errorf("primary after trash = %v", m.Primary)
	}

	w.must(func(tx db.Tx) error {
		e, err := entries.Restore(tx, store.RestoreCommit{Entry: in.Entry, Path: "a.jpg", PathKey: "a.jpg", Stat: stat(1234, 5)})
		if err == nil && e.State != asset.EntryPendingHash {
			t.Errorf("a restore with another tuple is pending_hash, got %s", e.State)
		}
		return err
	})
	if got := w.lifecycle(in.Asset); got != asset.LifecycleActive {
		t.Errorf("after restore: %s", got)
	}
}

// A restore whose file has the tuple the row was trashed with is present at once.
func TestRestoreWithSameTupleIsPresent(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	before := w.entry(in.Entry)
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
	w.must(func(tx db.Tx) error {
		e, err := entries.Restore(tx, store.RestoreCommit{Entry: in.Entry, Path: "b.jpg", PathKey: "b.jpg", Stat: asset.Stat{Size: before.Stat.Size, MtimeNS: before.Stat.MtimeNS, CheckedNS: 99}})
		if err == nil && (e.State != asset.EntryPresent || !e.TrashID.IsZero() || e.Path != "b.jpg") {
			t.Errorf("restored = %+v", e)
		}
		return err
	})
}

// Trash commit: matched by entry, Asset and content; a second commit of the
// same move records nothing; a row that matches nothing asks the caller to
// insert one.
func TestTrashOutcomes(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	tid := id.Nth(777)
	commit := store.TrashCommit{Entry: in.Entry, Asset: in.Asset, Content: in.Content, TrashID: tid}
	run := func(c store.TrashCommit) store.TrashOutcome {
		var out store.TrashOutcome
		w.must(func(tx db.Tx) error {
			var err error
			out, err = entries.Trash(tx, c)
			return err
		})
		return out
	}
	if got := run(commit); got != store.Trashed {
		t.Fatalf("first = %v", got)
	}
	if got := run(commit); got != store.Recorded {
		t.Errorf("a move committed twice = %v, want recorded", got)
	}
	other := w.photo(w.alice, w.r1, "b.jpg")
	if got := run(store.TrashCommit{Entry: other.Entry, Asset: other.Asset, Content: id.Nth(5), TrashID: id.Nth(778)}); got != store.NeedsRow {
		t.Errorf("another content = %v, want needs-row", got)
	}
	if w.entry(other.Entry).State != asset.EntryPresent {
		t.Error("an unmatched commit changed the row")
	}
}

// A walk that proves a file absent deletes an entry whose Asset has another
// present copy, and never deletes an Asset's last entry (INV-33).
func TestVanishDropsACopyButKeepsTheSoleEntry(t *testing.T) {
	w := newWorld(t)
	a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "s"})
	b := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "b.jpg", Seed: "s"})
	w.must(func(tx db.Tx) error {
		v, err := vanish(tx, a.Entry, 0, asset.EntryOnA7VanishedDropped)
		if !v.Deleted {
			t.Error("a copy with another present entry is dropped")
		}
		return err
	})
	if got := w.lifecycle(a.Asset); got != asset.LifecycleActive {
		t.Errorf("lifecycle = %s", got)
	}
	// Asked for A6 on the last copy, the entry stays as missing.
	w.must(func(tx db.Tx) error {
		v, err := vanish(tx, b.Entry, 0, asset.EntryOnA7VanishedDropped)
		if v.Deleted {
			t.Error("the last entry of an Asset was deleted")
		}
		return err
	})
	if w.lifecycle(b.Asset) != asset.LifecycleMissing {
		t.Error("the Asset is not missing")
	}
}

// A row that was never hashed under its last tuple keeps no tuple when it
// goes missing (amendment 017), so a file that returns takes A4b.
func TestVanishClearsTheTupleOfUnhashedRows(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	e := w.entry(in.Entry)
	w.must(func(tx db.Tx) error {
		_, err := entries.Observe(tx, in.Entry, e.Revision, asset.EntryOnA2TupleChanged, store.Observation{Stat: stat(5, 5)})
		return err
	})
	e = w.entry(in.Entry)
	if e.State != asset.EntryPendingHash || e.AssetID != in.Asset {
		t.Fatalf("A2: %+v", e)
	}
	w.must(func(tx db.Tx) error {
		_, err := vanish(tx, in.Entry, e.Revision, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	e = w.entry(in.Entry)
	if e.State != asset.EntryMissing || !e.Stat.Cleared() {
		t.Errorf("entry = %+v", e)
	}
	if w.lifecycle(in.Asset) != asset.LifecycleMissing {
		t.Error("lifecycle")
	}
}

// Every write of an entry is a compare-and-swap on its revision.
func TestStaleRevisionWritesNothing(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	rev := w.entry(in.Entry).Revision
	run := func(f func(tx db.Tx) error) error { return w.write(f) }
	if err := run(func(tx db.Tx) error {
		_, err := entries.Observe(tx, in.Entry, rev+5, asset.EntryOnA3Unchanged, store.Observation{Stat: stat(1, 1)})
		return err
	}); !errors.Is(err, store.ErrStale) {
		t.Errorf("observe: %v", err)
	}
	if err := run(func(tx db.Tx) error {
		_, err := vanish(tx, in.Entry, rev+5, asset.EntryOnA7VanishedDropped)
		return err
	}); !errors.Is(err, store.ErrStale) {
		t.Errorf("vanish: %v", err)
	}
	if err := run(func(tx db.Tx) error { return entries.Rekey(tx, in.Entry, rev+5, "x", "") }); !errors.Is(err, store.ErrStale) {
		t.Errorf("rekey: %v", err)
	}
	if err := run(func(tx db.Tx) error { return entries.Unsupported(tx, in.Entry, rev, stat(1, 1)) }); !errors.Is(err, asset.ErrRefused) {
		t.Errorf("unsupported on a present row (B2 needs pending_hash): %v", err)
	}
	if got := w.entry(in.Entry); got.Revision != rev || got.State != asset.EntryPresent {
		t.Errorf("a refused or stale write changed the row: %+v", got)
	}
}

// One live entry per path: a second file at a taken path key is refused.
func TestOneLiveEntryPerPath(t *testing.T) {
	w := newWorld(t)
	w.photo(w.alice, w.r1, "a.jpg")
	err := w.write(func(tx db.Tx) error {
		_, err := entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "a.jpg", PathKey: "a.jpg",
			Kind: asset.File, Stat: stat(1, 1), State: asset.EntryPendingHash})
		return err
	})
	if !refusedByFence(err) {
		t.Errorf("insert at a live path: %v", err)
	}
	// A directory is born present, a file pending_hash: the other is invalid.
	if err := w.write(func(tx db.Tx) error {
		_, err := entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "d", PathKey: "d",
			Kind: asset.Directory, Stat: stat(0, 1), State: asset.EntryPendingHash})
		return err
	}); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("a pending directory: %v", err)
	}
	if err := w.write(func(tx db.Tx) error {
		_, err := entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "d", PathKey: "d",
			Kind: asset.Directory, Stat: stat(0, 1), State: asset.EntryPresent})
		return err
	}); err != nil {
		t.Errorf("a directory: %v", err)
	}
}

// The three cases of INV-39 through Bind. An entry whose file was edited in
// place is hashed to new content:
//  1. no other Asset has the content and the entry is the Asset's only entry:
//     the Asset keeps its id and takes the content (repoint);
//  2. the Asset has another entry: a new Asset, which inherits through CopyFrom;
//  3. the owner already has an Asset of that content: the entry binds to it and
//     the old Asset keeps its metadata as a missing entry.
func TestRebindCases(t *testing.T) {
	edit := func(w *world, in assetstoretest.Inserted, rev int64) {
		w.must(func(tx db.Tx) error {
			_, err := entries.Observe(tx, in.Entry, rev, asset.EntryOnA2TupleChanged, store.Observation{Stat: stat(77, 77)})
			return err
		})
	}
	bind := func(w *world, in assetstoretest.Inserted, seed string, size int64) store.Bound {
		e := w.entry(in.Entry)
		var out store.Bound
		w.must(func(tx db.Tx) error {
			var err error
			out, err = store.Bind(tx, store.Binding{
				Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash(seed), Size: size}, Type: asset.Photo,
				MimeType: "image/jpeg", OriginalFilename: "a.jpg",
				Existing: &store.ExistingEntry{ID: in.Entry, Revision: e.Revision, Stat: stat(77, 77)},
			})
			return err
		})
		return out
	}
	t.Run("repoint", func(t *testing.T) {
		w := newWorld(t)
		in := w.photo(w.alice, w.r1, "a.jpg")
		w.must(func(tx db.Tx) error {
			return store.Assets{}.SetColors(tx, in.Asset, asset.Colors{Average: "#102030", Top: "#405060", Bottom: "#708090"})
		})
		edit(w, in, 0)
		out := bind(w, in, "edited", 77)
		if out.Rebind != asset.Repoint || out.Asset != in.Asset || out.Created || out.Content == in.Content {
			t.Errorf("bound = %+v", out)
		}
		if a := w.asset(in.Asset); a.ContentID != out.Content || a.Colors != nil {
			t.Errorf("the Asset keeps its id, takes the content and drops the old one's colours: %+v", a)
		}
	})
	t.Run("new asset when a copy exists", func(t *testing.T) {
		w := newWorld(t)
		in := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "orig"})
		w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "copy.jpg", Seed: "orig"})
		edit(w, in, 0)
		out := bind(w, in, "edited", 77)
		if out.Rebind != asset.NewAsset || !out.Created || out.Asset == in.Asset || out.CopyFrom != in.Asset {
			t.Errorf("bound = %+v", out)
		}
		if got := w.lifecycle(in.Asset); got != asset.LifecycleActive {
			t.Errorf("the old Asset keeps its other copy: %s", got)
		}
		if m := read(w, func(q db.Query) (store.MediaItem, error) { return items.ByID(q, out.MediaItem) }); m.Primary != out.Asset {
			t.Errorf("the new Asset has its own media item: %+v", m)
		}
	})
	t.Run("existing asset", func(t *testing.T) {
		w := newWorld(t)
		a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "one"})
		b := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "b.jpg", Seed: "two"})
		edit(w, a, 0)
		out := bind(w, a, "two", 1000)
		if out.Rebind != asset.UseExisting || out.Asset != b.Asset || out.Created {
			t.Errorf("bound = %+v", out)
		}
		if w.lifecycle(a.Asset) != asset.LifecycleMissing {
			t.Errorf("the old Asset keeps its metadata as a missing entry: %s", w.lifecycle(a.Asset))
		}
		if n := w.count("SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1 AND state = 'missing'", a.Asset.String()); n != 1 {
			t.Errorf("missing entries of the old Asset = %d", n)
		}
		if w.lifecycle(b.Asset) != asset.LifecycleActive {
			t.Error("the existing Asset is active")
		}
	})
}

// B5: a bind that gives an Asset a present entry deletes its missing ones.
func TestBindSupersedesMissingEntries(t *testing.T) {
	w := newWorld(t)
	a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "s"})
	w.must(func(tx db.Tx) error {
		_, err := vanish(tx, a.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	if w.lifecycle(a.Asset) != asset.LifecycleMissing {
		t.Fatal("setup")
	}
	b := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "moved.jpg", Seed: "s"})
	if b.Asset != a.Asset {
		t.Fatalf("a moved file keeps its Asset: %v %v", a, b)
	}
	if w.lifecycle(a.Asset) != asset.LifecycleActive {
		t.Error("active again")
	}
	if n := w.count("SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1 AND state = 'missing'", a.Asset.String()); n != 0 {
		t.Errorf("missing entries left = %d", n)
	}
}

// The trash commit's fallback row, an adoption: a trashed entry bound by
// content through Bind makes a trashed Asset, with the media item the Trash
// view shows it by (legacy storage/scan/lifecycle.go:255-272, amendment 018).
func TestBindTrashedRow(t *testing.T) {
	w := newWorld(t)
	var out store.Bound
	w.must(func(tx db.Tx) error {
		var err error
		out, err = store.Bind(tx, store.Binding{
			Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash("adopted"), Size: 5}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: "x.jpg",
			New: &store.NewEntry{Event: asset.EntryOnC4AdoptInsert, Repository: w.r1, Path: "x.jpg", PathKey: "x.jpg", Kind: asset.File,
				Stat: stat(5, 5), State: asset.EntryTrashed, TrashID: id.Nth(900)},
		})
		return err
	})
	if !out.Created || out.MediaItem.IsZero() || w.lifecycle(out.Asset) != asset.LifecycleTrashed {
		t.Errorf("bound = %+v lifecycle %s", out, w.lifecycle(out.Asset))
	}
	m := read(w, func(q db.Query) (store.MediaItem, error) {
		m, ok, err := items.ForAsset(q, out.Asset)
		if !ok && err == nil {
			t.Error("a trashed new Asset has no media item")
		}
		return m, err
	})
	if m.ID != out.MediaItem || m.Primary != out.Asset || m.Kind != asset.KindPhoto || m.Owner != w.alice || m.Repository != w.r1 {
		t.Errorf("media item = %+v", m)
	}
	// A bound insert names an allowed event and state.
	err := w.write(func(tx db.Tx) error {
		_, err := store.Bind(tx, store.Binding{
			Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash("x"), Size: 5}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: "x.jpg",
			New: &store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "y.jpg", PathKey: "y.jpg", Kind: asset.File, State: asset.EntryPresent},
		})
		return err
	})
	if !errors.Is(err, store.ErrInvalid) {
		t.Errorf("A1 does not bind: %v", err)
	}
}

// Bind is a compare-and-swap on the entry.
func TestBindStale(t *testing.T) {
	w := newWorld(t)
	e := entryRow(t, w, "a.jpg")
	err := w.write(func(tx db.Tx) error {
		_, err := store.Bind(tx, store.Binding{Owner: w.alice, Content: store.Content{FullHash: assetstoretest.Hash("a"), Size: 1}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: "a.jpg", Existing: &store.ExistingEntry{ID: e.ID, Revision: e.Revision + 1, Stat: stat(1, 1)}})
		return err
	})
	if !errors.Is(err, store.ErrStale) {
		t.Errorf("stale revision: %v", err)
	}
	if n := w.count("SELECT COUNT(*) FROM assets"); n != 0 {
		t.Errorf("a stale bind left %d Assets", n)
	}
}

func entryRow(t *testing.T, w *world, name string) store.Entry {
	t.Helper()
	var e store.Entry
	w.must(func(tx db.Tx) error {
		var err error
		e, err = entries.Insert(tx, store.NewEntry{Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: name, PathKey: name,
			Kind: asset.File, Stat: stat(1, 1), State: asset.EntryPendingHash})
		return err
	})
	return e
}

func TestUnsupportedRekeyAndRelocate(t *testing.T) {
	w := newWorld(t)
	e := entryRow(t, w, "x.bin")
	w.must(func(tx db.Tx) error { return entries.Unsupported(tx, e.ID, e.Revision, stat(9, 9)) })
	if got := w.entry(e.ID); got.State != asset.EntryUnsupported || got.Stat.Size != 9 || got.Revision != e.Revision+1 {
		t.Errorf("unsupported = %+v", got)
	}
	cur := w.entry(e.ID)
	w.must(func(tx db.Tx) error { return entries.Rekey(tx, e.ID, cur.Revision, "X.BIN", "") })
	if got := w.entry(e.ID); got.PathKey != "X.BIN" || got.Path != "x.bin" {
		t.Errorf("rekey = %+v", got)
	}
	ct, fid := int64(5), "f1"
	w.must(func(tx db.Tx) error {
		_, err := entries.Observe(tx, e.ID, 0, asset.EntryOnA2TupleChanged, store.Observation{Stat: asset.Stat{Size: 1, MtimeNS: 2, CtimeNS: &ct, FileID: &fid, CheckedNS: 3}})
		return err
	})
	var n int64
	w.must(func(tx db.Tx) error {
		var err error
		n, err = entries.ForgetFileIdentity(tx, w.r1)
		return err
	})
	if got := w.entry(e.ID); n != 1 || got.Stat.CtimeNS != nil || got.Stat.FileID != nil {
		t.Errorf("forget = %d %+v", n, got.Stat)
	}
}

// bindAt binds a new entry of the content a fixture seed makes, through Bind.
func (w *world) bindAt(user owner.UserID, repo id.ID, path, seed string, ev asset.EntryEvent, state asset.EntryState) store.Bound {
	w.t.Helper()
	var out store.Bound
	w.must(func(tx db.Tx) error {
		n := store.NewEntry{Event: ev, Repository: repo, Path: path, PathKey: path, Kind: asset.File, Stat: stat(1000, 5), State: state}
		if state == asset.EntryTrashed {
			n.TrashID = tx.NewID()
		}
		var err error
		out, err = store.Bind(tx, store.Binding{
			Owner: user, Content: store.Content{FullHash: assetstoretest.Hash(seed), Size: 1000}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: path, New: &n,
		})
		return err
	})
	return out
}

// C7 (amendment 014): the row at the restore path that is bound to no Asset
// goes, whether the walk left it pending_hash, present or unsupported; a bound
// row is C3's.
func TestSupersedeUnboundRows(t *testing.T) {
	w := newWorld(t)
	pending := entryRow(t, w, "u.jpg")
	var gone bool
	w.must(func(tx db.Tx) error {
		var err error
		gone, err = entries.SupersedeUnbound(tx, w.r1, "u.jpg")
		return err
	})
	if !gone {
		t.Error("an unbound live row is superseded")
	}
	if err := w.write(func(tx db.Tx) error { _, err := entries.Get(tx, pending.ID); return err }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("row still there: %v", err)
	}

	unsup := entryRow(t, w, "x.bin")
	w.must(func(tx db.Tx) error { return entries.Unsupported(tx, unsup.ID, unsup.Revision, stat(9, 9)) })
	w.must(func(tx db.Tx) error {
		var err error
		gone, err = entries.SupersedeUnbound(tx, w.r1, "x.bin")
		return err
	})
	if !gone {
		t.Error("an unbound unsupported row is superseded (unsupported x C7)")
	}
	if err := w.write(func(tx db.Tx) error { _, err := entries.Get(tx, unsup.ID); return err }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("unsupported row still there: %v", err)
	}

	bound := w.photo(w.alice, w.r1, "b.jpg")
	w.must(func(tx db.Tx) error {
		var err error
		gone, err = entries.SupersedeUnbound(tx, w.r1, "b.jpg")
		return err
	})
	if gone || w.entry(bound.Entry).State != asset.EntryPresent {
		t.Error("a bound row is C3's, not C7's")
	}
}

// C5 (repository-entry): an adoption's trashed row supersedes the Asset's
// missing row at the path, and only while the Asset keeps an entry (INV-33).
func TestSupersedeMissingKeepsAnEntry(t *testing.T) {
	w := newWorld(t)
	vanish := func(in assetstoretest.Inserted) {
		w.must(func(tx db.Tx) error {
			_, err := vanish(tx, in.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
			return err
		})
	}
	supersede := func(aid id.ID, key string) int64 {
		var n int64
		w.must(func(tx db.Tx) error {
			var err error
			n, err = entries.SupersedeMissing(tx, aid, w.r1, key)
			return err
		})
		return n
	}

	// The missing row is the Asset's only entry: it stays.
	only := w.photo(w.alice, w.r1, "only.jpg")
	vanish(only)
	if n := supersede(only.Asset, "only.jpg"); n != 0 {
		t.Errorf("superseded %d: the Asset's last entry went", n)
	}
	if w.entry(only.Entry).State != asset.EntryMissing {
		t.Error("the missing row stays when it is the Asset's last entry")
	}

	// An adoption left a trashed row of the Asset beside it: the missing row goes.
	m := w.photo(w.alice, w.r1, "m.jpg")
	vanish(m)
	adopted := w.bindAt(w.alice, w.r1, "m.jpg", "m.jpg", asset.EntryOnC4AdoptInsert, asset.EntryTrashed)
	if adopted.Asset != m.Asset {
		t.Fatalf("the adoption is of the same Asset: %v %v", adopted.Asset, m.Asset)
	}
	if n := supersede(m.Asset, "m.jpg"); n != 1 {
		t.Errorf("superseded = %d", n)
	}
	if n := w.count("SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1", m.Asset.String()); n != 1 {
		t.Errorf("the Asset has %d entries, want the adopted trashed row", n)
	}
	if w.lifecycle(m.Asset) != asset.LifecycleTrashed {
		t.Errorf("lifecycle = %s", w.lifecycle(m.Asset))
	}
}

// C3 (repository-entry): the trashed row of a restore goes only when the live
// row at the restore path is bound to this Asset; else it stays so the Asset
// keeps an entry (INV-33; DESIGN U10).
func TestDropRestoredNeedsTheAssetsOwnLiveRow(t *testing.T) {
	w := newWorld(t)
	drop := func(in assetstoretest.Inserted, key string) bool {
		var dropped bool
		w.must(func(tx db.Tx) error {
			var err error
			dropped, err = entries.DropRestored(tx, in.Entry, key)
			return err
		})
		return dropped
	}
	trash := func(in assetstoretest.Inserted) {
		w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
	}

	// No live row at the path: the trashed row stays.
	none := w.photo(w.alice, w.r1, "none.jpg")
	trash(none)
	if drop(none, "none.jpg") || w.entry(none.Entry).State != asset.EntryTrashed {
		t.Error("with no live row at the path the trashed row stays")
	}

	// The live row there is another Asset's: it stays.
	other := w.photo(w.alice, w.r1, "other.jpg")
	trash(other)
	w.bindAt(w.bob, w.r1, "other.jpg", "bobs", asset.EntryOnB4KnownContentBind, asset.EntryPresent)
	if drop(other, "other.jpg") || w.entry(other.Entry).State != asset.EntryTrashed {
		t.Error("a live row of another Asset leaves the trashed row")
	}

	// The live row is this Asset's: the trashed row is redundant.
	same := w.photo(w.alice, w.r1, "same.jpg")
	trash(same)
	live := w.bindAt(w.alice, w.r1, "same.jpg", "same.jpg", asset.EntryOnB4KnownContentBind, asset.EntryPresent)
	if live.Asset != same.Asset {
		t.Fatalf("the live row is the same Asset's: %v %v", live.Asset, same.Asset)
	}
	if !drop(same, "same.jpg") {
		t.Error("the trashed row goes when the live row is the Asset's")
	}
	if err := w.write(func(tx db.Tx) error { _, err := entries.Get(tx, same.Entry); return err }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("trashed row still there: %v", err)
	}
	if w.lifecycle(same.Asset) != asset.LifecycleActive {
		t.Errorf("lifecycle = %s", w.lifecycle(same.Asset))
	}

	// A present row is not C3's.
	present := w.photo(w.alice, w.r1, "present.jpg")
	if err := w.write(func(tx db.Tx) error { _, err := entries.DropRestored(tx, present.Entry, "present.jpg"); return err }); !errors.Is(err, asset.ErrRefused) {
		t.Errorf("C3 on a present row: %v", err)
	}
}

// `missing x A8` (repository-entry; legacy storage/scan/walk.go:527): a kind
// change at a missing row's path leaves the row as it is, with no write.
func TestKindChangeLeavesAMissingRow(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, w.r1, "a.jpg")
	w.must(func(tx db.Tx) error {
		_, err := vanish(tx, in.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	before := w.entry(in.Entry)
	var v store.Vanished
	w.must(func(tx db.Tx) error {
		var err error
		v, err = vanish(tx, in.Entry, before.Revision, asset.EntryOnA8KindChanged)
		return err
	})
	after := w.entry(in.Entry)
	if v.Deleted || after.State != asset.EntryMissing || after.Revision != before.Revision ||
		after.MissingSince == nil || before.MissingSince == nil || !after.MissingSince.Equal(*before.MissingSince) {
		t.Errorf("a missing row is not matched by A8: before %+v after %+v", before, after)
	}
}

// A restore makes the media item an Asset lacks (legacy storage/scan/lifecycle.go:144-152,
// assets/activation.go:48-69).
func TestRestoreCreatesAMissingMediaItem(t *testing.T) {
	w := newWorld(t)
	adopted := w.bindAt(w.alice, w.r1, "x.jpg", "x", asset.EntryOnC4AdoptInsert, asset.EntryTrashed)
	w.must(func(tx db.Tx) error {
		_, err := tx.Exec("DELETE FROM media_items WHERE primary_asset_id = ?1", adopted.Asset.String())
		return err
	})
	if read(w, func(q db.Query) (bool, error) { _, ok, err := items.ForAsset(q, adopted.Asset); return ok, err }) {
		t.Fatal("setup: the media item is gone")
	}
	w.must(func(tx db.Tx) error {
		_, err := entries.Restore(tx, store.RestoreCommit{Entry: adopted.Entry, Path: "x.jpg", PathKey: "x.jpg", Stat: stat(1000, 5)})
		return err
	})
	m := read(w, func(q db.Query) (store.MediaItem, error) {
		m, ok, err := items.ForAsset(q, adopted.Asset)
		if !ok && err == nil {
			t.Error("restore left the Asset with no media item")
		}
		return m, err
	})
	if m.Primary != adopted.Asset || w.lifecycle(adopted.Asset) != asset.LifecycleActive {
		t.Errorf("media item = %+v", m)
	}
}

// CountActiveInRepository counts present file entries only (legacy
// catalog/repo/queries/assets_00.sql:122-132, active_asset_occurrences).
func TestCountActiveInRepositoryCountsPresentFiles(t *testing.T) {
	w := newWorld(t)
	count := func() int64 {
		return read(w, func(q db.Query) (int64, error) { return assets.CountActiveInRepository(q, w.r1) })
	}
	w.photo(w.alice, w.r1, "a.jpg")
	// A pending_hash row bound to an active Asset (a changed file awaiting its hash).
	b := w.photo(w.alice, w.r1, "b.jpg")
	w.must(func(tx db.Tx) error {
		_, err := entries.Observe(tx, b.Entry, 0, asset.EntryOnA2TupleChanged, store.Observation{Stat: stat(2, 2)})
		return err
	})
	if got := count(); got != 1 {
		t.Errorf("a pending_hash entry is not an occurrence: count = %d, want 1", got)
	}
}

// PresentByContent finds the present files of a Repository by the hash and size
// of their content, and no other (the Studio re-association reads it).
func TestPresentByContent(t *testing.T) {
	w := newWorld(t)
	a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "same", Size: 1000})
	b := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "b.jpg", Seed: "same", Size: 1000})
	w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "c.jpg", Seed: "other", Size: 1000})
	w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "d.jpg", Seed: "same", Size: 1000})
	got := read(w, func(q db.Query) ([]store.Entry, error) {
		return entries.PresentByContent(q, w.r1, assetstoretest.Hash("same"), 1000)
	})
	if len(got) != 2 || got[0].ID != a.Entry || got[1].ID != b.Entry {
		t.Fatalf("present files of the content = %v", got)
	}
	none := read(w, func(q db.Query) ([]store.Entry, error) {
		return entries.PresentByContent(q, w.r1, assetstoretest.Hash("same"), 999)
	})
	if len(none) != 0 {
		t.Fatalf("another size matched: %v", none)
	}
}
