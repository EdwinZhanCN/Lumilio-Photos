package trash

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine restore-assets-operation (DESIGN 5.3): the cells of
// migration/design/machines/restore-assets-operation.md, checked cell by cell by tabletest.Conform.
//
// It is the journal row of a Restore (trash_operations kind restore_assets).

// RestoreOpState is a state of restore-assets-operation; its text is the row label of the machine file.
type RestoreOpState string

// RestoreOpEvent is an event of restore-assets-operation; its text is the column of the machine file.
type RestoreOpEvent string

// States of restore-assets-operation.
const (
	RestoreOpNone              RestoreOpState = "(none)"
	RestoreOpPrepared          RestoreOpState = "prepared"
	RestoreOpFilesystemApplied RestoreOpState = "filesystem_applied"
	RestoreOpCatalogCommitted  RestoreOpState = "catalog_committed"
	RestoreOpCompleted         RestoreOpState = "completed"
	RestoreOpRolledBack        RestoreOpState = "rolled_back"
)

// Events of restore-assets-operation.
const (
	RestoreOpOnR1BeginJournal                     RestoreOpEvent = "R1 begin_journal"
	RestoreOpOnR2FileMovedOut                     RestoreOpEvent = "R2 file_moved_out"
	RestoreOpOnR3MoveFailed                       RestoreOpEvent = "R3 move_failed"
	RestoreOpOnR4RepositoryUnavailableBeforeMoves RestoreOpEvent = "R4 repository_unavailable_before_moves"
	RestoreOpOnR5AdvanceFilesystemApplied         RestoreOpEvent = "R5 advance_filesystem_applied"
	RestoreOpOnR6CatalogCommit                    RestoreOpEvent = "R6 catalog_commit"
	RestoreOpOnR7CatalogCommitError               RestoreOpEvent = "R7 catalog_commit_error"
	RestoreOpOnR8FinishCleanup                    RestoreOpEvent = "R8 finish_cleanup"
	RestoreOpOnR9FinishBlocked                    RestoreOpEvent = "R9 finish_blocked"
	RestoreOpOnR10CrashOrRestart                  RestoreOpEvent = "R10 crash_or_restart"
	RestoreOpOnR11Recover                         RestoreOpEvent = "R11 recover"
	RestoreOpOnR12RecoverBlocked                  RestoreOpEvent = "R12 recover_blocked"
	RestoreOpOnR13ConcurrentAction                RestoreOpEvent = "R13 concurrent_action"
	RestoreOpOnR14ContextCancelOrShutdown         RestoreOpEvent = "R14 context_cancel_or_shutdown"
	RestoreOpOnR15RollbackRefused                 RestoreOpEvent = "R15 rollback_refused"
)

var restoreOpStates = []RestoreOpState{RestoreOpNone, RestoreOpPrepared, RestoreOpFilesystemApplied, RestoreOpCatalogCommitted, RestoreOpCompleted, RestoreOpRolledBack}
var restoreOpEvents = []RestoreOpEvent{RestoreOpOnR1BeginJournal, RestoreOpOnR2FileMovedOut, RestoreOpOnR3MoveFailed, RestoreOpOnR4RepositoryUnavailableBeforeMoves, RestoreOpOnR5AdvanceFilesystemApplied, RestoreOpOnR6CatalogCommit, RestoreOpOnR7CatalogCommitError, RestoreOpOnR8FinishCleanup, RestoreOpOnR9FinishBlocked, RestoreOpOnR10CrashOrRestart, RestoreOpOnR11Recover, RestoreOpOnR12RecoverBlocked, RestoreOpOnR13ConcurrentAction, RestoreOpOnR14ContextCancelOrShutdown, RestoreOpOnR15RollbackRefused}

// RestoreOpTable is migration/design/machines/restore-assets-operation.md.
var RestoreOpTable = table.New("restore-assets-operation", restoreOpStates, restoreOpEvents,
	// (none)
	table.Go(RestoreOpNone, RestoreOpOnR1BeginJournal, RestoreOpPrepared).OrRefuse("journal-running"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR2FileMovedOut, "no moves before the journal"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR3MoveFailed, "no move to undo"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR4RepositoryUnavailableBeforeMoves, "no journal to fail"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR5AdvanceFilesystemApplied, "no journal"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR6CatalogCommit, "no journal"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR7CatalogCommitError, "nothing to commit"),
	// prepared
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpPrepared, RestoreOpOnR1BeginJournal, "UNIQUE request_id"),
	table.Go(RestoreOpPrepared, RestoreOpOnR2FileMovedOut, RestoreOpPrepared),
	table.Go(RestoreOpPrepared, RestoreOpOnR3MoveFailed, RestoreOpRolledBack, RestoreOpPrepared),
	table.Go(RestoreOpPrepared, RestoreOpOnR4RepositoryUnavailableBeforeMoves, RestoreOpRolledBack, RestoreOpPrepared),
	table.Go(RestoreOpPrepared, RestoreOpOnR5AdvanceFilesystemApplied, RestoreOpFilesystemApplied),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpPrepared, RestoreOpOnR6CatalogCommit, "commit only follows R5"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpPrepared, RestoreOpOnR7CatalogCommitError, "same"),
	// filesystem_applied
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR1BeginJournal, "UNIQUE request_id"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR2FileMovedOut, "moves finished before the advance"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR3MoveFailed, "no failure branch after the advance"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR4RepositoryUnavailableBeforeMoves, "same"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR5AdvanceFilesystemApplied, "already applied"),
	table.Go(RestoreOpFilesystemApplied, RestoreOpOnR6CatalogCommit, RestoreOpCatalogCommitted),
	table.Go(RestoreOpFilesystemApplied, RestoreOpOnR7CatalogCommitError, RestoreOpFilesystemApplied),
	// catalog_committed
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR1BeginJournal, "UNIQUE request_id"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR2FileMovedOut, "moves are done"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR3MoveFailed, "no rollback after the commit"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR4RepositoryUnavailableBeforeMoves, "same"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR5AdvanceFilesystemApplied, "already past"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR6CatalogCommit, "already committed"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR7CatalogCommitError, "same"),
	// completed
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR1BeginJournal, "UNIQUE request_id"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR2FileMovedOut, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR3MoveFailed, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR4RepositoryUnavailableBeforeMoves, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR5AdvanceFilesystemApplied, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR6CatalogCommit, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR7CatalogCommitError, "WHERE status = 'running'"),
	// rolled_back
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR1BeginJournal, "UNIQUE request_id"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR2FileMovedOut, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR3MoveFailed, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR4RepositoryUnavailableBeforeMoves, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR5AdvanceFilesystemApplied, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR6CatalogCommit, "WHERE status = 'running'"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR7CatalogCommitError, "WHERE status = 'running'"),
	// (none)
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR8FinishCleanup, "no journal"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR9FinishBlocked, "no journal"),
	table.Go(RestoreOpNone, RestoreOpOnR10CrashOrRestart, RestoreOpNone),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR11Recover, "no journal row"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR12RecoverBlocked, "same"),
	table.Go(RestoreOpNone, RestoreOpOnR13ConcurrentAction, RestoreOpNone),
	table.Go(RestoreOpNone, RestoreOpOnR14ContextCancelOrShutdown, RestoreOpNone),
	// prepared
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpPrepared, RestoreOpOnR8FinishCleanup, "cleanup only after catalog_committed"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpPrepared, RestoreOpOnR9FinishBlocked, "same"),
	table.Go(RestoreOpPrepared, RestoreOpOnR10CrashOrRestart, RestoreOpPrepared),
	table.Go(RestoreOpPrepared, RestoreOpOnR11Recover, RestoreOpCompleted, RestoreOpCatalogCommitted, RestoreOpPrepared),
	table.Go(RestoreOpPrepared, RestoreOpOnR12RecoverBlocked, RestoreOpPrepared),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpPrepared, RestoreOpOnR13ConcurrentAction, "journal claims held; errInFlight skips it"),
	table.Go(RestoreOpPrepared, RestoreOpOnR14ContextCancelOrShutdown, RestoreOpPrepared),
	// filesystem_applied
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR8FinishCleanup, "same"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR9FinishBlocked, "same"),
	table.Go(RestoreOpFilesystemApplied, RestoreOpOnR10CrashOrRestart, RestoreOpFilesystemApplied),
	table.Go(RestoreOpFilesystemApplied, RestoreOpOnR11Recover, RestoreOpCompleted, RestoreOpCatalogCommitted, RestoreOpFilesystemApplied),
	table.Go(RestoreOpFilesystemApplied, RestoreOpOnR12RecoverBlocked, RestoreOpFilesystemApplied),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR13ConcurrentAction, "same claims"),
	table.Go(RestoreOpFilesystemApplied, RestoreOpOnR14ContextCancelOrShutdown, RestoreOpFilesystemApplied),
	// catalog_committed
	table.Go(RestoreOpCatalogCommitted, RestoreOpOnR8FinishCleanup, RestoreOpCompleted),
	table.Go(RestoreOpCatalogCommitted, RestoreOpOnR9FinishBlocked, RestoreOpCatalogCommitted),
	table.Go(RestoreOpCatalogCommitted, RestoreOpOnR10CrashOrRestart, RestoreOpCatalogCommitted),
	table.Go(RestoreOpCatalogCommitted, RestoreOpOnR11Recover, RestoreOpCompleted),
	table.Go(RestoreOpCatalogCommitted, RestoreOpOnR12RecoverBlocked, RestoreOpCatalogCommitted),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR13ConcurrentAction, "claims held until Restore returns"),
	table.Go(RestoreOpCatalogCommitted, RestoreOpOnR14ContextCancelOrShutdown, RestoreOpCatalogCommitted),
	// completed
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR8FinishCleanup, "nothing to do"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR9FinishBlocked, "same"),
	table.Go(RestoreOpCompleted, RestoreOpOnR10CrashOrRestart, RestoreOpCompleted),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR11Recover, "not listed"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR12RecoverBlocked, "not listed"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR13ConcurrentAction, "entries are present; Restore of a non-trashed Asset is not_trashed"),
	table.Go(RestoreOpCompleted, RestoreOpOnR14ContextCancelOrShutdown, RestoreOpCompleted),
	// rolled_back
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR8FinishCleanup, "nothing to do"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR9FinishBlocked, "same"),
	table.Go(RestoreOpRolledBack, RestoreOpOnR10CrashOrRestart, RestoreOpRolledBack),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR11Recover, "not listed"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR12RecoverBlocked, "not listed"),
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR13ConcurrentAction, "entries still trashed; a new Restore is a new request"),
	table.Go(RestoreOpRolledBack, RestoreOpOnR14ContextCancelOrShutdown, RestoreOpRolledBack),
	// (none)
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpNone, RestoreOpOnR15RollbackRefused, "no move to undo"),
	// prepared
	table.Go(RestoreOpPrepared, RestoreOpOnR15RollbackRefused, RestoreOpPrepared),
	// filesystem_applied
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpFilesystemApplied, RestoreOpOnR15RollbackRefused, "no rollback after the advance"),
	// catalog_committed
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCatalogCommitted, RestoreOpOnR15RollbackRefused, "no rollback after the commit"),
	// completed
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpCompleted, RestoreOpOnR15RollbackRefused, "WHERE status = 'running'"),
	// rolled_back
	table.Refuse[RestoreOpState, RestoreOpEvent](RestoreOpRolledBack, RestoreOpOnR15RollbackRefused, "WHERE status = 'running'"),
)
