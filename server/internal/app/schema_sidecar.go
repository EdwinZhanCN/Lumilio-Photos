package app

import sidecarstore "lumilio.dev/server/internal/sidecar/store"

// Registered by sidecar-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(10, "sidecar", sidecarstore.Schema)
}
