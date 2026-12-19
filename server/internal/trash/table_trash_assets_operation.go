package trash

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine trash-assets-operation (DESIGN 5.3): the cells of
// migration/design/machines/trash-assets-operation.md, checked cell by cell by tabletest.Conform.
//
// It is the journal row of a Delete (trash_operations kind trash_assets).

// TrashOpState is a state of trash-assets-operation; its text is the row label of the machine file.
type TrashOpState string

// TrashOpEvent is an event of trash-assets-operation; its text is the column of the machine file.
type TrashOpEvent string

// States of trash-assets-operation.
const (
	TrashOpNone              TrashOpState = "(none)"
	TrashOpPrepared          TrashOpState = "prepared"
	TrashOpFilesystemApplied TrashOpState = "filesystem_applied"
	TrashOpCompleted         TrashOpState = "completed"
	TrashOpRolledBack        TrashOpState = "rolled_back"
)

// Events of trash-assets-operation.
const (
	TrashOpOnE1BeginJournal                     TrashOpEvent = "E1 begin_journal"
	TrashOpOnE2FileMoved                        TrashOpEvent = "E2 file_moved"
	TrashOpOnE3MoveFailedAllRestored            TrashOpEvent = "E3 move_failed_all_restored"
	TrashOpOnE4MoveFailedSomeKept               TrashOpEvent = "E4 move_failed_some_kept"
	TrashOpOnE5RepositoryUnavailableBeforeMoves TrashOpEvent = "E5 repository_unavailable_before_moves"
	TrashOpOnE6AdvanceFilesystemApplied         TrashOpEvent = "E6 advance_filesystem_applied"
	TrashOpOnE7CatalogCommit                    TrashOpEvent = "E7 catalog_commit"
	TrashOpOnE8CatalogCommitError               TrashOpEvent = "E8 catalog_commit_error"
	TrashOpOnE9CrashOrRestart                   TrashOpEvent = "E9 crash_or_restart"
	TrashOpOnE10Recover                         TrashOpEvent = "E10 recover"
	TrashOpOnE11RecoverBlocked                  TrashOpEvent = "E11 recover_blocked"
	TrashOpOnE12ConcurrentAction                TrashOpEvent = "E12 concurrent_action"
	TrashOpOnE13ContextCancelOrShutdown         TrashOpEvent = "E13 context_cancel_or_shutdown"
	TrashOpOnE14RollbackRefused                 TrashOpEvent = "E14 rollback_refused"
)

var trashOpStates = []TrashOpState{TrashOpNone, TrashOpPrepared, TrashOpFilesystemApplied, TrashOpCompleted, TrashOpRolledBack}
var trashOpEvents = []TrashOpEvent{TrashOpOnE1BeginJournal, TrashOpOnE2FileMoved, TrashOpOnE3MoveFailedAllRestored, TrashOpOnE4MoveFailedSomeKept, TrashOpOnE5RepositoryUnavailableBeforeMoves, TrashOpOnE6AdvanceFilesystemApplied, TrashOpOnE7CatalogCommit, TrashOpOnE8CatalogCommitError, TrashOpOnE9CrashOrRestart, TrashOpOnE10Recover, TrashOpOnE11RecoverBlocked, TrashOpOnE12ConcurrentAction, TrashOpOnE13ContextCancelOrShutdown, TrashOpOnE14RollbackRefused}

// TrashOpTable is migration/design/machines/trash-assets-operation.md.
var TrashOpTable = table.New("trash-assets-operation", trashOpStates, trashOpEvents,
	// (none)
	table.Go(TrashOpNone, TrashOpOnE1BeginJournal, TrashOpPrepared).OrRefuse("journal-running"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE2FileMoved, "no moves before the journal exists"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE3MoveFailedAllRestored, "no move to undo"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE4MoveFailedSomeKept, "same"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE5RepositoryUnavailableBeforeMoves, "no journal to fail; the preflight returned a Rejection or error ins..."),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE6AdvanceFilesystemApplied, "no journal"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE7CatalogCommit, "no journal"),
	// prepared
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpPrepared, TrashOpOnE1BeginJournal, "a new request creates a new row; the same request_id hits UNIQUE"),
	table.Go(TrashOpPrepared, TrashOpOnE2FileMoved, TrashOpPrepared),
	table.Go(TrashOpPrepared, TrashOpOnE3MoveFailedAllRestored, TrashOpRolledBack, TrashOpPrepared),
	table.Go(TrashOpPrepared, TrashOpOnE4MoveFailedSomeKept, TrashOpRolledBack, TrashOpPrepared),
	table.Go(TrashOpPrepared, TrashOpOnE5RepositoryUnavailableBeforeMoves, TrashOpRolledBack, TrashOpPrepared),
	table.Go(TrashOpPrepared, TrashOpOnE6AdvanceFilesystemApplied, TrashOpFilesystemApplied),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpPrepared, TrashOpOnE7CatalogCommit, "the commit only follows E6"),
	// filesystem_applied
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE1BeginJournal, "same"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE2FileMoved, "moves finished before the advance"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE3MoveFailedAllRestored, "no failure branch after the advance"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE4MoveFailedSomeKept, "same"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE5RepositoryUnavailableBeforeMoves, "same"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE6AdvanceFilesystemApplied, "already applied; UpdateLifecycleOperationPhase is not retried"),
	table.Go(TrashOpFilesystemApplied, TrashOpOnE7CatalogCommit, TrashOpCompleted),
	// completed
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE1BeginJournal, "UNIQUE request_id"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE2FileMoved, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE3MoveFailedAllRestored, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE4MoveFailedSomeKept, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE5RepositoryUnavailableBeforeMoves, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE6AdvanceFilesystemApplied, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE7CatalogCommit, "WHERE status = 'running'"),
	// rolled_back
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE1BeginJournal, "UNIQUE request_id"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE2FileMoved, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE3MoveFailedAllRestored, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE4MoveFailedSomeKept, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE5RepositoryUnavailableBeforeMoves, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE6AdvanceFilesystemApplied, "WHERE status = 'running'"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE7CatalogCommit, "WHERE status = 'running'"),
	// (none)
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE8CatalogCommitError, "nothing to commit"),
	table.Go(TrashOpNone, TrashOpOnE9CrashOrRestart, TrashOpNone),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE10Recover, "no journal row to list"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE11RecoverBlocked, "same"),
	table.Go(TrashOpNone, TrashOpOnE12ConcurrentAction, TrashOpNone),
	table.Go(TrashOpNone, TrashOpOnE13ContextCancelOrShutdown, TrashOpNone),
	// prepared
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpPrepared, TrashOpOnE8CatalogCommitError, "commit not attempted before E6"),
	table.Go(TrashOpPrepared, TrashOpOnE9CrashOrRestart, TrashOpPrepared),
	table.Go(TrashOpPrepared, TrashOpOnE10Recover, TrashOpCompleted, TrashOpPrepared),
	table.Go(TrashOpPrepared, TrashOpOnE11RecoverBlocked, TrashOpPrepared),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpPrepared, TrashOpOnE12ConcurrentAction, "journal claims held; errInFlight skips it"),
	table.Go(TrashOpPrepared, TrashOpOnE13ContextCancelOrShutdown, TrashOpPrepared),
	// filesystem_applied
	table.Go(TrashOpFilesystemApplied, TrashOpOnE8CatalogCommitError, TrashOpFilesystemApplied),
	table.Go(TrashOpFilesystemApplied, TrashOpOnE9CrashOrRestart, TrashOpFilesystemApplied),
	table.Go(TrashOpFilesystemApplied, TrashOpOnE10Recover, TrashOpCompleted, TrashOpFilesystemApplied),
	table.Go(TrashOpFilesystemApplied, TrashOpOnE11RecoverBlocked, TrashOpFilesystemApplied),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE12ConcurrentAction, "same claims"),
	table.Go(TrashOpFilesystemApplied, TrashOpOnE13ContextCancelOrShutdown, TrashOpFilesystemApplied),
	// completed
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE8CatalogCommitError, "nothing to commit"),
	table.Go(TrashOpCompleted, TrashOpOnE9CrashOrRestart, TrashOpCompleted),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE10Recover, "not listed"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE11RecoverBlocked, "not listed"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE12ConcurrentAction, "entries are trashed; a second Delete counts them as already trashed..."),
	table.Go(TrashOpCompleted, TrashOpOnE13ContextCancelOrShutdown, TrashOpCompleted),
	// rolled_back
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE8CatalogCommitError, "nothing to commit"),
	table.Go(TrashOpRolledBack, TrashOpOnE9CrashOrRestart, TrashOpRolledBack),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE10Recover, "not listed"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE11RecoverBlocked, "not listed"),
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE12ConcurrentAction, "files are back at their paths; a new Delete is a new request"),
	table.Go(TrashOpRolledBack, TrashOpOnE13ContextCancelOrShutdown, TrashOpRolledBack),
	// (none)
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpNone, TrashOpOnE14RollbackRefused, "no move to undo"),
	// prepared
	table.Go(TrashOpPrepared, TrashOpOnE14RollbackRefused, TrashOpPrepared),
	// filesystem_applied
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpFilesystemApplied, TrashOpOnE14RollbackRefused, "no rollback after the advance"),
	// completed
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpCompleted, TrashOpOnE14RollbackRefused, "WHERE status = 'running'"),
	// rolled_back
	table.Refuse[TrashOpState, TrashOpEvent](TrashOpRolledBack, TrashOpOnE14RollbackRefused, "WHERE status = 'running'"),
)
