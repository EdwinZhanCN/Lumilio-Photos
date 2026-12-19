package app

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/catalog"
	duplicateops "lumilio.dev/server/internal/duplicate/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/wait"
)

// Amendment 437: the schema of duplicate is registered at its batch with its
// tables, and the wiring is the unit's own.
func TestDuplicateSchemaRegisteredAtItsBatch(t *testing.T) {
	requireSchema(t, "duplicate", 23, "duplicate_groups", "duplicate_group_assets", "duplicate_group_edges")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "duplicate" {
			found = w.Batch == 23
		}
	}
	if !found {
		t.Error("duplicate is not wired at batch 23")
	}
}

type fakeDuplicateDeleter struct{}

func (fakeDuplicateDeleter) Delete(wait.Deadline, duplicateops.DeleteRequest) error { return nil }

// Amendment 473: the wiring provides the service, and its trash registration
// succeeds once and is refused the second time.
func TestDuplicateWiringProvidesTheServiceWithOneRegistration(t *testing.T) {
	g := &Gen{Catalog: &catalog.Catalog{}}
	if err := wireDuplicate(g); err != nil {
		t.Fatal(err)
	}
	svc, err := Provided[*duplicateops.Service](g)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RegisterDeleter(fakeDuplicateDeleter{}); err != nil {
		t.Fatalf("first registration: %v", err)
	}
	if err := svc.RegisterDeleter(fakeDuplicateDeleter{}); !errors.Is(err, duplicateops.ErrDeleter) {
		t.Fatalf("second registration: %v", err)
	}
}

// Amendment 483: the wiring registers the six operations through huma, and
// adds no loop, step or source.
func TestDuplicateWiringRegistersTheSixOperations(t *testing.T) {
	g := &Gen{Catalog: &catalog.Catalog{}}
	if err := wireDuplicate(g); err != nil {
		t.Fatal(err)
	}
	api := httpapi.NewSpecAPI()
	for _, r := range g.registrations {
		r.register(api)
	}
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	got := api.Operations()
	slices.Sort(got)
	want := []string{
		"GET /api/v1/duplicates/groups", "GET /api/v1/duplicates/groups/{id}", "GET /api/v1/duplicates/summary",
		"POST /api/v1/duplicates/detect", "POST /api/v1/duplicates/groups/{id}/dismiss", "POST /api/v1/duplicates/groups/{id}/merge",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 || len(g.sources) != 0 {
		t.Errorf("the unit adds no loop, step or source: %v %v %v", g.loops, g.steps, g.sources)
	}
}
