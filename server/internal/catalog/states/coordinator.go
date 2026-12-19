// Package states holds the state table of the catalog's writer, the machine
// commit-coordinator, and the pure decisions around it: what a submission is
// answered in each state and which lane the writer serves next (DESIGN 5.3,
// 6.1; amendments 010, 011, 175, 540).
package states

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/table"
)

// State is a state of commit-coordinator; its text is the row label of the
// machine file.
type State string

// Event is an event of commit-coordinator; its text is the column of the
// machine file.
type Event string

const (
	Created  State = "created"
	Running  State = "running"
	Stopping State = "stopping"
	Stopped  State = "stopped"
)

const (
	Start        Event = "start"
	Submit       Event = "submit"
	BatchOK      Event = "batch-ok"
	BatchError   Event = "batch-error"
	BatchTimeout Event = "batch-timeout"
	Stop         Event = "stop"
	CrashRestart Event = "crash-restart"
	RunLoopExit  Event = "run-loop-exit"
)

// The answers of a refusing cell that a caller sees.
var (
	// ErrNotRunning: the writer was never started (created x submit).
	ErrNotRunning = errors.New("catalog: writer is not running")
	// ErrStopped: the writer is stopping or has stopped.
	ErrStopped = errors.New("catalog: writer is stopped")
)

var allStates = []State{Created, Running, Stopping, Stopped}

var allEvents = []Event{Start, Submit, BatchOK, BatchError, BatchTimeout, Stop, CrashRestart, RunLoopExit}

const na = "not-applicable"

// Table is the machine file migration/design/machines/commit-coordinator.md.
var Table = table.New("commit-coordinator", allStates, allEvents,
	// created
	table.Go(Created, Start, Running),
	table.Refuse[State, Event](Created, Submit, "ErrNotRunning"),
	table.Refuse[State, Event](Created, BatchOK, na),
	table.Refuse[State, Event](Created, BatchError, na),
	table.Go(Created, BatchTimeout, Created),
	table.Go(Created, Stop, Stopped),
	table.Go(Created, CrashRestart, Created),
	table.Go(Created, RunLoopExit, Stopped), // a recovered panic of the run loop (amendment 540)
	// running
	table.Go(Running, Start, Running),
	table.Go(Running, Submit, Running),
	table.Go(Running, BatchOK, Running),
	table.Go(Running, BatchError, Running),
	table.Go(Running, BatchTimeout, Running),
	table.Go(Running, Stop, Stopping),
	table.Go(Running, CrashRestart, Created),
	table.Go(Running, RunLoopExit, Stopped), // a recovered panic of the run loop (amendment 540)
	// stopping
	table.Refuse[State, Event](Stopping, Start, "no-op: stopped true"),
	table.Refuse[State, Event](Stopping, Submit, "ErrStopped"),
	table.Go(Stopping, BatchOK, Stopping),
	table.Go(Stopping, BatchError, Stopping),
	table.Go(Stopping, BatchTimeout, Stopping),
	table.Go(Stopping, Stop, Stopping),
	table.Go(Stopping, CrashRestart, Created),
	table.Go(Stopping, RunLoopExit, Stopped),
	// stopped
	table.Refuse[State, Event](Stopped, Start, "no-op"),
	table.Refuse[State, Event](Stopped, Submit, "ErrStopped"),
	table.Refuse[State, Event](Stopped, BatchOK, na),
	table.Refuse[State, Event](Stopped, BatchError, na),
	table.Go(Stopped, BatchTimeout, Stopped),
	table.Go(Stopped, Stop, Stopped),
	table.Go(Stopped, CrashRestart, Created),
	table.Refuse[State, Event](Stopped, RunLoopExit, na),
)

// Step takes event in state s. Every cell of this table has exactly one next
// state or only refuses, so the result is deterministic: next is the state
// after the event, and err is the refusal (next is then s, nothing changed).
func Step(s State, e Event) (next State, err error) {
	outcomes, refusal := Table.Step(s, e)
	if refusal != nil {
		return s, refusal
	}
	if len(outcomes) != 1 || outcomes[0].Kind != table.To {
		// Not reachable: New checked the cells. Refuse rather than guess.
		return s, fmt.Errorf("commit-coordinator: cell (%s, %s) has no single next state", s, e)
	}
	return outcomes[0].State, nil
}

// DecideSubmit is what a submission is answered in state s: nil when it may
// be queued (running), ErrNotRunning in created, ErrStopped in stopping and
// stopped. An unknown state is refused as not running.
func DecideSubmit(s State) error {
	if _, err := Step(s, Submit); err != nil {
		if s == Stopping || s == Stopped {
			return ErrStopped
		}
		return ErrNotRunning
	}
	return nil
}
