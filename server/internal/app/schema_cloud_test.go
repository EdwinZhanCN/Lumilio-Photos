package app

import "testing"

// Amendment 437: cloud's schema is registered at its batch (DESIGN 3.1) with
// its tables.
func TestCloudCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "cloud", 10, "cloud_credentials", "repository_cloud_bindings")
}
