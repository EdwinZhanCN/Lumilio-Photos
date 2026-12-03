package httpx

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"server/internal/api/problem"

	"github.com/danielgtaylor/huma/v2"
)

// Stream is the success body of an operation that writes its own response:
// a file served with Range support, a redirect whose Location depends on the
// request URL, or an archive streamed as it is built. write runs once the
// operation has succeeded, with the request and its writer; it sets every
// header and the status itself. A failure the operation can still answer
// with a Problem belongs in the handler, before it returns the stream.
//
// The operation documents the stream through [Operation.Stream] and
// [Operation.Responses], since Huma cannot derive a schema from it.
func Stream(write func(w http.ResponseWriter, r *http.Request)) *huma.StreamResponse {
	return &huma.StreamResponse{Body: func(ctx huma.Context) {
		r, w := unwrap(ctx)
		write(w, r)
	}}
}

// JSONStream is the success body of an operation that must act once its
// answer has reached the client, such as a restore that restarts the runtime
// right after accepting it: it writes value as JSON with status, flushes it
// to the client, and then runs after. The operation documents the body
// through [Operation.StreamJSON].
func JSONStream(status int, value any, after func()) *huma.StreamResponse {
	return Stream(func(w http.ResponseWriter, r *http.Request) {
		body, err := json.Marshal(value)
		if err != nil {
			writeProblem(w, r, problem.About(http.StatusInternalServerError, err))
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
// with the about:blank 500 instead.
//
// The operation documents the stream as [Operation.Stream] of
// "text/event-stream". [EventStreamOptions] adds response headers or acts
// on a writer that cannot flush.
func EventStream(run func(r *http.Request, send func(event string, value any) bool)) *huma.StreamResponse {
	return EventStreamOptions{}.Stream(run)
}

// EventStreamOptions are the optional parts of an [EventStream].
type EventStreamOptions struct {
	// Header holds response headers beyond the event stream's own, such as
	// the X-Accel-Buffering that keeps a reverse proxy from buffering it.
	Header http.Header
	// Unsupported runs, with the request, before a writer that cannot
	// flush is answered with the 500: an operation that already started
	// work for the stream releases it here.
	Unsupported func(r *http.Request)
}

// Stream is the [EventStream] of run with these options.
func (o EventStreamOptions) Stream(run func(r *http.Request, send func(event string, value any) bool)) *huma.StreamResponse {
	return Stream(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			if o.Unsupported != nil {
				o.Unsupported(r)
			}
			writeProblem(w, r, problem.About(http.StatusInternalServerError, errors.New("streaming unsupported")))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		for name, values := range o.Header {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
		run(r, func(event string, value any) bool {
			data, err := json.Marshal(value)
			if err != nil {
				return false
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data); err != nil {
				return false
			}
			flusher.Flush()
			return true
		})
	})
}

// writeProblem answers a request whose stream has not started with failure.
func writeProblem(w http.ResponseWriter, r *http.Request, failure problem.Failure) {
	failed := newError(failure)
	if c, ok := ginContext(r.Context()); ok {
		Record(c, failed.failure, failed.instance)
	}
	for name, values := range failed.GetHeaders() {
		for _, value := range values {
			w.Header().Add(name, value)
		}
	}
	body, _ := failed.MarshalJSON()
	w.Header().Set("Content-Type", problem.MediaType)
	w.WriteHeader(failed.GetStatus())
	_, _ = w.Write(body)
}

// unwrap returns the request and writer of ctx: the gin context the adapter
// put in the request context, or, under humatest, the standard-library
// request and writer of Huma's test adapter.
func unwrap(ctx huma.Context) (*http.Request, http.ResponseWriter) {
	if c, ok := ginContext(ctx.Context()); ok {
		return c.Request, c.Writer
	}
	for {
		switch current := ctx.(type) {
		case interface {
			Unwrap() (*http.Request, http.ResponseWriter)
		}:
			return current.Unwrap()
		case interface{ Unwrap() huma.Context }:
			ctx = current.Unwrap()
		default:
			panic("httpx: the response of a streamed operation cannot be reached")
		}
	}
}
