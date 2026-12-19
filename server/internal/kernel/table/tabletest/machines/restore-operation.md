# restore-operation

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/restore-operation.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/backup` (the table is declared there with `table.New("restore-operation", ...)`) |
| Kind | disk |
| State lives in | restore operation record beside the journal |
| Only writer | `backup/ops.Journal` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent); for a marker event (E1's failure write, E2, E3, E5 to E11): no receipt of the marker's operation, the file absent or of another operation (RO:93-105; amendment 538) | yes |  |  |
| staged | Receipt written before the marker | yes | no | RO:60-69 |
| restart_requested | Hand-off committed; runtime restart requested | no | no | RO:192-205 |
| installing | New generation is reconciling the swap | no | no | RS:187-189 |
| verifying | Active catalog installed (`active_installed` or `verified`); health running | no | no | RS:193-195,349-361 |
| completed | Health passed | no | yes | RS:196-198,405-413 |
| rolling_back | Failed health; rollback in progress | no | no | RS:190-192,503-512 |
| rolled_back | Previous catalog restored | no | yes | RS:579-612 |
| failed | Could not stage, accept, install, or roll back | no | only once the marker is gone: while the marker of its operation is kept (E10, E11, or E3 before the marker removal) the next start retries the apply and the receipt follows the marker again (E5 to E9; amendment 026, remedy a). `.../latest` tells a client that stopped polling at `failed` of the later outcome | RO:221-251 |

Initial: `(none)`, `staged`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 stage | `StageRestoreTracked` writes the receipt then the marker; a marker write failure marks `failed` (`restore_stage_failed`). The failure write is E1 again, stepped from the receipt the stage just wrote (`staged`), or from `(none)` when the receipt of the marker's operation is not read (amendment 538). | RS:128-157 |
| E2 accept | `MarkPendingRestoreRestartRequested`. | RO:192-205; SB:175-183 |
| E3 acceptance_failed | Mark fails: `CancelStagedRestore` marks `failed` (`restore_acceptance_failed`). | SB:176-183; RO:254-274 |
| E4 restart_rejected | Browser/stream callback finds the marker no longer matches the operation (`FailRestoreOperationIfCurrent`) or the restart hook is missing (`CancelStagedRestore`). | SB:188-206; RO:221-238 |
| E5 startup_apply | `ApplyPendingRestore` begins; status follows marker state. | RS:183-203 |
| E6 installed | Marker reaches `verified`: receipt set to `verifying`. | RS:349-361 |
| E7 health_ok | `completePendingRestore`. | RS:405-413 |
| E8 health_failed | `RollbackPendingRestoreWithCause`: set `rolling_back`. | RS:503-512 |
| E9 rollback_done | Previous catalog restored and verified. | RS:579-612 |
| E10 install_error | `ApplyPendingRestore` errored: `FailPendingRestoreOperation` (`restore_install_failed`). | AP:165-171; RO:240-252 |
| E11 rollback_error | Rollback could not complete: `FailPendingRestoreOperation` (`restore_rollback_failed`). | AP:206-215 |
| E12 new_restore | A later restore replaces the file with a fresh receipt. | RS:128-157 |
| E13 orphan_settled | Before every apply of `app.Run` (process start, and each in-process restart after the 8.3 quiesce of Restore commands; amendment 137): the receipt is not terminal and there is no marker, so the request that wrote it died or failed between its receipt and its marker. Done only there, where no request can be between the two writes. Best effort (amendment 538): an unreadable receipt, a status no State names, or a failed write is logged and the apply goes on; the old server had no E13 and started. | amendment 027 (remedy a), amendment 137 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 stage | E2 accept | E3 acceptance_failed | E4 restart_rejected | E5 startup_apply | E6 installed |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | -> staged ; -> failed — RO:60-69; `-> failed` is E1's failure write after the marker write failed (`restore_stage_failed`, RS:145-152), which makes the receipt from the marker when the marker's operation has none (RO:162-167; amendment 538) | refused(`os.ErrNotExist` from marker read) ; -> restart_requested ; -> (none) — refused with no marker (RO:192-195); a kept marker whose operation has no receipt (the file absent or of another operation) has it made from the marker (RO:162-167); a marker with an empty operation_id writes nothing (RO:159-161) (amendment 538) | refused(no marker) ; -> failed ; -> (none) — refused with no marker (RO:254-258); otherwise as E2: the receipt made from the marker, or nothing written for an empty operation_id (RO:159-167, :264; amendment 538) | -> (none) — (no receipt: returns nil) RO:222-225 | -> (none) ; -> installing ; -> verifying ; -> rolling_back ; -> completed — the status the marker's state names, the receipt made from the marker when its operation has none (RS:183-203; RO:162-167); `-> (none)` with no marker (RS:170-173) or an empty operation_id (RS:183; RO:159-161) (amendment 538) | -> verifying ; -> (none) — as E5: the receipt made from the marker, or nothing written for an empty operation_id (RS:349-361; RO:159-167; amendment 538) |
| staged | -> staged ; -> failed — (overwritten by a new operation, only if no marker; same file) RS:122-146; `-> failed` is E1's failure write on the receipt it just wrote, after the marker write failed (`restore_stage_failed`, RS:145-152; amendment 538) | -> restart_requested — RO:192-205 | -> failed — RO:264-267 | -> failed — RO:221-238 | -> installing ; -> verifying ; -> rolling_back — the status the marker's state names (`installing`, `verifying` or `rolling_back`), whatever the receipt read: its writes during apply are best effort and can be behind the marker by any number of steps (RS:183-203, unconditional; amendment 025) | -> verifying — (reachable in one apply) RS:349-361 |
| restart_requested | -> staged — (new operation replaces it, no marker) RS:122-146 | -> restart_requested | -> failed — the accept's rename landed and its directory sync failed (RO:148-154); the marker is still staged (SB:156-159) and CancelStagedRestore writes failed (SB:175-184; RO:259-267); a marker not staged cannot meet E3, which runs only inside the request (amendment 537) | -> failed — RO:221-238 | -> installing ; -> verifying ; -> rolling_back — the status the marker's state names (`installing`, `verifying` or `rolling_back`), whatever the receipt read: its writes during apply are best effort and can be behind the marker by any number of steps (RS:183-203, unconditional; amendment 025) | -> verifying — RS:349-361 |
| installing | refused(marker exists) — RS:115-117 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(RO:259-261) | -> failed — RO:221-238 (only if still current and non-terminal) | -> installing ; -> verifying ; -> rolling_back — the status the marker's state names (`installing`, `verifying` or `rolling_back`), whatever the receipt read: its writes during apply are best effort and can be behind the marker by any number of steps (RS:183-203, unconditional; amendment 025) | -> verifying — RS:349-361 |
| verifying | refused(RS:115-117) | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(RO:259-261) | -> failed — RO:221-238 | -> installing ; -> verifying ; -> rolling_back — the status the marker's state names (`installing`, `verifying` or `rolling_back`), whatever the receipt read: its writes during apply are best effort and can be behind the marker by any number of steps (RS:183-203, unconditional; amendment 025) | -> verifying |
| completed | -> staged — (new restore replaces the terminal receipt) RS:128-157 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(terminal: no change) — RO:229-231 | -> completed — E5 writes the status of a kept completed marker (RS:196-198; amendment 537) | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| rolling_back | refused(marker exists) — RS:115-117 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(RO:259-261) | -> failed — RO:221-238 | -> installing ; -> verifying ; -> rolling_back — the status the marker's state names (`installing`, `verifying` or `rolling_back`), whatever the receipt read: its writes during apply are best effort and can be behind the marker by any number of steps (RS:183-203, unconditional; amendment 025) | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| rolled_back | -> staged — RS:128-157 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(terminal) — RO:229-231 | -> rolling_back — a marker kept in previous_restored after the rolled_back write (an error or a crash at RS:595-609): the status the marker names (RS:183-203; amendment 537) | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| failed | -> staged — RS:128-157 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(terminal) — RO:229-231 | -> failed ; -> installing ; -> verifying ; -> rolling_back ; -> completed — a `failed` receipt of the marker's own operation follows the marker again (an install or rollback error keeps the marker, and the next start retries it: `restore-journal` E7): the status the marker's state names; `-> failed` when the marker is of another operation (RS:183-203, RO:158-188, unconditional; amendment 026, remedy a); `-> completed` for a kept `completed` marker (RS:196-198; amendment 537) | -> verifying — the receipt of the marker's own operation (RS:349-361; amendment 026) |

| State | E7 health_ok | E8 health_failed | E9 rollback_done | E10 install_error | E11 rollback_error | E12 new_restore |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | -> completed ; -> (none) — the completion's write makes the receipt from the marker when its operation has none (RS:405-413; RO:162-167); `-> (none)` with no marker or an empty operation_id (RO:159-161) (amendment 538) | -> rolling_back ; -> (none) — as E7 (RS:503-512; RO:159-167; amendment 538) | -> rolled_back ; -> (none) — as E7 (RS:579-594; RO:159-167; amendment 538) | -> failed ; -> (none) — FailPendingRestoreOperation writes nothing with no marker (RO:240-246) or an empty operation_id (RO:159-161), and otherwise makes the receipt from the marker (RO:162-167) (AP:164-171; amendment 538) | -> failed ; -> (none) — as E10, after the rollback's error (AP:197-210; amendment 538) | -> staged — RO:60-69 |
| staged | -> completed — the receipt can be behind the marker (a crash, or a skipped best-effort write); completion writes `completed` unconditionally (RS:405-413; amendment 025) | -> rolling_back — the receipt can be behind the marker (RS:503-512; amendment 025) | -> rolled_back — the receipt can be behind the marker (RS:579-590; amendment 025) | -> failed — RO:240-252 | -> failed — as E10, after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) | -> staged |
| restart_requested | -> completed — the receipt can be behind the marker (a crash, or a skipped best-effort write); completion writes `completed` unconditionally (RS:405-413; amendment 025) | -> rolling_back — the receipt can be behind the marker (RS:503-512; amendment 025) | -> rolled_back — the receipt can be behind the marker (RS:579-590; amendment 025) | -> failed — RO:240-252 | -> failed — as E10, after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) | -> staged |
| installing | -> completed — the receipt can be behind the marker (a crash, or a skipped best-effort write); completion writes `completed` unconditionally (RS:405-413; amendment 025) | -> rolling_back — the receipt can be behind the marker (RS:503-512; amendment 025) | -> rolled_back — the receipt can be behind the marker (RS:579-590; amendment 025) | -> failed — RO:240-252 | -> failed — as E10, after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) | refused(marker exists) — RS:115-117 |
| verifying | -> completed — RS:405-413 | -> rolling_back — RS:503-512 | -> rolled_back — the receipt can be behind the marker (RS:579-590; amendment 025) | -> failed — RO:240-252 | -> failed — as E10, after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) | refused(RS:115-117) |
| completed | -> completed — (idempotent) RS:405-413 | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> failed — FailPendingRestoreOperation writes failed whatever the receipt reads while a marker is kept (AP:164-171; RO:240-252, :158-188); the cleanup or the removals after the terminal write failed (RS:415-430, :595-609), or for failed a skipped E5 write (amendments 025, 537) | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> staged |
| rolling_back | -> completed — the receipt can be behind the marker (a crash, or a skipped best-effort write); completion writes `completed` unconditionally (RS:405-413; amendment 025) | -> rolling_back | -> rolled_back — RS:579-612 | -> failed — `ApplyPendingRestore` continues a rollback the marker names, and its error is answered by `FailPendingRestoreOperation`, which writes `failed` whatever the receipt read (AP:165-171; RO:240-252, :158-183) (amendment 253; was refused by the default of questions.md F, which left the receipt `rolling_back`) | -> failed — RO:240-252 | refused(RS:115-117) |
| rolled_back | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> rolling_back — E5's best-effort write skipped beside a kept previous_restored marker (RS:503-512; amendments 025, 537) | -> rolled_back — (idempotent) | -> failed — FailPendingRestoreOperation writes failed whatever the receipt reads while a marker is kept (AP:164-171; RO:240-252, :158-188); the cleanup or the removals after the terminal write failed (RS:415-430, :595-609), or for failed a skipped E5 write (amendments 025, 537) | -> failed — as E10, after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) | -> staged |
| failed | -> completed — the receipt of the marker's own operation (RS:405-413; amendment 026) | -> rolling_back — the receipt of the marker's own operation (RS:503-512; amendment 026) | -> rolled_back — the receipt of the marker's own operation (RS:579-590; amendment 026) | -> failed — FailPendingRestoreOperation writes failed whatever the receipt reads while a marker is kept (AP:164-171; RO:240-252, :158-188); the cleanup or the removals after the terminal write failed (RS:415-430, :595-609), or for failed a skipped E5 write (amendments 025, 537) | -> failed — as E10, after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) | -> staged |

Added column: an event the design adds (amendment 027).

| State | E13 orphan_settled |
| --- | --- |
| (none) | -> (none) — no receipt |
| staged | -> failed — `RestoreOperationDTO.problem` is the `backup/restore-failed` ProblemReference the old server renders for every failed receipt (`legacy: server/internal/api/system/backup_types.go:59`); the internal code `restore_stage_failed` of a failed marker write (`legacy: server/internal/catalog/backup/restore.go:149`) is not stored in the receipt (`restore_operation.go:158-187`) and is not observable (amendment 137). The old server left such a receipt `staged` until the next restore (amendment 027) |
| restart_requested | -> failed — as `staged` |
| installing | -> failed — as `staged`; unreachable with amendment 025 (a marker is removed only after E7 or E9 wrote a terminal status), kept for a receipt write that failed |
| verifying | -> failed — as `installing` |
| completed | -> completed — terminal; nothing to settle |
| rolling_back | -> failed — as `installing` |
| rolled_back | -> rolled_back — terminal; nothing to settle |
| failed | -> failed — terminal once no marker is kept (amendment 026) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E5 startup_apply | `-> (none) ; -> installing ; -> verifying ; -> rolling_back ; -> completed` | amendment 538: the status the marker names, the receipt made from the marker; nothing written with no marker or an empty operation_id (RS:183-203; RO:159-167) |
| (none) | E6 installed | `-> verifying ; -> (none)` | amendment 538: as E5 (RS:349-361; RO:159-167) |
| installing | E2 accept | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| verifying | E2 accept | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| completed | E2 accept | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| completed | E3 acceptance_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| completed | E5 startup_apply | `-> completed` | E5 writes the status of a kept completed marker (RS:196-198; amendment 537) |
| completed | E6 installed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rolling_back | E2 accept | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rolling_back | E6 installed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rolled_back | E2 accept | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rolled_back | E3 acceptance_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rolled_back | E5 startup_apply | `-> rolling_back` | a marker kept in previous_restored after the rolled_back write: the status the marker names (RS:183-203, :595-609; amendment 537) |
| rolled_back | E6 installed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | E2 accept | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| failed | E3 acceptance_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (none) | E7 health_ok | `-> completed ; -> (none)` | amendment 538: as E5 (RS:405-413; RO:159-167) |
| (none) | E8 health_failed | `-> rolling_back ; -> (none)` | amendment 538: as E5 (RS:503-512; RO:159-167) |
| (none) | E9 rollback_done | `-> rolled_back ; -> (none)` | amendment 538: as E5 (RS:579-594; RO:159-167) |
| (none) | E10 install_error | `-> failed ; -> (none)` | amendment 538: FailPendingRestoreOperation, nothing written with no marker or an empty operation_id (AP:164-171; RO:159-167, :240-252) |
| (none) | E11 rollback_error | `-> failed ; -> (none)` | amendment 538: as E10, after the rollback's error (AP:197-210; RO:159-167, :240-252) |
| staged | E11 rollback_error | `-> failed` | FailPendingRestoreOperation after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) |
| restart_requested | E11 rollback_error | `-> failed` | FailPendingRestoreOperation after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) |
| installing | E11 rollback_error | `-> failed` | FailPendingRestoreOperation after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) |
| verifying | E11 rollback_error | `-> failed` | FailPendingRestoreOperation after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) |
| completed | E8 health_failed | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| completed | E9 rollback_done | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| completed | E10 install_error | `-> failed` | FailPendingRestoreOperation writes failed whatever the receipt reads while a marker is kept (AP:164-171; RO:240-252); the cleanup after the completed write failed (RS:415-430; amendment 537) |
| completed | E11 rollback_error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rolling_back | E10 install_error | `-> failed` | `FailPendingRestoreOperation` writes `failed` whatever the receipt read (RO:240-252; amendment 253) |
| rolled_back | E7 health_ok | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| rolled_back | E8 health_failed | `-> rolling_back` | E5's best-effort write skipped beside a kept previous_restored marker (RS:503-512; amendments 025, 537) |
| rolled_back | E10 install_error | `-> failed` | as `completed`; the removals after the rolled_back write failed (RS:595-609; amendment 537) |
| rolled_back | E11 rollback_error | `-> failed` | FailPendingRestoreOperation after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) |
| failed | E10 install_error | `-> failed` | as `completed`; E5's best-effort write skipped (amendments 025, 537) |
| failed | E11 rollback_error | `-> failed` | FailPendingRestoreOperation after the rollback's error (AP:197-210; RO:240-252); the receipt behind the marker when E8's write was skipped, or rolled_back when the removals of RS:595-609 failed (amendments 025, 537) |
