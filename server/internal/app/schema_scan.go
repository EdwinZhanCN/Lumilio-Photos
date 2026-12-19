package app

import scanstore "lumilio.dev/server/internal/scan/store"

// Registered by scan-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store. Its batch is 13 (the
// manifest), after the schemas of storage-core, asset-core, sidecar-core,
// upload-core and pipeline-core, whose tables it references or follows.
func init() {
	RegisterSchema(13, "scan", scanstore.Schema)
}
