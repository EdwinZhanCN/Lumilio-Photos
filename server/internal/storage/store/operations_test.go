package store_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

func begin(t *testing.T, d *catalogtest.DB, request, kind, payload string) store.Began {
	t.Helper()
	return write(t, d, ops.Begin(store.BeginRequest{RequestID: request, Kind: kind, Payload: json.RawMessage(payload),
		Actor: "web:admin", TargetType: "repository", TargetID: "target-1"}))
}

func TestBeginLooksTheRequestIDUpFirst(t *testing.T) {
	d := open(t)
	b := begin(t, d, "req-1", storage.KindOpenRepository, `{"path":"/data/a"}`)
	if b.Replay || b.Row.Status != "running" || b.Row.Phase != "prepared" || b.Row.PayloadHash != storage.PayloadHash([]byte(`{"path":"/data/a"}`)) {
		t.Fatalf("begin = %+v", b.Row)
	}
	// The same request, kind and payload is a replay of the same row.
	again := begin(t, d, "req-1", storage.KindOpenRepository, `{"path":"/data/a"}`)
	if !again.Replay || again.Row.OperationID != b.Row.OperationID {
		t.Fatalf("replay = %+v", again)
	}
	// Another payload or another kind under the id is a conflict, and writes nothing.
	for _, c := range [][2]string{{storage.KindOpenRepository, `{"path":"/data/b"}`}, {storage.KindDetachRepository, `{"path":"/data/a"}`}} {
		writeErr(t, d, ops.Begin(store.BeginRequest{RequestID: "req-1", Kind: c[0], Payload: json.RawMessage(c[1]), TargetType: "repository"}), storage.ErrLifecycleRequestConflict)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM storage_operations"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	// Even a completed row answers its replay (the request id first, 6.8).
	write(t, d, ops.Complete(b.Row.OperationID, json.RawMessage(`{"repository_id":"r"}`), false))
	done := begin(t, d, "req-1", storage.KindOpenRepository, `{"path":"/data/a"}`)
	if !done.Replay || done.Row.Status != "completed" || string(done.Row.Result) != `{"repository_id":"r"}` {
		t.Fatalf("replay of a completed row = %+v", done.Row)
	}
	// A request id is made when none is given; a trade kind and a bad payload are refused.
	if made := write(t, d, ops.Begin(store.BeginRequest{Kind: storage.KindRenameRepository, Payload: json.RawMessage(`{}`), TargetType: "repository"})); made.Row.RequestID == "" {
		t.Fatal("no request id was made")
	}
	for _, bad := range []store.BeginRequest{
		{Kind: "trash_assets", Payload: json.RawMessage(`{}`), TargetType: "asset"},
		{Kind: storage.KindRenameRepository, Payload: json.RawMessage(`nope`), TargetType: "repository"},
		{Kind: storage.KindRenameRepository, TargetType: "repository"},
	} {
		if _, err := catalogtest.Write(t, d, ops.Begin(bad)); err == nil {
			t.Fatalf("begin of %+v was accepted", bad)
		}
	}
}

func TestAdvanceNeverGoesBack(t *testing.T) {
	d := open(t)
	b := begin(t, d, "r", storage.KindCreateRepository, `{}`)
	opID := b.Row.OperationID
	write(t, d, ops.Save(opID, json.RawMessage(`{"plan":1}`)))
	write(t, d, ops.Advance(opID, storage.PhaseFilesystemApplied, json.RawMessage(`{"fs":1}`)))
	row := read(t, d, ops.ByID(opID)).Row
	if row.Phase != "filesystem_applied" || string(row.State) != `{"fs":1}` {
		t.Fatalf("row = %+v", row)
	}
	writeErr(t, d, ops.Advance(opID, storage.PhasePrepared, nil), storage.ErrLifecycleOperationSettled)
	write(t, d, ops.Advance(opID, storage.PhaseCatalogCommitted, nil))
	if _, err := catalogtest.Write(t, d, ops.Advance(opID, "bogus", nil)); err == nil {
		t.Fatal("a phase outside the table was accepted")
	}
	write(t, d, ops.Complete(opID, nil, false))
	// A settled row takes no write.
	writeErr(t, d, ops.Save(opID, nil), storage.ErrLifecycleOperationSettled)
	writeErr(t, d, ops.Advance(opID, storage.PhaseCatalogCommitted, nil), storage.ErrLifecycleOperationSettled)
	writeErr(t, d, ops.Complete(opID, nil, false), storage.ErrLifecycleOperationSettled)
	writeErr(t, d, ops.Save("00000000-0000-4000-8000-00000000ffff", nil), storage.ErrLifecycleOperationNotFound)
}

func auditCount(t *testing.T, d *catalogtest.DB, result string) int64 {
	return count(t, d, "SELECT COUNT(*) FROM lifecycle_audit_events WHERE result = ?1", result)
}

func TestSettlingWritesTheAuditInTheSameTransaction(t *testing.T) {
	d := open(t)
	a := begin(t, d, "a", storage.KindCreateRepository, `{"path":"/p","risk_confirmation":true}`)
	write(t, d, ops.Complete(a.Row.OperationID, json.RawMessage(`{"ok":true}`), false))
	b := begin(t, d, "b", storage.KindReconnectRepository, `{"old_path":"/o","new_path":"/n","confirmation_type":"update_location"}`)
	write(t, d, ops.Fail(b.Row.OperationID, nil, errors.New("boom"), false))
	c := begin(t, d, "c", storage.KindRegisterRepositoryCopy, `{"path":"/c"}`)
	write(t, d, ops.Complete(c.Row.OperationID, nil, true))
	e := begin(t, d, "e", storage.KindRenameRepository, `{}`)
	write(t, d, ops.Advance(e.Row.OperationID, storage.PhaseFilesystemApplied, nil))
	write(t, d, ops.Fail(e.Row.OperationID, nil, errors.New("late"), true))
	if auditCount(t, d, "succeeded") != 1 || auditCount(t, d, "failed") != 1 || auditCount(t, d, "recovered") != 2 {
		t.Fatalf("audit: succeeded=%d failed=%d recovered=%d", auditCount(t, d, "succeeded"), auditCount(t, d, "failed"), auditCount(t, d, "recovered"))
	}
	rows := read(t, d, audit.List(store.Filter{TargetType: "repository", TargetID: "target-1"}))
	byAction := map[string]storage.AuditRecord{}
	for _, r := range rows {
		byAction[r.Action+"/"+r.Result] = r
	}
	if r := byAction["create_repository/succeeded"]; r.ConfirmationType != "storage_risk" || r.NewPath != "/p" || r.OperationID != a.Row.OperationID || r.RequestID != "a" {
		t.Fatalf("create audit = %+v", r)
	}
	if r := byAction["reconnect_repository/failed"]; r.ConfirmationType != "update_location" || r.OldPath != "/o" || r.NewPath != "/n" || r.FailureStage != "failed" {
		t.Fatalf("reconnect audit = %+v", r)
	}
	if r := byAction["register_repository_copy/recovered"]; r.ConfirmationType != "independent_identity" || r.Source != "recovery" {
		t.Fatalf("copy audit = %+v", r)
	}
	// A fail of a settled row is left alone: no second row, no audit.
	write(t, d, ops.Fail(a.Row.OperationID, nil, errors.New("again"), false))
	write(t, d, ops.Fail(b.Row.OperationID, nil, errors.New("again"), false))
	if auditCount(t, d, "failed") != 1 {
		t.Fatal("a fail of a settled row wrote an audit row")
	}
	if got := read(t, d, ops.ByID(a.Row.OperationID)).Row; got.Status != "completed" {
		t.Fatalf("a fail changed a completed row: %s", got.Status)
	}
}

func TestUndoFailedIsTheRollbackRequiredState(t *testing.T) {
	d := open(t)
	b := begin(t, d, "u", storage.KindCreateRepository, `{}`)
	opID := b.Row.OperationID
	write(t, d, ops.Advance(opID, storage.PhaseFilesystemApplied, nil))
	write(t, d, ops.UndoFailed(opID, "filesystem_applied", json.RawMessage(`{"s":1}`), errors.New("undo broke"), false))
	row := read(t, d, ops.ByID(opID)).Row
	if row.Status != "failed" || row.Phase != "rollback_required" || row.UndoStep != "filesystem_applied" || row.Error != "undo broke" {
		t.Fatalf("row = %+v", row)
	}
	// Recovery owns it: it is listed with the running rows, oldest first.
	running := begin(t, d, "v", storage.KindRenameRepository, `{}`)
	inc := read(t, d, ops.Incomplete())
	if len(inc) != 2 || inc[0].OperationID != opID || inc[1].OperationID != running.Row.OperationID {
		t.Fatalf("Incomplete = %v", inc)
	}
	// A Run's Fail leaves it alone; the retried undo's recovered Fail settles it.
	write(t, d, ops.Fail(opID, nil, errors.New("x"), false))
	if got := read(t, d, ops.ByID(opID)).Row; got.Phase != "rollback_required" {
		t.Fatalf("a Run settled an undo-pending row: %+v", got)
	}
	// The same state again with the new step (from a row already there).
	write(t, d, ops.UndoFailed(opID, "catalog_committed", nil, errors.New("again"), true))
	if got := read(t, d, ops.ByID(opID)).Row; got.UndoStep != "catalog_committed" {
		t.Fatalf("step = %s", got.UndoStep)
	}
	// One rollback_required audit per operation, however often the undo fails.
	write(t, d, ops.UndoFailed(opID, "filesystem_applied", nil, errors.New("third"), false))
	if n := count(t, d, "SELECT COUNT(*) FROM lifecycle_audit_events WHERE result = 'failed' AND failure_stage = 'rollback_required'"); n != 1 {
		t.Fatalf("%d rollback_required audits after repeated UndoFailed", n)
	}
	write(t, d, ops.Fail(opID, nil, errors.New("undone"), true))
	if got := read(t, d, ops.ByID(opID)).Row; got.Status != "rolled_back" || got.Phase != "failed" || got.UndoStep != "" {
		t.Fatalf("after recovery = %+v", got)
	}
	if auditCount(t, d, "recovered") != 1 {
		t.Fatal("recovered audit missing")
	}
	// A completed row is not undone.
	c := begin(t, d, "w", storage.KindRenameRepository, `{}`)
	write(t, d, ops.Complete(c.Row.OperationID, nil, false))
	write(t, d, ops.UndoFailed(c.Row.OperationID, "filesystem_applied", nil, errors.New("x"), false))
	if got := read(t, d, ops.ByID(c.Row.OperationID)).Row; got.Status != "completed" {
		t.Fatalf("UndoFailed changed a completed row: %s", got.Status)
	}
}

// A recovery's undo failure is audited `recovered` / `recovery` once, from
// running; its retry writes none; a Run's UndoFailed over
// failed / rollback_required writes nothing.
func TestUndoFailedByRecoveryAuditsRecovered(t *testing.T) {
	d := open(t)
	b := begin(t, d, "ur", storage.KindCreateRepository, `{}`)
	opID := b.Row.OperationID
	write(t, d, ops.Advance(opID, storage.PhaseFilesystemApplied, nil))
	write(t, d, ops.UndoFailed(opID, storage.PhaseFilesystemApplied, nil, errors.New("one"), true))
	if got := read(t, d, ops.ByID(opID)).Row; got.Status != "failed" || got.Phase != "rollback_required" || got.UndoStep != storage.PhaseFilesystemApplied {
		t.Fatalf("row = %+v", got)
	}
	q := "SELECT COUNT(*) FROM lifecycle_audit_events WHERE operation_id = ?1 AND result = 'recovered' AND source = 'recovery' AND failure_stage = 'rollback_required'"
	if n := count(t, d, q, opID); n != 1 {
		t.Fatalf("%d recovered/recovery audits", n)
	}
	write(t, d, ops.UndoFailed(opID, storage.PhaseCatalogCommitted, nil, errors.New("two"), true))
	if got := read(t, d, ops.ByID(opID)).Row; got.UndoStep != storage.PhaseCatalogCommitted || got.Error != "two" {
		t.Fatalf("retry row = %+v", got)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM lifecycle_audit_events WHERE operation_id = ?1", opID); n != 1 {
		t.Fatalf("%d audits for the operation after the retry", n)
	}
	before := read(t, d, ops.ByID(opID)).Row
	write(t, d, ops.UndoFailed(opID, storage.PhaseFilesystemApplied, nil, errors.New("run"), false))
	if got := read(t, d, ops.ByID(opID)).Row; fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", before) {
		t.Fatalf("a Run's UndoFailed wrote over failed/rollback_required: %+v", got)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM lifecycle_audit_events WHERE operation_id = ?1", opID); n != 1 {
		t.Fatalf("%d audits after a Run's UndoFailed", n)
	}
}

func beginAt(t *testing.T, d *catalogtest.DB, request, kind, target string) store.Began {
	t.Helper()
	return write(t, d, ops.Begin(store.BeginRequest{RequestID: request, Kind: kind, Payload: json.RawMessage(`{}`),
		Actor: "web:admin", TargetType: "repository", TargetID: target}))
}

func TestPendingInitialScansNeedTheirRepository(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	gone := beginAt(t, d, "g", storage.KindOpenRepository, r.ID.String())
	write(t, d, ops.Complete(gone.Row.OperationID, json.RawMessage(`{}`), false))
	if got := read(t, d, ops.PendingInitialScans()); len(got) != 1 {
		t.Fatalf("pending = %v", got)
	}
	write(t, d, repos.BeginMaintenance(r.ID))
	if _, err := catalogtestWrite(t, d, func(tx dbTx) (struct{}, error) { return struct{}{}, store.DeleteRepository(tx, r.ID) }); err != nil {
		t.Fatal(err)
	}
	if got := read(t, d, ops.PendingInitialScans()); len(got) != 0 {
		t.Fatalf("a detached Repository's scan is pending: %v", got)
	}
	none := write(t, d, ops.Begin(store.BeginRequest{RequestID: "n", Kind: storage.KindOpenRepository, Payload: json.RawMessage(`{}`), Actor: "web:admin", TargetType: "repository"}))
	write(t, d, ops.Complete(none.Row.OperationID, json.RawMessage(`{}`), false))
	if got := read(t, d, ops.PendingInitialScans()); len(got) != 0 {
		t.Fatalf("a row with no target is pending: %v", got)
	}
}

func TestInitialScanHandoff(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	b := beginAt(t, d, "o", storage.KindOpenRepository, id.Nth(2001).String())
	writeErr(t, d, ops.PatchInitialScanQueued(b.Row.OperationID), storage.ErrLifecycleOperationSettled)
	write(t, d, ops.Complete(b.Row.OperationID, json.RawMessage(`{"repository_id":"r"}`), false))
	other := beginAt(t, d, "p", storage.KindRenameRepository, id.Nth(2001).String())
	write(t, d, ops.Complete(other.Row.OperationID, json.RawMessage(`{}`), false))
	if got := read(t, d, ops.PendingInitialScans()); len(got) != 1 || got[0].OperationID != b.Row.OperationID {
		t.Fatalf("pending = %v", got)
	}
	write(t, d, ops.PatchInitialScanQueued(b.Row.OperationID))
	if got := read(t, d, ops.PendingInitialScans()); len(got) != 0 {
		t.Fatalf("pending after the handoff = %v", got)
	}
	row := read(t, d, ops.ByID(b.Row.OperationID)).Row
	if string(row.Result) != `{"repository_id":"r","initial_scan_queued":true}` {
		t.Fatalf("result = %s", row.Result)
	}
}

// The writes are the interface of DESIGN 6.8 (internal/journal may not be
// imported by a store's tests, so storage-svc's adapter carries the Run and
// Recover tests): a step list drives them as Run does, and a fresh reader that
// holds nothing but the catalog finds the row where each crash left it.
func TestStepListWritesReachTheMachinesStates(t *testing.T) {
	d := open(t)
	b := begin(t, d, "steps", storage.KindCreateRepository, `{"path":"/j"}`)
	opID := b.Row.OperationID
	phases := []string{storage.PhaseFilesystemApplied, storage.PhaseCatalogCommitted}
	for i, phase := range phases {
		write(t, d, ops.Save(opID, json.RawMessage(`{"plan":true}`))) // Plan, then Save: the phase does not move
		if got := read(t, d, ops.ByID(opID)).Row; got.Status != "running" || got.Phase != previous(i, phases) {
			t.Fatalf("after the save of step %d: %+v", i, got)
		}
		write(t, d, ops.Advance(opID, phase, json.RawMessage(`{"done":"`+phase+`"}`)))
		if got := read(t, d, ops.ByID(opID)).Row; got.Phase != phase || string(got.State) != `{"done":"`+phase+`"}` {
			t.Fatalf("after step %d: %+v", i, got)
		}
	}
	write(t, d, ops.Complete(opID, json.RawMessage(`{"repository_id":"r"}`), false))
	if got := read(t, d, ops.ByID(opID)).Row; got.Status != "completed" || got.Phase != "completed" {
		t.Fatalf("completed = %+v", got)
	}
	if auditCount(t, d, "succeeded") != 1 {
		t.Fatal("no success audit")
	}
}

func previous(i int, phases []string) string {
	if i == 0 {
		return storage.PhasePrepared
	}
	return phases[i-1]
}

// A failure after a step unwinds and settles `rolled_back / failed`; a failed
// undo is `failed / rollback_required` and recovery settles it with ByRecover.
func TestStepListFailureAndUndoFailure(t *testing.T) {
	d := open(t)
	b := begin(t, d, "fail", storage.KindCreateRepository, `{}`)
	write(t, d, ops.Advance(b.Row.OperationID, storage.PhaseFilesystemApplied, nil))
	write(t, d, ops.Fail(b.Row.OperationID, json.RawMessage(`{"undone":true}`), errors.New("do failed"), false))
	row := read(t, d, ops.ByID(b.Row.OperationID)).Row
	if row.Status != "rolled_back" || row.Phase != "failed" || row.Error != "do failed" || string(row.State) != `{"undone":true}` {
		t.Fatalf("row = %+v", row)
	}
	if auditCount(t, d, "failed") != 1 {
		t.Fatal("no failure audit")
	}
	u := begin(t, d, "undo", storage.KindCreateRepository, `{}`)
	write(t, d, ops.Advance(u.Row.OperationID, storage.PhaseFilesystemApplied, nil))
	write(t, d, ops.UndoFailed(u.Row.OperationID, storage.PhaseFilesystemApplied, nil, errors.New("undo failed"), false))
	if got := read(t, d, ops.Incomplete()); len(got) != 1 || got[0].UndoStep != storage.PhaseFilesystemApplied {
		t.Fatalf("Incomplete = %v", got)
	}
	write(t, d, ops.Fail(u.Row.OperationID, nil, errors.New("undone"), true))
	if got := read(t, d, ops.Incomplete()); len(got) != 0 {
		t.Fatalf("Incomplete after recovery = %v", got)
	}
	if auditCount(t, d, "recovered") != 1 {
		t.Fatal("no recovered audit")
	}
}
