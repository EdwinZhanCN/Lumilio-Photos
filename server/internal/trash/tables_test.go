package trash

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The seven state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("trash-assets-operation", func(t *testing.T) { tabletest.Conform(t, TrashOpTable) })
	t.Run("restore-assets-operation", func(t *testing.T) { tabletest.Conform(t, RestoreOpTable) })
	t.Run("trash-retention", func(t *testing.T) { tabletest.Conform(t, RetentionTable) })
	t.Run("trash-claim", func(t *testing.T) { tabletest.Conform(t, ClaimTable) })
	t.Run("trash-maintenance-pass", func(t *testing.T) { tabletest.Conform(t, PassTable) })
	t.Run("trash-purge", func(t *testing.T) { tabletest.Conform(t, PurgeTable) })
	t.Run("trash-record-on-disk", func(t *testing.T) { tabletest.Conform(t, RecordTable) })
}

func named[S comparable](outs []table.Outcome[S], s S) bool {
	for _, o := range outs {
		if o.Kind == table.To && o.State == s {
			return true
		}
	}
	return false
}

// Invariant: decide never produces a state a cell does not name, and a cell
// with no outcome only refuses.
func TestDecideNeverLeavesTheCell(t *testing.T) {
	checkDecide(t, TrashOpTable)
	checkDecide(t, RestoreOpTable)
	checkDecide(t, RetentionTable)
	checkDecide(t, ClaimTable)
	checkDecide(t, PassTable)
	checkDecide(t, PurgeTable)
	checkDecide(t, RecordTable)
}

func checkDecide[S, E comparable](t *testing.T, tbl *table.Table[S, E]) {
	t.Helper()
	for _, from := range tbl.States() {
		for _, ev := range tbl.Events() {
			outs, refusal := tbl.Step(from, ev)
			for _, want := range tbl.States() {
				to, err := decide(tbl, from, ev, want, nil)
				switch {
				case named(outs, want):
					if err != nil || to != want {
						t.Errorf("%s: %v x %v -> %v: got %v, %v", tbl.Name(), from, ev, want, to, err)
					}
				case err == nil:
					t.Errorf("%s: %v x %v -> %v accepted but the cell does not name it", tbl.Name(), from, ev, want)
				case refusal != nil && len(outs) == 0 && !Refused(err):
					t.Errorf("%s: %v x %v -> %v: a refusing cell gave %v", tbl.Name(), from, ev, want, err)
				case refusal == nil && !errors.Is(err, ErrTarget):
					t.Errorf("%s: %v x %v -> %v: want ErrTarget, got %v", tbl.Name(), from, ev, want, err)
				}
				if err := Take(tbl, from, ev, want); (err == nil) != named(outs, want) {
					t.Errorf("%s: Take %v x %v -> %v = %v", tbl.Name(), from, ev, want, err)
				}
			}
			// A guard's refusal needs a cell that may refuse.
			_, err := decide(tbl, from, ev, from, errors.New("guard"))
			switch {
			case refusal != nil && (err == nil || !Refused(err)):
				t.Errorf("%s: %v x %v: a guard's refusal in a refusing cell gave %v", tbl.Name(), from, ev, err)
			case refusal == nil && !errors.Is(err, ErrTarget):
				t.Errorf("%s: %v x %v: a guard's refusal in a cell that cannot refuse gave %v", tbl.Name(), from, ev, err)
			}
		}
	}
}
