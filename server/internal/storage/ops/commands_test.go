package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	storagestore "lumilio.dev/server/internal/storage/store"
)

func isUnavailable(err error, blocker policy.Blocker) bool {
	var u *policy.Unavailable
	if !errors.As(err, &u) {
		return false
	}
	for _, b := range u.Blockers {
		if b == blocker {
			return true
		}
	}
	return false
}

func TestRenameWritesTheMarkerThenTheCatalog(t *testing.T) {
	w := newWorld(t)
	got, err := w.svc.Rename(w.dl(), req("rename-1"), w.one, "Holiday")
	if err != nil {
		t.Fatalf("rename: %v", err)
	}
	if got.Repository.Name != "Holiday" || got.Receipt.Status != "completed" || got.Receipt.Replayed || got.Receipt.Kind != storage.KindRenameRepository {
		t.Fatalf("answer %+v", got)
	}
	if n := w.markerName(w.oneDir); n != "Holiday" {
		t.Fatalf("marker name %q", n)
	}
	if cfg := ops.DecodeConfig(w.repo(w.one).Config); cfg.Name != "Holiday" || cfg.ID != w.one.String() {
		t.Fatalf("cached config %+v", cfg)
	}
	if n := len(w.audit("rename_repository", "succeeded")); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
	// The same request id again is the same receipt, replayed, and writes nothing.
	again, err := w.svc.Rename(w.dl(), req("rename-1"), w.one, "Holiday")
	if err != nil || !again.Receipt.Replayed || again.Receipt.OperationID != got.Receipt.OperationID {
		t.Fatalf("replay %+v %v", again, err)
	}
	if j := w.journal("rename-1"); j == nil || j.OperationID != got.Receipt.OperationID {
		t.Fatalf("journal row %+v", j)
	}
	// The same id with another payload is a conflict, before any other check.
	if _, err := w.svc.Rename(w.dl(), req("rename-1"), w.one, "Other"); !errors.Is(err, storage.ErrLifecycleRequestConflict) {
		t.Fatalf("request-conflict: %v", err)
	}
}

func TestRenameRefusals(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.Rename(w.dl(), req("a"), w.one, " padded "); !errors.Is(err, ops.ErrInvalidName) {
		t.Errorf("invalid name: %v", err)
	}
	if _, err := w.svc.Rename(w.dl(), req("b"), id.Nth(77), "X"); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Errorf("unknown repository: %v", err)
	}
	if _, err := w.svc.Rename(w.dl(), req("c"), w.primary, "X"); !isUnavailable(err, policy.BlockerPrimaryProtected) {
		t.Errorf("primary: %v", err)
	}
	// An offline Repository (its tree gone, the row reconciled) cannot be renamed.
	if err := os.RemoveAll(w.oneDir); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachOffline {
		t.Fatalf("reachability %s", r.Reachability)
	}
	if _, err := w.svc.Rename(w.dl(), req("d"), w.one, "X"); !isUnavailable(err, policy.BlockerRepositoryOffline) {
		t.Errorf("offline: %v", err)
	}
	for _, k := range []string{"a", "b", "c", "d"} {
		if j := w.journal(k); j != nil {
			t.Errorf("a refusal before the journal wrote a row for %q", k)
		}
	}
}

// A marker that is not this Repository's is refused before the journal begins
// (DESIGN 6.8: request id, marker, then insert; legacy repo_manager.go:1390-1398),
// and it is not overwritten (INV-50): no row, no audit, and the key is reusable.
func TestRenameRefusesAMarkerOfAnotherIdentity(t *testing.T) {
	w := newWorld(t)
	other, err := repofs.NewRepoMarker(id.Nth(9), "Other", epoch, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(w.oneDir, other, w.one); err != nil {
		t.Fatal(err)
	}
	_, err = w.svc.Rename(w.dl(), req("x"), w.one, "Renamed")
	if !errors.Is(err, ops.ErrRepositoryIDMismatch) {
		t.Fatalf("rename over another identity: %v", err)
	}
	if n := w.markerName(w.oneDir); n != "Other" {
		t.Fatalf("marker %q", n)
	}
	if w.repo(w.one).Name != "One" {
		t.Fatal("the catalog name changed")
	}
	if j := w.journal("x"); j != nil {
		t.Fatalf("a refusal before the journal left a row: %+v", j)
	}
	if n := len(w.audit("", "")); n != 0 {
		t.Fatalf("%d audit rows", n)
	}
	// The key is reusable: once the marker is this Repository's again it renames.
	mine, err := repofs.NewRepoMarker(w.one, "One", epoch, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(w.oneDir, mine, id.Nth(9)); err != nil {
		t.Fatal(err)
	}
	if got, err := w.svc.Rename(w.dl(), req("x"), w.one, "Renamed"); err != nil || got.Receipt.Status != "completed" || got.Receipt.Replayed {
		t.Fatalf("the key after the refusal: %+v %v", got, err)
	}
}

// The audit event of a completed rename records the journal phase the row was
// settled from: filesystem_applied, as legacy repo_manager.go RenameRepository
// advances the phase after the marker write only and recordJournalAudit reads
// operation.Phase.
func TestRenameAuditJournalPhaseIsFilesystemApplied(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.Rename(w.dl(), req("ph"), w.one, "Renamed"); err != nil {
		t.Fatal(err)
	}
	evs := w.audit("rename_repository", "succeeded")
	if len(evs) != 1 || !strings.Contains(string(evs[0].DetailsJSON), `"journal_phase":"filesystem_applied"`) {
		t.Fatalf("audit %+v", evs)
	}
}

// The marker checks that precede the journal: a missing or corrupt marker leaves
// no row either.
func TestRenameMarkerRefusalsLeaveNoRow(t *testing.T) {
	w := newWorld(t)
	if err := os.Remove(filepath.Join(w.oneDir, repofs.RepoMarkerName)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Rename(w.dl(), req("m1"), w.one, "X"); !errors.Is(err, ops.ErrRepositoryMarkerInvalid) {
		t.Fatalf("no marker: %v", err)
	}
	if err := os.WriteFile(filepath.Join(w.oneDir, repofs.RepoMarkerName), []byte("{not a marker"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Rename(w.dl(), req("m2"), w.one, "X"); !errors.Is(err, ops.ErrRepositoryMarkerInvalid) {
		t.Fatalf("corrupt marker: %v", err)
	}
	if w.journal("m1") != nil || w.journal("m2") != nil || len(w.audit("", "")) != 0 {
		t.Fatal("a refusal before the journal wrote a row or an audit")
	}
}

// A catalog write that fails after the marker was written rolls the marker
// back to the previous one and settles the row rolled back (the old
// rollbackMarker).
func TestRenameRollsTheMarkerBackWhenTheCatalogRefuses(t *testing.T) {
	w := newWorld(t)
	failed := errors.New("catalog write refused")
	w.cat.failWrite = func(n int) error {
		// Writes: 1 begin, 2 save (plan), 3 the catalog update.
		if n == 3 {
			return failed
		}
		return nil
	}
	_, err := w.svc.Rename(w.dl(), req("rb"), w.one, "Renamed")
	if !errors.Is(err, failed) {
		t.Fatalf("rename: %v", err)
	}
	w.cat.failWrite = nil
	if n := w.markerName(w.oneDir); n != "One" {
		t.Fatalf("the marker was not rolled back: %q", n)
	}
	if w.repo(w.one).Name != "One" {
		t.Fatal("the catalog name changed")
	}
	if j := w.journal("rb"); j == nil || j.Status != "rolled_back" {
		t.Fatalf("rolled back row: %+v", j)
	}
	// The retry of the same key answers the failure, never a second mutation.
	if _, err := w.svc.Rename(w.dl(), req("rb"), w.one, "Renamed"); !errors.Is(err, ops.ErrLifecycleOperationFailed) {
		t.Fatalf("retry of a failed command: %v", err)
	}
}

// A crash after the marker was written and before the catalog commit: the next
// retry of the request id recovers the row by the decision table (roll forward)
// and answers its receipt (amendment 046).
func TestRenameCrashAfterTheMarkerRollsForward(t *testing.T) {
	w := newWorld(t)
	stop := errors.New("process died")
	w.cat.failWrite = func(n int) error {
		if n >= 3 { // everything from the catalog update on is lost
			return stop
		}
		return nil
	}
	if _, err := w.svc.Rename(w.dl(), req("crash"), w.one, "Crashed"); err == nil {
		t.Fatal("rename succeeded with its catalog writes refused")
	}
	// Lost writes: the undo and the failure write were refused too, so the row is still running.
	if j := w.journal("crash"); j == nil || j.Status != "running" {
		t.Fatalf("running row: %+v", j)
	}
	w.cat.failWrite = nil
	// The undo put the old marker back before the failure write was lost: the
	// disk says "One", the row is running at its planned phase.
	if got := w.markerName(w.oneDir); got != "One" {
		t.Fatalf("marker %q before recovery", got)
	}
	// Startup recovery rolls the rename forward: the new name is written to the
	// marker, then to the catalog (lifecycle-operation, "rename_repository").
	w.restart()
	if err := w.svc.Recover(w.dl()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if w.incomplete() != 0 {
		t.Fatalf("recovery left a running row")
	}
	if got, cat := w.markerName(w.oneDir), w.repo(w.one).Name; got != "Crashed" || cat != "Crashed" {
		t.Fatalf("marker %q, catalog %q, want both Crashed", got, cat)
	}
	if j := w.journal("crash"); j == nil || j.Status != "completed" {
		t.Fatalf("row %+v", j)
	}
}

// A retry of a request id whose row is still running is answered by its recovery
// (amendment 046), not refused by the journal it is itself (DESIGN 6.8, "The
// request id first").
func TestRenameRetryOfARunningRowIsRecoveredThenAnswered(t *testing.T) {
	w := newWorld(t)
	stop := errors.New("process died")
	w.cat.failWrite = func(n int) error {
		if n >= 4 {
			return stop
		}
		return nil
	}
	if _, err := w.svc.Rename(w.dl(), req("again"), w.one, "Again"); err == nil {
		t.Fatal("rename succeeded")
	}
	w.cat.failWrite = nil
	if j := w.journal("again"); j == nil || j.Status != "running" {
		t.Fatalf("running row: %+v", j)
	}
	got, err := w.svc.Rename(w.dl(), req("again"), w.one, "Again")
	if err != nil {
		t.Fatalf("the retry of a running row: %v", err)
	}
	if got.Receipt.Status != "completed" || !got.Receipt.Replayed || got.Repository.Name != "Again" || w.markerName(w.oneDir) != "Again" {
		t.Fatalf("answer %+v marker %q", got, w.markerName(w.oneDir))
	}
	// Another name under the key is a conflict, whatever the row is.
	if _, err := w.svc.Rename(w.dl(), req("again"), w.one, "Other"); !errors.Is(err, storage.ErrLifecycleRequestConflict) {
		t.Fatalf("another name under the key: %v", err)
	}
}

func TestDetachRemovesTheRegistrationAndKeepsEveryFile(t *testing.T) {
	w := newWorld(t)
	repofstest.Snapshot(t, w.oneDir) // the tree exists
	before := repofstest.Snapshot(t, w.oneDir)
	if _, err := w.svc.DetachRepository(w.dl(), req("d0"), w.one, "Wrong"); !errors.Is(err, ops.ErrConfirmationMismatch) {
		t.Fatalf("a wrong confirmation: %v", err)
	}
	if w.gone(w.one) {
		t.Fatal("detached on a wrong confirmation")
	}
	rc, err := w.svc.DetachRepository(w.dl(), req("d1"), w.one, "One")
	if err != nil {
		t.Fatalf("detach: %v", err)
	}
	if rc.Status != "completed" || rc.Replayed || rc.Kind != storage.KindDetachRepository {
		t.Fatalf("receipt %+v", rc)
	}
	if !w.gone(w.one) {
		t.Fatal("the row stays")
	}
	after := repofstest.Snapshot(t, w.oneDir)
	if len(before) != len(after) {
		t.Fatalf("the tree changed: %d entries before, %d after", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("%s changed", k)
		}
	}
	// A retry finds no row and the journal answers it; another Repository under the key conflicts.
	again, err := w.svc.DetachRepository(w.dl(), req("d1"), w.one, "One")
	if err != nil || !again.Replayed || again.OperationID != rc.OperationID {
		t.Fatalf("replay %+v %v", again, err)
	}
	// The request id first (legacy: repo_manager.go:938-942): the key's row answers
	// before the primary's protection is read.
	if _, err := w.svc.DetachRepository(w.dl(), req("d1"), w.primary, "Primary"); !errors.Is(err, storage.ErrLifecycleRequestConflict) {
		t.Fatalf("the key reused for another repository: %v", err)
	}
	// With the row gone, a retry that is not a replay of this detach is a
	// missing Repository, whatever the journal says (legacy: any replay error).
	if _, err := w.svc.DetachRepository(w.dl(), req("d1"), id.Nth(4321), "x"); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Fatalf("the key reused for another, gone repository: %v", err)
	}
	if n := len(w.audit("remove_repository", "")); n != 1 {
		t.Fatalf("%d removal audit rows", n)
	}
}

func TestDetachRefusesThePrimaryAndAnUnknownRepository(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.DetachRepository(w.dl(), req("p"), w.primary, "Primary"); !isUnavailable(err, policy.BlockerPrimaryProtected) {
		t.Fatalf("primary: %v", err)
	}
	if _, err := w.svc.DetachRepository(w.dl(), req("u"), id.Nth(88), "x"); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Fatalf("unknown: %v", err)
	}
}

// The detach is interrupted after its maintenance began and before its catalog
// commit: recovery releases the maintenance and rolls the row back, and the
// Repository is then reconciled from its disk (never left `maintenance`).
func TestDetachInterruptedBeforeTheCommitIsRolledBack(t *testing.T) {
	w := newWorld(t)
	stop := errors.New("process died")
	w.cat.failWrite = func(n int) error {
		// 1 begin, 2 save(plan), 3 maintenance, 4 advance, 5 removal. From the removal on, nothing lands.
		if n >= 5 {
			return stop
		}
		return nil
	}
	if _, err := w.svc.DetachRepository(w.dl(), req("crash"), w.one, "One"); err == nil {
		t.Fatal("detach succeeded")
	}
	w.cat.failWrite = nil
	if r := w.repo(w.one); r.Reachability != storage.ReachMaintenance {
		t.Fatalf("reachability %s, want the maintenance the dead command left", r.Reachability)
	}
	// Every action on the target is refused while its journal is open.
	if _, err := w.svc.Rename(w.dl(), req("r"), w.one, "X"); !isUnavailable(err, policy.BlockerMaintenance) {
		t.Fatalf("rename during the open journal: %v", err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle {
		t.Fatalf("after the pass: %s / %s", r.Reachability, r.Activity)
	}
	if j := w.journal("crash"); j == nil || j.Status != "rolled_back" {
		t.Fatalf("rolled back row: %+v", j)
	}
	if n := len(w.audit("", "recovered")); n != 1 {
		t.Fatalf("recovered audit rows: %d", n)
	}
}

// The lease holder reconciles again in the same pass after it released a
// maintenance flag no journal owns: a tree that is gone reads offline at the
// end of the pass, never `active` (amendment 086).
func TestReconcileReleasesAnOrphanedMaintenanceAndReadsTheDiskAgain(t *testing.T) {
	w := newWorld(t)
	if _, err := catalogtest.Write(t, w.d, storagestore.Repositories{}.BeginMaintenance(w.one)); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(w.oneDir); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachOffline || r.Activity != storage.ActivityIdle {
		t.Fatalf("after one pass: %s / %s, want offline / idle", r.Reachability, r.Activity)
	}
}

func TestReconcileFollowsTheDisk(t *testing.T) {
	w := newWorld(t)
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachActive {
		t.Fatalf("steady state: %s", r.Reachability)
	}
	// Identity error: another Repository's marker at the path.
	other, _ := repofs.NewRepoMarker(id.Nth(9), "Other", epoch, "", "")
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(w.oneDir, other, w.one); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachIdentityError {
		t.Fatalf("other identity: %s", r.Reachability)
	}
	// Positively absent: offline. Back again: the marker is the authority for the name.
	if err := os.RemoveAll(w.oneDir); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachOffline {
		t.Fatalf("absent: %s", r.Reachability)
	}
	if err := os.MkdirAll(w.oneDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.Init(w.oneDir); err != nil {
		t.Fatal(err)
	}
	back, _ := repofs.NewRepoMarker(w.one, "Renamed on disk", epoch, "", "")
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(w.oneDir, back, id.ID{}); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachActive || r.Name != "Renamed on disk" {
		t.Fatalf("back online: %s %q", r.Reachability, r.Name)
	}
}

func TestReconcileLocations(t *testing.T) {
	w := newWorld(t)
	status := func() storage.LocationStatus {
		f, err := catalogtest.Read(t, w.d, storagestore.Locations{}.ByID(w.loc))
		if err != nil || !f.Found {
			t.Fatalf("location: %v", err)
		}
		return f.Location.Status
	}
	if err := os.Remove(filepath.Join(w.root, repofs.RootMarkerName)); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	if got := status(); got != storage.LocationStatusError {
		t.Fatalf("a root without a marker: %s", got)
	}
}

func TestAdmitMintsOnlyForAWritableActiveRepository(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.Admit(nil, w.dl(), w.one, 1); err != nil {
		t.Fatalf("admit: %v", err)
	}
	if _, err := w.svc.Admit(nil, w.dl(), id.Nth(5), 1); !errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Fatalf("unknown: %v", err)
	}
	if err := os.RemoveAll(w.oneDir); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.svc.Admit(nil, w.dl(), w.one, 1); !errors.Is(err, storage.ErrRepositoryOffline) {
		t.Fatalf("offline: %v", err)
	}
}

// A retry of a detach whose row is still running recovers it under the lease and
// answers what recovery settled: it was interrupted before its catalog commit, so
// the retry of the key is answered `failed` (lifecycle-operation, `begin` of a
// running row), not refused by the Repository's own journal.
func TestDetachRetryOfARunningRowIsRecoveredThenAnswered(t *testing.T) {
	w := newWorld(t)
	stop := errors.New("process died")
	w.cat.failWrite = func(n int) error {
		if n >= 5 {
			return stop
		}
		return nil
	}
	if _, err := w.svc.DetachRepository(w.dl(), req("crash"), w.one, "One"); err == nil {
		t.Fatal("detach succeeded")
	}
	w.cat.failWrite = nil
	if _, err := w.svc.DetachRepository(w.dl(), req("crash"), w.one, "One"); !errors.Is(err, ops.ErrLifecycleOperationFailed) {
		t.Fatalf("the retry of a running row: %v", err)
	}
	if j := w.journal("crash"); j == nil || j.Status != "rolled_back" {
		t.Fatalf("row %+v", j)
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachActive {
		t.Fatalf("the maintenance the dead command left is released: %s", r.Reachability)
	}
}

// A detach whose catalog commit landed but whose completion was lost is
// recovered by the retry of its key and replayed, though its Repository is gone.
func TestDetachRetryAfterALostCompletionReplays(t *testing.T) {
	w := newWorld(t)
	stop := errors.New("process died")
	w.cat.failWrite = func(n int) error {
		if n >= 6 { // 1 begin, 2 save, 3 maintenance, 4 advance, 5 removal, 6 advance
			return stop
		}
		return nil
	}
	if _, err := w.svc.DetachRepository(w.dl(), req("lost"), w.one, "One"); err == nil {
		t.Fatal("detach succeeded")
	}
	w.cat.failWrite = nil
	if !w.gone(w.one) {
		t.Fatal("the removal did not land")
	}
	got, err := w.svc.DetachRepository(w.dl(), req("lost"), w.one, "One")
	if err != nil || !got.Replayed || got.Status != "completed" {
		t.Fatalf("replay %+v %v", got, err)
	}
}
