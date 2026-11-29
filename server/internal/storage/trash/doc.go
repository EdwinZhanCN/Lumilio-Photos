// Package trash moves deleted Assets' files into their repository's trash
// and back. Delete and Restore journal every move through
// lifecycle_operations (prepared, filesystem_applied, catalog_committed) so a
// crash between a move and its catalog commit is reconciled on startup, and
// each outcome is recorded in lifecycle_audit_events. No file I/O happens
// inside a catalog transaction.
//
// [Service.Delete] preflights the whole selection: offline repositories,
// changed stat tuples or pending hashes, and Assets with neither present nor
// trashed files refuse the request before any move. Already trashed selections
// are idempotent. Same-volume moves never overwrite; failed moves attempt
// rollback. Files live at .lumilio/trash/files/<trash_id>/<name>, with format-1
// JSON sidecars at .lumilio/trash/info/<trash_id>.json.
// [Service.Restore] keeps Asset identity, metadata, and album membership;
// occupied paths get name (restored).ext, then numbered free siblings. A new
// present copy can also reactivate a trashed Asset.
//
// [Service.Recover] reconciles interrupted journals. [Service.RebuildAll] adopts
// sidecar-only files through [server/internal/storage/scan.Scanner.AdoptTrash],
// binding to the repository owner's existing content Asset or a new trashed
// Asset. Rebuild does nothing while a trash/restore journal is open; unreadable
// or newer sidecar formats are reported and left alone.
//
// [Service.Expire], [Service.DeletePermanently], and [Service.Empty] unlink
// trashed files before purging entries; an already absent file is safe to retry.
// [Service.RemoveMissing] purges missing entries without touching files. Purges
// are audited in batches of 256 through [server/internal/lifecycle.PurgeEntriesTx];
// Assets and metadata survive while any entry remains. Offline repositories
// retain their Trash until available for expiry.
//
// A trashed file keeps its asset sidecar at its original path, and Restore
// keeps the facts; a restore to another path moves the sidecar there. A
// purge removes the purged entries' sidecars after its transaction: the
// transaction queues them in asset_sidecar_removals, and the sidecar drain
// ([server/internal/storage/assetsidecar.Drainer]) removes each on its own
// short fail-fast handle, retrying a busy Repository.
//
// Every action touches the disk only inside short Repository handle windows
// and waits for the catalog writer with no handle open, so a maintenance
// barrier never waits behind one. Actions exclude each other through
// in-process claims on the Assets, entries, trash records, and restore
// targets they touch, never through a mutex: a user action that needs a
// claimed key answers busy at once, and expiry, recovery, and rebuild skip
// what another action holds and leave it for their next pass.
package trash
