// Package store is the store of the trash unit: the schema of trash_operations
// and trash_retention, their only writers, and the transactions of the trash
// commits and purges (DESIGN 5.4, 6.3).
//
// Operations is the only writer of trash_operations (machines
// trash-assets-operation and restore-assets-operation); Retention is the only
// writer of trash_retention (machine trash-retention). Each transition is one
// write transaction of the form load, decide (a pure function of
// internal/trash, through its table), apply, and the state it decides from is
// derived from the row, never read from a column the machine does not have.
//
// The catalog commits of a Delete and a Restore, the purge and the adoption
// are compositions of this unit over the tables of earlier units (followers.tsv
// rows "(trash commits)", Purge): they call asset/store.Entries, Purge and
// pipeline/store.Bind, event/store.MarkFactsChanged and storage/store.RecordAudit
// with the caller's transaction. Files are never touched here: the unlink of a
// trashed file is the caller's step before a purge.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users) and asset-core (repository_entries), whose
// tables it references.
//
//go:embed schema.sql
var Schema string
