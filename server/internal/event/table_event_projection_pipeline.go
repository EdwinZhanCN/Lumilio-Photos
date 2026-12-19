package event

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine event-projection-pipeline (DESIGN 5.3): the cells of
// migration/design/machines/event-projection-pipeline.md, checked cell by cell by tabletest.Conform.

// PipelineState is a state of event-projection-pipeline; its text is the row label of the machine file.
type PipelineState string

// PipelineEvent is an event of event-projection-pipeline; its text is the column of the machine file.
type PipelineEvent string

// States of event-projection-pipeline.
const (
	PipeAbsent         PipelineState = "Absent"
	PipePending        PipelineState = "pending"
	PipeApplied        PipelineState = "applied"
	PipeTerminalFailed PipelineState = "terminal-failed"
)

// Events of event-projection-pipeline.
const (
	PipeOnFactChanged      PipelineEvent = "fact-changed"
	PipeOnRebuildRequested PipelineEvent = "rebuild-requested"
	PipeOnResumeUnpaused   PipelineEvent = "resume-unpaused"
	PipeOnRetryFailed      PipelineEvent = "retry-failed"
	PipeOnSchedulerPass    PipelineEvent = "scheduler-pass"
	PipeOnCommitMatching   PipelineEvent = "commit-matching"
	PipeOnCommitMismatch   PipelineEvent = "commit-mismatch"
	PipeOnCommitRejected   PipelineEvent = "commit-rejected"
	PipeOnTerminalFailure  PipelineEvent = "terminal-failure"
	PipeOnJobExhausted     PipelineEvent = "job-exhausted"
	PipeOnRestart          PipelineEvent = "restart"
	PipeOnTimeout          PipelineEvent = "timeout"
)

var pipelineTableStates = []PipelineState{PipeAbsent, PipePending, PipeApplied, PipeTerminalFailed}
var pipelineTableEvents = []PipelineEvent{PipeOnFactChanged, PipeOnRebuildRequested, PipeOnResumeUnpaused, PipeOnRetryFailed, PipeOnSchedulerPass, PipeOnCommitMatching, PipeOnCommitMismatch, PipeOnCommitRejected, PipeOnTerminalFailure, PipeOnJobExhausted, PipeOnRestart, PipeOnTimeout}

// PipelineTable is migration/design/machines/event-projection-pipeline.md.
var PipelineTable = table.New("event-projection-pipeline", pipelineTableStates, pipelineTableEvents,
	// Absent
	table.Go(PipeAbsent, PipeOnFactChanged, PipePending),
	table.Go(PipeAbsent, PipeOnRebuildRequested, PipePending),
	table.Go(PipeAbsent, PipeOnResumeUnpaused, PipePending),
	table.Refuse[PipelineState, PipelineEvent](PipeAbsent, PipeOnRetryFailed, "no row matches terminal_error IS NOT NULL"),
	table.Refuse[PipelineState, PipelineEvent](PipeAbsent, PipeOnSchedulerPass, "no row"),
	// pending
	table.Go(PipePending, PipeOnFactChanged, PipePending),
	table.Go(PipePending, PipeOnRebuildRequested, PipePending),
	table.Go(PipePending, PipeOnResumeUnpaused, PipePending),
	table.Refuse[PipelineState, PipelineEvent](PipePending, PipeOnRetryFailed, "row has no terminal_error"),
	table.Go(PipePending, PipeOnSchedulerPass, PipePending),
	// applied
	table.Go(PipeApplied, PipeOnFactChanged, PipePending),
	table.Go(PipeApplied, PipeOnRebuildRequested, PipePending),
	table.Go(PipeApplied, PipeOnResumeUnpaused, PipePending),
	table.Refuse[PipelineState, PipelineEvent](PipeApplied, PipeOnRetryFailed, "no terminal_error"),
	table.Refuse[PipelineState, PipelineEvent](PipeApplied, PipeOnSchedulerPass, "nothing pending"),
	// terminal-failed
	table.Go(PipeTerminalFailed, PipeOnFactChanged, PipePending),
	table.Go(PipeTerminalFailed, PipeOnRebuildRequested, PipePending),
	table.Go(PipeTerminalFailed, PipeOnResumeUnpaused, PipePending),
	table.Go(PipeTerminalFailed, PipeOnRetryFailed, PipePending),
	table.Refuse[PipelineState, PipelineEvent](PipeTerminalFailed, PipeOnSchedulerPass, "not terminal-failed"),
	// Absent
	table.Refuse[PipelineState, PipelineEvent](PipeAbsent, PipeOnCommitMatching, "sql.ErrNoRows - OutcomeStale"),
	table.Refuse[PipelineState, PipelineEvent](PipeAbsent, PipeOnCommitMismatch, "OutcomeStale"),
	table.Refuse[PipelineState, PipelineEvent](PipeAbsent, PipeOnCommitRejected, "no row"),
	table.Refuse[PipelineState, PipelineEvent](PipeAbsent, PipeOnTerminalFailure, "UPDATE matches no row"),
	table.Go(PipeAbsent, PipeOnJobExhausted, PipeAbsent),
	table.Go(PipeAbsent, PipeOnRestart, PipeAbsent),
	// pending
	table.Go(PipePending, PipeOnCommitMatching, PipeApplied),
	table.Go(PipePending, PipeOnCommitMismatch, PipePending),
	table.Go(PipePending, PipeOnCommitRejected, PipePending),
	table.Go(PipePending, PipeOnTerminalFailure, PipeTerminalFailed, PipePending),
	table.Go(PipePending, PipeOnJobExhausted, PipePending),
	table.Go(PipePending, PipeOnRestart, PipePending),
	// applied
	table.Go(PipeApplied, PipeOnCommitMatching, PipeApplied),
	table.Go(PipeApplied, PipeOnCommitMismatch, PipeApplied),
	table.Go(PipeApplied, PipeOnCommitRejected, PipeApplied),
	table.Refuse[PipelineState, PipelineEvent](PipeApplied, PipeOnTerminalFailure, "nothing applies"),
	table.Go(PipeApplied, PipeOnJobExhausted, PipeApplied),
	table.Go(PipeApplied, PipeOnRestart, PipeApplied),
	// terminal-failed
	table.Go(PipeTerminalFailed, PipeOnCommitMatching, PipeApplied),
	table.Go(PipeTerminalFailed, PipeOnCommitMismatch, PipeTerminalFailed),
	table.Go(PipeTerminalFailed, PipeOnCommitRejected, PipeTerminalFailed),
	table.Go(PipeTerminalFailed, PipeOnTerminalFailure, PipeTerminalFailed),
	table.Go(PipeTerminalFailed, PipeOnJobExhausted, PipeTerminalFailed),
	table.Go(PipeTerminalFailed, PipeOnRestart, PipeTerminalFailed),
	// Absent
	table.Go(PipeAbsent, PipeOnTimeout, PipeAbsent),
	// pending
	table.Go(PipePending, PipeOnTimeout, PipePending),
	// applied
	table.Go(PipeApplied, PipeOnTimeout, PipeApplied),
	// terminal-failed
	table.Go(PipeTerminalFailed, PipeOnTimeout, PipeTerminalFailed),
)
