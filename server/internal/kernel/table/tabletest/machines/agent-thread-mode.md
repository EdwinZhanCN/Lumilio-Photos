# agent-thread-mode

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-thread-mode.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-thread-mode", ...)`) |
| Kind | persisted |
| State lives in | agent_threads.mode |
| Only writer | `agent/store.Threads` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| (none) | No `agent_threads` row for (user, thread id). The source of N create (amendments 443, 504, 507, 515) | yes (pseudo) | no | `server/internal/catalog/repo/queries/agent.sql:17-35` |
| free | no quick-action restriction; full toolset | no (N create takes (none) to it) | no | `server/internal/agent/core/agent_service.go:86-88` |
| review | quick-action tool subset | no (N create takes (none) to it) | no | `server/internal/agent/core/agent_service.go:86-92` (lookup in `modeToolSets`) |
| organize | quick-action tool subset | no (N create takes (none) to it) | no | same |
| analyze | quick-action tool subset | no (N create takes (none) to it) | no | same |
| curate | quick-action tool subset | no (N create takes (none) to it) | no | same |

Initial: `(none)`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| S set-different | `POST /agent/chat` with a valid mode different from the stored one while no run is bound | `server/internal/catalog/repo/queries/agent.sql:27-35` |
| M set-same | same request with the stored mode | same |
| B chat-while-bound | `POST /agent/chat` for a thread whose `active_run_id` is set (running or awaiting) | `agent.sql:34`; `server/internal/api/agent/agent.go:111-115` |
| I invalid-mode | request mode not accepted by `IsValidMode` | `server/internal/agent/core/agent_service.go:94-97` |
| R resume | `POST /agent/chat/resume` (mode is read, not written) | `agent_service.go:357-363` |
| H restart | process restart | no handling |
| N create | `POST /agent/chat` for a thread with no row: the upsert inserts it with the requested mode (stepped from `(none)`; amendment 515) | `server/internal/catalog/repo/queries/agent.sql:17-26`; `server/internal/agent/core/agent_service.go:94-108` |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | S set-different | M set-same | B chat-while-bound | I invalid-mode | R resume | H restart |
| --- | --- | --- | --- | --- | --- | --- |
| (none) | refused(not-applicable) — no stored mode: a thread with no row is inserted, (none) x N create (amendment 515) | refused(not-applicable) — no stored mode: a thread with no row is inserted, (none) x N create (amendment 515) | refused(not-applicable) — no row, no run bound (amendment 515) | refused(invalid agent mode %q, HTTP 400) — `agent_service.go:95-97`, before the upsert, as every row (amendment 515) | refused(no thread row: sql.ErrNoRows, 404) — `agent_service.go:356-363` (amendment 515) | -> (none) — no row (amendment 515) |
| free | -> review ; -> organize ; -> analyze ; -> curate — -> (the requested mode) `agent.sql:28` | -> free — `agent.sql:28` | refused(`WHERE agent_threads.active_run_id IS NULL`; `sql.ErrNoRows`, HTTP 400) — `agent.sql:34` | refused(`invalid agent mode %q`, HTTP 400) — `agent_service.go:95-97`, `agent.go:111-115` | -> free — (unchanged; refused if mode invalid, `agent_service.go:361`) | -> free — resolved (undecided in the input): default: unchanged (a persisted column; nothing to recover). |
| review | -> free ; -> organize ; -> analyze ; -> curate — -> (the requested mode) `agent.sql:28` | -> review — `agent.sql:28` | refused — `agent.sql:34` | refused — `agent_service.go:95-97` | -> review — (unchanged) | -> review — resolved (undecided in the input): default: unchanged (a persisted column; nothing to recover). |
| organize | -> free ; -> review ; -> analyze ; -> curate — -> (the requested mode) `agent.sql:28` | -> organize — `agent.sql:28` | refused — `agent.sql:34` | refused — `agent_service.go:95-97` | -> organize — (unchanged) | -> organize — resolved (undecided in the input): default: unchanged (a persisted column; nothing to recover). |
| analyze | -> free ; -> review ; -> organize ; -> curate — -> (the requested mode) `agent.sql:28` | -> analyze — `agent.sql:28` | refused — `agent.sql:34` | refused — `agent_service.go:95-97` | -> analyze — (unchanged) | -> analyze — resolved (undecided in the input): default: unchanged (a persisted column; nothing to recover). |
| curate | -> free ; -> review ; -> organize ; -> analyze — -> (the requested mode) `agent.sql:28` | -> curate — `agent.sql:28` | refused — `agent.sql:34` | refused — `agent_service.go:95-97` | -> curate — (unchanged) | -> curate — resolved (undecided in the input): default: unchanged (a persisted column; nothing to recover). |

Added column: N create, the insert of a thread with its mode, stepped from `(none)` (DESIGN 5.3, amendment 515).

| State | N create |
| --- | --- |
| (none) | -> free ; -> review ; -> organize ; -> analyze ; -> curate — (the requested mode; INSERT, `agent.sql:17-26`; I is decided first, `agent_service.go:95-97`) (amendment 515) |
| free | -> free — N create inserts a new row, (none) x N create; a thread that has a row takes S or M (amendment 515) |
| review | -> review — N create inserts a new row, (none) x N create; a thread that has a row takes S or M (amendment 515) |
| organize | -> organize — N create inserts a new row, (none) x N create; a thread that has a row takes S or M (amendment 515) |
| analyze | -> analyze — N create inserts a new row, (none) x N create; a thread that has a row takes S or M (amendment 515) |
| curate | -> curate — N create inserts a new row, (none) x N create; a thread that has a row takes S or M (amendment 515) |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| free | H restart | `-> free` | default: unchanged (a persisted column; nothing to recover). [input Open; questions.md F] |
| review | H restart | `-> review` | default: unchanged (a persisted column; nothing to recover). [input Open; questions.md F] |
| organize | H restart | `-> organize` | default: unchanged (a persisted column; nothing to recover). [input Open; questions.md F] |
| analyze | H restart | `-> analyze` | default: unchanged (a persisted column; nothing to recover). [input Open; questions.md F] |
| curate | H restart | `-> curate` | default: unchanged (a persisted column; nothing to recover). [input Open; questions.md F] |
