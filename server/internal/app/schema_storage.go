package app

import storagestore "lumilio.dev/server/internal/storage/store"

// Registered by asset-core, the first unit after app-core whose schema
// references this store (amendment 437, DESIGN 4.2); app-core imports no
// unit's store.
func init() {
	RegisterSchema(6, "storage", storagestore.Schema)
}
