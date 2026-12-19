package app

import musicstore "lumilio.dev/server/internal/music/store"

// Registered by music-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(10, "music", musicstore.Schema)
}
