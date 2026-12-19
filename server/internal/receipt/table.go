package receipt

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine operation-receipt (DESIGN 5.3): the cells of
// migration/design/machines/operation-receipt.md, checked cell by cell by tabletest.Conform.

// State is a state of operation-receipt; its text is the row label of the machine file.
type State string

// Event is an event of operation-receipt; its text is the column of the machine file.
type Event string

// States of operation-receipt. None is the pseudo-state of an absent row.
const (
	None      State = "(none)"
	Pending   State = "pending"
	Completed State = "completed"
	Failed    State = "failed"
)

// Events of operation-receipt.
const (
	OnE1CreateIngest            Event = "E1 create_ingest"
	OnE2CreateReprocess         Event = "E2 create_reprocess"
	OnE3CreateRetry             Event = "E3 create_retry"
	OnE4CreateReindex           Event = "E4 create_reindex"
	OnE5CreateRebuild           Event = "E5 create_rebuild"
	OnE6CreateBackup            Event = "E6 create_backup"
	OnE7IngestDoneOk            Event = "E7 ingest_done_ok"
	OnE8IngestDoneTerminal      Event = "E8 ingest_done_terminal"
	OnE9BackupDone              Event = "E9 backup_done"
	OnE10LinkedStageTerminal    Event = "E10 linked_stage_terminal"
	OnE11LinkedStagesApplied    Event = "E11 linked_stages_applied"
	OnE12ReindexLastPage        Event = "E12 reindex_last_page"
	OnE13ReindexTerminalFailure Event = "E13 reindex_terminal_failure"
	OnE14RebuildScopesPublished Event = "E14 rebuild_scopes_published"
	OnE15DuplicateOrLateSettle  Event = "E15 duplicate_or_late_settle"
	OnE16RestartOrCrash         Event = "E16 restart_or_crash"
	OnE17QueueDbReplaced        Event = "E17 queue_db_replaced"
	OnE18LinkedAssetPurged      Event = "E18 linked_asset_purged"
	OnE19LinkedAssetInactive    Event = "E19 linked_asset_inactive"
)

var tableStates = []State{None, Pending, Completed, Failed}
var tableEvents = []Event{OnE1CreateIngest, OnE2CreateReprocess, OnE3CreateRetry, OnE4CreateReindex, OnE5CreateRebuild, OnE6CreateBackup, OnE7IngestDoneOk, OnE8IngestDoneTerminal, OnE9BackupDone, OnE10LinkedStageTerminal, OnE11LinkedStagesApplied, OnE12ReindexLastPage, OnE13ReindexTerminalFailure, OnE14RebuildScopesPublished, OnE15DuplicateOrLateSettle, OnE16RestartOrCrash, OnE17QueueDbReplaced, OnE18LinkedAssetPurged, OnE19LinkedAssetInactive}

// Table is migration/design/machines/operation-receipt.md.
var Table = table.New("operation-receipt", tableStates, tableEvents,
	// (none)
	table.Go(None, OnE1CreateIngest, Pending),
	table.Go(None, OnE2CreateReprocess, Pending),
	table.Go(None, OnE3CreateRetry, Pending),
	table.Go(None, OnE4CreateReindex, Pending),
	table.Go(None, OnE5CreateRebuild, Pending),
	table.Go(None, OnE6CreateBackup, Pending),
	// pending
	table.Refuse[State, Event](Pending, OnE1CreateIngest, "receipt_id is a fresh uuid per request; PRIMARY KEY, MIG:346-347"),
	table.Refuse[State, Event](Pending, OnE2CreateReprocess, "receipt_id is a fresh uuid per request, PRIMARY KEY: as E1"),
	table.Refuse[State, Event](Pending, OnE3CreateRetry, "receipt_id is a fresh uuid per request, PRIMARY KEY: as E1"),
	table.Refuse[State, Event](Pending, OnE4CreateReindex, "receipt_id is a fresh uuid per request, PRIMARY KEY: as E1"),
	table.Refuse[State, Event](Pending, OnE5CreateRebuild, "receipt_id is a fresh uuid per request, PRIMARY KEY: as E1"),
	table.Refuse[State, Event](Pending, OnE6CreateBackup, "receipt_id is a fresh uuid per request, PRIMARY KEY: as E1"),
	// completed
	table.Refuse[State, Event](Completed, OnE1CreateIngest, "PRIMARY KEY, MIG:346-347"),
	table.Refuse[State, Event](Completed, OnE2CreateReprocess, "PRIMARY KEY"),
	table.Refuse[State, Event](Completed, OnE3CreateRetry, "PRIMARY KEY"),
	table.Refuse[State, Event](Completed, OnE4CreateReindex, "PRIMARY KEY"),
	table.Refuse[State, Event](Completed, OnE5CreateRebuild, "PRIMARY KEY"),
	table.Refuse[State, Event](Completed, OnE6CreateBackup, "PRIMARY KEY"),
	// failed
	table.Refuse[State, Event](Failed, OnE1CreateIngest, "PRIMARY KEY"),
	table.Refuse[State, Event](Failed, OnE2CreateReprocess, "PRIMARY KEY"),
	table.Refuse[State, Event](Failed, OnE3CreateRetry, "PRIMARY KEY"),
	table.Refuse[State, Event](Failed, OnE4CreateReindex, "PRIMARY KEY"),
	table.Refuse[State, Event](Failed, OnE5CreateRebuild, "PRIMARY KEY"),
	table.Refuse[State, Event](Failed, OnE6CreateBackup, "PRIMARY KEY"),
	// (none)
	table.Refuse[State, Event](None, OnE7IngestDoneOk, "OutcomeStale, no row: CH:786-789"),
	table.Refuse[State, Event](None, OnE8IngestDoneTerminal, "OutcomeStale: CH:786-789"),
	table.Refuse[State, Event](None, OnE9BackupDone, "OutcomeStale: CH:631-634"),
	table.Refuse[State, Event](None, OnE10LinkedStageTerminal, "settle UPDATE matches no row: CH:723-738"),
	table.Refuse[State, Event](None, OnE11LinkedStagesApplied, "CH:740-762 matches no row"),
	table.Refuse[State, Event](None, OnE12ReindexLastPage, "PC:252 matches no row"),
	table.Refuse[State, Event](None, OnE13ReindexTerminalFailure, "CH:422 matches no row"),
	// pending
	table.Go(Pending, OnE7IngestDoneOk, Completed),
	table.Go(Pending, OnE8IngestDoneTerminal, Failed),
	table.Go(Pending, OnE9BackupDone, Completed),
	table.Go(Pending, OnE10LinkedStageTerminal, Failed),
	table.Go(Pending, OnE11LinkedStagesApplied, Completed),
	table.Go(Pending, OnE12ReindexLastPage, Completed, Pending),
	table.Go(Pending, OnE13ReindexTerminalFailure, Failed),
	// completed
	table.Refuse[State, Event](Completed, OnE7IngestDoneOk, "UPDATE ... state='pending' matches 0 rows -> OutcomeDuplicate: CH:802,"),
	table.Refuse[State, Event](Completed, OnE8IngestDoneTerminal, "same: CH:802,806-808"),
	table.Refuse[State, Event](Completed, OnE9BackupDone, "CH:645,649-651 OutcomeDuplicate"),
	table.Refuse[State, Event](Completed, OnE10LinkedStageTerminal, "CH:727 `receipt.state='pending'`"),
	table.Refuse[State, Event](Completed, OnE11LinkedStagesApplied, "CH:741 `receipt.state='pending'`"),
	table.Refuse[State, Event](Completed, OnE12ReindexLastPage, "PC:252 `state='pending'`"),
	table.Refuse[State, Event](Completed, OnE13ReindexTerminalFailure, "CH:422 `state='pending'`"),
	// failed
	table.Refuse[State, Event](Failed, OnE7IngestDoneOk, "CH:802,806-808"),
	table.Refuse[State, Event](Failed, OnE8IngestDoneTerminal, "CH:802,806-808"),
	table.Refuse[State, Event](Failed, OnE9BackupDone, "CH:645,649-651"),
	table.Refuse[State, Event](Failed, OnE10LinkedStageTerminal, "CH:727"),
	table.Refuse[State, Event](Failed, OnE11LinkedStagesApplied, "CH:741; a failed receipt is never completed even if all stages later a"),
	table.Refuse[State, Event](Failed, OnE12ReindexLastPage, "PC:252"),
	table.Refuse[State, Event](Failed, OnE13ReindexTerminalFailure, "CH:422"),
	// (none)
	table.Refuse[State, Event](None, OnE14RebuildScopesPublished, "CH:483 matches no row"),
	table.Refuse[State, Event](None, OnE15DuplicateOrLateSettle, "OutcomeStale: CH:633,788"),
	table.Go(None, OnE16RestartOrCrash, None),
	table.Go(None, OnE17QueueDbReplaced, None),
	table.Go(None, OnE18LinkedAssetPurged, None),
	table.Go(None, OnE19LinkedAssetInactive, None),
	// pending
	table.Go(Pending, OnE14RebuildScopesPublished, Completed),
	table.Go(Pending, OnE15DuplicateOrLateSettle, Pending),
	table.Go(Pending, OnE16RestartOrCrash, Pending),
	table.Go(Pending, OnE17QueueDbReplaced, Pending),
	table.Go(Pending, OnE18LinkedAssetPurged, Pending),
	table.Go(Pending, OnE19LinkedAssetInactive, Pending),
	// completed
	table.Refuse[State, Event](Completed, OnE14RebuildScopesPublished, "CH:483 `receipt.state='pending'`"),
	table.Refuse[State, Event](Completed, OnE15DuplicateOrLateSettle, "OutcomeDuplicate CH:806-808"),
	table.Go(Completed, OnE16RestartOrCrash, Completed),
	table.Go(Completed, OnE17QueueDbReplaced, Completed),
	table.Go(Completed, OnE18LinkedAssetPurged, Completed),
	table.Go(Completed, OnE19LinkedAssetInactive, Completed),
	// failed
	table.Refuse[State, Event](Failed, OnE14RebuildScopesPublished, "CH:483"),
	table.Refuse[State, Event](Failed, OnE15DuplicateOrLateSettle, "CH:806-808"),
	table.Go(Failed, OnE16RestartOrCrash, Failed),
	table.Go(Failed, OnE17QueueDbReplaced, Failed),
	table.Go(Failed, OnE18LinkedAssetPurged, Failed),
	table.Go(Failed, OnE19LinkedAssetInactive, Failed),
)
