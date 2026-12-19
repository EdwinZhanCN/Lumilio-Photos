# agent-checkpoint

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-checkpoint.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-checkpoint", ...)`) |
| Kind | persisted |
| State lives in | agent_checkpoints |
| Only writer | `agent/store.Checkpoints` |
| Serialized by | the catalog writer: every transition is one write transaction (DESIGN 6.1) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| absent | no row | yes | no | `server/internal/agent/core/agent_store.go:23-31` (Get returns `false` on no row) |
| present | serialized ADK state of an interrupted run; blob `data`, `updated_at` | no | no | `server/internal/catalog/repo/queries/agent.sql:5-11` |

Initial: `absent`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| I interrupt-save | the ADK runner persists the interrupted run under `thread.CheckpointKey` (runs were started with `adk.WithCheckPointID` and `CheckPointStore: s.store`) | `agent_service.go:343`, `:350`; `agent_store.go:34-44`; evidence that a checkpoint exists after an interrupt: `server/internal/agent/core/agent_lifecycle_test.go:168-170` |
| A finish-awaiting | stream ends on interrupt: `FinishRun("awaiting_confirmation")` (no checkpoint statement); only with a checkpoint present: without one the run is finished `failed` (`agent-run` C) and this table takes D finish-done (amendment 517) | `agent_service.go:510-517` |
| R resume-read | `ResumeAgent` -> `runner.ResumeWithParams` reads the checkpoint | `agent_service.go:385-394` |
| D finish-done | `FinishRun("completed"/"failed")` deletes it, inside the finish transaction (`agent-run` header, DESIGN 6.3) and only when `FinishAgentThread` changed the thread row, i.e. the thread is still bound to the run being finished; a finish of an earlier run changes nothing here (amendment 055) | `agent_service.go:510-513` |
| X finish-cancelled | `FinishRun("cancelled")` deletes it (the old `cleanupCancelled`), inside the finish transaction (`agent-run` header, DESIGN 6.3) and only when `FinishAgentThread` changed the thread row, i.e. the thread is still bound to the run being finished; a finish of an earlier run changes nothing here (amendment 055) | `agent_service.go:528-530` |
| U owner-delete | thread or user row deleted | no handling: no FK and no delete statement (`000001_storage_baseline.up.sql:74-78`) |
| H restart | process restart | no handling needed or present: row persists |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

| State | I interrupt-save | A finish-awaiting | R resume-read | D finish-done | X finish-cancelled | U owner-delete | H restart |
| --- | --- | --- | --- | --- | --- | --- | --- |
| absent | -> present — `agent_store.go:34-44`, `agent.sql:5-11` | -> absent — not taken: a run that ends awaiting without a checkpoint is finished failed (agent-run C), and this table takes D, absent x D (questions.md F; amendment 517) | refused(`ResumeWithParams` error, run record set `failed`, HTTP 500 "failed to resume agent") — `agent_service.go:385-393` | -> absent — (DELETE matches none, no error) `agent.sql:13-15`, `agent_store.go:46-51` | -> absent — (same) `agent.sql:13-15` | -> absent | -> absent |
| present | -> present — (upsert overwrite) `agent.sql:5-11` | -> present — (kept; "still-retryable checkpoint") `agent_service.go:372-374` | -> present — (read; whether the library rewrites it during resume is UNKNOWN) `agent_service.go:385` | -> absent — `agent.sql:13-15`, `agent_service.go:511` | -> absent — `agent.sql:13-15`, `agent_service.go:528` | -> present — (orphaned: no FK, no cleanup) `000001_storage_baseline.up.sql:74-78` | -> present |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| absent | A finish-awaiting | `-> absent` | a run that ends awaiting without a checkpoint is finished `failed` (agent-run); no checkpoint appears [input Open; questions.md F] |
