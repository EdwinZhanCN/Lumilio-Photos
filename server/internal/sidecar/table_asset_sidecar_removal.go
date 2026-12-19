package sidecar

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine asset-sidecar-removal (DESIGN 5.3): the cells of
// migration/design/machines/asset-sidecar-removal.md, checked cell by cell by tabletest.Conform.

// RemovalState is a state of asset-sidecar-removal; its text is the row label of the machine file.
type RemovalState string

// RemovalEvent is an event of asset-sidecar-removal; its text is the column of the machine file.
type RemovalEvent string

// States of asset-sidecar-removal.
const (
	RemovalAbsent   RemovalState = "(none)"
	RemovalQueued   RemovalState = "queued"
	RemovalDeferred RemovalState = "deferred"
	RemovalParked   RemovalState = "parked"
)

// Events of asset-sidecar-removal.
const (
	RemovalE1EntryDeleted                RemovalEvent = "E1 entry_deleted"
	RemovalE2EntryReboundToUnqueuedAsset RemovalEvent = "E2 entry_rebound_to_unqueued_asset"
	RemovalE3DrainRemovedOrOwned         RemovalEvent = "E3 drain_removed_or_owned"
	RemovalE4DrainDefer                  RemovalEvent = "E4 drain_defer"
	RemovalE5RetryElapsed                RemovalEvent = "E5 retry_elapsed"
	RemovalE6RepositoryInactiveOrActive  RemovalEvent = "E6 repository_inactive_or_active"
	RemovalE7RepositoryRemoved           RemovalEvent = "E7 repository_removed"
	RemovalE8Restart                     RemovalEvent = "E8 restart"
)

var removalStates = []RemovalState{RemovalAbsent, RemovalQueued, RemovalDeferred, RemovalParked}
var removalEvents = []RemovalEvent{RemovalE1EntryDeleted, RemovalE2EntryReboundToUnqueuedAsset, RemovalE3DrainRemovedOrOwned, RemovalE4DrainDefer, RemovalE5RetryElapsed, RemovalE6RepositoryInactiveOrActive, RemovalE7RepositoryRemoved, RemovalE8Restart}

// RemovalTable is migration/design/machines/asset-sidecar-removal.md.
var RemovalTable = table.New("asset-sidecar-removal", removalStates, removalEvents,
	// (none)
	table.Go(RemovalAbsent, RemovalE1EntryDeleted, RemovalQueued, RemovalParked),
	table.Go(RemovalAbsent, RemovalE2EntryReboundToUnqueuedAsset, RemovalQueued, RemovalParked),
	table.Refuse[RemovalState, RemovalEvent](RemovalAbsent, RemovalE3DrainRemovedOrOwned, "DELETE matches no row"),
	table.Refuse[RemovalState, RemovalEvent](RemovalAbsent, RemovalE4DrainDefer, "UPDATE matches no row"),
	// queued
	table.Go(RemovalQueued, RemovalE1EntryDeleted, RemovalQueued),
	table.Go(RemovalQueued, RemovalE2EntryReboundToUnqueuedAsset, RemovalQueued),
	table.Go(RemovalQueued, RemovalE3DrainRemovedOrOwned, RemovalAbsent, RemovalQueued),
	table.Go(RemovalQueued, RemovalE4DrainDefer, RemovalDeferred, RemovalQueued),
	// deferred
	table.Go(RemovalDeferred, RemovalE1EntryDeleted, RemovalQueued),
	table.Go(RemovalDeferred, RemovalE2EntryReboundToUnqueuedAsset, RemovalQueued),
	table.Go(RemovalDeferred, RemovalE3DrainRemovedOrOwned, RemovalAbsent),
	table.Go(RemovalDeferred, RemovalE4DrainDefer, RemovalDeferred),
	// parked
	table.Go(RemovalParked, RemovalE1EntryDeleted, RemovalParked),
	table.Go(RemovalParked, RemovalE2EntryReboundToUnqueuedAsset, RemovalParked),
	table.Go(RemovalParked, RemovalE3DrainRemovedOrOwned, RemovalAbsent, RemovalParked),
	table.Go(RemovalParked, RemovalE4DrainDefer, RemovalParked),
	// (none)
	table.Go(RemovalAbsent, RemovalE5RetryElapsed, RemovalAbsent),
	table.Refuse[RemovalState, RemovalEvent](RemovalAbsent, RemovalE6RepositoryInactiveOrActive, "not-applicable"),
	table.Go(RemovalAbsent, RemovalE7RepositoryRemoved, RemovalAbsent),
	table.Go(RemovalAbsent, RemovalE8Restart, RemovalAbsent),
	// queued
	table.Go(RemovalQueued, RemovalE5RetryElapsed, RemovalQueued),
	table.Go(RemovalQueued, RemovalE6RepositoryInactiveOrActive, RemovalParked),
	table.Go(RemovalQueued, RemovalE7RepositoryRemoved, RemovalAbsent),
	table.Go(RemovalQueued, RemovalE8Restart, RemovalQueued),
	// deferred
	table.Go(RemovalDeferred, RemovalE5RetryElapsed, RemovalQueued),
	table.Go(RemovalDeferred, RemovalE6RepositoryInactiveOrActive, RemovalParked),
	table.Go(RemovalDeferred, RemovalE7RepositoryRemoved, RemovalAbsent),
	table.Go(RemovalDeferred, RemovalE8Restart, RemovalDeferred),
	// parked
	table.Go(RemovalParked, RemovalE5RetryElapsed, RemovalParked),
	table.Go(RemovalParked, RemovalE6RepositoryInactiveOrActive, RemovalQueued, RemovalDeferred, RemovalParked),
	table.Go(RemovalParked, RemovalE7RepositoryRemoved, RemovalAbsent),
	table.Go(RemovalParked, RemovalE8Restart, RemovalParked),
)
