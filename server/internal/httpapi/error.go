package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/kernel/problem"
)

// Error is a refusal on its way out of a huma operation (legacy:
// server/internal/api/httpx/problem.go:52-101): its status, its Retry-After,
// its application/problem+json media type, and its body with the instance
// minted when it was raised. It has no exported field, so the schema huma
// registers for it is empty, and Finish deletes it with the default
// responses that reference it.
type Error struct {
	p prepared
}

var (
	_ huma.StatusError       = (*Error)(nil)
	_ huma.HeadersError      = (*Error)(nil)
	_ huma.ContentTypeFilter = (*Error)(nil)
)

// Error reports the status text; the cause stays in the request log.
func (e *Error) Error() string { return http.StatusText(e.p.row.Status) }

// Unwrap is the cause.
func (e *Error) Unwrap() error { return e.p.ref.Cause }

// GetStatus is the status of the refusal's row.
func (e *Error) GetStatus() int { return e.p.row.Status }

// GetHeaders is the Retry-After of the refusal, if its row has one.
func (e *Error) GetHeaders() http.Header {
	h := http.Header{}
	if secs, ok := e.p.ref.RetryAfter(); ok {
		h.Set("Retry-After", strconv.FormatInt(secs, 10))
	}
	return h
}

// ContentType is the Problem media type, whatever was negotiated.
func (e *Error) ContentType(string) string { return problem.MediaType }

// MarshalJSON is the Problem body (WriteProblem's).
func (e *Error) MarshalJSON() ([]byte, error) { return e.p.body, nil }

// raise turns what a handler returned into the error huma writes, and
// records it for the request log: a refusal is its row, anything else is
// about/internal-server-error with the error as its cause (legacy:
// server/internal/api/httpx/problem.go:116-127).
func raise(ctx context.Context, err error) *Error {
	var ref problem.Refusal
	if !errors.As(err, &ref) {
		ref = problem.Refuse(problem.AboutInternalServerError, err)
	}
	return &Error{p: prepare(stateOf(ctx), ref)}
}

// newHumaError replaces huma.NewError: the errors huma raises itself are
// Problems of the registry, and a validation failure is about/bad-request,
// not huma's 422 (legacy: server/internal/api/httpx/problem.go:129-149).
// Without a request it is recorded nowhere; huma raises one at registration,
// for the schema of its error type only.
func newHumaError(status int, message string, errs ...error) huma.StatusError {
	return &Error{p: prepare(nil, problem.Refuse(humaCode(status), humaCause(message, errs)))}
}

func newHumaErrorWithContext(ctx huma.Context, status int, message string, errs ...error) huma.StatusError {
	var st *reqState
	if ctx != nil {
		st = stateOf(ctx.Context())
	}
	return &Error{p: prepare(st, problem.Refuse(humaCode(status), humaCause(message, errs)))}
}

// humaCode is the about row of a status huma answers: the old transport
// answered problem.About(status) (about:blank with that status), and the
// 422 of validation as 400.
func humaCode(status int) problem.Code {
	if status == http.StatusUnprocessableEntity {
		status = http.StatusBadRequest
	}
	for _, row := range problem.Rows() {
		if !row.Typed && row.Status == status && strings.HasPrefix(string(row.Code), "about/") {
			return row.Code
		}
	}
	// TODO(port): the old transport answered any status huma raised as
	// about:blank with that status; the registry has an about row only for
	// the statuses the contract documents (huma's 406 and 0, for one, have
	// none), so such a status is answered as about/internal-server-error.
	return problem.AboutInternalServerError
}

// humaCause is the cause the request log records. A huma.ErrorDetail prints the
// value it refused, which may be a password or a whole body holding one, so the
// cause says only what was wrong and where.
func humaCause(message string, errs []error) error {
	cause := errors.New(message)
	said := make([]error, 0, len(errs))
	for _, err := range errs {
		var d *huma.ErrorDetail
		if errors.As(err, &d) {
			err = fmt.Errorf("%s (%s)", d.Message, d.Location)
		}
		said = append(said, err)
	}
	if joined := errors.Join(said...); joined != nil {
		cause = fmt.Errorf("%s: %w", message, joined)
	}
	return cause
}
