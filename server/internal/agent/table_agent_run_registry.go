package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-run-registry (DESIGN 5.3): the cells of
// migration/design/machines/agent-run-registry.md, checked cell by cell by tabletest.Conform.

// RegistryState is a state of agent-run-registry; its text is the row label of the machine file.
type RegistryState string

// RegistryEvent is an event of agent-run-registry; its text is the column of the machine file.
type RegistryEvent string

// States of agent-run-registry.
const (
	RegistryAbsent        RegistryState = "absent"
	RegistryRegistered    RegistryState = "registered"
	RegistryCancelFlagged RegistryState = "cancel_flagged"
)

// Events of agent-run-registry.
const (
	RegistryOnGRegister      RegistryEvent = "G register"
	RegistryOnQRequestCancel RegistryEvent = "Q request-cancel"
	RegistryOnPPollCancelled RegistryEvent = "P poll-cancelled"
	RegistryOnDDelete        RegistryEvent = "D delete"
	RegistryOnHRestart       RegistryEvent = "H restart"
)

var registryTableStates = []RegistryState{RegistryAbsent, RegistryRegistered, RegistryCancelFlagged}
var registryTableEvents = []RegistryEvent{RegistryOnGRegister, RegistryOnQRequestCancel, RegistryOnPPollCancelled, RegistryOnDDelete, RegistryOnHRestart}

// RegistryTable is migration/design/machines/agent-run-registry.md.
var RegistryTable = table.New("agent-run-registry", registryTableStates, registryTableEvents,
	// absent
	table.Go(RegistryAbsent, RegistryOnGRegister, RegistryRegistered),
	table.Refuse[RegistryState, RegistryEvent](RegistryAbsent, RegistryOnQRequestCancel, "no entry; returns `nil, false`, `CancelRun` finishes the run itself"),
	table.Go(RegistryAbsent, RegistryOnPPollCancelled, RegistryAbsent),
	table.Go(RegistryAbsent, RegistryOnDDelete, RegistryAbsent),
	table.Go(RegistryAbsent, RegistryOnHRestart, RegistryAbsent),
	// registered
	table.Go(RegistryRegistered, RegistryOnGRegister, RegistryRegistered),
	table.Go(RegistryRegistered, RegistryOnQRequestCancel, RegistryCancelFlagged),
	table.Go(RegistryRegistered, RegistryOnPPollCancelled, RegistryRegistered),
	table.Go(RegistryRegistered, RegistryOnDDelete, RegistryAbsent),
	table.Go(RegistryRegistered, RegistryOnHRestart, RegistryAbsent),
	// cancel_flagged
	table.Go(RegistryCancelFlagged, RegistryOnGRegister, RegistryRegistered),
	table.Go(RegistryCancelFlagged, RegistryOnQRequestCancel, RegistryCancelFlagged),
	table.Go(RegistryCancelFlagged, RegistryOnPPollCancelled, RegistryCancelFlagged),
	table.Go(RegistryCancelFlagged, RegistryOnDDelete, RegistryAbsent),
	table.Go(RegistryCancelFlagged, RegistryOnHRestart, RegistryAbsent),
)
