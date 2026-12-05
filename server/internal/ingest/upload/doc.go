// Package upload accepts uploads into Repository staging: the batch and
// chunked transfer protocol, and the [Service] the upload operations call.
//
// [Service] resolves and admits the target Repository, stages and hashes the
// bytes, and records each staged file with its pending ingest receipt in one
// catalog transaction; the ingest is background work. It also answers the
// content precheck and reads the ingest receipts an owner's uploads made
// ([Service.OperationStatuses]): an upload reads as completed only once its
// Asset is on the browse wall, not merely ingested.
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
