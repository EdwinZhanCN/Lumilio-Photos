package catalog

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync/atomic"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
)

// readerConns is the size of the reader pool (6.1).
const readerConns = 4

// Reader is a pool of four query-only connections. Nothing that holds only a
// Reader can change the catalog; SQLite refuses the statement.
type Reader struct {
	pool   *sql.DB
	closed atomic.Bool
}

// View runs read in one snapshot. It waits for a connection at most until dl.
func View[T any](r *Reader, dl wait.Deadline, read db.Read[T]) (T, error) {
	var zero T
	if r == nil || r.closed.Load() {
		return zero, ErrStopped
	}
	ctx, cancel := dl.Context()
	defer cancel()
	tx, err := r.pool.BeginTx(ctx, nil)
	if err != nil {
		return zero, waitError(dl, err)
	}
	var open []*rows
	v, err := read(query{ctx: ctx, q: tx, open: &open})
	closeAll(open)
	_ = tx.Rollback()
	if err != nil {
		return zero, waitError(dl, err)
	}
	return v, nil
}

// waitError answers a deadline that ended with its typed error instead of the
// driver's context error; any other error is returned as it is.
func waitError(dl wait.Deadline, err error) error {
	if e := dl.Err(); e != nil && isContextEnd(err) {
		return e
	}
	return err
}

func isContextEnd(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		strings.Contains(err.Error(), "interrupted")
}

func (r *Reader) close() error {
	if r == nil || !r.closed.CompareAndSwap(false, true) {
		return nil
	}
	return r.pool.Close()
}
