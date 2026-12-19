package store_test

import (
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// restoredAt is the file a restore move put at its restored path.
func (w *world) restoredAt(m trash.RestoreMove, st asset.Stat) store.RestoredFile {
	return store.RestoredFile{Move: m, PathKey: lower(m.RestoredPath), ParentKey: "d", Stat: st}
}

// sameStat is the tuple the fixture entries were inserted with, which the
// restored file keeps (a move changes only ctime and file id).
func sameStat() asset.Stat {
	return asset.Stat{Size: 1000, MtimeNS: 1_700_000_000_000_000_000, CheckedNS: 1_700_000_000_000_000_000}
}

func TestRestoreJourneyAndRetention(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	payload := w.restorePayload(owner.Of(w.alice), a.Asset)
	if len(payload.Moves) != 1 || payload.Moves[0].OriginalPath != "d/p1.jpg" {
		t.Fatalf("payload %+v", payload)
	}
	row := must(w, ops.BeginRestore(store.Actor{Name: "web:user:1"}, payload))
	if st, err := row.RestoreState(); err != nil || st != trash.RestoreOpPrepared || row.Kind != trash.KindRestoreAssets {
		t.Fatalf("begin: %+v %v %v", row, st, err)
	}
	must(w, ops.Advance(row.OperationID))
	// A commit before the advance, or a finish before the commit, is a refusal.
	if _, err := do(w, ops.FinishRestore(store.FinishRestoreIn{OperationID: row.OperationID, By: trash.ByRun})); !trash.Refused(err) {
		t.Fatalf("finish before commit: %v", err)
	}
	out := must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(payload.Moves[0], sameStat())}}))
	if out.Present != 1 || out.Pending != 0 || out.Dropped != 0 {
		t.Fatalf("commit %+v", out)
	}
	e := w.entry(a.Entry)
	if e.State != asset.EntryPresent || !e.TrashID.IsZero() || w.assetState(a.Asset) != asset.LifecycleActive {
		t.Fatalf("restored entry %+v", e)
	}
	if view(w, ret.Get(a.Entry)) != nil {
		t.Fatal("H6: a restored entry has no retention row")
	}
	mid := view(w, ops.ByID(row.OperationID))
	if st, _ := mid.RestoreState(); st != trash.RestoreOpCatalogCommitted {
		t.Fatalf("the commit does not complete the journal: %+v", mid)
	}
	if w.count("event_dirty_ranges", "owner_id = ?1 AND reason = 'asset_restored'", int64(w.alice)) != 1 {
		t.Fatal("restore invalidates the owner's events")
	}
	// The row is still running: recovery owns it until its records are removed.
	if inc := view(w, ops.Incomplete()); len(inc) != 1 || inc[0].OperationID != row.OperationID {
		t.Fatalf("incomplete: %+v", inc)
	}
	must(w, ops.FinishRestore(store.FinishRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Counts: trash.Counts{Files: 1}}))
	done := view(w, ops.ByID(row.OperationID))
	if st, _ := done.RestoreState(); st != trash.RestoreOpCompleted {
		t.Fatalf("finish: %+v", done)
	}
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'succeeded'", row.OperationID) != 1 {
		t.Fatal("audit of the restore")
	}
	// The journal is closed: a second commit is the table's refusal.
	if _, err := do(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun})); !trash.Refused(err) {
		t.Fatalf("commit of a completed journal: %v", err)
	}
}

// A restored file whose tuple is not the trashed one is pending_hash (C2,
// amendment 017); its stages are the hash pass's to request.
func TestRestoreWithChangedTupleIsPendingHash(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	payload := w.restorePayload(owner.Of(w.alice), a.Asset)
	payload.Moves[0].RestoredPath = "d/p1 (restored).jpg"
	row := must(w, ops.BeginRestore(store.Actor{}, payload))
	must(w, ops.Advance(row.OperationID))
	st := sameStat()
	st.MtimeNS++
	out := must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(payload.Moves[0], st)}}))
	if out.Pending != 1 || out.Present != 0 {
		t.Fatalf("commit %+v", out)
	}
	e := w.entry(a.Entry)
	if e.State != asset.EntryPendingHash || e.Path != "d/p1 (restored).jpg" || view(w, ret.Get(a.Entry)) != nil {
		t.Fatalf("entry %+v", e)
	}
}

// Restore of a file whose path a scan indexed first: an unbound row there is
// superseded (C7) and the file restores; a row of the same Asset makes the
// trashed row redundant (C3); one of another Asset leaves the trashed row so
// the Asset keeps an entry (U10).
func TestRestoreWherePathWasIndexed(t *testing.T) {
	w := newWorld(t)

	// C7: an unbound pending_hash row at the restored path.
	a := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	var unbound id.ID
	w.run(func(tx db.Tx) error {
		e, err := (assetstore.Entries{}).Insert(tx, assetstore.NewEntry{
			Event: asset.EntryOnA1FileAppeared, Repository: w.r1, Path: "d/p1.jpg", PathKey: "d/p1.jpg", ParentKey: "d",
			Kind: asset.File, Stat: sameStat(), State: asset.EntryPendingHash,
		})
		unbound = e.ID
		return err
	})
	p := w.restorePayload(owner.Of(w.alice), a.Asset)
	row := must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	out := must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(p.Moves[0], sameStat())}}))
	if out.Present != 1 || !w.entryGone(unbound) || w.entry(a.Entry).State != asset.EntryPresent {
		t.Fatalf("C7: %+v, unbound gone %v", out, w.entryGone(unbound))
	}

	// C3: a row of the same Asset is live at the path (a scan bound it by content).
	b := w.named(w.alice, w.r1, "d/b.jpg", "bseed")
	w.trashed(owner.Of(w.alice), b.Asset)
	var same assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		same, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "d/b.jpg", Seed: "bseed"})
		return err
	})
	if same.Asset != b.Asset {
		t.Fatal("the scan binds the same Asset by content")
	}
	p = w.restorePayload(owner.Of(w.alice), b.Asset)
	row = must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	out = must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(p.Moves[0], sameStat())}}))
	if out.Dropped != 1 || out.Present != 0 || !w.entryGone(b.Entry) || w.entry(same.Entry).State != asset.EntryPresent {
		t.Fatalf("C3: %+v", out)
	}
	if w.count("trash_retention", "entry_id = ?1", b.Entry.String()) != 0 {
		t.Fatal("the dropped row's retention goes with it (CASCADE)")
	}

	// U10: a row of another Asset is live at the path; the trashed row stays.
	c := w.named(w.alice, w.r1, "d/c.jpg", "cseed")
	w.trashed(owner.Of(w.alice), c.Asset)
	w.named(w.alice, w.r1, "d/c.jpg", "other-content")
	p = w.restorePayload(owner.Of(w.alice), c.Asset)
	row = must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	out = must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(p.Moves[0], sameStat())}}))
	if len(out.Kept) != 1 || out.Dropped != 0 || w.entry(c.Entry).State != asset.EntryTrashed || view(w, ret.Get(c.Entry)) == nil {
		t.Fatalf("U10: %+v", out)
	}

	// An entry no longer trashed is skipped.
	d := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), d.Asset)
	p = w.restorePayload(owner.Of(w.alice), d.Asset)
	row = must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Entries{}).Restore(tx, assetstore.RestoreCommit{Entry: d.Entry, Path: "d/x.jpg", PathKey: "d/x.jpg", ParentKey: "d", Stat: sameStat()})
		return err
	})
	out = must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(p.Moves[0], sameStat())}}))
	if len(out.Skipped) != 1 {
		t.Fatalf("a restored entry is skipped: %+v", out)
	}
}

// Recovery completes a Restore left running: from prepared the commit leaves it
// at catalog_committed and the finish completes it, audited `recovered`.
func TestRestoreRecovery(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	b := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset, b.Asset)
	p := w.restorePayload(owner.Of(w.alice), a.Asset, b.Asset)
	row := must(w, ops.BeginRestore(store.Actor{}, p))
	// Recovery from prepared: only a's file was at its restored path.
	var moved trash.RestoreMove
	for _, m := range p.Moves {
		if m.EntryID == a.Entry {
			moved = m
		}
	}
	out := must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRecover, Files: []store.RestoredFile{w.restoredAt(moved, sameStat())}}))
	if out.Present != 1 || w.entry(b.Entry).State != asset.EntryTrashed || w.entry(a.Entry).State != asset.EntryPresent {
		t.Fatalf("recovery commit %+v", out)
	}
	must(w, ops.FinishRestore(store.FinishRestoreIn{OperationID: row.OperationID, By: trash.ByRecover, Counts: trash.Counts{Files: 1, NotMoved: 1}}))
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'recovered' AND details LIKE '%\"not_moved\":1%'", row.OperationID) != 1 {
		t.Fatal("recovered audit with counts")
	}
	if view(w, ret.Get(b.Entry)) == nil {
		t.Fatal("the entry left in the trash keeps its retention")
	}
}

func TestKindsAreNotMixed(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	_, row := w.beginDelete(owner.Of(w.alice), a.Asset)
	if _, err := do(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID})); err == nil {
		t.Fatal("a Delete journal is not committed as a Restore")
	}
	if _, err := do(w, ops.FinishRestore(store.FinishRestoreIn{OperationID: row.OperationID})); err == nil {
		t.Fatal("a Delete journal is not finished as a Restore")
	}
	if _, err := do(w, ops.FailRestore(row.OperationID, false, "", nil)); err == nil {
		t.Fatal("a Delete journal is not failed as a Restore")
	}
	must(w, ops.Advance(row.OperationID))
}

// directory is the live row of a directory key, if any.
func (w *world) directories(repo id.ID) []string {
	w.t.Helper()
	return view(w, db.Read[[]string](func(q db.Query) ([]string, error) {
		rows := q.Rows(`SELECT path_key FROM repository_entries WHERE repository_id = ?1 AND kind = 'directory' AND state = 'present' ORDER BY path_key`, repo.String())
		defer func() { _ = rows.Close() }()
		var out []string
		for rows.Next() {
			var k string
			if err := rows.Scan(&k); err != nil {
				return nil, err
			}
			out = append(out, k)
		}
		return out, rows.Err()
	}))
}

func (w *world) stageRows(a id.ID) int {
	return w.count("asset_pipeline_state", "asset_id = ?1", a.String())
}

// B7 (amendment 446): the restore commit gives every ancestor of every file of
// the commit a live directory row, before the file's own checks and whatever the
// entry's state: a row C2 restores, one no longer trashed, and one whose path a
// scan took (C3) are all files on disk.
func TestRestoreEnsuresAncestorDirectories(t *testing.T) {
	w := newWorld(t)
	before := len(w.directories(w.r1))
	a := w.named(w.alice, w.r1, "x/y/a.jpg", "anc-a")
	b := w.named(w.alice, w.r1, "p/q/b.jpg", "anc-b")
	w.trashed(owner.Of(w.alice), a.Asset, b.Asset)
	// b's trashed row is restored elsewhere before the commit: skipped.
	p := w.restorePayload(owner.Of(w.alice), a.Asset, b.Asset)
	var ma, mb trash.RestoreMove
	for _, m := range p.Moves {
		if m.EntryID == a.Entry {
			ma = m
		} else {
			mb = m
		}
	}
	mb.RestoredPath = "p/q/r/b.jpg"
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Entries{}).Restore(tx, assetstore.RestoreCommit{Entry: b.Entry, Path: "p/q/b.jpg", PathKey: "p/q/b.jpg", ParentKey: "p/q", Stat: sameStat()})
		return err
	})
	row := must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	out := must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun,
		Files: []store.RestoredFile{w.restoredAt(ma, sameStat()), w.restoredAt(mb, sameStat())}}))
	if out.Present != 1 || len(out.Skipped) != 1 {
		t.Fatalf("commit %+v", out)
	}
	got := w.directories(w.r1)
	want := map[string]bool{"x": true, "x/y": true, "p": true, "p/q": true, "p/q/r": true}
	if len(got) != before+len(want) {
		t.Fatalf("directories %v (had %d)", got, before)
	}
	for _, k := range got {
		delete(want, k)
	}
	if len(want) != 0 {
		t.Fatalf("directories missing: %v of %v", want, got)
	}
	// A key that has a live row is left as it is: a second restore commit
	// under the same, now live, ancestors adds no directory row.
	c := w.named(w.alice, w.r1, "x/y/c.jpg", "anc-c")
	w.trashed(owner.Of(w.alice), c.Asset)
	p2 := w.restorePayload(owner.Of(w.alice), c.Asset)
	row2 := must(w, ops.BeginRestore(store.Actor{}, p2))
	must(w, ops.Advance(row2.OperationID))
	out2 := must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row2.OperationID, By: trash.ByRun,
		Files: []store.RestoredFile{w.restoredAt(p2.Moves[0], sameStat())}}))
	if out2.Present != 1 {
		t.Fatalf("second commit %+v", out2)
	}
	again := w.directories(w.r1)
	if len(again) != len(got) {
		t.Fatalf("no duplicate directory rows: %v then %v", got, again)
	}
	seen := map[string]bool{}
	for _, k := range again {
		if seen[k] {
			t.Fatalf("duplicate directory row %q", k)
		}
		seen[k] = true
	}
}

// Restore activation is pipelinestore.Activate (amendment 446): a present row
// has its stages requested, a pending_hash row none (the hash pass's bind does).
func TestRestoreActivatesThroughPipelineStore(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	b := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset, b.Asset)
	if w.stageRows(a.Asset) != 0 || w.stageRows(b.Asset) != 0 {
		t.Fatal("the fixture has no stages")
	}
	p := w.restorePayload(owner.Of(w.alice), a.Asset, b.Asset)
	var files []store.RestoredFile
	for _, m := range p.Moves {
		st := sameStat()
		if m.EntryID == b.Entry {
			st.MtimeNS++ // another tuple: pending_hash
		}
		files = append(files, w.restoredAt(m, st))
	}
	row := must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	out := must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: files}))
	if out.Present != 1 || out.Pending != 1 || out.Activated != 1 {
		t.Fatalf("commit %+v", out)
	}
	if w.stageRows(a.Asset) == 0 {
		t.Fatal("a present restored entry has its stages requested")
	}
	if w.stageRows(b.Asset) != 0 {
		t.Fatal("a pending_hash restored entry requests none")
	}
}

// R11 of a journal found at catalog_committed whose records were all removed
// is audited `succeeded` with the files alone (legacy recover.go:219-222 ->
// restore.go:309-315); one pass that commits and finishes, or leaves a record,
// is `recovered`.
func TestFinishRestoreOfResumedRecovery(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	p := w.restorePayload(owner.Of(w.alice), a.Asset)
	row := must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(p.Moves[0], sameStat())}}))
	must(w, ops.FinishRestore(store.FinishRestoreIn{OperationID: row.OperationID, By: trash.ByRecover, Resumed: true, Counts: trash.Counts{Files: 1}}))
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'succeeded' AND details NOT LIKE '%not_moved%'", row.OperationID) != 1 {
		t.Fatal("a resumed recovery with nothing left is `succeeded`")
	}
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'recovered'", row.OperationID) != 0 {
		t.Fatal("no `recovered` row")
	}

	// A resumed recovery that leaves a record is `recovered` with not_moved.
	b := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), b.Asset)
	p = w.restorePayload(owner.Of(w.alice), b.Asset)
	row = must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRun, Files: []store.RestoredFile{w.restoredAt(p.Moves[0], sameStat())}}))
	must(w, ops.FinishRestore(store.FinishRestoreIn{OperationID: row.OperationID, By: trash.ByRecover, Resumed: true, Counts: trash.Counts{Files: 1, NotMoved: 1}}))
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'recovered' AND details LIKE '%\"not_moved\":1%'", row.OperationID) != 1 {
		t.Fatal("a resumed recovery that leaves a record is `recovered`")
	}
}

// A recovery pass that did the commit itself (not resumed) with nothing left
// to move is still `recovered`, with files and not_moved (restore-assets-
// operation row 93).
func TestFinishRestoreOfRecoveryThatCommitted(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	p := w.restorePayload(owner.Of(w.alice), a.Asset)
	row := must(w, ops.BeginRestore(store.Actor{}, p))
	must(w, ops.Advance(row.OperationID))
	must(w, ops.CommitRestore(store.CommitRestoreIn{OperationID: row.OperationID, By: trash.ByRecover, Files: []store.RestoredFile{w.restoredAt(p.Moves[0], sameStat())}}))
	must(w, ops.FinishRestore(store.FinishRestoreIn{OperationID: row.OperationID, By: trash.ByRecover, Resumed: false, Counts: trash.Counts{Files: 1, NotMoved: 0}}))
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'recovered' AND details LIKE '%\"not_moved\":0%' AND details LIKE '%\"files\":1%'", row.OperationID) != 1 {
		t.Fatal("a recovery that committed is `recovered` with {files, not_moved}")
	}
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'succeeded'", row.OperationID) != 0 {
		t.Fatal("no `succeeded` row")
	}
}
