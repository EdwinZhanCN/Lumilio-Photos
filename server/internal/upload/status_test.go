package upload

import (
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/receipt"
)

// facts is what OperationStatus reads: the receipt's state and the listable
// fact of the Asset.
type facts struct {
	receipt  receipt.State
	listable bool
}

func (f facts) status() Status { return OperationStatus(f.receipt, f.listable) }

// Every combination of the two facts is exactly one status (the derivation is
// a partition, amendment 442).
func TestOperationStatusPartition(t *testing.T) {
	want := map[facts]Status{
		{receipt.None, false}:      StatusNone,
		{receipt.None, true}:       StatusNone,
		{receipt.Pending, false}:   StatusPending,
		{receipt.Pending, true}:    StatusPending,
		{receipt.Completed, false}: StatusPending,
		{receipt.Completed, true}:  StatusCompleted,
		{receipt.Failed, false}:    StatusFailed,
		{receipt.Failed, true}:     StatusFailed,
	}
	for f, w := range want {
		if got := f.status(); got != w {
			t.Errorf("OperationStatus(%v, %v) = %v, want %v", f.receipt, f.listable, got, w)
		}
	}
}

// INV-12: completed is never reported for an Asset that is not listed.
func TestCompletedImpliesListed(t *testing.T) {
	for _, r := range []receipt.State{receipt.None, receipt.Pending, receipt.Completed, receipt.Failed} {
		if OperationStatus(r, false) == StatusCompleted {
			t.Errorf("receipt %v, not listed, reads completed", r)
		}
	}
}

func TestStatusText(t *testing.T) {
	for s, want := range map[Status]string{StatusPending: "pending", StatusCompleted: "completed", StatusFailed: "failed"} {
		got, ok := s.Text()
		if !ok || got != want {
			t.Errorf("%v.Text() = %q, %v", s, got, ok)
		}
	}
	if _, ok := StatusNone.Text(); ok {
		t.Error("StatusNone has an API text")
	}
	if !StatusCompleted.Terminal() || !StatusFailed.Terminal() || StatusPending.Terminal() || StatusNone.Terminal() {
		t.Error("Terminal")
	}
	if !StatusCompleted.Success() || StatusFailed.Success() || StatusPending.Success() {
		t.Error("Success")
	}
}

// The facts each event can change (the machine's Events section): for every
// before-state of the facts the event may leave the facts in one of the
// after-states listed here, and the status derived from the after-facts is
// always an outcome of the event's cell in the status derived from the
// before-facts. The table and the function cannot drift apart.
func TestOperationStatusIsAnOutcomeOfTheTable(t *testing.T) {
	receipts := []receipt.State{receipt.None, receipt.Pending, receipt.Completed, receipt.Failed}
	bools := []bool{false, true}
	// next lists the fact changes an event may make from a fact state.
	type change func(f facts) []facts
	same := func(f facts) []facts { return []facts{f} }
	events := map[StatusEvent]change{
		StatusOnE1ReceiptCreated: func(f facts) []facts {
			if f.receipt == receipt.None {
				return []facts{{receipt.Pending, f.listable}}
			}
			return nil // one receipt per upload commit: the cell refuses
		},
		StatusOnE2ReceiptCompleted: func(f facts) []facts {
			if f.receipt == receipt.Pending {
				return []facts{{receipt.Completed, f.listable}}
			}
			return nil
		},
		StatusOnE3ReceiptFailed: func(f facts) []facts {
			if f.receipt == receipt.Pending {
				return []facts{{receipt.Failed, f.listable}}
			}
			return nil
		},
		// The first analyze applies: the Asset becomes listable, never the
		// other way (both facts only grow, INV-14).
		StatusOnE4AnalyzeApplied: func(f facts) []facts { return []facts{{f.receipt, true}} },
		// The Asset leaves active: it reads as listed.
		StatusOnE5AssetLeavesActive: func(f facts) []facts { return []facts{{f.receipt, true}} },
		StatusOnE6Poll:              same,
		// The Asset returns to active: before it the Asset was inactive, which
		// reads listed, and the fact read may be unset again. An Asset already
		// active (not listed) cannot return to active.
		StatusOnE7AssetReturnsActive: func(f facts) []facts {
			if !f.listable {
				return nil
			}
			return []facts{{f.receipt, false}, {f.receipt, true}}
		},
		// The primary changes: the fact read is the new primary's.
		StatusOnE8PrimaryChanged: func(f facts) []facts { return []facts{{f.receipt, false}, {f.receipt, true}} },
		// The staging commit goes with its Repository: the owner's read joins
		// the receipt to no commit, which reads as no receipt (amendment 501;
		// upload/store passes receipt.None).
		StatusOnE9StagingCommitRemoved: func(f facts) []facts { return []facts{{receipt.None, f.listable}} },
	}
	for _, r := range receipts {
		for _, l := range bools {
			before := facts{r, l}
			for ev, ch := range events {
				outs, _ := StatusTable.Step(before.status(), ev)
				for _, after := range ch(before) {
					got := after.status()
					if !named(outs, got) {
						t.Errorf("%v (%v) x %v: facts %+v give %v, which the cell does not name (%v)", before.status(), before, ev, after, got, describe(outs))
					}
				}
			}
		}
	}
}

func describe[S comparable](outs []table.Outcome[S]) []S {
	var out []S
	for _, o := range outs {
		if o.Kind == table.To {
			out = append(out, o.State)
		}
	}
	return out
}
