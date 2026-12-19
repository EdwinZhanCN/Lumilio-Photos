package search

import (
	"errors"
	"fmt"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The four state tables are compared with their machine files cell by cell
// (DESIGN 5.3).
func TestTablesConformToMachineFiles(t *testing.T) {
	t.Run("asset-reindex-request", func(t *testing.T) { tabletest.Conform(t, ReindexTable) })
	t.Run("ocr-index-outbox", func(t *testing.T) { tabletest.Conform(t, OutboxTable) })
	t.Run("ocr-projection-pass", func(t *testing.T) { tabletest.Conform(t, PassTable) })
	t.Run("semantic-vector-index", func(t *testing.T) { tabletest.Conform(t, VectorTable) })
}

func refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// Invariant: take never produces a state a cell does not name.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	checkTake(t, ReindexTable)
	checkTake(t, OutboxTable)
	checkTake(t, PassTable)
	checkTake(t, VectorTable)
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
				case len(outs) == 0 && !refused(err):
					t.Errorf("%s: %v x %v -> %v: a cell with no outcome gave %v, not its refusal", tbl.Name(), from, ev, want, err)
				case len(outs) > 0 && !errors.Is(err, ErrTarget) && refusal == nil:
					t.Errorf("%s: %v x %v -> %v: unexpected %v", tbl.Name(), from, ev, want, err)
				}
			}
		}
	}
}

// same compares two values that hold no pointer by their Go syntax.
func same(a, b any) bool { return fmt.Sprintf("%#v", a) == fmt.Sprintf("%#v", b) }

// rng is a small deterministic generator for the property tests (xorshift64*).
type rng struct{ s uint64 }

func newRNG(seed uint64) *rng { return &rng{s: seed*2685821657736338717 + 88172645463325252} }

func (r *rng) next() uint64 {
	r.s ^= r.s >> 12
	r.s ^= r.s << 25
	r.s ^= r.s >> 27
	return r.s * 2685821657736338717
}

func (r *rng) Intn(n int) int { return int(r.next()>>1) % n }

func (r *rng) Float64() float64 { return float64(r.next()>>11) / (1 << 53) }

func (r *rng) Float32() float32 { return float32(r.Float64()) }

func (r *rng) Shuffle(n int, swap func(i, j int)) {
	for i := n - 1; i > 0; i-- {
		swap(i, r.Intn(i+1))
	}
}
