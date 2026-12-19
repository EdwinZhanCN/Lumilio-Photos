package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schema of receipt (catalog_operation_receipts), whose rows it follows.
//
//go:embed schema.sql
var Schema string
