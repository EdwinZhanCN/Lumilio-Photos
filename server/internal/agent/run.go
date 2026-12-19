package agent

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/table"
)

// The thread and run values of the catalog (agent_threads, agent_runs) and the
// decisions of the machines agent-thread-status, agent-thread-mode, agent-run,
// agent-run-activation and agent-checkpoint.

// ErrResumeLost is a resume whose prepared run changed under it: the activate
// transaction matched no prepared run ("prepared agent run changed
// concurrently", agent_service.go:282).
var ErrResumeLost = errors.New("agent: prepared agent run changed concurrently")

// CheckpointKey is the key of a thread's checkpoint (agent_service.go:75).
func CheckpointKey(user int64, thread string) string {
	return fmt.Sprintf("u:%d:t:%s", user, thread)
}

// ThreadOf is the state of a thread row: the status it holds, and for an
// `active` thread whether a run is bound (agent-thread-status). A status the
// CHECK does not allow is ErrInvalid.
func ThreadOf(status string, bound bool) (ThreadState, error) {
	switch status {
	case "active":
		if bound {
			return ThreadActiveRunning, nil
		}
		return ThreadActiveIdle, nil
	case "awaiting_confirmation":
		return ThreadAwaitingConfirmation, nil
	case "completed":
		return ThreadCompleted, nil
	case "cancelled":
		return ThreadCancelled, nil
	case "failed":
		return ThreadFailed, nil
	}
	return "", fmt.Errorf("%w: thread status %q", ErrInvalid, status)
}

// ThreadStatus is the text of the status column for a state (`active` for both
// halves of the composite).
func ThreadStatus(s ThreadState) string {
	switch s {
	case ThreadActiveIdle, ThreadActiveRunning:
		return "active"
	case ThreadAwaitingConfirmation, ThreadCompleted, ThreadCancelled, ThreadFailed:
		return string(s)
	case ThreadNone:
		return ""
	}
	return string(s)
}

// RunOf is the state of a run row's status column.
func RunOf(status string) (RunState, error) {
	switch s := RunState(status); s {
	case RunRunning, RunCancelRequested, RunAwaitingConfirmation, RunCancelled, RunCompleted, RunFailed:
		return s, nil
	case RunNone:
		// The row that does not exist: never a stored status.
	}
	return "", fmt.Errorf("%w: run status %q", ErrInvalid, status)
}

// ActivationOf is the state of a run row's activation_state column.
func ActivationOf(state string) (ActivationState, error) {
	switch s := ActivationState(state); s {
	case ActivationPreparedResume, ActivationActive, ActivationTerminal:
		return s, nil
	case ActivationNone:
		// The row that does not exist: never a stored activation.
	}
	return "", fmt.Errorf("%w: run activation %q", ErrInvalid, state)
}

// Terminal reports whether a run state is final (`cancelled`, `completed`,
// `failed`): the finish statement matches no other (agent.sql:94).
func (s RunState) Terminal() bool {
	return s == RunCancelled || s == RunCompleted || s == RunFailed
}

// Live reports whether a run state is one the one-live-run index covers
// (running, cancel_requested, awaiting_confirmation).
func (s RunState) Live() bool {
	return s == RunRunning || s == RunCancelRequested || s == RunAwaitingConfirmation
}

// refusalOf is the refusal of a cell `-> s ; refused(r)` whose guard the caller
// decided against its outcome (a fence the old statement held, a read the old
// code refused on): the cell's own refusal, read by Step. A cell with no
// refusal is ErrTarget, a programming error of the caller.
func refusalOf[S, E comparable](t *table.Table[S, E], from S, ev E) error {
	if _, refusal := t.Step(from, ev); refusal != nil {
		return refusal
	}
	return fmt.Errorf("%w: %s x %v does not refuse", ErrTarget, fmt.Sprint(from), ev)
}

// DecideEnsureThread is the event U ensure-thread of agent-thread-status
// together with N, I, S and M of agent-thread-mode: a chat request creates the
// thread (both stepped from `(none)`, amendment 515) or rewrites its mode and
// bindings, and only while no run is bound (the upsert's WHERE active_run_id
// IS NULL). status and mode are ThreadNone and ModeNone for a thread with no
// row. It returns the states the thread then has. A mode outside the set is the
// I cell's refusal, decided first and wrapped in ErrInvalid; a thread that has a
// run bound, running or awaiting, is U's refusal wrapped in ErrThreadBusy.
func DecideEnsureThread(status ThreadState, mode ModeState, want string) (ThreadState, ModeState, error) {
	m, perr := ParseMode(want)
	if perr != nil {
		if _, err := take(ModeTable, mode, ModeOnIInvalidMode, mode); err != nil {
			return status, mode, fmt.Errorf("%w: %w", perr, err)
		}
		return status, mode, perr
	}
	if status == ThreadNone {
		th, err := take(ThreadTable, status, ThreadOnUEnsureThread, ThreadActiveIdle)
		if err != nil {
			return status, mode, err
		}
		nm, err := take(ModeTable, mode, ModeOnNCreate, m)
		if err != nil {
			return status, mode, err
		}
		return th, nm, nil
	}
	th, err := take(ThreadTable, status, ThreadOnUEnsureThread, status)
	if err != nil {
		return status, mode, fmt.Errorf("%w: %w", ErrThreadBusy, err)
	}
	ev := ModeOnSSetDifferent
	if m == mode {
		ev = ModeOnMSetSame
	}
	nm, err := take(ModeTable, mode, ev, m)
	if err != nil {
		return status, mode, err
	}
	return th, nm, nil
}

// DecideBindRun is the event B bind-run: a new run takes an idle thread (or a
// finished one). A thread with no row is the (none) cell's refusal wrapped in
// ErrNotFound (GetAgentThread misses, agent_service.go:327-330); one that has a
// run is the refusal wrapped in ErrActiveRun.
func DecideBindRun(from ThreadState) (ThreadState, error) {
	to, err := take(ThreadTable, from, ThreadOnBBindRun, ThreadActiveRunning)
	if err != nil {
		if from == ThreadNone {
			return from, fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return from, fmt.Errorf("%w: %w", ErrActiveRun, err)
	}
	return to, nil
}

// DecideCreateRun is the insert of a run row, stepped from `(none)` in
// agent-run and agent-run-activation (amendment 515): a chat request's run
// (agent-run N create, activation create: running, active) or a resume's
// (P create-prepared, create-prepared: running, prepared_resume, outside the
// one-live-run index). liveActive says the thread already has an active live
// run, which idx_agent_runs_one_active_thread refuses for the ordinary insert:
// the N cell's refusal, wrapped in ErrActiveRun. The thread's own refusals
// (agent-thread-status B, or R and agent-thread-mode R for a resume) are
// decided before it.
func DecideCreateRun(prepared, liveActive bool) (RunState, ActivationState, error) {
	if prepared {
		run, err := take(RunTable, RunNone, RunOnPCreatePrepared, RunRunning)
		if err != nil {
			return RunNone, ActivationNone, err
		}
		act, err := take(ActivationTable, ActivationNone, ActivationOnCreatePrepared, ActivationPreparedResume)
		if err != nil {
			return RunNone, ActivationNone, err
		}
		return run, act, nil
	}
	if liveActive {
		return RunNone, ActivationNone, fmt.Errorf("%w: %w", ErrActiveRun, refusalOf(RunTable, RunNone, RunOnNCreate))
	}
	run, err := take(RunTable, RunNone, RunOnNCreate, RunRunning)
	if err != nil {
		return RunNone, ActivationNone, err
	}
	act, err := take(ActivationTable, ActivationNone, ActivationOnCreate, ActivationActive)
	if err != nil {
		return RunNone, ActivationNone, err
	}
	return run, act, nil
}

// DecideRequestCancel is the event D cancel-live, the write of
// RequestAgentRunCancel, taken for every live run whatever the registry holds
// (amendment 516): a running run records the request (cancel_requested), one
// that has it keeps it, an awaiting run keeps its status and gets only the
// timestamp. A final run is the cell's refusal, which the caller answers with
// the stored status (agent_service.go:443-451); a run id that names no run of
// the thread is the (none) cell's refusal wrapped in ErrNotFound (404). Whether
// a handle exists, and so whether E follows, is the registry's answer, asked
// after this write.
func DecideRequestCancel(from RunState) (RunState, error) {
	want := from
	if from == RunRunning {
		want = RunCancelRequested
	}
	to, err := take(RunTable, from, RunOnDCancelLive, want)
	if err != nil {
		if from == RunNone {
			return from, fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return from, err
	}
	if to != want {
		return from, fmt.Errorf("%w: %v x %v left %v", ErrTarget, from, RunOnDCancelLive, to)
	}
	return to, nil
}

// FinishCause says why a run is finished, which column of agent-run the finish
// is: the stream ended (A, B, C by status), the cancel was acknowledged (F), a
// cancel found no handle (E, after D), or startup found the run left by a dead
// process (H).
type FinishCause uint8

const (
	// FinishStream is the end of the event stream: status completed (A),
	// awaiting_confirmation (B) or failed (C).
	FinishStream FinishCause = iota + 1
	// FinishCancelAck is the iterator's CancelError (F).
	FinishCancelAck
	// FinishNoHandle is a cancel with no live handle (E), from the state D
	// left.
	FinishNoHandle
	// FinishRestart is startup recovery (H).
	FinishRestart
)

// FinishFacts are what the finish transaction reads before it writes.
type FinishFacts struct {
	// Run and Activation are RunNone and ActivationNone for a run id that names
	// no row.
	Run        RunState
	Activation ActivationState
	// Thread is the state of the run's thread; Bound says the thread names this
	// run as its active run. A finish of a run the thread no longer names (a
	// second finisher, a prepared resume run, an earlier run) changes its run
	// row and nothing of the thread (amendment 055).
	Thread ThreadState
	Bound  bool
	// Requested is the status the caller finishes the run with: completed,
	// awaiting_confirmation, failed or cancelled.
	Requested RunState
	Cause     FinishCause
	// Committed says an effect with executing_run_id = this run is committed:
	// a cancelled run that committed is finished completed (amendments 151,
	// 057).
	Committed bool
	// HasCheckpoint says the thread's checkpoint exists; a run that ends
	// awaiting without one is finished failed (questions.md F, agent-run C,
	// amendment 517).
	HasCheckpoint bool
}

// FinishPlan is what the finish transaction writes.
type FinishPlan struct {
	// Run is the status the run row takes; Activation its activation_state.
	Run        RunState
	Activation ActivationState
	// Thread is the state the thread row takes when ThreadChanged.
	Thread        ThreadState
	ThreadChanged bool
	// Checkpoint is the state the thread's checkpoint is left in when
	// ThreadChanged (agent-checkpoint A, D or X).
	Checkpoint CheckpointState
	// The four steps that follow a changed thread with a final status
	// (agent-checkpoint D and X, agent-pending-effect L, agent-ref R and D):
	// each says which event the store steps the thread's rows through
	// (DecideCancelEffects, DecideRefRelease, DecideRefDeleteScope) before it
	// writes them.
	DeleteCheckpoint bool
	CancelEffects    bool
	ReleaseRefs      bool
	DeleteRefs       bool
}

func finishEvent(f FinishFacts, status RunState) (RunEvent, error) {
	switch f.Cause {
	case FinishRestart:
		// Recovery asks cancelled; completed is only what DecideFinish makes of
		// that ask after a committed effect (agent-run H; amendments 057, 552).
		if f.Requested == RunCancelled {
			return RunOnHRestart, nil
		}
	case FinishStream:
		switch status {
		case RunCompleted:
			return RunOnAFinishCompleted, nil
		case RunAwaitingConfirmation:
			return RunOnBFinishInterrupted, nil
		case RunFailed:
			return RunOnCFinishFailed, nil
		case RunNone, RunRunning, RunCancelRequested, RunCancelled:
			// not a status a stream ends with
		}
	case FinishCancelAck:
		if status == RunCancelled || status == RunCompleted {
			return RunOnFCancelAck, nil
		}
	case FinishNoHandle:
		if status == RunCancelled || status == RunCompleted {
			return RunOnECancelNoHandle, nil
		}
	}
	return "", fmt.Errorf("%w: finish %v with status %s", ErrInvalid, f.Cause, status)
}

// DecideFinish is the finish transaction of DESIGN 6.3 as a decision: which
// status the run takes, whether the thread follows, and what a final status
// clears. The run's own cell decides first; a refusal (the run is final, or
// awaiting and finished as anything but cancelled) writes nothing, and the
// caller reads the run's status back; a run id that names no row is the (none)
// cell's refusal wrapped in ErrNotFound. A run that ends awaiting while the
// thread has no checkpoint is finished failed, event C, since it cannot be
// resumed (questions.md F; amendment 517). The thread then takes the event of
// the final status, and the checkpoint its own, only when the thread is bound
// to this run.
func DecideFinish(f FinishFacts) (FinishPlan, error) {
	want := f.Requested
	if want == RunAwaitingConfirmation && !f.HasCheckpoint {
		want = RunFailed
	}
	if want == RunCancelled && f.Committed {
		want = RunCompleted
	}
	ev, err := finishEvent(f, want)
	if err != nil {
		return FinishPlan{}, err
	}
	to, err := take(RunTable, f.Run, ev, want)
	if err != nil {
		if f.Run == RunNone {
			return FinishPlan{}, fmt.Errorf("%w: %w", ErrNotFound, err)
		}
		return FinishPlan{}, err
	}
	if to != want {
		return FinishPlan{}, fmt.Errorf("%w: %v x %v left %v", ErrTarget, f.Run, ev, to)
	}
	// The activation machine: a final status ends the run's activation, an
	// awaiting one leaves it.
	var act ActivationState
	if to.Terminal() {
		act, err = take(ActivationTable, f.Activation, ActivationOnFinishTerminal, ActivationTerminal)
	} else {
		act, err = take(ActivationTable, f.Activation, ActivationOnFinishAwaiting, f.Activation)
	}
	if err != nil {
		return FinishPlan{}, err
	}
	plan := FinishPlan{Run: to, Activation: act}
	if !f.Bound {
		return plan, nil
	}
	var tev ThreadEvent
	var tto ThreadState
	switch to {
	case RunAwaitingConfirmation:
		tev, tto = ThreadOnWRunAwaiting, ThreadAwaitingConfirmation
	case RunCompleted:
		tev, tto = ThreadOnCRunCompleted, ThreadCompleted
	case RunCancelled:
		tev, tto = ThreadOnXRunCancelled, ThreadCancelled
	case RunFailed:
		tev, tto = ThreadOnFRunFailed, ThreadFailed
	case RunNone, RunRunning, RunCancelRequested:
		return FinishPlan{}, fmt.Errorf("%w: a finish left the run %v", ErrTarget, to)
	}
	if tto, err = take(ThreadTable, f.Thread, tev, tto); err != nil {
		return FinishPlan{}, err
	}
	plan.Thread, plan.ThreadChanged = tto, true
	cp := CheckpointAbsent
	if f.HasCheckpoint {
		cp = CheckpointPresent
	}
	cev, cto := CheckpointOnAFinishAwaiting, cp
	switch {
	case to == RunCancelled:
		cev, cto = CheckpointOnXFinishCancelled, CheckpointAbsent
	case to.Terminal():
		cev, cto = CheckpointOnDFinishDone, CheckpointAbsent
	}
	if plan.Checkpoint, err = take(CheckpointTable, cp, cev, cto); err != nil {
		return FinishPlan{}, err
	}
	if to.Terminal() {
		plan.DeleteCheckpoint = true
		plan.CancelEffects = to == RunCancelled
		plan.ReleaseRefs = to == RunCompleted || to == RunFailed
		plan.DeleteRefs = to == RunCancelled
	}
	return plan, nil
}

// RecoveryStatus is the status startup recovery finishes a run with (8.2 step
// 6, agent-run H): a run left `running` by a dead process, or one with a
// recorded cancel, is settled cancelled (completed when it committed an effect,
// which DecideFinish decides), as the old later cancel answered; no orphan is
// failed (amendments 057, 552). Final and awaiting runs are durable: ok is
// false.
func RecoveryStatus(from RunState) (RunState, bool) {
	switch from {
	case RunRunning, RunCancelRequested:
		return RunCancelled, true
	case RunNone, RunAwaitingConfirmation, RunCancelled, RunCompleted, RunFailed:
		return from, false
	}
	return from, false
}

// ResumeFacts are what the resume transaction reads: the awaiting run being
// consumed, the prepared run being activated (RunNone and ActivationNone for a
// run id that names no row) and the thread.
type ResumeFacts struct {
	Old           RunState
	OldActivation ActivationState
	New           RunState
	NewActivation ActivationState
	Thread        ThreadState
	// ThreadOnOld says the thread's active run is the old one.
	ThreadOnOld bool
}

// ResumePlan is what the resume transaction writes, each state the target of
// its cell's step.
type ResumePlan struct {
	// Old is the awaiting run's status after agent-run G resume-consume.
	Old RunState
	// OldActivation is the awaiting run's activation after
	// agent-run-activation finish-terminal (the old run in the resume
	// transaction).
	OldActivation ActivationState
	// NewActivation is the prepared run's activation after
	// agent-run-activation activate.
	NewActivation ActivationState
}

// DecideResume is the transaction of agent-run G resume-consume,
// agent-run-activation finish-terminal (the old run) and activate (the new
// one) and agent-thread-status R resume-accepted: the awaiting run becomes
// completed and terminal, the prepared run becomes active, and the thread's
// active run moves to it. A lost race is ErrNotFound (the old run or the
// thread no longer match, sql.ErrNoRows) or ErrResumeLost (the prepared run
// changed, "prepared agent run changed concurrently"), each wrapping the
// cell's refusal.
func DecideResume(f ResumeFacts) (ResumePlan, error) {
	// The consume is fenced on status = 'awaiting_confirmation' AND
	// activation_state = 'active' (agent_service.go:254-268): G's refusal in
	// every other status, and finish-terminal's in (none) and terminal. A
	// prepared_resume row is never awaiting (prepared_resume x finish-awaiting
	// refuses), so G refuses it first.
	old, err := take(RunTable, f.Old, RunOnGResumeConsume, RunCompleted)
	if err != nil {
		return ResumePlan{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	oldAct, err := take(ActivationTable, f.OldActivation, ActivationOnFinishTerminal, ActivationTerminal)
	if err != nil {
		return ResumePlan{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	if old != RunCompleted || oldAct != ActivationTerminal {
		return ResumePlan{}, fmt.Errorf("%w: the consume left %v, %v", ErrTarget, old, oldAct)
	}
	newAct, err := take(ActivationTable, f.NewActivation, ActivationOnActivate, ActivationActive)
	if err == nil && f.New != RunRunning {
		// The cell's guard (amendment 519): status = 'running' is required,
		// and a prepared run a cancel left cancel_requested is refused
		// (agent_service.go:269-282).
		newAct, err = f.NewActivation, refusalOf(ActivationTable, f.NewActivation, ActivationOnActivate)
	}
	if err != nil {
		return ResumePlan{}, fmt.Errorf("%w: %w", ErrResumeLost, err)
	}
	if newAct != ActivationActive {
		return ResumePlan{}, fmt.Errorf("%w: activate left %v", ErrTarget, newAct)
	}
	if !f.ThreadOnOld {
		// The swap is fenced on active_run_id = the old run
		// (agent_service.go:283-295): a thread that no longer names it is the
		// R cell's refusal (sql.ErrNoRows, 404).
		return ResumePlan{}, fmt.Errorf("%w: %w", ErrNotFound, refusalOf(ThreadTable, f.Thread, ThreadOnRResumeAccepted))
	}
	if _, err := take(ThreadTable, f.Thread, ThreadOnRResumeAccepted, ThreadActiveRunning); err != nil {
		return ResumePlan{}, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return ResumePlan{Old: old, OldActivation: oldAct, NewActivation: newAct}, nil
}

// DecideResumable is the read that opens a resume (agent_service.go:356-363),
// the refusals of agent-thread-status R and agent-thread-mode R, decided before
// the prepared run is made (amendment 517): a thread with no row (ThreadNone),
// one that does not await confirmation, and an awaiting one that names no run
// or was left under another policy version are the cell's refusal, wrapped in
// ErrNotFound (404 "Missing or stale confirmation"). The thread's write of R
// (active_run_id swapped to the new run) is Activate's, once the checkpoint
// accepted the resume. It returns the thread's mode.
func DecideResumable(status ThreadState, bound bool, policy int64, mode ModeState) (ModeState, error) {
	if status == ThreadAwaitingConfirmation && (!bound || policy != PolicyVersion) {
		return mode, fmt.Errorf("%w: %w", ErrNotFound, refusalOf(ThreadTable, status, ThreadOnRResumeAccepted))
	}
	if _, err := take(ThreadTable, status, ThreadOnRResumeAccepted, ThreadActiveRunning); err != nil {
		return mode, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	m, err := take(ModeTable, mode, ModeOnRResume, mode)
	if err != nil {
		return mode, fmt.Errorf("%w: %w", ErrNotFound, err)
	}
	return m, nil
}

// DecideCheckpointSave is the event I interrupt-save of agent-checkpoint: the
// checkpoint is written, absent or present, and is present after.
func DecideCheckpointSave(present bool) (CheckpointState, error) {
	state := CheckpointAbsent
	if present {
		state = CheckpointPresent
	}
	return take(CheckpointTable, state, CheckpointOnIInterruptSave, CheckpointPresent)
}

// DecideCheckpointRead is the event R resume-read of agent-checkpoint: a
// resume of a thread with no checkpoint is refused, and the caller finishes
// the prepared run failed ("failed to resume agent", 500).
func DecideCheckpointRead(present bool) error {
	state := CheckpointAbsent
	if present {
		state = CheckpointPresent
	}
	_, err := take(CheckpointTable, state, CheckpointOnRResumeRead, state)
	return err
}
