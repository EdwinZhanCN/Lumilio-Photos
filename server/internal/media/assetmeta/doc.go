// Package assetmeta is the vocabulary of an Asset's media: its [AssetType]
// (photo, video, audio) and the per-type metadata extraction produces
// ([PhotoSpecificMetadata], [VideoSpecificMetadata],
// [AudioSpecificMetadata]) plus the [CommonMetadata] that lands in indexed
// columns. [SpecificMetadata] is the assets.specific_metadata column: JSON
// stored as TEXT and decoded by type with [SpecificMetadata.UnmarshalByType].
// [StackKind] says why Assets were grouped into a stack (a camera burst or
// the user's choice).
//
// It is a leaf: it imports no other server package, so media extraction
// (server/internal/media/exif, server/internal/media/file), the sqlc rows in
// [server/internal/catalog/repo], and the capabilities above (assets,
// stacks, music, the Agent) share one definition without a cycle. The JSON
// shapes are persisted and part of the HTTP contract; a field change is a
// contract change.
package assetmeta
