# commit-coordinator

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/commit-coordinator.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/catalog` (the table is declared there with `table.New("commit-coordinator", ...)`) |
| Kind | memory |
| State lives in | catalog.Writer (one goroutine, one write connection) |
| Only writer | `catalog.Writer` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| created | Constructed, `started == false` | yes | no | server/internal/ingest/commit/coordinator.go:119-155 |
| running | Run loop active, accepting submissions | no | no | server/internal/ingest/commit/coordinator.go:156-165 |
| stopping | `stopped == true`, `stop` closed; waiting for in-flight submitters and the run loop | no | no | server/internal/ingest/commit/coordinator.go:214-224 |
| stopped | Run loop done, buffered submissions rejected with `ErrStopped` | no | yes | server/internal/ingest/commit/coordinator.go:231-241 |

Initial: `created`.

## Events

| Event | Trigger | Cite |
| --- | --- | --- |
| start | `Start()`; here fired by `catalog.Open`, which starts the writer on its own `run.Group` (DESIGN 6.1, amendment 416) | server/internal/ingest/commit/coordinator.go:156-165 |
| submit | `SubmitOperation` | server/internal/ingest/commit/coordinator.go:167-212 |
| batch-ok | The transaction of one submission commits (no batches, DESIGN 6.1; amendment 011) | server/internal/ingest/commit/coordinator.go:349-400 |
| batch-error | A submission's body returns an error: its transaction rolls back and the error goes to that one submitter (the old split in halves is not carried over; amendment 011) | server/internal/ingest/commit/coordinator.go:384-389 |
| batch-timeout | A queued submission's deadline passes before its transaction began: it is withdrawn and never runs. A started transaction has no deadline (the old `batchWait` over a running batch is not carried over; amendment 011) | server/internal/ingest/commit/coordinator.go:343-347,384 |
| stop | `Stop(ctx)`; here fired by `Catalog.Close`, after the generation's join (DESIGN 8.3, amendment 416) | server/internal/ingest/commit/coordinator.go:214-243 |
| run-loop-exit | The run loop returns, on every way out: after `stop` once the last accepted submission is answered, or on a panic that the writer's group recovers (DESIGN 6.1, amendments 419, 540); taken in the loop's deferred last acts (added column, DESIGN 5.2 item 5) | server/internal/ingest/commit/coordinator.go:214-243 |
| crash-restart | All state lost; durable rows survive and recovery is through pending ingest receipts | server/internal/ingest/commit/coordinator.go:270-320 |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | start | submit | batch-ok | batch-error | batch-timeout | stop | crash-restart |
| --- | --- | --- | --- | --- | --- | --- | --- |
| created | -> running — server/internal/ingest/commit/coordinator.go:156-165 | refused(ErrNotRunning) — server/internal/ingest/commit/coordinator.go:178 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> created — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | -> stopped — (nothing was accepted and there is no run loop to wait for: `Stop` closes the write connection itself and returns; amendment 010) server/internal/ingest/commit/coordinator.go:214-222 | -> created — server/internal/ingest/commit/coordinator.go:119-155 |
| running | -> running — (CompareAndSwap makes it a no-op) server/internal/ingest/commit/coordinator.go:162-164 | -> running — (queued in its lane; run alone as one transaction, DESIGN 6.1) server/internal/ingest/commit/coordinator.go:270-320 | -> running — server/internal/ingest/commit/coordinator.go:323-345 | -> running — (rolled back; the error is returned as it is to the one submitter, DESIGN 6.1) server/internal/ingest/commit/coordinator.go:384-389 | -> running — (the queued submission is withdrawn and gets the deadline error; a started transaction runs to the end, DESIGN 6.1) server/internal/ingest/commit/coordinator.go:384-389 | -> stopping — server/internal/ingest/commit/coordinator.go:214-224 | -> created — server/internal/ingest/commit/coordinator.go:119-155 |
| stopping | refused(no-op: `stopped` true) — server/internal/ingest/commit/coordinator.go:158-160 | refused(ErrStopped) — server/internal/ingest/commit/coordinator.go:245-249 | -> stopping — (the running one is finished before the loop exits) server/internal/ingest/commit/coordinator.go:299-303 | -> stopping — server/internal/ingest/commit/coordinator.go:384-389 | -> stopping — server/internal/ingest/commit/coordinator.go:384-389 | -> stopping — (idempotent via stopOnce) server/internal/ingest/commit/coordinator.go:215-222 | -> created — server/internal/ingest/commit/coordinator.go:119-155 |
| stopped | refused(no-op) — server/internal/ingest/commit/coordinator.go:158-160 | refused(ErrStopped) — server/internal/ingest/commit/coordinator.go:245-249 | refused(not-applicable) — resolved (undecided in the input): default: refuse. | refused(not-applicable) — resolved (undecided in the input): default: refuse. | -> stopped — resolved (undecided in the input): environment event with no caller to refuse: no effect. Default: refuse. | -> stopped — (Stop returns nil) server/internal/ingest/commit/coordinator.go:215-243 | -> created — server/internal/ingest/commit/coordinator.go:119-155 |

Added columns: events the input declares without a matrix column.

| State | run-loop-exit |
| --- | --- |
| created | -> stopped — (only a panic of the run loop that the writer's group recovers gets here; the loop is started before `start` is taken, DESIGN 6.1; amendment 540) added column: the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |
| running | -> stopped — (only a panic of the run loop that the writer's group recovers gets here; the old process ended instead, server/internal/ingest/commit/coordinator.go:163, server/internal/catalog/catalogtx/capability.go:369-371; amendment 540) added column: the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |
| stopping | -> stopped — added column: the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |
| stopped | refused(not-applicable) — added column: the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| created | batch-ok | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| created | batch-error | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| created | batch-timeout | `-> created` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| stopped | batch-ok | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| stopped | batch-error | `refused(not-applicable)` | default: refuse. [input Open; questions.md F] |
| stopped | batch-timeout | `-> stopped` | environment event with no caller to refuse: no effect. Default: refuse. [input Open; questions.md F] |
| created | run-loop-exit | `-> stopped` | amendment 540: a run loop that a panic ends, recovered by the writer's group (DESIGN 6.1, amendment 419), takes `run-loop-exit` in its deferred last acts; column added (the input declares the event and has no column for it): the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |
| running | run-loop-exit | `-> stopped` | amendment 540: a run loop that a panic ends, recovered by the writer's group (DESIGN 6.1, amendment 419), takes `run-loop-exit` in its deferred last acts; column added (the input declares the event and has no column for it): the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |
| stopping | run-loop-exit | `-> stopped` | column added (the input declares the event and has no column for it): the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |
| stopped | run-loop-exit | `refused(not-applicable)` | column added (the input declares the event and has no column for it): the input has no event for the end of the run loop, so `stopped` had no way in: when the last accepted submission is answered the loop exits |
| created | stop | `-> stopped` | amendment 010: a writer stopped before it was started has no run loop, so `stopping` (waiting for the run loop) would be permanent; `Stop` closes what construction opened |
| running | submit, batch-error, batch-timeout | as the table | amendment 011, proposal 1: no batches, no split, no deadline on a started transaction (DESIGN 6.1); `batch-timeout` is the deadline of a queued submission |
| stopping | batch-ok | `-> stopping` | amendment 011: the running one is finished |
