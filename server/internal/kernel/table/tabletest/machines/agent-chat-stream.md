# agent-chat-stream

| | |
|---|---|
| Behaviour source | `migration/inputs/machines/agent-chat-stream.md` (old server at `44d47d07`): its Guards, Writers and Open sections stay the reference for what each transition checks and writes |
| Owner | `internal/agent` (the table is declared there with `table.New("agent-chat-stream", ...)`) |
| Kind | memory |
| State lives in | one value per SSE response |
| Only writer | `http.chatStream` |
| Serialized by | one goroutine owns the value (DESIGN 6.5) |

## States

| State | Meaning | Initial? | Terminal? | Cite |
| --- | --- | --- | --- | --- |
| not_started | `StreamResponse` built, handler body not yet run; run already registered and executing | yes | no | `server/internal/api/httpx/stream.go:78-96` |
| streaming | relaying iterator and side-channel events; `awaitingConfirmation=false` | no | no | `stream.go:111-195` |
| streaming_interrupted | an `Action.Interrupted` event was seen; `awaitingConfirmation=true` (never reset) | no | no | `stream.go:185-187` |
| draining_after_disconnect | client gone, or the generation's shutdown began (`SD`, amendment 252); the run is cancelled; the stream discards events until the iterator closes, then `finish("cancelled")` | no | no | `stream.go:113-126` |
| closed | loop returned (run finished completed / awaiting_confirmation / cancelled / failed, or the stream never started) | no | yes | `stream.go:163`, `:178`, `:183` |

Initial: `not_started`.

## Events

| Event | Trigger (who/what raises it) | Cite |
| --- | --- | --- |
| S start | the handler body runs and writes `session_info` and `run_status=running` | `stream.go:56-58`; `httpx/stream.go:96` |
| M message | normal iterator event, or a streaming message chunk | `stream.go:189-193` |
| N interrupt | iterator event with `Action.Interrupted` (a confirmation-gated tool) | `stream.go:185-187` |
| K iter-close | iterator exhausted (`!res.ok` or channel closed): side channel drained, `finish(completed or awaiting_confirmation)`, `run_status`, `done` | `stream.go:138-163` |
| CE cancel-error | iterator emits `adk.CancelError` | `stream.go:174-178` |
| EE error | iterator emits any other `event.Err` (LLM provider error, provider deadline, tool failure): `finish("failed")`, `run_status`, `error` event; NO `done` event | `stream.go:180-183` |
| SR recv-error | a streamed message chunk fails mid-message (not EOF): `error` event emitted, loop continues | `stream.go:260-263` |
| DC disconnect | `r.Context().Done()`. The stream cancels its run in memory first (the registry's cancel and the run's context, which ends every tool's `Put`), then writes `cancel_requested` on `Cleanup`, closes the chat's queue and returns; the iterator pump drains (amendment 333). A withdrawn write leaves the row `running`, and the drain's `K` still finishes it `cancelled` (`agent-run` `running x F`). The old stream wrote the row first and cancelled in memory only when the write succeeded (`agent_service.go:438-455`), so a lost write left the run uncancelled (amendment 252) | `stream.go:113-126` |
| HB heartbeat | 30 s ticker | `stream.go:23`, `:94`, `:128-129` |
| SE side-event | tool side channel (buffer 100) delivers. The side events and the iterator's events are one `wait.Queue` per chat, which the stream alone takes (DESIGN 9.5, amendment 252; the old loop selected over two channels). A tool's send is a `Put` bounded by `SideEvent` and cancelled with its run; a side event that does not fit by then is dropped (DESIGN 9.5, amendment 161). The old tool's send blocked with no deadline (`core/tool_registry.go:261-264`) | `stream.go:131-136`; `agent.go:102` |
| UF no-flush | response writer is not an `http.Flusher`: `CancelRun`, then 500 problem; loop never runs | `httpx/stream.go:80-86`; `stream.go:55-59` |
| SD shutdown | the generation's shutdown begins: the router cancels the stream's context from `http.Server.RegisterOnShutdown` (DESIGN 8.3, 9.5; amendment 160). The old server had no agent-specific handling: `Shutdown` waited for handlers up to `shutdownTimeout` and the loop was not told to stop, so every shutdown with an open chat ran out the timeout | `server/app/app.go:986-988`, `:1053-1057` |

## Table

Cell grammar: DESIGN.md section 5. Every cell is one or more outcomes (`-> state`, `refused(...)`) and a note after ` — `.

Events S-K:

| State | S start | M message | N interrupt | K iter-close | CE cancel-error |
| --- | --- | --- | --- | --- | --- |
| not_started | -> streaming — `httpx/stream.go:96`, `stream.go:56-58` | refused(loop not entered) — `httpx/stream.go:79-96` | refused(loop not entered) — `httpx/stream.go:79-96` | refused(loop not entered) — `httpx/stream.go:79-96` | refused(loop not entered) — `httpx/stream.go:79-96` |
| streaming | refused(already started) — `stream.go:56-58` | -> streaming — `stream.go:189-193` | -> streaming_interrupted — `stream.go:185-187` | -> closed — (`finish("completed")`; `run_status`, `done`) `stream.go:157-163` | -> closed — (`finish("cancelled")`; `run_status`, `done`) `stream.go:175-178` |
| streaming_interrupted | refused — `stream.go:56-58` | -> streaming_interrupted — `stream.go:189-193` | -> streaming_interrupted — `stream.go:185-187` | -> closed — (`finish("awaiting_confirmation")`; `run_status`, `done`) `stream.go:158-163` | -> closed — (`finish("cancelled")`) `stream.go:175-178` |
| draining_after_disconnect | refused — `stream.go:113-126` | -> draining_after_disconnect — (event discarded by `drainAgentEvent`) `stream.go:122` | -> draining_after_disconnect — (flag not set; discarded) `stream.go:122` | -> closed — (`finish("cancelled")` in the drain goroutine; no SSE written) `stream.go:117-125` | -> draining_after_disconnect — (discarded; the drain loop only ends when the iterator closes) `stream.go:118-124` |
| closed | refused(handler returned) — `stream.go:163` | refused — `stream.go:163` | refused — `stream.go:163` | refused — `stream.go:163` | refused — `stream.go:178` |

Events EE-SD:

| State | EE error | SR recv-error | DC disconnect | HB heartbeat | SE side-event | UF no-flush | SD shutdown |
| --- | --- | --- | --- | --- | --- | --- | --- |
| not_started | refused(loop not entered) — `httpx/stream.go:79-96` | refused — `httpx/stream.go:79-96` | -> draining_after_disconnect — resolved (undecided in the input): as `streaming` x DC: the loop's first select sees Done | refused — `httpx/stream.go:79-96` | refused — `httpx/stream.go:79-96` | -> closed — accepted open item (questions.md E): the run is finished `cancelled`, not left `cancel_requested` with its thread bound. Old cell: -> closed (`CancelRun` then 500 `streaming unsupported`; the run is left `cancel_requested` because nothing consumes the iterator or calls `FinishRun`) `httpx/stream.go:80-86`, `stream.go:55-59` | -> draining_after_disconnect — resolved (undecided in the input): shutdown takes the path of a disconnect (amendment 252; was `-> closed`, amendment 160, under which the drain's `K`/`CE` met `closed` and were refused). The router cancels the stream's context when shutdown begins; the stream cancels its run in memory, requests the `cancel_requested` write, closes the stream queue and returns; the iterator pump discards what the iterator still yields and on `K` finishes the run `cancelled` through the finish transaction (6.3) while the writer still runs (DESIGN 9.5, amendment 333). A pump that outlasts the join of DESIGN 8.3 leaves the run for the next startup step 6 (`agent-run` `cancel_requested x H`, or `running x H` when the cancel write was withdrawn) (questions.md A8; DESIGN 8.3) |
| streaming | -> closed — (`finish("failed")`, `run_status`, `error`; no `done`) `stream.go:180-183` | -> streaming — (`error` event; loop continues; run not failed) `stream.go:260-263` | -> draining_after_disconnect — (`CancelRun`; drain goroutine) `stream.go:113-126` | -> streaming — (`heartbeat` event) `stream.go:128-129` | -> streaming — (`side_event`) `stream.go:131-136` | refused(already writing) — `httpx/stream.go:80-86` | -> draining_after_disconnect — resolved (undecided in the input): shutdown takes the path of a disconnect (amendment 252; was `-> closed`, amendment 160, under which the drain's `K`/`CE` met `closed` and were refused). The router cancels the stream's context when shutdown begins; the stream cancels its run in memory, requests the `cancel_requested` write, closes the stream queue and returns; the iterator pump discards what the iterator still yields and on `K` finishes the run `cancelled` through the finish transaction (6.3) while the writer still runs (DESIGN 9.5, amendment 333). A pump that outlasts the join of DESIGN 8.3 leaves the run for the next startup step 6 (`agent-run` `cancel_requested x H`, or `running x H` when the cancel write was withdrawn) (questions.md A8; DESIGN 8.3) |
| streaming_interrupted | -> closed — (`finish("failed")`) `stream.go:180-183` | -> streaming_interrupted — `stream.go:260-263` | -> draining_after_disconnect — (`CancelRun` cancels the run even though it is only waiting for the user's confirmation; result: run `cancelled`, pending effects `cancelled`, checkpoint and refs deleted) `stream.go:113-126`, `agent_service.go:466`, `:521-538` | -> streaming_interrupted — `stream.go:128-129` | -> streaming_interrupted — `stream.go:131-136` | refused — `httpx/stream.go:80-86` | -> draining_after_disconnect — resolved (undecided in the input): shutdown takes the path of a disconnect (amendment 252; was `-> closed`, amendment 160, under which the drain's `K`/`CE` met `closed` and were refused). The router cancels the stream's context when shutdown begins; the stream cancels its run in memory, requests the `cancel_requested` write, closes the stream queue and returns; the iterator pump discards what the iterator still yields and on `K` finishes the run `cancelled` through the finish transaction (6.3) while the writer still runs (DESIGN 9.5, amendment 333). A pump that outlasts the join of DESIGN 8.3 leaves the run for the next startup step 6 (`agent-run` `cancel_requested x H`, or `running x H` when the cancel write was withdrawn) (questions.md A8; DESIGN 8.3) |
| draining_after_disconnect | -> draining_after_disconnect — (discarded) `stream.go:122` | -> draining_after_disconnect — `stream.go:198-211` | refused(already handled; handler returned) — `stream.go:126` | refused(ticker stopped on return, `defer ticker.Stop()`) — `stream.go:95` | -> draining_after_disconnect — discarded: side events and the iterator's events share one queue, which the stream closed at `DC`: a `Put` answers `wait.ErrClosed` at once, and the pump discards the iterator's events itself (DESIGN 9.5, amendments 252, 333). The cancel of `DC` or `SD` ends any tool's `Put` at once (amendment 161), so nothing waits on an unread queue. Old cell: refused(side channel no longer read) `stream.go:126` | refused — `httpx/stream.go:80-86` | -> draining_after_disconnect — the pump's drain already runs; the run's context, cancelled at `DC`, and the pump's stop bound its `Next` and `Recv`, and the join of DESIGN 8.3 waits for it (amendments 252, 333; was `-> closed`, which refused the drain's own `K`) |
| closed | refused — `stream.go:163`, `:183` | refused — `stream.go:163` | refused(request context cancellation after return has no observer) — `stream.go:163` | refused — `stream.go:95` | refused — `stream.go:163` | refused — `httpx/stream.go:80-86` | refused — `stream.go:163` |

## Unreachable states

None.

## Resolved cells

| State | Event | Outcome | Decided by |
|---|---|---|---|
| not_started | DC disconnect | `-> draining_after_disconnect` | as `streaming` x DC: the loop's first select sees Done [input Open; questions.md F] |
| not_started | UF no-flush | `-> closed` | accepted open item (questions.md E, migration/QUESTIONS.md): the run is finished `cancelled`, not left `cancel_requested` with its thread bound |
| not_started | SD shutdown | `-> draining_after_disconnect` | shutdown takes the path of a disconnect: the run is cancelled, the stream drains, `K` finishes it `cancelled` (amendment 252; questions.md A8; DESIGN 8.3) [input Open; questions.md F] |
| streaming | SD shutdown | `-> draining_after_disconnect` | shutdown takes the path of a disconnect: the run is cancelled, the stream drains, `K` finishes it `cancelled` (amendment 252; questions.md A8; DESIGN 8.3) [input Open; questions.md F] |
| streaming_interrupted | SD shutdown | `-> draining_after_disconnect` | shutdown takes the path of a disconnect: the run is cancelled, the stream drains, `K` finishes it `cancelled` (amendment 252; questions.md A8; DESIGN 8.3) [input Open; questions.md F] |
| draining_after_disconnect | SD shutdown | `-> draining_after_disconnect` | the drain already runs; `Shutdown` bounds it (amendment 252) [input Open; questions.md F] |
