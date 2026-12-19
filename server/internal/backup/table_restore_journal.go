package backup

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine restore-journal (DESIGN 5.3): the cells of
// migration/design/machines/restore-journal.md, checked cell by cell by
// tabletest.Conform. The state is the `state` of the pending-restore marker;
// its only writer is backup/ops.Journal.

// JournalState is a state of restore-journal; its text is the row label of the machine file.
type JournalState string

// JournalEvent is an event of restore-journal; its text is the column of the machine file.
type JournalEvent string

// States of restore-journal.
const (
	JournalNone              JournalState = "(none)"
	JournalStaged            JournalState = "staged"
	JournalPreviousPreserved JournalState = "previous_preserved"
	JournalActiveInstalled   JournalState = "active_installed"
	JournalVerified          JournalState = "verified"
	JournalCompleted         JournalState = "completed"
	JournalRollbackStarted   JournalState = "rollback_started"
	JournalFailedPreserved   JournalState = "failed_preserved"
	JournalPreviousRestored  JournalState = "previous_restored"
)

// Events of restore-journal.
const (
	JournalOnE1Stage                JournalEvent = "E1 stage"
	JournalOnE2StartupApply         JournalEvent = "E2 startup_apply"
	JournalOnE3HealthOk             JournalEvent = "E3 health_ok"
	JournalOnE4HealthFailed         JournalEvent = "E4 health_failed"
	JournalOnE5CancelStaged         JournalEvent = "E5 cancel_staged"
	JournalOnE6Crash                JournalEvent = "E6 crash"
	JournalOnE7ApplyError           JournalEvent = "E7 apply_error"
	JournalOnE8SecondRestoreRequest JournalEvent = "E8 second_restore_request"
)

var journalStates = []JournalState{JournalNone, JournalStaged, JournalPreviousPreserved, JournalActiveInstalled, JournalVerified, JournalCompleted, JournalRollbackStarted, JournalFailedPreserved, JournalPreviousRestored}
var journalEvents = []JournalEvent{JournalOnE1Stage, JournalOnE2StartupApply, JournalOnE3HealthOk, JournalOnE4HealthFailed, JournalOnE5CancelStaged, JournalOnE6Crash, JournalOnE7ApplyError, JournalOnE8SecondRestoreRequest}

// JournalTable is migration/design/machines/restore-journal.md.
var JournalTable = table.New("restore-journal", journalStates, journalEvents,
	// (none)
	table.Go(JournalNone, JournalOnE1Stage, JournalStaged),
	table.Go(JournalNone, JournalOnE2StartupApply, JournalNone),
	table.Go(JournalNone, JournalOnE3HealthOk, JournalNone),
	table.Go(JournalNone, JournalOnE4HealthFailed, JournalNone),
	table.Refuse[JournalState, JournalEvent](JournalNone, JournalOnE5CancelStaged, "not-applicable"),
	table.Go(JournalNone, JournalOnE6Crash, JournalNone),
	table.Refuse[JournalState, JournalEvent](JournalNone, JournalOnE7ApplyError, "not-applicable"),
	table.Go(JournalNone, JournalOnE8SecondRestoreRequest, JournalStaged),
	// staged
	table.Refuse[JournalState, JournalEvent](JournalStaged, JournalOnE1Stage, "ErrRestoreInProgress"),
	table.Go(JournalStaged, JournalOnE2StartupApply, JournalPreviousPreserved, JournalActiveInstalled, JournalVerified),
	table.Refuse[JournalState, JournalEvent](JournalStaged, JournalOnE3HealthOk, "cannot complete pending restore in state \"staged\""),
	table.Refuse[JournalState, JournalEvent](JournalStaged, JournalOnE4HealthFailed, "cannot roll back pending restore in state \"staged\""),
	table.Go(JournalStaged, JournalOnE5CancelStaged, JournalNone),
	table.Go(JournalStaged, JournalOnE6Crash, JournalStaged),
	table.Go(JournalStaged, JournalOnE7ApplyError, JournalStaged),
	table.Refuse[JournalState, JournalEvent](JournalStaged, JournalOnE8SecondRestoreRequest, "ErrRestoreInProgress"),
	// previous_preserved
	table.Refuse[JournalState, JournalEvent](JournalPreviousPreserved, JournalOnE1Stage, "RS:115-117"),
	table.Go(JournalPreviousPreserved, JournalOnE2StartupApply, JournalActiveInstalled, JournalVerified),
	table.Refuse[JournalState, JournalEvent](JournalPreviousPreserved, JournalOnE3HealthOk, "state check RS:397"),
	table.Refuse[JournalState, JournalEvent](JournalPreviousPreserved, JournalOnE4HealthFailed, "cannot roll back ... in state \"previous_preserved\""),
	table.Refuse[JournalState, JournalEvent](JournalPreviousPreserved, JournalOnE5CancelStaged, "only staged can be cancelled"),
	table.Go(JournalPreviousPreserved, JournalOnE6Crash, JournalPreviousPreserved),
	table.Go(JournalPreviousPreserved, JournalOnE7ApplyError, JournalPreviousPreserved),
	table.Refuse[JournalState, JournalEvent](JournalPreviousPreserved, JournalOnE8SecondRestoreRequest, "RS:115-117"),
	// active_installed
	table.Refuse[JournalState, JournalEvent](JournalActiveInstalled, JournalOnE1Stage, "RS:115-117"),
	table.Go(JournalActiveInstalled, JournalOnE2StartupApply, JournalVerified),
	table.Refuse[JournalState, JournalEvent](JournalActiveInstalled, JournalOnE3HealthOk, "state check RS:397"),
	table.Go(JournalActiveInstalled, JournalOnE4HealthFailed, JournalRollbackStarted),
	table.Refuse[JournalState, JournalEvent](JournalActiveInstalled, JournalOnE5CancelStaged, "RO:259-261"),
	table.Go(JournalActiveInstalled, JournalOnE6Crash, JournalActiveInstalled),
	table.Go(JournalActiveInstalled, JournalOnE7ApplyError, JournalActiveInstalled),
	table.Refuse[JournalState, JournalEvent](JournalActiveInstalled, JournalOnE8SecondRestoreRequest, "RS:115-117"),
	// verified
	table.Refuse[JournalState, JournalEvent](JournalVerified, JournalOnE1Stage, "RS:115-117"),
	table.Go(JournalVerified, JournalOnE2StartupApply, JournalVerified),
	table.Go(JournalVerified, JournalOnE3HealthOk, JournalCompleted),
	table.Go(JournalVerified, JournalOnE4HealthFailed, JournalRollbackStarted),
	table.Refuse[JournalState, JournalEvent](JournalVerified, JournalOnE5CancelStaged, "RO:259-261"),
	table.Go(JournalVerified, JournalOnE6Crash, JournalVerified),
	table.Go(JournalVerified, JournalOnE7ApplyError, JournalVerified),
	table.Refuse[JournalState, JournalEvent](JournalVerified, JournalOnE8SecondRestoreRequest, "RS:115-117"),
	// completed
	table.Refuse[JournalState, JournalEvent](JournalCompleted, JournalOnE1Stage, "RS:115-117"),
	table.Go(JournalCompleted, JournalOnE2StartupApply, JournalNone),
	table.Go(JournalCompleted, JournalOnE3HealthOk, JournalNone),
	table.Refuse[JournalState, JournalEvent](JournalCompleted, JournalOnE4HealthFailed, "cannot roll back pending restore in state \"completed\""),
	table.Refuse[JournalState, JournalEvent](JournalCompleted, JournalOnE5CancelStaged, "RO:259-261"),
	table.Go(JournalCompleted, JournalOnE6Crash, JournalCompleted),
	table.Go(JournalCompleted, JournalOnE7ApplyError, JournalCompleted),
	table.Refuse[JournalState, JournalEvent](JournalCompleted, JournalOnE8SecondRestoreRequest, "RS:115-117"),
	// rollback_started
	table.Refuse[JournalState, JournalEvent](JournalRollbackStarted, JournalOnE1Stage, "RS:115-117"),
	table.Go(JournalRollbackStarted, JournalOnE2StartupApply, JournalNone),
	table.Refuse[JournalState, JournalEvent](JournalRollbackStarted, JournalOnE3HealthOk, "state check RS:397"),
	table.Go(JournalRollbackStarted, JournalOnE4HealthFailed, JournalFailedPreserved),
	table.Refuse[JournalState, JournalEvent](JournalRollbackStarted, JournalOnE5CancelStaged, "RO:259-261"),
	table.Go(JournalRollbackStarted, JournalOnE6Crash, JournalRollbackStarted),
	table.Go(JournalRollbackStarted, JournalOnE7ApplyError, JournalRollbackStarted),
	table.Refuse[JournalState, JournalEvent](JournalRollbackStarted, JournalOnE8SecondRestoreRequest, "RS:115-117"),
	// failed_preserved
	table.Refuse[JournalState, JournalEvent](JournalFailedPreserved, JournalOnE1Stage, "RS:115-117"),
	table.Go(JournalFailedPreserved, JournalOnE2StartupApply, JournalNone),
	table.Refuse[JournalState, JournalEvent](JournalFailedPreserved, JournalOnE3HealthOk, "state check RS:397"),
	table.Go(JournalFailedPreserved, JournalOnE4HealthFailed, JournalPreviousRestored),
	table.Refuse[JournalState, JournalEvent](JournalFailedPreserved, JournalOnE5CancelStaged, "RO:259-261"),
	table.Go(JournalFailedPreserved, JournalOnE6Crash, JournalFailedPreserved),
	table.Go(JournalFailedPreserved, JournalOnE7ApplyError, JournalFailedPreserved),
	table.Refuse[JournalState, JournalEvent](JournalFailedPreserved, JournalOnE8SecondRestoreRequest, "RS:115-117"),
	// previous_restored
	table.Refuse[JournalState, JournalEvent](JournalPreviousRestored, JournalOnE1Stage, "RS:115-117"),
	table.Go(JournalPreviousRestored, JournalOnE2StartupApply, JournalNone),
	table.Refuse[JournalState, JournalEvent](JournalPreviousRestored, JournalOnE3HealthOk, "state check RS:397"),
	table.Go(JournalPreviousRestored, JournalOnE4HealthFailed, JournalNone),
	table.Refuse[JournalState, JournalEvent](JournalPreviousRestored, JournalOnE5CancelStaged, "RO:259-261"),
	table.Go(JournalPreviousRestored, JournalOnE6Crash, JournalPreviousRestored),
	table.Go(JournalPreviousRestored, JournalOnE7ApplyError, JournalPreviousRestored),
	table.Refuse[JournalState, JournalEvent](JournalPreviousRestored, JournalOnE8SecondRestoreRequest, "RS:115-117"),
)
