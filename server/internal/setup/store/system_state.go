package store

import (
	"errors"
	"fmt"
	"strings"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/setup"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// SystemState is the only writer of system_state.bootstrap_phase (machines.tsv).
type SystemState struct{}

// State is the row: the stored phase and the identity of the library. A
// catalog with no row is `fresh` (amendment 506) and Found is false.
type State struct {
	Phase     setup.Phase
	LibraryID string
	Found     bool
}

func stateRow(q db.Query) (State, error) {
	r, err := systemStateRow(q)
	if err != nil {
		if errors.Is(err, db.ErrNoRows) {
			// No write has reached the column yet: the machine's `fresh`, the
			// old seeded row's default (bootstrap-phase.md, amendment 506).
			return State{Phase: setup.PhaseFresh}, nil
		}
		return State{}, err
	}
	p, err := setup.ParsePhase(r.BootstrapPhase)
	if err != nil {
		return State{}, err
	}
	return State{Phase: p, LibraryID: r.LibraryID, Found: true}, nil
}

// Stored reads the row.
func (SystemState) Stored() db.Read[State] { return stateRow }

// gates reads the two facts the phase derives from, in the snapshot of q: the
// active administrators (auth/store) and the primary Repositories
// (storage/store). The primary is at most one by the repository-role table, so
// "exactly one" is "one found".
func gates(q db.Query) (setup.Gates, error) {
	var g setup.Gates
	admin, err := authstore.Users{}.OldestActiveAdmin()(q)
	if err != nil {
		return g, err
	}
	if admin.Found {
		g.ActiveAdmins = 1
	}
	prim, err := storagestore.Repositories{}.Primary()(q)
	if err != nil {
		return g, err
	}
	if prim.Found {
		g.Primaries = 1
	}
	return g, nil
}

// Gates reads the gates.
func (SystemState) Gates() db.Read[setup.Gates] { return gates }

// gatesOf reads the gates a decision on the stored row needs: none for a
// stored `ready`, which is trusted without them (bootstrap.go:55-61, :81-83;
// bootstrap-phase.md, row `ready`), so a failing gates read cannot turn a
// finished setup's answer into an error. The `ready` cells of BusinessRequest
// and StartupReconcile do not depend on the gates (setup.Effective,
// setup.DecideReconcile), so the zero Gates step the same cell.
func gatesOf(q db.Query, st State) (setup.Gates, error) {
	if st.Phase == setup.PhaseReady {
		return setup.Gates{}, nil
	}
	return gates(q)
}

// Phase is the phase a request sees (legacy: Phase; not a state of the table,
// amendment 506): the stored `ready`, read without the gates, else the phase
// the gates of the same snapshot derive. It never writes.
func (SystemState) Phase() db.Read[setup.Phase] {
	return func(q db.Query) (setup.Phase, error) {
		st, err := stateRow(q)
		if err != nil {
			return "", err
		}
		g, err := gatesOf(q, st)
		if err != nil {
			return "", err
		}
		return setup.Effective(st.Phase, g), nil
	}
}

// Admit is the read of the `Initialized` guard, the event BusinessRequest
// (setup.DecideBusinessRequest): nil when the request passes, an error that
// wraps setup.ErrNotInitialized when the cell refuses it. A stored `ready`
// passes without reading the gates. It never writes.
func (SystemState) Admit() db.Read[struct{}] {
	return func(q db.Query) (struct{}, error) {
		st, err := stateRow(q)
		if err != nil {
			return struct{}{}, err
		}
		g, err := gatesOf(q, st)
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, setup.DecideBusinessRequest(st.Phase, g)
	}
}

// Reconcile is the transition StartupReconcile (legacy: Reconcile,
// bootstrap.go:73-93): the cell is stepped from the stored row; a stored
// `ready` is trusted, the gates are not read and nothing is written; any other
// row is replaced by the phase the gates derive (inserted when absent). It
// returns the phase the cell leads to.
func (SystemState) Reconcile() db.Write[setup.Phase] {
	return func(tx db.Tx) (setup.Phase, error) {
		st, err := stateRow(tx)
		if err != nil {
			return "", err
		}
		g, err := gatesOf(tx, st)
		if err != nil {
			return "", err
		}
		r, err := setup.DecideReconcile(st.Phase, g)
		if err != nil {
			return "", err
		}
		if !r.Write {
			return r.To, nil
		}
		return r.To, writePhase(tx, st, r.To)
	}
}

// writePhase writes the column: the first write inserts the row with a new
// library identity, every later one updates it.
func writePhase(tx db.Tx, st State, to setup.Phase) error {
	at := db.TimeOf(tx.Now())
	if !st.Found {
		lib := strings.ReplaceAll(tx.NewID().String(), "-", "")
		return insertSystemState(tx, insertSystemStateParams{LibraryID: lib, BootstrapPhase: string(to), UpdatedAt: at})
	}
	n, err := setBootstrapPhase(tx, setBootstrapPhaseParams{BootstrapPhase: string(to), UpdatedAt: at})
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("setup: the system_state row read in this transaction was not updated (%d rows)", n)
	}
	return nil
}
