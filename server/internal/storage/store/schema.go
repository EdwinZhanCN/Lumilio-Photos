// Package store is the store of the storage unit: the schema of its tables
// and the db.Read and db.Write values that change them. Every transition of a
// persisted machine is one write transaction (DESIGN 6.1) of the form load,
// decide (a pure function of internal/storage, through its table), apply.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schema of auth-core, whose users table it references.
//
//go:embed schema.sql
var Schema string
