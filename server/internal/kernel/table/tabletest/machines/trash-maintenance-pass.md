# trash-maintenance-pass

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/trash-maintenance-pass.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/trash` (the table is declared there with `table.New("trash-maintenance-pass", ...)`) |
| Kind | memory |
| State lives in | ops.Maintenance (one loop per run generation; the generation does not end until the loop has returned: it is joined by `trash/ops.Quiesce`, DESIGN 8.3, amendment 070) |
| Only writer | `ops.Maintenance` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| not_started | before `go runTrashMaintenanceLoop(...)` | yes | no | server/app/app.go:704 |
| pass_recover | step 1: `assetTrash.Recover(ctx)`: reconcile journals left `running` | no | no | TM:26-28 |
| pass_reconcile | step 2: `privateRecovery.ReconcileAll(ctx)`: rebuild/adopt inherited trash (held) and reassociate Studio records | no | no | TM:29-34 |
| pass_expire | step 3: `assetTrash.Expire(ctx, retention)` | no | no | TM:35-40 |
| idle | waiting on the hourly ticker | no | no | TM:43-52 |
| stopped | `ctx.Done()` observed in the select | no | yes | TM:46-47 |

Initial: `not_started`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| M1 start | the goroutine is launched once during startup, after the startup `Recover` and `PrepareRepositories` | server/app/app.go:689-705 |
| M2 step_ok | a step returns nil | TM:26-40 |
| M3 step_error | a step returns an error; it is logged unless `ctx.Err() != nil`; the pass continues with the next step | TM:26-28, :29-31, :35-37 |
| M4 tick | `time.NewTicker(time.Hour)` fires (`trashMaintenanceInterval`), or a `begin_journal` refused `journal-running` notifies the loop's `wait.Signal` (amendment 051). Each cell reads the same for that wake: before the loop's `Waiter` exists it is no wake (`not_started`), during a pass it is held and coalesced with the tick (E277), in `idle` it starts the pass, and after `stopped` nothing waits (amendment 536) | TM:16, :43-51, amendments 051, 536 |
| M5 ctx_done | the server context is cancelled (shutdown) | TM:46-47 |
| M6 process_crash | the process dies; nothing is persisted | no code; first pass at next start (TM:42) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | M1 start | M2 step_ok | M3 step_error | M4 tick | M5 ctx_done | M6 process_crash |
| --- | --- | --- | --- | --- | --- | --- |
| not_started | -> pass_recover — (`pass()` runs once immediately) TM:42 | refused(no step running) — TM:42 | refused(no step running) — TM:42 | refused(ticker not created yet) — TM:43 | -> stopped — accepted open item (questions.md E): the loop checks its stop before the first pass. Old cell: -> not_started (the goroutine's first action is `pass()`; with a cancelled context the steps return errors, then the loop exits) TM:42-48 | -> not_started |
| pass_recover | refused(started once) — server/app/app.go:704 | -> pass_reconcile — TM:29 | -> pass_reconcile — (warning "interrupted trash operations wait for their repositories") TM:26-29 | -> pass_recover — (the tick is held in the ticker channel and handled after the pass; a slow pass makes the next one start at once) TM:43-51 | -> pass_recover — (not interrupted explicitly; recovery checks the stop between two moves and between two journals, and the loop exits at the next wait; shutdown joins it before the next generation, amendment 070) TM:42, :46-48 | -> not_started — (next start re-runs it) |
| pass_reconcile | refused(started once) — server/app/app.go:704 | -> pass_expire — TM:35 | -> pass_expire — (warning "private recovery pass") TM:29-31 | -> pass_reconcile — (tick buffered) TM:43-51 | -> pass_reconcile — (as above) TM:46-48 | -> not_started |
| pass_expire | refused(started once) — server/app/app.go:704 | -> idle — (first pass: ticker created after `pass()` returns) TM:42-43 | -> idle — (warning "expire trashed files") TM:35-37 | -> pass_expire — (tick buffered) TM:43-51 | -> pass_expire — (as above; expiry checks the stop between two unlinks, amendment 070) TM:46-48 | -> not_started |
| idle | refused(started once) — server/app/app.go:704 | refused(no step running) — TM:44-52 | refused(no step running) — TM:44-52 | -> pass_recover — (`pass()`) TM:48-50 | -> stopped — (`return`; the ticker is stopped by `defer`) TM:44-47 | -> not_started |
| stopped | refused(goroutine ended) — TM:47 | refused(ended) — TM:47 | refused(ended) — TM:47 | refused(ticker stopped) — TM:44 | refused(already stopped) — TM:47 | -> not_started |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| not_started | M5 ctx_done | `-> stopped` | accepted open item (questions.md E, migration/QUESTIONS.md): the loop checks its stop before the first pass |
