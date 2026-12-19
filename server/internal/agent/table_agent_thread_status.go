package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-thread-status (DESIGN 5.3): the cells of
// migration/design/machines/agent-thread-status.md, checked cell by cell by tabletest.Conform.

// ThreadState is a state of agent-thread-status; its text is the row label of the machine file.
type ThreadState string

// ThreadEvent is an event of agent-thread-status; its text is the column of the machine file.
type ThreadEvent string

// States of agent-thread-status.
const (
	ThreadNone                 ThreadState = "(none)"
	ThreadActiveIdle           ThreadState = "active / idle"
	ThreadActiveRunning        ThreadState = "active / running"
	ThreadAwaitingConfirmation ThreadState = "awaiting_confirmation"
	ThreadCompleted            ThreadState = "completed"
	ThreadCancelled            ThreadState = "cancelled"
	ThreadFailed               ThreadState = "failed"
)

// Events of agent-thread-status.
const (
	ThreadOnUEnsureThread   ThreadEvent = "U ensure-thread"
	ThreadOnBBindRun        ThreadEvent = "B bind-run"
	ThreadOnWRunAwaiting    ThreadEvent = "W run-awaiting"
	ThreadOnCRunCompleted   ThreadEvent = "C run-completed"
	ThreadOnXRunCancelled   ThreadEvent = "X run-cancelled"
	ThreadOnFRunFailed      ThreadEvent = "F run-failed"
	ThreadOnRResumeAccepted ThreadEvent = "R resume-accepted"
	ThreadOnHRestart        ThreadEvent = "H restart"
)

var threadTableStates = []ThreadState{ThreadNone, ThreadActiveIdle, ThreadActiveRunning, ThreadAwaitingConfirmation, ThreadCompleted, ThreadCancelled, ThreadFailed}
var threadTableEvents = []ThreadEvent{ThreadOnUEnsureThread, ThreadOnBBindRun, ThreadOnWRunAwaiting, ThreadOnCRunCompleted, ThreadOnXRunCancelled, ThreadOnFRunFailed, ThreadOnRResumeAccepted, ThreadOnHRestart}

// ThreadTable is migration/design/machines/agent-thread-status.md.
var ThreadTable = table.New("agent-thread-status", threadTableStates, threadTableEvents,
	// (none)
	table.Go(ThreadNone, ThreadOnUEnsureThread, ThreadActiveIdle),
	table.Refuse[ThreadState, ThreadEvent](ThreadNone, ThreadOnBBindRun, "no thread row: GetAgentThread misses, sql.ErrNoRows"),
	table.Refuse[ThreadState, ThreadEvent](ThreadNone, ThreadOnWRunAwaiting, "FinishAgentThread matches no row"),
	table.Refuse[ThreadState, ThreadEvent](ThreadNone, ThreadOnCRunCompleted, "FinishAgentThread matches no row"),
	table.Refuse[ThreadState, ThreadEvent](ThreadNone, ThreadOnXRunCancelled, "FinishAgentThread matches no row"),
	table.Refuse[ThreadState, ThreadEvent](ThreadNone, ThreadOnFRunFailed, "FinishAgentThread matches no row"),
	table.Refuse[ThreadState, ThreadEvent](ThreadNone, ThreadOnRResumeAccepted, "no thread row: sql.ErrNoRows, 404 \"Missing or stale confirmation\""),
	table.Go(ThreadNone, ThreadOnHRestart, ThreadNone),
	// active / idle
	table.Go(ThreadActiveIdle, ThreadOnUEnsureThread, ThreadActiveIdle),
	table.Go(ThreadActiveIdle, ThreadOnBBindRun, ThreadActiveRunning),
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveIdle, ThreadOnWRunAwaiting, "`active_run_id = run` matches none"),
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveIdle, ThreadOnCRunCompleted, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveIdle, ThreadOnXRunCancelled, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveIdle, ThreadOnFRunFailed, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveIdle, ThreadOnRResumeAccepted, "`thread.Status != \"awaiting_confirmation\"`"),
	table.Go(ThreadActiveIdle, ThreadOnHRestart, ThreadActiveIdle),
	// active / running
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveRunning, ThreadOnUEnsureThread, "`WHERE agent_threads.active_run_id IS NULL`; no row returned -> `sql.ErrNoRows` -> HTTP 400"),
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveRunning, ThreadOnBBindRun, "`active_run_id IS NULL`; \"agent thread already has an active run\""),
	table.Go(ThreadActiveRunning, ThreadOnWRunAwaiting, ThreadAwaitingConfirmation),
	table.Go(ThreadActiveRunning, ThreadOnCRunCompleted, ThreadCompleted),
	table.Go(ThreadActiveRunning, ThreadOnXRunCancelled, ThreadCancelled),
	table.Go(ThreadActiveRunning, ThreadOnFRunFailed, ThreadFailed),
	table.Refuse[ThreadState, ThreadEvent](ThreadActiveRunning, ThreadOnRResumeAccepted, "refused"),
	table.Go(ThreadActiveRunning, ThreadOnHRestart, ThreadCancelled, ThreadCompleted),
	// awaiting_confirmation
	table.Refuse[ThreadState, ThreadEvent](ThreadAwaitingConfirmation, ThreadOnUEnsureThread, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadAwaitingConfirmation, ThreadOnBBindRun, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadAwaitingConfirmation, ThreadOnWRunAwaiting, "not-applicable"),
	table.Go(ThreadAwaitingConfirmation, ThreadOnCRunCompleted, ThreadCompleted),
	table.Go(ThreadAwaitingConfirmation, ThreadOnXRunCancelled, ThreadCancelled),
	table.Refuse[ThreadState, ThreadEvent](ThreadAwaitingConfirmation, ThreadOnFRunFailed, "not-applicable"),
	table.Go(ThreadAwaitingConfirmation, ThreadOnRResumeAccepted, ThreadActiveRunning).OrRefuse("sql.ErrNoRows, 404 \"Missing or stale confirmation\": the thread's policy_version is not the current one, or it names no run"),
	table.Go(ThreadAwaitingConfirmation, ThreadOnHRestart, ThreadAwaitingConfirmation),
	// completed
	table.Go(ThreadCompleted, ThreadOnUEnsureThread, ThreadCompleted),
	table.Go(ThreadCompleted, ThreadOnBBindRun, ThreadActiveRunning),
	table.Refuse[ThreadState, ThreadEvent](ThreadCompleted, ThreadOnWRunAwaiting, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCompleted, ThreadOnCRunCompleted, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCompleted, ThreadOnXRunCancelled, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCompleted, ThreadOnFRunFailed, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCompleted, ThreadOnRResumeAccepted, "refused"),
	table.Go(ThreadCompleted, ThreadOnHRestart, ThreadCompleted),
	// cancelled
	table.Go(ThreadCancelled, ThreadOnUEnsureThread, ThreadCancelled),
	table.Go(ThreadCancelled, ThreadOnBBindRun, ThreadActiveRunning),
	table.Refuse[ThreadState, ThreadEvent](ThreadCancelled, ThreadOnWRunAwaiting, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCancelled, ThreadOnCRunCompleted, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCancelled, ThreadOnXRunCancelled, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCancelled, ThreadOnFRunFailed, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadCancelled, ThreadOnRResumeAccepted, "refused"),
	table.Go(ThreadCancelled, ThreadOnHRestart, ThreadCancelled),
	// failed
	table.Go(ThreadFailed, ThreadOnUEnsureThread, ThreadFailed),
	table.Go(ThreadFailed, ThreadOnBBindRun, ThreadActiveRunning),
	table.Refuse[ThreadState, ThreadEvent](ThreadFailed, ThreadOnWRunAwaiting, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadFailed, ThreadOnCRunCompleted, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadFailed, ThreadOnXRunCancelled, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadFailed, ThreadOnFRunFailed, "refused"),
	table.Refuse[ThreadState, ThreadEvent](ThreadFailed, ThreadOnRResumeAccepted, "refused"),
	table.Go(ThreadFailed, ThreadOnHRestart, ThreadFailed),
)
