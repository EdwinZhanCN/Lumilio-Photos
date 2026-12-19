package place

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine location-projection (DESIGN 5.3): the cells of
// migration/design/machines/location-projection.md, checked cell by cell by tabletest.Conform.

// ProjectionState is a state of location-projection; its text is the row label of the machine file.
type ProjectionState string

// ProjectionEvent is an event of location-projection; its text is the column of the machine file.
type ProjectionEvent string

// States of location-projection.
const (
	ProjectionAbsent         ProjectionState = "Absent"
	ProjectionDirty          ProjectionState = "dirty"
	ProjectionClean          ProjectionState = "clean"
	ProjectionTerminalFailed ProjectionState = "terminal-failed"
)

// Events of location-projection.
const (
	ProjectionOnSourceAdvance   ProjectionEvent = "source-advance"
	ProjectionOnRebuildRequest  ProjectionEvent = "rebuild-request"
	ProjectionOnApplyPartial    ProjectionEvent = "apply-partial"
	ProjectionOnApplyComplete   ProjectionEvent = "apply-complete"
	ProjectionOnCommitStale     ProjectionEvent = "commit-stale"
	ProjectionOnCommitDuplicate ProjectionEvent = "commit-duplicate"
	ProjectionOnTerminalFailure ProjectionEvent = "terminal-failure"
	ProjectionOnRetry           ProjectionEvent = "retry"
	ProjectionOnScopeDelete     ProjectionEvent = "scope-delete"
	ProjectionOnRestart         ProjectionEvent = "restart"
	ProjectionOnMarkDirty       ProjectionEvent = "mark-dirty"
	ProjectionOnTimeout         ProjectionEvent = "timeout"
)

var projectionTableStates = []ProjectionState{ProjectionAbsent, ProjectionDirty, ProjectionClean, ProjectionTerminalFailed}
var projectionTableEvents = []ProjectionEvent{ProjectionOnSourceAdvance, ProjectionOnRebuildRequest, ProjectionOnApplyPartial, ProjectionOnApplyComplete, ProjectionOnCommitStale, ProjectionOnCommitDuplicate, ProjectionOnTerminalFailure, ProjectionOnRetry, ProjectionOnScopeDelete, ProjectionOnRestart, ProjectionOnMarkDirty, ProjectionOnTimeout}

// ProjectionTable is migration/design/machines/location-projection.md.
var ProjectionTable = table.New("location-projection", projectionTableStates, projectionTableEvents,
	// Absent
	table.Go(ProjectionAbsent, ProjectionOnSourceAdvance, ProjectionDirty),
	table.Go(ProjectionAbsent, ProjectionOnRebuildRequest, ProjectionAbsent),
	table.Refuse[ProjectionState, ProjectionEvent](ProjectionAbsent, ProjectionOnApplyPartial, "commit sees no row -> OutcomeStale, catalog_handlers.go:465-467"),
	table.Refuse[ProjectionState, ProjectionEvent](ProjectionAbsent, ProjectionOnApplyComplete, "OutcomeStale, same"),
	table.Go(ProjectionAbsent, ProjectionOnCommitStale, ProjectionAbsent),
	table.Go(ProjectionAbsent, ProjectionOnCommitDuplicate, ProjectionAbsent),
	table.Refuse[ProjectionState, ProjectionEvent](ProjectionAbsent, ProjectionOnTerminalFailure, "`UPDATE ... WHERE repository_id=? AND owner_id=?` matches none, catalog_handlers.go:428"),
	table.Go(ProjectionAbsent, ProjectionOnRetry, ProjectionAbsent),
	table.Go(ProjectionAbsent, ProjectionOnScopeDelete, ProjectionAbsent),
	table.Go(ProjectionAbsent, ProjectionOnRestart, ProjectionAbsent),
	table.Go(ProjectionAbsent, ProjectionOnMarkDirty, ProjectionAbsent),
	table.Go(ProjectionAbsent, ProjectionOnTimeout, ProjectionAbsent),
	// dirty
	table.Go(ProjectionDirty, ProjectionOnSourceAdvance, ProjectionDirty),
	table.Go(ProjectionDirty, ProjectionOnRebuildRequest, ProjectionDirty),
	table.Go(ProjectionDirty, ProjectionOnApplyPartial, ProjectionDirty),
	table.Go(ProjectionDirty, ProjectionOnApplyComplete, ProjectionClean),
	table.Go(ProjectionDirty, ProjectionOnCommitStale, ProjectionDirty),
	table.Refuse[ProjectionState, ProjectionEvent](ProjectionDirty, ProjectionOnCommitDuplicate, "not-applicable"),
	table.Go(ProjectionDirty, ProjectionOnTerminalFailure, ProjectionTerminalFailed, ProjectionDirty),
	table.Go(ProjectionDirty, ProjectionOnRetry, ProjectionDirty),
	table.Go(ProjectionDirty, ProjectionOnScopeDelete, ProjectionAbsent),
	table.Go(ProjectionDirty, ProjectionOnRestart, ProjectionDirty),
	table.Go(ProjectionDirty, ProjectionOnMarkDirty, ProjectionDirty),
	table.Go(ProjectionDirty, ProjectionOnTimeout, ProjectionDirty),
	// clean
	table.Go(ProjectionClean, ProjectionOnSourceAdvance, ProjectionDirty),
	table.Go(ProjectionClean, ProjectionOnRebuildRequest, ProjectionDirty),
	table.Go(ProjectionClean, ProjectionOnApplyPartial, ProjectionClean),
	table.Refuse[ProjectionState, ProjectionEvent](ProjectionClean, ProjectionOnApplyComplete, "`published >= source` -> OutcomeDuplicate, catalog_handlers.go:473-475"),
	table.Go(ProjectionClean, ProjectionOnCommitStale, ProjectionClean),
	table.Go(ProjectionClean, ProjectionOnCommitDuplicate, ProjectionClean),
	table.Refuse[ProjectionState, ProjectionEvent](ProjectionClean, ProjectionOnTerminalFailure, "`published_revision<source_revision` fails, catalog_handlers.go:428"),
	table.Go(ProjectionClean, ProjectionOnRetry, ProjectionClean),
	table.Go(ProjectionClean, ProjectionOnScopeDelete, ProjectionAbsent),
	table.Go(ProjectionClean, ProjectionOnRestart, ProjectionClean),
	table.Go(ProjectionClean, ProjectionOnMarkDirty, ProjectionDirty),
	table.Go(ProjectionClean, ProjectionOnTimeout, ProjectionClean),
	// terminal-failed
	table.Go(ProjectionTerminalFailed, ProjectionOnSourceAdvance, ProjectionDirty),
	table.Go(ProjectionTerminalFailed, ProjectionOnRebuildRequest, ProjectionDirty),
	table.Go(ProjectionTerminalFailed, ProjectionOnApplyPartial, ProjectionTerminalFailed),
	table.Go(ProjectionTerminalFailed, ProjectionOnApplyComplete, ProjectionTerminalFailed),
	table.Go(ProjectionTerminalFailed, ProjectionOnCommitStale, ProjectionTerminalFailed),
	table.Go(ProjectionTerminalFailed, ProjectionOnCommitDuplicate, ProjectionTerminalFailed),
	table.Go(ProjectionTerminalFailed, ProjectionOnTerminalFailure, ProjectionTerminalFailed),
	table.Go(ProjectionTerminalFailed, ProjectionOnRetry, ProjectionDirty),
	table.Go(ProjectionTerminalFailed, ProjectionOnScopeDelete, ProjectionAbsent),
	table.Go(ProjectionTerminalFailed, ProjectionOnRestart, ProjectionTerminalFailed),
	table.Go(ProjectionTerminalFailed, ProjectionOnMarkDirty, ProjectionDirty),
	table.Go(ProjectionTerminalFailed, ProjectionOnTimeout, ProjectionTerminalFailed),
)
