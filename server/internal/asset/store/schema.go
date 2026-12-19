// Package store is the store of the asset unit: the schema of its tables and
// the only writers of them (DESIGN 5.4, 6.3). Assets, entries, media items,
// tags and avatars are changed through the types and functions here; the
// functions that take a db.Tx run inside the caller's transaction, which is
// how a later unit composes them with its own rows.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users) and storage-core (repositories), whose tables
// it references.
//
//go:embed schema.sql
var Schema string
