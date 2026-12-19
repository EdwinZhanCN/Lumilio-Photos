// Package db holds what a transaction body can name: the Query and Tx
// capabilities, the Read and Write function types, ErrNoRows, and the column
// value types every store shares (DESIGN 6.2, amendments 402 and 404).
//
// It is interfaces and values only. The catalog implements Query and Tx over
// database/sql; no package outside it names that package.
package db

import (
	"errors"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// ErrNoRows is what Row.Scan reports when the query returned no row. A store
// tests errors.Is(err, db.ErrNoRows): that is the "(no row)" of the state
// tables. The catalog's Row translates the driver's own sentinel to it.
var ErrNoRows = errors.New("db: no rows")

// Row is the result of Query.Row.
type Row interface {
	// Scan copies the columns of the row into dest. It reports ErrNoRows when
	// the query returned no row. A dest that has Scan(src any) error (the
	// column value types of this package) is handed the driver's value as it is.
	Scan(dest ...any) error
}

// Rows is the result of Query.Rows.
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}

// Result is the result of Tx.Exec.
type Result interface {
	RowsAffected() (int64, error)
	LastInsertId() (int64, error)
}

// Query is a SELECT. An argument that has Encode() (any, error) is bound by
// its Encode; the catalog refuses a time.Time argument (use Time).
type Query interface {
	Rows(sql string, args ...any) Rows
	Row(sql string, args ...any) Row
}

// Tx is one write transaction.
type Tx interface {
	Query
	Exec(sql string, args ...any) (Result, error)
	// Now is the instant of this transaction, the same for every call, in
	// UTC and truncated to the microsecond, so an instant written and read
	// back is equal to the one the transaction saw.
	Now() time.Time
	NewID() id.ID
}

// Read is the body of a read: SQL through a Query and nothing else.
type Read[T any] func(q Query) (T, error)

// Write is the body of a write transaction: SQL through a Tx and nothing else.
type Write[T any] func(tx Tx) (T, error)
