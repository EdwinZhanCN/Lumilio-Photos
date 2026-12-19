package upload

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The four state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("repository-staging-commit", func(t *testing.T) { tabletest.Conform(t, StagingTable) })
	t.Run("upload-chunk", func(t *testing.T) { tabletest.Conform(t, ChunkTable) })
	t.Run("upload-session", func(t *testing.T) { tabletest.Conform(t, SessionTable) })
	t.Run("upload-operation-status", func(t *testing.T) { tabletest.Conform(t, StatusTable) })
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
	checkDecide(t, StagingTable)
	checkDecide(t, ChunkTable)
	checkDecide(t, SessionTable)
	checkDecide(t, StatusTable)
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

// Cells the design settles by amendment, written out so a regeneration of the
// tables cannot silently drop them.
func TestNamedCells(t *testing.T) {
	check := func(name string, ok bool) {
		t.Helper()
		if !ok {
			t.Errorf("%s", name)
		}
	}
	// quarantined keeps its first failure fields.
	_, r := StagingTable.Step(StagingQuarantined, StagingOnQuarantine)
	check("quarantined x quarantine refuses", r != nil)
	// committed regresses to committing on a claim.
	outs, _ := StagingTable.Step(StagingCommitted, StagingOnClaim)
	check("committed x claim -> committing", named(outs, StagingCommitting))
	// a busy-refused merge returns a merged chunk to registered-for-merge.
	outsC, _ := ChunkTable.Step(ChunkMerged, ChunkOnMergeBusy)
	check("merged x merge-busy -> registered-for-merge", named(outsC, ChunkRegisteredForMerge))
	// expiry skips a merging session.
	outsM, _ := SessionTable.Step(SessionMerging, SessionOnExpire)
	check("merging x expire -> merging", named(outsM, SessionMerging) && len(outsM) == 1)
	// an ended id is never restored.
	outsE, _ := SessionTable.Step(SessionEnded, SessionOnCreateOrResume)
	check("ended x create-or-resume -> pending", named(outsE, SessionPending) && !named(outsE, SessionUploading))
	// the batch metadata guard refuses on every state and moves none (amendment 521).
	for _, s := range SessionTable.States() {
		outsG, rG := SessionTable.Step(s, SessionOnMetadataMismatch)
		check("x metadata-mismatch only refuses in "+string(s), len(outsG) == 0 && rG != nil)
	}
}
