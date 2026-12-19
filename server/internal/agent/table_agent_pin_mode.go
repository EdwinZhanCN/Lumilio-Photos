package agent

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine agent-pin-mode (DESIGN 5.3): the cells of
// migration/design/machines/agent-pin-mode.md, checked cell by cell by tabletest.Conform.

// PinState is a state of agent-pin-mode; its text is the row label of the machine file.
type PinState string

// PinEvent is an event of agent-pin-mode; its text is the column of the machine file.
type PinEvent string

// States of agent-pin-mode.
const (
	PinAbsent PinState = "absent"
	PinFrozen PinState = "frozen"
	PinLive   PinState = "live"
)

// Events of agent-pin-mode.
const (
	PinOnCLCreateLiveReplayable    PinEvent = "CL create-live-replayable"
	PinOnCNCreateLiveNonreplayable PinEvent = "CN create-live-nonreplayable"
	PinOnCFCreateFrozen            PinEvent = "CF create-frozen"
	PinOnHOHydrateOk               PinEvent = "HO hydrate-ok"
	PinOnHFHydrateFail             PinEvent = "HF hydrate-fail"
	PinOnUPUpdate                  PinEvent = "UP update"
	PinOnDLDelete                  PinEvent = "DL delete"
	PinOnPGPurge                   PinEvent = "PG purge"
	PinOnUUserDelete               PinEvent = "U user-delete"
	PinOnRSRestart                 PinEvent = "RS restart"
)

var pinTableStates = []PinState{PinAbsent, PinFrozen, PinLive}
var pinTableEvents = []PinEvent{PinOnCLCreateLiveReplayable, PinOnCNCreateLiveNonreplayable, PinOnCFCreateFrozen, PinOnHOHydrateOk, PinOnHFHydrateFail, PinOnUPUpdate, PinOnDLDelete, PinOnPGPurge, PinOnUUserDelete, PinOnRSRestart}

// PinTable is migration/design/machines/agent-pin-mode.md.
var PinTable = table.New("agent-pin-mode", pinTableStates, pinTableEvents,
	// absent
	table.Go(PinAbsent, PinOnCLCreateLiveReplayable, PinLive),
	table.Go(PinAbsent, PinOnCNCreateLiveNonreplayable, PinFrozen),
	table.Go(PinAbsent, PinOnCFCreateFrozen, PinFrozen),
	table.Refuse[PinState, PinEvent](PinAbsent, PinOnHOHydrateOk, "`GetAgentPin` no row -> `ErrNotFound` -> 404"),
	table.Refuse[PinState, PinEvent](PinAbsent, PinOnHFHydrateFail, "refused"),
	table.Go(PinAbsent, PinOnUPUpdate, PinAbsent),
	table.Go(PinAbsent, PinOnDLDelete, PinAbsent),
	table.Go(PinAbsent, PinOnPGPurge, PinAbsent),
	table.Go(PinAbsent, PinOnUUserDelete, PinAbsent),
	table.Go(PinAbsent, PinOnRSRestart, PinAbsent),
	// frozen
	table.Refuse[PinState, PinEvent](PinFrozen, PinOnCLCreateLiveReplayable, "each create inserts a fresh `pin_id = uuid.New()`"),
	table.Refuse[PinState, PinEvent](PinFrozen, PinOnCNCreateLiveNonreplayable, "refused"),
	table.Refuse[PinState, PinEvent](PinFrozen, PinOnCFCreateFrozen, "refused"),
	table.Go(PinFrozen, PinOnHOHydrateOk, PinFrozen),
	table.Go(PinFrozen, PinOnHFHydrateFail, PinFrozen),
	table.Go(PinFrozen, PinOnUPUpdate, PinFrozen),
	table.Go(PinFrozen, PinOnDLDelete, PinAbsent),
	table.Go(PinFrozen, PinOnPGPurge, PinAbsent),
	table.Go(PinFrozen, PinOnUUserDelete, PinAbsent),
	table.Go(PinFrozen, PinOnRSRestart, PinFrozen),
	// live
	table.Refuse[PinState, PinEvent](PinLive, PinOnCLCreateLiveReplayable, "refused"),
	table.Refuse[PinState, PinEvent](PinLive, PinOnCNCreateLiveNonreplayable, "refused"),
	table.Refuse[PinState, PinEvent](PinLive, PinOnCFCreateFrozen, "refused"),
	table.Go(PinLive, PinOnHOHydrateOk, PinLive),
	table.Go(PinLive, PinOnHFHydrateFail, PinLive),
	table.Go(PinLive, PinOnUPUpdate, PinLive),
	table.Go(PinLive, PinOnDLDelete, PinAbsent),
	table.Go(PinLive, PinOnPGPurge, PinAbsent),
	table.Go(PinLive, PinOnUUserDelete, PinAbsent),
	table.Go(PinLive, PinOnRSRestart, PinLive),
)
