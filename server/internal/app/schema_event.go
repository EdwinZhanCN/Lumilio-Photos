package app

import eventstore "lumilio.dev/server/internal/event/store"

// Registered by event-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(10, "event", eventstore.Schema)
}
