// Package assetsidecar owns the portable asset sidecar: the format-1 JSON file
// at .lumilio/user/assets/<entry path>.json that carries one media entry's
// rating, liked flag, and user tags inside its Repository, so a catalog that
// creates the entry's Asset again can restore them.
//
// [Record] is the format: the entry's content identity, its [Facts], and the
// time the facts last changed. [Record.Marshal] writes canonical bytes, so a
// repeated write of the same facts rewrites the same file; [Parse] reads
// format 1, including fields a later build adds, and refuses any other format
// with [ErrFormat]. There is no owner field: the facts apply to whichever
// Asset the catalog binds to the entry.
//
// Every read and write goes through a [server/internal/storage.RepositoryFS]
// and never through a host path. [Write] marshals first, then publishes
// through [server/internal/storage.RepositoryFS.WritePrivateFileAtomic]: a
// temporary under work/tmp, then an atomic rename onto the sidecar path. A
// crash leaves the previous sidecar or none, and the torn temporary in work/,
// which startup recovery moves under a receipt; a reader never sees it,
// because nothing reads work/ as a sidecar. [Delete] removes the file and
// then every directory it emptied. Neither waits on anything, so a caller
// opens its handle, writes, and closes it, outside any catalog transaction.
//
// An entry whose sidecar cannot be written is a typed [Skip], never an error
// to retry and never a truncation:
//   - [SkipNameTooLong]: a name in the sidecar path is longer than
//     [server/internal/storage/layout.MaxNameBytes]
//     ([server/internal/storage/layout.ErrAssetSidecarUnrepresentable]). It
//     depends only on the path.
//   - [SkipPathObstructed]: a directory or another non-file holds the sidecar
//     path, or a file holds one of its parent directories; on a
//     case-insensitive volume any spelling of the name collides. The writer
//     never removes or renames what holds the path.
//
// [Read] applies the "proven content or nothing" rule: it returns a record
// only when the caller's [Content] equals the one the sidecar was written for,
// and otherwise [ErrContentMismatch]; an entry without a sidecar file is
// [ErrNoSidecar]. Choosing between entries of one Asset that disagree (the
// newer UpdatedAt wins) is the caller's.
//
// The catalog queues an Asset in asset_sidecar_outbox, by trigger, in the
// transaction of any change to its rating, liked flag, or user tags, and
// stamps the time of that change; it is the sidecar's UpdatedAt. A
// [Drainer] publishes the queue at least once. [Due] tells the catalog
// scheduler whether a pass has work; [Drainer.Publish] runs one bounded
// pass: it reads each Asset's facts, outbox revision, and entries with no
// handle open, then for each active Repository opens one fail-fast handle,
// writes the facts to every present entry not yet at that revision (removing
// the sidecar of a missing entry, the one a rename left behind, and every
// sidecar of an Asset whose facts are empty), and closes the handle. Passes
// never overlap. [AcknowledgeTx] then records the pass in the commit
// coordinator's writer transaction: each reached entry, with its typed
// [Skip], in asset_sidecar_entries, and the Asset as published only when
// every entry holds the revision that is still current. A busy or failing
// Repository defers the Asset by [BusyRetry] or [FailureRetry]; one that is
// not active leaves it queued, not due, until it is.
package assetsidecar
