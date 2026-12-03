// Package storage is the HTTP transport of [server/internal/storage],
// registered on Huma through [server/internal/api/httpx] ([Register]): the
// upload targets and the administrator storage view, Repository create,
// rename, and detach with their create-target review, the first-run setup
// commands that create or adopt the Primary Repository, verifications, the
// private-recovery inventory, Storage Location detach, Repository
// candidates, native host tasks, and the storage diagnostics, audit log,
// and support bundle. Its request and response types are the OpenAPI
// contract of these operations.
//
// Storage surface: any authenticated user may list upload targets (GET
// /api/v1/storage/targets) without host paths, capacity, or verification
// detail; every other /api/v1/storage route is administrator-only,
// including the storage view, repository and Storage Location lifecycle,
// verifications, candidates, native tasks, and diagnostics. No storage
// endpoint deletes user media; detaching is explicit (detach-impact, then
// detach), and creation selects a registered Storage Location, never a host
// path.
//
// Journaled commands (create, setup, adopt, rename, detach, candidate open
// and resolve, Storage Location detach, native tasks) run under the
// client's Idempotency-Key or a fresh one, and answer with it on success
// and on every refusal past their request validation. A risky create target
// answers storage/confirmation-required with the risks to acknowledge and
// the assessment token that binds them. A storage command's own busy
// refusal is storage/busy; any other read or command that meets a
// maintenance barrier answers the retryable repository/busy Problem.
package storage
