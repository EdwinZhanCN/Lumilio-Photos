# restore-journal

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/restore-journal.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/backup` (the table is declared there with `table.New("restore-journal", ...)`) |
| Kind | disk |
| State lives in | pending-restore marker beside the active catalog (`<db>.pending-restore.json`) |
| Only writer | `backup/ops.Journal` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## States

| State | Layout it names | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | no instance exists (pseudo-state: the row or key is absent) | yes |  |  |
| staged | marker written; active unchanged; restore point and staged copy may be mid-creation | yes | no | RS:128-150,220-305 |
| previous_preserved | active renamed to `.restore-previous`; staged copy waiting to be activated | no | no | RS:296-305,306-336 |
| active_installed | staged copy renamed to active; previous retained | no | no | RS:306-336,337-363 |
| verified | installed catalog passed identity check; waiting for runtime health | no | no | RS:337-363 |
| completed | health passed; marker kept until cleanup ends | no | no (marker then removed) | RS:394-433 |
| rollback_started | rollback begun from active_installed or verified | no | no | RS:515-519 |
| failed_preserved | restored-but-failed catalog renamed to `.failed-restore`; previous still aside | no | no | RS:551-578 |
| previous_restored | previous renamed back to active | no | no | RS:551-578 |

Initial: `(none)`, `staged`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 stage | `Restore` API: validate snapshot, refuse if marker or restore artifacts exist, write operation receipt, write marker `staged` (exclusive create). | RS:93-150; SB:148-186 |
| E2 startup_apply | Each run generation begins with `ApplyPendingRestore`: reconciles the marker with the on-disk layout, advancing as far as it can; returns "applied" once at `verified`. | RS:160-375; AP:165-175 |
| E3 health_ok | After the new runtime is up, settings readable, users exist: `CompletePendingRestore`. | AP:991-1012; RS:377-433 |
| E4 health_failed | Runtime start fails (any error) while a restore is applied: rollback with cause `restore_runtime_failed`. | AP:193-221; RS:449-470 |
| E5 cancel_staged | The API cannot durably mark restart requested or the restart hook is missing: `CancelStagedRestore` removes the marker (state must be `staged`). | RO:254-274; SB:175-183,198-206 |
| E6 crash | Process dies between a rename and the marker write, or at any other point. Next startup is E2 (or E4 handling) with the layout deciding. | RS:160-163,629-655 |
| E7 apply_error | `ApplyPendingRestore` returns an error (ambiguous or invalid layout, identity mismatch, snapshot invalid). | RS:164-375; AP:165-171 |
| E8 second_restore_request | Another stage request while a marker exists. | RS:115-117 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 stage | E2 startup_apply | E3 health_ok | E4 health_failed |
| --- | --- | --- | --- | --- |
| (none) | -> staged — RS:138-150 | -> (none) — (no marker: `false, nil`) RS:170-173 | -> (none) — resolved (undecided in the input): default: nothing to do. | -> (none) — resolved (undecided in the input): default: nothing to do. |
| staged | refused(`ErrRestoreInProgress`) — RS:115-117 | -> previous_preserved ; -> active_installed ; -> verified — -> verified (passes through previous_preserved and active_installed in one call; copies snapshot to staged, creates restore point, swaps) RS:220-363 | refused(`cannot complete pending restore in state "staged"`) — RS:397 | refused(`cannot roll back pending restore in state "staged"`) — RS:614 |
| previous_preserved | refused(RS:115-117) | -> active_installed ; -> verified — -> verified (activates the staged copy if active is missing, else continues) RS:306-363 | refused(state check RS:397) | refused(`cannot roll back ... in state "previous_preserved"`) — RS:614 |
| active_installed | refused(RS:115-117) | -> verified — RS:337-363 | refused(state check RS:397) | -> rollback_started — RS:515-519 |
| verified | refused(RS:115-117) | -> verified — (returns applied=true again) RS:365-366 | -> completed — then (none) (marker removed after cleanup) RS:399-433 | -> rollback_started — RS:515-519 |
| completed | refused(RS:115-117) | -> (none) — (finishes cleanup, removes marker) RS:211-213 | -> (none) — (idempotent: completes cleanup) RS:394-433 | refused(`cannot roll back pending restore in state "completed"`) — RS:614 |
| rollback_started | refused(RS:115-117) | -> (none) — (rollback runs to completion: layout decides; restored previous becomes active) RS:205-209,520-612 | refused(state check RS:397) | -> failed_preserved — RS:520-550 |
| failed_preserved | refused(RS:115-117) | -> (none) — (rollback continues: previous renamed back; marker removed) RS:205-209,530-585 | refused(state check RS:397) | -> previous_restored — RS:551-578 |
| previous_restored | refused(RS:115-117) | -> (none) — (verifies identity, records `rolled_back`, removes failed copy and marker) RS:205-209,579-612 | refused(state check RS:397) | -> (none) — RS:579-612 |

| State | E5 cancel_staged | E6 crash | E7 apply_error | E8 second_restore_request |
| --- | --- | --- | --- | --- |
| (none) | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> (none) — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> staged — (same as E1) RS:138-150 |
| staged | -> (none) — RO:254-274 | -> staged — (marker unchanged; partial staged copy discarded and recreated on next apply) RS:262-275 | -> staged — (marker unchanged; error surfaces, startup stops; operation marked `failed` with `restore_install_failed`) RS:164-375; AP:165-171 | refused(`ErrRestoreInProgress`) — RS:115-117 |
| previous_preserved | refused(only staged can be cancelled) — RO:259-261 | -> previous_preserved — (layout decides next step) RS:306-336 | -> previous_preserved — (error; startup stops) | refused(RS:115-117) |
| active_installed | refused(RO:259-261) | -> active_installed | -> active_installed — (startup stops; since `HasAppliedRestore` is true the loop attempts rollback) AP:193-221 | refused(RS:115-117) |
| verified | refused(RO:259-261) | -> verified — (a crash after verification re-runs the health path) | -> verified | refused(RS:115-117) |
| completed | refused(RO:259-261) | -> completed — (next startup finishes cleanup, never rolls back a healthy restore) RS:211-213,377-380 | -> completed | refused(RS:115-117) |
| rollback_started | refused(RO:259-261) | -> rollback_started — (layout decides) RS:520-550 | -> rollback_started — (startup returns the error with `restore_rollback_failed` recorded) AP:206-215 | refused(RS:115-117) |
| failed_preserved | refused(RO:259-261) | -> failed_preserved — (layout decides) RS:551-578 | -> failed_preserved | refused(RS:115-117) |
| previous_restored | refused(RO:259-261) | -> previous_restored | -> previous_restored | refused(RS:115-117) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| (none) | E3 health_ok | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E4 health_failed | `-> (none)` | default: nothing to do. [input Open; questions.md F] |
| (none) | E5 cancel_staged | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (none) | E6 crash | `-> (none)` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| (none) | E7 apply_error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
