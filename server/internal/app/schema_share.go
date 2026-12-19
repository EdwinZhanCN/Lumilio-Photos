package app

import sharestore "lumilio.dev/server/internal/share/store"

// Registered by share-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(10, "share", sharestore.Schema)
}
