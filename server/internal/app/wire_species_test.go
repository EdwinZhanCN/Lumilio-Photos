package app

import "testing"

// Amendment 437: the schema of species is registered at its batch with its
// table and its index, and the wiring is the unit's own.
func TestSpeciesSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "species", 18, "species_predictions", "species_search_fts")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "species" {
			found = w.Batch == 18
		}
	}
	if !found {
		t.Error("species is not wired at batch 18")
	}
}
