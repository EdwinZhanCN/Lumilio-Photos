package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// registeredSchema returns the batch and text a name was registered with.
func registeredSchema(t *testing.T, name string) (int, string) {
	t.Helper()
	for _, e := range schemaTable {
		if e.name == name {
			return e.batch, e.sql
		}
	}
	t.Fatalf("schema %q is not registered", name)
	return 0, ""
}

// requireSchema checks a schema is registered at its batch and defines tables.
func requireSchema(t *testing.T, name string, batch int, tables ...string) {
	t.Helper()
	got, sql := registeredSchema(t, name)
	if got != batch {
		t.Errorf("schema %s registered at batch %d, want %d", name, got, batch)
	}
	for _, table := range tables {
		if !strings.Contains(sql, table+" (") {
			t.Errorf("table %s is not in schema %s", table, name)
		}
	}
}

// Amendment 437: the registered schemas open as one catalog.
func TestRegisteredSchemasOpenOneCatalog(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
}

// Amendment 437: auth, storage and asset are registered at their batches
// (DESIGN 3.1) with the tables asset-core's receipts and assets rely on.
func TestAssetCoreSchemasRegisteredAtTheirBatches(t *testing.T) {
	requireSchema(t, "auth", 4, "users")
	requireSchema(t, "storage", 6, "repositories")
	requireSchema(t, "receipt", 8, "catalog_operation_receipts")
	requireSchema(t, "asset", 9, "assets")
}
