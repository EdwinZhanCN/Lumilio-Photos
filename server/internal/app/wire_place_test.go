package app

import (
	"testing"

	"lumilio.dev/server/internal/work/states"
)

// Amendment 437: the schema of place is registered at its batch (DESIGN 3.1)
// with its tables, and the wiring is the unit's own.
func TestPlaceSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "place", 10, "location_clusters", "location_cluster_assets", "location_projection_state",
		"location_projection_receipt_scopes", "location_resolution_pipeline_state", "reverse_geocode_cache", "place_geocoding")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "place" {
			found = w.Batch == 10
		}
	}
	if !found {
		t.Error("place is not wired at batch 10")
	}
}

// The two routes place registers are routes of the closed thirteen.
func TestPlaceRoutesAreKnown(t *testing.T) {
	for _, group := range []string{"location", "location_resolution"} {
		if !states.KnownRoute("rebuild_projection_batch", group) {
			t.Errorf("(rebuild_projection_batch, %s) is not a route", group)
		}
	}
}
