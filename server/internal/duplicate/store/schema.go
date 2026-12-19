package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), storage-core (repositories) and asset-core
// (assets), whose tables it references.
//
//go:embed schema.sql
var Schema string
