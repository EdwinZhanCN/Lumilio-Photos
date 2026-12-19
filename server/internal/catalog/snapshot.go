package catalog

import (
	"context"
	"database/sql"
	"fmt"
	"os"

	"github.com/mattn/go-sqlite3"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
)

// pagesPerStep is how many pages one step of the online backup copies.
const pagesPerStep = 256

// Info is what Inspect found out about a standalone copy.
type Info struct {
	SchemaVersion int
	SQLiteVersion string
	SizeBytes     int64
}

// Snapshot copies the live catalog to path through one connection of r: a
// standalone file (journal_mode DELETE, no -wal or -shm, mode 0600, fsynced).
// path must not exist; on any error it is removed. Its name, manifest,
// checksum and rename are the caller's (6.1, amendment 413).
func Snapshot(dl wait.Deadline, r *Reader, path string) error {
	if r == nil || r.closed.Load() {
		return ErrStopped
	}
	ctx, cancel := dl.Context()
	defer cancel()
	src, err := r.pool.Conn(ctx)
	if err != nil {
		return waitError(dl, fmt.Errorf("catalog: snapshot source connection: %w", err))
	}
	defer func() { _ = src.Close() }()
	return copyCatalog(ctx, dl, src, path)
}

// SnapshotFile is Snapshot of a catalog file no generation has open (the
// restore point of 8.1), through a read-only connection of its own.
func SnapshotFile(dl wait.Deadline, catalogPath, path string) error {
	ctx, cancel := dl.Context()
	defer cancel()
	if _, err := os.Stat(catalogPath); err != nil {
		return fmt.Errorf("catalog: snapshot source: %w", err)
	}
	pool := openPool(dsnReadOnly(catalogPath, false), nil, 1)
	defer func() { _ = pool.Close() }()
	src, err := pool.Conn(ctx)
	if err != nil {
		return waitError(dl, fmt.Errorf("catalog: snapshot source connection: %w", err))
	}
	defer func() { _ = src.Close() }()
	return copyCatalog(ctx, dl, src, path)
}

// snapshotAfterCreate is a seam for tests: it runs once the destination file
// exists, before any page is copied, and a failure it returns is a failure of
// the copy. It is nil outside tests.
var snapshotAfterCreate func(path string) error

// copyCatalog is the online backup of src into a new file at path.
func copyCatalog(ctx context.Context, dl wait.Deadline, src *sql.Conn, path string) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, fileMode)
	if err != nil {
		return fmt.Errorf("catalog: snapshot destination: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("catalog: snapshot destination: %w", err)
	}
	defer func() {
		if err != nil {
			removeWithSidecars(path)
		}
	}()
	if hook := snapshotAfterCreate; hook != nil {
		if err := hook(path); err != nil {
			return err
		}
	}

	dest := openPool(dsn(path, nil), nil, 1)
	defer func() { _ = dest.Close() }()
	dconn, err := dest.Conn(ctx)
	if err != nil {
		return waitError(dl, fmt.Errorf("catalog: snapshot destination connection: %w", err))
	}
	defer func() { _ = dconn.Close() }()

	err = src.Raw(func(sd any) error {
		return dconn.Raw(func(dd any) error {
			s, ok1 := sd.(*sqlite3.SQLiteConn)
			d, ok2 := dd.(*sqlite3.SQLiteConn)
			if !ok1 || !ok2 {
				return fmt.Errorf("catalog: snapshot drivers are %T and %T, want *sqlite3.SQLiteConn", sd, dd)
			}
			return copyPages(dl, d, s)
		})
	})
	if err != nil {
		return waitError(dl, err)
	}
	if err := dconn.Close(); err != nil {
		return fmt.Errorf("catalog: release snapshot destination connection: %w", err)
	}
	var busy, logPages, checkpointed int
	if err := dest.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logPages, &checkpointed); err != nil {
		return waitError(dl, fmt.Errorf("catalog: checkpoint snapshot: %w", err))
	}
	if busy != 0 {
		return fmt.Errorf("catalog: checkpoint snapshot remained busy: log_pages=%d checkpointed=%d", logPages, checkpointed)
	}
	var mode string
	if err := dest.QueryRowContext(ctx, "PRAGMA journal_mode = DELETE").Scan(&mode); err != nil {
		return waitError(dl, fmt.Errorf("catalog: finalize snapshot journal mode: %w", err))
	}
	if mode != "delete" {
		return fmt.Errorf("catalog: snapshot journal mode = %q, want delete", mode)
	}
	if err := dest.Close(); err != nil {
		return fmt.Errorf("catalog: close snapshot: %w", err)
	}
	removeSidecars(path)
	return syncFile(path)
}

// copyPages copies the source in one read transaction pinned before the copy
// starts (a BEGIN and one read), so commits of the writer go on and never
// restart the copy; the deadline is read between steps, with no pause.
func copyPages(dl wait.Deadline, dst, src *sqlite3.SQLiteConn) (err error) {
	if _, err := src.Exec("BEGIN", nil); err != nil {
		return fmt.Errorf("catalog: begin snapshot read: %w", err)
	}
	open := true
	defer func() {
		if open {
			if _, rerr := src.Exec("ROLLBACK", nil); rerr != nil && err == nil {
				err = fmt.Errorf("catalog: release snapshot read: %w", rerr)
			}
		}
	}()
	// A deferred BEGIN takes its snapshot at the first read.
	if _, err := src.Exec("SELECT schema_version FROM pragma_schema_version", nil); err != nil {
		return fmt.Errorf("catalog: pin snapshot read: %w", err)
	}
	b, err := dst.Backup("main", src, "main")
	if err != nil {
		return fmt.Errorf("catalog: start online backup: %w", err)
	}
	for {
		if e := dl.Err(); e != nil {
			_ = b.Close()
			return e
		}
		done, serr := b.Step(pagesPerStep)
		if serr != nil {
			_ = b.Close()
			return fmt.Errorf("catalog: copy snapshot pages: %w", serr)
		}
		if done {
			break
		}
	}
	if err := b.Close(); err != nil {
		return fmt.Errorf("catalog: finish online backup: %w", err)
	}
	if _, err := src.Exec("ROLLBACK", nil); err != nil {
		return fmt.Errorf("catalog: release snapshot read: %w", err)
	}
	open = false
	return nil
}

func removeSidecars(path string) {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		_ = os.Remove(path + suffix)
	}
}

func removeWithSidecars(path string) {
	removeSidecars(path)
	_ = os.Remove(path)
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("catalog: sync snapshot: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("catalog: sync snapshot: %w", err)
	}
	return f.Close()
}

// Inspect opens a standalone copy read-only and immutable (it creates no
// sidecar), refuses it when a -wal of non-zero size is beside it
// (ErrNotStandalone, amendment 539) or unless it is this server's catalog (identity of 4.2,
// user_version 1, quick_check ok, no foreign_key_check row), runs read on it
// and returns what it found (6.1, amendment 413).
func Inspect[T any](dl wait.Deadline, path string, read db.Read[T]) (Info, T, error) {
	var zero T
	ctx, cancel := dl.Context()
	defer cancel()
	if _, err := os.Stat(path); err != nil {
		return Info{}, zero, fmt.Errorf("catalog: inspect: %w", err)
	}
	if err := checkStandalone(path); err != nil {
		return Info{}, zero, err
	}
	pool := openPool(dsnReadOnly(path, true), nil, 1)
	defer func() { _ = pool.Close() }()

	if fresh, _, err := checkIdentity(ctx, pool); err != nil {
		return Info{}, zero, waitError(dl, fmt.Errorf("catalog: inspect %s: %w", path, err))
	} else if fresh {
		return Info{}, zero, fmt.Errorf("catalog: inspect %s: %w", path, ErrForeignCatalog)
	}
	if err := validateIntegrity(ctx, pool); err != nil {
		return Info{}, zero, waitError(dl, fmt.Errorf("catalog: inspect %s: %w", path, err))
	}
	info := Info{SchemaVersion: schemaVersion}
	if err := pool.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&info.SQLiteVersion); err != nil {
		return Info{}, zero, waitError(dl, fmt.Errorf("catalog: inspect %s: %w", path, err))
	}
	st, err := os.Stat(path)
	if err != nil {
		return Info{}, zero, fmt.Errorf("catalog: inspect %s: %w", path, err)
	}
	info.SizeBytes = st.Size()
	var open []*rows
	v, err := read(query{ctx: ctx, q: pool, open: &open})
	closeAll(open)
	if err != nil {
		return Info{}, zero, waitError(dl, err)
	}
	return info, v, nil
}
