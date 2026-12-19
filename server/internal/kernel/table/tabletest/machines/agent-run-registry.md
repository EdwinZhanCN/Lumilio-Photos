# agent-run-registry

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-run-registry.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-run-registry", ...)`) |
| Kind | memory |
| State lives in | ops.RunRegistry (run id -> cancel handle) |
| Only writer | `ops.RunRegistry` |
| Serialized by | one `cell.Cell` (leaf critical section, no wait inside; DESIGN 6.4) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| absent | no entry for the run | yes | yes | `run_registry.go:41-44` |
| registered | entry with cancel func, `cancelRequested=false` | no | no | `run_registry.go:32-36` |
| cancel_flagged | entry with `cancelRequested=true` | no | no | `run_registry.go:45` |

Initial: `absent`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| G register | `AskAgent` after `runner.Run`; `ResumeAgent` after the activation transaction succeeded | `agent_service.go:351`, `:410` |
| Q request-cancel | `CancelRun` after `RequestAgentRunCancel` matched a row | `agent_service.go:454`, `run_registry.go:38-47` |
| P poll-cancelled | the session middleware asks whether to persist the turn (`shouldPersist`) | `run_registry.go:49-54`, `agent_service.go:153-155` |
| D delete | `FinishRun` (first statement) and `cleanupCancelled` | `agent_service.go:470`, `:522`; `run_registry.go:56-59` |
| H restart | process restart | no handling (map empty after restart) |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | G register | Q request-cancel | P poll-cancelled | D delete | H restart |
| --- | --- | --- | --- | --- | --- |
| absent | -> registered — `run_registry.go:32-36` | refused(no entry; returns `nil, false`, `CancelRun` finishes the run itself) — `run_registry.go:41-44`, `agent_service.go:461-466` | -> absent — (returns false: persist allowed) `run_registry.go:49-54` | -> absent — (no-op delete) `run_registry.go:56-59` | -> absent |
| registered | -> registered — (overwrites entry; run ids are unique so not reached) `run_registry.go:35` | -> cancel_flagged — `run_registry.go:45-46` | -> registered — (false) `run_registry.go:49-54` | -> absent — `run_registry.go:58` | -> absent — (entry lost; the DB run row is left as is) |
| cancel_flagged | -> registered — (flag reset; not reached) `run_registry.go:35` | -> cancel_flagged — (idempotent; returns the same cancel func) `run_registry.go:45-46` | -> cancel_flagged — (true: persist skipped) `run_registry.go:49-54` | -> absent — `run_registry.go:58` | -> absent |

## Unreachable states

None.

## Resolved cells

None: the input matrix had no undecided cell.
