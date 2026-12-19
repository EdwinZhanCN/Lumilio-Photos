package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

func candidates(rows []store.Listed) []trash.Candidate {
	out := make([]trash.Candidate, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Candidate)
	}
	return out
}

func TestPurgeTrashedEntries(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	b := w.photo(w.bob, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	w.trashed(owner.Of(w.bob), b.Asset)
	rows := view(w, listings.TrashedOf(owner.Of(w.alice), []id.ID{a.Asset, b.Asset}))
	if len(rows) != 1 || rows[0].Candidate.Entry != a.Entry {
		t.Fatalf("alice sees her own trashed file only: %+v", rows)
	}
	out := must(w, store.Purges{}.Batch(store.PurgeIn{
		Entries: candidates(rows), Action: store.ActionDeletePermanently, Actor: store.Actor{Name: "web:user:1"},
		Confirmation: trash.ConfirmationExplicit, Files: 1, Bytes: 1000,
	}))
	if len(out.Purged) != 1 || len(out.Assets) != 1 || out.Assets[0] != a.Asset || len(out.Left) != 0 {
		t.Fatalf("purge %+v", out)
	}
	if !w.entryGone(a.Entry) || w.count("assets", "asset_id = ?1", a.Asset.String()) != 0 || w.count("trash_retention", "entry_id = ?1", a.Entry.String()) != 0 {
		t.Fatal("the entry, its Asset and its retention row are gone")
	}
	if w.entry(b.Entry).State != asset.EntryTrashed {
		t.Fatal("another owner's entry is untouched")
	}
	if w.count("lifecycle_audit_events", "action = 'delete_permanently' AND confirmation_type = 'explicit_lifecycle_action' AND details LIKE '%\"files_unlinked\":1%'") != 1 {
		t.Fatal("one audit row names the batch")
	}
	// An empty batch writes nothing, an unknown action or a clock on a non-expiry
	// action is invalid.
	must(w, store.Purges{}.Batch(store.PurgeIn{Action: store.ActionEmptyTrash}))
	for _, in := range []store.PurgeIn{
		{Entries: candidates(rows), Action: "other"},
		{Entries: candidates(rows), Action: store.ActionEmptyTrash, Expiry: &store.Expiry{Now: w.now, Days: 1}},
		{Entries: candidates(rows), Action: store.ActionExpire},
	} {
		if _, err := do(w, store.Purges{}.Batch(in)); !errors.Is(err, trash.ErrInvalid) {
			t.Errorf("purge %+v: %v", in.Action, err)
		}
	}
}

// The purge keeps another copy of an Asset: only the trashed entry goes and the
// Asset stays with its other entry (INV-33).
func TestPurgeKeepsAssetWithOtherEntry(t *testing.T) {
	w := newWorld(t)
	a := w.named(w.alice, w.r1, "d/one.jpg", "copy")
	w.named(w.alice, w.r2, "d/two.jpg", "copy")
	// Only the copy in r1 is trashed.
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Entries{}).Trash(tx, assetstore.TrashCommit{Entry: a.Entry, Asset: a.Asset, Content: a.Content, TrashID: tx.NewID()})
		return err
	})
	rows := view(w, listings.Trashed(owner.Of(w.alice), id.ID{}, store.Cursor{}, 10))
	out := must(w, store.Purges{}.Batch(store.PurgeIn{Entries: candidates(rows), Action: store.ActionEmptyTrash}))
	if len(out.Purged) != 1 || len(out.Assets) != 0 {
		t.Fatalf("purge %+v", out)
	}
	if w.count("assets", "asset_id = ?1", a.Asset.String()) != 1 || w.assetState(a.Asset) != asset.LifecycleActive {
		t.Fatal("the Asset keeps its other entry and is active")
	}
}

// The guard of amendment 015: a purge never takes the last entry of an Asset a
// running journal names; the entry is left out of the batch, not an error.
func TestPurgeRefusedWhileAJournalNamesTheAsset(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	b := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset, b.Asset)
	// A running Restore of a.
	row := must(w, ops.BeginRestore(store.Actor{}, w.restorePayload(owner.Of(w.alice), a.Asset)))
	rows := view(w, listings.TrashedOf(owner.Of(w.alice), []id.ID{a.Asset, b.Asset}))
	out := must(w, store.Purges{}.Batch(store.PurgeIn{Entries: candidates(rows), Action: store.ActionEmptyTrash}))
	if len(out.Purged) != 1 || out.Purged[0] != b.Entry || len(out.Left) != 1 || out.Left[0].Entry != a.Entry {
		t.Fatalf("purge %+v", out)
	}
	if !errors.Is(out.Left[0].Err, trash.ErrJournalRunning) || !trash.Refused(out.Left[0].Err) {
		t.Fatalf("left out because: %v", out.Left[0].Err)
	}
	if w.entry(a.Entry).State != asset.EntryTrashed {
		t.Fatal("the guarded entry stays")
	}
	// A running Delete journal names its Assets as well.
	c := w.photo(w.alice, w.r1)
	_, drow := w.beginDelete(owner.Of(w.alice), c.Asset)
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Entries{}).Trash(tx, assetstore.TrashCommit{Entry: c.Entry, Asset: c.Asset, Content: c.Content, TrashID: tx.NewID()})
		return err
	})
	out = must(w, store.Purges{}.Batch(store.PurgeIn{Entries: []trash.Candidate{{Entry: c.Entry, Asset: c.Asset, State: asset.EntryTrashed, Revision: w.entry(c.Entry).Revision}}, Action: store.ActionDeletePermanently}))
	if len(out.Purged) != 0 || len(out.Left) != 1 || !errors.Is(out.Left[0].Err, trash.ErrJournalRunning) {
		t.Fatalf("a running Delete journal guards its Asset too: %+v", out)
	}
	// Once the journals settle, the purge goes through.
	must(w, ops.FailRestore(row.OperationID, false, "", nil))
	must(w, ops.FailDelete(store.FailDeleteIn{OperationID: drow.OperationID, Failure: trash.AllRestored}))
	out = must(w, store.Purges{}.Batch(store.PurgeIn{Entries: []trash.Candidate{{Entry: c.Entry, Asset: c.Asset, State: asset.EntryTrashed, Revision: w.entry(c.Entry).Revision}}, Action: store.ActionDeletePermanently}))
	if len(out.Purged) != 1 {
		t.Fatalf("after the journal settled: %+v", out)
	}
}

// Remove missing: the entry is purged only while it is still missing at the
// listed revision (trash-purge P12, the resolved cell).
func TestRemoveMissingFence(t *testing.T) {
	w := newWorld(t)
	a := w.named(w.alice, w.r1, "d/one.jpg", "m1")
	b := w.named(w.alice, w.r1, "d/two.jpg", "m2")
	w.run(func(tx db.Tx) error {
		for _, in := range []struct {
			e    id.ID
			path string
		}{{a.Entry, "d/one.jpg"}, {b.Entry, "d/two.jpg"}} {
			if _, err := assetstoretest.MarkMissing(tx, proof.MintAbsence(w.r1, in.path, false), in.e, 0, asset.EntryOnA6VanishedSoleCopy); err != nil {
				return err
			}
		}
		return nil
	})
	rows := view(w, listings.MissingIn(owner.Of(w.alice), w.r1, id.ID{}, 10))
	if len(rows) != 2 || rows[0].Candidate.State != asset.EntryMissing || !rows[0].Retention.TrashedAt.IsZero() {
		t.Fatalf("missing entries: %+v", rows)
	}
	if more := view(w, listings.MissingIn(owner.Of(w.alice), w.r1, rows[1].Candidate.Entry, 10)); len(more) != 0 {
		t.Fatalf("the keyset ends: %+v", more)
	}
	// The file of a returned: its entry is present again at the revision after.
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Entries{}).Observe(tx, a.Entry, 0, asset.EntryOnA4aFileReturnedUnchanged, assetstore.Observation{Stat: sameStat()})
		return err
	})
	out := must(w, store.Purges{}.Batch(store.PurgeIn{Entries: candidates(rows), Action: store.ActionRemoveMissing}))
	if len(out.Purged) != 1 || out.Purged[0] != b.Entry || len(out.Left) != 1 || out.Left[0].Entry != a.Entry || !errors.Is(out.Left[0].Err, trash.ErrEntryChanged) {
		t.Fatalf("purge %+v", out)
	}
	if w.entryGone(a.Entry) || len(out.Assets) != 1 || out.Assets[0] != b.Asset {
		t.Fatal("the returned file's entry and Asset stay, the missing one's go")
	}
	byAsset := view(w, listings.MissingOf(owner.Of(w.alice), []id.ID{a.Asset, b.Asset}))
	if len(byAsset) != 0 {
		t.Fatalf("no missing entry is left: %+v", byAsset)
	}
}

// Expiry: the listing is by (trashed_at, entry_id) after a cursor and never
// lists a held or fresh entry; the purge re-checks the clock, so retention
// accepted between the listing and the purge saves the entry.
func TestExpiryListingAndFence(t *testing.T) {
	w := newWorld(t)
	var photos []struct {
		in  id.ID
		ast id.ID
	}
	for range 5 {
		p := w.photo(w.alice, w.r1)
		photos = append(photos, struct{ in, ast id.ID }{p.Entry, p.Asset})
		w.trashed(owner.Of(w.alice), p.Asset)
		w.tick(time.Hour)
	}
	// The fifth is held (inherited) by hand.
	w.run(func(tx db.Tx) error {
		_, err := tx.Exec("UPDATE trash_retention SET trash_hold = 'inherited' WHERE entry_id = ?1", photos[4].in.String())
		return err
	})
	now := w.now
	cutoff := now.Add(-150 * time.Minute)
	var seen []id.ID
	cur := store.Cursor{}
	for {
		page := view(w, listings.Expired(owner.System(), w.r1, cutoff, cur, 2))
		if len(page) == 0 {
			break
		}
		for _, r := range page {
			seen = append(seen, r.Candidate.Entry)
		}
		cur = store.After(page[len(page)-1])
	}
	// Trashed at -5h, -4h, -3h are before the cutoff at -2.5h; -2h is not; the fifth is held.
	if len(seen) != 3 || seen[0] != photos[0].in || seen[1] != photos[1].in || seen[2] != photos[2].in {
		t.Fatalf("expired listing: %v", seen)
	}
	page := view(w, listings.Expired(owner.System(), w.r1, cutoff, store.Cursor{}, 10))
	// Accepting retention for the first between the listing and the purge saves it.
	w.run(func(tx db.Tx) error {
		_, err := tx.Exec("UPDATE trash_retention SET trashed_at = ?2 WHERE entry_id = ?1", photos[0].in.String(), now.UnixMicro())
		return err
	})
	out := must(w, store.Purges{}.Batch(store.PurgeIn{
		Entries: candidates(page), Action: store.ActionExpire, Actor: store.Actor{Name: "server"},
		Expiry: &store.Expiry{Now: now, Days: 0}, // days 0 expires nothing: every entry is left out
	}))
	if len(out.Purged) != 0 || len(out.Left) != 3 {
		t.Fatalf("a clock that expires nothing purges nothing: %+v", out)
	}
	// With the real retention (a window of 150 minutes is not whole days; use
	// 1 day and move the clock instead).
	w.tick(26 * time.Hour)
	later := view(w, listings.Expired(owner.System(), w.r1, w.now.Add(-24*time.Hour), store.Cursor{}, 10))
	w.run(func(tx db.Tx) error {
		_, err := tx.Exec("UPDATE trash_retention SET trash_hold = NULL, trashed_at = ?2 WHERE entry_id = ?1", photos[0].in.String(), w.now.UnixMicro())
		return err
	})
	out = must(w, store.Purges{}.Batch(store.PurgeIn{Entries: candidates(later), Action: store.ActionExpire, Expiry: &store.Expiry{Now: w.now, Days: 1}}))
	if len(out.Purged) != 3 || len(out.Left) != 1 || out.Left[0].Entry != photos[0].in || !errors.Is(out.Left[0].Err, trash.ErrEntryChanged) {
		t.Fatalf("the entry whose retention restarted is saved: %+v", out)
	}
	// The held one was listed by neither call and survives.
	if w.entry(photos[4].in).State != asset.EntryTrashed {
		t.Fatal("a held entry never expires")
	}
}

func TestPurgeRepository(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1) // only in r1
	b := w.named(w.alice, w.r1, "d/b1.jpg", "shared")
	w.named(w.alice, w.r2, "d/b2.jpg", "shared") // a copy in r2
	w.trashed(owner.Of(w.alice), a.Asset)
	// A running journal names a, whose last entry is in r1.
	row := must(w, ops.BeginRestore(store.Actor{}, w.restorePayload(owner.Of(w.alice), a.Asset)))
	err := w.writeErr(func(tx db.Tx) error { _, err := store.PurgeRepository(tx, w.r1); return err })
	if !errors.Is(err, trash.ErrJournalRunning) {
		t.Fatalf("removal of a Repository that holds the last entry of an Asset a journal names: %v", err)
	}
	if w.entryGone(a.Entry) {
		t.Fatal("a refused removal writes nothing")
	}
	must(w, ops.FailRestore(row.OperationID, false, "", nil))
	var res assetstore.PurgeResult
	w.run(func(tx db.Tx) error {
		var err error
		res, err = store.PurgeRepository(tx, w.r1)
		return err
	})
	if res.Entries != 2 || len(res.Assets) != 1 || res.Assets[0] != a.Asset {
		t.Fatalf("purge of the Repository: %+v", res)
	}
	if w.entryGone(b.Entry) != true || w.count("assets", "asset_id = ?1", b.Asset.String()) != 1 {
		t.Fatal("the Asset with a copy elsewhere stays")
	}
	if w.count("trash_retention", "1 = 1") != 0 {
		t.Fatal("H9: the retention rows go with their entries")
	}
}

func (w *world) writeErr(f func(tx db.Tx) error) error {
	w.t.Helper()
	_, err := do(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
	return err
}

// P12 (amendment 446): a trashed entry whose revision moved on since the
// listing is dropped from the batch, like the old claim's revision test.
func TestPurgeDropsATrashedEntryWhoseRevisionMoved(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	rows := view(w, listings.TrashedOf(owner.Of(w.alice), []id.ID{a.Asset}))
	cands := candidates(rows)
	w.run(func(tx db.Tx) error {
		// Restored and trashed again: still trashed, a later revision.
		if _, err := (assetstore.Entries{}).Restore(tx, assetstore.RestoreCommit{Entry: a.Entry, Path: "d/p1.jpg", PathKey: "d/p1.jpg", ParentKey: "d", Stat: sameStat()}); err != nil {
			return err
		}
		_, err := (assetstore.Entries{}).Trash(tx, assetstore.TrashCommit{Entry: a.Entry, Asset: a.Asset, Content: a.Content, TrashID: tx.NewID()})
		return err
	})
	out := must(w, store.Purges{}.Batch(store.PurgeIn{Entries: cands, Action: store.ActionDeletePermanently}))
	if len(out.Purged) != 0 || len(out.Left) != 1 || !errors.Is(out.Left[0].Err, trash.ErrEntryChanged) {
		t.Fatalf("purge %+v", out)
	}
	if w.entryGone(a.Entry) {
		t.Fatal("the entry stays")
	}
}

// P7 counts the entries that will really be purged: a sibling P12 drops (its
// revision moved) is not purged, so the entry that is purged is not the last
// one and the running journal's guard does not refuse it.
func TestPurgeLastEntryCountIgnoresSiblingDroppedByP12(t *testing.T) {
	w := newWorld(t)
	e1 := w.named(w.alice, w.r1, "d/one.jpg", "twin")
	e2 := w.named(w.alice, w.r2, "d/two.jpg", "twin")
	if e1.Asset != e2.Asset {
		t.Fatal("the same content is one Asset")
	}
	w.trashed(owner.Of(w.alice), e1.Asset)
	rows := view(w, listings.TrashedOf(owner.Of(w.alice), []id.ID{e1.Asset}))
	cands := candidates(rows)
	if len(cands) != 2 {
		t.Fatalf("both entries are listed: %+v", cands)
	}
	// A running Restore journal names the Asset.
	must(w, ops.BeginRestore(store.Actor{}, w.restorePayload(owner.Of(w.alice), e1.Asset)))
	w.run(func(tx db.Tx) error {
		// Restored and trashed again: still trashed, a later revision.
		if _, err := (assetstore.Entries{}).Restore(tx, assetstore.RestoreCommit{Entry: e2.Entry, Path: "d/two.jpg", PathKey: "d/two.jpg", ParentKey: "d", Stat: sameStat()}); err != nil {
			return err
		}
		_, err := (assetstore.Entries{}).Trash(tx, assetstore.TrashCommit{Entry: e2.Entry, Asset: e2.Asset, Content: e2.Content, TrashID: tx.NewID()})
		return err
	})
	out := must(w, store.Purges{}.Batch(store.PurgeIn{Entries: cands, Action: store.ActionEmptyTrash}))
	if len(out.Purged) != 1 || out.Purged[0] != e1.Entry || len(out.Left) != 1 || out.Left[0].Entry != e2.Entry {
		t.Fatalf("purge %+v", out)
	}
	if !errors.Is(out.Left[0].Err, trash.ErrEntryChanged) {
		t.Fatalf("the sibling is dropped by P12: %v", out.Left[0].Err)
	}
	if !w.entryGone(e1.Entry) || w.entryGone(e2.Entry) {
		t.Fatal("e1 is purged, e2 stays")
	}
}

// trash-purge P3 (amendment 035): the keyset cursor is the listing's At, so a
// trashed entry with no retention row (ordered by its last change) is listed
// once and the listing ends.
func TestTrashedListingCursorUsesAt(t *testing.T) {
	w := newWorld(t)
	var all []id.ID
	for range 3 {
		a := w.photo(w.alice, w.r1)
		w.trashed(owner.Of(w.alice), a.Asset)
		all = append(all, a.Entry)
		w.tick(time.Minute)
	}
	w.run(func(tx db.Tx) error {
		_, err := tx.Exec("DELETE FROM trash_retention WHERE entry_id = ?1", all[1].String())
		return err
	})
	var seen []id.ID
	cur := store.Cursor{}
	for range 10 {
		page := view(w, listings.Trashed(owner.Of(w.alice), id.ID{}, cur, 1))
		if len(page) == 0 {
			break
		}
		seen = append(seen, page[0].Candidate.Entry)
		cur = store.After(page[0])
	}
	if len(seen) != 3 {
		t.Fatalf("each entry is listed once: %v", seen)
	}
	seenSet := map[id.ID]bool{}
	for _, e := range seen {
		seenSet[e] = true
	}
	for _, e := range all {
		if !seenSet[e] {
			t.Fatalf("entry %s never listed: %v", e, seen)
		}
	}
}
