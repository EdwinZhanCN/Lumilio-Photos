// Package uploads is the HTTP transport of uploads, registered on Huma
// through [server/internal/api/httpx] and calling
// [server/internal/ingest/upload.Service]: the single-file and batch
// uploads, chunked upload sessions, the content precheck, the upload
// configuration and progress, and the ingest status of accepted uploads,
// read once or streamed as server-sent events.
//
// The uploads read their multipart bodies themselves, as streams
// ([httpx.RequestBody]), without a size or time limit: a batch streams each
// part into staging through a 1 MiB buffer, and the single upload spills
// past 32 MiB to a temporary file. A request is accepted once its file is
// staged and recorded with its ingest receipt; the upload is complete only
// when the receipt is terminal and, for a completed one, its Asset is listed
// in browse. GET /api/v1/assets/batch/operations reports that for the
// caller's own receipts and its stream sends it until each is terminal
// ([httpx.EventStream]).
//
// A target Repository that is unknown is a 404, an invalid ID a 400, and
// one whose upload admission refuses the write a 409; a full volume is a
// 507. A Repository under a maintenance barrier is the retryable
// repository/busy Problem.
package uploads
