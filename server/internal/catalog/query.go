package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
)

// queryer is what *sql.DB, *sql.Conn and *sql.Tx share.
type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// bind prepares statement arguments (6.2): an argument with Encode() is bound
// by it, a time.Time is refused (an instant is bound only as a db.Time, so it
// has one encoding), and an id.ID is bound as its text.
func bind(args []any) ([]any, error) {
	out := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case interface{ Encode() (any, error) }:
			e, err := v.Encode()
			if err != nil {
				return nil, fmt.Errorf("catalog: argument %d: %w", i+1, err)
			}
			out[i] = e
		case time.Time, *time.Time:
			return nil, fmt.Errorf("catalog: argument %d is a time.Time: bind an instant as db.Time", i+1)
		case id.ID:
			// TODO(port): the design does not say how an id.ID argument is bound; its one text form.
			out[i] = v.String()
		default:
			out[i] = a
		}
	}
	return out, nil
}

// idDest scans a TEXT identifier into an id.ID.
type idDest struct{ p *id.ID }

func (d idDest) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		// TODO(port): a NULL scanned into an id.ID is the zero ID; the design does not say.
		*d.p = id.ID{}
		return nil
	case string:
		x, err := id.Parse(v)
		if err != nil {
			return err
		}
		*d.p = x
		return nil
	case []byte:
		x, err := id.Parse(string(v))
		if err != nil {
			return err
		}
		*d.p = x
		return nil
	}
	return fmt.Errorf("catalog: cannot scan %T into an id.ID", src)
}

func adapt(dest []any) []any {
	out := make([]any, len(dest))
	for i, d := range dest {
		if p, ok := d.(*id.ID); ok {
			out[i] = idDest{p}
			continue
		}
		out[i] = d
	}
	return out
}

// query implements db.Query over a connection or a transaction, with the
// context of the call that owns it.
type query struct {
	ctx context.Context
	q   queryer
	// open collects the Rows handed out, so the owner can close what a body left open.
	open *[]*rows
}

func (q query) Rows(stmt string, args ...any) db.Rows {
	bound, err := bind(args)
	if err != nil {
		return &rows{err: err}
	}
	r, err := q.q.QueryContext(q.ctx, stmt, bound...) //nolint:rowserrcheck // Err is checked by the caller through the wrapper
	if err != nil {
		return &rows{err: err}
	}
	rs := &rows{r: r}
	if q.open != nil {
		*q.open = append(*q.open, rs)
	}
	return rs
}

func (q query) Row(stmt string, args ...any) db.Row {
	bound, err := bind(args)
	if err != nil {
		return row{err: err}
	}
	return row{r: q.q.QueryRowContext(q.ctx, stmt, bound...)}
}

type row struct {
	r   *sql.Row
	err error
}

// Scan translates the driver's no-row sentinel to db.ErrNoRows and returns
// every other error as it is (6.2, amendment 402).
func (r row) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	err := r.r.Scan(adapt(dest)...)
	if errors.Is(err, sql.ErrNoRows) {
		return db.ErrNoRows
	}
	return err
}

type rows struct {
	r   *sql.Rows
	err error
}

func (r *rows) Next() bool {
	if r.r == nil {
		return false
	}
	return r.r.Next()
}

func (r *rows) Scan(dest ...any) error {
	if r.r == nil {
		return r.err
	}
	return r.r.Scan(adapt(dest)...)
}

func (r *rows) Err() error {
	if r.r == nil {
		return r.err
	}
	return r.r.Err()
}

func (r *rows) Close() error {
	if r.r == nil {
		return nil
	}
	return r.r.Close()
}

func closeAll(open []*rows) {
	for _, r := range open {
		_ = r.Close()
	}
}
