package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine storage-location-status (DESIGN 5.3): the cells of
// migration/design/machines/storage-location-status.md, checked cell by cell by tabletest.Conform.

// LocationStatus is a state of storage-location-status; its text is the row label of the machine file.
type LocationStatus string

// LocationStatusEvent is an event of storage-location-status; its text is the column of the machine file.
type LocationStatusEvent string

// States of storage-location-status.
const (
	LocationStatusNone        LocationStatus = "(none)"
	LocationStatusActive      LocationStatus = "active"
	LocationStatusOffline     LocationStatus = "offline"
	LocationStatusError       LocationStatus = "error"
	LocationStatusMaintenance LocationStatus = "maintenance"
)

// Events of storage-location-status.
const (
	LocationStatusOnRegister           LocationStatusEvent = "register"
	LocationStatusOnReconcileHealthy   LocationStatusEvent = "reconcile-healthy"
	LocationStatusOnReconcileAbsent    LocationStatusEvent = "reconcile-absent"
	LocationStatusOnReconcileBadMarker LocationStatusEvent = "reconcile-bad-marker"
	LocationStatusOnReconnectBegin     LocationStatusEvent = "reconnect-begin"
	LocationStatusOnReconnectCommit    LocationStatusEvent = "reconnect-commit"
	LocationStatusOnReconnectAbort     LocationStatusEvent = "reconnect-abort"
	LocationStatusOnCrashRestart       LocationStatusEvent = "crash-restart"
	LocationStatusOnDelete             LocationStatusEvent = "delete"
	LocationStatusOnTimeout            LocationStatusEvent = "timeout"
	LocationStatusOnShutdown           LocationStatusEvent = "shutdown"
	LocationStatusOnExternalFsChange   LocationStatusEvent = "external-fs-change"
)

var locationStatusTableStates = []LocationStatus{LocationStatusNone, LocationStatusActive, LocationStatusOffline, LocationStatusError, LocationStatusMaintenance}
var locationStatusTableEvents = []LocationStatusEvent{LocationStatusOnRegister, LocationStatusOnReconcileHealthy, LocationStatusOnReconcileAbsent, LocationStatusOnReconcileBadMarker, LocationStatusOnReconnectBegin, LocationStatusOnReconnectCommit, LocationStatusOnReconnectAbort, LocationStatusOnCrashRestart, LocationStatusOnDelete, LocationStatusOnTimeout, LocationStatusOnShutdown, LocationStatusOnExternalFsChange}

// LocationStatusTable is migration/design/machines/storage-location-status.md.
var LocationStatusTable = table.New("storage-location-status", locationStatusTableStates, locationStatusTableEvents,
	// (none)
	table.Go(LocationStatusNone, LocationStatusOnRegister, LocationStatusActive),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusNone, LocationStatusOnReconcileHealthy, "not found: the `:one` update matches no row"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusNone, LocationStatusOnReconcileAbsent, "not found: the `:one` update matches no row"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusNone, LocationStatusOnReconcileBadMarker, "not found: the `:one` update matches no row"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusNone, LocationStatusOnReconnectBegin, "ErrStorageLocationNotFound"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusNone, LocationStatusOnReconnectCommit, "ErrStorageLocationNotFound"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusNone, LocationStatusOnReconnectAbort, "ErrStorageLocationNotFound"),
	table.Go(LocationStatusNone, LocationStatusOnCrashRestart, LocationStatusNone),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusNone, LocationStatusOnDelete, "ErrStorageLocationNotFound"),
	table.Go(LocationStatusNone, LocationStatusOnTimeout, LocationStatusNone),
	table.Go(LocationStatusNone, LocationStatusOnShutdown, LocationStatusNone),
	table.Go(LocationStatusNone, LocationStatusOnExternalFsChange, LocationStatusNone),
	// active
	table.Go(LocationStatusActive, LocationStatusOnRegister, LocationStatusActive),
	table.Go(LocationStatusActive, LocationStatusOnReconcileHealthy, LocationStatusActive),
	table.Go(LocationStatusActive, LocationStatusOnReconcileAbsent, LocationStatusOffline),
	table.Go(LocationStatusActive, LocationStatusOnReconcileBadMarker, LocationStatusError),
	table.Go(LocationStatusActive, LocationStatusOnReconnectBegin, LocationStatusMaintenance),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusActive, LocationStatusOnReconnectCommit, "not-applicable"),
	table.Go(LocationStatusActive, LocationStatusOnReconnectAbort, LocationStatusActive),
	table.Go(LocationStatusActive, LocationStatusOnCrashRestart, LocationStatusActive),
	table.Delete[LocationStatus, LocationStatusEvent](LocationStatusActive, LocationStatusOnDelete).OrRefuse("refused"),
	table.Go(LocationStatusActive, LocationStatusOnTimeout, LocationStatusActive),
	table.Go(LocationStatusActive, LocationStatusOnShutdown, LocationStatusActive),
	table.Go(LocationStatusActive, LocationStatusOnExternalFsChange, LocationStatusActive),
	// offline
	table.Go(LocationStatusOffline, LocationStatusOnRegister, LocationStatusActive),
	table.Go(LocationStatusOffline, LocationStatusOnReconcileHealthy, LocationStatusActive),
	table.Go(LocationStatusOffline, LocationStatusOnReconcileAbsent, LocationStatusOffline),
	table.Go(LocationStatusOffline, LocationStatusOnReconcileBadMarker, LocationStatusError),
	table.Go(LocationStatusOffline, LocationStatusOnReconnectBegin, LocationStatusMaintenance),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusOffline, LocationStatusOnReconnectCommit, "not-applicable"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusOffline, LocationStatusOnReconnectAbort, "not-applicable"),
	table.Go(LocationStatusOffline, LocationStatusOnCrashRestart, LocationStatusOffline),
	table.Delete[LocationStatus, LocationStatusEvent](LocationStatusOffline, LocationStatusOnDelete),
	table.Go(LocationStatusOffline, LocationStatusOnTimeout, LocationStatusOffline),
	table.Go(LocationStatusOffline, LocationStatusOnShutdown, LocationStatusOffline),
	table.Go(LocationStatusOffline, LocationStatusOnExternalFsChange, LocationStatusOffline),
	// error
	table.Go(LocationStatusError, LocationStatusOnRegister, LocationStatusActive),
	table.Go(LocationStatusError, LocationStatusOnReconcileHealthy, LocationStatusActive),
	table.Go(LocationStatusError, LocationStatusOnReconcileAbsent, LocationStatusOffline),
	table.Go(LocationStatusError, LocationStatusOnReconcileBadMarker, LocationStatusError),
	table.Go(LocationStatusError, LocationStatusOnReconnectBegin, LocationStatusMaintenance),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusError, LocationStatusOnReconnectCommit, "not-applicable"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusError, LocationStatusOnReconnectAbort, "not-applicable"),
	table.Go(LocationStatusError, LocationStatusOnCrashRestart, LocationStatusError),
	table.Delete[LocationStatus, LocationStatusEvent](LocationStatusError, LocationStatusOnDelete),
	table.Go(LocationStatusError, LocationStatusOnTimeout, LocationStatusError),
	table.Go(LocationStatusError, LocationStatusOnShutdown, LocationStatusError),
	table.Go(LocationStatusError, LocationStatusOnExternalFsChange, LocationStatusError),
	// maintenance
	table.Go(LocationStatusMaintenance, LocationStatusOnRegister, LocationStatusActive),
	table.Go(LocationStatusMaintenance, LocationStatusOnReconcileHealthy, LocationStatusActive).OrRefuse("skipped"),
	table.Go(LocationStatusMaintenance, LocationStatusOnReconcileAbsent, LocationStatusActive).OrRefuse("skipped"),
	table.Go(LocationStatusMaintenance, LocationStatusOnReconcileBadMarker, LocationStatusActive).OrRefuse("skipped"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusMaintenance, LocationStatusOnReconnectBegin, "a second reconnect cannot hold the Location lifecycle mutex:"),
	table.Go(LocationStatusMaintenance, LocationStatusOnReconnectCommit, LocationStatusActive).OrRefuse("ErrStorageLocationExists: another Location's row holds the path"),
	table.Go(LocationStatusMaintenance, LocationStatusOnReconnectAbort, LocationStatusActive, LocationStatusOffline, LocationStatusError),
	table.Go(LocationStatusMaintenance, LocationStatusOnCrashRestart, LocationStatusActive).OrRefuse("refused"),
	table.Refuse[LocationStatus, LocationStatusEvent](LocationStatusMaintenance, LocationStatusOnDelete, "ErrRepositoryBusy 'Storage Location is busy': lifecycle mute"),
	table.Go(LocationStatusMaintenance, LocationStatusOnTimeout, LocationStatusMaintenance),
	table.Go(LocationStatusMaintenance, LocationStatusOnShutdown, LocationStatusActive, LocationStatusOffline, LocationStatusError, LocationStatusMaintenance),
	table.Go(LocationStatusMaintenance, LocationStatusOnExternalFsChange, LocationStatusMaintenance),
)
