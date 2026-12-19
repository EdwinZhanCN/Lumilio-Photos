package app

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	backupops "lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	settingsops "lumilio.dev/server/internal/settings/ops"
	"lumilio.dev/server/internal/work"
)

// The schema of backup is registered at its batch with its table, the wiring
// is the unit's own at the same batch, and a Restorer is registered.
func TestBackupSchemaAndWiringAtBatch27(t *testing.T) {
	requireSchema(t, "backup", 27, "catalog_backup_requests")
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "backup" {
			found = w.Batch == 27
		}
	}
	if !found {
		t.Error("backup is not wired at batch 27")
	}
	if _, ok := restorer.(*backupops.Restorer); !ok {
		t.Errorf("restorer is %T", restorer)
	}
}

func backupGen(t *testing.T, settings bool) *Gen {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path: filepath.Join(dir, "state", "catalog.sqlite3"), Schemas: orderedSchemas(), Clock: clk, IDs: &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = cat.Close(wait.Shutdown.Start(clk)) })
	g := &Gen{
		Clock: clk, IDs: &id.Sequence{}, Catalog: cat, Foreground: cat.Writer, Background: cat.Writer.Background(),
		Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: work.NewLedger(clk)}),
	}
	g.Config.Database.Path = filepath.Join(dir, "state", "catalog.sqlite3")
	g.Config.Storage.BackupsPath = filepath.Join(dir, "backups")
	if settings {
		if err := Provide(g, &settingsops.Service{}); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

// The wiring needs the settings service, and hands over the delivery, the
// deriver source, the loop backup-periodic, the fence and the routes.
func TestBackupWiring(t *testing.T) {
	if err := wireBackup(backupGen(t, false)); err == nil {
		t.Error("wired without the settings service")
	}
	g := backupGen(t, true)
	g.wiring = "backup"
	if err := wireBackup(g); err != nil {
		t.Fatal(err)
	}
	if err := g.Dispatcher.Register(work.Registration{Kind: backupops.KindBackup, Budget: wait.DeliveryBackup,
		Handler: func(wait.Deadline, work.Delivery) work.Outcome { return work.Done() }}); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Errorf("the delivery is not registered: %v", err)
	}
	if !slices.ContainsFunc(g.sources, func(s work.Source) bool { return s.Name == "backup-requests" }) {
		t.Error("no deriver source")
	}
	if !slices.ContainsFunc(g.loops, func(l loop) bool { return l.name == "backup-periodic" }) {
		t.Error("no backup-periodic loop")
	}
	if !slices.ContainsFunc(g.quiescers, func(q namedStop) bool { return q.name == "backup" }) {
		t.Error("no quiescer")
	}
	if !slices.ContainsFunc(g.registrations, func(r registration) bool { return r.unit == "backup" }) {
		t.Error("no routes")
	}
}
