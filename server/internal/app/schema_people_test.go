package app

import "testing"

// Amendment 437: the schema of people is registered at its batch (DESIGN 3.1)
// with its tables.
func TestPeopleCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "people", 10, "face_results", "face_items", "face_clusters", "face_cluster_members", "people_rebuild_fence")
}
