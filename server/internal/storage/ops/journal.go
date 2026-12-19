package ops

import (
	"encoding/json"
	"fmt"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
)

// opStore is the journal.Store of one storage command: the row of
// storage_operations, each write one transaction of storage/store.Operations
// on a lane (DESIGN 6.8; machine lifecycle-operation, "Journal store"). The
// adapter maps journal.By to the store's `recovered` flag (amendment 434): a
// settling by Recover is audited `recovered` with source `recovery`.
type opStore[S any] struct {
	cat   Catalog
	lane  Lane
	clock clock.Clock
	opID  string
	// keep, when set, makes Fail(ByRun) the machine's fail-rollback-required
	// (newUnsettledOpStore).
	keep string
}

var _ journal.Store[struct{}] = (*opStore[struct{}])(nil)

func newOpStore[S any](cat Catalog, lane Lane, clk clock.Clock, opID string) *opStore[S] {
	return &opStore[S]{cat: cat, lane: lane, clock: clk, opID: opID}
}

// newUnsettledOpStore is the store of a command whose old writer failed
// without an undo (legacy failLifecycleOperation(..., false, ...),
// lifecycle_operation.go:391-470; amendment 481): every method is opStore's
// except Fail(ByRun), which writes `failed / rollback_required` with keep
// beside the phase, audit `failed` at stage `rollback_required`,
// `rolled_back: false` and the cause. The next start's recovery settles the
// row (U12). Fail(ByRecover) is opStore's. keep is a step name of the list the
// store is run with.
func newUnsettledOpStore[S any](cat Catalog, lane Lane, clk clock.Clock, opID, keep string) *opStore[S] {
	o := newOpStore[S](cat, lane, clk, opID)
	o.keep = keep
	return o
}

func encodeState[S any](s *S) (json.RawMessage, error) {
	if s == nil {
		return nil, nil
	}
	return json.Marshal(s)
}

// Initial is the phase the begin insert wrote.
func (o *opStore[S]) Initial() string { return storage.PhasePrepared }

// Cleanup is a deadline of its own for the undos and the failure write.
func (o *opStore[S]) Cleanup() wait.Deadline { return wait.Cleanup.Start(o.clock) }

// Load reads the row: `running` is Running at its phase, `failed /
// rollback_required` is UndoPending at the step it kept, and the two settled
// states are Settled.
func (o *opStore[S]) Load(dl wait.Deadline) (journal.Row[S], error) {
	found, err := o.cat.OperationByID(nil, dl, o.opID)
	if err != nil {
		return journal.Row[S]{}, err
	}
	if !found.Found {
		return journal.Row[S]{}, storage.ErrLifecycleOperationNotFound
	}
	r := found.Row
	row := journal.Row[S]{Phase: r.Phase}
	if len(r.State) > 0 && string(r.State) != "null" {
		var s S
		if err := json.Unmarshal(r.State, &s); err != nil {
			return journal.Row[S]{}, fmt.Errorf("storage: decode journal state: %w", err)
		}
		row.State = &s
	}
	switch {
	case r.Status == storage.StatusRunning:
		row.Status = journal.Running
	case r.Status == storage.StatusFailed && r.Phase == storage.PhaseRollbackRequired:
		row.Status, row.Phase = journal.UndoPending, r.UndoStep
	default:
		row.Status = journal.Settled
	}
	return row, nil
}

func (o *opStore[S]) do(dl wait.Deadline, w func(state json.RawMessage) error, s *S) error {
	state, err := encodeState(s)
	if err != nil {
		return err
	}
	return w(state)
}

// Save writes the state with the phase unchanged: a step's plan.
func (o *opStore[S]) Save(dl wait.Deadline, s *S) error {
	return o.do(dl, func(state json.RawMessage) error {
		return o.cat.SaveOperation(o.lane, dl, o.opID, state)
	}, s)
}

// Advance writes the phase of a finished step with the state.
func (o *opStore[S]) Advance(dl wait.Deadline, phase string, s *S) error {
	return o.do(dl, func(state json.RawMessage) error {
		return o.cat.AdvanceOperation(o.lane, dl, o.opID, phase, state)
	}, s)
}

// Complete settles the row as completed with the result the state carries.
func (o *opStore[S]) Complete(dl wait.Deadline, s *S, by journal.By) error {
	return o.do(dl, func(state json.RawMessage) error {
		return o.cat.CompleteOperation(o.lane, dl, o.opID, resultOf(s), by == journal.ByRecover)
	}, s)
}

// Fail settles the row as failed and rolled back; a store with keep writes
// the failure of a command without an undo instead.
func (o *opStore[S]) Fail(dl wait.Deadline, s *S, by journal.By, cause error) error {
	if o.keep != "" && by == journal.ByRun {
		return o.UndoFailed(dl, o.keep, s, by, cause)
	}
	return o.do(dl, func(state json.RawMessage) error {
		return o.cat.FailOperation(o.lane, dl, o.opID, state, cause, by == journal.ByRecover)
	}, s)
}

// UndoFailed records that the Undo of step phase failed: `failed /
// rollback_required` with the step's name kept.
func (o *opStore[S]) UndoFailed(dl wait.Deadline, phase string, s *S, by journal.By, cause error) error {
	return o.do(dl, func(state json.RawMessage) error {
		return o.cat.UndoFailedOperation(o.lane, dl, o.opID, phase, state, cause, by == journal.ByRecover)
	}, s)
}

// Resulter is a state that knows the result its completion records.
type Resulter interface{ Result() json.RawMessage }

func resultOf[S any](s *S) json.RawMessage {
	if s == nil {
		return nil
	}
	if r, ok := any(s).(Resulter); ok {
		return r.Result()
	}
	return nil
}
