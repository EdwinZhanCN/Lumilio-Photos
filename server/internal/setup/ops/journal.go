package ops

import (
	"encoding/json"
	"fmt"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// opStore is the journal.Store of one setup command: the row of
// storage_operations, each write one transaction on a lane (DESIGN 6.8). It is
// the adapter storage/ops uses for its own commands; the journal rows are one
// table with one writer (storage/store.Operations), so the two kinds of
// command share the machine lifecycle-operation.
type opStore[S any] struct {
	cat   Catalog
	lane  storageops.Lane
	clock clock.Clock
	opID  string
}

var _ journal.Store[struct{}] = (*opStore[struct{}])(nil)

func newOpStore[S any](cat Catalog, lane storageops.Lane, clk clock.Clock, opID string) *opStore[S] {
	return &opStore[S]{cat: cat, lane: lane, clock: clk, opID: opID}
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
			return journal.Row[S]{}, fmt.Errorf("setup: decode journal state: %w", err)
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

func (o *opStore[S]) do(w func(state json.RawMessage) error, s *S) error {
	state, err := encodeState(s)
	if err != nil {
		return err
	}
	return w(state)
}

// Save writes the state with the phase unchanged: a step's plan.
func (o *opStore[S]) Save(dl wait.Deadline, s *S) error {
	return o.do(func(state json.RawMessage) error { return o.cat.SaveOperation(o.lane, dl, o.opID, state) }, s)
}

// Advance writes the phase of a finished step with the state.
func (o *opStore[S]) Advance(dl wait.Deadline, phase string, s *S) error {
	return o.do(func(state json.RawMessage) error { return o.cat.AdvanceOperation(o.lane, dl, o.opID, phase, state) }, s)
}

// Complete settles the row as completed with the result the state carries.
func (o *opStore[S]) Complete(dl wait.Deadline, s *S, by journal.By) error {
	return o.do(func(json.RawMessage) error {
		return o.cat.CompleteOperation(o.lane, dl, o.opID, resultOf(s), by == journal.ByRecover)
	}, s)
}

// Fail settles the row as failed and rolled back.
func (o *opStore[S]) Fail(dl wait.Deadline, s *S, by journal.By, cause error) error {
	return o.do(func(state json.RawMessage) error {
		return o.cat.FailOperation(o.lane, dl, o.opID, state, cause, by == journal.ByRecover)
	}, s)
}

// UndoFailed records that the Undo of step phase failed.
func (o *opStore[S]) UndoFailed(dl wait.Deadline, phase string, s *S, by journal.By, cause error) error {
	return o.do(func(state json.RawMessage) error {
		return o.cat.UndoFailedOperation(o.lane, dl, o.opID, phase, state, cause, by == journal.ByRecover)
	}, s)
}

// resulter is a state that knows the result its completion records.
type resulter interface{ Result() json.RawMessage }

func resultOf[S any](s *S) json.RawMessage {
	if s == nil {
		return nil
	}
	if r, ok := any(s).(resulter); ok {
		return r.Result()
	}
	return nil
}
