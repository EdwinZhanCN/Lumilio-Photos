// Package agent is the HTTP transport of the Lumilio Agent, registered on
// Huma through [server/internal/api/httpx] ([Register]) and calling
// [server/internal/agent/core.AgentService], the session ref store, the
// authorized library, and [server/internal/agent/pins.Service].
//
// A chat or resume runs the Agent and answers with server-sent events
// ([httpx.EventStreamOptions]): session_info, run_status, message,
// side_event, a heartbeat every 30 seconds while idle, then run_status and
// done, or the retryable agent/operation-failed reference as an error
// event. Nginx is told not to buffer the stream. A client that goes away
// cancels the run, which is finished either way; a writer that cannot
// flush cancels it before the 500. Only these two operations pass the
// Agent provider gate; cancel, effect receipts, tools, refs, and pins
// answer whether or not a provider is configured.
//
// Refs and pins are scoped to the signed-in user (and a ref to its
// thread): one in another scope, missing, or expired is the same 404, so
// existence never leaks. Ref and pin hydration pages clamp instead of
// refusing; the pin list and search share the asset wall's request
// contract ([server/internal/api/assetquery]) and owner scope.
package agent
