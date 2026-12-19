# trash-assets-operation

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/trash-assets-operation.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/trash` (the table is declared there with `table.New("trash-assets-operation", ...)`) |
| Kind | persisted |
| State lives in | trash_operations (legacy lifecycle_operations, kind trash_assets) |
| Only writer | `trash/store.Operations` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | request in flight in memory only (claims taken, preflight and stat check done) or not started; nothing persisted, no file moved | yes | no | T:delete.go:65-160 |
| prepared | journal `running/prepared`; payload lists every move (entry, repository, trash_id, path, size, mtime, content hash); 0..n files already moved | no | no | T:delete.go:162, T:service.go:251-259 |
| filesystem_applied | journal `running/filesystem_applied`; all n files are in the trash; catalog still shows them present | no | no | T:delete.go:204 |
| completed | journal `completed/completed`; entries are `trashed`; audit `succeeded` (or `recovered`) | no | yes | T:delete.go:325-329, T:recover.go:193-199 |
| rolled_back | journal `rolled_back/failed`; files put back (files that could not be put back stay trashed and are committed `trashed` in the same transaction that closes the journal, amendment 042); audit `failed` | no | yes | T:service.go:307-329, T:delete.go:194-203 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| E1 begin_journal | preflight passed (repositories reachable, stat tuples equal, content identity read); `CreateLifecycleOperation` | T:delete.go:134-162, T:service.go:229-264 |
| E2 file_moved | one move done: info sidecar written, then `MoveNoReplace` of the original into the trash | T:delete.go:170-172, :223-264 |
| E3 move_failed_all_restored | a move or `afterMove` failed; `rollbackTrash` put every moved file back (newest first). Raised only when every moved file was looked at (amendment 040) | T:delete.go:178-183, :266-291 |
| E4 move_failed_some_kept | same, but a file could not go back (its original path was retaken); that file stays in the trash and its entry is committed `trashed`. Raised only when every moved file was looked at (put back, or kept; amendment 040) | T:delete.go:194-200, :266-291 |
| E5 repository_unavailable_before_moves | the repository handle could not be opened for the move window (went away after the check) | T:delete.go:189-193 |
| E6 advance_filesystem_applied | all moves done; `UpdateLifecycleOperationPhase` | T:delete.go:204-206 |
| E7 catalog_commit | `CommitTrash`: entries -> trashed, event projection invalidated (`asset_trashed`), phase `catalog_committed` and completion in one transaction | T:delete.go:207-209, :306-331, L:41-83 |
| E8 catalog_commit_error | the commit transaction fails (writer deadline, context done); error returned to caller | T:delete.go:207-209 |
| E9 crash_or_restart | process dies at any point (the test hook `afterMove` simulates it) | T:recover.go:19-21, T:trash_test.go:355-398 |
| E10 recover | `Recover` at startup, then hourly: disk decides per move | T:recover.go:33-59, :138-200, server/app/app.go:689, server/app/trash_maintenance.go:26 |
| E11 recover_blocked | a repository of the journal is offline/maintenance, or another action in this process holds the journal's claims, or the Repository refuses one of recovery's record removals (F8; amendment 040) | T:recover.go:49-56, :77-108 |
| E12 concurrent_action | a second Delete/Restore/purge on the same Assets, entries or trash ids | T:service.go:182-188, T:claims.go:13-59 |
| E13 context_cancel_or_shutdown | request context cancelled or server stopping | T:delete.go:204-209 (errors return without closing the journal) |
| E14 rollback_refused | a step of the rollback (the stat or move back of a moved file, `trash-record-on-disk` F5a), of the failed move's cleanup (F4), or a record removal (F8) is refused by the Repository (admission, barrier, offline: a Delete holds no handle between two file operations, DESIGN 6.6). The rollback stops; the request answers `move_failed`; the journal stays `running` and no failure write is made for it | amendment 040 (remedy 1); T:delete.go:266-302 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 begin_journal | E2 file_moved | E3 move_failed_all_restored | E4 move_failed_some_kept | E5 repository_unavailable_before_moves | E6 advance_filesystem_applied | E7 catalog_commit |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | -> prepared ; refused(asset-gone) ; refused(journal-running) — T:service.go:251-259, Qo:1-23. `asset-gone` when, inside the E1 transaction, an Asset of the request's View no longer exists (a purge ran between the View and the journal; amendment 015, G18). `journal-running` when, inside the same transaction, a `running` Restore journal names one of its entries: answered `repository/busy`, and the refusal wakes the `trash-maintenance` loop for a recovery pass (amendment 051, remedy 1). A running Delete journal does not refuse (amendment 041 took the trash-id rule instead) | refused(no moves before the journal exists) — T:delete.go:162-169 | refused(no move to undo) — T:delete.go:169-183 | refused(same) — T:delete.go:169-183 | refused(no journal to fail; the preflight returned a Rejection or error instead) — T:delete.go:134-160 | refused(no journal) — Qo:36-44 | refused(no journal) — T:delete.go:204-207 |
| prepared | refused(a new request creates a new row; the same `request_id` hits UNIQUE) — M:742 | -> prepared — (one more file in the trash) T:delete.go:171 | -> rolled_back ; -> prepared — (`FailLifecycleOperation` phase `failed`, status `rolled_back`) T:service.go:308-329, T:delete.go:195; `prepared` when the failure transaction fails or is withdrawn: `failJournal` logs "close failed lifecycle journal" and returns nothing (T:service.go:308-329, :326-328), the request answers the move failure and the journal stays `running` for E10 (amendment 500) | -> rolled_back ; -> prepared — the kept files are committed trashed **in the failure transaction**: one `db.Write` of `trash/store` fails the journal, calls `assetstore.MarkTrashed` for the kept moves (`repository-entry` C1) and writes the audit row. If it fails or is withdrawn nothing is committed and the journal stays `prepared`; recovery (E10) commits the kept file and removes the records of the files that went back (amendment 042; the old code used two transactions, T:delete.go:195-200); that stay is the `prepared` outcome (T:service.go:308-329; amendment 500) | -> rolled_back ; -> prepared — T:delete.go:189-192; `prepared` when the failure transaction fails or is withdrawn: `failJournal` logs "close failed lifecycle journal" and returns nothing (T:service.go:308-329, :326-328), the request answers the move failure and the journal stays `running` for E10 (amendment 500) | -> filesystem_applied — T:delete.go:204, T:service.go:273-284 | refused(the commit only follows E6) — T:delete.go:204-207 |
| filesystem_applied | refused(same) — M:742 | refused(moves finished before the advance) — T:delete.go:169-185 | refused(no failure branch after the advance) — T:delete.go:194-209 | refused(same) — T:delete.go:194-209 | refused(same) — T:delete.go:189-193 | refused(already applied; `UpdateLifecycleOperationPhase` is not retried) — T:delete.go:204-206 | -> completed — T:delete.go:318-330 |
| completed | refused(UNIQUE request_id) — M:742 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:55-56 |
| rolled_back | refused(UNIQUE request_id) — M:742 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:55-56 |

| State | E8 catalog_commit_error | E9 crash_or_restart | E10 recover | E11 recover_blocked | E12 concurrent_action | E13 context_cancel_or_shutdown |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(nothing to commit) — T:delete.go:207 | -> (none) — (no file moved, nothing persisted before the journal) T:delete.go:134-162 | refused(no journal row to list) — Qo:31-34 | refused(same) — Qo:31-34 | -> (none) — (second caller answers busy, nothing changes) T:delete.go:71-74, :124-128, T:claims.go:31-47 | -> (none) — (preflight is read-only; at worst the handle window closes) T:delete.go:134-160 |
| prepared | refused(commit not attempted before E6) — T:delete.go:204-207 | -> prepared — (0..n files in trash, journal running; payload has all moves) T:delete.go:162-185 | -> completed ; -> prepared — (audit `recovered`; moved files committed trashed, unmoved files' trash records removed) T:recover.go:138-200; `prepared` is the stay when `locate` fails (`Exists`, `SameFile` or `DropDuplicateLink`, T:recover.go:169-172, :180-181) or the commit transaction fails (:193-199): `Recover` logs the error and the journal waits for the next pass (:50-56), as `restore-assets-operation` R11 (amendments 253, 500) | -> prepared — (repository offline: row left for the next pass) T:recover.go:49-56, :99-108 | refused(journal claims held; `errInFlight` skips it) — T:recover.go:77-94 | -> prepared — (advance fails, journal left running, files stay moved) T:delete.go:204-206 |
| filesystem_applied | -> filesystem_applied — (error returned; journal left running; files stay in the trash) T:delete.go:207-209 | -> filesystem_applied — T:delete.go:204-209 | -> completed ; -> filesystem_applied — (audit `recovered`) T:recover.go:193-199; `filesystem_applied` is the stay when `locate` fails (`Exists`, `SameFile` or `DropDuplicateLink`, T:recover.go:169-172, :180-181) or the commit transaction fails (:193-199): `Recover` logs the error and the journal waits for the next pass (:50-56), as `restore-assets-operation` R11 (amendments 253, 500) | -> filesystem_applied — T:recover.go:49-56 | refused(same claims) — T:recover.go:77-94 | -> filesystem_applied — (commit transaction fails) T:delete.go:207-209 |
| completed | refused(nothing to commit) — T:delete.go:207 | -> completed — (persisted) Qo:46-57 | refused(not listed) — Qo:31-34 | refused(not listed) — Qo:31-34 | refused(entries are trashed; a second Delete counts them as already trashed and does nothing) — T:delete.go:105-107, :119-121 | -> completed — Qo:46-57 |
| rolled_back | refused(nothing to commit) — T:delete.go:207 | -> rolled_back — (persisted) Qo:59-70 | refused(not listed) — Qo:31-34 | refused(not listed) — Qo:31-34 | refused(files are back at their paths; a new Delete is a new request) — T:delete.go:88-118 | -> rolled_back — Qo:59-70 |

Added column: an event the design adds (amendment 040).

| State | E14 rollback_refused |
| --- | --- |
| (none) | refused(no move to undo) — no journal, nothing moved |
| prepared | -> prepared — the journal is left for E10, which decides per move from the disk by the decision table below: a file in the trash is committed `trashed`, a record without a file is removed (as after E13; QUESTIONS E271) |
| filesystem_applied | refused(no rollback after the advance) — T:delete.go:194-209 |
| completed | refused(WHERE status = 'running') — Qo:68-69 |
| rolled_back | refused(WHERE status = 'running') — Qo:68-69 |

## Decision tables

Copied from the input: they refine the `crash-restart` cells above by what recovery finds on disk and in the journal. They are part of the table: recovery implements each row.

### Recovery of an operation left `running`, by phase
`recoverTrash` does not read `operation.Phase` at all (T:recover.go:138-200). The disk decides per move:

| Journal phase at crash | Disk situation per move | What recovery does | Cite |
| --- | --- | --- | --- |
| prepared | file still at its original path, no file in trash (move not started or sidecar/dir only) | removes the trash directory and info sidecar (`removeTrashRecord`); the move is "not moved" | T:recover.go:173-177, T:delete.go:293-302 |
| prepared | file only at the trash path | counted as moved; entry committed `trashed` | T:recover.go:169-174 |
| prepared / filesystem_applied | file at both names (link done, unlink not) | `DropDuplicateLink` removes the original-path name when both are the same file; counted as moved | T:recover.go:111-136 |
| prepared / filesystem_applied | file at the trash path and a DIFFERENT file at the original path | "A different file at the source arrived after the move": counted as moved, nothing removed | T:recover.go:133-135 |
| filesystem_applied | all files in trash | all moved; entries committed `trashed` | T:recover.go:169-199 |
| either | a repository of the journal no longer exists in the catalog | its moves are skipped (`files == nil`) and not counted as moved | T:recover.go:99-108, :157-160 |
| either | a repository offline / in maintenance / identity mismatch | `withRecoveryRepositories` returns the rejection; the journal stays `running` and the error is joined into the Recover result | T:recover.go:155-182, T:service.go:128-165 |
| catalog_committed | cannot occur for this kind | not special-cased; would run the same path | T:delete.go:318-330 |

Outcome of a successful recovery: one transaction: `CommitTrash` for the moved files (entries trashed, trashed-row INSERT if the entry vanished), `asset_trashed` event invalidation, journal completed with audit result `recovered` and details `{files, not_moved}` (T:recover.go:193-199). With zero moved files the journal still completes (0 files).

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
