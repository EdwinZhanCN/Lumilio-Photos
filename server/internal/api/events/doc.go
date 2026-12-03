// Package events is the HTTP transport of Events, registered on Huma
// through [server/internal/api/httpx] ([Register]) and calling
// [server/internal/event.Service] and its relation reads.
//
// Every operation is the signed-in owner's: the Event list and its cursor,
// one Event and its ordered Assets (optionally projected to one
// Repository), presentation edits, merge, split, and membership
// corrections, the rebuild request, pause, and status, and the immutable
// share snapshot, which records its share link
// ([server/internal/sharing.ResolvedSnapshotShareService]) in the
// transaction that resolves the Event. Only an administrator may rebuild or
// pause another owner's Events. The Person relation reads under
// /api/v1/people/{id} are registered here too.
//
// A missing Event is 404; a correction the membership constraints refuse,
// a would-be-empty Event, and a paused or stale rebuild are 409.
package events
