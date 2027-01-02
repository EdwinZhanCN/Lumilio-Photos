// Package store is the store of the sidecar unit: the schema of its four
// tables and the only writers of them (DESIGN 5.4, 6.3). Studio is the only
// writer of studio_edits, the list of the Studio records that hold an edit. Outbox is the only Go
// writer of asset_sidecar_outbox (machine asset-sidecar-outbox), Entries of
// asset_sidecar_entries (asset-sidecar-entry) and Removals of
// asset_sidecar_removals (asset-sidecar-removal); each transition is one write
// transaction of the form load, decide (a pure function of internal/sidecar,
// through its table), apply.
//
// The events no Go caller of this package raises are the followers of this
// schema (6.3 rule A, amendments 231, 236): the asset_sidecar_* triggers queue
// an Asset in the transaction that changes its rating, its liked flag or its
// user tags, and follow the file entries of a Repository, whichever store
// changes the assets, tags, asset_tags and repository_entries rows. The cells
// of those triggers are tested in this package's storage tests through
// assetstoretest (amendment 302).
//
// A read of an Asset's owner takes no scope here, but for the list of edited
// Assets: the tables carry none and the drain, the scan and the sidecar routes
// read them as the pipeline.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core, storage-core (repositories) and asset-core (assets,
// tags, asset_tags, repository_entries), whose tables it references and
// follows.
//
//go:embed schema.sql
var Schema string
