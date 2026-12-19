package app

import "testing"

// Amendment 437: upload's schema is registered at its batch (DESIGN 3.1) with
// its one table.
func TestUploadCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "upload", 12, "repository_staging_commits")
}
