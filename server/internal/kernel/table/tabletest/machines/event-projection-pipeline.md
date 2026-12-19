# event-projection-pipeline

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/event-projection-pipeline.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/event` (the table is declared there with `table.New("event-projection-pipeline", ...)`) |
| Kind | persisted |
| State lives in | event_projection_pipeline_state |
| Only writer | `event/store.Pipeline` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| Absent | no row (owner never had an Event fact change or rebuild request) | yes | no | n/a |
| pending | `source_revision > applied_revision` and `terminal_error IS NULL`: the scheduler will enqueue a projection job | yes (first insert has `applied_revision=0`) | no | work/pipeline/catalog.go:160; ingest/queue/scheduler.go:306 |
| applied | `applied_revision >= source_revision`: published projection is current | no | no | ingest/commit/catalog_handlers.go:611 |
| terminal-failed | `source_revision > applied_revision` and `terminal_error IS NOT NULL`: scheduler skips it until retried or a new fact arrives | no | no | ingest/commit/catalog_handlers.go:416; scheduler.go:306 |

Initial: `Absent`, `pending`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| fact-changed | `MarkEventFactsChangedTx` inside any transaction that can move an Event (user corrections, patch, stack changes, media changes, resume, backfill) | event/service.go:44-68; work/pipeline/catalog.go:150-162 |
| rebuild-requested | POST /api/v1/events/rebuild: `RequestEventProjectionTx(... force=true)` | event/commands.go:144 |
| resume-unpaused | PATCH /api/v1/events/rebuild/state `paused:false` with `source > published`: `force=false` | event/commands.go:258 |
| retry-failed | operator retry of the "Events" stage: re-requests at most `processing.MaxRetryBatch` (500) rows with `terminal_error IS NOT NULL`, lowest `owner_id` first, each at its own `source_revision` (`event/store.Pipeline.RetryFailed(scope, limit)`, amendment 467); the rows past the limit stay terminal-failed | work/processing/retry.go:132-157 |
| scheduler-pass | periodic and wake-driven derivation; enqueues `rebuild_projection_batch{kind:"event"}` for pending rows (unique by args) | ingest/queue/scheduler.go:51-83,306-326 |
| commit-matching | projection job computed at (`source_revision`, `projection_version`) and commits | ingest/commit/catalog_handlers.go:589-618 |
| commit-mismatch | job commits but the row's `source_revision` or `projection_version` has moved on, or the row is gone | catalog_handlers.go:596-601 |
| commit-rejected | the publish inside the commit fails (`ErrPaused`, `ErrStaleRevision` -> treated as stale; other errors abort the job transaction) | catalog_handlers.go:604-610; event/service.go:574-581 |
| terminal-failure | `ApplyProjectionTerminalFailure(kind "event")`; defined but NOT called by any production code (grep `ApplyProjectionTerminalFailure` shows only its definition and tests) | catalog_handlers.go:407-418; ingest/commit/typed_catalog.go:122 |
| job-exhausted | the River job fails 8 attempts and is discarded | work/jobs/macro.go:11 (`MaxAttempts: 8`) |
| restart | process restart: orphaned River jobs are requeued/discarded by queue recovery (area C); this row is not touched | ingest/queue/requeue.go:55-110 |
| timeout | job timeout 30 minutes: job fails and retries | ingest/queue/macro_boundary_workers.go:75-77 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | fact-changed | rebuild-requested | resume-unpaused | retry-failed | scheduler-pass |
| --- | --- | --- | --- | --- | --- |
| Absent | -> pending — (work/pipeline/catalog.go:160 `INSERT ... applied_revision 0`) | -> pending — (catalog.go:160) | -> pending — (catalog.go:160) | refused(no row matches `terminal_error IS NOT NULL`, retry.go:133) | refused(no row, scheduler.go:306) |
| pending | -> pending — (catalog.go:160 `ON CONFLICT DO UPDATE`: `source_revision=MAX(old,new)`, `projection_version+1`, `priority=MIN(...)`, `terminal_error=NULL`) | -> pending — (catalog.go:160 with force: `applied_revision=0`, `cursor=NULL`; priority Interactive) | -> pending — (catalog.go:160) | refused(row has no terminal_error, retry.go:133) | -> pending — (no write; inserts a River job, scheduler.go:324-326) |
| applied | -> pending — (catalog.go:160; new `source_revision` is greater than `applied_revision`) | -> pending — (catalog.go:160 `applied_revision=CASE WHEN ? THEN 0`) | -> pending — (catalog.go:160) [G7: stays `applied` when `sourceRevision <= existing source_revision` because `MAX` keeps it, so `source_revision > applied_revision` is false] | refused(no terminal_error, retry.go:133) | refused(`source_revision>applied_revision` false, scheduler.go:306) |
| terminal-failed | -> pending — (catalog.go:160 sets `terminal_error=NULL`) | -> pending — (catalog.go:160) | -> pending — (catalog.go:160) | -> pending — (retry.go:154 calls `RequestEventProjectionTx(..., item.revision, false)`, which clears `terminal_error`) | refused(`terminal_error IS NULL` false, scheduler.go:306) |

| State | commit-matching | commit-mismatch | commit-rejected | terminal-failure | job-exhausted | restart |
| --- | --- | --- | --- | --- | --- | --- |
| Absent | refused(`sql.ErrNoRows` -> OutcomeStale, catalog_handlers.go:596-597) | refused(OutcomeStale, catalog_handlers.go:597) | refused(no row) | refused(UPDATE matches no row, catalog_handlers.go:416) | -> Absent — resolved (undecided in the input): default: state is the committed row; recovery is re-derivation by the scheduler. | -> Absent — resolved (undecided in the input): default: state is the committed row; recovery is re-derivation by the scheduler. |
| pending | -> applied — (catalog_handlers.go:611 `UPDATE ... SET applied_revision=?,cursor=NULL,terminal_error=NULL`; `changed==0` -> OutcomeStale, :613-617) | -> pending — (no write, OutcomeStale, catalog_handlers.go:600-601) | -> pending — (no write: `ErrStaleRevision` -> OutcomeStale :606-608; any other error rolls the transaction back and the job retries) | -> terminal-failed ; -> pending — (catalog_handlers.go:416; unreachable in production); pending (nothing written, OutcomeDuplicate, catalog_handlers.go:435-438) when the row's source_revision or projection_version moved since the delivery (fact-changed; amendment 495) | -> pending — (no write; scheduler re-derives on its next pass: scheduler.go:51-83) | -> pending — resolved (undecided in the input): default: state is the committed row; recovery is re-derivation by the scheduler. |
| applied | -> applied — (no write: `applied >= source` -> OutcomeDuplicate, catalog_handlers.go:602-603) | -> applied — (no write, OutcomeStale :600-601) | -> applied — (no write) | refused(`applied_revision<source_revision` false, catalog_handlers.go:416) | -> applied — (no write) | -> applied — resolved (undecided in the input): default: state is the committed row; recovery is re-derivation by the scheduler. |
| terminal-failed | -> applied — (catalog_handlers.go:611 also clears `terminal_error`; a job already in flight can still commit) | -> terminal-failed — (no write, OutcomeStale) | -> terminal-failed — (no write) | -> terminal-failed — (catalog_handlers.go:416 rewrites `terminal_error`) | -> terminal-failed — (no write) | -> terminal-failed — resolved (undecided in the input): default: state is the committed row; recovery is re-derivation by the scheduler. |

Added columns: events the input declares without a matrix column.

| State | timeout |
| --- | --- |
| Absent | -> Absent — added column: a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |
| pending | -> pending — added column: a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |
| applied | -> applied — added column: a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |
| terminal-failed | -> terminal-failed — added column: a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| Absent | job-exhausted | `-> Absent` | default: state is the committed row; recovery is re-derivation by the scheduler. [input Open; questions.md F] |
| Absent | restart | `-> Absent` | default: state is the committed row; recovery is re-derivation by the scheduler. [input Open; questions.md F] |
| pending | restart | `-> pending` | default: state is the committed row; recovery is re-derivation by the scheduler. [input Open; questions.md F] |
| applied | restart | `-> applied` | default: state is the committed row; recovery is re-derivation by the scheduler. [input Open; questions.md F] |
| terminal-failed | restart | `-> terminal-failed` | default: state is the committed row; recovery is re-derivation by the scheduler. [input Open; questions.md F] |
| Absent | timeout | `-> Absent` | column added (the input declares the event and has no column for it): a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |
| pending | timeout | `-> pending` | column added (the input declares the event and has no column for it): a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |
| applied | timeout | `-> applied` | column added (the input declares the event and has no column for it): a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |
| terminal-failed | timeout | `-> terminal-failed` | column added (the input declares the event and has no column for it): a delivery that exceeds its 30 min budget fails and is derived again; the pipeline row is not changed by the timeout |
