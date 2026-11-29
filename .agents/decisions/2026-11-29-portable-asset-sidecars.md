# Decision: Rating, liked and user tags travel with the Repository in per-entry JSON sidecars under `.lumilio/user/assets/`

Status: implemented 2026-11-29. The owner decided the format, the location
and the scope on 2026-10-28. It landed in rc.1 steps SC0–SC4 (#292–#295 and
SC4), which completed and deleted the portable-asset-sidecars plan. It
supersedes the "Lost catalog metadata" row of the
[storage command boundary](2026-10-26-storage-command-boundary.md) record.
It builds on the [repository private layout](2026-10-28-repository-private-layout.md),
which owns the `user/` class and the only path constructors, and on the
[repository access barrier](2026-11-29-repository-access-barrier.md), whose
fail-fast handles the drain opens.

## Problem

A catalog was the only home of a photo's rating, like and the tags a person
added. Losing the catalog, opening a Repository in another installation,
adopting a Primary Repository in setup, or registering a copy kept the
originals, the Trash and the Studio edits, but every Asset came back with no
rating, no like and no user tags. The 10-26 record accepted that: lost
catalog metadata came back only from a compatible backup, and adopt and open
promised nothing portable. These are the facts people make one photo at a
time, so they are the hardest to rebuild by hand.

## Decision

- **Scope.** `assets.rating`, `assets.liked`, and `asset_tags` rows with
  `source = 'user'`, stored by tag name. Lumen, system, BioCLIP and
  zero-shot tags are derived and never stored. Albums, People names, Event
  titles and share links stay catalog-only: they still come back only from a
  compatible backup, and adopt, open and Remove Repository say so. Share
  links are never portable, because they carry access tokens.
- **Format and location.** One Lumilio JSON file per file entry, at
  `.lumilio/user/assets/<entry path>.json`, built only by
  `layout.AssetSidecar` and inverted only by `layout.AssetSidecarEntry`.
  Format 1 is pinned byte for byte (`assetsidecar.Record.Marshal`): the
  content identity (`hash_algorithm`, `content_hash`, `size`), `rating`
  (`null` or 0–5), `liked`, sorted unique `tags`, and `updated_at`, the time
  a person last changed the facts. Readers accept added fields; a new format
  number is only for an incompatible change. There is no owner field: the
  facts apply to whichever Asset the catalog binds to the entry.
- **The catalog is the truth.** A sidecar is written only after the change
  commits and read only when the catalog creates or binds an Asset that has
  no facts of its own (never queued in `asset_sidecar_outbox` and empty
  facts). A record applies only when the entry's proven content equals the
  recorded identity; otherwise it is ignored and later rewritten or removed.
  Otherwise the catalog wins and the next drain overwrites the sidecar.
  Between duplicate entries of one restored Asset the newer `updated_at`
  wins, until a person changes the facts (`restored_revision` fences that
  window; moves and other entry changes keep it open).
- **Change capture is by trigger.** Triggers on `assets` (rating, liked),
  `asset_tags` (user rows) and `tags` (rename) upsert
  `asset_sidecar_outbox` in the writing transaction, stamping `updated_at`.
  Triggers on `repository_entries` requeue the Asset without a new time when
  an entry is bound to it, renamed, changes state, changes content, or is
  rebound. A deleted bound entry (a purge, Remove missing items, a move that
  replaces the row) queues its path, and the path it was published to, in
  `asset_sidecar_removals`; so does an entry rebound to an Asset the catalog
  never queued. A Repository removal deletes those rows with the Repository,
  so the tree it leaves on disk keeps its sidecars for a later open.
- **One writer, the drain.** `assetsidecar.Drainer` is the only code that
  writes or removes sidecars. The catalog scheduler starts one bounded,
  single-flight `asset_sidecar` projection whenever `assetsidecar.Due`
  reports work; it is woken by commits and never polls. A pass reads the
  facts, entries and path holders with no handle open, then opens one
  fail-fast handle per active Repository, writes or removes (removals
  first), and closes it; `AcknowledgeTx` records the outcome in the commit
  coordinator's transaction with no file I/O, fenced by the outbox revision
  and by each removal's `updated_at`. Every write is a temp in `work/tmp`
  plus an atomic rename. A busy Repository defers by 5 s, a failure by 1
  min, and an offline one stays queued, not due, until it is back.
- **Lifecycle.** A present or missing entry carries the sidecar; a missing
  file may come back, so only the deletion of its entry removes it. A
  trashed entry keeps its sidecar until the purge, and restore keeps the
  facts. A move or rename rewrites at the new path and removes the old one.
  New content in place rewrites the sidecar for the new bytes. Reconnect,
  rekey, open, adopt and register-copy carry the tree, because nothing moves
  `user/` (it is the `user` class: keep in place, never automatic, back
  up), and the recovery receipt counts it as the `asset_sidecars` summary,
  never as deletable items.
- **Never delete without proof; no sweep.** The drain removes only a path
  the catalog proves it published and then gave up (a removal row, a
  rename's old path, an Asset whose facts became empty). It leaves a path
  that another entry holds: a pending-hash or trashed entry, or a present
  entry of a queued Asset; and a missing entry does not write over a path a
  live or trashed entry has taken. A sidecar no entry ever published, such
  as one copied in by hand or left by an earlier catalog, stays until an
  entry at its path is drained.
- **Typed skips, never truncation.** A name in the sidecar path over 255
  UTF-8 bytes (`layout.MaxNameBytes`, which every supported volume holds) is
  `sidecar_name_too_long`, retried only when the path changes. A directory
  or other non-file at the sidecar path, or a file where a parent belongs,
  is `sidecar_path_obstructed`, retried on the next drain; Lumilio never
  removes what holds the path. Both are recorded per entry in
  `asset_sidecar_entries`, and the facts stay in the catalog. Only names
  bind: `RepositoryFS` opens one name at a time, so no total path limit
  applies.
- **Recovery.** A torn sidecar temp is quarantined at start like any dead
  `work/` file and listed in the Recovery inventory as the `temp` class,
  "Interrupted write", deletable and exportable; nothing reads it.

## Validation

- **Package tests.** `storage/scan` and `storage/trash` cover each lifecycle
  case: move, new duplicate, missing and back, new content in place, rebind,
  Trash and restore, a restore to a sibling path, and every purge.
  `storage/assetsidecar` covers the drain: held paths, deferral, skips,
  fences, and concurrent passes under `-race`. `catalog/repo` runs every
  facts write path through the triggers.
- **Server journeys (`server/app`).**
  - `TestFreshCatalogOpenRestoresRatingLikedAndUserTags`: open into a fresh
    catalog.
  - `TestARegisteredCopyCarriesItsSidecarTree`: register-copy.
  - `TestMovedRegularRepositoryReconnectsThroughTheNativeTask`: reconnect.
  - `TestLeftoverPrimaryIsAdoptedDuringSetup`: setup adopt.
  - `TestVolumeReconnectAcrossFilesystemImages`: rekey; needs the
    filesystem-image fixtures.
- **Browser E2E, the `storage-recovery` slice**
  (`web/e2e/specs/storage-recovery.spec.ts`). Both journeys set a rating, a
  like and user tags through the API and wait for the sidecar file in the
  container before the catalog loses them.
  - Remove from Lumilio, then Open Existing Repository: the inherited
    trashed Asset has the same facts, and keeps them after restore.
  - A reinstall that adopts the Primary Repository: the adopt receipt
    counts the sidecars, and the kept and the trashed Asset both have the
    same facts in the new catalog, also after restore.
- **Repository removal** queues one removal row per bound entry. The rows
  then cascade away with the Repository in the same transaction. The purge
  runs through the shared lifecycle path before the Repository row is
  deleted, so a trigger cannot tell this purge from any other without a
  removal marker in the schema. The extra insert per entry is the same
  order of work as the purge itself.

## Alternatives considered

- **Standard XMP next to the original.** Rejected by the owner: it writes
  into the user's folders, collides with Lightroom (`IMG.xmp`) and darktable
  (`IMG.jpg.xmp`) sidecars, needs conflict detection and a choice UI, and
  maps Lumilio's fields lossily. A one-way XMP export can be proposed on its
  own.
- **A file keyed by content hash.** Rejected: a person cannot find it, and
  two paths with the same bytes would share one file.
- **One manifest per Repository.** Rejected: every change rewrites one large
  file, and corrupting it loses everything.
- **Enqueueing from service methods.** Rejected: bulk updates, the liked
  toggle, scan carry-overs, duplicate merges and Agent effects bypass the
  single-asset methods; triggers see every write path.
- **The catalog's `content_id` as the binding.** Rejected: it is a fresh
  UUID per catalog, so no other catalog could prove a match; the hash triple
  can.
- **Remove a missing entry's sidecar** (the SC2 behavior). Rejected in SC4:
  a missing file often comes back (an unplugged drive), and a fresh catalog
  opening the folder while it is away would otherwise lose its facts. Only
  the deletion of the entry, which a person or a purge decides, removes it.
- **A purge deletes the sidecar itself, inside or right after its
  transaction.** Rejected: file I/O inside a catalog transaction breaks the
  access barrier, and a second writer would race the drain's directory
  pruning. The purge's transaction queues the path by trigger, and the
  single writer removes it on a short handle after the commit, retrying on
  busy.
- **A periodic orphan sweep** of `user/assets/` against the catalog.
  Rejected: an unknown sidecar may belong to a file that is offline,
  unproven, or about to be opened into another catalog, and the catalog
  cannot prove it is garbage. A sidecar that no entry mirrors costs a few
  hundred bytes; deleting a person's facts is not recoverable.
- **Remove the sidecars of a removed Repository.** Rejected: removal is
  registration-only so the folder can be opened again, and the sidecars are
  what lets that open restore the facts.
- **Make Albums, People and Events portable in the same change.** Deferred:
  each is a grouping across files with its own identity and merge rules and
  needs its own owner decision.
