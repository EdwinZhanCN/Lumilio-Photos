// Package store is the store of the scan unit: the schema of repository_scans,
// its only writer, and the transactions of the scan's commits (DESIGN 5.4,
// 6.3).
//
// Scans is the only writer of repository_scans (machine repository-scan). Each
// transition is one write transaction of the form load, decide (a pure
// function of internal/scan, through its table), apply; a path that writes
// nothing (a queued scan that is not due) still goes through the table.
//
// The commits of a walk and of a known-content bind are compositions of this
// unit over the tables of earlier units (followers.tsv rows "(scan commit)",
// "(materialize)"): they call asset/store.Entries, pipeline/store.Bind
// and upload/store.StagingCommits with the caller's transaction. Files are
// never touched here: the listing, the probes of absence and the hashing are
// the caller's steps before the transaction. A scan is keyed by its Repository and has no owner,
// so Scans takes no owner.Scope; the commit that binds an Asset takes one.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schema of storage-core (repositories), whose table it references.
//
//go:embed schema.sql
var Schema string
