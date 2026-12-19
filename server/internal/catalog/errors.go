package catalog

import (
	"errors"
	"fmt"

	"github.com/mattn/go-sqlite3"

	"lumilio.dev/server/internal/catalog/states"
)

// The answers of a writer that cannot take a submission (commit-coordinator,
// DESIGN 6.1): never started, or stopping or stopped.
var (
	ErrNotRunning = states.ErrNotRunning
	ErrStopped    = states.ErrStopped
)

// The refusals of the identity of a catalog file (DESIGN 4.2).
var (
	// ErrForeignCatalog: the file is not this server's catalog. Every foreign
	// application_id (the old server's included) and a file with tables and no
	// application_id are refused with this one message, which names A3 (U8).
	ErrForeignCatalog = errors.New("this database file is not a catalog of this server: " +
		"the old server's catalogs and unrecognised databases are never read or changed (A3); " +
		"move the file aside and restart to create a new catalog, and adopt the existing Repository through setup")
	// ErrCatalogNewer: the file was written by a newer server.
	ErrCatalogNewer = errors.New("catalog was written by a newer server than this one")
)

// ErrLockHeld: another process holds the catalog's process lock (4.3, INV-67).
var ErrLockHeld = errors.New("catalog is owned by another process (another server may be running on this catalog)")

// PanicError is what a submission is answered when its body panicked: the
// transaction was rolled back and the writer goes on.
type PanicError struct{ Value any }

func (e *PanicError) Error() string {
	return fmt.Sprintf("catalog: transaction body panicked: %v", e.Value)
}

// IsUniqueViolation reports whether err is SQLite rejecting a row because it
// repeats a UNIQUE or PRIMARY KEY value, so callers above the catalog can tell
// a lost race from a failure without importing the driver.
func IsUniqueViolation(err error) bool {
	var se sqlite3.Error
	if !errors.As(err, &se) {
		return false
	}
	return se.ExtendedCode == sqlite3.ErrConstraintUnique || se.ExtendedCode == sqlite3.ErrConstraintPrimaryKey
}
