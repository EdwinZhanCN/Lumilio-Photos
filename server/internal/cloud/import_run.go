package cloud

import (
	"errors"
	"fmt"
)

// Decisions of the machine cloud-import-run (cloud-import-run.md).

// StatusOfRun reads a stored `status` as a state. A row never holds Absent.
func StatusOfRun(s string) (ImportRunState, bool) {
	st := ImportRunState(s)
	switch st {
	case RunQueued, RunRunning, RunCancelling, RunCancelled, RunCompleted, RunFailed, RunInterrupted:
		return st, true
	case RunAbsent:
	}
	return "", false
}

// Active reports the states in which an import holds its Repository: the
// single-flight set (sync_service.go:565-571, questions.md E80).
func (s ImportRunState) Active() bool {
	return s == RunQueued || s == RunRunning || s == RunCancelling
}

// ActiveRunStates lists the states Active is true for.
var ActiveRunStates = []ImportRunState{RunQueued, RunRunning, RunCancelling}

// StartFacts are what DecideStart reads, in the order the old start read them.
type StartFacts struct {
	// Binding is the enabled binding of the request (by credential, or the
	// newest enabled one of the Repository). False when there is none.
	BindingFound   bool
	BindingEnabled bool
	// Seen is whether the caller's scope sees the binding's owner.
	Seen bool
	// Credential is the state of the binding's credential; CredAbsent when
	// the row is missing.
	Credential CredentialState
	// Active is the state of a run of the Repository that holds it (queued,
	// running or cancelling); the zero value for none.
	Active ImportRunState
}

// DecideStart is event start, stepped from Absent: the row to insert under a
// fresh id is queued. It refuses, in the old order (sync_service.go:524-571),
// with ErrNoBinding, ErrBindingDisabled, ErrAccessDenied, ErrNotFound
// (credential row gone), ErrNotConnected (other rows' refusals, no outcome of
// this machine: amendments 509, 526), and with Absent x start's single-flight
// refusal, the insert's fence, wrapped in ErrImportRunning when a run of the
// Repository is active (amendment 526); the active run's own row is not
// stepped. Admission (sync_service.go:556-562) comes between
// the not-connected and single-flight refusals and is the caller's: a caller
// decides with Active empty, runs admission, then decides again with Active
// set (store.StartRun does). Activity (:576) comes after and is the caller's.
func DecideStart(f StartFacts) (ImportRunState, error) {
	switch {
	case !f.BindingFound:
		return RunAbsent, ErrNoBinding
	case !f.BindingEnabled:
		return RunAbsent, ErrBindingDisabled
	case !f.Seen:
		return RunAbsent, ErrAccessDenied
	case f.Credential == CredAbsent:
		return RunAbsent, ErrNotFound
	case f.Credential != CredConnected:
		return RunAbsent, ErrNotConnected
	}
	switch {
	case f.Active.Active():
		return RunAbsent, refuseAs(ImportRunTable, RunAbsent, RunOnStart, ErrImportRunning)
	case f.Active != "":
		return RunAbsent, fmt.Errorf("%w: %s holds no Repository", ErrInvalid, f.Active)
	}
	to, _, err := take(ImportRunTable, RunAbsent, RunOnStart, RunQueued)
	return to, err
}

// DecideMarkStarted is event mark-started: queued to running; every other
// state refuses it (cloud_credentials.sql:146 `status = 'queued'`).
func DecideMarkStarted(from ImportRunState) (ImportRunState, error) {
	to, _, err := take(ImportRunTable, from, RunOnMarkStarted, RunRunning)
	return to, err
}

// Finish is how the run's goroutine ended.
type Finish int

const (
	// FinishOK: the consumer returned no error (event finish-ok).
	FinishOK Finish = iota + 1
	// FinishError: the consumer returned an error (finish-error).
	FinishError
	// FinishCancelled: the goroutine's context was cancelled (ctx-cancel).
	FinishCancelled
)

// Event is the event of the cell a finish reads.
func (f Finish) Event() ImportRunEvent {
	switch f {
	case FinishOK:
		return RunOnFinishOk
	case FinishError:
		return RunOnFinishError
	case FinishCancelled:
		return RunOnCtxCancel
	}
	return ""
}

// State is the state the finish writes.
func (f Finish) State() ImportRunState {
	switch f {
	case FinishOK:
		return RunCompleted
	case FinishError:
		return RunFailed
	case FinishCancelled:
		return RunInterrupted
	}
	return ""
}

// DecideFinish takes a run's end. A cancelling or a cancelled run refuses it
// (the old `status NOT IN ('cancelling','cancelled')`), and so does a run that
// never started or has ended, for a completion; a ctx-cancel that finds a
// run already ended is ignored (changed is false, no error).
func DecideFinish(from ImportRunState, f Finish) (to ImportRunState, changed bool, err error) {
	if f.Event() == "" {
		return from, false, ErrInvalid
	}
	return take(ImportRunTable, from, f.Event(), f.State())
}

// The cancel and resume decisions take owns: that the caller is an
// administrator or the run's owner (the caller's scope sees the run's owner).
// Every existing row's cell in those columns refuses first a caller who does
// not own it, ErrAccessDenied (sync_service.go:684-693; amendment 526); on
// Absent owns is not read.

// DecideBeginCancel is event cancel up to cancelling: queued and running
// become cancelling; a cancelling run stays so; a cancelled run is returned as
// it is (changed false). Every other state refuses with ErrNotCancellable.
func DecideBeginCancel(from ImportRunState, owns bool) (to ImportRunState, changed bool, err error) {
	if err := ownerRefusal(ImportRunTable, RunAbsent, from, RunOnCancel, owns, runOwnerRefusal); err != nil {
		return from, false, err
	}
	to, changed, err = takeOwned(ImportRunTable, from, RunOnCancel, RunCancelling)
	return to, changed, notCancellable(err)
}

// DecideFinalizeCancel is event cancel up to cancelled: the cancel is
// finalized once the goroutine has drained (or when no goroutine is active,
// questions.md E75). queued and running may go straight to cancelled.
func DecideFinalizeCancel(from ImportRunState, owns bool) (to ImportRunState, changed bool, err error) {
	if err := ownerRefusal(ImportRunTable, RunAbsent, from, RunOnCancel, owns, runOwnerRefusal); err != nil {
		return from, false, err
	}
	to, changed, err = takeOwned(ImportRunTable, from, RunOnCancel, RunCancelled)
	return to, changed, notCancellable(err)
}

func notCancellable(err error) error {
	if err == nil || errors.Is(err, ErrTarget) {
		return err
	}
	return fmt.Errorf("%w: %w", ErrNotCancellable, err)
}

// DecideResume is event resume: a failed, interrupted or cancelled run is
// resumed by a new queued run (Absent x start); the old row does not change.
// A caller who does not own the run is refused first; every other state
// refuses with ErrNotResumable (Absent: ErrNotFound). The wait for the old
// run's goroutine, at most ImportDrain, and its "still draining" answer are
// the caller's (sync_service.go:762-774; amendment 526).
func DecideResume(from ImportRunState, owns bool) error {
	if from == RunAbsent {
		return ErrNotFound
	}
	if err := ownerRefusal(ImportRunTable, RunAbsent, from, RunOnResume, owns, runOwnerRefusal); err != nil {
		return err
	}
	if _, _, err := takeOwned(ImportRunTable, from, RunOnResume, from); err != nil {
		return fmt.Errorf("%w: %w", ErrNotResumable, err)
	}
	return nil
}

// DecideRecovery is event startup-recovery: what a dead process left active
// is settled (DESIGN 8.2 step 6): cancelling becomes cancelled, queued and
// running become interrupted; every other state is as it was.
func DecideRecovery(from ImportRunState) (ImportRunState, error) {
	want := from
	switch from {
	case RunCancelling:
		want = RunCancelled
	case RunQueued, RunRunning:
		want = RunInterrupted
	case RunAbsent, RunCancelled, RunCompleted, RunFailed, RunInterrupted:
	}
	to, _, err := take(ImportRunTable, from, RunOnStartupRecovery, want)
	return to, err
}
