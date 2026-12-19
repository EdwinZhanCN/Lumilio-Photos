package app

import searchstore "lumilio.dev/server/internal/search/store"

// Registered by search-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(10, "search", searchstore.Schema)
}
