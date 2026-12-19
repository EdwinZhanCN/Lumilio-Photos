package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/backup/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/statefs"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

func (r *rig) request(force bool, class states.Class) id.ID {
	r.t.Helper()
	rid, err := catalogtest.Write(r.t, r.d, store.Requests{}.Request(force, class))
	if err != nil {
		r.t.Fatal(err)
	}
	return rid
}

func (r *rig) state(rid id.ID) backup.RequestState {
	r.t.Helper()
	req, err := catalogtest.Read(r.t, r.d, store.Requests{}.Get(rid))
	if err != nil {
		r.t.Fatal(err)
	}
	return req.State
}

// The forced request is Interactive; the deriver's plan names every pending
// request once, in its class.
func TestTriggerAndSource(t *testing.T) {
	r := newRig(t)
	if err := r.svc.Trigger(r.dl()); err != nil {
		t.Fatal(err)
	}
	periodic := r.request(false, states.Maintenance)
	plan, err := catalogtest.Read(t, r.d, r.svc.Source().Read(epoch))
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Due) != 2 || plan.Due[0].Kind != ops.KindBackup || plan.Due[0].Priority != states.Interactive ||
		plan.Due[1].Key != periodic.String() || plan.Due[1].Priority != states.Maintenance {
		t.Errorf("plan %+v", plan)
	}
	if reg := r.svc.Registration(); reg.Kind != "backup_catalog" || reg.Budget != wait.DeliveryBackup {
		t.Errorf("registration %+v", reg)
	}
}

// A delivery of a pending request runs and settles it (E3, E6); a second
// delivery of the settled request returns at once and writes nothing (E9); a
// delivery of no request is stale; a key that is not one is cancelled.
func TestDeliveryCellByCell(t *testing.T) {
	r := newRig(t)
	rid := r.request(true, states.Interactive)
	if out := r.deliver(rid); kind(out) != kindDone {
		t.Fatalf("first: %v", out)
	}
	if r.state(rid) != backup.RequestCompleted || len(r.names()) != 1 {
		t.Fatalf("after the first: %v, %v", r.state(rid), r.names())
	}
	r.clk.Advance(time.Minute)
	if out := r.deliver(rid); kind(out) != kindDone || len(r.names()) != 1 {
		t.Errorf("duplicate: %v, %v", out, r.names())
	}
	if out := r.deliver(id.Nth(777)); kind(out) != kindStale {
		t.Errorf("no request: %v", out)
	}
	if out := r.svc.Registration().Handler(r.dl(), work.Delivery{Kind: ops.KindBackup, Key: "x"}); kind(out) != kindCancel {
		t.Errorf("bad key: %v", out)
	}
}

// A failed run is E5: retried, the receipt untouched; a settle that fails is
// retried too.
func TestFailedRunAndSettleAreRetried(t *testing.T) {
	r := newRig(t)
	rid := r.request(true, states.Interactive)
	r.backups = filepath.Join(r.dir, "missing-parent", "backups") // unreachable for a forced run
	r.svc = r.service(nil)
	if out := r.deliver(rid); kind(out) != kindRetry || r.state(rid) != backup.RequestPending {
		t.Fatalf("unreachable forced: %v, %v", kind(out), r.state(rid))
	}
	r.backups = filepath.Join(r.dir, "backups")
	r.svc = r.service(nil)
	r.cat.settle = errors.New("writer stopped")
	if out := r.deliver(rid); kind(out) != kindRetry || r.state(rid) != backup.RequestPending {
		t.Errorf("settle failed: %v, %v", kind(out), r.state(rid))
	}
	r.cat.settle = nil
	r.clk.Advance(time.Minute)
	if out := r.deliver(rid); kind(out) != kindDone || r.state(rid) != backup.RequestCompleted {
		t.Errorf("retry: %v, %v", kind(out), r.state(rid))
	}
}

// The run's policy (legacy: scheduler.go:29-82): setup not ready skips; a
// periodic run skips when disabled, not due, or the destination is
// unreachable; a forced one skips none of these but setup and reports an
// unreachable destination; a snapshot prunes to KeepLast.
func TestRunPolicy(t *testing.T) {
	t.Run("not ready", func(t *testing.T) {
		r := newRig(t)
		r.cat.notReady = true
		if res, err := r.svc.Run(r.dl(), true); res != backup.RunSkipped || err != nil || len(r.names()) != 0 {
			t.Errorf("%v %v %v", res, err, r.names())
		}
	})
	t.Run("disabled", func(t *testing.T) {
		r := newRig(t)
		r.policy.Enabled = false
		if res, err := r.svc.Run(r.dl(), false); res != backup.RunSkipped || err != nil {
			t.Errorf("periodic: %v %v", res, err)
		}
		if res, err := r.svc.Run(r.dl(), true); res != backup.RunSnapshot || err != nil {
			t.Errorf("forced: %v %v", res, err)
		}
	})
	t.Run("due", func(t *testing.T) {
		r := newRig(t)
		r.policy.IntervalHours = 0 // read as one hour
		if res, _ := r.svc.Run(r.dl(), false); res != backup.RunSnapshot {
			t.Fatalf("first: %v", res)
		}
		r.clk.Advance(59 * time.Minute)
		if res, _ := r.svc.Run(r.dl(), false); res != backup.RunSkipped {
			t.Errorf("within the hour: %v", res)
		}
		r.clk.Advance(time.Minute)
		if res, _ := r.svc.Run(r.dl(), false); res != backup.RunSnapshot {
			t.Errorf("after the hour: %v", res)
		}
	})
	t.Run("destination", func(t *testing.T) {
		r := newRig(t)
		r.backups = filepath.Join(r.dir, "gone", "backups")
		r.svc = r.service(nil)
		if res, err := r.svc.Run(r.dl(), false); res != backup.RunSkipped || err != nil {
			t.Errorf("periodic: %v %v", res, err)
		}
		if res, err := r.svc.Run(r.dl(), true); res != backup.RunError || err == nil {
			t.Errorf("forced: %v %v", res, err)
		}
		if _, err := os.Stat(r.backups); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("an unmounted destination was made: %v", err)
		}
	})
	t.Run("prune", func(t *testing.T) {
		r := newRig(t)
		r.policy.KeepLast = 2
		for range 3 {
			if res, err := r.svc.Run(r.dl(), true); res != backup.RunSnapshot || err != nil {
				t.Fatal(res, err)
			}
			r.clk.Advance(time.Minute)
		}
		names := r.names()
		if len(names) != 2 || names[0] != statefs.SnapshotName(epoch.Add(2*time.Minute)) {
			t.Errorf("kept %v", names)
		}
	})
}

// backup-periodic: one periodic Maintenance request at start and one each
// hour after, until the stop.
func TestRunPeriodic(t *testing.T) {
	r := newRig(t)
	g := run.NewGroup(r.clk)
	g.Go("backup-periodic", r.svc.RunPeriodic)
	r.clk.BlockUntil(1)
	if n := len(pendingOf(t, r)); n != 1 {
		t.Fatalf("at start: %d requests", n)
	}
	r.clk.Advance(ops.PeriodicInterval)
	r.clk.BlockUntil(1)
	reqs := pendingOf(t, r)
	if len(reqs) != 2 || reqs[0].Force || reqs[1].Class != states.Maintenance {
		t.Errorf("after an hour: %+v", reqs)
	}
	g.Stop()
	if _, err := g.Wait(wait.Shutdown.Start(r.clk)); err != nil {
		t.Fatal(err)
	}
}

func pendingOf(t *testing.T, r *rig) []store.Request {
	t.Helper()
	rs, err := catalogtest.Read(t, r.d, store.Requests{}.Pending(100))
	if err != nil {
		t.Fatal(err)
	}
	return rs
}
