package catalog

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// A snapshot that fails after its destination exists removes the destination
// and every sidecar of it (6.1).
func TestFailedSnapshotRemovesItsDestinationAndSidecars(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	dl := wait.WriteBackground.Start(clk)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	cat, err := Open(dl, Config{Path: filepath.Join(dir, "catalog.sqlite3"), Clock: clk, IDs: &id.Sequence{}})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cat.Close(wait.Shutdown.Start(clk)) }()

	dest := filepath.Join(dir, "copy.sqlite3")
	boom := errors.New("injected failure")
	existed := false
	snapshotAfterCreate = func(path string) error {
		if _, err := os.Stat(path); err == nil {
			existed = true
		}
		return os.WriteFile(path+"-journal", []byte("x"), 0o600)
	}
	snapshotAfterCreate = wrapFail(snapshotAfterCreate, boom)
	defer func() { snapshotAfterCreate = nil }()

	if err := Snapshot(dl, cat.Reader, dest); !errors.Is(err, boom) {
		t.Fatalf("Snapshot = %v, want the injected failure", err)
	}
	if !existed {
		t.Fatal("the destination did not exist when the copy failed")
	}
	for _, p := range []string{dest, dest + "-journal", dest + "-wal", dest + "-shm"} {
		if _, err := os.Stat(p); err == nil {
			t.Fatalf("a failed snapshot left %s", filepath.Base(p))
		}
	}
}

func wrapFail(f func(string) error, fail error) func(string) error {
	return func(p string) error {
		if err := f(p); err != nil {
			return err
		}
		return fail
	}
}
