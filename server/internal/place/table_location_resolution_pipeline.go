package place

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine location-resolution-pipeline (DESIGN 5.3): the cells of
// migration/design/machines/location-resolution-pipeline.md, checked cell by cell by tabletest.Conform.

// ResolutionState is a state of location-resolution-pipeline; its text is the row label of the machine file.
type ResolutionState string

// ResolutionEvent is an event of location-resolution-pipeline; its text is the column of the machine file.
type ResolutionEvent string

// States of location-resolution-pipeline.
const (
	ResolutionAbsent         ResolutionState = "Absent"
	ResolutionPending        ResolutionState = "pending"
	ResolutionApplied        ResolutionState = "applied"
	ResolutionTerminalFailed ResolutionState = "terminal-failed"
)

// Events of location-resolution-pipeline.
const (
	ResolutionOnRequest         ResolutionEvent = "request"
	ResolutionOnApplyPartial    ResolutionEvent = "apply-partial"
	ResolutionOnApplyComplete   ResolutionEvent = "apply-complete"
	ResolutionOnApplyDisabled   ResolutionEvent = "apply-disabled"
	ResolutionOnCommitStale     ResolutionEvent = "commit-stale"
	ResolutionOnCommitDuplicate ResolutionEvent = "commit-duplicate"
	ResolutionOnTerminalFailure ResolutionEvent = "terminal-failure"
	ResolutionOnRetry           ResolutionEvent = "retry"
	ResolutionOnRestart         ResolutionEvent = "restart"
)

var resolutionTableStates = []ResolutionState{ResolutionAbsent, ResolutionPending, ResolutionApplied, ResolutionTerminalFailed}
var resolutionTableEvents = []ResolutionEvent{ResolutionOnRequest, ResolutionOnApplyPartial, ResolutionOnApplyComplete, ResolutionOnApplyDisabled, ResolutionOnCommitStale, ResolutionOnCommitDuplicate, ResolutionOnTerminalFailure, ResolutionOnRetry, ResolutionOnRestart}

// ResolutionTable is migration/design/machines/location-resolution-pipeline.md.
var ResolutionTable = table.New("location-resolution-pipeline", resolutionTableStates, resolutionTableEvents,
	// Absent
	table.Go(ResolutionAbsent, ResolutionOnRequest, ResolutionPending),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionAbsent, ResolutionOnApplyPartial, "OutcomeStale, no row, catalog_handlers.go:497-499"),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionAbsent, ResolutionOnApplyComplete, "OutcomeStale"),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionAbsent, ResolutionOnApplyDisabled, "OutcomeStale"),
	table.Go(ResolutionAbsent, ResolutionOnCommitStale, ResolutionAbsent),
	table.Go(ResolutionAbsent, ResolutionOnCommitDuplicate, ResolutionAbsent),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionAbsent, ResolutionOnTerminalFailure, "`UPDATE ... WHERE scope=?` matches none, catalog_handlers.go:418"),
	table.Go(ResolutionAbsent, ResolutionOnRetry, ResolutionAbsent),
	table.Go(ResolutionAbsent, ResolutionOnRestart, ResolutionAbsent),
	// pending
	table.Go(ResolutionPending, ResolutionOnRequest, ResolutionPending),
	table.Go(ResolutionPending, ResolutionOnApplyPartial, ResolutionPending),
	table.Go(ResolutionPending, ResolutionOnApplyComplete, ResolutionApplied),
	table.Go(ResolutionPending, ResolutionOnApplyDisabled, ResolutionApplied),
	table.Go(ResolutionPending, ResolutionOnCommitStale, ResolutionPending),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionPending, ResolutionOnCommitDuplicate, "not-applicable"),
	table.Go(ResolutionPending, ResolutionOnTerminalFailure, ResolutionTerminalFailed, ResolutionPending),
	table.Go(ResolutionPending, ResolutionOnRetry, ResolutionPending),
	table.Go(ResolutionPending, ResolutionOnRestart, ResolutionPending),
	// applied
	table.Go(ResolutionApplied, ResolutionOnRequest, ResolutionPending),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionApplied, ResolutionOnApplyPartial, "duplicate: `applied >= version`, catalog_handlers.go:506-508"),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionApplied, ResolutionOnApplyComplete, "duplicate"),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionApplied, ResolutionOnApplyDisabled, "duplicate"),
	table.Go(ResolutionApplied, ResolutionOnCommitStale, ResolutionApplied),
	table.Go(ResolutionApplied, ResolutionOnCommitDuplicate, ResolutionApplied),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionApplied, ResolutionOnTerminalFailure, "`applied_revision<projection_version` false, catalog_handlers.go:418"),
	table.Go(ResolutionApplied, ResolutionOnRetry, ResolutionApplied),
	table.Go(ResolutionApplied, ResolutionOnRestart, ResolutionApplied),
	// terminal-failed
	table.Go(ResolutionTerminalFailed, ResolutionOnRequest, ResolutionPending),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionTerminalFailed, ResolutionOnApplyPartial, "not-applicable"),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionTerminalFailed, ResolutionOnApplyComplete, "not-applicable"),
	table.Refuse[ResolutionState, ResolutionEvent](ResolutionTerminalFailed, ResolutionOnApplyDisabled, "not-applicable"),
	table.Go(ResolutionTerminalFailed, ResolutionOnCommitStale, ResolutionTerminalFailed),
	table.Go(ResolutionTerminalFailed, ResolutionOnCommitDuplicate, ResolutionTerminalFailed),
	table.Go(ResolutionTerminalFailed, ResolutionOnTerminalFailure, ResolutionTerminalFailed),
	table.Go(ResolutionTerminalFailed, ResolutionOnRetry, ResolutionPending),
	table.Go(ResolutionTerminalFailed, ResolutionOnRestart, ResolutionTerminalFailed),
)
