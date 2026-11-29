package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"server/internal/api/problem"
	"server/internal/storage"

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
// openapinormalize replaces its schema with the exact oneOf of the typed
// action refusal, busy, ownership, identity, original-online, volume
// qualification, and name-collision Problems.
type RepositoryCommandProblemResponse = problem.Details

// RepositoryCandidateProblemResponse is the OpenAPI placeholder for the 409
// union of the candidate commands (open, resolve): openapinormalize replaces
// its schema with the exact oneOf of the create refusals (confirmation
// required, stale assessment, the typed storage refusals, Repository
// conflict) and the Repository command refusals.
type RepositoryCandidateProblemResponse = problem.Details

// RepositoryCreateProblemResponse is the OpenAPI placeholder for the create
// commands' 409 union; openapinormalize replaces its schema with the exact
// oneOf of repository/conflict and the typed storage refusals.
type RepositoryCreateProblemResponse = problem.Details
type ProblemReference = problem.Reference

const (
	problemInstanceContextKey = "lumilio.problem.instance"
	problemTypeContextKey     = "lumilio.problem.type"
	problemCauseContextKey    = "lumilio.problem.cause"
)

// SuccessResponse represents a simple success response for endpoints that only return a message.
type SuccessResponse struct {
	Message string `json:"message" example:"Operation completed successfully"`
}

// JSONOK sends a successful JSON response without an API envelope.
func JSONOK(c *gin.Context, data any) {
	c.JSON(http.StatusOK, data)
}

// RepositoryBusyRetryAfter is the Retry-After, in seconds, of the
// repository/busy Problem: a maintenance barrier lasts one storage command.
const RepositoryBusyRetryAfter = "5"

// WriteProblem is the only HTTP Problem emitter. Public fields come from the
// closed registry; the private cause is retained only for request logging.
//
// A cause that wraps [storage.ErrRepositoryBusy] is answered with the
// retryable repository/busy Problem and Retry-After, whatever the handler
// mapped it to: a Repository under a maintenance barrier refuses the handle
// at once, and that refusal is never missing, offline, or internal. The
// storage commands' own storage/busy refusal is kept.
func WriteProblem(c *gin.Context, failure problem.Failure) {
	if cause := failure.Cause(); cause != nil && errors.Is(cause, storage.ErrRepositoryBusy) &&
		failure.Type() != problem.StorageBusy.Type {
		failure = problem.New(problem.RepositoryBusy, cause)
	}
	if failure.Type() == problem.RepositoryBusy.Type {
		c.Header("Retry-After", RepositoryBusyRetryAfter)
	}
	instance := problem.NewInstance()
	body, err := json.Marshal(failure.Body(instance))
	if err != nil {
		failure = problem.About(http.StatusInternalServerError, err)
		body, _ = json.Marshal(failure.Body(instance))
	}
	c.Set(problemInstanceContextKey, instance)
	c.Set(problemTypeContextKey, failure.Type())
	if cause := failure.Cause(); cause != nil {
		c.Set(problemCauseContextKey, cause)
	}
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
