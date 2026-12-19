package lumen

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine lumen-discovery-backend (DESIGN 5.3): the cells of
// migration/design/machines/lumen-discovery-backend.md, checked cell by cell by tabletest.Conform.
// The table is the conformance-checked record of the pinned SDK's behaviour (the SDK owns
// the per-source states); production code never steps it (DESIGN 5.4, amendment 460).
// The two creates, E1 and E11, are stepped from the (none) row (amendment 512); a row's
// state and a cell's outcomes are the derived state of the file's Derivation (amendment
// 513, Source.State), so E3, E5 and E9 from degraded name every state it can give.

// Event is an event of lumen-discovery-backend; its text is the column of the machine file.
type Event string

// Events of lumen-discovery-backend.
const (
	EvSourceCreated      Event = "E1 source_created"
	EvScanStarted        Event = "E2 scan_started"
	EvScanSucceeded      Event = "E3 scan_succeeded"
	EvScanFailed         Event = "E4 scan_failed"
	EvBrokerSuccess      Event = "E5 broker_success"
	EvBrokerFailure      Event = "E6 broker_failure"
	EvStaticResolved     Event = "E7 static_resolved"
	EvSupervisorStarting Event = "E8 supervisor_starting"
	EvSupervisorActive   Event = "E9 supervisor_active"
	EvSupervisorFailure  Event = "E10 supervisor_failure"
	EvMLDisabled         Event = "E11 ml_disabled"
)

var discoveryStates = []State{StateNone, StateDisabled, StateStarting, StateHealthy, StateDegraded}
var discoveryEvents = []Event{EvSourceCreated, EvScanStarted, EvScanSucceeded, EvScanFailed, EvBrokerSuccess, EvBrokerFailure, EvStaticResolved, EvSupervisorStarting, EvSupervisorActive, EvSupervisorFailure, EvMLDisabled}

// DiscoveryTable is migration/design/machines/lumen-discovery-backend.md.
var DiscoveryTable = table.New("lumen-discovery-backend", discoveryStates, discoveryEvents,
	// (none)
	table.Go(StateNone, EvSourceCreated, StateStarting),
	table.Refuse[State, Event](StateNone, EvScanStarted, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvScanSucceeded, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvScanFailed, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvBrokerSuccess, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvBrokerFailure, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvStaticResolved, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvSupervisorStarting, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvSupervisorActive, "not-applicable"),
	table.Refuse[State, Event](StateNone, EvSupervisorFailure, "not-applicable"),
	table.Go(StateNone, EvMLDisabled, StateDisabled),
	// disabled
	table.Refuse[State, Event](StateDisabled, EvSourceCreated, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvScanStarted, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvScanSucceeded, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvScanFailed, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvBrokerSuccess, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvBrokerFailure, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvStaticResolved, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvSupervisorStarting, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvSupervisorActive, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvSupervisorFailure, "not-applicable"),
	table.Refuse[State, Event](StateDisabled, EvMLDisabled, "not-applicable"),
	// starting
	table.Refuse[State, Event](StateStarting, EvSourceCreated, "not-applicable"),
	table.Go(StateStarting, EvScanStarted, StateStarting),
	table.Go(StateStarting, EvScanSucceeded, StateHealthy),
	table.Go(StateStarting, EvScanFailed, StateDegraded),
	table.Go(StateStarting, EvBrokerSuccess, StateHealthy),
	table.Go(StateStarting, EvBrokerFailure, StateDegraded),
	table.Go(StateStarting, EvStaticResolved, StateHealthy),
	table.Go(StateStarting, EvSupervisorStarting, StateStarting),
	table.Go(StateStarting, EvSupervisorActive, StateStarting),
	table.Go(StateStarting, EvSupervisorFailure, StateDegraded),
	table.Refuse[State, Event](StateStarting, EvMLDisabled, "not-applicable"),
	// healthy
	table.Refuse[State, Event](StateHealthy, EvSourceCreated, "not-applicable"),
	table.Go(StateHealthy, EvScanStarted, StateHealthy),
	table.Go(StateHealthy, EvScanSucceeded, StateHealthy),
	table.Go(StateHealthy, EvScanFailed, StateDegraded),
	table.Go(StateHealthy, EvBrokerSuccess, StateHealthy),
	table.Go(StateHealthy, EvBrokerFailure, StateDegraded),
	table.Go(StateHealthy, EvStaticResolved, StateHealthy),
	table.Go(StateHealthy, EvSupervisorStarting, StateHealthy),
	table.Go(StateHealthy, EvSupervisorActive, StateHealthy),
	table.Go(StateHealthy, EvSupervisorFailure, StateDegraded),
	table.Refuse[State, Event](StateHealthy, EvMLDisabled, "not-applicable"),
	// degraded
	table.Refuse[State, Event](StateDegraded, EvSourceCreated, "not-applicable"),
	table.Go(StateDegraded, EvScanStarted, StateDegraded),
	table.Go(StateDegraded, EvScanSucceeded, StateHealthy, StateDegraded),
	table.Go(StateDegraded, EvScanFailed, StateDegraded),
	table.Go(StateDegraded, EvBrokerSuccess, StateHealthy, StateDegraded),
	table.Go(StateDegraded, EvBrokerFailure, StateDegraded),
	table.Go(StateDegraded, EvStaticResolved, StateDegraded),
	table.Go(StateDegraded, EvSupervisorStarting, StateDegraded),
	table.Go(StateDegraded, EvSupervisorActive, StateStarting, StateHealthy, StateDegraded),
	table.Go(StateDegraded, EvSupervisorFailure, StateDegraded),
	table.Refuse[State, Event](StateDegraded, EvMLDisabled, "not-applicable"),
)
