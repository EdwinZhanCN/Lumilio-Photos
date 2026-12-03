// Package assets owns Assets as the user sees them: reading and browsing them,
// their user metadata (rating, liked, description, tags, albums), Delete and
// Restore through the repository trash, folder and tag summaries, the
// featured-photo selection, and library search orchestration.
//
// [Service] (built by [New]) is the asset API behind the HTTP handlers and
// the Agent. It answers its own types, never catalog rows: an [Asset] as the
// library shows it, a [Tag], and a thumbnail's [ThumbnailFile]; unexported
// mappers build them from the rows. It serves queries
// ([QueryAssetsParams]), browse items that group components into media
// items and stacks ([BrowseQueryResult]), and search
// ([SearchAssetsParams]), which fuses the retrievers in
// [server/internal/search] and degrades to non-semantic results when
// semantic search is unavailable. [Service.QueryBrowseItems] honours an
// [AssetSetSource], the snapshot scope that pins and share links reuse.
// [BindAssetTrash] installs the repository trash once it exists.
// [Service.GetAssetDetail] decodes an Asset's relation aggregates into an
// [AssetDetail], and [Service.Availability] and [Service.DeleteImpact] read
// lifecycle facts from the catalog without filesystem I/O.
// [Reprocessor] requests pipeline stages for an Asset under a reprocess
// receipt. Albums live in [server/internal/assets/albums] and the library
// statistics in [server/internal/assets/stats].
// [SelectFeaturedPhotos] picks the home page's featured photos.
//
// Asynchronous results reach the catalog only through the commit
// coordinator, which calls the transaction-scoped writers
// [ApplyAssetActivationTx] and [ApplyAssetExtractedMetadataTx].
//
// The service reads through catalog readers and writes through named catalog
// transactions. It never touches repository paths directly and never runs
// filesystem, media, or network work inside a write transaction.
//
// Metadata re-extraction preserves descriptions marked description_edited,
// including an empty user edit; otherwise captions follow the file. See
// preserveSpecificMetadataDescription.
package assets
