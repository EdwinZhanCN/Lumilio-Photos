package app

import "testing"

// Amendment 437: sidecar's schema is registered at its batch (DESIGN 3.1) with
// its tables.
func TestSidecarCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "sidecar", 10, "asset_sidecar_outbox", "asset_sidecar_entries", "asset_sidecar_removals", "studio_edits")
}
