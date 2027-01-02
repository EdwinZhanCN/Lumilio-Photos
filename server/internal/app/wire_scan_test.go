package app

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	scanops "lumilio.dev/server/internal/scan/ops"
	sidecarops "lumilio.dev/server/internal/sidecar/ops"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/work"
)

// Amendments 475 and 476: the wiring provides the scan service, which takes the
// trash adoption once, and adds the three loops of the unit.
func TestScanWiringProvidesTheServiceWithOneAdoptionAndAddsItsLoops(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat := openScanCatalog(t, clk)
	g := &Gen{
		Clock: clk, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(), Coordinator: access.New(clk),
		FS:         repofs.NewGeneration(repofs.NewFence(), repofs.Env{}),
		Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: work.NewLedger(clk)}),
	}
	if err := Provide(g, &storageops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := Provide(g, &sidecarops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireScan(g); err != nil {
		t.Fatal(err)
	}
	svc, err := Provided[*scanops.Service](g)
	if err != nil {
		t.Fatal(err)
	}
	fn := func(wait.Deadline, id.ID) error { return nil }
	if err := svc.RegisterAdoption(fn); err != nil {
		t.Fatalf("first registration: %v", err)
	}
	if err := svc.RegisterAdoption(fn); !errors.Is(err, scanops.ErrAdoption) {
		t.Fatalf("second registration: %v", err)
	}
	var loops []string
	for _, l := range g.loops {
		loops = append(loops, l.name)
	}
	slices.Sort(loops)
	if !slices.Equal(loops, []string{"initial-scan-retry", "scan-periodic", "scan-watcher"}) {
		t.Errorf("loops = %v", loops)
	}
	// Amendment 483: the five operations register through huma.
	api := httpapi.NewSpecAPI()
	for _, r := range g.registrations {
		r.register(api)
	}
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	got := api.Operations()
	slices.Sort(got)
	const base = "/api/v1/storage/repositories/{id}/verifications"
	want := []string{"GET " + base, "GET " + base + "/latest", "GET " + base + "/{operation_id}", "POST " + base, "POST " + base + "/{operation_id}/cancel"}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
}

// The configuration the wiring hands the operations is the generation's: the
// Stamper of its own Coordinator, without which every handle of a walk or a
// hash pass carries the zero Cutover and is refused busy once the Repository
// has a committed barrier, and another Coordinator's sequence would be refused
// or admitted regardless of this generation's commits (DESIGN 11, amendment
// 530).
func TestScanWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	coord := access.New(clk)
	cat := openScanCatalog(t, clk)
	g := &Gen{
		Clock: clk, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(), Coordinator: coord,
		FS:     repofs.NewGeneration(repofs.NewFence(), repofs.Env{}),
		ScanFS: repofs.NewScanFS(repofs.Env{}),
	}
	cfg := scanConfig(g, &storageops.Service{}, &sidecarops.Service{})
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Reader != g.Catalog.Reader || cfg.Catalog == nil || cfg.Clock != g.Clock {
		t.Errorf("reader %p, catalog %v, clock %v", cfg.Reader, cfg.Catalog, cfg.Clock)
	}
	if cfg.Scan != g.ScanFS || cfg.Sidecars != scanops.SidecarReader(g.FS.Sidecars) {
		t.Error("a file capability is not the generation's")
	}
	if cfg.Watch == nil || cfg.Go == nil || cfg.Studio == nil {
		t.Error("the watch, the group or the Studio half is not wired")
	}
}

func openScanCatalog(t *testing.T, clk clock.Clock) *catalog.Catalog {
	t.Helper()
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	return cat
}
