// Package species is the species capability: the computed species
// predictions of an Asset and the public reference shown beside a species.
//
// [ApplyPredictionsTx] replaces an Asset's predictions inside a caller-owned
// catalog transaction; the commit coordinator calls it when a species
// classification result is applied. [Service] (built by [New]) reads and
// edits predictions through catalog queries.
//
// [ReferenceService] (built by [NewReferenceService]) fetches a
// [Reference] for a [ReferenceQuery] from iNaturalist: the taxon's names, a
// Wikipedia summary, and a reference image with its attribution and
// license. It answers [ErrReferenceNotFound] when no taxon matches. It is
// network I/O and never runs inside a catalog transaction.
package species
