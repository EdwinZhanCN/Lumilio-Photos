package app

import "testing"

// The schema of settings is registered at its batch with its table, and the
// wiring is the unit's own (DESIGN 4.2).
func TestSettingsSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "settings", 17, "settings")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "settings" {
			found = w.Batch == 17
		}
	}
	if !found {
		t.Error("settings is not wired at batch 17")
	}
}
