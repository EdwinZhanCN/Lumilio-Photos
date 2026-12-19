package cloud

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The four state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("cloud-credential", func(t *testing.T) { tabletest.Conform(t, CredentialTable) })
	t.Run("cloud-import-run", func(t *testing.T) { tabletest.Conform(t, ImportRunTable) })
	t.Run("cloud-sync-cursor", func(t *testing.T) { tabletest.Conform(t, CursorTable) })
	t.Run("cloud-sync-file", func(t *testing.T) { tabletest.Conform(t, SyncFileTable) })
}

// Invariant: take never produces a state a cell does not name. For every
// (state, event, wanted state) of every table: when it returns no error the
// result is the wanted state (an outcome of the cell) or the unchanged state
// of a cell that leaves it; when it changes the state, the change is an
// outcome; when the cell has no outcome at all, the answer is the refusal.
//
// takeOwned keeps the same invariant and differs in one place only: a cell
// that leaves the state as it is ignores a want that is not an outcome even
// when the cell refuses too, since its owner refusal was decided before
// (amendments 525, 526).
func TestTakeNeverLeavesTheCell(t *testing.T) {
	for _, owned := range []bool{false, true} {
		checkTake(t, CredentialTable, AuthStates, owned)
		checkTake(t, ImportRunTable, nil, owned)
		checkTake(t, CursorTable, nil, owned)
		checkTake(t, SyncFileTable, nil, owned)
	}
}

func checkTake[S, E comparable](t *testing.T, tbl *table.Table[S, E], recompute []S, owned bool) {
	t.Helper()
	for _, from := range tbl.States() {
		for _, ev := range tbl.Events() {
			outs, refusal := tbl.Step(from, ev)
			member := map[S]bool{}
			recomputes := false
			for _, o := range outs {
				switch o.Kind {
				case table.To:
					member[o.State] = true
				case table.Recomputed:
					recomputes = true
				case table.Deleted:
				}
			}
			for _, want := range tbl.States() {
				f := take[S, E]
				if owned {
					f = takeOwned[S, E]
				}
				to, changed, err := f(tbl, from, ev, want, recompute...)
				allowed := member[want] || (recomputes && slices.Contains(recompute, want))
				if !allowed && member[from] && (owned || refusal == nil) && err != nil {
					t.Errorf("%s (owned %v): %v x %v -> %v: the cell leaves the state, got %v", tbl.Name(), owned, from, ev, want, err)
				}
				if !allowed && member[from] && refusal != nil && !owned && err == nil {
					t.Errorf("%s: %v x %v -> %v: take ignored a cell that refuses", tbl.Name(), from, ev, want)
				}
				switch {
				case allowed:
					if err != nil || to != want || changed != (want != from) {
						t.Errorf("%s: %v x %v -> %v: got %v, %v, %v", tbl.Name(), from, ev, want, to, changed, err)
					}
				case err == nil:
					if to != from || changed || !member[from] {
						t.Errorf("%s: %v x %v -> %v accepted as %v (changed %v) but the cell does not leave the state", tbl.Name(), from, ev, want, to, changed)
					}
				default:
					if to != from || changed {
						t.Errorf("%s: %v x %v -> %v refused but moved to %v", tbl.Name(), from, ev, want, to)
					}
					if refusal != nil && !errors.Is(err, refusal) && !errors.As(err, new(*table.Refusal)) {
						t.Errorf("%s: %v x %v -> %v: error %v is not the cell's refusal", tbl.Name(), from, ev, want, err)
					}
					if refusal == nil && !errors.Is(err, ErrTarget) {
						t.Errorf("%s: %v x %v -> %v: no refusal in the cell, got %v", tbl.Name(), from, ev, want, err)
					}
				}
			}
		}
	}
}
