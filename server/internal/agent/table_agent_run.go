package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-run (DESIGN 5.3): the cells of
// migration/design/machines/agent-run.md, checked cell by cell by tabletest.Conform.

// RunState is a state of agent-run; its text is the row label of the machine file.
type RunState string

// RunEvent is an event of agent-run; its text is the column of the machine file.
type RunEvent string

// States of agent-run.
const (
	RunNone                 RunState = "(none)"
	RunRunning              RunState = "running"
	RunCancelRequested      RunState = "cancel_requested"
	RunAwaitingConfirmation RunState = "awaiting_confirmation"
	RunCancelled            RunState = "cancelled"
	RunCompleted            RunState = "completed"
	RunFailed               RunState = "failed"
)

// Events of agent-run.
const (
	RunOnAFinishCompleted   RunEvent = "A finish-completed"
	RunOnBFinishInterrupted RunEvent = "B finish-interrupted"
	RunOnCFinishFailed      RunEvent = "C finish-failed"
	RunOnDCancelLive        RunEvent = "D cancel-live"
	RunOnECancelNoHandle    RunEvent = "E cancel-no-handle"
	RunOnFCancelAck         RunEvent = "F cancel-ack"
	RunOnGResumeConsume     RunEvent = "G resume-consume"
	RunOnHRestart           RunEvent = "H restart"
	RunOnTTimeout           RunEvent = "T timeout"
	RunOnNCreate            RunEvent = "N create"
	RunOnPCreatePrepared    RunEvent = "P create-prepared"
)

var runTableStates = []RunState{RunNone, RunRunning, RunCancelRequested, RunAwaitingConfirmation, RunCancelled, RunCompleted, RunFailed}
var runTableEvents = []RunEvent{RunOnAFinishCompleted, RunOnBFinishInterrupted, RunOnCFinishFailed, RunOnDCancelLive, RunOnECancelNoHandle, RunOnFCancelAck, RunOnGResumeConsume, RunOnHRestart, RunOnTTimeout, RunOnNCreate, RunOnPCreatePrepared}

// RunTable is migration/design/machines/agent-run.md.
var RunTable = table.New("agent-run", runTableStates, runTableEvents,
	// (none)
	table.Refuse[RunState, RunEvent](RunNone, RunOnAFinishCompleted, "no row: FinishAgentRun matches none"),
	table.Refuse[RunState, RunEvent](RunNone, RunOnBFinishInterrupted, "no row: FinishAgentRun matches none"),
	table.Refuse[RunState, RunEvent](RunNone, RunOnCFinishFailed, "no row: FinishAgentRun matches none"),
	table.Refuse[RunState, RunEvent](RunNone, RunOnDCancelLive, "no run of the user's thread: RequestAgentRunCancel and GetAgentRun miss, sql.ErrNoRows, 404"),
	table.Refuse[RunState, RunEvent](RunNone, RunOnECancelNoHandle, "no run of the user's thread, as D: 404"),
	table.Refuse[RunState, RunEvent](RunNone, RunOnFCancelAck, "no row: FinishAgentRun matches none"),
	table.Refuse[RunState, RunEvent](RunNone, RunOnGResumeConsume, "no row: the consume's UPDATE matches none, sql.ErrNoRows, 404"),
	table.Go(RunNone, RunOnHRestart, RunNone),
	table.Go(RunNone, RunOnTTimeout, RunNone),
	table.Go(RunNone, RunOnNCreate, RunRunning).OrRefuse("ErrActiveRun: UNIQUE idx_agent_runs_one_active_thread, another run of the thread is active and live; nothing written"),
	table.Go(RunNone, RunOnPCreatePrepared, RunRunning),
	// running
	table.Go(RunRunning, RunOnAFinishCompleted, RunCompleted),
	table.Go(RunRunning, RunOnBFinishInterrupted, RunAwaitingConfirmation),
	table.Go(RunRunning, RunOnCFinishFailed, RunFailed),
	table.Go(RunRunning, RunOnDCancelLive, RunCancelRequested),
	table.Refuse[RunState, RunEvent](RunRunning, RunOnECancelNoHandle, "not-applicable"),
	table.Go(RunRunning, RunOnFCancelAck, RunCancelled, RunCompleted),
	table.Refuse[RunState, RunEvent](RunRunning, RunOnGResumeConsume, "`status = 'awaiting_confirmation'` required"),
	table.Go(RunRunning, RunOnHRestart, RunCancelled, RunCompleted),
	table.Go(RunRunning, RunOnTTimeout, RunRunning),
	table.Go(RunRunning, RunOnNCreate, RunRunning),
	table.Go(RunRunning, RunOnPCreatePrepared, RunRunning),
	// cancel_requested
	table.Go(RunCancelRequested, RunOnAFinishCompleted, RunCompleted),
	table.Go(RunCancelRequested, RunOnBFinishInterrupted, RunAwaitingConfirmation),
	table.Go(RunCancelRequested, RunOnCFinishFailed, RunFailed),
	table.Go(RunCancelRequested, RunOnDCancelLive, RunCancelRequested),
	table.Go(RunCancelRequested, RunOnECancelNoHandle, RunCancelled, RunCompleted),
	table.Go(RunCancelRequested, RunOnFCancelAck, RunCancelled, RunCompleted),
	table.Refuse[RunState, RunEvent](RunCancelRequested, RunOnGResumeConsume, "refused"),
	table.Go(RunCancelRequested, RunOnHRestart, RunCancelled, RunCompleted),
	table.Go(RunCancelRequested, RunOnTTimeout, RunCancelRequested),
	table.Go(RunCancelRequested, RunOnNCreate, RunCancelRequested),
	table.Go(RunCancelRequested, RunOnPCreatePrepared, RunCancelRequested),
	// awaiting_confirmation
	table.Refuse[RunState, RunEvent](RunAwaitingConfirmation, RunOnAFinishCompleted, "not-applicable"),
	table.Refuse[RunState, RunEvent](RunAwaitingConfirmation, RunOnBFinishInterrupted, "not-applicable"),
	table.Refuse[RunState, RunEvent](RunAwaitingConfirmation, RunOnCFinishFailed, "not-applicable"),
	table.Go(RunAwaitingConfirmation, RunOnDCancelLive, RunAwaitingConfirmation),
	table.Go(RunAwaitingConfirmation, RunOnECancelNoHandle, RunCancelled, RunCompleted),
	table.Refuse[RunState, RunEvent](RunAwaitingConfirmation, RunOnFCancelAck, "not-applicable"),
	table.Go(RunAwaitingConfirmation, RunOnGResumeConsume, RunCompleted),
	table.Go(RunAwaitingConfirmation, RunOnHRestart, RunAwaitingConfirmation),
	table.Go(RunAwaitingConfirmation, RunOnTTimeout, RunAwaitingConfirmation),
	table.Go(RunAwaitingConfirmation, RunOnNCreate, RunAwaitingConfirmation),
	table.Go(RunAwaitingConfirmation, RunOnPCreatePrepared, RunAwaitingConfirmation),
	// cancelled
	table.Refuse[RunState, RunEvent](RunCancelled, RunOnAFinishCompleted, "`status NOT IN ('cancelled','completed','failed')`"),
	table.Refuse[RunState, RunEvent](RunCancelled, RunOnBFinishInterrupted, "refused"),
	table.Refuse[RunState, RunEvent](RunCancelled, RunOnCFinishFailed, "refused"),
	table.Refuse[RunState, RunEvent](RunCancelled, RunOnDCancelLive, "`RequestAgentRunCancel` WHERE `status IN (running,cancel_requested,awaiting_confirmation)` matches none; `CancelRun` returns existing status, 200"),
	table.Refuse[RunState, RunEvent](RunCancelled, RunOnECancelNoHandle, "refused"),
	table.Refuse[RunState, RunEvent](RunCancelled, RunOnFCancelAck, "refused"),
	table.Refuse[RunState, RunEvent](RunCancelled, RunOnGResumeConsume, "refused"),
	table.Go(RunCancelled, RunOnHRestart, RunCancelled),
	table.Go(RunCancelled, RunOnTTimeout, RunCancelled),
	table.Go(RunCancelled, RunOnNCreate, RunCancelled),
	table.Go(RunCancelled, RunOnPCreatePrepared, RunCancelled),
	// completed
	table.Refuse[RunState, RunEvent](RunCompleted, RunOnAFinishCompleted, "refused"),
	table.Refuse[RunState, RunEvent](RunCompleted, RunOnBFinishInterrupted, "refused"),
	table.Refuse[RunState, RunEvent](RunCompleted, RunOnCFinishFailed, "refused"),
	table.Refuse[RunState, RunEvent](RunCompleted, RunOnDCancelLive, "refused"),
	table.Refuse[RunState, RunEvent](RunCompleted, RunOnECancelNoHandle, "refused"),
	table.Refuse[RunState, RunEvent](RunCompleted, RunOnFCancelAck, "refused"),
	table.Refuse[RunState, RunEvent](RunCompleted, RunOnGResumeConsume, "refused"),
	table.Go(RunCompleted, RunOnHRestart, RunCompleted),
	table.Go(RunCompleted, RunOnTTimeout, RunCompleted),
	table.Go(RunCompleted, RunOnNCreate, RunCompleted),
	table.Go(RunCompleted, RunOnPCreatePrepared, RunCompleted),
	// failed
	table.Refuse[RunState, RunEvent](RunFailed, RunOnAFinishCompleted, "refused"),
	table.Refuse[RunState, RunEvent](RunFailed, RunOnBFinishInterrupted, "refused"),
	table.Refuse[RunState, RunEvent](RunFailed, RunOnCFinishFailed, "refused"),
	table.Refuse[RunState, RunEvent](RunFailed, RunOnDCancelLive, "refused"),
	table.Refuse[RunState, RunEvent](RunFailed, RunOnECancelNoHandle, "refused"),
	table.Refuse[RunState, RunEvent](RunFailed, RunOnFCancelAck, "refused"),
	table.Refuse[RunState, RunEvent](RunFailed, RunOnGResumeConsume, "refused"),
	table.Go(RunFailed, RunOnHRestart, RunFailed),
	table.Go(RunFailed, RunOnTTimeout, RunFailed),
	table.Go(RunFailed, RunOnNCreate, RunFailed),
	table.Go(RunFailed, RunOnPCreatePrepared, RunFailed),
)
