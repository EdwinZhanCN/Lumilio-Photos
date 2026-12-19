# restore-assets-operation

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/restore-assets-operation.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/trash` (the table is declared there with `table.New("restore-assets-operation", ...)`) |
| Kind | persisted |
| State lives in | trash_operations (legacy lifecycle_operations, kind restore_assets) |
| Only writer | `trash/store.Operations` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | in memory only: claims held, trash files verified present, target paths chosen and reserved; nothing persisted, no file moved | yes | no | T:restore.go:63-139 |
| prepared | journal `running/prepared`; payload lists every move with the chosen `restored_path`; 0..n files already moved out | no | no | T:restore.go:141, T:service.go:251-259 |
| filesystem_applied | journal `running/filesystem_applied`; all files are at their restored paths; entries still `trashed` | no | no | T:restore.go:177 |
| catalog_committed | journal `running/catalog_committed`; entries are `present`; the trash directories and info sidecars may still exist | no | no | T:restore.go:277-288 |
| completed | journal `completed/completed`; trash records removed; audit `succeeded` (live) or `recovered` (recovery after earlier phases) | no | yes | T:restore.go:309-315, T:recover.go:274-277 |
| rolled_back | journal `rolled_back/failed`; files put back into the trash; audit `failed` | no | yes | T:service.go:307-329 |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| R1 begin_journal | trashed files verified, free paths reserved; `CreateLifecycleOperation` | T:restore.go:112-141 |
| R2 file_moved_out | one move: parent directories created (0755), `MoveNoReplace` from the trash to the restored path, `InspectMedia` of the result | T:restore.go:149-163, :229-255 |
| R3 move_failed | a move or the `afterMove` hook failed; `rollbackRestore` moves back into the trash **the files it moved**: a file at a restored path goes back only when it is the file the move linked there (the file identity, device, inode, size and mtime, that the move step recorded in its state; amendment 428); any other file stays where it is, the step is logged and the rollback goes on (QUESTIONS E234; amendment 052: the path is the user's, and the old rollback moved whatever was there) | T:restore.go:157-160, :173-176, :257-275, amendment 052 |
| R4 repository_unavailable_before_moves | handle could not be opened for the move window | T:restore.go:169-172 |
| R5 advance_filesystem_applied | all moves done; phase update | T:restore.go:177-179 |
| R6 catalog_commit | `CommitRestore`: entries -> present, event invalidation (`asset_restored`), phase `catalog_committed` in the same transaction (the journal is NOT completed here) | T:restore.go:180-182, :277-288, L:102-160 |
| R7 catalog_commit_error | the commit transaction fails | T:restore.go:180-182 |
| R8 finish_cleanup | `finishRestore`: open repositories, remove trash directory and info sidecar of every move, then complete the journal | T:restore.go:183, :293-316 |
| R9 finish_blocked | repositories cannot be opened for the cleanup window, or the completion transaction fails: journal left at `catalog_committed` | T:restore.go:298-307, :309-315 |
| R10 crash_or_restart | process dies at any point | T:recover.go:19-21, T:trash_test.go:399-427 |
| R11 recover | `Recover` at startup, then hourly | T:recover.go:33-59, :202-278 |
| R12 recover_blocked | a repository offline/in maintenance, or the journal's claims are held by an in-flight action | T:recover.go:49-56, :74-108 |
| R13 concurrent_action | another trash action wants the same Assets/entries/trash ids/target paths | T:restore.go:69-75, :92-96, :103-110, T:claims.go:31-59 |
| R14 context_cancel_or_shutdown | request context cancelled or server stopping | T:restore.go:177-183 |
| R15 rollback_refused | a step of the R3 rollback (the identity check or move back of a moved file) is refused by the Repository (admission, barrier, offline: a Restore holds no handle between two file operations, DESIGN 6.6). The rollback stops; the request answers `move_failed`; the journal stays `running` and no failure write is made for it (DESIGN 6.8) | amendment 138 (the E14 shape of `trash-assets-operation`, amendment 040) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | R1 begin_journal | R2 file_moved_out | R3 move_failed | R4 repository_unavailable_before_moves | R5 advance_filesystem_applied | R6 catalog_commit | R7 catalog_commit_error |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | -> prepared ; refused(asset-gone) ; refused(journal-running) — T:service.go:251-259, Qo:1-23. `asset-gone` when, inside the R1 transaction, an Asset of the request's View no longer exists (amendment 015, G18). `journal-running` when, inside the same transaction, a `running` Restore journal names one of its entries (its request ended early, R7, R9, R14, or its recovery was blocked, R12): answered `repository/busy`, and the refusal wakes the `trash-maintenance` loop so that the recovery pass runs now, not at the hour (amendment 051, remedy 1) | refused(no moves before the journal) — T:restore.go:141-150 | refused(no move to undo) — T:restore.go:149-160 | refused(no journal to fail) — T:restore.go:137-141 | refused(no journal) — Qo:36-44 | refused(no journal) — T:restore.go:180 | refused(nothing to commit) — T:restore.go:180 |
| prepared | refused(UNIQUE request_id) — M:742 | -> prepared — T:restore.go:150 | -> rolled_back ; -> prepared — (the files the moves took out are put back, and only those (amendment 052); `FailLifecycleOperation` phase `failed`, written only when every rollback step succeeded; a refused step is R15, amendment 138) T:restore.go:158-160, :173-176, T:service.go:308-329; `prepared` when the failure transaction fails or is withdrawn: `failJournal` logs "close failed lifecycle journal" and returns nothing (T:service.go:308-329, :326-328), the request answers the move failure and the journal stays `running` for R11 (amendment 500) | -> rolled_back ; -> prepared — T:restore.go:169-172; `prepared` when the failure transaction fails or is withdrawn: `failJournal` logs "close failed lifecycle journal" and returns nothing (T:service.go:308-329, :326-328), the request answers the move failure and the journal stays `running` for R11 (amendment 500) | -> filesystem_applied — T:restore.go:177 | refused(commit only follows R5) — T:restore.go:177-182 | refused(same) — T:restore.go:177-182 |
| filesystem_applied | refused(UNIQUE request_id) — M:742 | refused(moves finished before the advance) — T:restore.go:149-165 | refused(no failure branch after the advance) — T:restore.go:173-182 | refused(same) — T:restore.go:169-176 | refused(already applied) — T:restore.go:177-179 | -> catalog_committed — (advance is inside the commit transaction) T:restore.go:282-287 | -> filesystem_applied — (error returned, journal left) T:restore.go:180-182 |
| catalog_committed | refused(UNIQUE request_id) — M:742 | refused(moves are done) — T:restore.go:149-165 | refused(no rollback after the commit) — T:restore.go:173-182 | refused(same) — T:restore.go:169-176 | refused(already past) — T:restore.go:177-179 | refused(already committed) — T:restore.go:180 | refused(same) — T:restore.go:180 |
| completed | refused(UNIQUE request_id) — M:742 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:42-43 |
| rolled_back | refused(UNIQUE request_id) — M:742 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:68-69 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:42-43 | refused(WHERE status = 'running') — Qo:42-43 |

| State | R8 finish_cleanup | R9 finish_blocked | R10 crash_or_restart | R11 recover | R12 recover_blocked | R13 concurrent_action | R14 context_cancel_or_shutdown |
| --- | --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(no journal) — T:restore.go:293-316 | refused(no journal) — T:restore.go:298-307 | -> (none) — (nothing persisted, trash untouched) T:restore.go:99-139 | refused(no journal row) — Qo:31-34 | refused(same) — Qo:31-34 | -> (none) — (answers busy) T:restore.go:69-75, T:claims.go:31-47 | -> (none) — T:restore.go:112-139 |
| prepared | refused(cleanup only after catalog_committed) — T:restore.go:183 | refused(same) — T:restore.go:298-307 | -> prepared — (0..n files already at restored paths) T:restore.go:141-165 | -> completed ; -> catalog_committed ; -> prepared — (roll forward the moved files, leave unmoved files in the trash, then cleanup; audit `recovered`) T:recover.go:223-277. `catalog_committed` when the commit transaction succeeded and the record removal or the completion did not (the old recovery returns its error there, T:recover.go:259-273; the next pass finishes by the `catalog_committed` row); `prepared` when the repositories could not be opened or the commit failed, so nothing was committed (amendment 253) | -> prepared — (row left for the next pass) T:recover.go:49-56 | refused(journal claims held; `errInFlight` skips it) — T:recover.go:77-94 | -> prepared — T:restore.go:177-179 |
| filesystem_applied | refused(same) — T:restore.go:183 | refused(same) — T:restore.go:298-307 | -> filesystem_applied — T:restore.go:177-182 | -> completed ; -> catalog_committed ; -> filesystem_applied — (commit, cleanup; audit `recovered`) T:recover.go:223-277; `catalog_committed` and `filesystem_applied` as in row `prepared` (amendment 253) | -> filesystem_applied — T:recover.go:49-56 | refused(same claims) — T:recover.go:77-94 | -> filesystem_applied — T:restore.go:180-182 |
| catalog_committed | -> completed — (audit `succeeded`) T:restore.go:309-315 | -> catalog_committed — (warning logged; journal stays for recovery) T:restore.go:304-307 | -> catalog_committed — T:restore.go:180-183 | -> completed — (`finishRestore`; audit `succeeded`, or `recovered` with `not_moved` when the record of a move whose file is still in the trash stays; recovery removes a move's record only when no file is at its trash path, amendment 050; recovery returns nil even if the cleanup is blocked) T:recover.go:219-222, T:restore.go:293-316 | -> catalog_committed — (cleanup blocked; no error reported by `Recover`) T:recover.go:219-222, T:restore.go:304-307 | refused(claims held until Restore returns) — T:restore.go:92-96, :183 | -> catalog_committed — T:restore.go:183 |
| completed | refused(nothing to do) — Qo:55-56 | refused(same) — Qo:55-56 | -> completed — Qo:46-57 | refused(not listed) — Qo:31-34 | refused(not listed) — Qo:31-34 | refused(entries are present; Restore of a non-trashed Asset is `not_trashed`) — T:restore.go:86-91 | -> completed — Qo:46-57 |
| rolled_back | refused(nothing to do) — Qo:55-56 | refused(same) — Qo:55-56 | -> rolled_back — Qo:59-70 | refused(not listed) — Qo:31-34 | refused(not listed) — Qo:31-34 | refused(entries still trashed; a new Restore is a new request) — T:restore.go:74-91 | -> rolled_back — Qo:59-70 |

Added column: an event the design adds (amendment 138).

| State | R15 rollback_refused |
| --- | --- |
| (none) | refused(no move to undo) — no journal, nothing moved |
| prepared | -> prepared — the journal is left for R11, which decides per move from the disk by the decision table below (a file at its restored path is counted as moved, a file still in the trash stays `trashed`); the files stay where they are until then |
| filesystem_applied | refused(no rollback after the advance) — T:restore.go:173-182 |
| catalog_committed | refused(no rollback after the commit) — T:restore.go:173-182 |
| completed | refused(WHERE status = 'running') — Qo:68-69 |
| rolled_back | refused(WHERE status = 'running') — Qo:68-69 |

## Decision tables

Copied from the input: they refine the `crash-restart` cells above by what recovery finds on disk and in the journal. They are part of the table: recovery implements each row.

### Recovery of an operation left `running`, by phase
`recoverRestore` reads `operation.Phase` once, to split `catalog_committed` from the rest (T:recover.go:219-222).
The evidence `observe` (DESIGN 6.8) takes per move is two facts: "the file is in the trash" and "a file is at the
restored path, and whether it is the same file (`SameFile`)" (amendment 016).

| Journal phase at crash | Disk situation per move | What recovery does | Cite |
| --- | --- | --- | --- |
| prepared | file still in the trash, nothing at the restored path (move not done) | skipped: the file stays in the trash and the entry stays `trashed`; the move is NOT rolled back and not retried; counted in `not_moved`; its trash record stays (a record is removed only when no file is at its trash path, amendment 050). A move that was done and whose restored file the user then removed (no file in the trash, nothing at the restored path) reads the same, and its record, which has no file, is removed by the same rule | T:recover.go:239-245, :275-276, amendment 050 |
| prepared | file still in the trash and a **different** file at the restored path (`SameFile` false: the path was taken after R1) | not moved: the file stays in the trash and the entry stays `trashed`; counted in `not_moved`. A move of a Restore counts as done only when its file is no longer in the trash, or the two names are one file (amendment 016; the old `locate` answered "moved" whenever the destination existed) | amendment 016; T:recover.go:111-136 |
| prepared / filesystem_applied | file at the restored path only | counted as moved: `InspectMedia` of the file, entry committed at `restored_path` by `repository-entry` C2: `present` when its stat equals the trashed tuple, else `pending_hash` (amendment 017) | T:recover.go:239-254 |
| prepared / filesystem_applied | file at both the restored path and the trash path (link done, unlink not), and `SameFile(restored, trash name)` (device and inode) | `DropDuplicateLink(keep=restored, drop=trash name)`, then counted as moved | T:recover.go:111-136 |
| prepared / filesystem_applied | all files at restored paths | all committed `present`; then trash records removed; then journal completed with audit `recovered`, details `{files, not_moved}` | T:recover.go:259-277 |
| prepared / filesystem_applied | a repository of the journal no longer exists | its moves skipped (not counted) | T:recover.go:99-108, :228-230 |
| any running phase | a repository offline / in maintenance | `Recover` returns the error; the journal stays; retried hourly | T:recover.go:225-258 |
| catalog_committed | entries already `present` (or, when recovery reached the phase from `prepared`, only those of the moves it found done); trash directories/sidecars may remain | `finishRestore` goes over every move of the payload and removes the trash record of a move **only when no file is at its trash path** (one `Stat` per move, which `observe` takes); it completes the journal with audit `succeeded`, or `recovered` with `not_moved` when a move's record stays (its file is still in the trash and its entry `trashed`). If repositories cannot be opened it only logs and leaves the journal (amendment 050, remedy 1: the journal does not record which moves recovery committed, and the old rule removed the sidecar of a file still in the trash) | T:recover.go:219-222, T:restore.go:293-316, amendment 050 |

Recovery of the commit step itself: `CommitRestore` treats a restored path that a scan already indexed and bound to this Asset as owning the file: the trashed row is deleted and the scan's entry stays (T:recover.go:259, L:118-125; `repository-entry` C3). A live row there that is bound to no Asset is deleted in the same transaction and the trashed row becomes present (`repository-entry` C7, amendment 014); a row bound to another Asset leaves the trashed row as it is (`TODO(port)`, C3).

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
