package ops_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/kernel/id"
)

// E13 is best effort (amendment 538, DESIGN 8.1): a status no state names
// and a write that fails are logged, and the apply goes on with the record as
// it was; the old server had no E13 and started.
func TestOrphanSettleIsBestEffort(t *testing.T) {
	r := newRig(t)
	r.activate()
	r.writeRecord(map[string]any{"id": id.Nth(9).String(), "backup_name": "b", "status": "swapping",
		"requested_at": epoch, "updated_at": epoch})
	if applied, err := ops.NewRestorer(r.clk, nil).Apply(r.dl(), r.live); applied || err != nil {
		t.Errorf("unknown status: %v %v", applied, err)
	}
	if r.status() != "swapping" {
		t.Errorf("unknown status: %q", r.status())
	}

	r.writeRecord(map[string]any{"id": id.Nth(9).String(), "backup_name": "b", "status": "staged",
		"requested_at": epoch, "updated_at": epoch})
	unblock := r.obstruct(r.live + ".restore-operation.json")
	if applied, err := ops.NewRestorer(r.clk, nil).Apply(r.dl(), r.live); applied || err != nil {
		t.Errorf("failed write: %v %v", applied, err)
	}
	if r.status() != "staged" {
		t.Errorf("failed write: %q", r.status())
	}
	unblock()
}

// The (none) row of a marker event (amendment 538, RO:158-188): a marker
// whose operation has no record (the file removed, or of another operation)
// is completed or rolled back, and the write makes the record from the
// marker: its id, backup name, and staged_at as requested_at.
func TestMarkerEventsMakeAMissingRecord(t *testing.T) {
	for _, c := range []struct {
		name string
		end  func(r *rig) error
		want string
	}{
		{"complete", func(r *rig) error { return ops.NewRestorer(r.clk, nil).Complete(r.dl(), r.live, r.d.Reader()) }, "completed"},
		{"rollback", func(r *rig) error { return r.journal().Rollback(r.dl()) }, "rolled_back"},
	} {
		for _, other := range []bool{false, true} {
			r, op := appliedRig(t)
			requested := r.record()["requested_at"]
			if other {
				r.writeRecord(map[string]any{"id": id.Nth(9).String(), "backup_name": "b", "status": "completed",
					"requested_at": epoch, "updated_at": epoch, "completed_at": epoch})
			} else if err := os.Remove(r.live + ".restore-operation.json"); err != nil {
				t.Fatal(err)
			}
			r.clk.Advance(time.Minute)
			if err := c.end(r); err != nil {
				t.Fatalf("%s (other %v): %v", c.name, other, err)
			}
			rec := r.record()
			if rec["id"] != op.ID || rec["backup_name"] != op.BackupName || rec["status"] != c.want ||
				rec["requested_at"] != requested || r.marker().State != "" {
				t.Errorf("%s (other %v): record %v, marker %+v", c.name, other, rec, r.marker())
			}
		}
	}
}

// A marker with an empty operation_id writes no record and is no error
// (RO:159-161).
func TestEmptyOperationIDWritesNothing(t *testing.T) {
	r, _ := appliedRig(t)
	if err := os.Remove(r.live + ".restore-operation.json"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(r.live + ".pending-restore.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "operation_id")
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, r.live+".pending-restore.json", string(out))
	res := ops.NewRestorer(r.clk, nil)
	if applied, err := res.Apply(r.dl(), r.live); err != nil || !applied {
		t.Fatalf("apply: %v %v", applied, err)
	}
	if err := res.Complete(r.dl(), r.live, r.d.Reader()); err != nil {
		t.Fatalf("complete: %v", err)
	}
	if r.record() != nil || r.marker().State != "" {
		t.Errorf("record %v marker %+v", r.record(), r.marker())
	}
}

// A generation that fails after its completion wrote completed and its
// cleanup failed is not rolled back (legacy: app.go:193 re-checks
// HasAppliedRestore): the record stays completed.
func TestNoRollbackAfterCompletion(t *testing.T) {
	r, op := appliedRig(t)
	// The previous catalog cannot be removed: the cleanup fails.
	previous := r.live + ".restore-previous"
	if err := os.Rename(previous, r.dir+"/previous"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(previous, 0o700); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, previous+"/x", "x")
	res := ops.NewRestorer(r.clk, nil)
	if err := res.Complete(r.dl(), r.live, r.d.Reader()); err == nil || r.marker().State != "completed" || r.status() != "completed" {
		t.Fatalf("complete: %v %+v %q", err, r.marker(), r.status())
	}
	if err := res.Rollback(r.dl(), r.live, os.ErrClosed); err != nil {
		t.Errorf("rollback: %v", err)
	}
	if o, err := r.svc.Operation(op.ID); err != nil || o.Status != "completed" || r.marker().State != "completed" ||
		r.pendingIn(r.live) != 1 {
		t.Errorf("after the rollback: %+v %v %+v", o, err, r.marker())
	}
}

// A crash inside the staged copy leaves a partial file: it is discarded and
// made again from the snapshot (RS:255-271, restore-journal staged x E6).
func TestApplyDiscardsAPartialStagedCopy(t *testing.T) {
	r, name, op := stagedRig(t)
	data, err := os.ReadFile(r.backups + "/" + name)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, r.live+".restore-staged", string(data[:len(data)/3]))
	if applied, err := r.journal().Apply(r.dl()); err != nil || !applied {
		t.Fatalf("apply: %v %v", applied, err)
	}
	if r.pendingIn(r.live) != 1 || r.pendingIn(r.live+".restore-previous") != 2 || r.present(".restore-staged") ||
		r.marker().State != "verified" || r.marker().OperationID != op.ID {
		t.Errorf("layout after apply: %+v", r.marker())
	}
}
