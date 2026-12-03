package api

import (
	"encoding/json"
	"net/http"

	"server/internal/api/httpx"
	"server/internal/api/problem"

	"github.com/gin-gonic/gin"
)

const ProblemMediaType = problem.MediaType

// OpenAPI response models are aliases of the registry-owned wire structs.
// Runtime emission still goes exclusively through WriteProblem.
type ProblemResponse = problem.Details
type RateLimitedProblemResponse = problem.RateLimitedDetails
type RepositoryConflictProblemResponse = problem.RepositoryConflictDetails
type StorageConfirmationRequiredProblemResponse = problem.StorageConfirmationRequiredDetails
type StorageActionUnavailableProblemResponse = problem.StorageActionUnavailableDetails
type StorageNameCollisionProblemResponse = problem.StorageNameCollisionDetails

// RepositoryCommandProblemResponse is the OpenAPI placeholder for the 409
// union of the Repository commands (rename, detach, candidate reconnect):
// tools/openapi replaces its schema with the exact oneOf of the typed
// action refusal, busy, ownership, identity, original-online, volume
// qualification, and name-collision Problems.
type RepositoryCommandProblemResponse = problem.Details

// RepositoryCandidateProblemResponse is the OpenAPI placeholder for the 409
// union of the candidate commands (open, resolve): tools/openapi replaces
// its schema with the exact oneOf of the create refusals (confirmation
// required, stale assessment, the typed storage refusals, Repository
// conflict) and the Repository command refusals.
type RepositoryCandidateProblemResponse = problem.Details

// RepositoryCreateProblemResponse is the OpenAPI placeholder for the create
// commands' 409 union; tools/openapi replaces its schema with the exact
// oneOf of repository/conflict and the typed storage refusals.
type RepositoryCreateProblemResponse = problem.Details
type ProblemReference = problem.Reference

// SuccessResponse represents a simple success response for endpoints that only return a message.
type SuccessResponse struct {
	Message string `json:"message" example:"Operation completed successfully"`
}

// JSONOK sends a successful JSON response without an API envelope.
func JSONOK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, data)
}

// RepositoryBusyRetryAfter is the Retry-After, in seconds, of the
// repository/busy Problem.
const RepositoryBusyRetryAfter = httpx.RepositoryBusyRetryAfter

// WriteProblem is the only HTTP Problem emitter of the gin handlers; Huma
// operations answer through [httpx.Fail] with the same rules. Public fields
// come from the closed registry; the private cause is retained only for
// request logging.
//
// A cause that wraps [server/internal/storage.ErrRepositoryBusy] is answered with the
// retryable repository/busy Problem and Retry-After, whatever the handler
// mapped it to ([httpx.Normalize]).
func WriteProblem(c *gin.Context, failure problem.Failure) {
	failure = httpx.Normalize(failure)
	if failure.Type() == problem.RepositoryBusy.Type {
		c.Header("Retry-After", RepositoryBusyRetryAfter)
	}
	instance := problem.NewInstance()
	body, err := json.Marshal(failure.Body(instance))
	if err != nil {
		failure = problem.About(http.StatusInternalServerError, err)
		body, _ = json.Marshal(failure.Body(instance))
	}
	httpx.Record(c, failure, instance)
	c.Data(failure.Status(), ProblemMediaType, body)
}

// Generic status constructors deliberately accept no display string.
func BadRequest(cause error) problem.Failure   { return problem.About(http.StatusBadRequest, cause) }
func Unauthorized(cause error) problem.Failure { return problem.About(http.StatusUnauthorized, cause) }
func Forbidden(cause error) problem.Failure    { return problem.About(http.StatusForbidden, cause) }
func NotFound(cause error) problem.Failure     { return problem.About(http.StatusNotFound, cause) }
func Internal(cause error) problem.Failure {
	return problem.About(http.StatusInternalServerError, cause)
}
func StatusProblem(status int, cause error) problem.Failure {
	return problem.About(status, cause)
}

// KnownProblem selects a registered type with no extension members.
func KnownProblem(descriptor problem.Descriptor, cause error) problem.Failure {
	return problem.New(descriptor, cause)
}
