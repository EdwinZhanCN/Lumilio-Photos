package states

import (
	"errors"
	"fmt"
	"slices"

	"lumilio.dev/server/internal/kernel/table"
)

// ErrBusy is the refusal of a handle admission while a barrier is entered
// (repository/busy; machine repository-access-barrier).
var ErrBusy = errors.New("repository is under maintenance")

// Gate is the counted state of one access gate: how many barriers are entered
// and how many handles are open. The four states of repository-access-barrier
// are read from the two counts and never stored. Committed is the cutover
// sequence Barrier.Commit last recorded for the Repository (DESIGN 11,
// amendments 530, 532): no state of the table, a fact every admit-handle cell
// names as its first refusal.
type Gate struct {
	Maintenance int
	InFlight    int
	Committed   uint64
}

// State is the machine state of the counts.
func (g Gate) State() BarrierState {
	switch {
	case g.Maintenance == 0 && g.InFlight == 0:
		return BarrierOpenIdle
	case g.Maintenance == 0:
		return BarrierOpenBusy
	case g.InFlight > 0:
		return BarrierBarrierDraining
	default:
		return BarrierBarrierDrained
	}
}

// Admit is event admit-handle for a handle whose cutover sequence is seq. Its
// first check is the cutover: seq below Committed is refused busy whatever the
// counts (amendment 532). Then a barrier refuses it busy, and otherwise one
// more handle is open. A refusal is the table's, wrapped in ErrBusy, and leaves
// the gate as it was.
func (g Gate) Admit(seq uint64) (Gate, error) {
	from := g.State()
	outs, refusal := BarrierTable.Step(from, BarrierEAdmitHandle)
	if seq < g.Committed {
		if refusal == nil {
			return g, fmt.Errorf("states: %s x %s names no stale-cutover refusal", from, BarrierEAdmitHandle)
		}
		return g, fmt.Errorf("%w: stale cutover, sequence %d is below the committed %d: %w", ErrBusy, seq, g.Committed, refusal)
	}
	next := g
	next.InFlight++
	if slices.Contains(outs, table.Outcome[BarrierState]{Kind: table.To, State: next.State()}) {
		return next, nil
	}
	if refusal == nil {
		return g, fmt.Errorf("states: %s x %s has no outcome %s", from, BarrierEAdmitHandle, next.State())
	}
	return g, fmt.Errorf("%w: %w", ErrBusy, refusal)
}

// Commit records seq as the committed cutover sequence of the Repository
// (Barrier.Commit, amendment 532). The sequence only rises: a lower seq leaves
// Committed as it was, so a handle refused once stays refused. It changes no
// count and so no state.
func (g Gate) Commit(seq uint64) Gate {
	g.Committed = max(g.Committed, seq)
	return g
}

// Release is event release-handle. A release with no handle open is the
// table's refusal (unreachable by construction), reported as false.
func (g Gate) Release() (Gate, bool) {
	if g.InFlight == 0 {
		return g, false
	}
	g.InFlight--
	return g, true
}

// Enter is event enter-barrier; it is immediate.
func (g Gate) Enter() Gate {
	g.Maintenance++
	return g
}

// Leave is event leave-barrier. Leaving with no barrier entered is the
// table's refusal, reported as false.
func (g Gate) Leave() (Gate, bool) {
	if g.Maintenance == 0 {
		return g, false
	}
	g.Maintenance--
	return g, true
}

// Drained reports that a drain returns at once: a barrier is entered and no
// handle is open. A drain with no barrier entered is refused by the table
// (event drain, open states).
func (g Gate) Drained() bool { return g.Maintenance > 0 && g.InFlight == 0 }

// LocationCheck is event location-check: a handle whose row names a barriered
// Storage Location is refused busy.
func (g Gate) LocationCheck() error {
	if g.Maintenance > 0 {
		return ErrBusy
	}
	return nil
}
