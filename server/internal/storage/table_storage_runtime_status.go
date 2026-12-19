package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine storage-runtime-status (DESIGN 5.3): the cells of
// migration/design/machines/storage-runtime-status.md, checked cell by cell by tabletest.Conform.

// RuntimeState is a state of storage-runtime-status; its text is the row label of the machine file.
type RuntimeState string

// RuntimeEvent is an event of storage-runtime-status; its text is the column of the machine file.
type RuntimeEvent string

// States of storage-runtime-status.
const (
	RuntimeDegraded RuntimeState = "degraded"
	RuntimeActive   RuntimeState = "active"
)

// Events of storage-runtime-status.
const (
	RuntimeOnDefaultLocationRegistered RuntimeEvent = "default-location-registered"
	RuntimeOnPrimaryCreated            RuntimeEvent = "primary-created"
	RuntimeOnPrimaryRowLost            RuntimeEvent = "primary-row-lost"
	RuntimeOnDefaultLocationRowLost    RuntimeEvent = "default-location-row-lost"
	RuntimeOnQueryError                RuntimeEvent = "query-error"
)

var runtimeTableStates = []RuntimeState{RuntimeDegraded, RuntimeActive}
var runtimeTableEvents = []RuntimeEvent{RuntimeOnDefaultLocationRegistered, RuntimeOnPrimaryCreated, RuntimeOnPrimaryRowLost, RuntimeOnDefaultLocationRowLost, RuntimeOnQueryError}

// RuntimeTable is migration/design/machines/storage-runtime-status.md.
var RuntimeTable = table.New("storage-runtime-status", runtimeTableStates, runtimeTableEvents,
	// degraded
	table.Go(RuntimeDegraded, RuntimeOnDefaultLocationRegistered, RuntimeDegraded),
	table.Go(RuntimeDegraded, RuntimeOnPrimaryCreated, RuntimeActive),
	table.Go(RuntimeDegraded, RuntimeOnPrimaryRowLost, RuntimeDegraded),
	table.Go(RuntimeDegraded, RuntimeOnDefaultLocationRowLost, RuntimeDegraded),
	table.Refuse[RuntimeState, RuntimeEvent](RuntimeDegraded, RuntimeOnQueryError, "error returned, no status"),
	// active
	table.Refuse[RuntimeState, RuntimeEvent](RuntimeActive, RuntimeOnDefaultLocationRegistered, "not-applicable"),
	table.Refuse[RuntimeState, RuntimeEvent](RuntimeActive, RuntimeOnPrimaryCreated, "not-applicable"),
	table.Go(RuntimeActive, RuntimeOnPrimaryRowLost, RuntimeDegraded),
	table.Go(RuntimeActive, RuntimeOnDefaultLocationRowLost, RuntimeDegraded),
	table.Refuse[RuntimeState, RuntimeEvent](RuntimeActive, RuntimeOnQueryError, "error returned, no status"),
)
