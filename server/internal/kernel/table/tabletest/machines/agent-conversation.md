# agent-conversation

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-conversation.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-conversation", ...)`) |
| Kind | memory |
| State lives in | ops.Conversations (per thread, TTL) |
| Only writer | `ops.Conversations` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| absent | no history for the thread | yes | no | `conversation.go:62-64` |
| present | message history (system messages dropped) with `lastAccess` within TTL | no | no | `conversation.go:77-93` |
| expired | entry exists but `now - lastAccess > ttl`; invisible, removed lazily or by the janitor | no | no | `conversation.go:65-68`, `:109-118` |

Initial: `absent`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| R replace | end of an agent turn: `AfterAgent` overwrites the history with the final agent state (compacted by summarization when it ran); skipped if `ctx.Err() != nil` or a user stop was requested | `server/internal/agent/core/session_middleware.go:25-30`; `agent_service.go:153-155` |
| M messages-read | `AskAgent` loads history for the next turn | `agent_service.go:344`; `conversation.go:57-72` |
| T ttl-elapse | wall time passes `lastAccess + ttl` | `conversation.go:65-68` |
| S sweep | janitor tick | `conversation.go:96-118` |
| C cancel-skip | the run was cancelled (`RunRegistry.CancelRequested`) or its context ended: `Replace` is not called | `session_middleware.go:26`; `agent_service.go:154` |
| U thread-terminal | thread finishes `completed`/`failed`/`cancelled` | no handling: `FinishRun` does not touch the conversation store (`agent_service.go:469-519`) |
| H restart | process restart | no handling: in-memory only |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | R replace | M messages-read | T ttl-elapse | S sweep | C cancel-skip | U thread-terminal | H restart |
| --- | --- | --- | --- | --- | --- | --- | --- |
| absent | -> present — `conversation.go:89-92` | -> absent — (returns nil) `conversation.go:62-64` | refused(no entry) — `conversation.go:62-64` | refused(no entry) — `conversation.go:113-117` | -> absent — (nothing stored) `session_middleware.go:26-28` | -> absent — resolved (undecided in the input): default: keep the history until TTL (old behaviour: a cancelled or failed thread keeps its earlier turns, and a completed thread keeps them for 2 h after its last access). | -> absent |
| present | -> present — (overwrite, `lastAccess = now`) `conversation.go:89-92` | -> present — (`lastAccess = now`; returns a sanitized copy: system messages already dropped, trailing unresolved assistant tool-calls and orphan tool messages removed) `conversation.go:70-71`, `:123-137` | -> expired — `conversation.go:65-66` | -> present — (not expired) `conversation.go:113-117` | -> present — (previous turns kept; the cancelled turn is not added) `session_middleware.go:26-28` | -> present — resolved (undecided in the input): default: keep the history until TTL (old behaviour: a cancelled or failed thread keeps its earlier turns, and a completed thread keeps them for 2 h after its last access). | -> absent |
| expired | -> present — (overwrite) `conversation.go:89-92` | -> absent — (deleted lazily, returns nil) `conversation.go:65-68` | -> expired | -> absent — `conversation.go:113-117` | -> expired — (unchanged) `session_middleware.go:26-28` | -> expired — resolved (undecided in the input): default: keep the history until TTL (old behaviour: a cancelled or failed thread keeps its earlier turns, and a completed thread keeps them for 2 h after its last access). | -> absent |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| absent | U thread-terminal | `-> absent` | default: keep the history until TTL (old behaviour: a cancelled or failed thread keeps its earlier turns, and a completed thread keeps them for 2 h after its last access). [input Open; questions.md F] |
| present | U thread-terminal | `-> present` | default: keep the history until TTL (old behaviour: a cancelled or failed thread keeps its earlier turns, and a completed thread keeps them for 2 h after its last access). [input Open; questions.md F] |
| expired | U thread-terminal | `-> expired` | default: keep the history until TTL (old behaviour: a cancelled or failed thread keeps its earlier turns, and a completed thread keeps them for 2 h after its last access). [input Open; questions.md F] |
