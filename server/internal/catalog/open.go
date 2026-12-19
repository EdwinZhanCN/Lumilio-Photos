// Package catalog is the SQLite engine of the server: Open and Close, the one
// Writer, the Reader pool, snapshots and the process lock (DESIGN 6.1).
package catalog

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

const (
	// applicationID is this server's catalog, "LUMN" (DESIGN 4.2, amendment
	// 413). The old server's is "LUMC" (0x4c554d43) and its pre-release one
	// "LUMI" (0x4c554d49); neither may be read as this one, because the old
	// catalog also has user_version 1.
	applicationID = 0x4c554d4e
	// schemaVersion is the user_version of a catalog: one schema generation.
	schemaVersion = 1

	fileMode      = 0o600
	directoryMode = 0o700
)

// Config is what Open needs. Clock and IDs have no default.
type Config struct {
	Path    string      // database.path
	Schemas []string    // each store's Schema, in manifest batch order (4.2)
	Clock   clock.Clock // required: Tx.Now, the writer's and the readers' waits
	IDs     id.Source   // required: Tx.NewID and the schema function tx_new_id()
}

// Catalog is an open catalog: its writer and readers.
type Catalog struct {
	Writer *Writer // the foreground lane
	Reader *Reader
	Path   string // database.path, absolute and cleaned
}

// Open creates the catalog when absent, otherwise opens and checks it, and
// starts its writer on a run.Group of its own: the writer runs when Open
// returns (6.1, amendments 413, 416). A file that is not this server's catalog
// is refused before anything is written to it (4.2, INV-06).
func Open(dl wait.Deadline, cfg Config) (*Catalog, error) {
	if cfg.Clock == nil || cfg.IDs == nil {
		return nil, errors.New("catalog: Config.Clock and Config.IDs are required")
	}
	path, err := normalizePath(cfg.Path)
	if err != nil {
		return nil, err
	}
	if err := ensurePrivateParent(path); err != nil {
		return nil, err
	}
	ctx, cancel := dl.Context()
	defer cancel()

	fresh, err := inspectExisting(ctx, path)
	if err != nil {
		return nil, err
	}

	tc := &txClock{ids: cfg.IDs}
	pool := openPool(writerDSN(path), writerHook(tc), 1)
	fail := func(what string, err error) (*Catalog, error) {
		_ = pool.Close()
		return nil, waitError(dl, fmt.Errorf("catalog: %s %s: %w", what, path, err))
	}
	if err := pool.PingContext(ctx); err != nil {
		return fail("open", err)
	}
	if fresh {
		tc.begin(cfg.Clock.Now())
		if err := createSchema(ctx, pool, cfg.Schemas); err != nil {
			return fail("create", err)
		}
	}
	if err := validateIntegrity(ctx, pool); err != nil {
		return fail("validate", err)
	}
	if err := os.Chmod(path, fileMode); err != nil {
		return fail("secure", err)
	}

	readers := openPool(readerDSN(path), readerHook, readerConns)
	if err := readers.PingContext(ctx); err != nil {
		_ = readers.Close()
		return fail("open readers of", err)
	}

	k := newCore(cfg.Clock, pool, tc)
	if err := k.launch(dl); err != nil {
		_ = readers.Close()
		return nil, err
	}
	return &Catalog{Writer: k.fg, Reader: &Reader{pool: readers}, Path: path}, nil
}

// Close is the end of a generation (8.3): it closes the reader pool, then
// stops the writer (queued submissions answered ErrStopped, the running one
// finished, PRAGMA optimize and a TRUNCATE checkpoint) and joins the writer's
// group within dl. The error names catalog-writer when the join did not
// complete; the caller then releases nothing (8.3).
func (c *Catalog) Close(dl wait.Deadline) error {
	if c == nil {
		return nil
	}
	rerr := c.Reader.close()
	werr := c.Writer.c.stop(dl)
	return errors.Join(rerr, werr)
}

func normalizePath(value string) (string, error) {
	if value == "" || value == ":memory:" {
		return "", errors.New("catalog: database.path must be a persistent filesystem path")
	}
	p, err := filepath.Abs(value)
	if err != nil {
		return "", fmt.Errorf("catalog: resolve database.path %q: %w", value, err)
	}
	return filepath.Clean(p), nil
}

// ensurePrivateParent creates the parent directory 0700 when absent and
// refuses an existing one that group or others can reach (legacy:
// server/internal/catalog/db.go:597-632, refusal at :628-630).
func ensurePrivateParent(path string) error {
	parent := filepath.Dir(path)
	info, err := os.Stat(parent)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(parent, directoryMode); err != nil {
			return fmt.Errorf("catalog: create parent directory %s: %w", parent, err)
		}
		return nil
	case err != nil:
		return fmt.Errorf("catalog: inspect parent directory %s: %w", parent, err)
	case !info.IsDir():
		return fmt.Errorf("catalog: parent path %s is not a directory", parent)
	case info.Mode().Perm()&0o077 != 0:
		return fmt.Errorf("catalog: parent directory %s must not be accessible by group or others", parent)
	}
	return nil
}

const (
	sqliteHeaderSize     = 100
	sqliteHeaderMagic    = "SQLite format 3\x00"
	sqliteVersionOffset  = 60
	sqliteAppIDOffset    = 68
	sqliteHeaderMinBytes = sqliteAppIDOffset + 4
)

// inspectExisting reads the identity of the file at path before the write
// connection touches it, from the database header (application_id at offset
// 68, user_version at offset 60), so that a refused file gets no -wal or -shm
// beside it (4.2, INV-06). Only a file with no identity and some bytes needs
// its tables counted, through an immutable connection. fresh reports a file
// that is absent or empty of tables and id (4.2).
func inspectExisting(ctx context.Context, path string) (fresh bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return true, nil
	} else if err != nil {
		return false, fmt.Errorf("catalog: inspect %s: %w", path, err)
	}
	hdr := make([]byte, sqliteHeaderSize)
	n, rerr := io.ReadFull(f, hdr)
	_ = f.Close()
	if n == 0 && (rerr == io.EOF) {
		return true, nil
	}
	if rerr != nil && !errors.Is(rerr, io.ErrUnexpectedEOF) {
		return false, fmt.Errorf("catalog: inspect %s: %w", path, rerr)
	}
	if n < sqliteHeaderMinBytes || string(hdr[:len(sqliteHeaderMagic)]) != sqliteHeaderMagic {
		return false, fmt.Errorf("catalog: %s: not a database: %w", path, ErrForeignCatalog)
	}
	appID := int64(binary.BigEndian.Uint32(hdr[sqliteAppIDOffset:]))
	version := int(binary.BigEndian.Uint32(hdr[sqliteVersionOffset:]))
	switch appID {
	case applicationID:
		if err := checkVersion(version); err != nil {
			return false, fmt.Errorf("catalog: %s: %w", path, err)
		}
		return false, nil
	case 0:
		// A log with content may hold the identity not yet checkpointed into
		// the header; the file has been in use, so a plain probe adds nothing.
		st, serr := os.Stat(path + "-wal")
		probe := openPool(dsnReadOnly(path, serr != nil || st.Size() == 0), nil, 1)
		defer func() { _ = probe.Close() }()
		fresh, _, err = checkIdentity(ctx, probe)
		if err != nil {
			return false, fmt.Errorf("catalog: %s: %w", path, err)
		}
		return fresh, nil
	}
	return false, fmt.Errorf("catalog: %s: %w", path, ErrForeignCatalog)
}

// checkVersion applies the user_version rule of 4.2 to this server's catalog.
func checkVersion(version int) error {
	if version > schemaVersion {
		return fmt.Errorf("%w (schema version %d, this server supports %d)", ErrCatalogNewer, version, schemaVersion)
	}
	if version < schemaVersion {
		return fmt.Errorf("catalog has schema version %d, want %d", version, schemaVersion)
	}
	return nil
}

// checkIdentity applies 4.2 to an open database: this server's id and a
// user_version of at most 1 is a catalog; id 0 and no table is fresh; every
// other file is refused. version is the user_version of a catalog.
func checkIdentity(ctx context.Context, q queryer) (fresh bool, version int, err error) {
	var appID int64
	if err := q.QueryRowContext(ctx, "PRAGMA application_id").Scan(&appID); err != nil {
		return false, 0, fmt.Errorf("read application_id: %w", err)
	}
	switch appID {
	case applicationID:
		if err := q.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return false, 0, fmt.Errorf("read user_version: %w", err)
		}
		return false, version, checkVersion(version)
	case 0:
		var tables int
		if err := q.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%'").Scan(&tables); err != nil {
			return false, 0, fmt.Errorf("inspect unclaimed database: %w", err)
		}
		if tables != 0 {
			return false, 0, ErrForeignCatalog
		}
		return true, 0, nil
	}
	return false, 0, ErrForeignCatalog
}

// createSchema makes a new catalog in one transaction: every store's schema,
// then the identity and the version.
func createSchema(ctx context.Context, pool *sql.DB, schemas []string) error {
	tx, err := pool.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for i, s := range schemas {
		if _, err := tx.ExecContext(ctx, s); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("schema %d: %w", i+1, err)
		}
	}
	for _, stmt := range []string{
		fmt.Sprintf("PRAGMA application_id = %d", applicationID),
		fmt.Sprintf("PRAGMA user_version = %d", schemaVersion),
	} {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

// validateIntegrity is quick_check and foreign_key_check (legacy:
// server/internal/catalog/db.go:735-765).
func validateIntegrity(ctx context.Context, q queryer) error {
	var quick string
	if err := q.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&quick); err != nil {
		return fmt.Errorf("quick_check: %w", err)
	}
	if quick != "ok" {
		return fmt.Errorf("quick_check: %s", quick)
	}
	rs, err := q.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("foreign_key_check: %w", err)
	}
	defer func() { _ = rs.Close() }()
	if rs.Next() {
		var table, parent string
		var rowid, fk any
		if err := rs.Scan(&table, &rowid, &parent, &fk); err != nil {
			return fmt.Errorf("foreign_key_check: %w", err)
		}
		return fmt.Errorf("foreign_key_check: table=%s rowid=%v parent=%s foreign_key=%v", table, rowid, parent, fk)
	}
	return rs.Err()
}
