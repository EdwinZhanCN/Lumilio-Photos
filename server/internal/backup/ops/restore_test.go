package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/statefs"
)

// A restore end to end: the command stages and accepts it, the restart is
// asked once its answer is out, the apply installs the backup and keeps the
// previous catalog and a restore point, and the completion clears the rest.
func TestRestoreRoundTrip(t *testing.T) {
	r, name, op := stagedRig(t)
	if op.Status != backup.OperationRestartRequested || op.BackupName != name || op.CompletedAt != nil {
		t.Fatalf("accepted %+v", op)
	}
	if m := r.marker(); m.State != "staged" || m.OperationID != op.ID {
		t.Fatalf("marker %+v", m)
	}
	if err := r.svc.Restart(op.ID); err != nil || r.restarts != 1 {
		t.Fatalf("restart: %v, %d", err, r.restarts)
	}

	res := ops.NewRestorer(r.clk, nil)
	applied, err := res.Apply(r.dl(), r.live)
	if err != nil || !applied {
		t.Fatalf("apply: %v, %v", applied, err)
	}
	if r.pendingIn(r.live) != 1 || r.pendingIn(r.live+".restore-previous") != 2 || r.present(".restore-staged") {
		t.Fatalf("layout after apply")
	}
	if m := r.marker(); m.State != "verified" || !strings.HasPrefix(filepath.Base(m.RestorePoint), statefs.RestorePointPrefix) {
		t.Fatalf("marker %+v", m)
	}
	rps := r.restorePoints()
	if len(rps) != 1 || r.pendingIn(filepath.Join(r.backups, rps[0])) != 2 {
		t.Fatalf("restore points %v", rps)
	}
	if r.status() != "verifying" {
		t.Fatalf("status %q", r.status())
	}

	if err := res.Complete(r.dl(), r.live, r.d.Reader()); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if r.marker().State != "" || r.present(".restore-previous") || r.present(".restore-staged") {
		t.Errorf("leftovers after completion")
	}
	got, err := r.svc.Operation(op.ID)
	if err != nil || got.Status != backup.OperationCompleted || got.CompletedAt == nil || got.RestorePoint != rps[0] {
		t.Errorf("operation %+v, %v", got, err)
	}
	if latest, err := r.svc.Latest(); err != nil || latest.ID != op.ID {
		t.Errorf("latest %+v, %v", latest, err)
	}
	// The next start has nothing to apply.
	if applied, err := res.Apply(r.dl(), r.live); applied || err != nil {
		t.Errorf("second apply: %v, %v", applied, err)
	}
}

// The refusals of a Restore come in the old order, each before any write
// (system/backup.go:148-163, restore.go:111-125): the name, the snapshot's
// stat, another Restore command, the restart hook, the snapshot's
// validation, the marker, then a leftover artifact.
func TestRestoreRefusalsInTheOldOrder(t *testing.T) {
	r := newRig(t)
	name := r.backup()
	r.activate()
	missing := statefs.SnapshotName(epoch.Add(-time.Hour))
	noWrite := func(t *testing.T) {
		t.Helper()
		if r.marker().State != "" || r.record() != nil {
			t.Errorf("a refusal wrote: marker %+v record %v", r.marker(), r.record())
		}
	}

	if _, err := r.svc.Restore(r.dl(), "../"+name); !errors.Is(err, backup.ErrInvalidName) {
		t.Errorf("name: %v", err)
	}
	release, err := r.svc.Hold()
	if err != nil {
		t.Fatal(err)
	}
	// The stat comes before the restore mutex.
	if _, err := r.svc.Restore(r.dl(), missing); !errors.Is(err, ops.ErrNoBackup) || errors.Is(err, backup.ErrRestoreInProgress) {
		t.Errorf("missing: %v", err)
	}
	// The mutex comes before the restart hook.
	if _, err := r.svc.Restore(r.dl(), name); !errors.Is(err, backup.ErrRestoreInProgress) {
		t.Errorf("busy: %v", err)
	}
	release()
	noWrite(t)

	nohook := r.service(nil)
	if _, err := nohook.Restore(r.dl(), name); err == nil || !strings.Contains(err.Error(), "restart hook") {
		t.Errorf("hook: %v", err)
	}
	noWrite(t)

	// A corrupt snapshot is refused before the marker is looked at.
	corrupt := statefs.SnapshotName(epoch.Add(time.Hour))
	copyFile(t, filepath.Join(r.backups, name), filepath.Join(r.backups, corrupt))
	copyFile(t, filepath.Join(r.backups, statefs.ManifestName(name)), filepath.Join(r.backups, statefs.ManifestName(corrupt)))
	f, err := os.OpenFile(filepath.Join(r.backups, corrupt), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteAt([]byte("garbage!"), 100); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	mustWrite(t, r.live+".pending-restore.json", `{"state":"staged"}`)
	if _, err := r.svc.Restore(r.dl(), corrupt); err == nil || errors.Is(err, backup.ErrRestoreInProgress) ||
		!strings.Contains(err.Error(), "reject restore snapshot") {
		t.Errorf("corrupt: %v", err)
	}
	// The marker: 409, whatever its state; an unreadable one too.
	if _, err := r.svc.Restore(r.dl(), name); !errors.Is(err, backup.ErrRestoreInProgress) {
		t.Errorf("marker: %v", err)
	}
	mustWrite(t, r.live+".pending-restore.json", `{`)
	if _, err := r.svc.Restore(r.dl(), name); !errors.Is(err, backup.ErrRestoreInProgress) {
		t.Errorf("unreadable marker: %v", err)
	}
	if err := os.Remove(r.live + ".pending-restore.json"); err != nil {
		t.Fatal(err)
	}
	if r.record() != nil {
		t.Errorf("a refusal wrote the record")
	}
	// A leftover artifact: 500.
	for _, suffix := range []string{".restore-staged", ".restore-previous", ".failed-restore"} {
		mustWrite(t, r.live+suffix, "x")
		if _, err := r.svc.Restore(r.dl(), name); err == nil || errors.Is(err, backup.ErrRestoreInProgress) ||
			!strings.Contains(err.Error(), "restore artifact already exists") {
			t.Errorf("%s: %v", suffix, err)
		}
		if err := os.Remove(r.live + suffix); err != nil {
			t.Fatal(err)
		}
		noWrite(t)
	}
	if _, err := r.svc.Restore(r.dl(), name); err != nil {
		t.Errorf("after the refusals: %v", err)
	}
}

// A snapshot of another library, or of a newer configuration schema, is
// refused by the validation.
func TestValidateSnapshotCompatibility(t *testing.T) {
	r := newRig(t)
	name := r.backup()
	path := filepath.Join(r.backups, name)
	if _, err := ops.ValidateSnapshot(r.dl(), path, ops.Compatibility{}); err != nil {
		t.Fatalf("valid: %v", err)
	}
	if _, err := ops.ValidateSnapshot(r.dl(), path, ops.Compatibility{LibraryID: strings.Repeat("a", 32)}); err == nil {
		t.Error("another library accepted")
	}
	if _, err := ops.ValidateSnapshot(r.dl(), path, ops.Compatibility{ConfigSchemaVersion: 1}); err != nil {
		t.Errorf("same config schema: %v", err)
	}
	m, err := statefs.ReadManifest(filepath.Join(r.backups, statefs.ManifestName(name)))
	if err != nil {
		t.Fatal(err)
	}
	m.ConfigSchemaVersion = 2
	data, err := statefs.EncodeManifest(m)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(r.backups, statefs.ManifestName(name)), string(data))
	if _, err := ops.ValidateSnapshot(r.dl(), path, ops.Compatibility{ConfigSchemaVersion: 1}); err == nil {
		t.Error("newer config schema accepted")
	}
}

// stage is the stage of backup name through the journal alone, as the
// Restore command does before its accept.
func (r *rig) stage(j *ops.Journal, name string) backup.Operation {
	r.t.Helper()
	o, err := j.Stage(r.dl(), filepath.Join(r.backups, name), name, id.Nth(7).String(),
		ops.Metadata{AppVersion: "dev", ConfigSchemaVersion: 1}, ops.Compatibility{LibraryID: r.library(), ConfigSchemaVersion: 1})
	if err != nil {
		r.t.Fatalf("stage: %v", err)
	}
	return o
}

// obstruct makes every atomic write of the file at path fail, as an I/O error
// would: a directory stands where its temporary file is made. The returned
// function removes it.
func (r *rig) obstruct(path string) func() {
	r.t.Helper()
	tmp := path + statefs.TmpSuffix
	if err := os.Mkdir(tmp, 0o700); err != nil {
		r.t.Fatal(err)
	}
	return func() {
		if err := os.Remove(tmp); err != nil {
			r.t.Fatal(err)
		}
	}
}

// An accept that cannot be recorded is cancelled: the marker goes and the
// record is failed (E3 acceptance_failed, restore-journal E5; the Restore
// command's stage, accept and cancel, legacy system/backup.go:175-183). A
// cancel whose record write fails too still removes the marker.
func TestAcceptFailureCancels(t *testing.T) {
	r := newRig(t)
	name := r.backup()
	r.activate()
	j := r.journal()
	r.stage(j, name)
	unblock := r.obstruct(r.live + ".restore-operation.json")
	if _, err := j.Accept(); err == nil || r.status() != "staged" {
		t.Fatalf("accept: %v, %q", err, r.status())
	}
	unblock()
	if err := j.Cancel(backup.OperationOnE3AcceptanceFailed); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	if r.marker().State != "" || r.status() != "failed" {
		t.Errorf("after a failed accept: marker %+v status %q", r.marker(), r.status())
	}

	r2 := newRig(t)
	name2 := r2.backup()
	r2.activate()
	j2 := r2.journal()
	r2.stage(j2, name2)
	defer r2.obstruct(r2.live + ".restore-operation.json")()
	if err := j2.Cancel(backup.OperationOnE3AcceptanceFailed); err == nil || r2.marker().State != "" || r2.status() != "staged" {
		t.Errorf("cancel with a failed record write: %v, %+v, %q", err, r2.marker(), r2.status())
	}
}

// E1's failure write (amendment 538): a marker write that fails marks the
// record the stage just wrote failed (restore_stage_failed, RS:145-152).
func TestStageMarkerFailureFailsTheRecord(t *testing.T) {
	r := newRig(t)
	name := r.backup()
	r.activate()
	defer r.obstruct(r.live + ".pending-restore.json")()
	if _, err := r.svc.Restore(r.dl(), name); err == nil {
		t.Fatal("restore with an unwritable marker succeeded")
	}
	if r.marker().State != "" || r.status() != "failed" {
		t.Errorf("marker %+v status %q", r.marker(), r.status())
	}
}

// A restart for an operation that is no longer the staged one fails that
// operation's record while it is current (E4) and asks no restart; a missing
// hook cancels the stage.
func TestRestartRefusals(t *testing.T) {
	r, _, op := stagedRig(t)
	if err := r.svc.Restart(id.Nth(5).String()); err == nil || r.restarts != 0 || r.status() != "restart_requested" {
		t.Errorf("other operation: %v, %d, %q", err, r.restarts, r.status())
	}
	if err := os.Remove(r.live + ".pending-restore.json"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Restart(op.ID); err == nil || r.restarts != 0 || r.status() != "failed" {
		t.Errorf("no marker: %v, %d, %q", err, r.restarts, r.status())
	}
	// A terminal record is the cell's refusal: nothing written.
	before := r.record()
	if err := r.svc.Restart(op.ID); err == nil || r.record()["updated_at"] != before["updated_at"] {
		t.Errorf("terminal: %v", err)
	}

	r2, _, op2 := stagedRig(t)
	nohook := r2.service(nil)
	if err := nohook.Restart(op2.ID); err == nil || r2.marker().State != "" || r2.status() != "failed" {
		t.Errorf("no hook: %v, %+v, %q", err, r2.marker(), r2.status())
	}
}

func TestOperationReads(t *testing.T) {
	r := newRig(t)
	if _, err := r.svc.Latest(); !errors.Is(err, ops.ErrNoOperation) {
		t.Errorf("latest of none: %v", err)
	}
	if _, err := r.svc.Operation("not-a-uuid"); !errors.Is(err, ops.ErrInvalidOperationID) || errors.Is(err, ops.ErrNoOperation) {
		t.Errorf("bad id: %v", err)
	}
	if _, err := r.svc.Operation(id.Nth(3).String()); !errors.Is(err, ops.ErrNoOperation) {
		t.Errorf("unknown id: %v", err)
	}
	r.writeRecord(map[string]any{"id": id.Nth(3).String(), "backup_name": "b", "status": "completed",
		"requested_at": epoch, "updated_at": epoch, "completed_at": epoch})
	if o, err := r.svc.Operation("  " + id.Nth(3).String() + " "); err != nil || o.Status != backup.OperationCompleted {
		t.Errorf("trimmed id: %+v, %v", o, err)
	}
	if _, err := r.svc.Operation(id.Nth(4).String()); !errors.Is(err, ops.ErrNoOperation) {
		t.Errorf("another id: %v", err)
	}
	mustWrite(t, r.live+".restore-operation.json", "{")
	if _, err := r.svc.Latest(); err == nil || errors.Is(err, ops.ErrNoOperation) {
		t.Errorf("unreadable: %v", err)
	}
}

// crashPoints runs fn at every crash point of a list (DESIGN 6.8: a list,
// an index, a side of the step's marker writes) on a fresh rig made by mk,
// until the runner passes no more; it answers how many there were.
func crashPoints(t *testing.T, ev backup.JournalEvent, mk func(t *testing.T) (*rig, backup.Operation), fn func(r *rig, op backup.Operation, at int, side ops.Side)) int {
	t.Helper()
	points := 0
	for at := 0; ; at++ {
		passed := false
		for _, side := range []ops.Side{ops.AfterPlan, ops.AfterDo} {
			r, op := mk(t)
			reached, err := r.journal().RunToCrash(r.dl(), ev, at, side)
			if err != nil {
				t.Fatalf("%v at %d/%d: %v", ev, at, side, err)
			}
			if !reached {
				continue
			}
			passed = true
			points++
			fn(r, op, at, side)
		}
		if !passed {
			return points
		}
	}
}

func stagedOp(t *testing.T) (*rig, backup.Operation) {
	r, _, op := stagedRig(t)
	return r, op
}

// Every crash point of the apply: the process state is dropped, and the next
// start's apply installs the backup with the previous catalog kept.
func TestApplyRecoversFromEveryCrashPoint(t *testing.T) {
	points := crashPoints(t, backup.JournalOnE2StartupApply, stagedOp, func(r *rig, op backup.Operation, at int, side ops.Side) {
		r.clk.Advance(time.Second) // a restore point made before the crash keeps its name
		applied, err := r.journal().Apply(r.dl())
		if err != nil || !applied {
			t.Fatalf("%d/%d: recovery %v, %v", at, side, applied, err)
		}
		if r.pendingIn(r.live) != 1 || r.pendingIn(r.live+".restore-previous") != 2 || r.present(".restore-staged") {
			t.Errorf("%d/%d: layout", at, side)
		}
		m := r.marker()
		if m.State != "verified" || m.OperationID != op.ID {
			t.Errorf("%d/%d: marker %+v", at, side, m)
		}
		if _, err := os.Stat(m.RestorePoint); err != nil || len(r.restorePoints()) != 1 {
			t.Errorf("%d/%d: the marker's restore point: %v, %v", at, side, err, r.restorePoints())
		}
		if r.status() != "verifying" {
			t.Errorf("%d/%d: status %q", at, side, r.status())
		}
	})
	if points != 2*ops.Len(ops.ApplyList) {
		t.Errorf("the apply has %d crash points", points)
	}
}

// appliedRig is a staged rig after its apply.
func appliedRig(t *testing.T) (*rig, backup.Operation) {
	t.Helper()
	r, _, op := stagedRig(t)
	if applied, err := r.journal().Apply(r.dl()); err != nil || !applied {
		t.Fatalf("apply: %v, %v", applied, err)
	}
	return r, op
}

// Every crash point of the rollback: the next attempt puts the previous
// catalog back and records rolled_back.
func TestRollbackRecoversFromEveryCrashPoint(t *testing.T) {
	points := crashPoints(t, backup.JournalOnE4HealthFailed, appliedRig, func(r *rig, op backup.Operation, at int, side ops.Side) {
		if err := r.journal().Rollback(r.dl()); err != nil {
			t.Fatalf("%d/%d: recovery: %v", at, side, err)
		}
		checkRolledBack(t, r, op, at)
	})
	if points != 2*ops.Len(ops.RollbackList) {
		t.Errorf("the rollback has %d crash points", points)
	}
}

func checkRolledBack(t *testing.T, r *rig, op backup.Operation, n int) {
	t.Helper()
	if r.pendingIn(r.live) != 2 || r.present(".restore-previous") || r.present(".failed-restore") || r.marker().State != "" {
		t.Errorf("n=%d: layout after rollback", n)
	}
	o, err := r.svc.Operation(op.ID)
	if err != nil || o.Status != backup.OperationRolledBack || o.CompletedAt == nil {
		t.Errorf("n=%d: %+v, %v", n, o, err)
	}
}

// A rollback interrupted by a crash is finished by the next start's apply
// (restore-journal E2 of a rollback state), which installs nothing.
func TestApplyFinishesAnInterruptedRollback(t *testing.T) {
	r, op := appliedRig(t)
	if reached, err := r.journal().RunToCrash(r.dl(), backup.JournalOnE4HealthFailed, 1, ops.AfterPlan); !reached || err != nil {
		t.Fatal(reached, err)
	}
	if m := r.marker(); m.State != "rollback_started" || m.FailureCode != "restore_runtime_failed" {
		t.Fatalf("marker %+v", m)
	}
	applied, err := r.journal().Apply(r.dl())
	if err != nil || applied {
		t.Fatalf("apply: %v, %v", applied, err)
	}
	checkRolledBack(t, r, op, -1)
}

// Every crash point of the completion: the next start finishes it.
func TestCompleteRecoversFromEveryCrashPoint(t *testing.T) {
	points := crashPoints(t, backup.JournalOnE3HealthOk, appliedRig, func(r *rig, op backup.Operation, at int, side ops.Side) {
		applied, err := r.journal().Apply(r.dl())
		if err != nil {
			t.Fatalf("%d/%d: recovery: %v", at, side, err)
		}
		if applied { // the crash came before the completed marker
			if err := r.journal().Complete(r.dl(), r.library()); err != nil {
				t.Fatalf("%d/%d: completion: %v", at, side, err)
			}
		}
		checkCompleted(t, r, op, at)
	})
	if points != 2*ops.Len(ops.CompleteList) {
		t.Errorf("the completion has %d crash points", points)
	}
}

// An I/O error in any step stops its list: nothing is undone and nothing
// more is written, the marker stays in the state before the step, and the
// next run finishes the list (DESIGN 6.8, restore-journal E7).
func TestStepFailureStopsAndTheNextRunFinishes(t *testing.T) {
	cases := []struct {
		list  ops.List
		ev    backup.JournalEvent
		mk    func(t *testing.T) (*rig, backup.Operation)
		after func(r *rig) error
		check func(t *testing.T, r *rig, op backup.Operation, at int)
	}{
		{ops.ApplyList, backup.JournalOnE2StartupApply, stagedOp,
			func(r *rig) error { _, err := r.journal().Apply(r.dl()); return err },
			func(t *testing.T, r *rig, _ backup.Operation, at int) {
				if r.marker().State != "verified" || r.pendingIn(r.live) != 1 {
					t.Errorf("apply %d: %+v", at, r.marker())
				}
			}},
		{ops.CompleteList, backup.JournalOnE3HealthOk, appliedRig,
			func(r *rig) error { return r.journal().Complete(r.dl(), r.library()) }, checkCompleted},
		{ops.RollbackList, backup.JournalOnE4HealthFailed, appliedRig,
			func(r *rig) error { return r.journal().Rollback(r.dl()) }, checkRolledBack},
	}
	before := map[ops.List][]string{
		ops.ApplyList:    {"staged", "previous_preserved", "active_installed"},
		ops.CompleteList: {"verified", "completed"},
		ops.RollbackList: {"verified", "rollback_started", "failed_preserved", "previous_restored"},
	}
	for _, c := range cases {
		for at := range ops.Len(c.list) {
			r, op := c.mk(t)
			if _, err := r.journal().RunFailing(r.dl(), c.ev, c.list, at); !errors.Is(err, ops.ErrIO) {
				t.Fatalf("%v %d: %v", c.ev, at, err)
			}
			if got := r.marker().State; got != before[c.list][at] {
				t.Errorf("%v %d: marker %q, want %q", c.ev, at, got, before[c.list][at])
			}
			if err := c.after(r); err != nil {
				t.Fatalf("%v %d: next run: %v", c.ev, at, err)
			}
			c.check(t, r, op, at)
		}
	}
}

func checkCompleted(t *testing.T, r *rig, op backup.Operation, n int) {
	t.Helper()
	if r.pendingIn(r.live) != 1 || r.present(".restore-previous") || r.present(".restore-staged") || r.marker().State != "" {
		t.Errorf("n=%d: layout after completion", n)
	}
	if o, err := r.svc.Operation(op.ID); err != nil || o.Status != backup.OperationCompleted {
		t.Errorf("n=%d: %+v, %v", n, o, err)
	}
}

func (r *rig) library() string {
	r.t.Helper()
	l, err := r.cat.LibraryID(r.dl())
	if err != nil {
		r.t.Fatal(err)
	}
	return l
}

// The health of a restored catalog: a catalog with no user fails it and is
// not completed; the restorer's completion of a marker that is not applied
// does nothing.
func TestCompleteChecksHealth(t *testing.T) {
	r, _ := appliedRig(t)
	empty := catalogtest.Open(t, schemas()...)
	err := ops.NewRestorer(r.clk, nil).Complete(r.dl(), r.live, empty.Reader())
	if err == nil || !strings.Contains(err.Error(), "no users present after SQLite restore") || r.marker().State != "verified" {
		t.Errorf("no user: %v, marker %+v", err, r.marker())
	}
	// Another library's catalog is not completed.
	other := catalogtest.Open(t, schemas()...)
	if _, err := catalogtest.Write(t, other, authstore.Users{}.Register(authstore.Registration{Username: "u", PasswordHash: "h", UserHandle: []byte("h")})); err != nil {
		t.Fatal(err)
	}
	if err := r.journal().Complete(r.dl(), strings.Repeat("b", 32)); err == nil || r.marker().State != "verified" {
		t.Errorf("another library: %v", err)
	}

	r2, _, _ := stagedRig(t)
	if err := ops.NewRestorer(r2.clk, nil).Complete(r2.dl(), r2.live, r2.d.Reader()); err != nil || r2.marker().State != "staged" {
		t.Errorf("not applied: %v, %+v", err, r2.marker())
	}
}

// restore-journal refusals: a rollback of a marker that was never applied
// and a completion of one that was not verified are the cells' refusals and
// change nothing.
func TestJournalRefusals(t *testing.T) {
	r, _, _ := stagedRig(t)
	if err := r.journal().Rollback(r.dl()); !backup.Refused(err) || r.marker().State != "staged" || !r.present("") {
		t.Errorf("rollback of staged: %v", err)
	}
	if err := r.journal().Complete(r.dl(), r.library()); !backup.Refused(err) || r.marker().State != "staged" {
		t.Errorf("complete of staged: %v", err)
	}
	// No marker: nothing to roll back or complete.
	r2 := newRig(t)
	r2.activate()
	if err := r2.journal().Rollback(r2.dl()); err != nil {
		t.Errorf("rollback of none: %v", err)
	}
	if err := r2.journal().Complete(r2.dl(), ""); err != nil {
		t.Errorf("complete of none: %v", err)
	}
}

// E13 (amendments 027, 137): before an apply, a record that is not terminal
// while no marker exists is settled failed; a terminal one is left.
func TestApplySettlesAnOrphanRecord(t *testing.T) {
	r := newRig(t)
	r.activate()
	for _, c := range []struct{ status, want string }{
		{"staged", "failed"}, {"restart_requested", "failed"}, {"installing", "failed"}, {"verifying", "failed"},
		{"rolling_back", "failed"}, {"completed", "completed"}, {"rolled_back", "rolled_back"}, {"failed", "failed"},
	} {
		r.writeRecord(map[string]any{"id": id.Nth(9).String(), "backup_name": "b", "status": c.status,
			"requested_at": epoch, "updated_at": epoch})
		if applied, err := ops.NewRestorer(r.clk, nil).Apply(r.dl(), r.live); applied || err != nil {
			t.Fatalf("%s: %v %v", c.status, applied, err)
		}
		if r.status() != c.want {
			t.Errorf("%s: %q", c.status, r.status())
		}
	}
	// A stage that died between its record and its marker.
	r2 := newRig(t)
	name := r2.backup()
	r2.activate()
	r2.stage(r2.journal(), name)
	if err := os.Remove(r2.live + ".pending-restore.json"); err != nil {
		t.Fatal(err)
	}
	if r2.status() != "staged" || r2.marker().State != "" {
		t.Fatalf("after the crash: %q %+v", r2.status(), r2.marker())
	}
	if _, err := ops.NewRestorer(r2.clk, nil).Apply(r2.dl(), r2.live); err != nil || r2.status() != "failed" {
		t.Errorf("E13: %v %q", err, r2.status())
	}
}

// E10 and E11 (amendment 537): the record of a kept marker's operation is
// failed whatever it read; no marker writes nothing; completed x E11 stays
// the cell's refusal.
func TestInstallAndRollbackFailures(t *testing.T) {
	r, _ := appliedRig(t)
	res := ops.NewRestorer(r.clk, nil)
	res.InstallFailed(r.live)
	if r.status() != "failed" {
		t.Errorf("E10: %q", r.status())
	}
	// The next start follows the marker again (failed x E5).
	if applied, err := res.Apply(r.dl(), r.live); err != nil || !applied || r.status() != "verifying" {
		t.Errorf("E5 after E10: %v %v %q", applied, err, r.status())
	}
	res.RollbackFailed(r.live, errors.New("boom"))
	if r.status() != "failed" {
		t.Errorf("E11: %q", r.status())
	}

	r2, op := appliedRig(t)
	if err := r2.journal().Complete(r2.dl(), r2.library()); err != nil {
		t.Fatal(err)
	}
	before := r2.record()
	// No marker: nothing.
	ops.NewRestorer(r2.clk, nil).RollbackFailed(r2.live, errors.New("boom"))
	ops.NewRestorer(r2.clk, nil).InstallFailed(r2.live)
	if o, _ := r2.svc.Operation(op.ID); o.Status != backup.OperationCompleted || r2.record()["updated_at"] != before["updated_at"] {
		t.Errorf("no marker: %+v", o)
	}
	// A kept completed marker: E11 is refused, E10 writes failed.
	mustWrite(t, r2.live+".pending-restore.json", `{"state":"completed","operation_id":"`+op.ID+`","active_path":`+strconv.Quote(r2.live)+`}`)
	ops.NewRestorer(r2.clk, nil).RollbackFailed(r2.live, errors.New("boom"))
	if r2.status() != "completed" {
		t.Errorf("completed x E11: %q", r2.status())
	}
	ops.NewRestorer(r2.clk, nil).InstallFailed(r2.live)
	if r2.status() != "failed" {
		t.Errorf("completed x E10: %q", r2.status())
	}
}

// Quiesce refuses later Restore commands and waits for the one in flight.
func TestQuiesce(t *testing.T) {
	r := newRig(t)
	name := r.backup()
	r.activate()
	release, err := r.svc.Hold()
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.Quiesce(wait.Shutdown.Start(r.clk).Until(r.clk.Now())); err == nil {
		t.Error("quiesce returned with a command in flight")
	}
	release()
	if err := r.svc.Quiesce(wait.Shutdown.Start(r.clk)); err != nil {
		t.Errorf("quiesce: %v", err)
	}
	if _, err := r.svc.Restore(r.dl(), name); !errors.Is(err, ops.ErrStopped) || !errors.Is(err, backup.ErrRestoreInProgress) {
		t.Errorf("after quiesce: %v", err)
	}
	if err := r.svc.Restart(id.Nth(1).String()); !errors.Is(err, ops.ErrStopped) {
		t.Errorf("restart after quiesce: %v", err)
	}
	if r.record() != nil {
		t.Error("written after quiesce")
	}
}
