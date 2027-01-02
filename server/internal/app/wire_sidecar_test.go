package app

import (
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/sidecar/ops"
	"lumilio.dev/server/internal/work/states"
)

// The sidecar unit registers its schema at batch 10 (sidecar-core) and its
// wiring at batch 11 (sidecar-svc).
func TestSidecarIsWiredAtItsBatch(t *testing.T) {
	requireSchema(t, "sidecar", 10, "asset_sidecar_outbox", "asset_sidecar_entries", "asset_sidecar_removals", "studio_edits")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "sidecar-svc" {
			found = w.Batch == 11
		}
	}
	if !found {
		t.Error("sidecar-svc is not wired at batch 11")
	}
}

// Every route the unit registers is a route of the closed thirteen, and the
// unit registers exactly one.
func TestSidecarRouteIsKnown(t *testing.T) {
	regs := ops.New(ops.Config{}).Registrations()
	if len(regs) != 1 {
		t.Fatalf("%d registrations", len(regs))
	}
	for _, r := range regs {
		if !states.KnownRoute(r.Kind, r.Group) {
			t.Errorf("(%s, %s) is not a route", r.Kind, r.Group)
		}
	}
}

// The configuration the wiring hands the operations is the generation's: the
// Stamper of its own Coordinator, without which every handle carries the zero
// Cutover and is refused busy once the Repository has a committed barrier
// (DESIGN 11, amendment 530).
func TestSidecarWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(clock.System().Now())
	coord := access.New(clk)
	g := &Gen{Clock: clk, Catalog: &catalog.Catalog{Reader: &catalog.Reader{}}, FS: &repofs.Generation{}, Coordinator: coord}
	cfg := sidecarConfig(g)
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Activities != ops.Activities(coord) {
		t.Error("the activity registry is not the generation's coordinator")
	}
	if cfg.Clock != g.Clock || cfg.Reader != g.Catalog.Reader || cfg.Reads != ops.Originals(g.Reads) || cfg.Scan != ops.Directory(g.ScanFS) || cfg.Records != ops.StudioReads(g.Reads) || cfg.Catalog == nil {
		t.Error("the clock, the reader, the reads or the catalog is not the generation's")
	}
}
