package cloud

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine cloud-sync-file (DESIGN 5.3): the cells of migration/design/machines/cloud-sync-file.md,
// checked cell by cell by tabletest.Conform.

// SyncFileState is a state of cloud-sync-file; its text is the row label of the machine file.
type SyncFileState string

// SyncFileEvent is an event of cloud-sync-file; its text is the column of the machine file.
type SyncFileEvent string

// States of cloud-sync-file.
const (
	FileAbsent        SyncFileState = "Absent"
	FileSynced        SyncFileState = "Synced"
	FileSyncedDeduped SyncFileState = "Synced-deduped"
)

// Events of cloud-sync-file.
const (
	FileOnListCheck         SyncFileEvent = "list-check"
	FileOnMaterialized      SyncFileEvent = "materialized"
	FileOnRemoteEtagChanged SyncFileEvent = "remote-etag-changed"
	FileOnAssetDeleted      SyncFileEvent = "asset-deleted"
	FileOnRepositoryDelete  SyncFileEvent = "repository-delete"
	FileOnBind              SyncFileEvent = "bind"
	FileOnRestart           SyncFileEvent = "restart"
	FileOnTimeout           SyncFileEvent = "timeout"
)

var syncFileTableStates = []SyncFileState{FileAbsent, FileSynced, FileSyncedDeduped}
var syncFileTableEvents = []SyncFileEvent{FileOnListCheck, FileOnMaterialized, FileOnRemoteEtagChanged, FileOnAssetDeleted, FileOnRepositoryDelete, FileOnBind, FileOnRestart, FileOnTimeout}

// SyncFileTable is migration/design/machines/cloud-sync-file.md.
var SyncFileTable = table.New("cloud-sync-file", syncFileTableStates, syncFileTableEvents,
	// Absent
	table.Go(FileAbsent, FileOnListCheck, FileAbsent),
	table.Go(FileAbsent, FileOnMaterialized, FileSynced, FileSyncedDeduped),
	table.Refuse[SyncFileState, SyncFileEvent](FileAbsent, FileOnRemoteEtagChanged, "no row"),
	table.Refuse[SyncFileState, SyncFileEvent](FileAbsent, FileOnAssetDeleted, "no row"),
	table.Go(FileAbsent, FileOnRepositoryDelete, FileAbsent),
	// Synced
	table.Go(FileSynced, FileOnListCheck, FileSynced),
	table.Go(FileSynced, FileOnMaterialized, FileSynced, FileSyncedDeduped),
	table.Go(FileSynced, FileOnRemoteEtagChanged, FileSynced),
	table.Go(FileSynced, FileOnAssetDeleted, FileSyncedDeduped),
	table.Go(FileSynced, FileOnRepositoryDelete, FileAbsent),
	// Synced-deduped
	table.Go(FileSyncedDeduped, FileOnListCheck, FileSyncedDeduped),
	table.Go(FileSyncedDeduped, FileOnMaterialized, FileSynced, FileSyncedDeduped),
	table.Go(FileSyncedDeduped, FileOnRemoteEtagChanged, FileSyncedDeduped),
	table.Go(FileSyncedDeduped, FileOnAssetDeleted, FileSyncedDeduped),
	table.Go(FileSyncedDeduped, FileOnRepositoryDelete, FileAbsent),
	// Absent
	table.Go(FileAbsent, FileOnBind, FileAbsent),
	table.Go(FileAbsent, FileOnRestart, FileAbsent),
	// Synced
	table.Go(FileSynced, FileOnBind, FileSynced),
	table.Go(FileSynced, FileOnRestart, FileSynced),
	// Synced-deduped
	table.Go(FileSyncedDeduped, FileOnBind, FileSyncedDeduped),
	table.Go(FileSyncedDeduped, FileOnRestart, FileSyncedDeduped),
	// Absent
	table.Go(FileAbsent, FileOnTimeout, FileAbsent),
	// Synced
	table.Go(FileSynced, FileOnTimeout, FileSynced),
	// Synced-deduped
	table.Go(FileSyncedDeduped, FileOnTimeout, FileSyncedDeduped),
)
