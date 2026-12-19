package app

import trashstore "lumilio.dev/server/internal/trash/store"

// Registered by trash-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store. Its batch is 12 (the
// manifest), after the schemas of asset-core, event-core and pipeline-core.
func init() {
	RegisterSchema(12, "trash", trashstore.Schema)
}
