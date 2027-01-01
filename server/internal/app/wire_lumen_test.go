package app

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/logging"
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

// A host that does the mDNS gets a route to report what it finds and the SDK
// gets a source in its place, which closes with the generation. Nothing of it
// exists while the server does its own mDNS, or none.
func TestLumenWiringTakesAHostsNodes(t *testing.T) {
	wire := func(external bool, lumen config.LumenConfig) (*Gen, error) {
		clk := clock.System()
		g := &Gen{Clock: clk, Group: run.NewGroup(clk), Logs: &logging.Runtime{}, hostToken: "token", externalMDNS: external}
		lumen.DiscoveryEnabled, lumen.DeploymentID = true, "home"
		lumen.ConnectTimeout, lumen.ScanInterval, lumen.ResolveTimeout = time.Minute, time.Minute, time.Second
		lumen.DiscoveryServiceType, lumen.DiscoveryDomain = "_homenative._tcp", "local"
		g.Config.Lumen = lumen
		if err := Provide[*settingsops.Service](g, &settingsops.Service{}); err != nil {
			t.Fatal(err)
		}
		return g, wireLumen(g)
	}
	for name, c := range map[string]struct {
		external bool
		lumen    config.LumenConfig
	}{
		"the server's own": {false, config.LumenConfig{DiscoveryMDNSEnabled: true}},
		"none":             {true, config.LumenConfig{DiscoveryStaticNodes: []string{"127.0.0.1:1"}}},
	} {
		if g, err := wire(c.external, c.lumen); err != nil || len(g.hostRoutes) != 0 || len(g.closers) != 0 {
			t.Errorf("%s: %v, routes %v, closers %v", name, err, g.hostRoutes, g.closers)
		}
	}

	// A hub in the manifest gives way to the host.
	g, err := wire(true, config.LumenConfig{DiscoveryMDNSEnabled: true, DiscoveryHubURL: "http://hub.invalid"})
	if err != nil || len(g.hostRoutes) != 1 || g.hostRoutes[0].Path != "/lumi/nodes" || len(g.closers) != 1 {
		t.Fatalf("%v, routes %v, closers %v", err, g.hostRoutes, g.closers)
	}
	// What the host reports arrives at the SDK, through the real listener.
	r := httptest.NewRequest(http.MethodPut, "/internal/v1/lumi/nodes", strings.NewReader(`{"nodes":[{"name":"attic","address":"127.0.0.1:1"}]}`))
	if _, err := g.hostRoutes[0].Handle(&httpapi.Call{R: r}); err != nil {
		t.Fatal(err)
	}
	d, err := Provided[lumenops.Client](g)
	if err != nil {
		t.Fatal(err)
	}
	g.Group.Go("lumen-discovery", g.loops[0].fn)
	for end := wait.Quiesce.Start(g.Clock); len(d.Snapshot().Nodes) == 0; runtime.Gosched() {
		if end.Err() != nil {
			t.Fatal("the node never reached the SDK")
		}
	}
	if n := d.Snapshot().Nodes[0]; n.Address != "127.0.0.1:1" || !slices.Equal(n.Sources, []string{"mdns"}) {
		t.Fatalf("node = %+v", n)
	}
	g.Group.Stop()
	if err := g.closers[0].fn(wait.Quiesce.Start(g.Clock)); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Group.Wait(wait.Quiesce.Start(g.Clock)); err != nil {
		t.Fatalf("the listener outlived the generation: %v", err)
	}
}
