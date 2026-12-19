package sidecar

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The three state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("asset-sidecar-entry", func(t *testing.T) { tabletest.Conform(t, EntryTable) })
	t.Run("asset-sidecar-outbox", func(t *testing.T) { tabletest.Conform(t, OutboxTable) })
	t.Run("asset-sidecar-removal", func(t *testing.T) { tabletest.Conform(t, RemovalTable) })
}

// Invariant: take never produces a state a cell does not name, and a cell
// with no outcome only refuses.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	checkTake(t, EntryTable)
	checkTake(t, OutboxTable)
	checkTake(t, RemovalTable)
}

func checkTake[S, E comparable](t *testing.T, tbl *table.Table[S, E]) {
	t.Helper()
	for _, from := range tbl.States() {
		for _, ev := range tbl.Events() {
			outs, refusal := tbl.Step(from, ev)
			member := map[S]bool{}
			for _, o := range outs {
				if o.Kind == table.To {
					member[o.State] = true
				}
			}
			for _, want := range tbl.States() {
				to, err := take(tbl, from, ev, want)
				switch {
				case member[want]:
					if err != nil || to != want {
						t.Errorf("%s: %v x %v -> %v: got %v, %v", tbl.Name(), from, ev, want, to, err)
					}
				case err == nil:
					if to != from || !member[from] {
						t.Errorf("%s: %v x %v -> %v accepted as %v but the cell does not leave the state", tbl.Name(), from, ev, want, to)
					}
				case len(outs) == 0 && !Refused(err):
					t.Errorf("%s: %v x %v -> %v: a cell with no outcome gave %v, not its refusal", tbl.Name(), from, ev, want, err)
				case len(outs) > 0 && !errors.Is(err, ErrTarget) && refusal == nil:
					t.Errorf("%s: %v x %v -> %v: unexpected %v", tbl.Name(), from, ev, want, err)
				}
			}
		}
	}
}

// Every decision lands in a state its cell names, over every input; no pair
// is exempt.
func TestDecisionsStayInTheirCells(t *testing.T) {
	bools := []bool{false, true}
	for _, from := range outboxTableStates {
		for _, ok := range bools {
			for _, fn := range []struct {
				name string
				ev   OutboxEvent
				f    func() (OutboxState, error)
			}{
				{"ack", OutboxE3DrainAck, func() (OutboxState, error) { return DecideAck(from, ok) }},
				{"defer", OutboxE4DrainDefer, func() (OutboxState, error) { return DecideDefer(from, ok) }},
			} {
				to, err := fn.f()
				outs, _ := OutboxTable.Step(from, fn.ev)
				if err != nil {
					if !Refused(err) {
						t.Errorf("%s(%v,%v): %v", fn.name, from, ok, err)
					}
					continue
				}
				if !names(outs, to) {
					t.Errorf("%s(%v,%v) -> %v is not in the cell", fn.name, from, ok, to)
				}
			}
		}
	}
	// DecideRestored and DecideRequeue take facts, not a state:
	// TestBumpedIsBehind compares each answer with the derivation over random
	// facts, and its error branch (decidesTheDerivation) holds the cell: a
	// decision errs only where the cell names no such outcome.
	for _, from := range entryTableStates {
		for _, skip := range []Skip{"", SkipNameTooLong, SkipPathObstructed} {
			for _, exists := range bools {
				for _, lower := range bools {
					for _, written := range entryStates {
						to, err := DecideRecord(from, skip, exists, lower, written)
						if err != nil {
							// a written state the cell does not name is a defect of
							// the caller only for a state the written row cannot have
							if !Refused(err) && !errors.Is(err, ErrTarget) {
								t.Errorf("record(%v,%q,%v,%v,%v): %v", from, skip, exists, lower, written, err)
							}
							continue
						}
						ev := EntryE1RecordedOk
						if skip != "" {
							ev = EntryE2RecordedSkip
						}
						if exists && lower {
							ev = EntryE7OlderRevisionRecord
						}
						outs, _ := EntryTable.Step(from, ev)
						if !names(outs, to) {
							t.Errorf("record(%v,%q,%v,%v,%v) -> %v is not in the cell", from, skip, exists, lower, written, to)
						}
					}
				}
			}
		}
	}
	for _, from := range removalTableStates {
		for _, fenced := range bools {
			to, err := DecideRemovalComplete(from, fenced)
			if err != nil && !Refused(err) {
				t.Errorf("complete(%v,%v): %v", from, fenced, err)
			}
			if err == nil {
				outs, _ := RemovalTable.Step(from, RemovalE3DrainRemovedOrOwned)
				if !names(outs, to) {
					t.Errorf("complete(%v,%v) -> %v is not in the cell", from, fenced, to)
				}
			}
			to, _, err = DecideRemovalDefer(from, fenced)
			if err != nil && !Refused(err) {
				t.Errorf("defer(%v,%v): %v", from, fenced, err)
			}
			if err == nil {
				outs, _ := RemovalTable.Step(from, RemovalE4DrainDefer)
				if !names(outs, to) {
					t.Errorf("defer(%v,%v) -> %v is not in the cell", from, fenced, to)
				}
			}
		}
	}
}

func names[S comparable](outs []table.Outcome[S], to S) bool {
	for _, o := range outs {
		if o.Kind == table.To && o.State == to {
			return true
		}
	}
	return false
}

var (
	outboxTableStates  = outboxStates
	entryTableStates   = entryStates
	removalTableStates = removalStates
)
