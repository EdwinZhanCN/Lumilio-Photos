package app

import peoplestore "lumilio.dev/server/internal/people/store"

// Registered by people-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(10, "people", peoplestore.Schema)
}
