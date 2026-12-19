// Package store is the store of the search unit: the schema of its tables and
// the only writers of them (DESIGN 5.4, 6.3). Reindex is the only writer of
// asset_reindex_requests, OCROutbox of ocr_index_outbox and ocr_index_metadata,
// OCRPass of ocr_projection_pipeline_state and VectorIndex of
// semantic_vector_index_state; the transitions of their machines are each one
// write transaction of the form load, decide (a pure function of
// internal/search, through its table), apply. OCRResults writes the OCR facts
// and Embeddings the vectors, spaces and scores, and both raise the machines'
// events in the transaction that changes the fact.
//
// A store that reads an Asset's owner takes an owner.Scope first (INV-07). The
// relational filters of an aggregate search (albums, people, tags, dates,
// places) read tables of units built after this one, so their SQL belongs to
// search/compose; the reads here are the ones that need no more than the
// tables of this unit and of asset-core.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users), storage-core (repositories), receipt
// (catalog_operation_receipts) and asset-core (assets), whose tables it
// references and follows.
//
//go:embed schema.sql
var Schema string
