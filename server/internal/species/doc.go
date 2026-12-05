// Package species is the species capability: the computed species
// predictions of an Asset and the public reference shown beside a species.
//
// [ApplyPredictionsTx] replaces an Asset's predictions inside a caller-owned
// catalog transaction; the commit coordinator calls it when a species
// classification result is applied. The package has no reader: the Asset
// detail query in [server/internal/assets] loads an Asset's predictions as
// [SpeciesPredictionMeta] values, and the package exports no catalog row.
//
// Predictions exist only for an Asset in a bio album. [ApplyPredictionsTx]
// re-checks membership inside its transaction and writes nothing for an Asset
// that left its last bio album after enrichment read it.
// [DeletePredictionsLeavingBioAlbumTx] and
// [DeletePredictionsOutsideBioAlbumsTx] clear predictions in the same
// transaction as the album change that removes the last bio membership.
//
// [ReferenceService] (built by [NewReferenceService]) fetches a
// [Reference] for a [ReferenceQuery] from iNaturalist: the taxon's names, a
// Wikipedia summary, and a reference image with its attribution and
// license. It answers [ErrReferenceNotFound] when no taxon matches. It is
// network I/O and never runs inside a catalog transaction.
package species
