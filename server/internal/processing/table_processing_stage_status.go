package processing

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine processing-stage-status (DESIGN 5.3): the
// cells of migration/design/machines/processing-stage-status.md, checked cell
// by cell by tabletest.Conform. The machine is derived: Derive is its rule and
// the table says what each event does to the status of a stage.

// StatusEvent is an event of processing-stage-status; its text is the column of the machine file.
type StatusEvent string

// Events of processing-stage-status.
const (
	EventFailureRecorded StatusEvent = "E1 failure_recorded"
	EventFailuresCleared StatusEvent = "E2 failures_cleared"
	EventDeliveryRunning StatusEvent = "E3 delivery_running"
	EventDeliveryStops   StatusEvent = "E4 delivery_stops"
	EventCooldownStarts  StatusEvent = "E5 cooldown_starts"
	EventCooldownEnds    StatusEvent = "E6 cooldown_ends"
	EventWorkRequested   StatusEvent = "E7 work_requested"
	EventWorkDrained     StatusEvent = "E8 work_drained"
)

var statusTableStates = []Status{StatusAttention, StatusWorking, StatusRetrying, StatusWaiting, StatusIdle}
var statusTableEvents = []StatusEvent{EventFailureRecorded, EventFailuresCleared, EventDeliveryRunning, EventDeliveryStops, EventCooldownStarts, EventCooldownEnds, EventWorkRequested, EventWorkDrained}

// StatusTable is migration/design/machines/processing-stage-status.md.
var StatusTable = table.New("processing-stage-status", statusTableStates, statusTableEvents,
	// attention
	table.Go(StatusAttention, EventFailureRecorded, StatusAttention),
	table.Go(StatusAttention, EventFailuresCleared, StatusAttention, StatusWorking, StatusRetrying, StatusWaiting, StatusIdle),
	table.Go(StatusAttention, EventDeliveryRunning, StatusAttention),
	table.Go(StatusAttention, EventDeliveryStops, StatusAttention),
	table.Go(StatusAttention, EventCooldownStarts, StatusAttention),
	table.Go(StatusAttention, EventCooldownEnds, StatusAttention),
	table.Go(StatusAttention, EventWorkRequested, StatusAttention),
	table.Go(StatusAttention, EventWorkDrained, StatusAttention),
	// working
	table.Go(StatusWorking, EventFailureRecorded, StatusAttention),
	table.Go(StatusWorking, EventFailuresCleared, StatusWorking),
	table.Go(StatusWorking, EventDeliveryRunning, StatusWorking),
	table.Go(StatusWorking, EventDeliveryStops, StatusWorking, StatusRetrying, StatusWaiting, StatusIdle),
	table.Go(StatusWorking, EventCooldownStarts, StatusWorking, StatusRetrying),
	table.Go(StatusWorking, EventCooldownEnds, StatusWorking),
	table.Go(StatusWorking, EventWorkRequested, StatusWorking),
	table.Go(StatusWorking, EventWorkDrained, StatusWorking),
	// retrying
	table.Go(StatusRetrying, EventFailureRecorded, StatusAttention),
	table.Go(StatusRetrying, EventFailuresCleared, StatusRetrying),
	table.Go(StatusRetrying, EventDeliveryRunning, StatusWorking),
	table.Go(StatusRetrying, EventDeliveryStops, StatusRetrying),
	table.Go(StatusRetrying, EventCooldownStarts, StatusRetrying),
	table.Go(StatusRetrying, EventCooldownEnds, StatusRetrying, StatusWaiting, StatusIdle, StatusWorking),
	table.Go(StatusRetrying, EventWorkRequested, StatusRetrying),
	table.Go(StatusRetrying, EventWorkDrained, StatusIdle, StatusRetrying),
	// waiting
	table.Go(StatusWaiting, EventFailureRecorded, StatusAttention),
	table.Go(StatusWaiting, EventFailuresCleared, StatusWaiting),
	table.Go(StatusWaiting, EventDeliveryRunning, StatusWorking),
	table.Go(StatusWaiting, EventDeliveryStops, StatusWaiting),
	table.Go(StatusWaiting, EventCooldownStarts, StatusRetrying),
	table.Go(StatusWaiting, EventCooldownEnds, StatusWaiting),
	table.Go(StatusWaiting, EventWorkRequested, StatusWaiting),
	table.Go(StatusWaiting, EventWorkDrained, StatusIdle),
	// idle
	table.Go(StatusIdle, EventFailureRecorded, StatusAttention),
	table.Go(StatusIdle, EventFailuresCleared, StatusIdle),
	table.Go(StatusIdle, EventDeliveryRunning, StatusWorking),
	table.Go(StatusIdle, EventDeliveryStops, StatusIdle),
	table.Go(StatusIdle, EventCooldownStarts, StatusRetrying),
	table.Go(StatusIdle, EventCooldownEnds, StatusIdle),
	table.Go(StatusIdle, EventWorkRequested, StatusWaiting),
	table.Go(StatusIdle, EventWorkDrained, StatusIdle),
)
