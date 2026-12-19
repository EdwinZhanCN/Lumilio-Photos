package app

import "testing"

// Amendment 437: share's schema is registered at its batch (DESIGN 3.1) with
// its table.
func TestShareCoreSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "share", 10, "share_links")
}
