package app

import uploadstore "lumilio.dev/server/internal/upload/store"

// Registered by upload-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store. Its batch is 12 (the
// manifest), after the schemas of storage-core, asset-core and pipeline-core.
func init() {
	RegisterSchema(12, "upload", uploadstore.Schema)
}
