package app

import "testing"

// Amendment 437: search's schema is registered at its batch (DESIGN 3.1) with
// its tables.
func TestSearchCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "search", 10, "search_embeddings", "ocr_index_outbox", "asset_reindex_requests", "semantic_vector_index_state")
}
