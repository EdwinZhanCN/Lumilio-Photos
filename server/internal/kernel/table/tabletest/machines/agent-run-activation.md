# agent-run-activation

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-run-activation.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-run-activation", ...)`) |
| Kind | persisted |
| State lives in | agent_runs.activation_state |
| Only writer | `agent/store.Runs` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `agent_runs` row has this run id. The source of create and create-prepared (amendments 443, 504, 507, 515) | yes (pseudo) | no | `server/internal/catalog/repo/queries/agent.sql:41-61` |
| prepared_resume | resume run row reserved before the checkpoint resume is accepted; excluded from the one-live-run index | no (create-prepared takes (none) to it) | no | `server/internal/catalog/repo/queries/agent.sql:51-61` |
| active | the run that owns the thread; default for ordinary runs | no (create takes (none) to it; the column DEFAULT, `server/migrations/000001_storage_baseline.up.sql:148`) | no | `server/migrations/000001_storage_baseline.up.sql:148`; `server/internal/catalog/repo/queries/agent.sql:41-49` |
| terminal | run finished (`cancelled`/`completed`/`failed`) | no | yes | `server/internal/catalog/repo/queries/agent.sql:81-84` |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| activate | resume handler after `ResumeWithParams` accepted the checkpoint; the same transaction as `agent-run` G resume-consume. After it returns, the handler opens the run's **activation gate** (a `wait.Gate`, DESIGN 6.5) with the outcome: activated, or consume lost (the run is then finished `failed` and its iterator cancelled). No effect tool of a resumed run touches its effect before the gate is open (amendment 056) | `server/internal/agent/core/agent_service.go:398`, `:269-272` |
| finish-terminal | `FinishAgentRun` with status cancelled/completed/failed (stream end, cancel, setup failure); also the old run in the resume transaction | `server/internal/catalog/repo/queries/agent.sql:78-94`; `server/internal/agent/core/agent_service.go:254-256` |
| finish-awaiting | `FinishAgentRun` with status `awaiting_confirmation` (stream ended on interrupt); only with the thread's checkpoint present (without one the run is finished `failed`, finish-terminal; amendment 517) | `server/internal/catalog/repo/queries/agent.sql:81-84` (`ELSE activation_state`) |
| restart | process restart | no handling: no code reads `agent_runs` at startup |
| create | `CreateAgentRun` (a chat request's run): activation_state by the column DEFAULT `active`; the insert of agent-run N create (stepped from `(none)`; amendment 515) | `server/internal/catalog/repo/queries/agent.sql:41-49`; `server/migrations/000001_storage_baseline.up.sql:148` |
| create-prepared | `CreatePreparedAgentRun` (a resume's run): `prepared_resume`; the insert of agent-run P create-prepared (stepped from `(none)`; amendment 515) | `server/internal/catalog/repo/queries/agent.sql:51-61` |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | activate | finish-terminal | finish-awaiting | restart |
| --- | --- | --- | --- | --- |
| (none) | refused(no row: the activation UPDATE matches none, "prepared agent run changed concurrently") — `agent_service.go:269-282`; the prepared run is the resume's own, so not reached (amendment 515) | refused(no row: FinishAgentRun matches none) — `agent.sql:91-94` (amendment 515) | refused(no row: FinishAgentRun matches none) — `agent.sql:91-94` (amendment 515) | -> (none) — no row (amendment 515) |
| prepared_resume | -> active ; refused(`status = 'running'` required: a cancel (agent-run D) left the prepared run `cancel_requested` before E finished it; error "prepared agent run changed concurrently", not sql.ErrNoRows, 500) — `agent_service.go:269-282`; the transaction is rolled back, the awaiting run is not consumed, the gate opens with consume lost and the prepared run is finished `failed` (`:398-409`; `server/internal/api/agent/agent.go:161-167`) (amendment 519) | -> terminal — `agent.sql:81-84` (resume setup failure, `agent_service.go:376-381`, `:388-393`, `:403-408`) | refused(not-applicable) — resolved (undecided in the input): default: refuse (a prepared run is never streamed before activation). | -> terminal — resolved (undecided in the input): startup recovery finishes every non-terminal run (questions.md A8; agent-run x H). A prepared run is one the thread is not bound to: it is settled as its record only, and its finish transaction deletes no checkpoint, cancels no effect and releases no ref of the thread (the guard of the finish transaction, amendment 055 b; `agent_service.go:372-374`) |
| active | refused(`activation_state = 'prepared_resume'` required; error "prepared agent run changed concurrently") — `agent_service.go:270-282` | -> terminal — `agent.sql:81-84` | -> active — (unchanged, `ELSE activation_state`) `agent.sql:81-84` | -> terminal — resolved (undecided in the input): startup recovery finishes every non-terminal run (questions.md A8; agent-run x H) |
| terminal | refused(same WHERE; `status = 'running'` also required) — `agent_service.go:270-282` | refused(`status NOT IN (cancelled, completed, failed)`) — `agent.sql:94` | refused — `agent.sql:94` | -> terminal — resolved (undecided in the input): startup recovery finishes every non-terminal run (questions.md A8; agent-run x H) |

Added columns: create and create-prepared, the inserts of a run, stepped from `(none)` (DESIGN 5.3, amendment 515).

| State | create | create-prepared |
| --- | --- | --- |
| (none) | -> active ; refused(ErrActiveRun: UNIQUE idx_agent_runs_one_active_thread; nothing written) — as agent-run (none) x N create (`agent.sql:41-49`; `000001_storage_baseline.up.sql:1964-1966`) (amendment 515) | -> prepared_resume — `agent.sql:51-61` (amendment 515) |
| prepared_resume | -> prepared_resume — create inserts a new row, (none) x create; an existing run is not changed (amendment 515) | -> prepared_resume — create-prepared inserts a new row, (none) x create-prepared; an existing run is not changed (amendment 515) |
| active | -> active — create inserts a new row, (none) x create; an existing run is not changed (amendment 515) | -> active — create-prepared inserts a new row, (none) x create-prepared; an existing run is not changed (amendment 515) |
| terminal | -> terminal — create inserts a new row, (none) x create; an existing run is not changed (amendment 515) | -> terminal — create-prepared inserts a new row, (none) x create-prepared; an existing run is not changed (amendment 515) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| prepared_resume | finish-awaiting | `refused(not-applicable)` | default: refuse (a prepared run is never streamed before activation). [input Open; questions.md F] |
| prepared_resume | restart | `-> terminal` | startup recovery finishes every non-terminal run (questions.md A8; agent-run x H); its record only, the thread is not bound to it (amendment 055 b) [input Open; questions.md F] |
| active | restart | `-> terminal` | startup recovery finishes every non-terminal run (questions.md A8; agent-run x H) [input Open; questions.md F] |
| terminal | restart | `-> terminal` | startup recovery finishes every non-terminal run (questions.md A8; agent-run x H) [input Open; questions.md F] |
