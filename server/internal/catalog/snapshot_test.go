package catalog_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs/hostfstest"
)

func countRows(q db.Query) (int, error) {
	var n int
	return n, q.Row("SELECT count(*) FROM catalog_probe").Scan(&n)
}

func assertStandalone(t *testing.T, path string) {
	t.Helper()
	hostfstest.CheckMode(t, path, 0o600)
	for _, side := range []string{"-wal", "-shm", "-journal"} {
		if _, err := os.Stat(path + side); err == nil {
			t.Fatalf("snapshot has a %s sidecar", side)
		}
	}
}

func TestSnapshotOfTheLiveCatalogIsStandaloneAndInspectable(t *testing.T) {
	e := newEnv(t)
	payload := make([]byte, 32<<10)
	for i := 0; i < 40; i++ { // more than one step of 256 pages
		if err := e.exec("INSERT INTO catalog_probe (v, payload) VALUES (?, ?)", "r"+strconv.Itoa(i), payload); err != nil {
			t.Fatal(err)
		}
	}
	dest := filepath.Join(hostfstest.PrivateDir(t), "copy.sqlite3")
	if err := catalog.Snapshot(e.wdl(), e.cat.Reader, dest); err != nil {
		t.Fatal(err)
	}
	assertStandalone(t, dest)
	// The live catalog goes on.
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('later')"); err != nil {
		t.Fatal(err)
	}
	info, n, err := catalog.Inspect(e.wdl(), dest, countRows)
	if err != nil {
		t.Fatal(err)
	}
	if n != 40 {
		t.Fatalf("snapshot has %d rows, want the 40 committed before it", n)
	}
	if info.SchemaVersion != 1 || info.SQLiteVersion == "" || info.SizeBytes <= 0 {
		t.Fatalf("info = %+v", info)
	}
	assertStandalone(t, dest) // Inspect creates no sidecar
}

func TestSnapshotRefusesAnExistingDestinationAndRemovesAFailedOne(t *testing.T) {
	e := newEnv(t)
	dir := t.TempDir()
	existing := filepath.Join(dir, "exists")
	if err := os.WriteFile(existing, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Snapshot(e.wdl(), e.cat.Reader, existing); err == nil {
		t.Fatal("Snapshot overwrote a file")
	}
	if b, _ := os.ReadFile(existing); string(b) != "mine" {
		t.Fatal("the existing file was changed or removed")
	}
	failed := filepath.Join(dir, "failed")
	if err := catalog.Snapshot(pastDeadline(), e.cat.Reader, failed); !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("Snapshot with an ended deadline: %v", err)
	}
	if _, err := os.Stat(failed); err == nil {
		t.Fatal("a failed snapshot left its destination")
	}
}

func TestSnapshotFileOfAClosedCatalog(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('a')"); err != nil {
		t.Fatal(err)
	}
	e.close()
	dest := filepath.Join(hostfstest.PrivateDir(t), "restore-point.sqlite3")
	if err := catalog.SnapshotFile(e.wdl(), e.path, dest); err != nil {
		t.Fatal(err)
	}
	assertStandalone(t, dest)
	_, n, err := catalog.Inspect(e.wdl(), dest, countRows)
	if err != nil || n != 1 {
		t.Fatalf("inspect: %d %v", n, err)
	}
	if err := catalog.SnapshotFile(e.wdl(), filepath.Join(t.TempDir(), "absent"), filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("snapshot of a missing catalog")
	}
}

func TestInspectRefusals(t *testing.T) {
	e := &env{t: t, clk: clock.NewFake(epoch), ids: &id.Sequence{}}
	dir := t.TempDir()
	mk := func(name string, appID int64, version int, ddl string) string {
		p := filepath.Join(dir, name)
		makeFile(t, p, appID, version, ddl)
		return p
	}
	violation := mk("fk", 0x4c554d4e, 1, "fk_violation.sql")
	garbage := filepath.Join(dir, "garbage")
	if err := os.WriteFile(garbage, []byte("this is not a database at all, not even close"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"another app": mk("other", 0x0badcafe, 1, "foreign.sql"),
		"newer":       mk("newer", 0x4c554d4e, 2, "foreign.sql"),
		"version 0":   mk("v0", 0x4c554d4e, 0, "foreign.sql"),
		"unclaimed":   mk("unclaimed", 0, 0, "foreign.sql"),
		"empty":       mk("empty", 0, 0, ""),
		"fk":          violation,
		"garbage":     garbage,
		"missing":     filepath.Join(dir, "missing"),
	}
	for name, p := range cases {
		if _, _, err := catalog.Inspect(e.wdl(), p, countRows); err == nil {
			t.Errorf("%s: Inspect accepted it", name)
		}
	}
	if _, _, err := catalog.Inspect(e.wdl(), cases["another app"], countRows); !errors.Is(err, catalog.ErrForeignCatalog) {
		t.Errorf("another app: %v", err)
	}
	if _, _, err := catalog.Inspect(e.wdl(), cases["newer"], countRows); !errors.Is(err, catalog.ErrCatalogNewer) {
		t.Errorf("newer: %v", err)
	}
}

func TestInspectReturnsTheErrorOfRead(t *testing.T) {
	e := newEnv(t)
	dest := filepath.Join(hostfstest.PrivateDir(t), "copy.sqlite3")
	if err := catalog.Snapshot(e.wdl(), e.cat.Reader, dest); err != nil {
		t.Fatal(err)
	}
	boom := errors.New("read failed")
	if _, _, err := catalog.Inspect(e.wdl(), dest, func(q db.Query) (int, error) { return 0, boom }); !errors.Is(err, boom) {
		t.Fatalf("error %v", err)
	}
}
