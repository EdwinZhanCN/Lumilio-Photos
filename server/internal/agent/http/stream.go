package http

import (
	"errors"
	nethttp "net/http"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/agent/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// stream is the event stream of an accepted run (legacy: stream.go:51-66): a
// writer that cannot flush disconnects the run before the 500 (UF); nginx is
// told not to buffer the stream.
func (h handlers) stream(ss *ops.Session) *huma.StreamResponse {
	return httpapi.EventStreamOptions{
		Header: nethttp.Header{"X-Accel-Buffering": {"no"}},
		Unsupported: func(*nethttp.Request) {
			cs := chatStream{state: agent.StreamNotStarted}
			if cs.step(agent.StreamOnUFNoFlush) {
				ss.Disconnect()
			}
		},
	}.Stream(func(r *nethttp.Request, send func(string, any) bool) {
		cs := chatStream{ss: ss, r: r, send: send, clock: h, state: agent.StreamNotStarted}
		cs.run()
	})
}

// chatStream is one value of agent-chat-stream, owned by the handler's
// goroutine (migration/design/machines/agent-chat-stream.md).
type chatStream struct {
	ss    *ops.Session
	r     *nethttp.Request
	send  func(string, any) bool
	clock handlers
	state agent.StreamState
}

// step takes ev; a refusal leaves the state and reports false.
func (cs *chatStream) step(ev agent.StreamEvent) bool {
	outcomes, refusal := agent.StreamTable.Step(cs.state, ev)
	if refusal != nil || len(outcomes) != 1 {
		return false
	}
	cs.state = outcomes[0].State
	return true
}

// event writes one event; nil data is "{}" (legacy: stream.go:33-46).
func (cs *chatStream) event(name string, data any) {
	if cs.r.Context().Err() != nil {
		return
	}
	if data == nil {
		data = struct{}{}
	}
	cs.send(name, data)
}

func (cs *chatStream) runStatus(status string) {
	cs.event("run_status", map[string]any{"run_id": cs.ss.RunID(), "status": status})
}

// streamError is the retryable agent/operation-failed reference (legacy:
// sendStreamError).
func (cs *chatStream) streamError() {
	row, _ := problem.Lookup(problem.AgentOperationFailed)
	cs.event("error", ProblemReferenceDTO{Type: row.Type, Instance: problem.Instance(id.Random().New()), Retryable: true})
}

// run is the loop over the chat's queue (DESIGN 9.5): StreamIdle bounds each
// take and its timeout is a heartbeat; the request's end is a disconnect.
func (cs *chatStream) run() {
	if !cs.step(agent.StreamOnSStart) {
		return
	}
	cs.event("session_info", cs.ss.Info())
	cs.runStatus(string(agent.RunRunning))
	for {
		it, err := cs.ss.Take(wait.FromRequest(cs.r.Context(), wait.StreamIdle, cs.clock.clock))
		switch {
		case errors.Is(err, wait.ErrTimeout):
			if cs.step(agent.StreamOnHBHeartbeat) {
				cs.event("heartbeat", map[string]any{"timestamp": cs.clock.clock.Now().Unix()})
			}
			continue
		case err != nil:
			// The request ended (DC), or the generation's shutdown cancelled
			// it (SD): the same path (amendment 252).
			ev := agent.StreamOnDCDisconnect
			if !errors.Is(err, wait.ErrCancelled) {
				ev = agent.StreamOnSDShutdown
			}
			if cs.step(ev) {
				cs.ss.Disconnect()
			}
			return
		}
		if cs.handle(it) {
			return
		}
	}
}

// handle relays one item and reports whether the stream has closed. A
// terminal item is taken with End first: the run is finished then and its
// run_status is the status the finish resolved (legacy: stream.go:160-182).
func (cs *chatStream) handle(it ops.Item) bool {
	switch it.Kind {
	case ops.ItemSide:
		if cs.step(agent.StreamOnSESideEvent) {
			cs.event(it.Event, it.Data)
		}
	case ops.ItemMessage, ops.ItemInterrupt:
		ev := agent.StreamOnMMessage
		if it.Kind == ops.ItemInterrupt {
			ev = agent.StreamOnNInterrupt
		}
		if cs.step(ev) {
			cs.event(it.Event, it.Data)
		}
	case ops.ItemRecvError:
		if cs.step(agent.StreamOnSRRecvError) {
			cs.streamError()
		}
	case ops.ItemClose:
		status := cs.ss.End(it)
		if cs.step(agent.StreamOnKIterClose) {
			cs.runStatus(string(status))
			cs.event("done", nil)
		}
		return true
	case ops.ItemCancelled:
		status := cs.ss.End(it)
		if cs.step(agent.StreamOnCECancelError) {
			cs.runStatus(string(status))
			cs.event("done", nil)
		}
		return true
	case ops.ItemFailed:
		status := cs.ss.End(it)
		if cs.step(agent.StreamOnEEError) {
			cs.runStatus(string(status))
			cs.streamError()
		}
		return true
	}
	return false
}
