package app

import "testing"

// Amendment 437: event's schema is registered at its batch (DESIGN 3.1) with
// its tables.
func TestEventCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "event", 10, "events", "event_rebuild_runs")
}
