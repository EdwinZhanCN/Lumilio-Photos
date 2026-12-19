package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/store"
)

func record(r store.Recording) db.Write[bool] {
	return func(tx db.Tx) (bool, error) { return entries.Record(tx, r) }
}

// E1, E2, E7 of asset-sidecar-entry, every state of the machine.
func TestRecord(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 1)
	w.like(a.Asset, true) // revision 2
	rec := func(rev int64, skip sidecar.Skip) store.Recording {
		return store.Recording{Entry: a.Entry, Asset: a.Asset, Path: "a.jpg", Revision: rev, Skip: skip}
	}
	state := func() sidecar.EntryState { return view(w, entries.State(a.Entry)) }

	if state() != sidecar.EntryAbsent {
		t.Fatal("a record before any drain")
	}
	// (none) x E7: the first insert has no revision to lose to
	if !must(w, record(rec(1, ""))) || state() != sidecar.EntryStale {
		// revision 1 < the outbox's 2
		t.Fatalf("first record: %v", state())
	}
	// stale x E1 -> current
	if !must(w, record(rec(2, ""))) || state() != sidecar.EntryCurrent {
		t.Fatalf("%v", state())
	}
	// current x E7: a late ack for an older revision changes nothing
	if got := unchanged(w, "older revision", record(rec(1, ""))); got {
		t.Error("an older revision was recorded")
	}
	// current x E1: revision updated (<=)
	if !must(w, record(rec(2, ""))) {
		t.Error("the same revision is a record")
	}
	// current x E2 -> skipped_*
	for skip, want := range map[sidecar.Skip]sidecar.EntryState{
		sidecar.SkipNameTooLong:    sidecar.EntrySkippedNameTooLong,
		sidecar.SkipPathObstructed: sidecar.EntrySkippedObstructed,
	} {
		if !must(w, record(rec(2, skip))) || state() != want {
			t.Fatalf("%q: %v", skip, state())
		}
		row := view(w, entries.Row(a.Entry))
		if row.Skip != skip || row.Revision != 2 || row.Path != "a.jpg" {
			t.Fatalf("%+v", row)
		}
		// skipped x E7 refused
		if got := unchanged(w, "older revision after a skip", record(rec(1, ""))); got {
			t.Error("older revision recorded over a skip")
		}
		// skipped x E1 -> current
		if !must(w, record(rec(2, ""))) || state() != sidecar.EntryCurrent {
			t.Fatalf("%v", state())
		}
	}
	// the record carries the instant of the write
	w.tick(5e9)
	must(w, record(rec(2, "")))
	if row := view(w, entries.Row(a.Entry)); !row.UpdatedAt.Equal(w.now) {
		t.Fatalf("%+v", row)
	}
}

// A record never falls back to an older revision of the same Asset, but another
// Asset's record is replaced whatever its revision; an entry or Asset deleted
// since the drain read it records nothing (amendment 441).
func TestRecordOfAnotherAssetAndOfGoneRows(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	b := w.photo("b.jpg")
	w.rate(a.Asset, 1)
	w.rate(a.Asset, 2)
	w.rate(a.Asset, 3) // revision 3

	must(w, record(store.Recording{Entry: a.Entry, Asset: a.Asset, Path: "a.jpg", Revision: 3}))
	// the entry is rebound by hand to another Asset's record at a lower revision
	if !must(w, record(store.Recording{Entry: a.Entry, Asset: b.Asset, Path: "a.jpg", Revision: 1})) {
		t.Fatal("another Asset's record must replace it")
	}
	if row := view(w, entries.Row(a.Entry)); row.Asset != b.Asset || row.Revision != 1 {
		t.Fatalf("%+v", row)
	}
	// (none) x E1 with the entry gone, and with the Asset gone: (none)
	for name, r := range map[string]store.Recording{
		"entry gone": {Entry: id.Nth(900), Asset: a.Asset, Path: "x.jpg", Revision: 1},
		"asset gone": {Entry: b.Entry, Asset: id.Nth(901), Path: "b.jpg", Revision: 1},
	} {
		for _, skip := range []sidecar.Skip{"", sidecar.SkipNameTooLong} {
			r.Skip = skip
			before := w.count(`SELECT count(*) FROM asset_sidecar_entries WHERE entry_id = ?1`, r.Entry.String())
			if got := unchanged(w, name, record(r)); got {
				t.Errorf("%s: recorded", name)
			}
			if after := w.count(`SELECT count(*) FROM asset_sidecar_entries WHERE entry_id = ?1`, r.Entry.String()); after != before {
				t.Errorf("%s: rows %d -> %d", name, before, after)
			}
		}
	}
	// a record with no path or no revision is a defect of the caller
	for _, r := range []store.Recording{
		{Entry: a.Entry, Asset: a.Asset, Revision: 1},
		{Entry: a.Entry, Asset: a.Asset, Path: "a.jpg"},
		{Entry: a.Entry, Asset: a.Asset, Path: "a.jpg", Revision: 1, Skip: "other"},
		{Asset: a.Asset, Path: "a.jpg", Revision: 1},
	} {
		if _, err := do(w, record(r)); err == nil {
			t.Errorf("%+v accepted", r)
		}
	}
}

// E4: a rename leaves the record stale; the drain finds it.
func TestRenameLeavesTheRecordStaleAndTargetsListIt(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 1)
	w.brought(a.Asset, 1)
	if view(w, entries.State(a.Entry)) != sidecar.EntryCurrent {
		t.Fatal("not current")
	}
	// E3: the revision bumps; the record is stale until the drain runs again
	w.like(a.Asset, true)
	if got := view(w, entries.State(a.Entry)); got != sidecar.EntryStale {
		t.Fatalf("%v", got)
	}
	w.brought(a.Asset, 2)
	// E4: the entry's path changes
	w.rename(a.Entry, "b.jpg")
	if got := view(w, entries.State(a.Entry)); got != sidecar.EntryStale {
		t.Fatalf("%v", got)
	}
	ts := view(w, entries.ForAsset(a.Asset))
	if len(ts) != 1 || ts[0].Path != "b.jpg" || ts[0].Record == nil || ts[0].Record.Path != "a.jpg" || ts[0].Record.Revision != 2 {
		t.Fatalf("%+v", ts)
	}
	if ts[0].Content.HashAlgorithm != "blake3-v1" || len(ts[0].Content.ContentHash) != 64 || ts[0].Content.Size != 1000 || ts[0].State != "present" {
		t.Fatalf("%+v", ts[0])
	}
	// skipped x E4 -> stale: a record whose path moved, once the name is fine
	w.run(func(tx db.Tx) error {
		_, err := entries.Record(tx, store.Recording{Entry: a.Entry, Asset: a.Asset, Path: "b.jpg", Revision: 2, Skip: sidecar.SkipNameTooLong})
		return err
	})
	if got := view(w, entries.State(a.Entry)); got != sidecar.EntrySkippedNameTooLong {
		t.Fatalf("%v", got)
	}
	w.rename(a.Entry, "c.jpg")
	// the typed skip holds in the state derivation until the drain records the new path
	row := view(w, entries.Row(a.Entry))
	if row.Skip != sidecar.SkipNameTooLong || row.Path != "b.jpg" {
		t.Fatalf("%+v", row)
	}
}

// ForAsset lists present and missing file entries only, in repository, path
// order, with no record for an entry the drain has not met.
func TestTargetsAreThePresentAndMissingFileEntries(t *testing.T) {
	w := newWorld(t)
	a := w.photo("b.jpg")
	d1 := w.duplicate(a, w.r1, "a.jpg", "b.jpg")
	w.duplicate(a, w.r2, "c.jpg", "b.jpg")
	ts := view(w, entries.ForAsset(a.Asset))
	if len(ts) != 3 || ts[0].Path != "a.jpg" || ts[1].Path != "b.jpg" || ts[2].Path != "c.jpg" {
		t.Fatalf("%+v", ts)
	}
	for _, tg := range ts {
		if tg.Record != nil || tg.State != "present" || tg.Repository.IsZero() {
			t.Errorf("%+v", tg)
		}
	}
	// a file that is not media is no target
	w.unsupported(d1.Entry)
	if got := view(w, entries.ForAsset(a.Asset)); len(got) != 2 || got[0].Path != "b.jpg" {
		t.Fatalf("%+v", got)
	}
	// a missing entry still carries the sidecar
	m := w.photo("m.jpg")
	w.vanish(m.Entry)
	if got := view(w, entries.ForAsset(m.Asset)); len(got) != 1 || got[0].State != "missing" {
		t.Fatalf("%+v", got)
	}
	// a trashed entry keeps its sidecar until purge and is not a target
	n := w.photo("n.jpg")
	w.trashEntry(n)
	if got := view(w, entries.ForAsset(n.Asset)); len(got) != 0 {
		t.Fatalf("%+v", got)
	}
}

// rebind is what the hash pass does to an entry whose file changed: it is
// bound to the content of seed (assetstoretest.Rebind).
func (w *world) rebind(in assetstoretest.Inserted, seed string) assetstoretest.Inserted {
	w.t.Helper()
	var out assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		out, err = assetstoretest.Rebind(tx, in, assetstoretest.Fixture{Owner: w.alice, Seed: seed})
		return err
	})
	return out
}

// E5 of asset-sidecar-entry and E2 of asset-sidecar-removal: an entry rebound
// to an Asset this catalog never queued gives up the sidecar it was published
// for its previous Asset (INV-56).
func TestRebindToAnAssetNeverQueuedDropsTheRecordAndQueuesTheRemoval(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.duplicate(a, w.r2, "copy.jpg", "a.jpg") // the Asset keeps an entry, so the rebind makes a new one
	w.rate(a.Asset, 3)
	w.brought(a.Asset, 1)
	if view(w, entries.State(a.Entry)) != sidecar.EntryCurrent {
		t.Fatal("not current")
	}
	w.tick(time.Second)
	b := w.rebind(a, "other")
	if b.Asset == a.Asset || b.Entry != a.Entry {
		t.Fatalf("the entry is not rebound to another Asset: %+v", b)
	}
	if w.outboxRow(b.Asset) != nil {
		t.Fatal("the new Asset was queued")
	}
	if got := view(w, entries.State(a.Entry)); got != sidecar.EntryAbsent {
		t.Fatalf("entry E5: %v", got)
	}
	row := view(w, removals.Row(w.r1, "a.jpg"))
	if row == nil || row.Entry != a.Entry || !row.UpdatedAt.Equal(w.now) {
		t.Fatalf("removal E2: %+v", row)
	}
	if got := view(w, removals.State(w.r1, "a.jpg", w.now)); got != sidecar.RemovalQueued {
		t.Fatalf("removal: %v", got)
	}
}

// The same rebind to an Asset the catalog queued keeps the record, now stale,
// and bumps that Asset's revision; no removal is queued (E2 of the outbox).
func TestRebindToAQueuedAssetKeepsTheRecordStale(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	b := w.photo("b.jpg")
	w.rate(a.Asset, 3)
	w.rate(b.Asset, 1)
	w.brought(a.Asset, 1)
	before := w.outboxRow(b.Asset).Revision
	moved := w.rebind(a, "b.jpg")
	if moved.Asset != b.Asset {
		t.Fatalf("the entry is bound to %s, not %s", moved.Asset, b.Asset)
	}
	row := view(w, entries.Row(a.Entry))
	if row == nil || row.Asset != a.Asset {
		t.Fatalf("the record was not kept: %+v", row)
	}
	if got := view(w, entries.State(a.Entry)); got != sidecar.EntryStale {
		t.Fatalf("%v", got)
	}
	if got := w.outboxRow(b.Asset).Revision; got != before+1 {
		t.Fatalf("revision %d, want %d", got, before+1)
	}
	if n := w.count(`SELECT count(*) FROM asset_sidecar_removals`); n != 0 {
		t.Fatalf("%d removals queued", n)
	}
}

// INV-57's move: the entry went missing, the same content appears at another
// path, and the bind deletes the missing entry (B5): its sidecar path is queued
// for removal and the Asset is queued again.
func TestMoveQueuesTheOldSidecarPath(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 3)
	w.brought(a.Asset, 1)
	w.vanish(a.Entry)
	before := w.outboxRow(a.Asset).Revision
	w.tick(time.Second)
	moved := w.insertIn(w.r1, "moved/a.jpg", "a.jpg")
	if moved.Asset != a.Asset || moved.Entry == a.Entry {
		t.Fatalf("not a move: %+v", moved)
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE entry_id = ?1`, a.Entry.String()); n != 0 {
		t.Fatalf("the missing entry survives: %d", n)
	}
	if got := view(w, entries.State(a.Entry)); got != sidecar.EntryAbsent {
		t.Fatalf("%v", got)
	}
	row := view(w, removals.Row(w.r1, "a.jpg"))
	if row == nil || !row.UpdatedAt.Equal(w.now) {
		t.Fatalf("removal at the old path: %+v", row)
	}
	if got := w.outboxRow(a.Asset).Revision; got <= before {
		t.Fatalf("revision %d, was %d", got, before)
	}
}

// A record for an Asset that was deleted between the drain's read and its
// acknowledgement writes nothing and is no error, and the entry's existing
// record, for another Asset, stays (amendment 442).
func TestRecordOfADeletedAssetLeavesTheExistingRecord(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	c := w.photo("c.jpg")
	w.rate(a.Asset, 1)
	w.rate(c.Asset, 1)
	w.brought(a.Asset, 1)
	w.purge(c)
	if w.outboxRow(c.Asset) != nil {
		t.Fatal("the Asset survives")
	}
	before := view(w, entries.Row(a.Entry))
	for _, skip := range []sidecar.Skip{"", sidecar.SkipNameTooLong, sidecar.SkipPathObstructed} {
		got := unchanged(w, "record of a deleted Asset", record(store.Recording{Entry: a.Entry, Asset: c.Asset, Path: "a.jpg", Revision: 1, Skip: skip}))
		if got {
			t.Errorf("skip %q: written", skip)
		}
	}
	if after := view(w, entries.Row(a.Entry)); *after != *before {
		t.Fatalf("%+v became %+v", before, after)
	}
}

// E6: a deleted entry takes its record and queues its paths for removal first
// (E1 of asset-sidecar-removal): at the entry's path and at the path the drain
// last published it to when that differs.
func TestPurgeQueuesBothPathsForRemoval(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 3)
	w.brought(a.Asset, 1)
	w.rename(a.Entry, "moved.jpg")
	w.tick(1e9)
	w.purge(a)
	if n := w.count(`SELECT count(*) FROM asset_sidecar_entries`); n != 0 {
		t.Fatalf("%d records survive", n)
	}
	var paths []string
	for _, r := range view(w, removals.Due(w.now, 10)).Rows {
		paths = append(paths, r.Path)
		if !r.Entry.IsZero() || r.Repository != w.r1 || !r.UpdatedAt.Equal(w.now) {
			t.Errorf("%+v", r)
		}
	}
	if len(paths) != 2 || paths[0] != "a.jpg" || paths[1] != "moved.jpg" {
		t.Fatalf("%v", paths)
	}
	// an entry that carries no Asset leaves nothing to remove, a loose file
	// and a directory alike: the trigger is WHEN old.kind = 'file' AND
	// old.asset_id IS NOT NULL (legacy: migrations/000001_storage_baseline.up.sql:2317)
	queued := w.count(`SELECT count(*) FROM asset_sidecar_removals`)
	var loose, dir assetstore.Entry
	w.run(func(tx db.Tx) error {
		var err error
		if loose, err = (assetstore.Entries{}).Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "loose.jpg", PathKey: "loose.jpg",
			Kind: asset.File, Stat: stat, State: asset.EntryPendingHash,
		}); err != nil {
			return err
		}
		dir, err = (assetstore.Entries{}).Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "album", PathKey: "album",
			Kind: asset.Directory, Stat: stat, State: asset.EntryPresent,
		})
		return err
	})
	w.run(func(tx db.Tx) error {
		if ok, err := (assetstore.Entries{}).SupersedeUnbound(tx, w.r1, "loose.jpg"); err != nil || !ok {
			t.Fatalf("supersede: %v, %v", ok, err)
		}
		v, err := assetstoretest.MarkMissing(tx, proof.MintAbsence(w.r1, "album", true), dir.ID, dir.Revision, asset.EntryOnA7VanishedDropped)
		if err == nil && !v.Deleted {
			t.Fatal("the directory entry was kept")
		}
		return err
	})
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE entry_id IN (?1, ?2)`, loose.ID.String(), dir.ID.String()); n != 0 {
		t.Fatalf("%d of the unbound entries survive the purge", n)
	}
	if n := w.count(`SELECT count(*) FROM asset_sidecar_removals`); n != queued {
		t.Fatalf("deleting unbound entries queued %d removals", n-queued)
	}
}
