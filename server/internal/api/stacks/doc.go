// Package stacks is the HTTP transport of logical media items and
// presentation stacks, registered on Huma through
// [server/internal/api/httpx] and calling
// [server/internal/stacks.Service].
//
// An Asset's stack and media item are readable without a session when the
// Asset has no owner; otherwise the caller must be its owner or an
// administrator, which [server/internal/api/httpx.OwnerScope] also applies to
// the stack's members. Creating a manual stack checks every Asset the same
// way, and removing an Asset from its stack needs a session. Detecting
// stacks across a repository is for an administrator.
package stacks
