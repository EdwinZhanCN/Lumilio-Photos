package app

import (
	"bytes"
	"errors"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage/ops"
)

func TestStorageWiredAtItsBatch(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "storage-svc" {
			found = w.Batch == 14
		}
	}
	if !found {
		t.Error("storage-svc is not wired at batch 14")
	}
}

// The bootstrap's refusals become the app's startup failures, whose code names
// the way out; anything else is passed through.
func TestStorageBootstrapFailuresAreClassified(t *testing.T) {
	if classifyDefaultStorage(nil) != nil {
		t.Error("nil classifies to nil")
	}
	if f := ClassifyStartupFailure(classifyDefaultStorage(ops.ErrDefaultMigrationRejected)); f.Code != StartupFailureDefaultStorageMigrationRejected {
		t.Errorf("migration: %s", f.Code)
	}
	if f := ClassifyStartupFailure(classifyDefaultStorage(ops.ErrDefaultUnavailable)); f.Code != StartupFailureDefaultStorageUnavailable {
		t.Errorf("unavailable: %s", f.Code)
	}
	other := errors.New("other")
	if !errors.Is(classifyDefaultStorage(other), other) {
		t.Error("an unnamed error is passed through")
	}
}

// The consent key is 32 bytes from crypto/rand, new for each generation: a
// token made under one generation's key is not valid under the next.
func TestConsentKeyIsFreshPerGeneration(t *testing.T) {
	a, err := newConsentKey()
	if err != nil {
		t.Fatal(err)
	}
	b, err := newConsentKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(a) != 32 || len(b) != 32 {
		t.Fatalf("key sizes %d %d", len(a), len(b))
	}
	if string(a) == string(b) {
		t.Fatal("two generations share a key")
	}
	zero := make([]byte, 32)
	if string(a) == string(zero) {
		t.Fatal("an all-zero key")
	}
}

// The configuration the wiring hands the operations is the generation's: its
// own Coordinator, whose Stamper every stamped read takes. Another
// Coordinator's sequence would be a foreign Cutover, refused or admitted
// regardless of this generation's commits (DESIGN 11, amendment 530).
func TestStorageWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(clock.System().Now())
	coord := access.New(clk)
	// a fixture's capabilities: each has a core of its own, so a dropped or
	// swapped one is not equal to the generation's
	fx := repofstest.New(t, "", "")
	g := &Gen{Clock: clk, Catalog: &catalog.Catalog{Reader: &catalog.Reader{}}, FS: fx.Gen, ScanFS: fx.Scan, Reads: fx.Reads, Coordinator: coord}
	if g.FS.Lifecycle == (repofs.LifecycleFS{}) || g.ScanFS == (repofs.ScanFS{}) || g.Reads == (repofs.Reads{}) {
		t.Fatal("the fixture's capabilities are zero values")
	}
	key := bytes.Repeat([]byte{3}, 32)
	cfg := storageConfig(g, key)
	if cfg.Coordinator != coord || cfg.Coordinator.Stamper() != coord.Stamper() {
		t.Error("the coordinator is not the generation's")
	}
	if cfg.Lifecycle != g.FS.Lifecycle {
		t.Error("the Lifecycle is not the generation's")
	}
	if cfg.Scan != g.ScanFS {
		t.Error("the ScanFS is not the generation's")
	}
	if cfg.Reads != g.Reads {
		t.Error("the Reads is not the generation's")
	}
	if cfg.Clock != g.Clock || cfg.Catalog == nil || !bytes.Equal(cfg.TokenKey, key) {
		t.Error("the clock, the catalog or the key is not the generation's")
	}
}
