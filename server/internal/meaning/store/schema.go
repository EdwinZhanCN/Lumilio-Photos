// Package store is the store of the meaning unit: the map of meaning of each
// owner, written by its one type, Maps.
package store

import _ "embed"

// Schema is the schema.sql of this store. It references the tables of the auth,
// asset and search units, and its reads join those of people and species, so it
// is handed to catalog.Open after them.
//
//go:embed schema.sql
var Schema string
