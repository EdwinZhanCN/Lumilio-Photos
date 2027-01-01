package app

import (
	"io/fs"
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/logging"
	settingsops "lumilio.dev/server/internal/settings/ops"
)

// The tailnet unit is a front of the HTTP edge and one operation.
func TestTailnetWiring(t *testing.T) {
	clk := clock.System()
	g := &Gen{Clock: clk, Group: run.NewGroup(clk), Logs: &logging.Runtime{}}
	if err := wireTailnet(g); err == nil {
		t.Error("wired without the settings service")
	}
	if err := Provide[*settingsops.Service](g, &settingsops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireTailnet(g); err != nil {
		t.Fatal(err)
	}
	if len(g.fronts) != 1 || g.fronts[0].name != "tailnet" {
		t.Errorf("fronts %v", g.fronts)
	}
	api := httpapi.NewSpecAPI()
	for _, r := range g.registrations {
		r.register(api)
	}
	if got, want := api.Operations(), []string{"GET /api/v1/settings/tailscale"}; api.Err() != nil || !slices.Equal(got, want) {
		t.Errorf("operations %v (%v), want %v", got, api.Err(), want)
	}
}

// A whole server with the switch off, as it starts: nothing of Tailscale is
// made, not even its directory.
func TestAServerStartsWithoutTailscale(t *testing.T) {
	dir := t.TempDir()
	s := startServer(t, dir)
	s.awaitReady()
	if code, _ := s.get("/api/v1/settings/tailscale"); code != http.StatusUnauthorized {
		t.Errorf("the status for anybody: %d", code)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		if filepath.Base(path) == "tailscale" {
			t.Errorf("%s exists", path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A front gets the handler of the manifest's listener once that answers, and
// has ended before anything is quiesced.
func TestAFrontServesBetweenReadinessAndQuiesce(t *testing.T) {
	isolate(t)
	var order []string
	serving := wait.NewGate()
	Register(Wiring{Unit: "front", Batch: 1, Wire: func(g *Gen) error {
		g.Front("side", func(stop wait.Deadline, h http.Handler) {
			if h == nil || g.transport == nil {
				t.Error("no handler, or no listener yet")
			}
			serving.Open()
			var never wait.Signal
			_ = never.Waiter().Wait(stop)
			order = append(order, "front ended")
		})
		g.Quiescer("q", func(wait.Deadline) error { order = append(order, "quiesced"); return nil })
		return nil
	}})
	s := startServer(t, t.TempDir())
	s.awaitReady()
	if err := serving.Wait(wait.Quiesce.Start(s.clk)); err != nil {
		t.Fatal(err)
	}
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"front ended", "quiesced"}; !slices.Equal(order, want) {
		t.Errorf("%v, want %v", order, want)
	}
}
