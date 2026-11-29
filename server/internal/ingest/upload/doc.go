// Package upload implements the HTTP upload wire protocol for batch and
// chunked transfers.
//
// Multipart field names encode the session and chunk position
// ([GenerateSingleFieldName], [GenerateChunkFieldName], [ParseFileField]).
// [SessionManager] tracks in-flight chunked sessions per user and repository,
// and [ChunkMerger] assembles received chunks into a repository staging file
// before the sourcing pipeline takes over. [StagePart] streams each part
// through a [server/internal/ingest/sourcing.StagingWriter], and
// [SessionManager] persists manifests after releasing its mutex, so neither
// holds a Repository handle while it waits for the client.
package upload
