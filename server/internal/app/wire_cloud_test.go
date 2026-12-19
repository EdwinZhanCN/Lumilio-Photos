package app

import (
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	storageops "lumilio.dev/server/internal/storage/ops"
)

// cloud-core registers the schema at batch 10; cloud-svc is wired at batch 23.
func TestCloudIsWiredAtItsBatch(t *testing.T) {
	requireSchema(t, "cloud", 10, "cloud_credentials", "repository_cloud_bindings")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "cloud-svc" {
			found = w.Batch == 23
		}
	}
	if !found {
		t.Error("cloud-svc is not wired at batch 23")
	}
}

// The wiring registers the fourteen operations through huma (amendment 483)
// and the settling of import runs at startup step 6, no loop, no delivery and
// no source.
func TestCloudWiringRegistersTheUnit(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	g := &Gen{
		Clock: clk, Catalog: &catalog.Catalog{}, Coordinator: access.New(clk),
		FS:     repofs.NewGeneration(repofs.NewFence(), repofs.Env{}),
		Config: config.Config{Storage: config.StorageConfig{CloudStatePath: "/state/cloud"}},
	}
	if err := Provide(g, &storageops.Service{}); err != nil {
		t.Fatal(err)
	}
	if err := wireCloud(g); err != nil {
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
		"DELETE /api/v1/cloud/credentials/{id}",
		"GET /api/v1/cloud/credentials", "GET /api/v1/cloud/import-runs/{id}", "GET /api/v1/cloud/providers", "GET /api/v1/repositories/{id}/cloud",
		"POST /api/v1/cloud/credentials", "POST /api/v1/cloud/credentials/{id}/auth-challenge", "POST /api/v1/cloud/credentials/{id}/disconnect",
		"POST /api/v1/cloud/credentials/{id}/reconnect", "POST /api/v1/cloud/import-runs/{id}/cancel", "POST /api/v1/cloud/import-runs/{id}/resume",
		"POST /api/v1/cloud/sync", "POST /api/v1/repositories/{id}/cloud/import", "POST /api/v1/repositories/{id}/cloud/sources",
	}
	if !slices.Equal(got, want) {
		t.Errorf("operations = %v, want %v", got, want)
	}
	if len(g.loops) != 0 || len(g.sources) != 0 {
		t.Errorf("loops %v sources %v", g.loops, g.sources)
	}
	if len(g.steps) != 1 || g.steps[0].n != StepSettle || g.steps[0].name != "cloud-import-runs" {
		t.Errorf("steps = %v", g.steps)
	}
	// Without the storage service nothing is wired: the generation does not start.
	if err := wireCloud(&Gen{}); err == nil {
		t.Error("wired without the storage service")
	}
}

// The configuration the wiring hands the operations is the generation's: the
// Stamper of its own Coordinator, without which every handle carries the zero
// Cutover and is refused busy once the Repository has a committed barrier, and
// another Coordinator's sequence would be refused or admitted regardless of
// this generation's commits (DESIGN 11, amendment 530).
func TestCloudWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	coord := access.New(clk)
	g := &Gen{
		Clock: clk, Catalog: &catalog.Catalog{Reader: &catalog.Reader{}}, Coordinator: coord,
		FS:     repofs.NewGeneration(repofs.NewFence(), repofs.Env{}),
		ScanFS: repofs.NewScanFS(repofs.Env{}),
	}
	providers := ops.NewRegistry()
	cfg := cloudConfig(g, &storageops.Service{}, providers)
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Reader != g.Catalog.Reader || cfg.Catalog == nil || cfg.Admit == nil || cfg.Providers != providers {
		t.Errorf("reader %p, catalog %v, admit set %v, providers %p", cfg.Reader, cfg.Catalog, cfg.Admit != nil, cfg.Providers)
	}
	if cfg.Upload != g.FS.Upload || cfg.Scan != g.ScanFS || cfg.Sidecars != ops.SidecarReader(g.FS.Sidecars) {
		t.Error("a file capability is not the generation's")
	}
	if cfg.Activities != ops.Activities(coord) || cfg.Clock != g.Clock || cfg.Go == nil {
		t.Error("the activities, the clock or the group are not the generation's")
	}
}
