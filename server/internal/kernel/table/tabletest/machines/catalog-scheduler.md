# catalog-scheduler

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/catalog-scheduler.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/work` (the table is declared there with `table.New("catalog-scheduler", ...)`) |
| Kind | memory |
| State lives in | work.Deriver (one loop per run generation) |
| Only writer | `work.Deriver` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| not_started | Constructed; first `ScheduleOnce` run by the startup code | yes | no | AP:820-827 |
| deriving | Inside `ScheduleOnce`: repair OCR state, derive, `InsertMany` in batches of 256 | no | no | SC:99-139 |
| waiting | Blocked on `ctx.Done`, the timer, or the wake channel | no | no | SC:66-79 |
| stopped | Context cancelled | no | yes | SC:62-64,75 |

Initial: `not_started`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| E1 start | Startup calls `ScheduleOnce` once, then `go Run`. | AP:824-827 |
| E2 wake | A committed writer transaction that changed at least one row raises `catalog.Changed` (DESIGN 6.1). The old exception by operation kind (`catalog_work_state_repair`) is not carried over: the deriver's own repair transaction raises the signal only when it opened a pass (amendment 005). | SW:16-31; DESIGN 6.1 |
| E3 timer | Timer fires at `min(interval 30s, earliest deferred work due)` (scan not_before, asset-stage `retry_after`, sidecar `retry_after`). | SC:66-72,85-98 |
| E4 pass_error | `ScheduleOnce` fails (transient catalog or QueueDB error). | SC:55-62 |
| E5 ctx_done | Run context cancelled. | SC:62-64,75 |
| E6 continuation | River insert or short snooze settles; the `jobsSettled` callback passed to the River client is `catalogScheduleWake.Notify`, i.e. the same wake channel as E2. | AP:425; server/internal/ingest/queue/queue_setup.go:25-36,92 |
| E7 pass_done | `ScheduleOnce` returns without an error: every repair committed or changed nothing, every deriver was asked, every due delivery inserted. The loop then waits (amendment 153; the input has no event for the end of a successful pass). | SC:61-72 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | E1 start | E2 wake | E3 timer | E4 pass_error | E5 ctx_done | E6 continuation |
| --- | --- | --- | --- | --- | --- | --- |
| not_started | -> deriving — AP:824-827 | refused(signal channel keeps one pending signal; not consumed until Run) — SW:12-14,27-30 | -> not_started — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> stopped | refused(not-applicable) — resolved (undecided in the input): default: refuse |
| deriving | refused(Run is single goroutine) | -> deriving — (signal stays buffered, consumed after the pass) SW:27-30 | -> deriving — (timer reset only after the pass) SC:66-72 | -> waiting — (retry at `DeriverRetry`: the wait's deadline is `min(DeriverRetry, earliest due instant known)`; the first failure and the recovery are logged; DESIGN 7.3, amendment 008) SC:55-62 | -> stopped — SC:57-60 | -> deriving — (signal stays buffered, consumed after the pass) SW:27-30 |
| waiting | refused(already started) | -> deriving — SC:76 | -> deriving — SC:75 | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> stopped — SC:73-74 | -> deriving |
| stopped | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | -> stopped — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse | refused(not-applicable) — resolved (undecided in the input): default: refuse |

Added columns: an event the input lacks (amendment 153). Without it no cell leaves `deriving` after a successful pass: the old loop falls through to its wait (SC:61-72), and the model's `DPark` (`specs/catalog-scheduler/README.md`, "the table has no event for it") is this column.

| State | E7 pass_done |
| --- | --- |
| not_started | refused(not-applicable) — added column: no pass is running |
| deriving | -> waiting — added column: the wait's deadline is `min(DeriverIdle, earliest due instant)` (DESIGN 7.3); a signal raised during the pass is still there and ends the wait at once; the run of failed passes, if any, ends and its recovery is logged (amendment 008) |
| waiting | refused(not-applicable) — added column: no pass is running |
| stopped | refused(not-applicable) — added column: no pass is running |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| not_started | E3 timer | `-> not_started` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| not_started | E4 pass_error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| not_started | E6 continuation | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| waiting | E4 pass_error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| stopped | E1 start | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| stopped | E2 wake | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| stopped | E3 timer | `-> stopped` | environment event with no caller to refuse: no effect. Default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| stopped | E4 pass_error | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| stopped | E5 ctx_done | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
| stopped | E6 continuation | `refused(not-applicable)` | default: refuse [questions.md F: no line of the input decides the pair, so refuse] |
