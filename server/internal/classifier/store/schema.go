// Package store is the store of the classifier unit: the schema of
// classifier_definitions and its one writer type, Definitions (DESIGN 6.3, 12
// "The zero-shot tags", amendment 565), and the read of the stored search
// vectors the admin's preview scores. The table has no machine, so its one
// write is a whole replacement of the prototype columns, with no decision.
package store

import _ "embed"

// Schema is the schema.sql of this store. It references no other table, so
// it may be handed to catalog.Open after any of the earlier schemas; the
// preview's read joins the search vectors and the Assets of search-core and
// asset-core.
//
//go:embed schema.sql
var Schema string
