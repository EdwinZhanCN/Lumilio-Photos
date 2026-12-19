package backup

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine restore-operation (DESIGN 5.3): the cells of
// migration/design/machines/restore-operation.md, checked cell by cell by
// tabletest.Conform. The state is the `status` of the restore operation
// receipt; its only writer is backup/ops.Journal.

// OperationState is a state of restore-operation; its text is the row label of the machine file.
type OperationState string

// OperationEvent is an event of restore-operation; its text is the column of the machine file.
type OperationEvent string

// States of restore-operation.
const (
	OperationNone             OperationState = "(none)"
	OperationStaged           OperationState = "staged"
	OperationRestartRequested OperationState = "restart_requested"
	OperationInstalling       OperationState = "installing"
	OperationVerifying        OperationState = "verifying"
	OperationCompleted        OperationState = "completed"
	OperationRollingBack      OperationState = "rolling_back"
	OperationRolledBack       OperationState = "rolled_back"
	OperationFailed           OperationState = "failed"
)

// Events of restore-operation.
const (
	OperationOnE1Stage            OperationEvent = "E1 stage"
	OperationOnE2Accept           OperationEvent = "E2 accept"
	OperationOnE3AcceptanceFailed OperationEvent = "E3 acceptance_failed"
	OperationOnE4RestartRejected  OperationEvent = "E4 restart_rejected"
	OperationOnE5StartupApply     OperationEvent = "E5 startup_apply"
	OperationOnE6Installed        OperationEvent = "E6 installed"
	OperationOnE7HealthOk         OperationEvent = "E7 health_ok"
	OperationOnE8HealthFailed     OperationEvent = "E8 health_failed"
	OperationOnE9RollbackDone     OperationEvent = "E9 rollback_done"
	OperationOnE10InstallError    OperationEvent = "E10 install_error"
	OperationOnE11RollbackError   OperationEvent = "E11 rollback_error"
	OperationOnE12NewRestore      OperationEvent = "E12 new_restore"
	OperationOnE13OrphanSettled   OperationEvent = "E13 orphan_settled"
)

var operationStates = []OperationState{OperationNone, OperationStaged, OperationRestartRequested, OperationInstalling, OperationVerifying, OperationCompleted, OperationRollingBack, OperationRolledBack, OperationFailed}
var operationEvents = []OperationEvent{OperationOnE1Stage, OperationOnE2Accept, OperationOnE3AcceptanceFailed, OperationOnE4RestartRejected, OperationOnE5StartupApply, OperationOnE6Installed, OperationOnE7HealthOk, OperationOnE8HealthFailed, OperationOnE9RollbackDone, OperationOnE10InstallError, OperationOnE11RollbackError, OperationOnE12NewRestore, OperationOnE13OrphanSettled}

// OperationTable is migration/design/machines/restore-operation.md.
var OperationTable = table.New("restore-operation", operationStates, operationEvents,
	// (none): for a marker event, no receipt of the marker's operation
	// (amendment 538): the write makes it from the marker; `-> (none)` with
	// no marker or an empty operation_id writes nothing.
	table.Go(OperationNone, OperationOnE1Stage, OperationStaged, OperationFailed),
	table.Go(OperationNone, OperationOnE2Accept, OperationRestartRequested, OperationNone).OrRefuse("os.ErrNotExist from marker read"),
	table.Go(OperationNone, OperationOnE3AcceptanceFailed, OperationFailed, OperationNone).OrRefuse("no marker"),
	table.Go(OperationNone, OperationOnE4RestartRejected, OperationNone),
	table.Go(OperationNone, OperationOnE5StartupApply, OperationNone, OperationInstalling, OperationVerifying, OperationRollingBack, OperationCompleted),
	table.Go(OperationNone, OperationOnE6Installed, OperationVerifying, OperationNone),
	table.Go(OperationNone, OperationOnE7HealthOk, OperationCompleted, OperationNone),
	table.Go(OperationNone, OperationOnE8HealthFailed, OperationRollingBack, OperationNone),
	table.Go(OperationNone, OperationOnE9RollbackDone, OperationRolledBack, OperationNone),
	table.Go(OperationNone, OperationOnE10InstallError, OperationFailed, OperationNone),
	table.Go(OperationNone, OperationOnE11RollbackError, OperationFailed, OperationNone),
	table.Go(OperationNone, OperationOnE12NewRestore, OperationStaged),
	table.Go(OperationNone, OperationOnE13OrphanSettled, OperationNone),
	// staged
	table.Go(OperationStaged, OperationOnE1Stage, OperationStaged, OperationFailed),
	table.Go(OperationStaged, OperationOnE2Accept, OperationRestartRequested),
	table.Go(OperationStaged, OperationOnE3AcceptanceFailed, OperationFailed),
	table.Go(OperationStaged, OperationOnE4RestartRejected, OperationFailed),
	table.Go(OperationStaged, OperationOnE5StartupApply, OperationInstalling, OperationVerifying, OperationRollingBack),
	table.Go(OperationStaged, OperationOnE6Installed, OperationVerifying),
	table.Go(OperationStaged, OperationOnE7HealthOk, OperationCompleted),
	table.Go(OperationStaged, OperationOnE8HealthFailed, OperationRollingBack),
	table.Go(OperationStaged, OperationOnE9RollbackDone, OperationRolledBack),
	table.Go(OperationStaged, OperationOnE10InstallError, OperationFailed),
	table.Go(OperationStaged, OperationOnE11RollbackError, OperationFailed),
	table.Go(OperationStaged, OperationOnE12NewRestore, OperationStaged),
	table.Go(OperationStaged, OperationOnE13OrphanSettled, OperationFailed),
	// restart_requested
	table.Go(OperationRestartRequested, OperationOnE1Stage, OperationStaged),
	table.Go(OperationRestartRequested, OperationOnE2Accept, OperationRestartRequested),
	table.Go(OperationRestartRequested, OperationOnE3AcceptanceFailed, OperationFailed),
	table.Go(OperationRestartRequested, OperationOnE4RestartRejected, OperationFailed),
	table.Go(OperationRestartRequested, OperationOnE5StartupApply, OperationInstalling, OperationVerifying, OperationRollingBack),
	table.Go(OperationRestartRequested, OperationOnE6Installed, OperationVerifying),
	table.Go(OperationRestartRequested, OperationOnE7HealthOk, OperationCompleted),
	table.Go(OperationRestartRequested, OperationOnE8HealthFailed, OperationRollingBack),
	table.Go(OperationRestartRequested, OperationOnE9RollbackDone, OperationRolledBack),
	table.Go(OperationRestartRequested, OperationOnE10InstallError, OperationFailed),
	table.Go(OperationRestartRequested, OperationOnE11RollbackError, OperationFailed),
	table.Go(OperationRestartRequested, OperationOnE12NewRestore, OperationStaged),
	table.Go(OperationRestartRequested, OperationOnE13OrphanSettled, OperationFailed),
	// installing
	table.Refuse[OperationState, OperationEvent](OperationInstalling, OperationOnE1Stage, "marker exists"),
	table.Refuse[OperationState, OperationEvent](OperationInstalling, OperationOnE2Accept, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationInstalling, OperationOnE3AcceptanceFailed, "RO:259-261"),
	table.Go(OperationInstalling, OperationOnE4RestartRejected, OperationFailed),
	table.Go(OperationInstalling, OperationOnE5StartupApply, OperationInstalling, OperationVerifying, OperationRollingBack),
	table.Go(OperationInstalling, OperationOnE6Installed, OperationVerifying),
	table.Go(OperationInstalling, OperationOnE7HealthOk, OperationCompleted),
	table.Go(OperationInstalling, OperationOnE8HealthFailed, OperationRollingBack),
	table.Go(OperationInstalling, OperationOnE9RollbackDone, OperationRolledBack),
	table.Go(OperationInstalling, OperationOnE10InstallError, OperationFailed),
	table.Go(OperationInstalling, OperationOnE11RollbackError, OperationFailed),
	table.Refuse[OperationState, OperationEvent](OperationInstalling, OperationOnE12NewRestore, "marker exists"),
	table.Go(OperationInstalling, OperationOnE13OrphanSettled, OperationFailed),
	// verifying
	table.Refuse[OperationState, OperationEvent](OperationVerifying, OperationOnE1Stage, "RS:115-117"),
	table.Refuse[OperationState, OperationEvent](OperationVerifying, OperationOnE2Accept, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationVerifying, OperationOnE3AcceptanceFailed, "RO:259-261"),
	table.Go(OperationVerifying, OperationOnE4RestartRejected, OperationFailed),
	table.Go(OperationVerifying, OperationOnE5StartupApply, OperationInstalling, OperationVerifying, OperationRollingBack),
	table.Go(OperationVerifying, OperationOnE6Installed, OperationVerifying),
	table.Go(OperationVerifying, OperationOnE7HealthOk, OperationCompleted),
	table.Go(OperationVerifying, OperationOnE8HealthFailed, OperationRollingBack),
	table.Go(OperationVerifying, OperationOnE9RollbackDone, OperationRolledBack),
	table.Go(OperationVerifying, OperationOnE10InstallError, OperationFailed),
	table.Go(OperationVerifying, OperationOnE11RollbackError, OperationFailed),
	table.Refuse[OperationState, OperationEvent](OperationVerifying, OperationOnE12NewRestore, "RS:115-117"),
	table.Go(OperationVerifying, OperationOnE13OrphanSettled, OperationFailed),
	// completed
	table.Go(OperationCompleted, OperationOnE1Stage, OperationStaged),
	table.Refuse[OperationState, OperationEvent](OperationCompleted, OperationOnE2Accept, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationCompleted, OperationOnE3AcceptanceFailed, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationCompleted, OperationOnE4RestartRejected, "terminal: no change"),
	table.Go(OperationCompleted, OperationOnE5StartupApply, OperationCompleted),
	table.Refuse[OperationState, OperationEvent](OperationCompleted, OperationOnE6Installed, "not-applicable"),
	table.Go(OperationCompleted, OperationOnE7HealthOk, OperationCompleted),
	table.Refuse[OperationState, OperationEvent](OperationCompleted, OperationOnE8HealthFailed, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationCompleted, OperationOnE9RollbackDone, "not-applicable"),
	table.Go(OperationCompleted, OperationOnE10InstallError, OperationFailed),
	table.Refuse[OperationState, OperationEvent](OperationCompleted, OperationOnE11RollbackError, "not-applicable"),
	table.Go(OperationCompleted, OperationOnE12NewRestore, OperationStaged),
	table.Go(OperationCompleted, OperationOnE13OrphanSettled, OperationCompleted),
	// rolling_back
	table.Refuse[OperationState, OperationEvent](OperationRollingBack, OperationOnE1Stage, "marker exists"),
	table.Refuse[OperationState, OperationEvent](OperationRollingBack, OperationOnE2Accept, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationRollingBack, OperationOnE3AcceptanceFailed, "RO:259-261"),
	table.Go(OperationRollingBack, OperationOnE4RestartRejected, OperationFailed),
	table.Go(OperationRollingBack, OperationOnE5StartupApply, OperationInstalling, OperationVerifying, OperationRollingBack),
	table.Refuse[OperationState, OperationEvent](OperationRollingBack, OperationOnE6Installed, "not-applicable"),
	table.Go(OperationRollingBack, OperationOnE7HealthOk, OperationCompleted),
	table.Go(OperationRollingBack, OperationOnE8HealthFailed, OperationRollingBack),
	table.Go(OperationRollingBack, OperationOnE9RollbackDone, OperationRolledBack),
	table.Go(OperationRollingBack, OperationOnE10InstallError, OperationFailed),
	table.Go(OperationRollingBack, OperationOnE11RollbackError, OperationFailed),
	table.Refuse[OperationState, OperationEvent](OperationRollingBack, OperationOnE12NewRestore, "RS:115-117"),
	table.Go(OperationRollingBack, OperationOnE13OrphanSettled, OperationFailed),
	// rolled_back
	table.Go(OperationRolledBack, OperationOnE1Stage, OperationStaged),
	table.Refuse[OperationState, OperationEvent](OperationRolledBack, OperationOnE2Accept, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationRolledBack, OperationOnE3AcceptanceFailed, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationRolledBack, OperationOnE4RestartRejected, "terminal"),
	table.Go(OperationRolledBack, OperationOnE5StartupApply, OperationRollingBack),
	table.Refuse[OperationState, OperationEvent](OperationRolledBack, OperationOnE6Installed, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationRolledBack, OperationOnE7HealthOk, "not-applicable"),
	table.Go(OperationRolledBack, OperationOnE8HealthFailed, OperationRollingBack),
	table.Go(OperationRolledBack, OperationOnE9RollbackDone, OperationRolledBack),
	table.Go(OperationRolledBack, OperationOnE10InstallError, OperationFailed),
	table.Go(OperationRolledBack, OperationOnE11RollbackError, OperationFailed),
	table.Go(OperationRolledBack, OperationOnE12NewRestore, OperationStaged),
	table.Go(OperationRolledBack, OperationOnE13OrphanSettled, OperationRolledBack),
	// failed
	table.Go(OperationFailed, OperationOnE1Stage, OperationStaged),
	table.Refuse[OperationState, OperationEvent](OperationFailed, OperationOnE2Accept, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationFailed, OperationOnE3AcceptanceFailed, "not-applicable"),
	table.Refuse[OperationState, OperationEvent](OperationFailed, OperationOnE4RestartRejected, "terminal"),
	table.Go(OperationFailed, OperationOnE5StartupApply, OperationFailed, OperationInstalling, OperationVerifying, OperationRollingBack, OperationCompleted),
	table.Go(OperationFailed, OperationOnE6Installed, OperationVerifying),
	table.Go(OperationFailed, OperationOnE7HealthOk, OperationCompleted),
	table.Go(OperationFailed, OperationOnE8HealthFailed, OperationRollingBack),
	table.Go(OperationFailed, OperationOnE9RollbackDone, OperationRolledBack),
	table.Go(OperationFailed, OperationOnE10InstallError, OperationFailed),
	table.Go(OperationFailed, OperationOnE11RollbackError, OperationFailed),
	table.Go(OperationFailed, OperationOnE12NewRestore, OperationStaged),
	table.Go(OperationFailed, OperationOnE13OrphanSettled, OperationFailed),
)
