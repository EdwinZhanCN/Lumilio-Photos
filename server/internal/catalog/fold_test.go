package catalog_test

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/catalog"
)

// copyOpen copies a file that may be open.
func copyOpen(t *testing.T, from, to string) {
	t.Helper()
	in, err := os.Open(from)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
}

// crashCopy leaves at dir/name what a generation that ended uncleanly leaves:
// one row folded into the main file by a clean Close, and a second committed
// only in the -wal (main file and -wal copied while the catalog is open; one
// commit is far below wal_autocheckpoint). It returns the copy and a copy of
// its main file alone.
func crashCopy(t *testing.T, e *env) (path, mainOnly string) {
	t.Helper()
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('folded')"); err != nil {
		t.Fatal(err)
	}
	e.close()
	e.open()
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('in the wal')"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	path, mainOnly = filepath.Join(dir, "crashed.sqlite3"), filepath.Join(dir, "main-only.sqlite3")
	copyOpen(t, e.path, path)
	copyOpen(t, e.path+"-wal", path+"-wal")
	copyOpen(t, e.path, mainOnly)
	if st, err := os.Stat(path + "-wal"); err != nil || st.Size() == 0 {
		t.Fatalf("the copied -wal is empty or missing: %v", err)
	}
	return path, mainOnly
}

// A commit only in a -wal is read by Inspect after Fold, and the -wal and -shm
// are gone; a second Fold leaves the file byte-equal (DESIGN 6.1, amendment
// 539). SQLite itself removes both when Fold's connection, the last, closes, so
// the checks of their absence hold the end state, not Fold's removal of them
// (TestFoldRemovesAStrayShm holds that).
func TestFoldCheckpointsACommitOnlyInTheWAL(t *testing.T) {
	e := newEnv(t)
	path, mainOnly := crashCopy(t, e)
	if _, n, err := catalog.Inspect(e.wdl(), mainOnly, countRows); err != nil || n != 1 {
		t.Fatalf("the main file alone: %d rows, %v; want 1", n, err)
	}
	if _, _, err := catalog.Inspect(e.wdl(), path, countRows); !errors.Is(err, catalog.ErrNotStandalone) {
		t.Fatalf("Inspect before Fold: %v, want ErrNotStandalone", err)
	}
	if err := catalog.Fold(e.wdl(), path); err != nil {
		t.Fatal(err)
	}
	for _, side := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + side); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s after Fold: %v", side, err)
		}
	}
	if _, n, err := catalog.Inspect(e.wdl(), path, countRows); err != nil || n != 2 {
		t.Fatalf("Inspect after Fold: %d rows, %v; want 2", n, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := catalog.Fold(e.wdl(), path); err != nil {
		t.Fatalf("second Fold: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("a second Fold changed the file")
	}
	for _, side := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + side); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s after the second Fold: %v", side, err)
		}
	}
}

func TestFoldOfAMissingFileWrapsNotExist(t *testing.T) {
	e := newEnv(t)
	missing := filepath.Join(t.TempDir(), "missing.sqlite3")
	if err := catalog.Fold(e.wdl(), missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Fold of a missing file: %v", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("Fold created the file")
	}
}

// Inspect refuses a file with a non-empty -wal beside it and reads one whose
// -wal is empty (amendment 539).
func TestInspectRefusesANonEmptyWALAndReadsAnEmptyOne(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('a')"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "copy.sqlite3")
	if err := catalog.Snapshot(e.wdl(), e.cat.Reader, dest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest+"-wal", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, n, err := catalog.Inspect(e.wdl(), dest, countRows); err != nil || n != 1 {
		t.Fatalf("with an empty -wal: %d rows, %v", n, err)
	}
	if err := os.WriteFile(dest+"-wal", []byte{1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := catalog.Inspect(e.wdl(), dest, countRows); !errors.Is(err, catalog.ErrNotStandalone) {
		t.Fatalf("with a non-empty -wal: %v, want ErrNotStandalone", err)
	}
}

// A stray -shm with no -wal beside a file in rollback-journal mode is one
// SQLite leaves on close; Fold removes it, so the file is standalone, and
// leaves the file's rows as they are (6.1: Fold removes -wal and -shm when
// present; amendment 539). A stray -wal there SQLite opens and removes on its
// own close, so no case is known where Fold's removal of a -wal is the one.
func TestFoldRemovesAStrayShm(t *testing.T) {
	e := newEnv(t)
	if err := e.exec("INSERT INTO catalog_probe (v) VALUES ('a')"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "copy.sqlite3")
	if err := catalog.Snapshot(e.wdl(), e.cat.Reader, dest); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest+"-shm", []byte{1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := catalog.Fold(e.wdl(), dest); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dest + "-shm"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("-shm after Fold: %v", err)
	}
	if _, n, err := catalog.Inspect(e.wdl(), dest, countRows); err != nil || n != 1 {
		t.Fatalf("Inspect after Fold: %d rows, %v; want 1", n, err)
	}
}
