// Package store is the store of the event unit: the schema of its tables and
// the only writers of them (DESIGN 5.4, 6.3, INV-24). Every transition of the
// persisted machines event-status, event-projection-pipeline,
// event-rebuild-pause and event-rebuild-run is one write transaction of the
// form load, decide (a pure function of internal/event, through its table),
// apply. The writers are the types Events, Pipeline, OwnerState and
// RebuildRuns and the function MarkFactsChanged; every one takes an owner.Scope
// first (INV-07) and returns a db.Write or db.Read, so a later unit composes
// them inside its own transaction by calling the value with its Tx.
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schemas of auth-core (users) and asset-core (assets, media_items), whose
// tables it references.
//
//go:embed schema.sql
var Schema string
