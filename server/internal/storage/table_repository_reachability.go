package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-reachability (DESIGN 5.3): the cells of
// migration/design/machines/repository-reachability.md, checked cell by cell by tabletest.Conform.

// ReachState is a state of repository-reachability; its text is the row label of the machine file.
type ReachState string

// ReachEvent is an event of repository-reachability; its text is the column of the machine file.
type ReachEvent string

// States of repository-reachability.
const (
	ReachNone             ReachState = "(none)"
	ReachActive           ReachState = "active"
	ReachOffline          ReachState = "offline"
	ReachIdentityError    ReachState = "identity_error"
	ReachRecoveryRequired ReachState = "recovery_required"
	ReachMaintenance      ReachState = "maintenance"
)

// Events of repository-reachability.
const (
	ReachOnReconcilePresentValid ReachEvent = "reconcile-present-valid"
	ReachOnReconcileAbsent       ReachEvent = "reconcile-absent"
	ReachOnReconcileIdentity     ReachEvent = "reconcile-identity"
	ReachOnReconcileUnreadable   ReachEvent = "reconcile-unreadable"
	ReachOnOwnershipLost         ReachEvent = "ownership-lost"
	ReachOnMaintenanceBegin      ReachEvent = "maintenance-begin"
	ReachOnPathCutover           ReachEvent = "path-cutover"
	ReachOnMaintenanceEnd        ReachEvent = "maintenance-end"
	ReachOnRekeyFinish           ReachEvent = "rekey-finish"
	ReachOnDetach                ReachEvent = "detach"
	ReachOnCreate                ReachEvent = "create"
	ReachOnCrashRestart          ReachEvent = "crash-restart"
	ReachOnHandleOpen            ReachEvent = "handle-open"
	ReachOnTimeout               ReachEvent = "timeout"
	ReachOnShutdown              ReachEvent = "shutdown"
	ReachOnExternalFsChange      ReachEvent = "external-fs-change"
	ReachOnBeginActivity         ReachEvent = "begin-activity"
	ReachOnCapacityRecovered     ReachEvent = "capacity-recovered"
)

var reachabilityTableStates = []ReachState{ReachNone, ReachActive, ReachOffline, ReachIdentityError, ReachRecoveryRequired, ReachMaintenance}
var reachabilityTableEvents = []ReachEvent{ReachOnReconcilePresentValid, ReachOnReconcileAbsent, ReachOnReconcileIdentity, ReachOnReconcileUnreadable, ReachOnOwnershipLost, ReachOnMaintenanceBegin, ReachOnPathCutover, ReachOnMaintenanceEnd, ReachOnRekeyFinish, ReachOnDetach, ReachOnCreate, ReachOnCrashRestart, ReachOnHandleOpen, ReachOnTimeout, ReachOnShutdown, ReachOnExternalFsChange, ReachOnBeginActivity, ReachOnCapacityRecovered}

// ReachabilityTable is migration/design/machines/repository-reachability.md.
var ReachabilityTable = table.New("repository-reachability", reachabilityTableStates, reachabilityTableEvents,
	// (none)
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnReconcilePresentValid, "not found: the re-read under the lease misses"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnReconcileAbsent, "not found: the re-read under the lease misses"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnReconcileIdentity, "not found: the re-read under the lease misses"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnReconcileUnreadable, "not found: the re-read under the lease misses"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnOwnershipLost, "not found: the re-read under the lease misses"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnMaintenanceBegin, "ErrRepositoryNotFound"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnPathCutover, "ErrRepositoryNotFound"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnMaintenanceEnd, "ErrRepositoryNotFound"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnRekeyFinish, "ErrRepositoryNotFound"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnDetach, "ErrRepositoryNotFound"),
	table.Go(ReachNone, ReachOnCreate, ReachActive).OrRefuse("ErrRepositoryExistsAtPath: another row holds the path; ErrStorageLocationNotFound: the Location the row names has no row; ErrVolumeUnqualified: the volume's name rules are not qualified"),
	table.Go(ReachNone, ReachOnCrashRestart, ReachNone),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnHandleOpen, "ErrRepositoryUnavailable: the row's re-read misses"),
	table.Go(ReachNone, ReachOnTimeout, ReachNone),
	table.Go(ReachNone, ReachOnShutdown, ReachNone),
	table.Go(ReachNone, ReachOnExternalFsChange, ReachNone),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnBeginActivity, "no row: the guarded update matches none"),
	table.Refuse[ReachState, ReachEvent](ReachNone, ReachOnCapacityRecovered, "no row: the guarded update matches none"),
	// active
	table.Go(ReachActive, ReachOnReconcilePresentValid, ReachActive),
	table.Go(ReachActive, ReachOnReconcileAbsent, ReachOffline),
	table.Go(ReachActive, ReachOnReconcileIdentity, ReachIdentityError),
	table.Go(ReachActive, ReachOnReconcileUnreadable, ReachActive),
	table.Go(ReachActive, ReachOnOwnershipLost, ReachOffline),
	table.Go(ReachActive, ReachOnMaintenanceBegin, ReachMaintenance),
	table.Refuse[ReachState, ReachEvent](ReachActive, ReachOnPathCutover, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachActive, ReachOnMaintenanceEnd, "no row matches `reachability = 'maintenance'`"),
	table.Refuse[ReachState, ReachEvent](ReachActive, ReachOnRekeyFinish, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachActive, ReachOnDetach, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachActive, ReachOnCreate, "ErrRepositoryExistsAtPath / unique path"),
	table.Go(ReachActive, ReachOnCrashRestart, ReachActive),
	table.Go(ReachActive, ReachOnHandleOpen, ReachActive),
	table.Go(ReachActive, ReachOnTimeout, ReachActive),
	table.Go(ReachActive, ReachOnShutdown, ReachActive),
	table.Go(ReachActive, ReachOnExternalFsChange, ReachActive),
	table.Go(ReachActive, ReachOnBeginActivity, ReachActive),
	table.Go(ReachActive, ReachOnCapacityRecovered, ReachActive),
	// offline
	table.Go(ReachOffline, ReachOnReconcilePresentValid, ReachActive),
	table.Go(ReachOffline, ReachOnReconcileAbsent, ReachOffline),
	table.Go(ReachOffline, ReachOnReconcileIdentity, ReachIdentityError),
	table.Go(ReachOffline, ReachOnReconcileUnreadable, ReachOffline),
	table.Go(ReachOffline, ReachOnOwnershipLost, ReachOffline),
	table.Go(ReachOffline, ReachOnMaintenanceBegin, ReachMaintenance),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnPathCutover, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnMaintenanceEnd, "no match"),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnRekeyFinish, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnDetach, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnCreate, "unique path"),
	table.Go(ReachOffline, ReachOnCrashRestart, ReachOffline),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnHandleOpen, "ErrRepositoryUnavailable 'reachability=offline'"),
	table.Go(ReachOffline, ReachOnTimeout, ReachOffline),
	table.Go(ReachOffline, ReachOnShutdown, ReachOffline),
	table.Go(ReachOffline, ReachOnExternalFsChange, ReachOffline),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnBeginActivity, "ErrRepositoryBusy: reachability not active"),
	table.Refuse[ReachState, ReachEvent](ReachOffline, ReachOnCapacityRecovered, "not active: the resume matches no row"),
	// identity_error
	table.Go(ReachIdentityError, ReachOnReconcilePresentValid, ReachActive),
	table.Go(ReachIdentityError, ReachOnReconcileAbsent, ReachOffline),
	table.Go(ReachIdentityError, ReachOnReconcileIdentity, ReachIdentityError),
	table.Go(ReachIdentityError, ReachOnReconcileUnreadable, ReachIdentityError),
	table.Go(ReachIdentityError, ReachOnOwnershipLost, ReachOffline),
	table.Go(ReachIdentityError, ReachOnMaintenanceBegin, ReachMaintenance),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnPathCutover, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnMaintenanceEnd, "no match"),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnRekeyFinish, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnDetach, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnCreate, "unique path"),
	table.Go(ReachIdentityError, ReachOnCrashRestart, ReachIdentityError),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnHandleOpen, "ErrRepositoryUnavailable"),
	table.Go(ReachIdentityError, ReachOnTimeout, ReachIdentityError),
	table.Go(ReachIdentityError, ReachOnShutdown, ReachIdentityError),
	table.Go(ReachIdentityError, ReachOnExternalFsChange, ReachIdentityError),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnBeginActivity, "ErrRepositoryBusy: reachability not active"),
	table.Refuse[ReachState, ReachEvent](ReachIdentityError, ReachOnCapacityRecovered, "not active: the resume matches no row"),
	// recovery_required
	table.Go(ReachRecoveryRequired, ReachOnReconcilePresentValid, ReachActive),
	table.Go(ReachRecoveryRequired, ReachOnReconcileAbsent, ReachOffline),
	table.Go(ReachRecoveryRequired, ReachOnReconcileIdentity, ReachIdentityError),
	table.Go(ReachRecoveryRequired, ReachOnReconcileUnreadable, ReachRecoveryRequired),
	table.Go(ReachRecoveryRequired, ReachOnOwnershipLost, ReachOffline),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnMaintenanceBegin, "BlockerRecoveryRequired withholds every action; state unreac"),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnPathCutover, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnMaintenanceEnd, "no match"),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnRekeyFinish, "not-applicable"),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnDetach, "BlockerRecoveryRequired"),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnCreate, "unique path"),
	table.Go(ReachRecoveryRequired, ReachOnCrashRestart, ReachRecoveryRequired),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnHandleOpen, "ErrRepositoryUnavailable"),
	table.Go(ReachRecoveryRequired, ReachOnTimeout, ReachRecoveryRequired),
	table.Go(ReachRecoveryRequired, ReachOnShutdown, ReachRecoveryRequired),
	table.Go(ReachRecoveryRequired, ReachOnExternalFsChange, ReachRecoveryRequired),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnBeginActivity, "ErrRepositoryBusy: reachability not active"),
	table.Refuse[ReachState, ReachEvent](ReachRecoveryRequired, ReachOnCapacityRecovered, "not active: the resume matches no row"),
	// maintenance
	table.Go(ReachMaintenance, ReachOnReconcilePresentValid, ReachActive).OrRefuse("skipped"),
	table.Go(ReachMaintenance, ReachOnReconcileAbsent, ReachActive).OrRefuse("skipped"),
	table.Go(ReachMaintenance, ReachOnReconcileIdentity, ReachActive).OrRefuse("skipped"),
	table.Go(ReachMaintenance, ReachOnReconcileUnreadable, ReachActive).OrRefuse("skipped"),
	table.Refuse[ReachState, ReachEvent](ReachMaintenance, ReachOnOwnershipLost, "skipped; claim is only attempted for rows in the active snap"),
	table.Refuse[ReachState, ReachEvent](ReachMaintenance, ReachOnMaintenanceBegin, "`reachability <> 'maintenance'` matches no row -> ErrReposit"),
	table.Go(ReachMaintenance, ReachOnPathCutover, ReachMaintenance).OrRefuse("ErrRepositoryExistsAtPath: another Repository's row holds the path; ErrStorageLocationNotFound: the destination Location has no row; ErrVolumeUnqualified: re-measured rules that are not qualified"),
	table.Go(ReachMaintenance, ReachOnMaintenanceEnd, ReachActive, ReachOffline, ReachIdentityError),
	table.Go(ReachMaintenance, ReachOnRekeyFinish, ReachActive),
	table.Delete[ReachState, ReachEvent](ReachMaintenance, ReachOnDetach).OrRefuse("BlockerMaintenance"),
	table.Refuse[ReachState, ReachEvent](ReachMaintenance, ReachOnCreate, "unique path"),
	table.Go(ReachMaintenance, ReachOnCrashRestart, ReachActive, ReachMaintenance),
	table.Refuse[ReachState, ReachEvent](ReachMaintenance, ReachOnHandleOpen, "ErrRepositoryBusy 'repository is under maintenance'"),
	table.Refuse[ReachState, ReachEvent](ReachMaintenance, ReachOnTimeout, "skipped"),
	table.Go(ReachMaintenance, ReachOnShutdown, ReachActive, ReachOffline, ReachIdentityError, ReachMaintenance),
	table.Go(ReachMaintenance, ReachOnExternalFsChange, ReachMaintenance),
	table.Refuse[ReachState, ReachEvent](ReachMaintenance, ReachOnBeginActivity, "ErrRepositoryBusy: reachability not active"),
	table.Refuse[ReachState, ReachEvent](ReachMaintenance, ReachOnCapacityRecovered, "not active: the resume matches no row"),
)
