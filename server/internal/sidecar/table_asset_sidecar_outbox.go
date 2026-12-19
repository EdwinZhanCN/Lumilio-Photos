package sidecar

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine asset-sidecar-outbox (DESIGN 5.3): the cells of
// migration/design/machines/asset-sidecar-outbox.md, checked cell by cell by tabletest.Conform.

// OutboxState is a state of asset-sidecar-outbox; its text is the row label of the machine file.
type OutboxState string

// OutboxEvent is an event of asset-sidecar-outbox; its text is the column of the machine file.
type OutboxEvent string

// States of asset-sidecar-outbox.
const (
	OutboxAbsent    OutboxState = "(none)"
	OutboxDue       OutboxState = "due"
	OutboxDeferred  OutboxState = "deferred"
	OutboxWaiting   OutboxState = "waiting"
	OutboxPublished OutboxState = "published"
)

// Events of asset-sidecar-outbox.
const (
	OutboxE1FactChanged            OutboxEvent = "E1 fact_changed"
	OutboxE2EntryRebound           OutboxEvent = "E2 entry_rebound"
	OutboxE3DrainAck               OutboxEvent = "E3 drain_ack"
	OutboxE4DrainDefer             OutboxEvent = "E4 drain_defer"
	OutboxE5RetryElapsed           OutboxEvent = "E5 retry_elapsed"
	OutboxE6RestoreFromSidecar     OutboxEvent = "E6 restore_from_sidecar"
	OutboxE7RequeueCatalogWins     OutboxEvent = "E7 requeue_catalog_wins"
	OutboxE8AssetPurged            OutboxEvent = "E8 asset_purged"
	OutboxE9RepositoryLeavesActive OutboxEvent = "E9 repository_leaves_active"
	OutboxE10Restart               OutboxEvent = "E10 restart"
)

var outboxStates = []OutboxState{OutboxAbsent, OutboxDue, OutboxDeferred, OutboxWaiting, OutboxPublished}
var outboxEvents = []OutboxEvent{OutboxE1FactChanged, OutboxE2EntryRebound, OutboxE3DrainAck, OutboxE4DrainDefer, OutboxE5RetryElapsed, OutboxE6RestoreFromSidecar, OutboxE7RequeueCatalogWins, OutboxE8AssetPurged, OutboxE9RepositoryLeavesActive, OutboxE10Restart}

// OutboxTable is migration/design/machines/asset-sidecar-outbox.md.
var OutboxTable = table.New("asset-sidecar-outbox", outboxStates, outboxEvents,
	// (none)
	table.Go(OutboxAbsent, OutboxE1FactChanged, OutboxDue, OutboxWaiting),
	table.Go(OutboxAbsent, OutboxE2EntryRebound, OutboxAbsent),
	table.Refuse[OutboxState, OutboxEvent](OutboxAbsent, OutboxE3DrainAck, "no row; acknowledge UPDATE matches 0"),
	table.Refuse[OutboxState, OutboxEvent](OutboxAbsent, OutboxE4DrainDefer, "no row; UPDATE matches 0"),
	table.Go(OutboxAbsent, OutboxE5RetryElapsed, OutboxAbsent),
	// due
	table.Go(OutboxDue, OutboxE1FactChanged, OutboxDue, OutboxWaiting),
	table.Go(OutboxDue, OutboxE2EntryRebound, OutboxDue, OutboxWaiting),
	table.Go(OutboxDue, OutboxE3DrainAck, OutboxPublished, OutboxDue),
	table.Go(OutboxDue, OutboxE4DrainDefer, OutboxDeferred, OutboxDue),
	table.Go(OutboxDue, OutboxE5RetryElapsed, OutboxDue),
	// deferred
	table.Go(OutboxDeferred, OutboxE1FactChanged, OutboxDue, OutboxWaiting),
	table.Go(OutboxDeferred, OutboxE2EntryRebound, OutboxDeferred),
	table.Go(OutboxDeferred, OutboxE3DrainAck, OutboxPublished, OutboxDeferred),
	table.Go(OutboxDeferred, OutboxE4DrainDefer, OutboxDeferred),
	table.Go(OutboxDeferred, OutboxE5RetryElapsed, OutboxDue, OutboxWaiting),
	// waiting
	table.Go(OutboxWaiting, OutboxE1FactChanged, OutboxDue, OutboxWaiting),
	table.Go(OutboxWaiting, OutboxE2EntryRebound, OutboxDue, OutboxWaiting),
	table.Go(OutboxWaiting, OutboxE3DrainAck, OutboxWaiting),
	table.Go(OutboxWaiting, OutboxE4DrainDefer, OutboxDeferred, OutboxWaiting),
	table.Go(OutboxWaiting, OutboxE5RetryElapsed, OutboxWaiting),
	// published
	table.Go(OutboxPublished, OutboxE1FactChanged, OutboxDue, OutboxWaiting),
	table.Go(OutboxPublished, OutboxE2EntryRebound, OutboxDue, OutboxWaiting),
	table.Refuse[OutboxState, OutboxEvent](OutboxPublished, OutboxE3DrainAck, "`applied_revision < revision` false: 0 rows"),
	table.Refuse[OutboxState, OutboxEvent](OutboxPublished, OutboxE4DrainDefer, "`applied_revision < revision` false: 0 rows"),
	table.Go(OutboxPublished, OutboxE5RetryElapsed, OutboxPublished),
	// (none)
	table.Go(OutboxAbsent, OutboxE6RestoreFromSidecar, OutboxAbsent),
	table.Refuse[OutboxState, OutboxEvent](OutboxAbsent, OutboxE7RequeueCatalogWins, "UPDATE matches no row"),
	table.Go(OutboxAbsent, OutboxE8AssetPurged, OutboxAbsent),
	table.Go(OutboxAbsent, OutboxE9RepositoryLeavesActive, OutboxAbsent),
	table.Go(OutboxAbsent, OutboxE10Restart, OutboxAbsent),
	// due
	table.Go(OutboxDue, OutboxE6RestoreFromSidecar, OutboxDue),
	table.Go(OutboxDue, OutboxE7RequeueCatalogWins, OutboxDue, OutboxWaiting),
	table.Go(OutboxDue, OutboxE8AssetPurged, OutboxAbsent),
	table.Go(OutboxDue, OutboxE9RepositoryLeavesActive, OutboxWaiting, OutboxDue),
	table.Go(OutboxDue, OutboxE10Restart, OutboxDue),
	// deferred
	table.Go(OutboxDeferred, OutboxE6RestoreFromSidecar, OutboxDeferred),
	table.Go(OutboxDeferred, OutboxE7RequeueCatalogWins, OutboxDeferred),
	table.Go(OutboxDeferred, OutboxE8AssetPurged, OutboxAbsent),
	table.Go(OutboxDeferred, OutboxE9RepositoryLeavesActive, OutboxDeferred),
	table.Go(OutboxDeferred, OutboxE10Restart, OutboxDeferred),
	// waiting
	table.Go(OutboxWaiting, OutboxE6RestoreFromSidecar, OutboxWaiting),
	table.Go(OutboxWaiting, OutboxE7RequeueCatalogWins, OutboxDue, OutboxWaiting),
	table.Go(OutboxWaiting, OutboxE8AssetPurged, OutboxAbsent),
	table.Go(OutboxWaiting, OutboxE9RepositoryLeavesActive, OutboxDue, OutboxWaiting),
	table.Go(OutboxWaiting, OutboxE10Restart, OutboxWaiting),
	// published
	table.Go(OutboxPublished, OutboxE6RestoreFromSidecar, OutboxDue, OutboxWaiting),
	table.Go(OutboxPublished, OutboxE7RequeueCatalogWins, OutboxDue, OutboxWaiting),
	table.Go(OutboxPublished, OutboxE8AssetPurged, OutboxAbsent),
	table.Go(OutboxPublished, OutboxE9RepositoryLeavesActive, OutboxPublished),
	table.Go(OutboxPublished, OutboxE10Restart, OutboxPublished),
)
