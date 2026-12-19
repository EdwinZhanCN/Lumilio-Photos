# trash-purge

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/trash-purge.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/trash` (the table is declared there with `table.New("trash-purge", ...)`) |
| Kind | memory |
| State lives in | one value per purge call (journal in trash_operations) |
| Only writer | `trash/ops.Purge` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| trashed_intact | entry `state = 'trashed'`, file and record present on disk | yes | no | Q:405-414 |
| unlinked_pending_purge | entry still `trashed` but its file is gone (its directory or sidecar may remain) (crash or error between the two steps, or a removal after the file's that failed; amendment 500); a retry treats the absent file as unlinked | no | no | T:purge.go:197-200, :229-253 |
| missing_entry | entry `state = 'missing'` (remove-missing path; no disk step) | yes (other path) | no | Q:479-486, T:purge.go:158-161 |
| purged | entry row deleted; the Asset deleted with its metadata when no entry remains | no | yes | P:41-78, P:108-117 |

Initial: `trashed_intact`, `missing_entry`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| P1 expire_selects | hourly pass lists entries `trashed_at < now - retention` and not held, per reachable repository, 256 at a time, **after the last entry this call listed** (a keyset cursor on `(trashed_at, entry_id)`: one call lists an entry once, so it goes past an entry it could not purge; amendment 035, G8) | T:purge.go:46-96, Q:405-414, server/app/trash_maintenance.go:35, amendment 035 |
| P2 delete_permanently_selects | HTTP: selected Assets' trashed entries | T:purge.go:101-149 |
| P3 empty_trash_selects | HTTP: all trashed entries in the scope, 256 at a time, after the last entry this call listed (keyset cursor on `(trashed_at, entry_id)`; amendment 035, G8) | T:purge.go:284-330, Q:501-506, amendment 035 |
| P4 remove_missing_selects | HTTP: missing entries of selected Assets or of one repository, 256 at a time, after the last entry this call listed (keyset cursor on `entry_id`; amendment 035, G8) | T:purge.go:162-195, Q:473-486, amendment 035 |
| P5 unlink_ok | file, directory, sidecar removed (any "not exist" ignored) | T:purge.go:229-253 |
| P6 unlink_error | a removal fails with an error other than "not exist" | T:purge.go:211-222 |
| P7 purge_commit | `PurgeEntriesTx` plus the audit row in one transaction | T:purge.go:255-280, P:41-78 |
| P8 purge_commit_error | the transaction fails | T:purge.go:224-226 |
| P9 crash_or_restart | process dies between unlink and purge, or mid-batch | T:purge.go:197-200 |
| P10 claim_conflict | another trash action holds the entry or its trash id | T:purge.go:74, :128, :316, T:service.go:190-218 |
| P11 repository_unavailable | repository not active, handle cannot be opened | T:purge.go:58-65, :133-136, :285-306 |
| P12 entry_changed_before_claim | the entry was restored, purged or modified between listing and claim | T:service.go:207-210 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | P1 expire_selects | P2 delete_permanently_selects | P3 empty_trash_selects | P4 remove_missing_selects | P5 unlink_ok | P6 unlink_error |
| --- | --- | --- | --- | --- | --- | --- |
| trashed_intact | -> trashed_intact — (claimed into a batch; unlink next) T:purge.go:66-83 | -> trashed_intact — (claimed; every repository must be reachable first) T:purge.go:128-139 | -> trashed_intact — (claimed) T:purge.go:308-320 | refused(lists `state = 'missing'` only) — Q:479-486 | -> unlinked_pending_purge — T:purge.go:209-217, :229-253 | -> trashed_intact ; -> unlinked_pending_purge — (this entry only: the call goes on with the rest of the batch and reports the failure when it returns; a failed unlink costs its own entry, amendment 035, G7) T:purge.go:219-222; `unlinked_pending_purge` when the file was removed and the directory's or sidecar's removal failed: `unlinkTrashed` returns at the first error but "not exist" (T:purge.go:247-252; amendments 253, 500) |
| unlinked_pending_purge | -> unlinked_pending_purge — (listed again: `state = 'trashed'` still true) T:purge.go:42-45, Q:405-414 | -> unlinked_pending_purge — (listed again; `unlinkTrashed` tolerates absent files) T:purge.go:112-114, :248-250 | -> unlinked_pending_purge — T:purge.go:309-320 | refused(lists `state = 'missing'` only) — Q:479-486 | -> unlinked_pending_purge — (idempotent) T:purge.go:248-250 | -> unlinked_pending_purge — T:purge.go:219-222 |
| missing_entry | refused(lists `state = 'trashed'` only) — Q:405-414 | refused(lists trashed only) — Q:399-403 | refused(lists trashed only) — Q:501-506 | -> missing_entry — (selected) T:purge.go:166-175, :184-190 | refused(no disk step: "The files are already gone, so no file is touched") — T:purge.go:158-161 | refused(no disk step) — T:purge.go:158-161 |
| purged | refused(no row) — Q:405-414 | refused(no trashed entries: `not_trashed`) — T:purge.go:122-127 | -> purged — (nothing left; loop ends on an empty list) T:purge.go:313-315 | -> purged — (nothing left; empty selection returns zero) T:purge.go:172-174, :180-183 | refused(no row) — T:purge.go:211 | refused(no row) — T:purge.go:211 |

| State | P7 purge_commit | P8 purge_commit_error | P9 crash_or_restart | P10 claim_conflict | P11 repository_unavailable | P12 entry_changed_before_claim |
| --- | --- | --- | --- | --- | --- | --- |
| trashed_intact | refused(this entry's unlink did not complete: the purge transaction of the batch takes the entries whose unlink completed, and only those) — T:purge.go:219-224, amendment 035 (G7) | refused(not reached) — T:purge.go:219-224 | -> trashed_intact — (nothing done yet) T:purge.go:197-200 | -> trashed_intact — (expiry: skipped and left for the next pass; delete-permanently/empty: the whole request answers busy) T:purge.go:74, :128-131, :316-319 | -> trashed_intact — (expiry: repository skipped; delete-permanently and empty: request refused before any unlink) T:purge.go:58-65, :133-136, :305-307 | refused(`current.State != scan.StateTrashed or current.Revision != entry.Revision`: the entry is dropped from the batch) — T:service.go:207-210 |
| unlinked_pending_purge | -> purged ; refused(journal-running) — (entries deleted; orphaned Assets deleted; audit written; also for the unlinked entries of a batch in which another entry failed, amendment 035) T:purge.go:261-278, P:65-69. An entry refused in the transaction is left out of it and the loop goes past it (amendment 035); it is not an error of the call. Refused, inside the purge transaction (`assetstore.Purge` reads the `running` rows of `trash_operations`), when it would delete the last entry of an Asset that a `running` Delete or Restore journal names (amendment 015, G19) | -> unlinked_pending_purge — (error returned; next pass purges) T:purge.go:224-226 | -> unlinked_pending_purge — (the next expiry or delete purges it) T:purge.go:197-200 | -> unlinked_pending_purge — T:purge.go:74 | -> unlinked_pending_purge — T:purge.go:58-65 | refused(same guard) — T:service.go:207-210 |
| missing_entry | -> purged ; refused(journal-running) — T:purge.go:256-278, P:65-69. Refused as `unlinked_pending_purge` is: remove-missing claims nothing, so a file a Delete has moved reads `missing` to the walk until the journal commits (amendment 015, G19) | -> missing_entry — T:purge.go:175-177 | -> missing_entry — T:purge.go:166-175 | refused(remove-missing claims nothing) — T:purge.go:158-161 | refused(no disk step; works against an offline repository) — T:purge.go:158-161 | refused(entry-changed) — resolved (undecided in the input): the purge re-reads the entry inside its transaction and refuses one that is no longer `missing` at the listed revision (the old code deleted the Asset of a file that had returned) |
| purged | refused(no row; `DELETE ... WHERE entry_id IN (...)` matches nothing) — P:65-69 | refused(no row) — P:65-69 | -> purged | refused(no row) — T:purge.go:74 | refused(no row) — T:purge.go:58-65 | refused(no row) — T:service.go:207-210 |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| missing_entry | P12 entry_changed_before_claim | `refused(entry-changed)` | the purge re-reads the entry inside its transaction and refuses one that is no longer `missing` at the listed revision (the old code deleted the Asset of a file that had returned) [input Open; questions.md F] |
