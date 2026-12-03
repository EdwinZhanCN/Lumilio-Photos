package httpx

import (
	"net/http"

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
