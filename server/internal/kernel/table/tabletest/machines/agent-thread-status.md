# agent-thread-status

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-thread-status.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-thread-status", ...)`) |
| Kind | persisted |
| State lives in | agent_threads.status |
| Only writer | `agent/store.Threads` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `agent_threads` row for (user, thread id) (a thread id is the client's, or a fresh UUID when the request names none, `server/internal/api/agent/agent.go:97-100`; no statement deletes a thread but the user's cascade, questions.md E31). The source of U ensure-thread, and the row a thread id that names no thread of the user is (amendments 443, 504, 507, 515) | yes (pseudo) | no | `server/internal/catalog/repo/queries/agent.sql:17-39` |
| active / idle | `status='active'`, `active_run_id IS NULL`: thread exists, no run bound | no (U takes (none) to it) | no | `server/internal/catalog/repo/queries/agent.sql:22-26` |
| active / running | `status='active'`, `active_run_id` = a live run | no | no | `server/internal/agent/core/agent_service.go:231-233` |
| awaiting_confirmation | run interrupted; `active_run_id` kept so resume can find it | no | no | `server/internal/catalog/repo/queries/agent.sql:99`, `:104-105` |
| completed | last run finished normally; `active_run_id` NULL; reusable | no | no (a new chat re-binds) | `agent.sql:102-107` |
| cancelled | last run cancelled; reusable | no | no | `agent.sql:100` |
| failed | last run failed; reusable | no | no | `agent.sql:101` |

Initial: `(none)`.

## State aliases

A state of the input matrix written here under the state grammar of DESIGN 5.1.

| Input state | State |
| --- | --- |
| active/idle | active / idle |
| active/running | active / running |

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| U ensure-thread | `POST /agent/chat` before the run (`UpsertAgentThread`); a thread with no row is inserted `active` with no run, stepped from `(none)` (amendment 515) | `server/internal/api/agent/agent.go:111-115`; `server/internal/agent/core/agent_service.go:94-108` |
| B bind-run | `createRun` -> `bindRun` after the run row INSERT | `agent_service.go:299-317`, `:230-245` |
| W run-awaiting | `FinishRun("awaiting_confirmation")`; only with the thread's checkpoint present (without one the run is finished `failed` and the thread takes F; amendment 517) | `agent.sql:99`, `:104-105` |
| C run-completed | `FinishRun("completed")` (or any status that is not awaiting/cancelled/failed) | `agent.sql:102` |
| X run-cancelled | `FinishRun("cancelled")` | `agent.sql:100` |
| F run-failed | `FinishRun("failed")` | `agent.sql:101` |
| R resume-accepted | `ResumeAgent` activation transaction | `agent_service.go:283-295` |
| H restart | process restart | no handling: no startup code reads `agent_threads` |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Events U-C:

| State | U ensure-thread | B bind-run | W run-awaiting | C run-completed |
| --- | --- | --- | --- | --- |
| (none) | -> active / idle — (INSERT status active, active_run_id NULL, `agent.sql:17-26`; the mode's refusal, agent-thread-mode I, is decided first, `agent_service.go:95-97`) (amendment 515) | refused(no thread row: GetAgentThread misses, sql.ErrNoRows) — `agent_service.go:327-330`; the chat request takes U first, so not reached (amendment 515) | refused(FinishAgentThread matches no row) — `agent.sql:109-111` (amendment 515) | refused(FinishAgentThread matches no row) — `agent.sql:109-111` (amendment 515) |
| active / idle | -> active / idle — (mode/bindings overwritten; status untouched) `agent.sql:27-33` | -> active / running — `agent_service.go:231-233` | refused(`active_run_id = run` matches none) — `agent.sql:111` | refused — `agent.sql:111` |
| active / running | refused(`WHERE agent_threads.active_run_id IS NULL`; no row returned -> `sql.ErrNoRows` -> HTTP 400) — `agent.sql:34`, `agent.go:111-115` | refused(`active_run_id IS NULL`; "agent thread already has an active run") — `agent_service.go:233`, `:238-243`, `:300-302` | -> awaiting_confirmation — `agent.sql:99` | -> completed — `agent.sql:102` |
| awaiting_confirmation | refused — (`agent.sql:34`; HTTP 400) | refused — `agent_service.go:233`, `:300-302` | refused(not-applicable) — resolved (undecided in the input): default: refuse (no caller re-finishes an awaiting run as awaiting). | -> completed — `FinishRun(cancelled)` of an awaiting run that committed an effect finishes it `completed` (`agent-run` `awaiting_confirmation x E`), and `FinishAgentThread` writes `completed` on the thread bound to it, `active_run_id` cleared: `agent_service.go:466`, `:471-480`, `agent.sql:96-111` (amendment 152; was refused by the default of questions.md F) |
| completed | -> completed — (status untouched; mode/bindings overwritten) `agent.sql:27-33` | -> active / running — `agent_service.go:231-233` | refused — `agent.sql:111` | refused — `agent.sql:111` |
| cancelled | -> cancelled — (same) `agent.sql:27-33` | -> active / running — `agent_service.go:231-233` | refused — `agent.sql:111` | refused — `agent.sql:111` |
| failed | -> failed — (same) `agent.sql:27-33` | -> active / running — `agent_service.go:231-233` | refused — `agent.sql:111` | refused — `agent.sql:111` |

Events X-H:

| State | X run-cancelled | F run-failed | R resume-accepted | H restart |
| --- | --- | --- | --- | --- |
| (none) | refused(FinishAgentThread matches no row) — `agent.sql:109-111` (amendment 515) | refused(FinishAgentThread matches no row) — `agent.sql:109-111` (amendment 515) | refused(no thread row: sql.ErrNoRows, 404 "Missing or stale confirmation") — `agent_service.go:356-363`; `server/internal/api/agent/agent.go:161-163` (amendment 515) | -> (none) — no row (amendment 515) |
| active / idle | refused — `agent.sql:111` | refused — `agent.sql:111` | refused(`thread.Status != "awaiting_confirmation"`) — `agent_service.go:358` | -> active / idle — resolved (undecided in the input): nothing to recover; `awaiting_confirmation` is durable (checkpoint) |
| active / running | -> cancelled — `agent.sql:100` | -> failed — `agent.sql:101` | refused — `agent_service.go:358` | -> cancelled ; -> completed — resolved (undecided in the input): follows its run through startup recovery (agent-run x H): as run-cancelled, or as run-completed for a `running` or `cancel_requested` run that committed an effect (amendments 057, 552; was -> failed ; -> cancelled ; -> completed) |
| awaiting_confirmation | -> cancelled — (via `CancelRun` -> `FinishRun`; `active_run_id` cleared) `agent.sql:100`, `:105`, `agent_service.go:466` | refused(not-applicable) — resolved (undecided in the input): default: refuse (no caller re-finishes an awaiting run as awaiting). | -> active / running ; refused(sql.ErrNoRows, 404 "Missing or stale confirmation": the thread's policy_version is not the current one, or it names no run, questions.md E32) — (active_run_id swapped to the new run) `agent_service.go:283-286`; the refusal is the resume's opening read, before the prepared run is made (`agent_service.go:356-363`; `server/internal/api/agent/agent.go:161-163`); the mode check there cannot refuse, the column holds only the five modes (`000001_storage_baseline.up.sql:157`) (amendment 517) | -> awaiting_confirmation — resolved (undecided in the input): nothing to recover; `awaiting_confirmation` is durable (checkpoint) |
| completed | refused — `agent.sql:111` | refused — `agent.sql:111` | refused — `agent_service.go:358` | -> completed — resolved (undecided in the input): nothing to recover; `awaiting_confirmation` is durable (checkpoint) |
| cancelled | refused — `agent.sql:111` | refused — `agent.sql:111` | refused — `agent_service.go:358` | -> cancelled — resolved (undecided in the input): nothing to recover; `awaiting_confirmation` is durable (checkpoint) |
| failed | refused — `agent.sql:111` | refused — `agent.sql:111` | refused — `agent_service.go:358` | -> failed — resolved (undecided in the input): nothing to recover; `awaiting_confirmation` is durable (checkpoint) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| awaiting_confirmation | W run-awaiting | `refused(not-applicable)` | default: refuse (no caller re-finishes an awaiting run as awaiting). [input Open; questions.md F] |
| awaiting_confirmation | C run-completed | `-> completed` | the cancel of an awaiting run that committed an effect finishes it `completed`; the thread follows its run (amendment 152; the default of questions.md F, refuse, was wrong: the old code reaches the cell) |
| active / idle | H restart | `-> active / idle` | nothing to recover; `awaiting_confirmation` is durable (checkpoint) [input Open; questions.md F] |
| active / running | H restart | `-> cancelled ; -> completed` | follows its run through startup recovery (agent-run x H): as run-cancelled, or run-completed after a committed effect (amendments 057, 552) [input Open; questions.md F] |
| awaiting_confirmation | F run-failed | `refused(not-applicable)` | default: refuse (no caller re-finishes an awaiting run as awaiting). [input Open; questions.md F] |
| awaiting_confirmation | H restart | `-> awaiting_confirmation` | nothing to recover; `awaiting_confirmation` is durable (checkpoint) [input Open; questions.md F] |
| completed | H restart | `-> completed` | nothing to recover; `awaiting_confirmation` is durable (checkpoint) [input Open; questions.md F] |
| cancelled | H restart | `-> cancelled` | nothing to recover; `awaiting_confirmation` is durable (checkpoint) [input Open; questions.md F] |
| failed | H restart | `-> failed` | nothing to recover; `awaiting_confirmation` is durable (checkpoint) [input Open; questions.md F] |
