package app

import "testing"

// Amendment 437: trash's schema is registered at its batch (DESIGN 3.1) with
// its two tables.
func TestTrashCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "trash", 12, "trash_operations", "trash_retention")
}
