// Package store is the store of the receipt unit: the schema of its table and
// the only writer of it. Every transition of the persisted machine
// operation-receipt is one write transaction (DESIGN 6.1) of the form load,
// decide (a pure function of internal/receipt, through its table), apply.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open at the batch
// of the receipt unit; it references no other table.
//
//go:embed schema.sql
var Schema string
