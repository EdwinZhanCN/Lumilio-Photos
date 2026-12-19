package event

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The four state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("event-status", func(t *testing.T) { tabletest.Conform(t, StatusTable) })
	t.Run("event-projection-pipeline", func(t *testing.T) { tabletest.Conform(t, PipelineTable) })
	t.Run("event-rebuild-pause", func(t *testing.T) { tabletest.Conform(t, PauseTable) })
	t.Run("event-rebuild-run", func(t *testing.T) { tabletest.Conform(t, RebuildRunTable) })
}

// Invariant: take never produces a state a cell does not name. For every
// (state, event, wanted state) of every table: with no error the result is
// an outcome of the cell or the unchanged state of a cell that leaves it;
// with an error the state is unchanged, and the error is the cell's refusal
// when the cell has no outcome.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	checkTake(t, StatusTable)
	checkTake(t, PipelineTable)
	checkTake(t, PauseTable)
	checkTake(t, RebuildRunTable)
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
				to, changed, err := take(tbl, from, ev, want)
				switch {
				case member[want]:
					if err != nil || to != want || changed != (want != from) {
						t.Errorf("%s: %v x %v -> %v: got %v, %v, %v", tbl.Name(), from, ev, want, to, changed, err)
					}
				case err == nil:
					if to != from || changed || !member[from] {
						t.Errorf("%s: %v x %v -> %v accepted as %v but the cell does not leave the state", tbl.Name(), from, ev, want, to)
					}
				default:
					if to != from || changed {
						t.Errorf("%s: %v x %v -> %v refused but moved to %v", tbl.Name(), from, ev, want, to)
					}
					if len(outs) == 0 && !errors.As(err, new(*table.Refusal)) {
						t.Errorf("%s: %v x %v: error %v is not the cell's refusal", tbl.Name(), from, ev, err)
					}
					if refusal == nil && !errors.Is(err, ErrTarget) {
						t.Errorf("%s: %v x %v -> %v: no refusal in the cell, got %v", tbl.Name(), from, ev, want, err)
					}
				}
			}
		}
	}
}

// The cells the design names by hand, so a regenerated table that drifted
// from the machine files in a way Conform cannot see (a reason, a name) still
// fails here.
func TestNamedCells(t *testing.T) {
	refused := func(outs []table.Outcome[StatusState], r error) bool { return len(outs) == 0 && r != nil }
	for _, c := range []struct {
		s  StatusState
		ev StatusEvent
	}{
		{StatusAbsent, StatusOnPublishRetire},
		{StatusRedirected, StatusOnPatchUserState},
		{StatusRetired, StatusOnAddMembers},
		{StatusRedirected, StatusOnMergeSource},
		{StatusRetired, StatusOnShare},
	} {
		if outs, r := StatusTable.Step(c.s, c.ev); !refused(outs, r) {
			t.Errorf("event-status %v x %v: want a refusal, got %v, %v", c.s, c.ev, outs, r)
		}
	}
	if outs, _ := StatusTable.Step(StatusActive, StatusOnOwnerDeleted); len(outs) != 1 || outs[0].State != StatusAbsent {
		t.Errorf("owner-deleted of an active event: %v", outs)
	}
	if outs, _ := RebuildRunTable.Step(RunRunning, RunOnRestart); len(outs) != 1 || outs[0].State != RunQueued {
		t.Errorf("a running run restarts to queued: %v", outs)
	}
	if _, r := PauseTable.Step(PausePaused, PauseOnPublishAttempt); r == nil {
		t.Error("a paused owner's publish attempt is refused")
	}
}
