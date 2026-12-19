// Package store is the store of the species unit: the schema of
// species_predictions and its full-text index, and the only writer of them
// (DESIGN 5.4, 6.3). The two writes, ApplyPredictions and ClearPredictions, are
// the calls the later units compose into their own transactions with their tx
// (pipeline/compose.ApplyEnrichment calls the first; album/store the second);
// none opens a transaction of its own (amendment 459).
package store

import _ "embed"

// Schema is the schema.sql of this store, handed to catalog.Open after the
// schema of asset-core (assets), whose table it references. The store's
// statements name only species_predictions (and its index); album membership
// is read by the callers named above (amendment 459).
//
//go:embed schema.sql
var Schema string
