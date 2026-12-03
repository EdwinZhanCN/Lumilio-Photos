package httpx

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"server/internal/api/problem"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
)

// Request-log fields of an answered Problem, kept on the gin context for the
// request logger of the `api` root package.
const (
	ProblemInstanceKey = "lumilio.problem.instance"
	ProblemTypeKey     = "lumilio.problem.type"
	ProblemCauseKey    = "lumilio.problem.cause"
)

// RepositoryBusyRetryAfter is the Retry-After, in seconds, of the
// repository/busy Problem: a maintenance barrier lasts one storage command.
const RepositoryBusyRetryAfter = "5"

// Normalize returns the failure the transport answers with. A cause that
// wraps [storage.ErrRepositoryBusy] is answered with the retryable
// repository/busy Problem, whatever the handler mapped it to: a Repository
// under a maintenance barrier refuses the handle at once, and that refusal is
// never missing, offline, or internal. The storage commands' own storage/busy
// refusal is kept.
func Normalize(failure problem.Failure) problem.Failure {
	if cause := failure.Cause(); cause != nil && errors.Is(cause, storage.ErrRepositoryBusy) &&
		failure.Type() != problem.StorageBusy.Type {
		return problem.New(problem.RepositoryBusy, cause)
	}
	return failure
}

// Record puts the log fields of an answered Problem on the gin context.
func Record(c *gin.Context, failure problem.Failure, instance string) {
	c.Set(ProblemInstanceKey, instance)
	c.Set(ProblemTypeKey, failure.Type())
	if cause := failure.Cause(); cause != nil {
		c.Set(ProblemCauseKey, cause)
	}
}

// Error is a [problem.Failure] on its way out of a Huma operation: its
// status, its Retry-After for repository/busy and rate limits, any headers
// the handler added ([FailWith]), its application/problem+json media type,
// and its body with the occurrence instance minted when it was raised.
type Error struct {
	failure  problem.Failure
	instance string
	headers  http.Header
}

var (
	_ huma.StatusError       = (*Error)(nil)
	_ huma.HeadersError      = (*Error)(nil)
	_ huma.ContentTypeFilter = (*Error)(nil)
)

func newError(failure problem.Failure) *Error {
	return &Error{failure: Normalize(failure), instance: problem.NewInstance()}
}

// Error reports the status text; the private cause stays in the request log.
func (e *Error) Error() string { return http.StatusText(e.failure.Status()) }

// Unwrap returns the private cause.
func (e *Error) Unwrap() error { return e.failure.Cause() }

func (e *Error) GetStatus() int { return e.failure.Status() }

func (e *Error) GetHeaders() http.Header {
	headers := e.headers.Clone()
	if headers == nil {
		headers = http.Header{}
	}
	if e.failure.Type() == problem.RepositoryBusy.Type {
		headers.Set("Retry-After", RepositoryBusyRetryAfter)
	}
	if seconds := e.failure.RetryAfterSeconds(); seconds > 0 {
		headers.Set("Retry-After", strconv.FormatInt(seconds, 10))
	}
	return headers
}

func (e *Error) ContentType(string) string { return problem.MediaType }

func (e *Error) MarshalJSON() ([]byte, error) {
	return json.Marshal(e.failure.Body(e.instance))
}

// Fail answers a request with failure. A handler returns it as its error.
func Fail(_ context.Context, failure problem.Failure) error {
	return newError(failure)
}

// FailWith answers a request with failure and the response headers in
// header, such as the Set-Cookie that ends a browser session.
func FailWith(_ context.Context, failure problem.Failure, header http.Header) error {
	failed := newError(failure)
	failed.headers = header.Clone()
	return failed
}

// answer turns an error a handler returned into the error Huma writes, and
// records it on the request log: one raised by [Fail] keeps its Problem,
// anything else is the about:blank 500.
func answer(ctx context.Context, err error) error {
	var raised *Error
	if !errors.As(err, &raised) {
		raised = newError(problem.About(http.StatusInternalServerError, err))
	}
	if c, ok := ginContext(ctx); ok {
		Record(c, raised.failure, raised.instance)
	}
	return raised
}

// newHumaError replaces [huma.NewError]: the errors Huma raises itself keep
// the Problem shapes and statuses of the API. A validation failure is the
// about:blank 400, not Huma's 422.
func newHumaError(status int, message string, errs ...error) huma.StatusError {
	return newError(problem.About(humaStatus(status), humaCause(message, errs)))
}

func newHumaErrorWithContext(ctx huma.Context, status int, message string, errs ...error) huma.StatusError {
	failure := Normalize(problem.About(humaStatus(status), humaCause(message, errs)))
	instance := problem.NewInstance()
	if c, ok := ginContext(ctx.Context()); ok {
		Record(c, failure, instance)
	}
	return &Error{failure: failure, instance: instance}
}

func humaStatus(status int) int {
	if status == http.StatusUnprocessableEntity {
		return http.StatusBadRequest
	}
	return status
}

func humaCause(message string, errs []error) error {
	cause := errors.New(message)
	if joined := errors.Join(errs...); joined != nil {
		cause = fmt.Errorf("%s: %w", message, joined)
	}
	return cause
}
