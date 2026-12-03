package httpx

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"
)

// RequestBody hands an operation the request whose body it reads itself, as
// a stream: a multipart upload read part by part, or a form whose files
// spill to temporary files. Embed it in the input struct instead of a Body
// field; Huma then neither reads nor buffers the body, so the operation
// documents it through [Operation.Request].
//
// The operation's MaxBodyBytes still limits the body: reading past it fails
// with [*http.MaxBytesError], as [http.MaxBytesReader] does. Its
// BodyReadTimeout does not apply; Huma sets read deadlines only on a body it
// reads.
type RequestBody struct {
	request *http.Request
}

// Resolve captures the request before the operation runs.
func (b *RequestBody) Resolve(ctx huma.Context) []error {
	request, writer := unwrap(ctx)
	if limit := ctx.Operation().MaxBodyBytes; limit > 0 {
		request.Body = http.MaxBytesReader(writer, request.Body, limit)
	}
	b.request = request
	return nil
}

// Request returns the request, whose body the operation reads.
func (b *RequestBody) Request() *http.Request {
	return b.request
}
