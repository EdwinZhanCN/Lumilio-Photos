package app

import "testing"

// Amendment 437: pipeline's schema is registered at its batch (DESIGN 3.1, batch
// 11 since amendment 444) with its tables.
func TestPipelineCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "pipeline", 11, "asset_pipeline_state", "asset_pipeline_failures", "asset_pipeline_receipt_stages", "thumbnails")
}
