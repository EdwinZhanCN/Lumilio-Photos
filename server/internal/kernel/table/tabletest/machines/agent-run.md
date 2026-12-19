# agent-run

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-run.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-run", ...)`) |
| Kind | persisted |
| State lives in | agent_runs.status |
| Only writer | `agent/store.Runs` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1). A finish (A, B, C, E, F, and the H recovery) is **one** `catalog.Transact`, the finish transaction of DESIGN 6.3: the committed-effect read, `FinishAgentRun`, `FinishAgentThread`, and, only when `FinishAgentThread` changed the thread row (the thread was bound to this run) and the status is terminal, the checkpoint delete (`agent-checkpoint` D, X), the cancel of the thread's pending effects (`agent-pending-effect` L, status `cancelled` only) and the release of the thread's refs (`agent-ref`) (amendment 055) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `agent_runs` row has this run id (ids are fresh UUIDs, `server/internal/agent/core/agent_service.go:209`, `:221`; no statement deletes a run, questions.md E28). The source of N create and P create-prepared, and the row a run id that names no run of the user's thread is (amendments 443, 504, 507, 515) | yes (pseudo) | no | `server/internal/catalog/repo/queries/agent.sql:41-61` |
| running | run created and executing (or a prepared resume run not yet activated; see agent-run-activation) | no (N create and P create-prepared take (none) to it) | no | `server/internal/catalog/repo/queries/agent.sql:46`, `:57` |
| cancel_requested | a cancel was recorded while the run was `running`; the iterator has not yet acknowledged | no | no | `server/internal/catalog/repo/queries/agent.sql:69` |
| awaiting_confirmation | agent loop stopped on an interrupt (a confirmation-gated tool); run kept resumable | no | no | `server/internal/api/agent/stream.go:158-160`, `server/internal/agent/core/agent_service.go:466` |
| cancelled | terminal, user/disconnect cancel completed | no | yes | `server/internal/agent/core/agent_service.go:534-537` |
| completed | terminal, finished normally, or consumed by resume, or cancelled-after-commit | no | yes | `server/internal/agent/core/agent_service.go:254-256`, `:478-480` |
| failed | terminal, agent/provider error or setup failure | no | yes | `server/internal/api/agent/stream.go:181`, `server/internal/agent/core/agent_service.go:309-312` |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| A finish-completed | iterator closed, no interrupt seen: stream calls `FinishRun("completed")` | `server/internal/api/agent/stream.go:154-162` |
| B finish-interrupted | iterator closed after an `Action.Interrupted` event: `FinishRun("awaiting_confirmation")`; the thread's checkpoint exists (amendment 517) | `server/internal/api/agent/stream.go:185-187`, `:157-161` |
| C finish-failed | `event.Err` that is not a `CancelError` (provider error, tool error, provider timeout surfaced as `context.DeadlineExceeded`), or run setup failure (bind, build agent, resume); or the iterator closed after an interrupt while the thread has no checkpoint: the finish transaction finishes the run `failed`, since it cannot be resumed (questions.md F, `agent-checkpoint` absent x A finish-awaiting; amendment 517) | `server/internal/api/agent/stream.go:173-183`; `server/internal/agent/core/agent_service.go:309-312`, `:338-340`, `:376-381`, `:388-393`, `:403-408`; `server/internal/llm/provider_error.go:34-45` |
| D cancel-live | `POST /api/v1/agent/chat/cancel`, SSE client disconnect, or non-flushable writer: the write of `RequestAgentRunCancel`, taken for every live run whatever the registry holds; the registry is asked only after it, and a run with no handle then takes E (amendment 516) | `server/internal/agent/core/agent_service.go:437-460`, `:438-441`, `:454`; `server/internal/api/agent/stream.go:113-126`, `:55-59` |
| E cancel-no-handle | after D, the registry holds no in-process handle for the run (an awaiting run, a prepared run before its activation, a run not yet registered or orphaned by a restart): `FinishRun("cancelled")` at once, from the state D left (amendment 516) | `server/internal/agent/core/agent_service.go:461-466` |
| F cancel-ack | iterator emits `adk.CancelError`; stream calls `FinishRun("cancelled")` (also run after a disconnect drain) | `server/internal/api/agent/stream.go:174-178`, `:119-125` |
| G resume-consume | `POST /api/v1/agent/chat/resume` accepted: old awaiting run set `completed` | `server/internal/agent/core/agent_service.go:254-262` |
| H restart | process restart | no handling: searched `server/app/app.go:575-610` (agent wiring starts only the ref and conversation janitors) and `server/internal/agent`; no code reads or updates `agent_runs` at startup. |
| T timeout | wall-clock/idle limit on a run | none: no run timeout exists; the SSE heartbeat is 30 s and only emits `heartbeat` events (`server/internal/api/agent/stream.go:23`, `:128-129`). Provider-side deadline errors arrive as event C. |
| N create | `AskAgent` -> `createRun`: `CreateAgentRun` inserts the run `running` (activation `active`), after the thread's lookup and bind check (agent-thread-status B) and before the bind (stepped from `(none)`, DESIGN 5.3; amendment 515) | `server/internal/agent/core/agent_service.go:206-216`, `:299-317`; `server/internal/catalog/repo/queries/agent.sql:41-49` |
| P create-prepared | `ResumeAgent`: `CreatePreparedAgentRun` inserts the resume's run `running` (activation `prepared_resume`), after the resume's opening checks (agent-thread-status R, agent-thread-mode R) (stepped from `(none)`; amendment 515) | `server/internal/agent/core/agent_service.go:218-228`, `:355-367`; `server/internal/catalog/repo/queries/agent.sql:51-61` |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Events A-D:

| State | A finish-completed | B finish-interrupted | C finish-failed | D cancel-live |
| --- | --- | --- | --- | --- |
| (none) | refused(no row: FinishAgentRun matches none) — `agent.sql:91-94`; a finish names the run its own request created, so not reached (amendment 515) | refused(no row: FinishAgentRun matches none) — `agent.sql:91-94`; a finish names the run its own request created, so not reached (amendment 515) | refused(no row: FinishAgentRun matches none) — `agent.sql:91-94`; a finish names the run its own request created, so not reached (amendment 515) | refused(no run of the user's thread: RequestAgentRunCancel and GetAgentRun miss, sql.ErrNoRows, 404) — `agent.sql:67-76`; `agent_service.go:443-449`; `server/internal/api/agent/agent.go:192-195` (amendment 515) |
| running | -> completed — `agent.sql:79-80` (`status = ?1`) via `agent_service.go:489` | -> awaiting_confirmation — `agent.sql:80` via `agent_service.go:489` | -> failed — `agent.sql:80` via `agent_service.go:489` | -> cancel_requested — `agent.sql:69` |
| cancel_requested | -> completed — `agent.sql:80` (finish races a cancel the iterator did not honour) | -> awaiting_confirmation — `agent.sql:80` | -> failed — `agent.sql:80` | -> cancel_requested — (unchanged; `CASE` keeps status, `agent.sql:69`; cancel func called again `agent_service.go:455`) |
| awaiting_confirmation | refused(not-applicable) — resolved (undecided in the input): default: refuse (no caller finishes an awaiting run as completed; only resume (G) or cancel (E) consume it). | refused(not-applicable) — resolved (undecided in the input): default: refuse (idempotent no-op). | refused(not-applicable) — resolved (undecided in the input): default: refuse (no caller finishes an awaiting run as completed; only resume (G) or cancel (E) consume it). | -> awaiting_confirmation — (cancel_requested_at set and updated_at moved; the CASE keeps the status, `agent.sql:68-71`, `:75`); no handle exists for an awaiting run (its entry was deleted when it finished awaiting, `agent_service.go:470`, `run_registry.go:56-59`), so E follows (amendment 516) |
| cancelled | refused(`status NOT IN ('cancelled','completed','failed')`) — `agent.sql:94` | refused — `agent.sql:94` | refused — `agent.sql:94` | refused(`RequestAgentRunCancel` WHERE `status IN (running,cancel_requested,awaiting_confirmation)` matches none; `CancelRun` returns existing status, 200) — `agent.sql:75`, `agent_service.go:443-451` |
| completed | refused — `agent.sql:94` | refused — `agent.sql:94` | refused — `agent.sql:94` | refused — `agent.sql:75`, `agent_service.go:443-451` |
| failed | refused — `agent.sql:94` | refused — `agent.sql:94` | refused — `agent.sql:94` | refused — `agent.sql:75`, `agent_service.go:443-451` |

Events E-T:

| State | E cancel-no-handle | F cancel-ack | G resume-consume | H restart | T timeout |
| --- | --- | --- | --- | --- | --- |
| (none) | refused(no run of the user's thread, as D: 404) — `agent_service.go:443-449` (amendment 515) | refused(no row: FinishAgentRun matches none) — `agent.sql:91-94`; a finish names the run its own request created, so not reached (amendment 515) | refused(no row: the consume's UPDATE matches none, sql.ErrNoRows, 404) — `agent_service.go:254-268`; the awaiting run is the thread's active_run_id, which REFERENCES agent_runs, so not reached (amendment 515) | -> (none) — no row, nothing to recover (amendment 515) | -> (none) — no row (amendment 515) |
| running | refused(not-applicable) — E follows D, which leaves a running run cancel_requested (`agent.sql:69`); a running run with no handle is finished from there, cancel_requested x E (amendment 516; was -> cancelled ; -> completed, which folded D's write) | -> cancelled ; -> completed — -> cancelled `agent_service.go:441` -> `agent.sql:80`; (`completed` if committed effect) | refused(`status = 'awaiting_confirmation'` required) — `agent_service.go:257-258` | -> cancelled ; -> completed — resolved (undecided in the input): startup recovery: a run left `running` by a dead process is settled as a `cancel_requested` one is, `completed` when an effect with `executing_run_id` = the run is `committed`, else `cancelled`, decided inside the finish transaction, and its thread unbound (questions.md A8). The old server did no recovery; its disconnect path (`stream.go:113-126`) leaves an orphan `running`, `cancel_requested` or `cancelled`, and the later cancel answers `cancelled` (or `completed` after a committed effect) in all three (`agent_service.go:437-466`, `:471-480`), so no orphan is ever `failed` (amendment 552; was -> failed) | -> running — resolved (undecided in the input): no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) |
| cancel_requested | -> cancelled ; -> completed — (`completed` if committed effect) `agent_service.go:466`, `:478-480`; the finish transaction decides: `completed` when an effect with `executing_run_id` = the run is `committed` (amendment 151) | -> cancelled ; -> completed — `agent_service.go:441`, `agent.sql:80`; `FinishRun(cancelled)` writes `completed` when the run committed an effect, `agent_service.go:471-480` (amendment 151) | refused — `agent_service.go:257-258` | -> cancelled ; -> completed — resolved (undecided in the input): startup recovery: a requested cancel is honoured (questions.md A8), with the rule of column E: `completed` when an effect with `executing_run_id` = the run is `committed`, decided inside the finish transaction (amendment 057; DESIGN 6.3) | -> cancel_requested — resolved (undecided in the input): no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) |
| awaiting_confirmation | -> cancelled ; -> completed — the finish follows D, which wrote cancel_requested_at (awaiting_confirmation x D); the finish transaction decides: `completed` when an effect with `executing_run_id` = the run is `committed` (`agent_service.go:466`, `:471-480`, `:534-537`; amendments 151, 516) | refused(not-applicable) — resolved (undecided in the input): default: refuse (no caller finishes an awaiting run as completed; only resume (G) or cancel (E) consume it). | -> completed — `agent_service.go:254-256` | -> awaiting_confirmation — resolved (undecided in the input): terminal and awaiting runs are durable; restart changes nothing | -> awaiting_confirmation — resolved (undecided in the input): no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) |
| cancelled | refused — `agent.sql:75` (CancelRun returns existing status) | refused — `agent.sql:94` | refused — `agent_service.go:257-258` | -> cancelled — resolved (undecided in the input): terminal and awaiting runs are durable; restart changes nothing | -> cancelled — resolved (undecided in the input): no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) |
| completed | refused — `agent.sql:75` | refused — `agent.sql:94` | refused — `agent_service.go:257-258` | -> completed — resolved (undecided in the input): terminal and awaiting runs are durable; restart changes nothing | -> completed — resolved (undecided in the input): no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) |
| failed | refused — `agent.sql:75` | refused — `agent.sql:94` | refused — `agent_service.go:257-258` | -> failed — resolved (undecided in the input): terminal and awaiting runs are durable; restart changes nothing | -> failed — resolved (undecided in the input): no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) |

Added columns: N create and P create-prepared, the inserts of a run, stepped from `(none)` (DESIGN 5.3, amendment 515).

| State | N create | P create-prepared |
| --- | --- | --- |
| (none) | -> running ; refused(ErrActiveRun: UNIQUE idx_agent_runs_one_active_thread, another run of the thread is active and live; nothing written) — (INSERT status running, `agent.sql:41-49`; `000001_storage_baseline.up.sql:1964-1966`). The thread's lookup and bind refusals are agent-thread-status B's, decided first (`agent_service.go:300-302`, `:327-330`; amendment 509); the index refusal is not reached while that check and this insert share one transaction (DESIGN 6.1) (amendment 515) | -> running — (INSERT status running, activation prepared_resume, outside idx_agent_runs_one_active_thread, `agent.sql:51-61`). The resume's opening refusals are agent-thread-status R's and agent-thread-mode R's, decided first (`agent_service.go:356-363`; amendment 509) (amendment 515) |
| running | -> running — N create inserts a new row with a fresh run id, (none) x N create; an existing run is not changed (amendment 515) | -> running — P create-prepared inserts a new row with a fresh run id, (none) x P create-prepared; an existing run is not changed (amendment 515) |
| cancel_requested | -> cancel_requested — N create inserts a new row with a fresh run id, (none) x N create; an existing run is not changed (amendment 515) | -> cancel_requested — P create-prepared inserts a new row with a fresh run id, (none) x P create-prepared; an existing run is not changed (amendment 515) |
| awaiting_confirmation | -> awaiting_confirmation — N create inserts a new row with a fresh run id, (none) x N create; an existing run is not changed (amendment 515) | -> awaiting_confirmation — P create-prepared inserts a new row with a fresh run id, (none) x P create-prepared; an existing run is not changed (amendment 515) |
| cancelled | -> cancelled — N create inserts a new row with a fresh run id, (none) x N create; an existing run is not changed (amendment 515) | -> cancelled — P create-prepared inserts a new row with a fresh run id, (none) x P create-prepared; an existing run is not changed (amendment 515) |
| completed | -> completed — N create inserts a new row with a fresh run id, (none) x N create; an existing run is not changed (amendment 515) | -> completed — P create-prepared inserts a new row with a fresh run id, (none) x P create-prepared; an existing run is not changed (amendment 515) |
| failed | -> failed — N create inserts a new row with a fresh run id, (none) x N create; an existing run is not changed (amendment 515) | -> failed — P create-prepared inserts a new row with a fresh run id, (none) x P create-prepared; an existing run is not changed (amendment 515) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| awaiting_confirmation | A finish-completed | `refused(not-applicable)` | default: refuse (no caller finishes an awaiting run as completed; only resume (G) or cancel (E) consume it). [input Open; questions.md F] |
| awaiting_confirmation | B finish-interrupted | `refused(not-applicable)` | default: refuse (idempotent no-op). [input Open; questions.md F] |
| awaiting_confirmation | C finish-failed | `refused(not-applicable)` | default: refuse (no caller finishes an awaiting run as completed; only resume (G) or cancel (E) consume it). [input Open; questions.md F] |
| running | H restart | `-> cancelled ; -> completed` | startup recovery: a run left `running` by a dead process is settled as a `cancel_requested` one, `completed` when the run committed an effect, as column E; the old server never left an orphan `failed` (judge `agent-confirm-crash-reject` step 10; `agent_service.go:437-480`; questions.md A8) (amendment 552; was `-> failed`) [input Open; questions.md F] |
| running | T timeout | `-> running` | no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) [input Open; questions.md F] |
| cancel_requested | H restart | `-> cancelled ; -> completed` | startup recovery: a requested cancel is honoured (questions.md A8); `completed` when the run committed an effect, as column E (amendment 057) [input Open; questions.md F] |
| cancel_requested | T timeout | `-> cancel_requested` | no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) [input Open; questions.md F] |
| awaiting_confirmation | F cancel-ack | `refused(not-applicable)` | default: refuse (no caller finishes an awaiting run as completed; only resume (G) or cancel (E) consume it). [input Open; questions.md F] |
| awaiting_confirmation | H restart | `-> awaiting_confirmation` | terminal and awaiting runs are durable; restart changes nothing [input Open; questions.md F] |
| awaiting_confirmation | T timeout | `-> awaiting_confirmation` | no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) [input Open; questions.md F] |
| cancelled | H restart | `-> cancelled` | terminal and awaiting runs are durable; restart changes nothing [input Open; questions.md F] |
| cancelled | T timeout | `-> cancelled` | no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) [input Open; questions.md F] |
| completed | H restart | `-> completed` | terminal and awaiting runs are durable; restart changes nothing [input Open; questions.md F] |
| completed | T timeout | `-> completed` | no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) [input Open; questions.md F] |
| failed | H restart | `-> failed` | terminal and awaiting runs are durable; restart changes nothing [input Open; questions.md F] |
| failed | T timeout | `-> failed` | no run timeout exists and none is added (questions.md A8: no new expiry a client could observe) [input Open; questions.md F] |
| running | E cancel-no-handle | `refused(not-applicable)` | E follows D, which leaves a running run cancel_requested (amendment 516) |
