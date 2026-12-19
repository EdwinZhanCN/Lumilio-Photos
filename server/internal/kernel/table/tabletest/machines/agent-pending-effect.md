# agent-pending-effect

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-pending-effect.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-pending-effect", ...)`) |
| Kind | persisted |
| State lives in | agent_pending_effects |
| Only writer | `agent/store.Effects` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `agent_pending_effects` row has this effect id, nor the prepare's idempotency key (ids are fresh UUIDs, `server/internal/agent/core/effect_runtime.go:106`; no statement deletes an effect but the cascades of its run and thread, amendment 464). The source of C prepare, and the row an effect id that names no effect of the user's thread is (amendments 443, 504, 507, 515) | yes (pseudo) | no | `server/internal/agent/core/effect_runtime.go:106-124`; `server/internal/catalog/repo/queries/agent.sql:194-213` |
| pending | prepared, waiting for the user's confirm/reject | no (C prepare takes (none) to it) | no | `server/migrations/000001_storage_baseline.up.sql:96`; `server/internal/agent/core/effect_runtime.go:116-124` |
| committed | mutation applied atomically with the receipt | no | yes | `server/internal/agent/core/effect_runtime.go:294-297` |
| rejected | user declined | no | yes | `server/internal/agent/core/effect_runtime.go:131-136` |
| cancelled | run cancelled while pending | no | yes | `server/internal/catalog/repo/queries/agent.sql:254-257` |
| failed | allowed by CHECK and the API enum, but NO statement in the code writes it | no | yes | `server/migrations/000001_storage_baseline.up.sql:97`; the only status writers are `effect_runtime.go:133` (rejected), `effect_runtime.go:294-297` (committed) and `agent.sql:256` (cancelled) |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| P prepare-dup | `Prepare` called again with the same idempotency key (sha256 of user, thread, run, tool, payload, target, membership) (a key no row has is C prepare, amendment 515) | `server/internal/agent/core/effect_runtime.go:106-114`; `agent.sql:207` |
| K commit | user approved (`resume` with `approved:true`) and the tool calls `Effects.Commit`. The tool of a resumed run first waits on the run's activation gate (`agent-run-activation` activate; the handler opens the gate in every case once its consume transaction has returned, which `WriteForeground` bounds, so the tool's wait has a `Deadline` of that budget: no run timeout is added, A8); when the gate reports that the consume lost, or the wait ends, the tool returns an error output without calling `Commit` or `Reject`, so the effect stays `pending` (amendment 056) | `effect_runtime.go:139-307`; `server/internal/agent/tools/bulk_like.go:65-92` |
| J reject | user declined (`resume` with `approved` false/missing) and the tool calls `Effects.Reject`, after the same activation gate as K (amendment 056) | `effect_runtime.go:131-137`; `bulk_like.go:71-81`, `:124-130` |
| L cancel-run | `FinishRun("cancelled")` -> `CancelPendingAgentEffects` for the whole thread, inside the finish transaction (`agent-run` header, DESIGN 6.3) and only when `FinishAgentThread` changed the thread row, i.e. the thread is still bound to the run being finished; a finish of an earlier run changes nothing here (amendment 055) | `server/internal/agent/core/agent_service.go:521-527` |
| E commit-error | `Commit` returns an error (policy version mismatch, executing-run bind fails, membership lock mismatch, tool payload error, ctx cancelled) | `effect_runtime.go:169-185`, `:287-305`; tx rolled back `:147` |
| N run-ends | the initiating/executing run finishes `completed` or `failed` (not cancelled) | `agent_service.go:510-517` (no effect handling) |
| R retention | `Prepare` of any later effect of the same user runs the old 30-day cleanup of terminal effects. It deletes nothing, in every state (amendment 464): the old cleanup compared a millisecond cutoff (`time.Now().Add(-30d).UnixMilli()`, `effect_runtime.go:68`) with an `updated_at` every writer stores in microseconds (`dbtypes.Timestamp.Value` is `UnixMicro`, `server/internal/catalog/dbtypes/timestamp.go:59`; writers `effect_runtime.go:115-123`, `:135`, `:174`, `:296`, `agent.sql:207`, `core/agent_service.go:523-524`), so `updated_at < cutoff` was never true and `GET /api/v1/agent/effects/{id}` answered a receipt forever. `Effects.Prepare` writes no DELETE and the design has no retention constant or cutoff. `TODO(port):` the old intent (receipts bounded to 30 days) is not implemented because the old server never achieved it; a deliberate deletion would be a deviation for the owner, not a port | `effect_runtime.go:20`, `:65-70` |
| H restart | process restart | no handling |
| C prepare | `Prepare` with an idempotency key no row has: the effect is inserted `pending` (stepped from `(none)`; amendment 515). The policy, cardinality, authorization and JSON checks before it are decided from the request and the Assets before any effect row (amendment 509) | `server/internal/agent/core/effect_runtime.go:61-128`; `server/internal/catalog/repo/queries/agent.sql:194-208` |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | P prepare-dup | K commit | J reject | L cancel-run |
| --- | --- | --- | --- | --- |
| (none) | refused(not-applicable) — a key that names no row inserts, (none) x C prepare (amendment 515) | refused(no row: sql.ErrNoRows; the tool returns an error output) — `effect_runtime.go:149-155`; `bulk_like.go:83-88`; the id comes from the checkpoint of the run whose Prepare wrote it, so not reached (amendment 515) | refused(no row) — the guard of questions.md E11 (refuse unless pending); old: the unguarded UPDATE matched none and the tool reported the decline, `effect_runtime.go:131-136`, `bulk_like.go:71-80`; not reached, as K (amendment 515) | -> (none) — no row; the thread's UPDATE matches none, `agent.sql:254-257` (amendment 515) |
| pending | -> pending — (only `updated_at` refreshed) `agent.sql:207` | -> committed — `effect_runtime.go:294-297` (UPDATE) with `tx.Commit` `:303` | -> rejected — `effect_runtime.go:133`, `agent.sql:215-224` | -> cancelled — `agent.sql:254-257` |
| committed | -> committed — (`updated_at` only; no status change) `agent.sql:207` | -> committed — (returns stored receipt with `AlreadyCommitted=true`; no write) `effect_runtime.go:158-165` | refused(not pending) — accepted open item (questions.md E): the write is guarded: refuse unless the status is `pending`. Old cell: -> rejected (UNGUARDED UPDATE, `agent.sql:215-224` has no status predicate; not reachable through the tool resume flow, which only rejects an interrupted pending effect) `effect_runtime.go:133` | refused(`AND status = 'pending'`) — `agent.sql:257` |
| rejected | -> rejected — `agent.sql:207` | refused(`effect is rejected`) — `effect_runtime.go:166-168` | refused(not pending) — accepted open item (questions.md E): the write is guarded: refuse unless the status is `pending`. Old cell: -> rejected (re-write of receipt/updated_at; unguarded) `effect_runtime.go:133`, `agent.sql:215-224` | refused — `agent.sql:257` |
| cancelled | -> cancelled — `agent.sql:207` | refused(`effect is cancelled`) — `effect_runtime.go:166-168` | refused(not pending) — accepted open item (questions.md E): the write is guarded: refuse unless the status is `pending`. Old cell: -> rejected (unguarded) `effect_runtime.go:133`, `agent.sql:215-224` | refused — `agent.sql:257` |
| failed | -> failed — `agent.sql:207` | refused(`effect is failed`) — `effect_runtime.go:166-168` | refused(not pending) — accepted open item (questions.md E): the write is guarded: refuse unless the status is `pending`. Old cell: -> rejected (unguarded) `effect_runtime.go:133`, `agent.sql:215-224` | refused — `agent.sql:257` |

| State | E commit-error | N run-ends | R retention | H restart |
| --- | --- | --- | --- | --- |
| (none) | refused(no row: as K, before any work) — `effect_runtime.go:149-155` (amendment 515) | -> (none) — no row (amendment 515) | -> (none) — no row (amendment 515) | -> (none) — no row (amendment 515) |
| pending | -> pending — (tx rolled back; the `executing_run_id` bind is rolled back too; the tool returns an error output to the LLM, e.g. `ref.Internal("bulk like commit")`) `effect_runtime.go:147`, `bulk_like.go:84-88` | -> pending — resolved (undecided in the input): default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). | -> pending — no-op (amendment 464): the old DELETE excluded pending (`status IN ('committed','rejected','cancelled','failed')`, `effect_runtime.go:69-70`) and deleted nothing in any state | -> pending — resolved (undecided in the input): default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). |
| committed | refused(returns the stored receipt before any work) — `effect_runtime.go:158-165` | -> committed — resolved (undecided in the input): default: unchanged. | -> committed — no-op (amendment 464): the old `updated_at < now - 30d` compared a ms cutoff with µs `updated_at` and was never true `effect_runtime.go:68-70`, `dbtypes/timestamp.go:59` | -> committed — resolved (undecided in the input): default: unchanged. |
| rejected | refused(`effect is rejected`) — `effect_runtime.go:166-168` | -> rejected — resolved (undecided in the input): default: unchanged. | -> rejected — no-op (amendment 464), as for committed | -> rejected — resolved (undecided in the input): default: unchanged. |
| cancelled | refused — `effect_runtime.go:166-168` | -> cancelled — resolved (undecided in the input): default: unchanged. | -> cancelled — no-op (amendment 464), as for committed | -> cancelled — resolved (undecided in the input): default: unchanged. |
| failed | refused — `effect_runtime.go:166-168` | -> failed — resolved (undecided in the input): default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). | -> failed — no-op (amendment 464), as for committed | -> failed — resolved (undecided in the input): default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). |

Added column: C prepare, the insert of an effect, stepped from `(none)` (DESIGN 5.3, amendment 515).

| State | C prepare |
| --- | --- |
| (none) | -> pending — (INSERT, `agent.sql:194-206`; `effect_runtime.go:116-124`) (amendment 515) |
| pending | -> pending — C prepare inserts a new row, (none) x C prepare; a key that names a row is P prepare-dup (amendment 515) |
| committed | -> committed — C prepare inserts a new row, (none) x C prepare; a key that names a row is P prepare-dup (amendment 515) |
| rejected | -> rejected — C prepare inserts a new row, (none) x C prepare; a key that names a row is P prepare-dup (amendment 515) |
| cancelled | -> cancelled — C prepare inserts a new row, (none) x C prepare; a key that names a row is P prepare-dup (amendment 515) |
| failed | -> failed — C prepare inserts a new row, (none) x C prepare; a key that names a row is P prepare-dup (amendment 515) |

## Unreachable states

No cell of this table leads to these states from an initial state. They stay declared because the HTTP contract or the catalog can hold the value (questions.md A7); every event in them is decided above.

- `failed`

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| committed | J reject | `refused(not pending)` | accepted open item (questions.md E, migration/QUESTIONS.md): the write is guarded: refuse unless the status is `pending` |
| rejected | J reject | `refused(not pending)` | accepted open item (questions.md E, migration/QUESTIONS.md): the write is guarded: refuse unless the status is `pending` |
| cancelled | J reject | `refused(not pending)` | accepted open item (questions.md E, migration/QUESTIONS.md): the write is guarded: refuse unless the status is `pending` |
| failed | J reject | `refused(not pending)` | accepted open item (questions.md E, migration/QUESTIONS.md): the write is guarded: refuse unless the status is `pending` |
| pending | N run-ends | `-> pending` | default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). [input Open; questions.md F] |
| pending | H restart | `-> pending` | default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). [input Open; questions.md F] |
| committed | N run-ends | `-> committed` | default: unchanged. [input Open; questions.md F] |
| committed | H restart | `-> committed` | default: unchanged. [input Open; questions.md F] |
| rejected | N run-ends | `-> rejected` | default: unchanged. [input Open; questions.md F] |
| rejected | H restart | `-> rejected` | default: unchanged. [input Open; questions.md F] |
| cancelled | N run-ends | `-> cancelled` | default: unchanged. [input Open; questions.md F] |
| cancelled | H restart | `-> cancelled` | default: unchanged. [input Open; questions.md F] |
| failed | N run-ends | `-> failed` | default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). [input Open; questions.md F] |
| failed | H restart | `-> failed` | default: leave pending, expose via `GET /agent/effects/{id}`; old code leaves a `pending` effect forever when its run ends `completed`/`failed` and no cancel ever happens (no expiry; R excludes pending). [input Open; questions.md F] |
