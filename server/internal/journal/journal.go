// Package journal runs journaled operations as step lists (DESIGN 6.8, D11).
// An operation that changes disk and catalog and must survive a crash between
// them is a list of Steps; Run is the only code that advances a journal row
// through a Store, and Recover settles a row a crash or a lost command left
// running, from evidence the caller observes.
//
// A crash point is an index into the list. This package knows no kind, no
// table and no path: the unit that owns the machine supplies the steps, the
// Store over its row, and the decision table as an observe function.
package journal

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/wait"
)

// Step is one effect of an operation.
type Step[S any] struct {
	// Name is the journal phase written when the step is done. Names are
	// unique in a list and never equal the Initial phase of the Store.
	Name string
	// Plan is nil, or reads into the state what Undo will need (the identity
	// of what Do will act on). It runs before Do and the state is saved
	// before Do runs. It is idempotent over the state. A step with a Plan
	// has an Undo.
	Plan func(dl wait.Deadline, s *S) error
	// Do is idempotent: doing it twice equals doing it once.
	Do func(dl wait.Deadline, s *S) error
	// Undo acts only on what Do made (the state records its identity). Nil
	// means the operation rolls forward from here: once the step is done, a
	// failure leaves the row running for Recover to finish.
	Undo func(dl wait.Deadline, s *S) error
}

// Status is where a row stands.
type Status int

const (
	// Running is a row an operation or Recover still owns (the zero value).
	Running Status = iota
	// UndoPending is a row whose Undo failed: only a rollback may touch it.
	UndoPending
	// Settled is a row that is completed, rolled back, or otherwise
	// terminal: Recover leaves it alone.
	Settled
)

// By says who settles a row, for the store's audit result.
type By int

const (
	// ByRun is the command that ran the steps (the zero value).
	ByRun By = iota
	// ByRecover is Recover.
	ByRecover
)

// Row is a journal row as the Store reads it.
type Row[S any] struct {
	// Phase: for a Running row the Initial phase or the Name of the last
	// step done; for an UndoPending row the Name of the step whose Undo
	// failed.
	Phase string
	// State is the operation's state as the row recorded it.
	State  *S
	Status Status
}

// Store is the row of one operation. Every method but Initial, Load and
// Cleanup is one write transaction through the catalog writer (DESIGN 6.1).
type Store[S any] interface {
	// Initial is the phase the row was inserted with, before any effect.
	Initial() string
	// Load reads the row.
	Load(dl wait.Deadline) (Row[S], error)
	// Save writes the state with the phase unchanged: a step's plan.
	Save(dl wait.Deadline, s *S) error
	// Advance writes the phase of a finished step, with the state.
	Advance(dl wait.Deadline, phase string, s *S) error
	// Complete settles the row as completed.
	Complete(dl wait.Deadline, s *S, by By) error
	// Fail settles the row as failed and rolled back. It is called only after
	// every Undo that had to run returned nil.
	Fail(dl wait.Deadline, s *S, by By, cause error) error
	// UndoFailed records that the Undo of step phase failed, by the actor
	// that ran the Undo (ByRun from Run, ByRecover from Recover). What it
	// writes is the machine's (possibly nothing).
	UndoFailed(dl wait.Deadline, phase string, s *S, by By, cause error) error
	// Cleanup is a deadline of its own, made from the Cleanup budget on the
	// store's clock, for the Undos and the failure write: never the deadline
	// that just expired (I-1).
	Cleanup() wait.Deadline
}

// Verdict is what recovery found.
type Verdict int

const (
	// CannotDecide leaves the row as it is.
	CannotDecide Verdict = iota
	// Finished says every effect is on disk and in the catalog: only the
	// completion is missing.
	Finished
	// RollForward runs the steps after the recorded phase, the step that was
	// in flight first.
	RollForward
	// RollBack undoes the steps that may have run, the in-flight one first.
	RollBack
)

// Evidence is the decision table's answer for one row.
type Evidence struct {
	Verdict Verdict
	// Reason is what the table found, for the error and the failure write.
	Reason string
}

var (
	// ErrCannotDecide: recovery could not decide; the row stays as it is and
	// every action on its target is refused recovery_required.
	ErrCannotDecide = errors.New("journal: recovery cannot decide")
	// ErrUndoFailed: an Undo returned an error; UndoFailed was attempted and
	// no failure is written (amendment 040, 427).
	ErrUndoFailed = errors.New("journal: undo failed")
	// ErrRollsForward: a failure came after a step with no Undo; the row
	// stays running and the next Recover decides.
	ErrRollsForward = errors.New("journal: past the roll-forward point")
	// ErrBadSteps: the list has an empty or repeated name, a nil Do, or a
	// Plan without an Undo.
	ErrBadSteps = errors.New("journal: malformed step list")
	// ErrNotInitial: Run found a row that is not running at the Initial phase.
	ErrNotInitial = errors.New("journal: row is not running at the initial phase")
)

func check[S any](store Store[S], steps []Step[S]) error {
	seen := map[string]bool{store.Initial(): true}
	for i, st := range steps {
		if st.Name == "" || st.Do == nil || seen[st.Name] || (st.Plan != nil && st.Undo == nil) {
			return fmt.Errorf("%w: step %d (%q)", ErrBadSteps, i, st.Name)
		}
		seen[st.Name] = true
	}
	return nil
}

// Run runs the steps from the first, each as deadline check, Plan, Save, Do,
// Advance, then completes the row. The row must be Running at the Initial
// phase (else ErrNotInitial, no write); Run takes the starting state from it.
//
// When a step fails (Plan, Save, Do, the phase write after it, or the
// deadline ending before it), Run undoes the steps from that one back to the
// first, each with the Cleanup deadline, and then writes Fail(ByRun). When an
// Undo fails it writes UndoFailed instead and stops. A step with no Undo whose
// Do returned nil is the roll-forward point, even when its phase write failed:
// nothing is undone, no failure is written, the row stays running. A failing
// Complete or Fail write likewise leaves the row running.
func Run[S any](dl wait.Deadline, store Store[S], steps []Step[S]) error {
	if err := check(store, steps); err != nil {
		return err
	}
	row, err := store.Load(dl)
	if err != nil {
		return err
	}
	if row.Status != Running || row.Phase != store.Initial() {
		return fmt.Errorf("%w: phase %q", ErrNotInitial, row.Phase)
	}
	return runFrom(dl, store, steps, row.State, 0, true, ByRun)
}

// runFrom runs steps[from:]. canUndo is false in a roll-forward recovery.
func runFrom[S any](dl wait.Deadline, store Store[S], steps []Step[S], s *S, from int, canUndo bool, by By) error {
	for i := from; i < len(steps); i++ {
		st := steps[i]
		doDone := false
		err := dl.Err()
		if err == nil && st.Plan != nil {
			if err = st.Plan(dl, s); err == nil {
				err = store.Save(dl, s)
			}
		}
		if err == nil {
			err = st.Do(dl, s)
			doDone = err == nil
		}
		if err == nil {
			err = store.Advance(dl, st.Name, s)
		}
		if err != nil {
			if !canUndo {
				return err
			}
			if uerr := unwind(store, steps, s, i, doDone, err, by); uerr != nil {
				return uerr
			}
			return err
		}
	}
	return store.Complete(dl, s, by)
}

// unwind undoes steps[i], then steps[i-1] ... steps[0], and writes the failure.
// A nil result means the failure was written: the row is settled. doneI says
// step i's Do returned nil, so step i counts as done for the roll-forward
// check.
func unwind[S any](store Store[S], steps []Step[S], s *S, i int, doneI bool, cause error, by By) error {
	last := i - 1
	if doneI {
		last = i
	}
	// Roll-forward point: a done step that cannot be undone.
	for j := 0; j <= last && j < len(steps); j++ {
		if steps[j].Undo == nil {
			return fmt.Errorf("%w: %s: %w", ErrRollsForward, steps[j].Name, cause)
		}
	}
	cl := store.Cleanup()
	for j := min(i, len(steps)-1); j >= 0; j-- {
		if steps[j].Undo == nil {
			continue // step i whose Do failed: nothing it made is ours to undo
		}
		if err := steps[j].Undo(cl, s); err != nil {
			uerr := fmt.Errorf("%w: %s: %w (after %w)", ErrUndoFailed, steps[j].Name, err, cause)
			if werr := store.UndoFailed(store.Cleanup(), steps[j].Name, s, by, uerr); werr != nil {
				return fmt.Errorf("%w; undo-failed write: %w", uerr, werr)
			}
			return uerr
		}
	}
	if err := store.Fail(store.Cleanup(), s, by, cause); err != nil {
		return fmt.Errorf("journal: failure write: %w (after %w)", err, cause)
	}
	return nil
}

// Recover settles one row. observe is the decision table of the machine as a
// pure function of what is on disk and in the catalog; it is given the row.
// A settled row is left alone. The caller holds the lease of the row's
// target.
func Recover[S any](dl wait.Deadline, store Store[S], steps []Step[S], observe func(Row[S]) Evidence) error {
	if err := check(store, steps); err != nil {
		return err
	}
	row, err := store.Load(dl)
	if err != nil {
		return err
	}
	if row.Status == Settled {
		return nil
	}
	done := -1 // index of the last step the row records (UndoPending: the step whose Undo failed)
	for i, st := range steps {
		if st.Name == row.Phase {
			done = i
		}
	}
	if done < 0 && (row.Status != Running || row.Phase != store.Initial()) {
		return fmt.Errorf("%w: phase %q is not a step of the list", ErrCannotDecide, row.Phase)
	}
	ev := observe(row)
	if row.Status == UndoPending {
		if ev.Verdict != RollBack {
			return fmt.Errorf("%w: undo pending at %q: %s", ErrCannotDecide, row.Phase, ev.Reason)
		}
		cause := fmt.Errorf("journal: rolled back by recovery: %s", ev.Reason)
		return unwind(store, steps, row.State, done, false, cause, ByRecover)
	}
	switch ev.Verdict {
	case Finished:
		return store.Complete(dl, row.State, ByRecover)
	case RollForward:
		return runFrom(dl, store, steps, row.State, done+1, false, ByRecover)
	case RollBack:
		inflight := done + 1 // may be len(steps): every step is done
		cause := fmt.Errorf("journal: rolled back by recovery: %s", ev.Reason)
		return unwind(store, steps, row.State, inflight, false, cause, ByRecover)
	case CannotDecide:
		return fmt.Errorf("%w: %s", ErrCannotDecide, ev.Reason)
	}
	return fmt.Errorf("%w: unknown verdict %d", ErrCannotDecide, ev.Verdict)
}
