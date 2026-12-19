# repository-entry

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/repository-entry.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/asset` (the table is declared there with `table.New("repository-entry", ...)`) |
| Kind | persisted |
| State lives in | repository_entries.state |
| Only writer | `asset/store.Entries` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | pseudo-state: no row | yes (pseudo) | no | - |
| pending_hash | a file the walk saw new or changed (or a bind in flight); content not yet hashed/bound. Counts as `active` for the Asset. | yes (files, by walk or upload bind) | no | W:538-548, K:91-97, M:2024 |
| present | file hashed and bound to an Asset (`asset_id` and `content_id` set), on a stat tuple its content was hashed under (amendment 017); or a directory row (directories are born `present`) | yes (directories: W:538-541, K:164-166) | no | Q:107-125, M:1188 (file+present requires asset_id) |
| missing | file proven absent by the walk (positive absence probe) and kept so its Asset keeps metadata; `missing_since` set | yes (insert by `keepAsMissingTx`) | no | Q:73-81, H:327-346, M:1189 |
| unsupported | hash pass found the file unreadable-as-media or not a supported type; keeps any previous binding | no | no | H:145-157, Q:127-140 |
| trashed | file moved into `.lumilio/trash/files/<trash_id>/`; `trash_id`, `trashed_at` set; optional `trash_hold='inherited'` | yes (insert by trash-commit fallback or trash adoption) | no | Q:335-362, M:1190-1192 |
| (gone) | pseudo-state: row removed (move, drop, purge, repository removal, supersede) | no | yes (pseudo) | Q:83-88, P:65-69 |

Initial: `(none)`, `pending_hash`, `present`, `missing`, `trashed`.

## State aliases

A state of the input matrix written here under the state grammar of DESIGN 5.1.

| Input state | State |
| --- | --- |
| (deleted) | (gone) |

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| A1 file_appeared | walk lists a path with no live row and no missing row, file settled; an insert, stepped from (none); its fence is the unique live path (amendment 527) | W:538-548 |
| A2 tuple_changed | walk sees a live row of the same kind whose stat tuple differs (or racily clean), file settled | W:503-517 |
| A3 unchanged | walk sees a live row with an equal tuple (including case-only rename / tuple re-record) | W:505-509 |
| A4a file_returned_unchanged | walk sees a file where a `missing` row of the same kind exists, tuple equal, not racily clean, row still bound to an Asset | W:527-536 |
| A4b file_returned_changed | same, but tuple differs, the row records no tuple (amendment 017), racily clean, or row unbound | W:527-536 |
| A5 settling | the file's mtime is within `repository_scan.settle_seconds`: no write, a follow-up scan is scheduled | W:488, W:510-512, W:522-526, W:600-608 |
| A6 vanished_sole_copy | positive absence of a bound file whose Asset has no other present entry and no trashed twin at that path. Positive absence is a `proof.Absence` that covers the row (DESIGN 11): its own (`ScanFS.ProveAbsent` of the row's path and kind) or, for a row of a swept subtree, its vanished ancestor directory's; `assetstore.MarkMissing` is the one writer of the event and takes it (amendment 449) | W:552-580, W:808-826 |
| A7 vanished_dropped | positive absence (as A6) of a directory, an unbound file, a file whose Asset has another present entry (a move/copy), or a file with a trashed twin at the same path. A directory row is vanished only by the sweep of its subtree, after every live row below it (a live row below refuses it: amendment 449) | W:654-664, W:744-772, W:790-819 |
| A8 kind_changed | a path that was a file is now a directory or vice versa. The old row is vanished under a `proof.Absence` of its own kind: `ScanFS.ProveAbsent` answers absent for a path that holds the other kind (`legacy: server/internal/storage/repository_scan_fs.go:157-160`); an old directory row is swept with its subtree first (amendment 449) | W:498-501 |
| B1 hash_bound | hash pass binds a `pending_hash` row to content and an Asset (compare-and-swap on revision). The rebind decision (`asset.DecideRebind`, also B4's) takes INV-39 case 1, re-pointing the Asset to the new content, only when no other Asset has that content and the Asset has **no other entry in any state but `missing`** (those B5 deletes in the same transaction); otherwise case 2: a new Asset for the new content with a copy of the user metadata, and the old Asset keeps its other entries and its content (amendment 019; the old guard looked at `present` entries only, H:252-266) | H:285-299, Q:107-125, amendment 019 |
| B2 hash_unsupported | hash pass reports an unsupported entry kind or an invalid media type | H:80-83, H:97-100, H:145-157 |
| B3 hash_deferred_or_stale | file changed while hashing, vanished before hashing, repository offline/busy, or the row's revision moved | H:71-92, H:116-117, H:206-208 |
| B4 known_content_bind | upload/cloud-import writes a file Lumilio itself placed and binds it in one transaction | K:46-130 |
| B5 asset_gains_present_entry | a bind commits and deletes the Asset's other `missing` rows | H:300, Q:174-179 |
| B6 content_replaced_keep_missing | in-place edit re-binds a path to another Asset; the old binding survives as a new `missing` row if the old Asset has no other present copy | H:248, H:327-346 |
| B7 ancestor_directory_ensured | a commit that places a file Lumilio moved or wrote makes the ancestors of its path known to the walk: the B4 known-content bind (inside `asset/store.Bind`), and the restore commit for every file of the commit before the file's own checks (C2, C3, C7). For each ancestor directory of the path, outermost first, at the key that has no live (`pending_hash` or `present`) row of any kind, a `present` directory row is inserted, unbound and with no stat tuple (the next walk records one); a key with a live row is left as it is, whatever the row's kind. Added column (amendment 446): the input names the write (L:102-160) but gives it no event, and A1 is the walk's | K:77, K:140-169, L:111, amendment 446 |
| C1 trash_commit | trash/restore-journal commit or startup recovery commits a moved file as trashed. The UPDATE matches its row by content too (`WHERE entry_id = ? AND asset_id = ? AND content_id = <the moved file's> AND state IN ('present','missing')`), and the fallback row it inserts when nothing matches is bound as C4 binds: to the owner's Asset of the moved content, or to a new Asset (amendment 019: the journal's Asset may have been re-pointed since the move) | L:41-83, T:delete.go:306-331, T:recover.go:193-199, amendment 019 |
| C2 restore_commit | restore commit or recovery makes a trashed row present again at its (possibly renamed) path | L:102-160, Q:364-383 |
| C3 restore_path_taken | restore commit finds a live row **bound to an Asset** already at the restore path (a scan indexed and hashed the restored file first): the trashed row is dropped when that row is the same Asset's. An unbound live row there is C7 (amendment 014) | L:118-125, Q:385-390, amendment 014 |
| C4 adopt_insert | trash rebuild adopts an info sidecar the catalog does not know (inserts a new trashed row, held `inherited`); the rebuild holds the claim of the record's trash id from before it looked for the file until this transaction commits (`trash-record-on-disk` F12, amendment 018); inside this transaction it reads the `running` trash journals and skips a `trash_id` one of them names (amendment 063); every time the adopt bind writes is the record's `deleted_at` (`assetstore.Binding.Stamp`, DESIGN "The times of an adopted record", amendment 541) | L:209-316, T:rebuild.go:42-91 |
| C5 adopt_supersedes_missing | adoption deletes a `missing` row of the same Asset at the same path key | L:298-305, Q:164-172 |
| C6 hold_release | user accepts retention for held trashed files (clears `trash_hold`, resets `trashed_at`) | T:hold.go:44-101, Q:434-460 |
| C7 restore_supersedes_unbound | restore commit or its recovery finds a live row at the restore path that is bound to no Asset (a walk listed the restored file before the hash pass): that row is deleted in the transaction in which the trashed row takes C2, so the Asset is active at once, keeps its entry id, and is never without an entry (INV-33) | amendment 014 (remedy 2.1) |
| D1 purge_entry | permanent delete, empty trash, expiry, remove-missing delete entries (and then orphaned Assets) | P:41-78, T:purge.go:46-195, :255-280 |
| D2 purge_repository | repository removal purges all its entries (another area raises it); the same transaction deletes their retention rows through `trash/store` (`trash-retention` H9, amendment 064) | P:80-106, amendment 064 |
| D3 rekey_or_relocate | volume case/normalization rekey rewrites `path_key`/`parent_key`; a repository relocation nulls `ctime_ns`/`file_id` | Q:30-40, server/internal/storage/repo_relocate_observation.go:33-38 |
| D4 interruption | crash, restart, scan cancel, context cancel | no code decides; each batch is one transaction (W:686-713) |

## Event aliases

A declared event, or an input column, that a column of the table decides under another name (DESIGN 5.1).

| Event | Decided by column |
| --- | --- |
| A4a returned_unchanged | A4a file_returned_unchanged |
| A4b returned_changed | A4b file_returned_changed |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

A dash-free cell grammar is used: `-> X` = state after; `refused(reason) cite`; `EMPTY`. A self-transition `-> X` means the code explicitly keeps the row (or rewrites it without changing `state`).
### A: scan observations

| State | A1 file_appeared | A2 tuple_changed | A3 unchanged | A4a file_returned_unchanged | A4b file_returned_changed |
| --- | --- | --- | --- | --- | --- |
| (none) | -> pending_hash ; -> present ; refused(live path taken: a pending_hash or present row holds the path key, repository_entries_one_live_path) — -> pending_hash (file) / -> present (directory) W:538-548; the insert's fence is the unique live path (M:1870-1872): the walk plans off the reader (W:438-453), and a known-content bind (B4) or a restore (C2) that commits in the window puts a live row at the key; the old INSERT failed, the batch's transaction rolled back and the turn failed (W:686-715; repository-scan turn-error, the scan unchanged), and the next turn re-plans the directory (amendment 527) | refused(needs a live row; branch `live[key]`) — W:497 | refused(same) — W:497 | refused(needs a missing row) — W:527 | refused(same) — W:527 |
| pending_hash | -> pending_hash — A1 inserts a new row, (none) x A1; an existing row is not changed (amendments 515, 527) | -> pending_hash — (revision+1, new tuple) W:517, Q:55-71 | -> pending_hash — (no write) W:505 | refused(row is live, not in `missing` map) — W:446-453 | refused(same) — W:446-453 |
| present | -> present — A1 inserts a new row, (none) x A1; an existing row is not changed (amendments 515, 527) | -> pending_hash ; -> present — -> pending_hash (file) W:517; directory -> present W:513-514 | -> present — (no write; or tuple re-record keeps state) W:505-509 | refused(same) — W:446-453 | refused(same) — W:446-453 |
| missing | -> missing — A1 inserts a new row, (none) x A1; an existing row is not changed (amendments 515, 527); a missing row of the same kind takes A4 instead (W:527) | refused(missing rows are not in `live`) — W:446-453 | refused(same) — W:446-453 | -> present ; refused(live path taken: a pending_hash or present row holds the path key) — W:531-536, Q:55-71; the observe's fence is the unique live path (M:1870-1872): a B4 bind or a C2 restore that commits after the walk's read puts a live row beside the missing one (K:84-99); the old batch failed as for (none) x A1 (amendment 527) | -> pending_hash ; refused(live path taken: a pending_hash or present row holds the path key) — W:530-536, Q:55-71; as missing x A4a (amendment 527) |
| unsupported | -> unsupported — A1 inserts a new row, (none) x A1; an existing row is not changed (amendments 515, 527) | -> pending_hash ; refused(live path taken: a pending_hash or present row holds the path key) — W:517, Q:55-71; the observe's fence is the unique live path (M:1870-1872): a B4 bind inserts a live row beside an unsupported one (K:84-99), and the walk can plan the unsupported row (W:445-453); the old batch failed as for (none) x A1 (amendment 527) | -> unsupported — (no write) W:505 | refused(row is live) — W:446-453 | refused(same) — W:446-453 |
| trashed | -> trashed — A1 inserts a new row, (none) x A1; an existing row is not changed (amendments 515, 527); trashed rows are not listed (Q:5-12) | refused(not listed) — Q:5-12 | refused(not listed) — Q:5-12 | refused(not listed) — Q:5-12 | refused(not listed) — Q:5-12 |
| (gone) | refused(no row; a new row is a (none) transition) — W:538-548 (amendment 527) | refused(no row) — Q:55-71 | refused(no row) — Q:55-71 | refused(no row) — Q:55-71 | refused(no row) — Q:55-71 |

| State | A5 settling | A6 vanished_sole_copy | A7 vanished_dropped | A8 kind_changed |
| --- | --- | --- | --- | --- |
| (none) | -> (none) — (no write) W:522-526 | refused(no row) — W:552 | refused(no row) — W:552 | refused(no row) — W:497 |
| pending_hash | -> pending_hash — (deferred, no write) W:510-512 | -> missing ; -> pending_hash — (the stat tuple is cleared: A2 recorded a tuple that was never hashed, so a file that returns takes A4b and is hashed; amendment 017) W:821-826, Q:73-81. `pending_hash` (nothing written) when the revision moved since the walk read it: a Delete and a Restore committed in the window (C1, then C2's `-> pending_hash` of amendment 017); amendment 492 | -> (gone) ; -> pending_hash — W:791-806, W:815-819, Q:83-88. `pending_hash` (nothing written) when the revision moved since the walk read it: a Delete and a Restore committed in the window (C1, then C2's `-> pending_hash` of amendment 017); amendment 492 | -> (gone) ; -> missing ; -> pending_hash — the old row is queued as vanished and written by the rule of A6/A7 (`removeEntryTx`): deleted when it is unbound, or its Asset has a trashed twin at the path or another present entry; else `missing` (a scan never deletes an Asset's last entry); a new row of the new kind is inserted beside it (amendment 014) W:498-501, W:698-699, W:781-826. `pending_hash` (nothing written) when the revision moved since the walk read it: a Delete and a Restore committed in the window (C1, then C2's `-> pending_hash` of amendment 017); amendment 492 |
| present | -> present — (deferred) W:510-512 | -> missing ; -> present — W:821-826, Q:73-81. `present` (nothing written) when the row's revision moved since the walk read it: an upload's known-content bind (B4, K:84-130) rebound it in the window; the old compare-and-swap missed and the batch went on (W:825-826; amendment 492) | -> (gone) ; -> present — W:791-806, W:815-819, Q:83-88. `present` (nothing written) when the revision moved since the walk read it, as A6 (amendment 492) | -> (gone) ; -> missing ; -> present — as `pending_hash`; a directory row is deleted, by the sweep of its subtree and after every live row below it (amendment 014, amendment 449) W:498-501, W:654-664, W:698-699, W:744-772, W:781-826. `present` (nothing written) when the revision moved since the walk read it, as A6 (amendment 492) |
| missing | -> missing — (deferred) W:522-526 | refused(missing rows are not scanned for absence) — W:552 | refused(same) — W:552 | -> missing — (kind differs, so the row is not matched; a new row is inserted beside it) W:527-548 |
| unsupported | -> unsupported — (deferred) W:510-512 | -> missing — (when bound to an Asset; the stat tuple is cleared, as for `pending_hash`, amendment 017) W:821-826, Q:73-81 | -> (gone) — (unbound: no `asset_id`) W:790-795, Q:83-88 | -> (gone) ; -> missing — as `pending_hash` (amendment 014) W:498-501, W:698-699, W:781-826 |
| trashed | refused(not listed) — Q:5-12 | refused(not listed; sweeps list only pending_hash/present/unsupported) — Q:90-98 | refused(same) — Q:90-98 | refused(not listed) — Q:5-12 |
| (gone) | refused(no row) — W:552 | refused(no row) — Q:73-81 | refused(no row) — Q:83-88 | refused(no row) — W:497 |

### B: hash pass and ingest

| State | B1 hash_bound | B2 hash_unsupported | B3 hash_deferred_or_stale | B4 known_content_bind | B5 asset_gains_present_entry | B6 content_replaced_keep_missing | B7 ancestor_directory_ensured |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(no row; WHERE entry_id) — Q:107-125 | refused(no row) — Q:127-140 | refused(no row) — H:206-208 | -> present — (inserts pending_hash, binds in the same transaction) K:84-130, H:285-299 | refused(no row) — Q:174-179 | -> missing — (inserts a new missing row; it records no stat tuple, not the tuple of the row it leaves, which is the new file's: amendment 017) H:337-344 | -> present — (a directory row is inserted at the ancestor key: `present`, unbound, no stat tuple) K:154-169 |
| pending_hash | -> present — Q:107-125, H:285-299 | -> unsupported — Q:127-140, H:145-157 | -> pending_hash — (row stays for the next pass) H:76-79, H:116-117 | -> present — (observe to pending_hash, then bind) K:106-130 | refused(WHERE state='missing') — Q:174-179 | refused(insert-only; creates a new row, never changes an existing one) — H:337 | -> pending_hash — (no write: a live row stands at the key, whatever its kind) K:154-156 |
| present | refused(WHERE state='pending_hash'; errStale) — Q:107-125, H:206-208, H:297-299 | refused(the pass lists only pending rows; revision CAS) — Q:100-105, H:152-154 | refused(not a pending row) — Q:100-105 | -> present — (observe to pending_hash, rebind) K:106-130 | refused(WHERE state='missing') — Q:174-179 | refused(insert-only) — H:337 | -> present — (no write: a live row stands at the key, a directory or a file) K:154-156 |
| missing | refused(state not pending_hash) — Q:107-125 | refused(not listed) — Q:100-105 | refused(not listed) — Q:100-105 | -> missing — (unchanged: live-key lookup ignores missing, a new row is inserted) Q:306-310, K:84-99 | -> (gone) — Q:174-179 | refused(insert-only) — H:337 | -> missing — (unchanged: the live-key lookup ignores it, and a directory row is inserted beside it) K:154-169, Q:306-310 |
| unsupported | refused(state not pending_hash) — Q:107-125 | refused(not listed) — Q:100-105 | refused(not listed) — Q:100-105 | -> unsupported — (unchanged; live-key lookup ignores it, a new row is inserted) Q:306-310, K:84-99 | refused(WHERE state='missing') — Q:174-179 | refused(insert-only) — H:337 | -> unsupported — (unchanged: not live for the lookup, and a directory row is inserted beside it) K:154-169, Q:306-310 |
| trashed | refused(state not pending_hash) — Q:107-125 | refused(not listed) — Q:100-105 | refused(not listed) — Q:100-105 | -> trashed — (unchanged; a new live row is inserted beside it) Q:306-310, K:84-99 | refused(WHERE state='missing') — Q:174-179 | refused(insert-only) — H:337 | -> trashed — (unchanged: not live for the lookup, and a directory row is inserted beside it) K:154-169, Q:306-310 |
| (gone) | refused(no row) — Q:107-125 | refused(no row) — Q:127-140 | refused(no row) — H:206-208 | refused(no row; a new row is a (none) transition) — K:91 | refused(no row) — Q:174-179 | refused(insert-only) — H:337 | refused(no row; a new row is a (none) transition) — K:154 |

### C: trash, restore, adoption, hold

| State | C1 trash_commit | C2 restore_commit | C3 restore_path_taken | C4 adopt_insert | C5 adopt_supersedes_missing | C6 hold_release | C7 restore_supersedes_unbound |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | -> trashed ; -> (none) — (UPDATE matches 0 rows, so a new trashed row is inserted, bound by content: amendment 019) L:53-75, Q:350-362; no write when a row already has the move's trash id (`CountRepositoryEntriesWithTrashID`, as C4: the move is recorded; amendment 041) | refused(WHERE state='trashed' matches nothing) — Q:364-383, L:141-146 | refused(no row) — Q:385-390 | -> trashed ; refused(journal-running) — (held `inherited`) L:284-295, Q:350-362; refused when the adopt transaction reads the `running` rows of `trash_operations` and skips a record whose `trash_id` one of them names: that record is this catalog's own Delete or Restore, which recovery commits (amendment 063, remedy 1) | refused(no row) — Q:164-172 | refused(no row) — Q:434-445 | refused(no row) — amendment 014 |
| pending_hash | refused(UPDATE guard `state IN ('present','missing')`; the fallback then INSERTs a second, trashed row, only when no row has the move's trash id (amendment 041), and leaves this row as is) — Q:335-348, L:53-75 | refused(state not trashed) — Q:364-383 | refused(state not trashed) — Q:385-390 | refused(insert-only; creates a new row) — L:289-295 | refused(WHERE state='missing') — Q:164-172 | refused(WHERE state='trashed') — Q:434-445 | -> (gone) — only while unbound (`asset_id` NULL) and at the restore path; a bound row there is C3's (amendment 014) |
| present | -> trashed ; -> present — Q:335-348, L:46-52. `present` (unchanged) when the row's content is not the moved file's (re-pointed since the move): the UPDATE matches nothing and the fallback inserts a trashed row bound by content (amendment 019) | refused(state not trashed) — Q:364-383 | refused(state not trashed) — Q:385-390 | refused(insert-only) — L:289-295 | refused(WHERE state='missing') — Q:164-172 | refused(WHERE state='trashed') — Q:434-445 | refused(a present file row is bound: C3; a directory at the path fails the move before any commit) — amendment 014 |
| missing | -> trashed ; -> missing — (clears `missing_since`) Q:335-348, L:46-52. `missing` (unchanged) when the row's content is not the moved file's; the fallback inserts a trashed row bound by content (amendment 019) | refused(state not trashed) — Q:364-383 | refused(state not trashed) — Q:385-390 | refused(insert-only) — L:289-295 | -> (gone) — Q:164-172, L:301-305 | refused(WHERE state='trashed') — Q:434-445 | refused(not live) — amendment 014 |
| unsupported | refused(UPDATE guard excludes it; fallback inserts a second trashed row, only when no row has the move's trash id, amendment 041) — Q:335-348, L:53-75 | refused(state not trashed) — Q:364-383 | refused(state not trashed) — Q:385-390 | refused(insert-only) — L:289-295 | refused(WHERE state='missing') — Q:164-172 | refused(WHERE state='trashed') — Q:434-445 | -> (gone) — only while unbound; a bound row is C3's (amendment 014) |
| trashed | -> trashed — two cases, chosen by the trash id (amendment 041, proposal 1): when this row has the move's trash id the move is already recorded and nothing is written (one move committed twice: E4 then recovery, amendment 042); otherwise another journal trashed this entry under another trash id after this move, and a second trashed row is inserted for this move's file (bound by content, amendment 019) and this row is left as it is, as for `pending_hash` and `unsupported`. The old code inserted whenever the UPDATE matched nothing (L:53-75) | -> present ; -> pending_hash — (trash_id, trashed_at, trash_hold cleared) Q:364-383, L:135-143. `present` when the stat of the file at the restored path equals the tuple the row had when it was trashed (size and mtime; ctime and file id change with the move); else `pending_hash` with the new stat, and the hash pass binds by content (amendment 017: a row is `present` without a hash only on the tuple its content was hashed under) | -> (gone) ; -> trashed — deleted when the row at the path is bound to this Asset: the scan's entry stays and is the Asset's (L:118-125, Q:385-390). `TODO(port)` (amendment 014): when it is bound to another Asset (the restored file was changed before the hash pass bound it), the trashed row stays so that the Asset keeps an entry (INV-33): the Trash view lists it, Restore answers `trash_file_missing`, Delete permanently purges it | refused(insert-only; a known `trash_id` is skipped) — L:218-224, Q:488-490 | refused(WHERE state='missing') — Q:164-172 | -> trashed — (`trash_hold` NULL, `trashed_at` reset) Q:434-445 | refused(not live; the restore commit's own row takes C2) — amendment 014 |
| (gone) | refused(no row; a new row is a (none) transition) — Q:335-348 | refused(no row) — Q:364-383 | refused(no row) — Q:385-390 | refused(no row) — L:289-295 | refused(no row) — Q:164-172 | refused(no row) — Q:434-445 | refused(no row) — amendment 014 |

### D: purge and maintenance

| State | D1 purge_entry | D2 purge_repository | D3 rekey_or_relocate | D4 interruption |
| --- | --- | --- | --- | --- |
| (none) | refused(no row; `DELETE ... WHERE entry_id IN (...)` matches nothing) — P:65-69 | refused(no row) — P:95 | refused(no row) — Q:30-40 | -> (none) — resolved (undecided in the input): default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). |
| pending_hash | refused(no purge action selects pending_hash rows: expiry and empty list `state='trashed'`, remove-missing lists `state='missing'`; PurgeEntriesTx itself has no state guard) — Q:405-414, Q:479-486, Q:501-506, P:65-67 | -> (gone) — P:95 | -> pending_hash — (`path_key`, `parent_key` rewritten; or `ctime_ns`/`file_id` nulled) Q:30-40, server/internal/storage/repo_relocate_observation.go:33-38 | -> pending_hash — resolved (undecided in the input): default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). |
| present | refused(same: no purge action selects present rows) — Q:405-414, Q:479-486, Q:501-506 | -> (gone) — P:95 | -> present — Q:30-40, server/internal/storage/repo_relocate_observation.go:33-38 | -> present — resolved (undecided in the input): default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). |
| missing | -> (gone) — (remove-missing; the Asset is deleted too when no entry is left) Q:479-486, P:65-78, P:108-117 | -> (gone) — P:95 | -> missing — Q:30-40 | -> missing — resolved (undecided in the input): default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). |
| unsupported | refused(no purge action selects unsupported rows) — Q:405-414, Q:479-486, Q:501-506 | -> (gone) — P:95 | -> unsupported — Q:30-40 | -> unsupported — resolved (undecided in the input): default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). |
| trashed | -> (gone) — (expire, delete-permanently, empty trash; file unlinked first) Q:405-414, Q:501-506, T:purge.go:201-227, P:65-69 | -> (gone) — P:95 | -> trashed — Q:18-40 | -> trashed — resolved (undecided in the input): default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). |
| (gone) | refused(no row) — P:65-69 | refused(no row) — P:95 | refused(no row) — Q:30-40 | refused(no row) — Q:30-40 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| trashed | C1 trash_commit | `-> trashed` | amendment 041, proposal 1: no write when the row has the move's trash id; otherwise a second trashed row is inserted (the resolution "refuse" dropped the file of an older Delete journal) |
| (none) | D4 interruption | `-> (none)` | default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). [input Open; questions.md F] |
| pending_hash | D4 interruption | `-> pending_hash` | default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). [input Open; questions.md F] |
| present | D4 interruption | `-> present` | default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). [input Open; questions.md F] |
| missing | D4 interruption | `-> missing` | default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). [input Open; questions.md F] |
| unsupported | D4 interruption | `-> unsupported` | default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). [input Open; questions.md F] |
| trashed | D4 interruption | `-> trashed` | default: rows persist unchanged; no startup code moves an entry by itself; the walk and hash pass resume work from persisted states (`pending_hash` rows are re-listed by Q:100-105). A half-written batch cannot exist (one transaction). [input Open; questions.md F] |
