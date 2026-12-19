package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/kernel/problem"
)

// Stream is the success body of an operation that writes its own response:
// a file served with Range support, a redirect whose Location depends on the
// request URL, or an archive streamed as it is built. write runs once the
// operation has succeeded, with the request and its writer; it sets every
// header and the status itself. A failure the operation can still answer
// with a Problem belongs in the handler, before it returns the stream
// (legacy: server/internal/api/httpx/stream.go:14-28).
//
// The operation documents the stream through Operation.Stream and
// Operation.Responses, since huma cannot derive a schema from it.
func Stream(write func(w http.ResponseWriter, r *http.Request)) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(ctx huma.Context) {
		c := callOf(ctx.Context())
		if c == nil {
			// Only an API whose adapter did not build the Call reaches here;
			// nothing can be written.
			return
		}
		write(c.W, c.R)
	}}
}

// JSONStream is the success body of an operation that must act once its
// answer has reached the client, such as a restore that restarts the runtime
// right after accepting it: it writes value as JSON with status, flushes it
// to the client, and then runs after. The operation documents the body
// through Operation.StreamJSON (legacy: server/internal/api/httpx/stream.go:30-50).
func JSONStream(status int, value any, after func()) *huma.StreamResponse {
	return Stream(func(w http.ResponseWriter, r *http.Request) {
		body, err := json.Marshal(value)
		if err != nil {
			WriteProblem(w, r, problem.Refuse(problem.AboutInternalServerError, err))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		after()
	})
}

// EventStream is the success body of an operation that answers with
// server-sent events. run gets the request and send, which writes one event
// whose data is value as JSON, flushes it, and reports whether the client
// still receives; the stream ends when run returns. The response is
// text/event-stream, never cached. A writer that cannot flush is answered
// with about/internal-server-error instead (legacy:
// server/internal/api/httpx/stream.go:52-65).
//
// The request's context ends when the client leaves and, for the operations
// the contract answers with an event stream, when the generation's shutdown
// begins (DESIGN 9.5): run loops over wait.Queue.Take with that context as
// the cancel cause.
func EventStream(run func(r *http.Request, send func(event string, value any) bool)) *huma.StreamResponse {
	return EventStreamOptions{}.Stream(run)
}

// EventStreamOptions are the optional parts of an EventStream (legacy:
// server/internal/api/httpx/stream.go:67-76).
type EventStreamOptions struct {
	// Header holds response headers beyond the event stream's own, such as
	// the X-Accel-Buffering that keeps a reverse proxy from buffering it.
	Header http.Header
	// Unsupported runs, with the request, before a writer that cannot
	// flush is answered with the 500: an operation that already started
	// work for the stream releases it here.
	Unsupported func(r *http.Request)
}

// Stream is the EventStream of run with these options (legacy:
// server/internal/api/httpx/stream.go:78-108).
func (o EventStreamOptions) Stream(run func(r *http.Request, send func(event string, value any) bool)) *huma.StreamResponse {
	return Stream(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			if o.Unsupported != nil {
				o.Unsupported(r)
			}
			WriteProblem(w, r, problem.Refuse(problem.AboutInternalServerError, errors.New("streaming unsupported")))
			return
		}
		writeEventStream(w, flusher, o.Header, func(send func(event string, v any) bool) { run(r, send) })
	})
}

// writeEventStream sets the event stream's headers and runs run with send.
func writeEventStream(w http.ResponseWriter, fl http.Flusher, header http.Header, run func(send func(event string, v any) bool)) {
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	for name, values := range header {
		for _, v := range values {
			h.Add(name, v)
		}
	}
	run(func(event string, v any) bool {
		data, err := json.Marshal(v)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
			return false
		}
		fl.Flush()
		return true
	})
}
