package store_test

import (
	"errors"
	"testing"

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

// A whole Delete: the journal begins prepared, advances, and the commit makes
// the entries trashed with their retention rows, invalidates the owner's
// events and completes the journal with its audit row, in one transaction.
func TestDeleteJourneyCompletesInOneCommit(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	plan, row := w.beginDelete(owner.Of(w.alice), a.Asset)
	if st, err := row.TrashState(); err != nil || st != trash.TrashOpPrepared || row.Kind != trash.KindTrashAssets || row.TargetID != a.Asset.String() {
		t.Fatalf("begin: %+v, %v, %v", row, st, err)
	}
	if row.Actor != "web:user:1" || row.RequestID == "" || w.assetState(a.Asset) != asset.LifecycleActive {
		t.Fatalf("a begun Delete moves nothing in the catalog: %+v", row)
	}
	must(w, ops.Advance(row.OperationID))
	if got := view(w, ops.ByID(row.OperationID)); got.Phase != trash.PhaseFilesystemApplied || got.Status != trash.StatusRunning {
		t.Fatalf("advance: %+v", got)
	}
	// A second advance is the table's refusal: the row is not at prepared.
	if _, err := do(w, ops.Advance(row.OperationID)); !trash.Refused(err) {
		t.Fatalf("a second advance: %v", err)
	}
	w.tick(10)
	c := must(w, ops.CommitTrash(store.CommitTrashIn{OperationID: row.OperationID, By: trash.ByRun, Moves: w.keys(plan), DeletedAt: plan.DeletedAt}))
	if c.Trashed != 1 || c.Files != 1 || c.Bytes != 1000 || len(c.Skipped) != 0 {
		t.Fatalf("commit: %+v", c)
	}
	e := w.entry(a.Entry)
	if e.State != asset.EntryTrashed || e.TrashID != plan.Moves[0].TrashID {
		t.Fatalf("entry %+v", e)
	}
	if w.assetState(a.Asset) != asset.LifecycleTrashed {
		t.Fatalf("the Asset is %s", w.assetState(a.Asset))
	}
	r := view(w, ret.Get(a.Entry))
	if r == nil || r.Hold != "" || !r.TrashedAt.Equal(plan.DeletedAt) {
		t.Fatalf("retention row %+v, want trashed_at %v", r, plan.DeletedAt)
	}
	done := view(w, ops.ByID(row.OperationID))
	if st, _ := done.TrashState(); st != trash.TrashOpCompleted || done.CompletedAt.IsZero() || string(done.Result) == "" {
		t.Fatalf("journal after commit: %+v", done)
	}
	if w.audits(trash.KindTrashAssets) != 1 || w.count("lifecycle_audit_events", "action = 'trash_assets' AND result = 'succeeded' AND operation_id = ?1", row.OperationID) != 1 {
		t.Fatal("one succeeded audit row names the journal")
	}
	if w.count("event_dirty_ranges", "owner_id = ?1 AND reason = 'asset_trashed'", int64(w.alice)) != 1 || w.count("event_dirty_ranges", "owner_id = ?1", int64(w.bob)) != 0 {
		t.Fatal("the owner's events are invalidated once, and nobody else's")
	}
	// A settled journal takes nothing more.
	if _, err := do(w, ops.CommitTrash(store.CommitTrashIn{OperationID: row.OperationID, By: trash.ByRun, Moves: w.keys(plan)})); !trash.Refused(err) {
		t.Fatalf("a commit of a completed journal: %v", err)
	}
	if got := view(w, ops.ByRequestID(row.RequestID)); !got.Found || got.Row.OperationID != row.OperationID {
		t.Fatalf("by request id: %+v", got)
	}
	if got := view(w, ops.ByRequestID("nope")); got.Found {
		t.Fatal("no row for an unknown request id")
	}
	if inc := view(w, ops.Incomplete()); len(inc) != 0 {
		t.Fatalf("incomplete: %v", inc)
	}
	// Deleting it again moves nothing: the plan is empty.
	again := view(w, listings.DeleteFacts(owner.Of(w.alice), []id.ID{a.Asset}))
	p2, err := trash.DecideDelete(trash.DeleteFacts{Assets: again, NewID: func() id.ID { return id.Nth(1) }})
	if err != nil || !p2.Empty() {
		t.Fatalf("a trashed Asset deleted again: %+v, %v", p2, err)
	}
}

func TestBeginDeleteRefusals(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	b := w.photo(w.alice, w.r1)
	// A request id a row has.
	_, row, err := w.tryBeginDelete(owner.Of(w.alice), store.Actor{RequestID: "key-1", Name: "web:user:1"}, a.Asset)
	if err != nil || row.RequestID != "key-1" {
		t.Fatalf("first begin: %+v, %v", row, err)
	}
	if _, _, err := w.tryBeginDelete(owner.Of(w.alice), store.Actor{RequestID: "key-1"}, b.Asset); !errors.Is(err, trash.ErrRequestExists) || !trash.Refused(err) {
		t.Fatalf("the same request id again: %v", err)
	}
	// A purge between the View and the journal: the Asset is gone.
	plan, _, _ := func() (trash.DeletePlan, int, error) {
		facts := view(w, listings.DeleteFacts(owner.Of(w.alice), []id.ID{b.Asset}))
		p, err := trash.DecideDelete(trash.DeleteFacts{Assets: facts, DeletedAt: w.now, NewID: func() id.ID { return id.Nth(91) }})
		return p, 0, err
	}()
	w.run(func(tx db.Tx) error {
		if _, err := assetstoretest.Trash(tx, b); err != nil {
			return err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{b.Entry}})
		return err
	})
	if _, err := do(w, ops.BeginDelete(store.Actor{}, plan)); !errors.Is(err, trash.ErrAssetGone) || !trash.Refused(err) {
		t.Fatalf("an Asset purged since the View: %v", err)
	}
	if w.count("trash_operations", "request_id <> 'key-1'") != 0 {
		t.Fatal("a refused begin writes nothing")
	}
	// An empty plan has no journal.
	if _, err := do(w, ops.BeginDelete(store.Actor{}, trash.DeletePlan{})); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("an empty plan: %v", err)
	}
	if _, err := do(w, ops.BeginRestore(store.Actor{}, trash.RestorePayload{})); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("an empty restore: %v", err)
	}
}

// Amendment 051: a running Restore journal that names an entry refuses the
// begin of any Delete or Restore of it; a running Delete journal does not
// refuse another Delete (amendment 041).
func TestBeginRefusedByRunningRestore(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	w.trashed(owner.Of(w.alice), a.Asset)
	rp := w.restorePayload(owner.Of(w.alice), a.Asset)
	r1 := must(w, ops.BeginRestore(store.Actor{}, rp))
	if _, err := do(w, ops.BeginRestore(store.Actor{}, rp)); !errors.Is(err, trash.ErrJournalRunning) || !trash.Refused(err) {
		t.Fatalf("a second restore of the entry: %v", err)
	}
	// A Delete that names the same entry (as a plan made from stale facts would).
	plan := trash.DeletePlan{AssetIDs: []id.ID{a.Asset}, DeletedAt: w.now, Moves: []trash.TrashMove{{EntryID: a.Entry, AssetID: a.Asset, TrashID: id.Nth(99)}}}
	if _, err := do(w, ops.BeginDelete(store.Actor{}, plan)); !errors.Is(err, trash.ErrJournalRunning) {
		t.Fatalf("a delete of an entry a running restore names: %v", err)
	}
	// Once the restore settles, the entry is free again.
	must(w, ops.FailRestore(r1.OperationID, false, "filesystem", errors.New("move failed")))
	if got := view(w, ops.ByID(r1.OperationID)); got.Status != trash.StatusRolledBack || got.Error != "move failed" {
		t.Fatalf("failed restore: %+v", got)
	}
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'failed' AND failure_stage = 'filesystem'", r1.OperationID) != 1 {
		t.Fatal("the failure is audited with its stage")
	}
	must(w, ops.BeginRestore(store.Actor{}, rp))
	// A running Delete journal does not refuse a second Delete of other trash ids.
	b := w.photo(w.alice, w.r1)
	_, d1 := w.beginDelete(owner.Of(w.alice), b.Asset)
	_, d2, err := w.tryBeginDelete(owner.Of(w.alice), store.Actor{}, b.Asset)
	if err != nil || d1.OperationID == d2.OperationID {
		t.Fatalf("a second delete of the same asset while the first runs: %v", err)
	}
}

func (w *world) restorePayload(scope owner.Scope, assets ...id.ID) trash.RestorePayload {
	w.t.Helper()
	ids := trash.UniqueIDs(assets)
	trashed := view(w, listings.Restorable(scope, ids))
	plan, err := trash.DecideRestore(trash.RestoreFacts{Assets: ids, Trashed: trashed})
	if err != nil {
		w.t.Fatalf("decide restore: %v", err)
	}
	p := trash.RestorePayload{AssetIDs: plan.AssetIDs}
	for _, e := range plan.Entries {
		p.Moves = append(p.Moves, trash.RestoreMove{EntryID: e.Entry, RepositoryID: e.Repository, AssetID: e.Asset, TrashID: e.TrashID, OriginalPath: e.Path, RestoredPath: e.Path})
	}
	return p
}

func TestFailDelete(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1)
	b := w.photo(w.alice, w.r1)
	cause := errors.New("link failed")

	// E3: every moved file went back; the journal is rolled back and nothing
	// is committed trashed.
	_, row := w.beginDelete(owner.Of(w.alice), a.Asset)
	got := must(w, ops.FailDelete(store.FailDeleteIn{OperationID: row.OperationID, Failure: trash.AllRestored, Stage: "filesystem", Cause: cause}))
	if st, _ := got.TrashState(); st != trash.TrashOpRolledBack || got.Error != "link failed" || got.CompletedAt.IsZero() {
		t.Fatalf("rolled back: %+v", got)
	}
	if w.entry(a.Entry).State != asset.EntryPresent || view(w, ret.Get(a.Entry)) != nil || w.assetState(a.Asset) != asset.LifecycleActive {
		t.Fatal("a rolled back Delete leaves the Asset active with no retention row")
	}
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'failed' AND failure_stage = 'filesystem' AND details LIKE '%link failed%'", row.OperationID) != 1 {
		t.Fatal("audit of the failure")
	}
	if _, err := do(w, ops.FailDelete(store.FailDeleteIn{OperationID: row.OperationID, Failure: trash.AllRestored})); !trash.Refused(err) {
		t.Fatalf("a settled journal fails again: %v", err)
	}

	// E4: one file could not go back; it is committed trashed in the failure
	// transaction (amendment 042).
	plan, row := w.beginDelete(owner.Of(w.alice), b.Asset)
	if _, err := do(w, ops.FailDelete(store.FailDeleteIn{OperationID: row.OperationID, Failure: trash.SomeKept, Cause: cause})); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("a failure that kept some names them: %v", err)
	}
	if _, err := do(w, ops.FailDelete(store.FailDeleteIn{OperationID: row.OperationID, Failure: trash.AllRestored, Kept: w.keys(plan)})); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("kept files go with SomeKept only: %v", err)
	}
	got = must(w, ops.FailDelete(store.FailDeleteIn{OperationID: row.OperationID, Failure: trash.SomeKept, Kept: w.keys(plan), DeletedAt: plan.DeletedAt, Stage: "filesystem", Cause: cause}))
	if st, _ := got.TrashState(); st != trash.TrashOpRolledBack {
		t.Fatalf("state %v", st)
	}
	if w.entry(b.Entry).State != asset.EntryTrashed || view(w, ret.Get(b.Entry)) == nil || w.assetState(b.Asset) != asset.LifecycleTrashed {
		t.Fatal("the kept file is trashed")
	}

	// A row that is not a Delete.
	w.trashed(owner.Of(w.alice), a.Asset)
	rrow := must(w, ops.BeginRestore(store.Actor{}, w.restorePayload(owner.Of(w.alice), a.Asset)))
	if _, err := do(w, ops.FailDelete(store.FailDeleteIn{OperationID: rrow.OperationID, Failure: trash.AllRestored})); !errors.Is(err, trash.ErrInvalid) {
		t.Fatalf("a Restore journal given to FailDelete: %v", err)
	}
	if _, err := do(w, ops.FailRestore("00000000-0000-4000-8000-000000000999", false, "", nil)); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("unknown journal: %v", err)
	}
}

// A move whose entry vanished before the commit gets a trashed row bound by
// content (C1, amendment 019); one committed twice is recorded once.
func TestCommitTrashFallbackAndRecorded(t *testing.T) {
	w := newWorld(t)
	// Two entries of one Asset (a copy in the other Repository).
	a := w.named(w.alice, w.r1, "d/one.jpg", "same")
	b := w.named(w.alice, w.r2, "d/two.jpg", "same")
	if a.Asset != b.Asset {
		t.Fatal("the same content is one Asset")
	}
	plan, row := w.beginDelete(owner.Of(w.alice), a.Asset)
	if len(plan.Moves) != 2 {
		t.Fatalf("two files move: %+v", plan.Moves)
	}
	must(w, ops.Advance(row.OperationID))
	// A scan saw the first file vanish and dropped its entry (A7: the Asset has
	// another copy).
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.MarkMissing(tx, proof.MintAbsence(w.r1, "d/one.jpg", false), a.Entry, 0, asset.EntryOnA7VanishedDropped)
		return err
	})
	if !w.entryGone(a.Entry) {
		t.Fatal("the walk dropped the entry")
	}
	c := must(w, ops.CommitTrash(store.CommitTrashIn{OperationID: row.OperationID, By: trash.ByRun, Moves: w.keys(plan), DeletedAt: plan.DeletedAt}))
	if c.Trashed != 1 || c.Inserted != 1 || c.Files != 2 {
		t.Fatalf("commit %+v", c)
	}
	var moved trash.TrashMove
	for _, m := range plan.Moves {
		if m.EntryID == a.Entry {
			moved = m
		}
	}
	rows := view(w, listings.TrashedOf(owner.Of(w.alice), []id.ID{a.Asset}))
	if len(rows) != 2 {
		t.Fatalf("two trashed rows: %+v", rows)
	}
	found := false
	for _, r := range rows {
		if r.TrashID == moved.TrashID {
			found = true
			if r.Retention.Entry.IsZero() || r.Retention.Hold != "" || r.Path != "d/one.jpg" || r.Repository != w.r1 {
				t.Fatalf("fallback row %+v", r)
			}
		}
	}
	if !found {
		t.Fatal("the fallback row names the trash id of the move")
	}
	if w.count("trash_retention", "1 = 1") != 2 {
		t.Fatalf("two retention rows, got %d", w.count("trash_retention", "1 = 1"))
	}

	// A move an earlier transaction committed (the failure transaction of
	// amendment 042) is recorded by the recovery that completes its journal:
	// nothing is written for it, and the journal still completes.
	c2 := w.photo(w.alice, w.r1)
	plan, row = w.beginDelete(owner.Of(w.alice), c2.Asset)
	w.run(func(tx db.Tx) error {
		_, err := (assetstore.Entries{}).Trash(tx, assetstore.TrashCommit{Entry: c2.Entry, Asset: c2.Asset, Content: c2.Content, TrashID: plan.Moves[0].TrashID})
		return err
	})
	rec := must(w, ops.CommitTrash(store.CommitTrashIn{OperationID: row.OperationID, By: trash.ByRecover, Moves: w.keys(plan), DeletedAt: plan.DeletedAt, NotMoved: 0}))
	if rec.Recorded != 1 || rec.Trashed != 0 || rec.Inserted != 0 {
		t.Fatalf("recovery commit %+v", rec)
	}
	if view(w, ret.Get(c2.Entry)) != nil {
		t.Fatal("a recorded move writes no retention row")
	}
	if w.count("lifecycle_audit_events", "operation_id = ?1 AND result = 'recovered' AND details LIKE '%not_moved%'", row.OperationID) != 1 {
		t.Fatal("a recovery audits `recovered` with its counts")
	}
}
