// Package stacks groups Assets into logical media items and presentation
// stacks: RAW/JPEG pairs and edited iterations become one media item, live
// photos pair their still and motion components, and bursts and manual
// selections become stacks.
//
// [Service] (built by [New]) detects stacks for a repository
// ([Service.AutoDetectStacks]), creates and dissolves manual stacks, and
// reads a stack ([StackInfo]) or media item ([MediaItemInfo]) for an Asset.
// The commit coordinator calls the transaction-scoped writer
// [ApplyAutoDetectStacksTx]; [NormalizeMediaItemPrimaryAsset] and
// [NormalizePresentationStack] keep primaries and stacks consistent after
// membership changes.
//
// A component's role in its media item is a [Relation], stored as
// media_item_assets.relation. [InitialRelation] is the one place that derives
// the first relation from file facts (RAW, JPEG, or original); ingest calls it
// when it records extracted metadata, and detection reconciles stored
// relations against it.
//
// Detection groups candidates per owner with
// [server/internal/duplicates.DetectionOwnerKey], so a stack never spans
// owners.
package stacks
