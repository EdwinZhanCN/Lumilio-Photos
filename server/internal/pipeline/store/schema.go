// Package store is the store of the pipeline unit: the schema of its four
// tables and the only writers of them (DESIGN 5.4, 6.3). Stages is the only Go
// writer of asset_pipeline_state, asset_pipeline_failures and
// asset_pipeline_receipt_stages (machine asset-pipeline-stage) and Thumbnails
// of thumbnails; each transition is one write transaction of the form load,
// decide (a pure function of internal/pipeline, through its table), apply, and
// the state it decides from is derived from the rows and the transaction's
// instant, never read from a column.
//
// Three package functions are the wrappers of DESIGN 6.3 rule B: Bind is
// asset/store.Bind and the activation of the Asset it bound, RequestStages is
// the one statement that makes a stage pending and sets the status, and
// Acknowledge is the one statement that applies or ends a stage, sets the
// status and settles the receipts waiting for it (followers.tsv, amendments
// 233, 305). A purge of an Asset (E7) is the follower of this schema: the
// foreign keys delete the stage rows, the failure, the links and the
// thumbnails, whichever store deletes the Asset.
//
// No row has an owner column: the stage rows belong to the Asset and the
// pipeline reads them as the pipeline.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core, storage-core (repositories), receipt
// (catalog_operation_receipts) and asset-core (assets, content_objects),
// whose tables it references. Acknowledge also reads search/store's
// asset_reindex_requests (a reindex receipt waits while its request is paging,
// amendment 444), so a catalog that acknowledges has the search schema too.
//
//go:embed schema.sql
var Schema string
