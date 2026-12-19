package ops_test

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/backup/ops"
	"lumilio.dev/server/internal/backup/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/work/states"
)

// libraryFile is the file of the rig's library catalog, which catalogtest
// keeps open in WAL mode. catalogtest names no path and a test of backup may
// run no SQL of its own (rules sole-caller, tx-capability), so the file is
// found where catalogtest.Open puts it: the only catalog.sqlite3 in a
// t.TempDir() of this test, a sibling of the rig's own. uncheckpointed checks
// it by its pending count, so a wrong file fails the test.
func (r *rig) libraryFile() string {
	r.t.Helper()
	matches, err := filepath.Glob(filepath.Join(filepath.Dir(r.dir), "*", "catalog.sqlite3"))
	if err != nil || len(matches) != 1 || filepath.Dir(matches[0]) == r.dir {
		r.t.Fatalf("library catalog file: %v, %v", matches, err)
	}
	return matches[0]
}

// uncheckpointed leaves at path what a generation that ended uncleanly leaves
// (DESIGN 6.1): one more pending request is committed in the library catalog,
// and its main file and -wal are copied to path while it is still open (no
// checkpoint has run: one commit is far below wal_autocheckpoint). The main
// file alone does not hold that request. It answers how many requests the
// catalog at path holds pending.
func (r *rig) uncheckpointed(path string) int {
	r.t.Helper()
	if _, err := catalogtest.Write(r.t, r.d, store.Requests{}.Request(false, states.Maintenance)); err != nil {
		r.t.Fatal(err)
	}
	pending, err := catalogtest.Read(r.t, r.d, store.Requests{}.Pending(100))
	if err != nil {
		r.t.Fatal(err)
	}
	src := r.libraryFile()
	for _, side := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + side); err != nil && !errors.Is(err, os.ErrNotExist) {
			r.t.Fatal(err)
		}
	}
	copyBytes(r.t, src, path)
	copyBytes(r.t, src+"-wal", path+"-wal")
	if st, err := os.Stat(path + "-wal"); err != nil || st.Size() == 0 {
		r.t.Fatalf("the planted -wal is empty or missing: %v", err)
	}
	mainOnly := filepath.Join(r.dir, "main-only.sqlite3")
	copyBytes(r.t, src, mainOnly)
	if _, rs, err := catalog.Inspect(r.dl(), mainOnly, store.Requests{}.Pending(100)); err == nil && len(rs) == len(pending) {
		r.t.Fatalf("the main file alone holds all %d pending requests: nothing is only in the -wal", len(rs))
	}
	// The planted catalog is the library catalog: once folded (a copy, so the
	// file at path keeps its -wal), it holds what the library catalog holds.
	folded := filepath.Join(r.dir, "folded.sqlite3")
	copyBytes(r.t, path, folded)
	copyBytes(r.t, path+"-wal", folded+"-wal")
	if err := catalog.Fold(r.dl(), folded); err != nil {
		r.t.Fatal(err)
	}
	if got := r.pendingIn(folded); got != len(pending) {
		r.t.Fatalf("the planted catalog holds %d pending once folded, the library catalog %d", got, len(pending))
	}
	return len(pending)
}

// copyBytes copies a file that may be open, replacing to.
func copyBytes(t *testing.T, from, to string) {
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

// noSidecars fails the test for a -wal or -shm beside a catalog path.
func (r *rig) noSidecars(suffix string) {
	r.t.Helper()
	for _, side := range []string{"-wal", "-shm"} {
		if r.present(suffix + side) {
			r.t.Errorf("a %s is beside %q", side, "catalog"+suffix)
		}
	}
}

// A commit only in the active catalog's -wal (legacy: restore.go:657-680
// opened the drained catalog read-write, which folds it, before
// removeSQLiteSidecars at :288; db.go:409-423 never immutable on an active WAL
// catalog) is in the restore point and in the previous catalog the apply
// keeps, and in the catalog a rollback puts back (DESIGN 6.8, amendment 539).
func TestApplyKeepsCommittedWALFrames(t *testing.T) {
	r, _, _ := stagedRig(t)
	n := r.uncheckpointed(r.live)
	if n != 3 {
		t.Fatalf("the active catalog holds %d pending, want 3", n)
	}
	if applied, err := r.journal().Apply(r.dl()); err != nil || !applied {
		t.Fatalf("apply: %v, %v", applied, err)
	}
	r.noSidecars("")
	r.noSidecars(".restore-previous")
	if got := r.pendingIn(r.live + ".restore-previous"); got != n {
		t.Errorf("the previous catalog holds %d pending, want %d", got, n)
	}
	if rps := r.restorePoints(); len(rps) != 1 || r.pendingIn(filepath.Join(r.backups, rps[0])) != n {
		t.Errorf("restore points %v", rps)
	}
	if got := r.pendingIn(r.live); got != 1 {
		t.Errorf("the restored catalog holds %d pending, want 1", got)
	}
	if err := r.journal().Rollback(r.dl()); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	r.noSidecars("")
	if got := r.pendingIn(r.live); got != n {
		t.Errorf("the rolled-back catalog holds %d pending, want %d", got, n)
	}
}

// A rollback folds the restored catalog's -wal into the copy it keeps as
// .failed-restore (legacy: restore.go:520-550 removed its sidecars; amendment
// 539 keeps the failed generation's commits), and leaves no sidecar at the
// active path, where the previous catalog is put back.
func TestRollbackFoldsTheFailedCatalog(t *testing.T) {
	r, _ := appliedRig(t)
	// The restored generation ran and ended uncleanly: its last commit is only
	// in the active catalog's -wal.
	n := r.uncheckpointed(r.live)
	const preserveFailed = 1 // rollbackSteps: noteFailure, preserveFailed, ...
	if reached, err := r.journal().RunToCrash(r.dl(), backup.JournalOnE4HealthFailed, preserveFailed, ops.AfterDo); !reached || err != nil {
		t.Fatalf("rollback to preserveFailed: %v, %v", reached, err)
	}
	if r.present("") {
		t.Fatal("the restored catalog is still at the active path")
	}
	r.noSidecars("")
	r.noSidecars(".failed-restore")
	if got := r.pendingIn(r.live + ".failed-restore"); got != n {
		t.Errorf("the failed restored catalog holds %d pending, want %d", got, n)
	}
	if err := r.journal().Rollback(r.dl()); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	r.noSidecars("")
	if got := r.pendingIn(r.live); got != 2 {
		t.Errorf("the rolled-back catalog holds %d pending, want 2", got)
	}
}
