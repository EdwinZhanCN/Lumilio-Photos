package pipeline

import (
	"fmt"
)

// Every function here chooses among the outcomes of one cell of StageTable and
// returns a state only from Step (DESIGN 5.3): a path that writes nothing is
// an outcome of the cell like any other and goes through Step too.

// Outcome is what a request to the table came to, as the old coordinator
// reported it. Duplicate and Stale are refusals of the cell, not errors: the
// store writes nothing and reports them; an error of a decision is a pair the
// cell does not take at all.
type Outcome int

// The outcomes.
const (
	// Applied: the cell took the event and the store writes.
	Applied Outcome = iota + 1
	// Duplicate: the event had been applied already; nothing changes.
	Duplicate
	// Stale: the outcome is not of the row's generation, or the stage is not
	// executable; nothing changes.
	Stale
)

func (o Outcome) String() string {
	switch o {
	case Applied:
		return "applied"
	case Duplicate:
		return "duplicate"
	case Stale:
		return "stale"
	}
	return fmt.Sprintf("outcome(%d)", int(o))
}

// Decision is the cell an event took.
type Decision struct {
	Event   StageEvent
	To      StageState
	Outcome Outcome
}

// refuses checks that a cell refuses the event: the outcomes Duplicate and
// Stale are refusals of the table, and a state whose cell does not refuse
// cannot give them.
func refuses(from StageState, ev StageEvent) error {
	if _, refusal := StageTable.Step(from, ev); refusal == nil {
		return fmt.Errorf("%w: %s x %s does not refuse", ErrTarget, from, ev)
	}
	return nil
}

// DecideRequest is event E1: a request makes the stage pending again, from
// any state including none (legacy: RequestAssetStagesTx); the store bumps the
// desired generation, clears the terminal error and moves the source on.
func DecideRequest(from StageState) (Decision, error) {
	to, err := only(StageTable, from, StageE1RequestStage)
	return Decision{Event: StageE1RequestStage, To: to, Outcome: Applied}, err
}

// DecideSuccess is event E2: the worker finished. matches says the outcome's
// source, pipeline version and desired generation are the row's. A row that is
// not there or whose generation moved on is stale, and this is tested first:
// an applied row of another generation (a job derived before a reprocess whose
// newer generation then applied) is stale too, not a duplicate, and settles no
// receipt (CH:675-677, amendment 499). An applied row of the outcome's own
// generation is a duplicate (the receipts are settled again, CH:698-702); the
// other states apply, a terminal one included, since only a job in flight can
// reach it (CH:703).
func DecideSuccess(from StageState, matches bool) (Decision, error) {
	ev := StageE2StageSuccess
	switch {
	case !matches || from == StageAbsent:
		return Decision{Event: ev, To: from, Outcome: Stale}, refuses(from, ev)
	case from == StageApplied:
		return Decision{Event: ev, To: from, Outcome: Duplicate}, refuses(from, ev)
	}
	to, err := take(StageTable, from, ev, StageApplied)
	return Decision{Event: ev, To: to, Outcome: Applied}, err
}

// TerminalEvent is the event of a terminal code: E4 for unsupported media,
// E5 for exhausted retries.
func TerminalEvent(code string) (StageEvent, error) {
	switch code {
	case CodeUnsupportedMedia:
		return StageE4FailureUnsupported, nil
	case CodeRetryExhausted:
		return StageE5FailureExhausted, nil
	}
	return "", fmt.Errorf("%w: terminal code %q", ErrInvalid, code)
}

// DecideTerminal is event E4 or E5 as the acknowledgement applies it: the stage
// ends with a terminal error. matches is as for DecideSuccess. A generation
// that moved on is stale (CH:672-677); an applied row and a row that is
// already terminal are stale too, as their cells say (applied and terminal x
// E4, E5 name only refused(stale); amendment 499): only the failure recording
// reaches this, and it refuses both before it writes.
//
// TODO(port): the old acknowledgement answered OutcomeDuplicate for an applied
// row of the outcome's own generation (CH:678-680). The cell names only
// refused(stale), so this answers Stale; the path is unreachable, since Fail
// refuses an applied row (store/request.go:291-297) before it acknowledges
// (store/request.go:309).
//
// TODO(port): the old applyAssetStages overwrote the terminal error of a row
// that was terminal already (its UPDATE matches), an outcome terminal x E4 and
// E5 do not name (they refuse as stale). No old caller reaches it, so the cell
// is kept and the event goes through Step.
func DecideTerminal(from StageState, ev StageEvent, matches bool) (Decision, error) {
	if ev != StageE4FailureUnsupported && ev != StageE5FailureExhausted {
		return Decision{}, fmt.Errorf("%w: %s is not a terminal event", ErrInvalid, ev)
	}
	switch {
	case !matches || from == StageAbsent || from == StageApplied || from == StageTerminal:
		return Decision{Event: ev, To: from, Outcome: Stale}, refuses(from, ev)
	}
	to, err := take(StageTable, from, ev, StageTerminal)
	return Decision{Event: ev, To: to, Outcome: Applied}, err
}

// FailureInput is what a failed execution knows.
type FailureInput struct {
	// Current: the stage row is the generation the worker ran (source, version
	// and desired generation), is executable, and its Asset is active and holds
	// the source (legacy: ReadAssetExecutionState).
	Current bool
	// Stored is the failure count of the row's generation; Previous is the count
	// the worker read before it ran. They are the compare-and-swap that stops a
	// replayed acknowledgement from spending another attempt.
	Stored, Previous int
	// Unsupported: the error wraps ErrUnsupportedMedia.
	Unsupported bool
}

// FailureEvent is the event a failure is: E4 for unsupported media, E5 when
// the failure recorded is the last the budget allows, E3 otherwise.
func FailureEvent(unsupported bool, stored int) StageEvent {
	switch {
	case unsupported:
		return StageE4FailureUnsupported
	case stored+1 >= FailureLimit:
		return StageE5FailureExhausted
	}
	return StageE3FailureRetriable
}

// FailureCode is the code of the failure row a failure writes.
func FailureCode(ev StageEvent) string {
	switch ev {
	case StageE4FailureUnsupported:
		return CodeUnsupportedMedia
	case StageE5FailureExhausted:
		return CodeRetryExhausted
	case StageE1RequestStage, StageE2StageSuccess, StageE3FailureRetriable, StageE6CooldownElapsed, StageE7AssetPurged,
		StageE8AssetInactiveOrContentChanged, StageE9Restart, StageE10EnrichPrerequisiteUnready:
	}
	return CodeRetryPending
}

// DecideFailure is events E3, E4 and E5: a worker error is recorded. A count
// outside [0, FailureLimit) is a defect of the caller. A stage that is not
// current is stale; a count that is not the stored one is a duplicate; else the
// failure is recorded and the stage is backing off (E3) or terminal (E4, E5).
func DecideFailure(from StageState, in FailureInput) (Decision, error) {
	if in.Previous < 0 || in.Previous >= FailureLimit {
		return Decision{}, fmt.Errorf("%w: failure count %d", ErrInvalid, in.Previous)
	}
	ev := FailureEvent(in.Unsupported, in.Stored)
	switch {
	case !in.Current || !Executable(from):
		return Decision{Event: ev, To: from, Outcome: Stale}, refuses(from, ev)
	case in.Stored != in.Previous:
		return Decision{Event: ev, To: from, Outcome: Duplicate}, refuses(from, ev)
	}
	want := StageBackingOff
	if ev != StageE3FailureRetriable {
		want = StageTerminal
	}
	to, err := take(StageTable, from, ev, want)
	return Decision{Event: ev, To: to, Outcome: Applied}, err
}

// DecideCooldown is event E6: the clock passes the end of a cooldown. A stage
// backing off is pending then; the other states take it and stay, but a
// pending one refuses (it has no cooldown to end). No write: the state is
// derived.
func DecideCooldown(from StageState) (StageState, error) {
	return only(StageTable, from, StageE6CooldownElapsed)
}

// DecidePurged is event E7: the Asset is purged and its rows go with it by the
// foreign keys; the stage is none.
func DecidePurged(from StageState) (StageState, error) {
	return only(StageTable, from, StageE7AssetPurged)
}

// DecideInactive is event E8: the Asset is not active or holds other content
// than the row's source. The row is untouched and not executable.
func DecideInactive(from StageState) (StageState, error) {
	return only(StageTable, from, StageE8AssetInactiveOrContentChanged)
}

// DecideRestart is event E9: a restart touches no row; the scheduler derives
// the work again.
func DecideRestart(from StageState) (StageState, error) {
	return only(StageTable, from, StageE9Restart)
}

// DecideBlocked is event E10: the enrich stage meets a prerequisite that is
// unapplied or terminal. The row is untouched.
func DecideBlocked(from StageState) (StageState, error) {
	return only(StageTable, from, StageE10EnrichPrerequisiteUnready)
}

// Gate is what a worker may do with a delivery of a stage.
type Gate int

// The gates.
const (
	// Run: the stage is pending, its Asset is current and its prerequisites
	// are applied.
	Run Gate = iota + 1
	// Skip: the delivery is of a generation that is not executable; it ends
	// without work and without a failure.
	Skip
	// Wait: the stage is backing off; the delivery snoozes until the
	// cooldown ends.
	Wait
)

// GateFacts are what the worker's pre-checks read, in the order the old guard
// read them (legacy: app/pipeline_failure.go guardAssetExecution).
type GateFacts struct {
	// State is the state of the stage now.
	State StageState
	// Matches: the delivery's source, version and desired generation are the row's.
	Matches bool
	// AssetCurrent: the Asset is active and holds the row's source.
	AssetCurrent bool
	// Ready: the prerequisites of the stage are applied.
	Ready bool
}

// DecideGate takes the events a worker's pre-checks are: an Asset that is not
// current is E8, a stage whose prerequisites are not applied is E10 (a state
// that is not executable only skips the delivery); a stage backing off waits
// for the end of its cooldown (E6). Every one leaves the row as it is.
func DecideGate(f GateFacts) (Gate, error) {
	switch {
	case !f.AssetCurrent:
		_, err := DecideInactive(f.State)
		return Skip, err
	case !f.Matches || !Executable(f.State):
		return Skip, nil
	case !f.Ready:
		_, err := DecideBlocked(f.State)
		return Skip, err
	case f.State == StageBackingOff:
		to, err := DecideCooldown(f.State)
		if err != nil {
			return Wait, err
		}
		if to != StagePending {
			return Wait, fmt.Errorf("%w: a cooldown ends in %s", ErrTarget, to)
		}
		return Wait, nil
	}
	return Run, nil
}
