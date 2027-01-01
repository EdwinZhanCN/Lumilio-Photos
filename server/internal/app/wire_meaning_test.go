package app

import (
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	lumenops "lumilio.dev/server/internal/lumen/ops"
)

func TestMeaningSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "meaning", 31, "meaning_maps", "meaning_regions", "meaning_points", "meaning_arrivals")
}

// The map of meaning is kept by a loop in every generation, and served.
func TestMeaningWiringAddsItsParts(t *testing.T) {
	g := &Gen{Catalog: &catalog.Catalog{}, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))}
	if err := Provide[lumenops.Client](g, lumenops.Disabled{Clock: g.Clock}); err != nil {
		t.Fatal(err)
	}
	if err := wireMeaning(g); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(g.loops, func(l loop) bool { return l.name == "meaning-maps" }) || len(g.registrations) != 1 {
		t.Errorf("loops %v, %d registrations", g.loops, len(g.registrations))
	}
}
