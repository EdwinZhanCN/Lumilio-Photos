package app

import cloudstore "lumilio.dev/server/internal/cloud/store"

// Registered by cloud-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(10, "cloud", cloudstore.Schema)
}
