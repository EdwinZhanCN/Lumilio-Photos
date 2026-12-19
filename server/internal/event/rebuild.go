package event

import "fmt"

// RunOf is the state of a run row; the empty string is Absent.
func RunOf(state string) (RebuildRunState, bool) {
	switch s := RebuildRunState(state); s {
	case RunQueued, RunRunning, RunSucceeded, RunFailed, RunStale:
		return s, true
	case RunAbsent:
	}
	return "", false
}

// IsActiveRun reports a queued or running run: the runs a new request reuses
// and a publish completes (commands.go:128-135, service.go:739-742).
func IsActiveRun(s RebuildRunState) bool { return s == RunQueued || s == RunRunning }

// DecideRequestRebuild is event request-rebuild (and resume-unpaused when the
// guard G2 holds): when the owner has an active run, that run is reused and no
// row is written; otherwise a queued run is inserted. active is the first
// queued or running run of the owner, RunAbsent for none. It returns the state
// of the run the request ends with and whether a row is to be inserted.
func DecideRequestRebuild(ev RebuildRunEvent, active RebuildRunState) (RebuildRunState, bool, error) {
	if ev != RunOnRequestRebuild && ev != RunOnResumeUnpaused {
		return active, false, fmt.Errorf("%w: %v does not request a run", ErrInvalid, ev)
	}
	if IsActiveRun(active) {
		to, _, err := take(RebuildRunTable, active, ev, active)
		return to, false, err
	}
	to, _, err := take(RebuildRunTable, RunAbsent, ev, RunQueued)
	return to, true, err
}

// DecidePublishSuccess is event publish-success on one run of the owner: a
// queued or running run with requested <= published becomes succeeded; every
// other state refuses (service.go:739-745).
func DecidePublishSuccess(from RebuildRunState, requested, published uint64) (RebuildRunState, error) {
	if from != RunAbsent && requested > published {
		return from, fmt.Errorf("%w: run requested revision %d is beyond the published %d", ErrStaleRevision, requested, published)
	}
	to, _, err := take(RebuildRunTable, from, RunOnPublishSuccess, RunSucceeded)
	return to, err
}

// DecideRestart is event restart: a run a dead process left running returns to
// queued; every other state is as it was.
func DecideRestart(from RebuildRunState) (RebuildRunState, error) {
	want := from
	if from == RunRunning {
		want = RunQueued
	}
	to, _, err := take(RebuildRunTable, from, RunOnRestart, want)
	return to, err
}
