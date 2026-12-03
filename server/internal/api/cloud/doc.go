// Package cloud is the HTTP transport of cloud import, registered on Huma
// through [server/internal/api/httpx] ([Register]) and calling
// [server/internal/ingest/cloud.CloudSyncService]: provider descriptors,
// user-owned credentials and their challenges, import runs, and the
// administrator-only Repository cloud sources and imports.
//
// Credentials and runs belong to their owner; another user's is a 403, and
// an administrator reaches every one. Calls that authenticate with the
// provider are bounded to 30 seconds. A Repository that cannot take an
// import (offline, read-only, paused, low on space, or needing recovery)
// is a 409, and one under a maintenance barrier the retryable
// repository/busy Problem.
package cloud
