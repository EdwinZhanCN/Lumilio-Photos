// Package store is the store of the setup unit: the schema of its one table
// and the db.Read and db.Write values that change it. The persisted machine
// bootstrap-phase is written by two transitions, StartupReconcile and
// PrimaryCreated (amendment 506), each one write transaction (DESIGN 6.1) of
// the form load, decide (the table), apply.
package store

import _ "embed"

// Schema is the schema.sql of this store. It references no table of another
// unit.
//
//go:embed schema.sql
var Schema string
