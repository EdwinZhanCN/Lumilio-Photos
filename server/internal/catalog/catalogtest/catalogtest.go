// Package catalogtest is the fixture seam of the storage layer: a real
// catalog in t.TempDir() with a fake clock and a deterministic identifier
// sequence. A store's tests open it with their schemas and name no wait,
// clock or catalog type (DESIGN 13).
package catalogtest

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// epoch is the instant a new DB starts at.
var epoch = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// DB is an open catalog of one test.
type DB struct {
	cat *catalog.Catalog
	clk *testClock
}

// Open opens a catalog in t.TempDir() with these schemas, in order, and closes
// it when the test ends.
func Open(t *testing.T, schemas ...string) *DB {
	t.Helper()
	clk := newTestClock(epoch)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil { // Open refuses a parent others can reach
		t.Fatalf("catalogtest: %v", err)
	}
	cat, err := catalog.Open(wait.WriteBackground.Start(clk), catalog.Config{
		Path:    filepath.Join(dir, "catalog.sqlite3"),
		Schemas: schemas,
		Clock:   clk,
		IDs:     &id.Sequence{},
	})
	if err != nil {
		t.Fatalf("catalogtest: open: %v", err)
	}
	t.Cleanup(func() {
		if err := cat.Close(wait.Shutdown.Start(clk)); err != nil {
			t.Errorf("catalogtest: close: %v", err)
		}
	})
	return &DB{cat: cat, clk: clk}
}

// SetNow is the instant every later tx.Now() returns.
func (d *DB) SetNow(at time.Time) { d.clk.set(at) }

// Write runs one writer transaction, with a deadline of its own.
func Write[T any](t *testing.T, d *DB, w db.Write[T]) (T, error) {
	t.Helper()
	return catalog.Transact(d.cat.Writer, wait.WriteBackground.Start(d.clk), w)
}

// Read runs one reader snapshot.
func Read[T any](t *testing.T, d *DB, r db.Read[T]) (T, error) {
	t.Helper()
	return catalog.View(d.cat.Reader, wait.ReadSnapshot.Start(d.clk), r)
}

// Reader is the catalog's reader, for the test of an infrastructure package
// that reads through one itself (access.View, DESIGN 11, amendment 530). A
// store's tests use Read.
func (d *DB) Reader() *catalog.Reader { return d.cat.Reader }

// Probe is a read that touches no table: it runs during inside the snapshot,
// then answers 1. It tests what runs before, in and after a snapshot.
func Probe(during func()) db.Read[int] {
	return func(q db.Query) (int, error) {
		during()
		var n int
		err := q.Row("SELECT 1").Scan(&n)
		return n, err
	}
}

// testClock reads the instant SetNow gave. Timers are those of a fake clock
// that never advances, so nothing fires by itself.
type testClock struct {
	now   atomic.Int64 // unix nanoseconds
	timer *clock.Fake
}

func newTestClock(at time.Time) *testClock {
	c := &testClock{timer: clock.NewFake(at)}
	c.set(at)
	return c
}

func (c *testClock) set(at time.Time) { c.now.Store(at.UnixNano()) }

func (c *testClock) Now() time.Time { return time.Unix(0, c.now.Load()).UTC() }

func (c *testClock) NewTimer(d time.Duration) clock.Timer { return c.timer.NewTimer(d) }

func (c *testClock) AfterFunc(d time.Duration, f func()) clock.Timer { return c.timer.AfterFunc(d, f) }
