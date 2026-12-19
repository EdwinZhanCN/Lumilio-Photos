package app

import "testing"

// Amendment 437: scan's schema is registered at its batch (DESIGN 3.1) with
// its table.
func TestScanCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "scan", 13, "repository_scans")
}
