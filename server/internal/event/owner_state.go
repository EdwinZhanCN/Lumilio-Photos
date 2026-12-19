package event

import (
	"fmt"
)

// OwnerState is one row of event_owner_state, the revision fence of one
// owner's events (INV-22, INV-23). SourceRevision moves in the transaction of
// every fact an event depends on; PublishedRevision is the revision of the last
// publish.
type OwnerState struct {
	Paused            bool
	Revision          uint64
	SourceRevision    uint64
	PublishedRevision uint64
}

// Pending is INV-23: a rebuild is pending while source > published.
func (o OwnerState) Pending() bool { return o.SourceRevision > o.PublishedRevision }

// PauseOf is the state of the row of event-rebuild-pause.
func PauseOf(found, paused bool) PauseState {
	switch {
	case !found:
		return PauseUninitialized
	case paused:
		return PausePaused
	}
	return PauseEnabled
}

// DecideSetPaused is event pause or unpause: the flag is written (inserting the
// row when there is none) and the row is then Paused or Enabled.
func DecideSetPaused(from PauseState, paused bool) (PauseState, error) {
	ev, want := PauseOnUnpause, PauseEnabled
	if paused {
		ev, want = PauseOnPause, PausePaused
	}
	to, _, err := take(PauseTable, from, ev, want)
	return to, err
}

// DecideInit is event init-by-request or init-by-publish: the row is inserted
// when there is none and otherwise left as it is (DO NOTHING).
func DecideInit(from PauseState, ev PauseEvent) (PauseState, error) {
	if ev != PauseOnInitByRequest && ev != PauseOnInitByPublish {
		return from, fmt.Errorf("%w: %v is not an init event", ErrInvalid, ev)
	}
	want := from
	if from == PauseUninitialized {
		want = PauseEnabled
	}
	to, _, err := take(PauseTable, from, ev, want)
	return to, err
}

// DecidePauseRestart is event restart of event-rebuild-pause (startup step 6,
// InitializeBackfill, service.go:72-118): a row is inserted, flag 0, for an
// owner that has none; a row that exists is left as it is, the flag included.
func DecidePauseRestart(from PauseState) (PauseState, error) {
	want := from
	if from == PauseUninitialized {
		want = PauseEnabled
	}
	to, _, err := take(PauseTable, from, PauseOnRestart, want)
	return to, err
}

// DecideFactChanged is event fact-changed on the owner state: the row is
// inserted when there is none (flag 0) and otherwise only its revisions move;
// the flag is untouched.
func DecideFactChanged(from PauseState) (PauseState, error) {
	want := from
	if from == PauseUninitialized {
		want = PauseEnabled
	}
	to, _, err := take(PauseTable, from, PauseOnFactChanged, want)
	return to, err
}

// DecidePublishAttempt is event publish-attempt: a publish reads the flag. A
// row that is Uninitialized is created Enabled first; a Paused one refuses
// with ErrPaused (service.go:574-575).
func DecidePublishAttempt(from PauseState) (PauseState, error) {
	want := from
	if from == PauseUninitialized {
		want = PauseEnabled
	}
	to, _, err := take(PauseTable, from, PauseOnPublishAttempt, want)
	if err != nil && Refused(err) {
		return from, fmt.Errorf("%w: %w", ErrPaused, err)
	}
	return to, err
}

// DecidePublishRevision is the fence of a publish (INV-22): a publish prepared
// at expected is accepted only while the owner's source revision is still
// expected (service.go:576-578). expected 0 means the current revision.
func DecidePublishRevision(source, expected uint64) (uint64, error) {
	if expected == 0 {
		return source, nil
	}
	if source != expected {
		return source, ErrStaleRevision
	}
	return expected, nil
}

// ResumeNeedsRun is guard G1 of unpause: a run is queued and the projection
// requested only when work is pending (source > published) and no run is
// queued or running (commands.go:247-262).
func ResumeNeedsRun(o OwnerState, activeRuns int) bool {
	return o.Pending() && activeRuns == 0
}
