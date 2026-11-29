# Portable asset sidecars: rating, liked, and user tags travel with the Repository

Status: active, created 2026-10-28. Phase 0 (SC0) is done (2026-11-29, #292): the
fresh-catalog loss test and the sidecar name-limit rule landed, and the
classification check found one gap for SC1 (see the Phase 0 results). Phase 1
(SC1) is done (2026-11-29, #293): the `storage/assetsidecar` package, the inverse
path parser, the typed skips, and the mirror as a private-state class summary
(see the Phase 1 results). Phase 2 (SC2) is done (2026-11-29, #294): the outbox
and its triggers in the baseline, and the commit-woken drain (see the Phase 2
results). Phase 3 (SC3) is done (2026-11-29, #295): every path that creates an
Asset for an entry restores a proven sidecar, and the Phase 0 test is
inverted into the acceptance test (see the Phase 3 results). Next step: SC4.
The owner decided the
format, the location, and the first-phase scope on 2026-10-28 (see
Decisions). It runs as steps SC0–SC4 of
[rc1-sequence.md](rc1-sequence.md). These come after the
[repository layout](../../../.agents/decisions/2026-10-28-repository-private-layout.md) plan, which creates the
`user/assets/` class and the only path constructors, and after the
repository access plan (completed 2026-11-29; see the
[repository access barrier](../../../.agents/decisions/2026-11-29-repository-access-barrier.md) decision), whose
fail-fast handles the drain uses. It lands before the
rc.1 tag ([rc-release.md](rc-release.md)). This plan revises one row of the
[storage command boundary](../../../.agents/decisions/2026-10-26-storage-command-boundary.md)
record. That row says lost catalog metadata returns only from a compatible
backup and that Lumilio promises nothing portable. After this plan, rating,
liked, and user tags become portable. Albums, People, Event names, and share
links still return only from a backup.

Goal: each asset's rating, liked flag, and user-added tags are written into
its Repository. They come back when a catalog creates that asset again, in
three cases:

- after the catalog is lost;
- when the Repository is opened or adopted by another install;
- when a copy of the Repository is registered.

This is not interoperability with other photo software, not two-way sync, and
not a second source of truth.

## Non-goals

- **XMP.** Lumilio does not read or write `.xmp` files and does not exchange
  data with Lightroom, darktable, or digiKam. A one-way XMP export can be
  proposed later on its own.
- **Other user data.** Albums, People names, Event titles, and music track
  overrides are candidates for a later phase, each needing its own owner
  decision. Share links are never portable, because they carry access tokens.
- **Read-only Repositories.** These are not supported
  ([writable storage](../../../.agents/decisions/2026-10-28-repositories-require-writable-storage.md)).
  A sidecar that cannot be written stays queued and is retried; it is never
  redirected to another location.
- **External edits.** Lumilio does not resolve sidecars edited by hand or by
  other software. They are Lumilio's private files under `.lumilio/`.

## Fixed contracts

- **The catalog is the truth.** A sidecar is written only after the catalog
  change commits. It is read only when the catalog creates an asset for an
  entry and holds no user facts for that asset. Once the asset exists, the
  catalog wins, and the next drain overwrites the sidecar.
- **Layout.** Each file entry has one sidecar,
  `.lumilio/user/assets/<entry path>.json`, which mirrors the entry's
  repository-relative path. It is built only by `layout.AssetSidecar`. Studio
  records live beside it in `user/studio/`.
- **Content is bound to bytes.** A sidecar records the entry's `content_id`:
  its portable content identity (hash algorithm, full hash, and size), because
  the catalog's `content_id` column is a per-catalog UUID (see the Phase 1
  results). A reader applies it only when the content hash proves the match, the same
  rule as "proven content hash, size and source or nothing" for Studio in
  the storage command boundary record. A sidecar left over from a replaced
  file is ignored and is later rewritten or removed.
- **No owner field.** `repository_entries.asset_id` maps an entry to exactly
  one asset, and that asset has one owner. On read, the facts apply to
  whichever asset the catalog creates for the entry.
- **No write inside a catalog transaction, and no handle held across a
  wait.** These rules come from the
  [repository access barrier](../../../.agents/decisions/2026-11-29-repository-access-barrier.md) decision. Each write
  is a temp file plus an atomic rename inside the Repository.
- **Readers accept added fields.** Format 1 readers tolerate new fields, the
  same rule as the Trash sidecar (`trash.ParseSidecar`). A new format number
  is needed only for an incompatible change.

## Decisions (frozen 2026-10-28; extract at completion)

- **Format and location (owner):** Lumilio JSON in a path mirror under
  `.lumilio/user/assets/`, the `user` class of
  [repository layout](../../../.agents/decisions/2026-10-28-repository-private-layout.md). Rejected alternatives:
  - *Standard XMP next to the original.* It writes into the user's folders
    and collides with other software's sidecars (Lightroom writes
    `IMG.xmp`, darktable writes `IMG.jpg.xmp`). It needs Lightroom-style
    conflict detection and a choice UI, and Lumilio-specific fields map
    lossily.
  - *A file keyed by content hash.* A person cannot find it, and duplicate
    files at two paths would share one file.
  - *One manifest per Repository.* Every change rewrites one large file, and
    corrupting it loses everything.
- **Scope (owner):** `assets.rating`, `assets.liked`, and `asset_tags` rows
  with `source = 'user'`, stored by tag name. AI, system, BioCLIP, and
  zero-shot tags are derived data and are never stored.
- **Change capture uses catalog triggers.** In the same transaction as the
  change, triggers on `assets` (updates of `rating` and `liked`) and on
  `asset_tags` (inserts and deletes where `source = 'user'`) upsert
  `asset_sidecar_outbox(asset_id, revision)`. These writes come from at least
  eight query paths in `assets_00.sql`, `duplicates.sql`, and
  `repository_scan_index.sql`:
  - single and bulk rating and liked updates;
  - the liked toggle;
  - the rating carry-over in the scan index;
  - adding and removing tags;
  - duplicate-group merges.

  Enqueueing from service methods was rejected, because bulk, toggle, scan,
  and Agent paths already bypass the single-asset methods.
- **The drain follows the OCR index outbox.** It is woken from committed
  mutations and does not poll
  ([OCR outbox drain](../../../.agents/decisions/2026-08-17-ocr-index-outbox-drain-scheduling.md)).
  It is bounded, at least once, and idempotent: a repeated pass rewrites the
  same bytes. One pass writes the current facts to every present entry of the asset. It
  removes the sidecar of an entry that is gone and of an asset whose facts
  are now empty. While the Repository is offline or not writable, the row
  stays queued.
- **Duplicate entries.** Two paths with the same content share one asset, and
  each path gets the same facts. If they disagree on read, the newer
  `updated_at` wins.

## Execution phases

### Phase 0 — Lock the failures and the facts

- Add a storage test: open a Repository into a fresh catalog, and its assets
  lose rating, liked, and user tags. It records today's behavior, and Phase 3
  inverts it into the acceptance test.
- Classification is settled by the repository layout. Everything under `user/` is the
  `user` class: kept in place and reassociated only on proven content.
  Recovery, reconnect, and register-copy therefore preserve the mirror
  without a rule of their own.
- Path limits: the mirror adds a `.lumilio/user/assets/` prefix and a
  `.json` suffix. Check this against the volume rules
  ([volume semantics](../../../.agents/decisions/2026-10-26-repository-volume-semantics.md)):
  the 255-byte name limit and Windows path length. Decide the behavior when a
  mirror path cannot exist: skip the entry with a recorded reason, never
  truncate.

**Phase 0 results (SC0, 2026-11-29, #292).**

- **The loss test** is
  `server/app.TestFreshCatalogOpenLosesRatingLikedAndUserTags`
  (`server/app/portable_facts_acceptance_test.go`). It is a black-box test,
  because the journey crosses storage open, the initial scan, ingest, and
  the asset reads, and no package below `server/app` owns all of them.
  - Steps: upload one file into a regular Repository, set rating 4, liked,
    and two user tags, and stop the Server. Move the folder into a fresh
    install's Default Storage Location and open it the way the Storage page
    does (`POST /api/v1/storage/assessments`, then
    `POST /api/v1/storage/candidates/open`). Wait until the scan has created
    the Asset with the same content hash.
  - Today it asserts that the facts are empty, so it passes.
  - SC3 inverts it: rename it
    `TestFreshCatalogOpenRestoresRatingLikedAndUserTags` and change
    `want := portableFacts{}` to `want := set`.
- **Classification holds, with one gap in the recovery receipt.**
  - What already exists:
    - `layout.Policies` gives `user` the policies `KeepInPlace`,
      `NeverAutomatic`, and `BackupInclude`.
    - `layout.AssetSidecar` and `layout.AssetSidecarDir` exist (RL1).
    - `layout.Init` creates `user/assets/`, and `layout.Validate` checks it.
  - What each journey does with `.lumilio/`:
    - Open, setup adopt, and register-copy run `planPrivatePreservation`,
      which moves only `work/` files.
    - Reconnect and rekey do not touch `.lumilio/`. `layout.Init` keeps
      existing contents.
    - Startup recovery, the artifact cleaner, log rotation, and Trash each
      remove files only in their own class.

    So the mirror's bytes survive every journey without a rule of their own.
  - The gap: `planPrivatePreservation` lists every `user/` file that is not
    a Studio record as one `unknown` receipt item. The list stops at 2000
    items and counts the rest in `items_truncated`. The recovery service
    then offers `delete` for each of these items, and the setup review
    counts them as unknown files. SC1 fixes this (see below).
- **Path limits: decision.**
  - *Only names bind.* All Repository I/O goes through `RepositoryFS`. Its
    `os.Root` opens the root with an extended-length path, then opens one
    name at a time relative to a directory handle (`openat`; on Windows,
    `NtCreateFile` relative to the parent). So no total path limit applies
    to Lumilio: not Windows `MAX_PATH` (260) and not Linux `PATH_MAX`, and
    the Server adds no `\\?\` prefix of its own. A total-length check would
    skip sidecars that Lumilio can write. Tools outside Lumilio that still
    apply `MAX_PATH` see the mirror 26 characters longer than its entry
    (`.lumilio\user\assets\` plus `.json`). That is not checked.
  - *The name rule.* Every name in the sidecar path is at most
    `layout.MaxNameBytes`, 255 UTF-8 bytes, which every supported volume
    holds. ext4 counts bytes. NTFS, exFAT, FAT32, and HFS+ count UTF-16
    code units, and a name never has more units than bytes. The rule covers
    every name, not only the one that `.json` lengthens, so the mirror can
    be copied to any supported volume.
  - *Where it lives.* The check is in `layout.AssetSidecar`, the only
    constructor of the path. It returns
    `layout.ErrAssetSidecarUnrepresentable`, which wraps `ErrPathInvalid`,
    and it never truncates. The Atlas rules `private-path-spelling` and
    `private-path-construction` already make that constructor the only way
    to build the path, so no writer can skip the check. Tests:
    `TestAssetSidecarRefusesNamesOverThePortableLimit` is a table of byte
    and rune boundaries, and `TestAssetSidecarLimitMatchesTheHostFilesystem`
    proves the limit on the host's filesystem. No Atlas rule was added: a
    name's length is a runtime value, and the constructor is already the
    only way in.
  - *Behavior.* The writer skips the entry and records the reason code
    `sidecar_name_too_long`, and the facts stay in the catalog. The answer
    depends only on the path, so the entry is evaluated again only when its
    path changes (move or rename, Phase 4).
  - *A second case: an obstructed path.* Entry `a.jpg` mirrors to the file
    `user/assets/a.jpg.json`. A media folder named `a.jpg.json/` mirrors to
    a directory with the same name, and on a case-insensitive volume any
    spelling of that name collides. The writer skips the entry with
    `sidecar_path_obstructed`. It never removes or renames whatever holds
    the path, and it tries again on the asset's next drain.
- **SC1 must add:**
  1. A parser that inverts `layout.AssetSidecar`.
  2. A change to private preservation. The mirror becomes a class summary,
     like Trash, logs, and derivatives. It is not listed item by item, not
     deletable from the inventory, and not counted as unknown in the setup
     review. The receipt summary and the recovery and setup DTOs change
     with it.
  3. Writer outcomes:
     - `ErrAssetSidecarUnrepresentable` becomes a typed skip,
       `sidecar_name_too_long`.
     - An obstructed write becomes a typed skip, `sidecar_path_obstructed`.
       This covers a directory at the sidecar path and a file where a parent
       directory belongs.
     - SC2's drain records each skip per entry in the catalog, not only in
       a log.
  4. All reads and writes go through `RepositoryFS` and never through
     `LocalPrivatePath`.

### Phase 1 — Format, writer, reader

- Add one package in the storage group. It marshals and parses format 1 and
  writes and deletes atomically through a `RepositoryFS`.
- Cover the round trip, tolerance of added fields, a mismatched
  `content_id`, and a torn temp file left behind by a crash.

**Phase 1 results (SC1, 2026-11-29, #293).**

- **The package** is `server/internal/storage/assetsidecar` (storage group).
  It imports `storage` for `RepositoryFS`, so `storage` itself never imports
  it; the path inverse lives in `layout`.
- **Format 1, pinned byte for byte** by `TestMarshalPinsFormatOne`.
  `Record.Marshal` writes it canonically (tags sorted and unique,
  `updated_at` in UTC, two-space indent, final newline), so a repeated pass
  rewrites the same bytes:

  ```json
  {
    "format": 1,
    "hash_algorithm": "blake3-v1",
    "content_hash": "<64 lower-case hex>",
    "size": 1234,
    "rating": 4,
    "liked": true,
    "tags": [
      "family",
      "sunset"
    ],
    "updated_at": "2026-11-29T10:11:12.345Z"
  }
  ```

  - Every fact is always spelled: `rating` is `null` when the catalog holds
    none, else 0–5; `tags` is `[]` when there are none.
  - *Content binding (decision).* The contract's `content_id` is recorded as
    the content identity triple `hash_algorithm` / `content_hash` / `size`,
    the same fields as the Trash info sidecar. The catalog's
    `content_objects.content_id` is a fresh `uuid.New()` per catalog
    (`scan` hash commit), so a fresh catalog could never match it; the hash
    triple is what another catalog can prove.
  - `Parse` accepts format 1 with added fields and refuses anything else
    with `ErrFormat`. There is no owner field.
- **API.** All three open nothing and wait for nothing, so a caller holds its
  handle only for the disk work:
  - `Write(files *storage.RepositoryFS, entry layout.Path, record Record) (Skip, error)`
    marshals, checks the path, makes the mirror directories, and publishes
    through `RepositoryFS.WritePrivateFileAtomic` (temp in `work/tmp`, then an
    atomic rename).
  - `Delete(files, entry) (Skip, error)` removes the sidecar, then every
    mirror directory it emptied, never `user/assets/` itself. An absent
    sidecar is already done.
  - `Read(files, entry, content Content) (Record, error)` returns the record
    only when `content` equals the recorded identity. Otherwise it returns
    `ErrContentMismatch`, `ErrNoSidecar` (no file, an unrepresentable name, or
    an obstruction), or an `ErrFormat` error.
  - `Facts.Empty()` (unrated or rating 0, not liked, no tags) tells the
    drain to delete instead of write.
- **Typed skips.** A `Skip` is not an error; the zero value means applied.
  - `sidecar_name_too_long` (`SkipNameTooLong`): `layout.AssetSidecar`
    returned `ErrAssetSidecarUnrepresentable`.
  - `sidecar_path_obstructed` (`SkipPathObstructed`): walking from the top
    of `user/assets/` down with `RepositoryFS.Lstat` (new; `Exists` now uses
    it) finds a directory, symbolic link, or other non-file at the sidecar
    path, or a non-directory where a parent belongs. On a case-insensitive
    volume any spelling of the name collides, and the test covers it there.
    A write that fails because something took the path after the check is
    re-inspected and reported as the same skip. Neither `Write` nor `Delete`
    removes or renames what holds the path.
- **The inverse parser** is `layout.AssetSidecarEntry(p) (entry, ok)`. It
  accepts only a path that `layout.AssetSidecar` would build from that entry
  (`TestAssetSidecarEntryInvertsAssetSidecar` round-trips and lists the
  refusals).
- **Torn temps.** A crash leaves the bytes in `work/tmp/<uuid>`, never under
  `user/assets/`, so no reader sees them (`TestATornTemporaryIsNeverReadAsASidecar`).
  Startup recovery already moves every dead `work/` file under a startup
  receipt (`recovery.TestPrepareRepositoryRepairsTheLayoutAndQuarantinesDeadWork`),
  where the Recovery inventory lists it as staging for export or deletion;
  nothing new cleans it.
- **Private preservation.** `planPrivatePreservation` counts every file
  under `user/` that `AssetSidecarEntry` accepts into the receipt summary
  `asset_sidecars` (`files`, `bytes`), beside `trash`, `logs`, and
  `derived`. A sidecar is never an item, so the inventory offers no delete
  and setup never counts it as unknown. A file under `user/assets/` that no
  entry mirrors stays an unknown item.
  - The class code is `asset_sidecars`, in the recovery item class enum like
    the other summarized classes. Its Web copy is "Ratings, likes and tags" /
    "评分、喜欢和标签".
  - DTOs: `asset_sidecar_files` on `SetupPrimaryRecoveryDTO` (setup review
    and adopt response) and on `RepositoryRecoveryReceiptDTO`.
  - The setup preview now carries the receipt, and the DTO folds it into
    class counts in one place (it was folded twice). The setup adopt review
    shows the new row.
- **Guardrail.** The Atlas `calls` rule `asset-sidecar-io` forbids the
  package from calling `RepositoryFS.LocalPrivatePath`, `LocalMediaPath`,
  and the `os` file functions, so every read and write stays inside the
  Repository's `os.Root`.
- **For SC2.**
  - The content identity comes from the entry's `content_objects` row
    (`hash_algorithm`, `full_hash`, `file_size`).
  - `updated_at` must be when the facts changed. `assets.updated_at` also
    moves for unrelated updates, so the drain needs a facts timestamp: for
    example the outbox row's enqueue time, taken by the trigger.
  - The drain records the returned skip per entry in the catalog. It retries
    an error and the obstruction skip on the Asset's next drain, and the
    name skip only when the entry's path changes.
  - `Delete` prunes emptied mirror directories. A concurrent `Write` into a
    directory pruned between its `mkdir` and its rename fails with a plain
    error, which the next drain retries. Either drain one Asset per
    Repository at a time, or accept the retry.

### Phase 2 — Change capture and drain

- Add `asset_sidecar_outbox` and its triggers to the catalog baseline. Follow
  the baseline rules in the
  [rc compatibility baseline](../../../.agents/decisions/2026-09-24-rc-compatibility-baseline.md):
  edit the baseline in place before rc.1, and add a forward migration after
  it.
- Add the drain worker under the work layer. It is bounded and woken on
  commit, and it holds no handle across waits.
- Add tests: each of the eight query paths enqueues the asset, and an offline
  Repository keeps its rows.

#### Phase 2 results (SC2, 2026-11-29)

- **Schema (baseline, edited in place).**
  - `asset_sidecar_outbox(asset_id, revision, applied_revision, updated_at,
    retry_after)`. The row stays after it is published, with
    `applied_revision = revision`. `updated_at` is when the facts last changed.
  - `asset_sidecar_entries(entry_id, asset_id, path, revision, skip,
    updated_at)`: the drain's per-entry record, meaning "this entry holds
    `revision` at `path`", plus the typed skip. It cascades with the entry and
    the Asset.
- **Triggers.** Five triggers upsert the outbox in the writing transaction.
  Each upsert sets `revision + 1`, a fresh `updated_at`, and clears
  `retry_after`.
  - `UPDATE OF rating, liked` on `assets`, only when a value changes.
  - `INSERT` and `DELETE` on `asset_tags` where `source = 'user'`.
  - An `UPDATE` of `asset_tags` that moves a row into or out of `user`.
  - A rename of a tag that Assets carry as a user tag.

  A tag's delete reaches the `DELETE` trigger through the cascade. A purged
  Asset is never queued: its row is gone before the cascade, and the `EXISTS`
  guard keeps it out.
  `TestAssetSidecarTriggersQueueEveryFactsWritePath` runs each write path:
  - `UpdateAssetRating`, `MutateAssetRating`, `UpdateAssetLike`,
    `MutateAssetRatingAndLike`, and `BulkUpdateAssetRating`;
  - `BulkUpdateAssetLiked`, the bulk path the Agent's effect uses, and
    `BulkToggleAssetLiked`;
  - the scan-index carry-overs `CopyAssetUserMetadata` and
    `CopyAssetUserTags`;
  - `AddTagToAsset` (user, over a derived tag, and replaced by a derived
    tag), `AddTagToAssetIfMissing`, `RemoveTagFromAsset`, and
    `RemoveAssetTagsBySources`;
  - the duplicate merges `MergeAssetTagsForDuplicate` and
    `ApplyMergedKeeperPreferences`;
  - `UpdateTag` (rename) and `DeleteTag`.

  `TestAssetSidecarTriggersIgnoreWritesThatKeepTheFacts` covers the no-op
  writes, and `TestAssetSidecarTriggersLeaveNoRowForAPurgedAsset` the purge.
- **Where the drain lives.** The Atlas `work` group may use only `catalog`,
  so the drain is `assetsidecar.Drainer` in the storage group, not under
  `work/`. The catalog scheduler (`ingest/queue`) derives one
  `RebuildProjectionBatch` delivery, with kind `asset_sidecar`, scope `all`,
  fixed revisions, and background QoS, whenever `assetsidecar.Due` reports
  work. Those fixed arguments make River's uniqueness single-flight. The
  pipeline runtime runs it like the other projections: inside `Engine.Run`
  with the new `StepRebuildProjectionAssetSidecar` demand (1 CPU, 1 disk
  I/O, 16 MiB), then it commits through
  `Coordinator.ApplyAssetSidecarProjection`.
- **Ordering and lock order.**
  - `Publish` reads the facts and the revision in one statement
    (`ListDueAssetSidecarFacts`), then each Asset's entries, with no handle
    open.
  - For each active Repository it opens one fail-fast handle with the job's
    context, writes or removes, and closes the handle before the next
    Repository.
  - The handles are opened inside the governor's admitted step and closed
    before the step returns, so no handle is held across admission or across
    the commit wait.
  - `AcknowledgeTx` runs in the coordinator's writer transaction. It does no
    file I/O and takes no lock.
- **What one pass does per entry.**
  - It writes the current facts to every present file entry not yet at the
    revision.
  - It removes the sidecar of a `missing` entry, the one left at the old path
    when the entry's path changed, and every sidecar of an Asset whose facts
    are empty.
  - It leaves `trashed` and `pending_hash` entries alone.
  - The content identity comes from the entry's `content_objects` row.
- **`updated_at` decision.** The sidecar's `updated_at` is the outbox
  `updated_at` that the trigger stamps at each real facts change
  (microseconds). A write that keeps the same value does not move it. So a
  repeated pass rewrites the same bytes
  (`TestDrainRepeatedPassRewritesTheSameBytes`), and "newer `updated_at` wins"
  compares the times people changed the facts.
- **Acknowledgement is fenced twice.** Each reached entry is recorded at the
  pass's revision. The Asset becomes published only when the outbox
  `revision` still equals the pass's revision and every present or missing
  entry in an active Repository holds that revision at its current path. A
  change during the pass bumps the revision, so the Asset stays queued
  (`TestDrainDoesNotAcknowledgeARevisionWrittenDuringThePass`, which turns
  red only when both fences are removed).
- **Unavailable Repositories.**
  - A busy Repository (barrier or maintenance) defers the Asset by 5 s, the
    same as `queue.RepositoryBusySnooze`.
  - An open or write failure, such as an unwritable volume, defers it by
    1 min. The scheduler's `nextPassDelay` wakes at the earliest
    `retry_after`.
  - An offline Repository is never opened. Its entries stay unreached, and
    `Due` does not count them, so the Asset stays queued, the scheduler runs
    no empty passes, and online copies are written at once. When the
    Repository comes back, the Asset is due without a retry wait.
  - A new facts change clears any deferral.
- **Skips.** Skips are stored per entry in `asset_sidecar_entries.skip`, and
  the Asset is still published. `sidecar_name_too_long` is not tried again
  while the entry's path is unchanged. `sidecar_path_obstructed` is tried on
  the Asset's next drain and clears once the path is free
  (`TestDrainRecordsEachSkipInTheCatalog`).
- **Prune race decision: serialize.** Passes never overlap: River
  uniqueness, plus a `TryLock` in `Publish` (an overlapping pass returns an
  empty batch, `TestPublishBacksOffWhileAnotherPassRuns`). A pass handles
  one Asset at a time, so `Delete`'s pruning never races the drain's own
  `Write` (the same-directory case is in
  `TestDrainRemovesTheSidecarsOfGoneEntriesAndOfEmptyFacts`). Nothing else
  writes sidecars yet. A future writer that races a prune fails plainly and
  is retried by the next drain. `TestConcurrentPassesConvergeOnTheLastFacts`
  runs passes in parallel with fact changes under `-race`.
- **End to end.** `server/app.TestUserFactsReachTheRepositorySidecar`: a
  rating, a like, and a user tag set through the API reach the sidecar on
  disk, bound to the Asset's hash. Clearing them removes it. The SC0 loss
  test still passes unchanged.
- **Package size.** `catalog/repo` grew with the generated queries. Nine
  dead rating and liked reads in `assets_00.sql`, with no caller anywhere,
  were deleted, and the ceiling fell from 31295 to 31113. No ceiling was
  raised.
- **For SC3.**
  - Restoring facts is an `UPDATE` of `rating`, `liked`, and `asset_tags`, so
    the triggers queue the Asset with `updated_at = now`. Carry the winning
    sidecar's `updated_at` into the outbox row in the same transaction.
    Otherwise every restore re-stamps the facts and the drain rewrites each
    sidecar with a new time.
  - `asset_sidecar_entries` is empty in a fresh catalog, so the first drain
    after a restore rewrites every entry. That is correct and, once
    `updated_at` is carried, byte-identical.
  - The Phase 0 test must flip with no other change. Nothing in SC2 reads a
    sidecar.

### Phase 3 — Read when an asset is created

- Scan and discovery apply a proven sidecar when they create an asset for an
  entry. A tag name resolves to a `tags` row (created if missing) with
  `source = 'user'`.
- Invert the Phase 0 test: a fresh catalog restores rating, liked, and user
  tags.

#### Phase 3 results (SC3, 2026-11-29)

- **Read and apply.** The sidecar is read with `assetsidecar.Read` on the
  short Repository handle that proved the entry's content, before the writer
  transaction. Only a record bound to that content counts. The record rides
  in the commit payload. Inside the binding transaction, `scan.restoreFactsTx`
  applies it: `UpdateAssetRatingAndLike`, then each tag through `GetTagByName`
  or `CreateTag` (user, not AI) and `AddTagToAsset` with `source = 'user'`.
  No file I/O happens in the transaction, and no handle is held across the
  commit wait. A missing, mismatched, or unreadable sidecar (`ErrNoSidecar`,
  `ErrContentMismatch`, a newer format, a directory, permission denied)
  applies nothing, logs at debug, and never fails the scan.
- **"No user facts" gate.** The catalog holds no facts of its own for an
  Asset when it has never queued it in `asset_sidecar_outbox` and its facts
  are empty. That is the only case where a sidecar restores. An Asset with
  facts but no outbox row keeps them. Any other Asset is the catalog's: it
  is requeued (`RequeueAssetSidecar`: `revision + 1`, facts and `updated_at`
  unchanged) unless the sidecar already carries the catalog's time. The next
  drain then overwrites the entry's sidecar.
- **Duplicates.** A restore records `restored_revision = revision` on the
  outbox row (a new baseline column, edited in place: rebuild `.local/dev`).
  While those still match, no user change has happened since the restore. A
  later duplicate entry of the same Asset whose sidecar has a newer
  `updated_at` then replaces the facts, user tags included. An older or equal
  one changes nothing, and the drain writes the winner to every entry. So the
  newer sidecar wins whichever entry the scan binds first. An entry with no
  sidecar does not stop a later duplicate's sidecar.
- **`updated_at` carry.** `MarkAssetSidecarRestored` sets the outbox
  `updated_at` to the sidecar's in the restore transaction. The first drain
  after a restore rewrites byte-identical sidecars, and so does every later
  pass.
- **Asset-creation paths.**

  | Path | Where the sidecar is read | Verdict |
  | --- | --- | --- |
  | Scan hash of an opened or adopted Repository, a fresh catalog, a register-copy, and scan jobs re-derived at startup (`Scanner.HashTurn` → `commitHashTx`) | The hash turn's handle, after hashing | Restores. All binding branches go through the gate: a new Asset restores; binding to an existing owner/content Asset restores only if that Asset has no catalog facts. |
  | Register-copy into the same catalog | Same as the scan | The copy's entries bind to the existing Assets. With catalog facts, the catalog wins and the drain writes the copy's sidecars. |
  | Fork of an Asset whose other present copy remains (`commitHashTx`) | Same as the scan | The fork copies the user facts, so they count as catalog facts: the catalog wins. |
  | In-place repoint (new bytes at a path) | Same as the scan | The old sidecar is bound to the old bytes, so it never applies. |
  | Upload or cloud import into a path (`Scanner.BindKnownContent`, also from startup upload recovery through the materializer) | Its own short handle, before the transaction | Restores, under the same gate. |
  | Trash rebuild of a file the catalog never knew (`trash.Service.Rebuild` → `Scanner.AdoptTrash`) | Beside the trash sidecar, in the rebuild's handle window; the content comes from the trash sidecar | Restores, under the same gate. Restore keeps the facts. |
  | Purge and every other write | None | No asset is created. |

- **Tests.** `server/app.TestFreshCatalogOpenRestoresRatingLikedAndUserTags`
  is the inverted Phase 0 test, with no other change. In `storage/scan`:
  restore with a tag created and a tag reused; byte-identical drains;
  content mismatch on hash and on size; catalog facts win and the next
  drain overwrites the sidecar; the newer duplicate wins in both orders and
  after an entry with no sidecar; unreadable sidecars do not fail the hash;
  `BindKnownContent` restores. In `storage/trash`: a rebuilt Trash entry
  restores and Restore keeps the facts. Each was seen failing with its
  rule removed.
- **Package size.** `catalog/repo` grew with three queries. Thirteen dead
  queries with no caller anywhere were deleted: three OCR, two tag, and
  eight status reads. The ceiling fell from 31113 to 30712.
- **For SC4.**
  - A content change in place (repoint, or an entry's `content_id`
    changing) leaves the old sidecar on disk bound to the old bytes, and
    does not queue the Asset. It never applies, because the content check
    rejects it. SC4's `repository_entries` trigger should also cover
    `content_id` changes, so the drain rewrites or removes it.
  - A sidecar that did not apply (mismatch, orphan) stays on disk until a
    drain reaches its entry. A path with no entry is only cleaned by SC4's
    purge removal.
  - The catalog-wins requeue bumps `revision` without changing
    `updated_at`. That is the same shape SC4's entry trigger needs.
  - `restored_revision` is a fence, not a fact. A drain acknowledgment does
    not change it. A facts change bumps `revision` past it, which ends the
    duplicate window; the catalog-wins requeue of restore-only facts moves
    it along with `revision`, so the window stays open. SC4's entry trigger
    should do the same, or a move would end the window.

### Phase 4 — Lifecycle integration

- Move and rename inside a Repository: the drain rewrites the sidecar at the
  new path.
- Trash: a trashed entry keeps its sidecar until purge, and restore keeps the
  facts.
- Reconnect, rekey, register-copy, and adopt carry the sidecar tree through
  the private class from Phase 0.
- Entry changes do not queue the Asset yet; only facts changes do (SC2,
  2026-11-29). The drain already handles a changed path and a missing entry
  once the Asset is queued, so SC4 needs a `repository_entries` trigger on
  `path`, `state`, and `asset_id` changes, and on inserts bound to an Asset.
  The trigger bumps `revision` of an existing outbox row and leaves
  `updated_at` alone. It covers these cases:
  - a move or rename;
  - a new duplicate path for an Asset that has facts;
  - a missing entry that comes back: its sidecar was removed while it was
    missing, and its record already holds the revision.
- Purge: entry records cascade with the entry, so a purge must remove the
  entry's sidecar itself.

### Phase 5 — Product copy, docs, decision

- Adopt and open disclosures currently promise nothing portable. Change them
  to say that ratings, likes, and tags come back, and that albums, People,
  Events, and share links still need a backup. Use the canonical terminology
  registry and extract-then-fill i18n.
- Update the user docs on the site, in `en/` and `zh-cn/`.
- The Recovery inventory labels every quarantined `WritePrivateFileAtomic`
  temp "Unfinished upload", so a torn sidecar temp (SC1) is mislabeled. Give
  quarantined private temps a label that matches what they are (found by
  SC1, 2026-11-29).
- Extract the decisions into a record that supersedes the 10-26 row, and
  cross-link the two.
- Release notes (`docs/releases/v26.1.0-rc.1.md` and `.zh-cn.md`, registry
  terms). SC2 added none, because the feature is not complete until SC3 reads
  the sidecars. Announce these:
  - ratings, likes, and user tags are written into each Repository under
    `.lumilio/user/assets/`;
  - they come back after catalog loss, open, adopt, and register-copy;
  - albums, People, Events, and share links still need a backup;
  - a file whose sidecar name would exceed 255 bytes, or whose sidecar path
    is obstructed, keeps its facts only in the catalog.

## Validation boundaries

- Destroy the catalog, then open or adopt the same Repository on a fresh
  install. Every asset's rating, liked flag, and user tags equal what they
  were before. Extend the `storage-recovery` E2E slice for this.
- After a change through a single update, a bulk update, the liked toggle, or
  an Agent tool, the sidecar matches the catalog within one drain. A change
  made while the Repository is offline is written after it reconnects.
- A replaced original never inherits its predecessor's facts.
- No sidecar write runs inside a catalog transaction, and the drain holds no
  Repository handle across a wait.
- `task server:test`, `task atlas:check`, and the `storage-recovery` slice are
  green.
