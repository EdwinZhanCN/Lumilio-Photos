package app

import (
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

func TestLumenWiringNeedsTheSettingsService(t *testing.T) {
	err := wireLumen(&Gen{})
	if err == nil || !strings.Contains(err.Error(), "nothing provides *ops.Service") {
		t.Fatalf("wireLumen on a generation with no settings service = %v", err)
	}
}

// The wiring of lumen, run on a generation whose settings wiring has provided
// its service (the manifest's integration is off, so no SDK client is made):
// it provides the inference client to later wirings (amendment 454), registers
// the `lumen-discovery` loop, and registers the two operations of the
// capabilities tag through huma.
func TestLumenWiringProvidesLoopAndRoutes(t *testing.T) {
	clk := clock.NewFake(clock.System().Now())
	g := &Gen{Clock: clk, Group: run.NewGroup(clk)}
	if err := Provide[*settingsops.Service](g, &settingsops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireLumen(g); err != nil {
		t.Fatal(err)
	}
	c, err := Provided[lumenops.Client](g)
	if err != nil || c == nil {
		t.Fatalf("Provided[lumenops.Client] = %v, %v", c, err)
	}
	if !slices.ContainsFunc(g.loops, func(l loop) bool { return l.name == "lumen-discovery" && l.fn != nil }) {
		t.Errorf("loops = %v, want lumen-discovery", g.loops)
	}
	api := httpapi.NewSpecAPI()
	for _, r := range g.registrations {
		r.register(api)
	}
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	got := api.Operations()
	want := []string{"GET /api/v1/capabilities", "GET /api/v1/admin/lumen/runtime"}
	if !slices.Equal(got, want) {
		t.Errorf("routes = %v, want %v", got, want)
	}
}
