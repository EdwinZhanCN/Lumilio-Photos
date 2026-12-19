package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine lifecycle-operation (DESIGN 5.3): the cells of
// migration/design/machines/lifecycle-operation.md, checked cell by cell by tabletest.Conform.

// OperationState is a state of lifecycle-operation; its text is the row label of the machine file.
type OperationState string

// OperationEvent is an event of lifecycle-operation; its text is the column of the machine file.
type OperationEvent string

// States of lifecycle-operation.
const (
	OperationNoRow                    OperationState = "(no row)"
	OperationRunningPrepared          OperationState = "running / prepared"
	OperationRunningFilesystemApplied OperationState = "running / filesystem_applied"
	OperationRunningCatalogCommitted  OperationState = "running / catalog_committed"
	OperationCompletedCompleted       OperationState = "completed / completed"
	OperationRolledBackFailed         OperationState = "rolled_back / failed"
	OperationFailedRollbackRequired   OperationState = "failed / rollback_required"
)

// Events of lifecycle-operation.
const (
	OperationOnBegin                OperationEvent = "begin"
	OperationOnAdvancePhase         OperationEvent = "advance-phase"
	OperationOnComplete             OperationEvent = "complete"
	OperationOnFailRolledBack       OperationEvent = "fail-rolled-back"
	OperationOnFailRollbackRequired OperationEvent = "fail-rollback-required"
	OperationOnRequestConflict      OperationEvent = "request-conflict"
	OperationOnCrashRestart         OperationEvent = "crash-restart"
	OperationOnRecoveryCannotDecide OperationEvent = "recovery-cannot-decide"
	OperationOnInitialScanHandoff   OperationEvent = "initial-scan-handoff"
	OperationOnTimeout              OperationEvent = "timeout"
	OperationOnCancellation         OperationEvent = "cancellation"
)

var operationTableStates = []OperationState{OperationNoRow, OperationRunningPrepared, OperationRunningFilesystemApplied, OperationRunningCatalogCommitted, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired}
var operationTableEvents = []OperationEvent{OperationOnBegin, OperationOnAdvancePhase, OperationOnComplete, OperationOnFailRolledBack, OperationOnFailRollbackRequired, OperationOnRequestConflict, OperationOnCrashRestart, OperationOnRecoveryCannotDecide, OperationOnInitialScanHandoff, OperationOnTimeout, OperationOnCancellation}

// OperationTable is migration/design/machines/lifecycle-operation.md.
var OperationTable = table.New("lifecycle-operation", operationTableStates, operationTableEvents,
	// (no row)
	table.Go(OperationNoRow, OperationOnBegin, OperationRunningPrepared),
	table.Refuse[OperationState, OperationEvent](OperationNoRow, OperationOnAdvancePhase, "no row: `sql.ErrNoRows`"),
	table.Refuse[OperationState, OperationEvent](OperationNoRow, OperationOnComplete, "no row"),
	table.Go(OperationNoRow, OperationOnFailRolledBack, OperationNoRow),
	table.Go(OperationNoRow, OperationOnFailRollbackRequired, OperationNoRow),
	table.Refuse[OperationState, OperationEvent](OperationNoRow, OperationOnRequestConflict, "not-applicable"),
	table.Go(OperationNoRow, OperationOnCrashRestart, OperationNoRow),
	table.Refuse[OperationState, OperationEvent](OperationNoRow, OperationOnRecoveryCannotDecide, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationNoRow, OperationOnInitialScanHandoff, "not-applicable"),
	table.Go(OperationNoRow, OperationOnTimeout, OperationNoRow),
	table.Go(OperationNoRow, OperationOnCancellation, OperationNoRow),
	// running / prepared
	table.Go(OperationRunningPrepared, OperationOnBegin, OperationRunningPrepared, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningPrepared, OperationOnAdvancePhase, OperationRunningPrepared, OperationRunningFilesystemApplied, OperationRunningCatalogCommitted),
	table.Go(OperationRunningPrepared, OperationOnComplete, OperationCompletedCompleted),
	table.Go(OperationRunningPrepared, OperationOnFailRolledBack, OperationRolledBackFailed),
	table.Go(OperationRunningPrepared, OperationOnFailRollbackRequired, OperationFailedRollbackRequired),
	table.Refuse[OperationState, OperationEvent](OperationRunningPrepared, OperationOnRequestConflict, "ErrLifecycleRequestConflict"),
	table.Go(OperationRunningPrepared, OperationOnCrashRestart, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningPrepared, OperationOnRecoveryCannotDecide, OperationRunningPrepared),
	table.Refuse[OperationState, OperationEvent](OperationRunningPrepared, OperationOnInitialScanHandoff, "`status = 'completed'` guard"),
	table.Go(OperationRunningPrepared, OperationOnTimeout, OperationRunningPrepared, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningPrepared, OperationOnCancellation, OperationRunningPrepared),
	// running / filesystem_applied
	table.Go(OperationRunningFilesystemApplied, OperationOnBegin, OperationRunningFilesystemApplied, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningFilesystemApplied, OperationOnAdvancePhase, OperationRunningFilesystemApplied, OperationRunningCatalogCommitted),
	table.Go(OperationRunningFilesystemApplied, OperationOnComplete, OperationCompletedCompleted),
	table.Go(OperationRunningFilesystemApplied, OperationOnFailRolledBack, OperationRolledBackFailed),
	table.Go(OperationRunningFilesystemApplied, OperationOnFailRollbackRequired, OperationFailedRollbackRequired),
	table.Refuse[OperationState, OperationEvent](OperationRunningFilesystemApplied, OperationOnRequestConflict, "ErrLifecycleRequestConflict"),
	table.Go(OperationRunningFilesystemApplied, OperationOnCrashRestart, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningFilesystemApplied, OperationOnRecoveryCannotDecide, OperationRunningFilesystemApplied),
	table.Refuse[OperationState, OperationEvent](OperationRunningFilesystemApplied, OperationOnInitialScanHandoff, "not completed"),
	table.Go(OperationRunningFilesystemApplied, OperationOnTimeout, OperationRunningFilesystemApplied, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningFilesystemApplied, OperationOnCancellation, OperationRunningFilesystemApplied),
	// running / catalog_committed
	table.Go(OperationRunningCatalogCommitted, OperationOnBegin, OperationRunningCatalogCommitted, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningCatalogCommitted, OperationOnAdvancePhase, OperationRunningCatalogCommitted),
	table.Go(OperationRunningCatalogCommitted, OperationOnComplete, OperationCompletedCompleted),
	table.Go(OperationRunningCatalogCommitted, OperationOnFailRolledBack, OperationRolledBackFailed),
	table.Go(OperationRunningCatalogCommitted, OperationOnFailRollbackRequired, OperationFailedRollbackRequired),
	table.Refuse[OperationState, OperationEvent](OperationRunningCatalogCommitted, OperationOnRequestConflict, "ErrLifecycleRequestConflict"),
	table.Go(OperationRunningCatalogCommitted, OperationOnCrashRestart, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningCatalogCommitted, OperationOnRecoveryCannotDecide, OperationRunningCatalogCommitted),
	table.Refuse[OperationState, OperationEvent](OperationRunningCatalogCommitted, OperationOnInitialScanHandoff, "not completed"),
	table.Go(OperationRunningCatalogCommitted, OperationOnTimeout, OperationRunningCatalogCommitted, OperationCompletedCompleted, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationRunningCatalogCommitted, OperationOnCancellation, OperationRunningCatalogCommitted),
	// completed / completed
	table.Go(OperationCompletedCompleted, OperationOnBegin, OperationCompletedCompleted),
	table.Refuse[OperationState, OperationEvent](OperationCompletedCompleted, OperationOnAdvancePhase, "`status = 'running'` no match"),
	table.Refuse[OperationState, OperationEvent](OperationCompletedCompleted, OperationOnComplete, "no match"),
	table.Go(OperationCompletedCompleted, OperationOnFailRolledBack, OperationCompletedCompleted),
	table.Go(OperationCompletedCompleted, OperationOnFailRollbackRequired, OperationCompletedCompleted),
	table.Refuse[OperationState, OperationEvent](OperationCompletedCompleted, OperationOnRequestConflict, "ErrLifecycleRequestConflict"),
	table.Go(OperationCompletedCompleted, OperationOnCrashRestart, OperationCompletedCompleted),
	table.Refuse[OperationState, OperationEvent](OperationCompletedCompleted, OperationOnRecoveryCannotDecide, "not-applicable"),
	table.Go(OperationCompletedCompleted, OperationOnInitialScanHandoff, OperationCompletedCompleted),
	table.Go(OperationCompletedCompleted, OperationOnTimeout, OperationCompletedCompleted),
	table.Go(OperationCompletedCompleted, OperationOnCancellation, OperationCompletedCompleted),
	// rolled_back / failed
	table.Go(OperationRolledBackFailed, OperationOnBegin, OperationRolledBackFailed),
	table.Refuse[OperationState, OperationEvent](OperationRolledBackFailed, OperationOnAdvancePhase, "no match"),
	table.Refuse[OperationState, OperationEvent](OperationRolledBackFailed, OperationOnComplete, "no match"),
	table.Go(OperationRolledBackFailed, OperationOnFailRolledBack, OperationRolledBackFailed),
	table.Go(OperationRolledBackFailed, OperationOnFailRollbackRequired, OperationRolledBackFailed),
	table.Refuse[OperationState, OperationEvent](OperationRolledBackFailed, OperationOnRequestConflict, "ErrLifecycleRequestConflict"),
	table.Go(OperationRolledBackFailed, OperationOnCrashRestart, OperationRolledBackFailed),
	table.Refuse[OperationState, OperationEvent](OperationRolledBackFailed, OperationOnRecoveryCannotDecide, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationRolledBackFailed, OperationOnInitialScanHandoff, "not completed"),
	table.Go(OperationRolledBackFailed, OperationOnTimeout, OperationRolledBackFailed),
	table.Go(OperationRolledBackFailed, OperationOnCancellation, OperationRolledBackFailed),
	// failed / rollback_required
	table.Go(OperationFailedRollbackRequired, OperationOnBegin, OperationFailedRollbackRequired),
	table.Refuse[OperationState, OperationEvent](OperationFailedRollbackRequired, OperationOnAdvancePhase, "no match"),
	table.Refuse[OperationState, OperationEvent](OperationFailedRollbackRequired, OperationOnComplete, "no match"),
	table.Go(OperationFailedRollbackRequired, OperationOnFailRolledBack, OperationFailedRollbackRequired),
	table.Go(OperationFailedRollbackRequired, OperationOnFailRollbackRequired, OperationFailedRollbackRequired),
	table.Refuse[OperationState, OperationEvent](OperationFailedRollbackRequired, OperationOnRequestConflict, "ErrLifecycleRequestConflict"),
	table.Go(OperationFailedRollbackRequired, OperationOnCrashRestart, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Refuse[OperationState, OperationEvent](OperationFailedRollbackRequired, OperationOnRecoveryCannotDecide, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationFailedRollbackRequired, OperationOnInitialScanHandoff, "not completed"),
	table.Go(OperationFailedRollbackRequired, OperationOnTimeout, OperationRolledBackFailed, OperationFailedRollbackRequired),
	table.Go(OperationFailedRollbackRequired, OperationOnCancellation, OperationFailedRollbackRequired),
)
