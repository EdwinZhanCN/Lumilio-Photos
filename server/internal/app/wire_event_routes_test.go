package app

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	shareops "lumilio.dev/server/internal/share/ops"
)

// The event-svc wiring adds the fifteen operations and nothing else: no
// delivery, loop, startup step or fence.
func TestEventRoutesWiringAddsOnlyItsRoutes(t *testing.T) {
	g := trashGen(t, false, false)
	if err := Provide(g, &shareops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireEventRoutes(g); err != nil {
		t.Fatal(err)
	}
	if len(g.steps) != 0 || len(g.loops) != 0 || len(g.quiescers) != 0 {
		t.Errorf("steps %d, loops %d, quiescers %d", len(g.steps), len(g.loops), len(g.quiescers))
	}
	if len(g.registrations) != 1 {
		t.Fatalf("%d registrations", len(g.registrations))
	}
	api := httpapi.NewSpecAPI()
	g.registrations[0].register(api)
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	got := api.Operations()
	slices.Sort(got)
	want := []string{
		"DELETE /api/v1/events/{id}/members/{mediaItemId}",
		"GET /api/v1/events",
		"GET /api/v1/events/rebuild/status",
		"GET /api/v1/events/{id}",
		"GET /api/v1/events/{id}/assets",
		"GET /api/v1/events/{id}/relations",
		"GET /api/v1/events/{id}/route",
		"GET /api/v1/people/{id}/events",
		"GET /api/v1/people/{id}/relations",
		"PATCH /api/v1/events/rebuild/state",
		"PATCH /api/v1/events/{id}",
		"POST /api/v1/events/merge",
		"POST /api/v1/events/rebuild",
		"POST /api/v1/events/{id}/members",
		"POST /api/v1/events/{id}/share",
		"POST /api/v1/events/{id}/split",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v", got)
	}
}

// Without the share unit's service the wiring refuses: an Event share has no
// way to mint its token.
func TestEventRoutesWiringNeedsTheShareService(t *testing.T) {
	if err := wireEventRoutes(trashGen(t, false, false)); err == nil {
		t.Error("wired without the share service")
	}
}

func TestEventRoutesWiringIsAfterShare(t *testing.T) {
	batch := map[string]int{}
	for _, w := range sortedWirings() {
		batch[w.Unit] = w.Batch
	}
	if batch["event-svc"] != 28 || batch["share"] >= batch["event-svc"] {
		t.Errorf("event-svc at %d, share at %d", batch["event-svc"], batch["share"])
	}
}
