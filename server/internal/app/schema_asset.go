package app

import assetstore "lumilio.dev/server/internal/asset/store"

// Registered by asset-core, the unit that owns this store (amendment 437,
// DESIGN 4.2); app-core imports no unit's store.
func init() {
	RegisterSchema(9, "asset", assetstore.Schema)
}
