package catalog_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// epoch has nanoseconds so that the truncation of Tx.Now is visible.
var epoch = time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)

func probeSchema(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/probe.sql")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type env struct {
	t    *testing.T
	clk  *clock.Fake
	ids  *id.Sequence
	cat  *catalog.Catalog
	path string
}

func (e *env) cfg() catalog.Config {
	return catalog.Config{Path: e.path, Schemas: []string{probeSchema(e.t)}, Clock: e.clk, IDs: e.ids}
}

// newEnv opens a catalog with the probe schema and closes it with the test.
func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, clk: clock.NewFake(epoch), ids: &id.Sequence{}, path: filepath.Join(t.TempDir(), "state", "catalog.sqlite3")}
	e.open()
	t.Cleanup(func() {
		if e.cat != nil {
			if err := e.cat.Close(wait.Shutdown.Start(e.clk)); err != nil {
				t.Errorf("close: %v", err)
			}
		}
	})
	return e
}

func (e *env) open() {
	e.t.Helper()
	cat, err := catalog.Open(wait.WriteBackground.Start(e.clk), e.cfg())
	if err != nil {
		e.t.Fatalf("open: %v", err)
	}
	e.cat = cat
}

func (e *env) close() {
	e.t.Helper()
	if err := e.cat.Close(wait.Shutdown.Start(e.clk)); err != nil {
		e.t.Fatalf("close: %v", err)
	}
	e.cat = nil
}

func (e *env) wdl() wait.Deadline { return wait.WriteBackground.Start(e.clk) }
func (e *env) rdl() wait.Deadline { return wait.ReadSnapshot.Start(e.clk) }

func (e *env) exec(stmt string, args ...any) error {
	e.t.Helper()
	_, err := catalog.Transact(e.cat.Writer, e.wdl(), func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(stmt, args...)
		return struct{}{}, err
	})
	return err
}

func (e *env) count(table string) int {
	e.t.Helper()
	n, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (int, error) {
		var n int
		err := q.Row("SELECT count(*) FROM " + table).Scan(&n)
		return n, err
	})
	if err != nil {
		e.t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func pragma(t *testing.T, e *env, name string) int64 {
	t.Helper()
	n, err := catalog.View(e.cat.Reader, e.rdl(), func(q db.Query) (int64, error) {
		var n int64
		err := q.Row("PRAGMA " + name).Scan(&n)
		return n, err
	})
	if err != nil {
		t.Fatalf("pragma %s: %v", name, err)
	}
	return n
}

// pastDeadline is a deadline that has ended.
func pastDeadline() wait.Deadline { return wait.TryOnly.Start(clock.NewFake(epoch)) }

// newGroup is the group of a test's helper goroutines.
func newGroup(c clock.Clock) *run.Group { return run.NewGroup(c) }

// privateDir is a temporary directory only its owner can reach, as Open
// requires of the parent of the catalog.
func privateDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}
