package catalog

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
)

// ErrNotStandalone is Inspect's refusal of a file beside which a -wal of
// non-zero size exists: an immutable read would miss its frames (6.1,
// amendment 539). Fold makes such a file standalone.
var ErrNotStandalone = errors.New("catalog: the file has a non-empty -wal beside it (fold it first)")

// Fold makes a catalog file no generation has open standalone: its WAL is
// checkpointed into the main file, and its -wal and -shm are removed. It does
// not check identity (Inspect does). It runs under the process lock (4.3), on
// a file no generation has open; a second Fold changes nothing (6.1, 6.8,
// amendment 539; legacy: server/internal/catalog/backup/restore.go:657-680).
func Fold(dl wait.Deadline, path string) error {
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("catalog: fold: %w", err)
	}
	ctx, cancel := dl.Context()
	defer cancel()
	// One read-write connection of its own, through the package's connector
	// with no hook of the writer's: synchronous FULL, no busy wait, and the
	// journal mode as the file has it. mode=rw never creates the file.
	pool := openPool(dsn(path, url.Values{
		"mode":          {"rw"},
		"_busy_timeout": {"0"},
		"_synchronous":  {"FULL"},
	}), nil, 1)
	var busy, logPages, checkpointed int
	if err := pool.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logPages, &checkpointed); err != nil {
		_ = pool.Close()
		return waitError(dl, fmt.Errorf("catalog: fold %s: checkpoint: %w", path, err))
	}
	if busy != 0 {
		_ = pool.Close()
		return fmt.Errorf("catalog: fold %s: checkpoint remained busy: log_pages=%d checkpointed=%d", path, logPages, checkpointed)
	}
	if err := pool.Close(); err != nil {
		return fmt.Errorf("catalog: fold %s: close: %w", path, err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("catalog: fold %s: %w", path, err)
		}
	}
	if err := syncFile(path); err != nil {
		return fmt.Errorf("catalog: fold %s: %w", path, err)
	}
	if err := syncDir(filepath.Dir(path)); err != nil {
		return fmt.Errorf("catalog: fold %s: %w", path, err)
	}
	return nil
}

// checkStandalone refuses a file beside which a -wal of non-zero size exists
// (ErrNotStandalone). An empty -wal, or none, is standalone.
func checkStandalone(path string) error {
	st, err := os.Stat(path + "-wal")
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("catalog: inspect %s: %w", path, err)
	case st.Size() != 0:
		return fmt.Errorf("catalog: inspect %s: %w (%d bytes)", path, ErrNotStandalone, st.Size())
	}
	return nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return fmt.Errorf("sync directory: %w", err)
	}
	if err := hostfs.SyncDirectory(d); err != nil {
		_ = d.Close()
		return err
	}
	return d.Close()
}
