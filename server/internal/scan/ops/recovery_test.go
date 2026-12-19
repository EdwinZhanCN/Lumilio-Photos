package ops_test

import (
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/scan/ops"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/work"
)

// recoveryRig is a rig whose delivery runs the early recovery pass through
// recorders, in the order the halves are called.
type recoveryRig struct {
	*rig
	calls []string
	adopt error
	study error
}

func newRecoveryRig(t *testing.T) *recoveryRig {
	t.Helper()
	w := &recoveryRig{}
	w.rig = newRig(t, func(c *ops.Config) {
		c.Studio = func(_ wait.Deadline, rid id.ID) error {
			w.calls = append(w.calls, "studio "+rid.String())
			return w.study
		}
	})
	return w
}

func (w *recoveryRig) register() {
	w.t.Helper()
	if err := w.svc.RegisterAdoption(func(_ wait.Deadline, rid id.ID) error {
		w.calls = append(w.calls, "adopt "+rid.String())
		return w.adopt
	}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *recoveryRig) deliver() work.Outcome {
	w.t.Helper()
	return w.svc.Registration().Handler(w.dl(), work.Delivery{Kind: ops.KindScan, Key: w.repo.String()})
}

func (w *recoveryRig) wantCalls(want ...string) {
	w.t.Helper()
	if fmt.Sprint(w.calls) != fmt.Sprint(want) {
		w.t.Fatalf("calls = %v, want %v", w.calls, want)
	}
}

func TestDeliveryThatEndsDoneAdoptsThenReassociatesTheStudio(t *testing.T) {
	w := newRecoveryRig(t)
	w.register()
	w.put(one, "bytes of one")
	w.request("")
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome = %+v", got)
	}
	rid := w.repo.String()
	w.wantCalls("adopt "+rid, "studio "+rid)
}

func TestDeliveryWithNoAdoptionRunsTheStudioHalfOnly(t *testing.T) {
	w := newRecoveryRig(t)
	w.request("")
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome = %+v", got)
	}
	w.wantCalls("studio " + w.repo.String())
}

func TestAdoptionErrorSkipsTheStudioHalfAndTheDeliveryIsStillDone(t *testing.T) {
	w := newRecoveryRig(t)
	w.register()
	w.adopt = errors.New("trash rebuild failed")
	w.request("")
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome = %+v", got)
	}
	w.wantCalls("adopt " + w.repo.String())
}

func TestStudioErrorIsLoggedAndTheDeliveryIsStillDone(t *testing.T) {
	w := newRecoveryRig(t)
	w.register()
	w.study = errors.New("studio failed")
	w.request("")
	if got := w.deliver(); got != work.Done() {
		t.Fatalf("outcome = %+v", got)
	}
	rid := w.repo.String()
	w.wantCalls("adopt "+rid, "studio "+rid)
}

func TestDeliveryThatAnswersMoreSnoozeOrRetryRunsNeitherHalf(t *testing.T) {
	// More: the delivery's budget is spent between two steps.
	w := newRecoveryRig(t)
	w.register()
	w.put(one, "bytes of one")
	w.request("")
	w.cat.beforeApply = func() { w.clk.Advance(ops.DeliveryBudget) }
	if got := w.deliver(); got != work.More(0) {
		t.Fatalf("outcome = %+v, want more", got)
	}
	w.wantCalls()

	for name, cause := range map[string]error{
		"retry":  errors.New("the catalog is unavailable"),
		"snooze": fmt.Errorf("%w: maintenance", storage.ErrRepositoryBusy),
	} {
		w := newRecoveryRig(t)
		w.register()
		w.put(one, "bytes of one")
		w.request("")
		w.cat.applyErr = cause
		got := w.deliver()
		if got == work.Done() || got == work.More(0) {
			t.Fatalf("%s: outcome = %+v", name, got)
		}
		w.wantCalls()
	}
}

// A page of HashBatch pending rows of an offline Repository asks again and runs
// neither half; a shorter page is done and runs both (legacy: hash.go:50,
// :71-73; DESIGN 8.2).
func TestOfflineHashPageAsksAgainOnlyWhenItIsFull(t *testing.T) {
	for _, c := range []struct {
		files int
		more  bool
	}{{ops.HashBatch, true}, {ops.HashBatch - 1, false}} {
		w := newRecoveryRig(t)
		w.register()
		for i := range c.files {
			w.put(fmt.Sprintf("inbox/f%02d.jpg", i), fmt.Sprintf("bytes %d", i))
		}
		w.request("")
		w.walkOnly()
		w.remove(".lumiliorepo")
		w.cat.onPending = func() { w.clk.Advance(ops.DeliveryBudget) }
		got := w.deliver()
		rid := w.repo.String()
		switch {
		case c.more && (got != work.More(0) || len(w.calls) != 0):
			t.Fatalf("%d pending: outcome %+v, calls %v", c.files, got, w.calls)
		case !c.more && (got != work.Done() || fmt.Sprint(w.calls) != fmt.Sprint([]string{"adopt " + rid, "studio " + rid})):
			t.Fatalf("%d pending: outcome %+v, calls %v", c.files, got, w.calls)
		}
	}
}

func TestRegisterAdoptionRefusesNilAndASecondOneAndKeepsTheFirst(t *testing.T) {
	w := newRecoveryRig(t)
	if err := w.svc.RegisterAdoption(nil); !errors.Is(err, ops.ErrAdoption) {
		t.Fatalf("nil: %v", err)
	}
	w.register()
	other := func(wait.Deadline, id.ID) error { w.calls = append(w.calls, "other"); return nil }
	if err := w.svc.RegisterAdoption(other); !errors.Is(err, ops.ErrAdoption) {
		t.Fatalf("second: %v", err)
	}
	w.request("")
	w.deliver()
	rid := w.repo.String()
	w.wantCalls("adopt "+rid, "studio "+rid)
}
