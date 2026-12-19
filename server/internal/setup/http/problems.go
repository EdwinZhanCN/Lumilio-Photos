package http

import (
	"errors"

	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/setup/ops"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
)

// assessmentRefusal maps the classifier's refusals and the consent gate's
// answers, shared by every command that is admitted by an assessment (legacy:
// api/storage/problems.go assessmentRefusal).
func assessmentRefusal(err error) (problem.Refusal, bool) {
	var ref *policy.Refusal
	if !errors.As(err, &ref) {
		return problem.Refusal{}, false
	}
	r := problem.Refuse(ref.Problem, err)
	if ref.Problem == problem.StorageConfirmationRequired {
		r.Risks, r.AssessmentToken = riskCodes(ref.Risks), problem.Str(ref.Token)
	}
	return r, true
}

func repositoryConflict(cause error, conflictType, repository string, actions []string) problem.Refusal {
	r := problem.Refuse(problem.RepositoryConflict, cause)
	r.ConflictType, r.RepositoryID, r.Actions = problem.Str(conflictType), repository, actions
	return r
}

// normalized is the transport's last word on a refusal: a cause that wraps
// ErrRepositoryBusy is the retryable repository/busy whatever the handler
// mapped it to, except the storage commands' own storage/busy (legacy:
// httpx.Normalize).
func normalized(r problem.Refusal) problem.Refusal {
	if r.Cause != nil && r.Code != problem.StorageBusy && errors.Is(r.Cause, storage.ErrRepositoryBusy) {
		return problem.Refuse(problem.RepositoryBusy, r.Cause)
	}
	return r
}

// createFailure maps every provisioning and assessment error of the create
// commands to its registered Problem (legacy: createFailure).
func createFailure(err error) problem.Refusal {
	if r, ok := assessmentRefusal(err); ok {
		return r
	}
	var (
		conflict *storageops.RepositoryConflict
		existing *storageops.ExistingFound
		invalid  *storageops.MarkerInvalid
	)
	switch {
	case errors.Is(err, storage.ErrPrimaryRepositoryExists):
		return repositoryConflict(err, "primary_exists", "", nil)
	case errors.Is(err, storage.ErrPrimaryRepositoryRequired):
		return repositoryConflict(err, "primary_required", "", nil)
	case errors.Is(err, storage.ErrRepositoryExistsAtPath), errors.Is(err, storageops.ErrInvalidName), errors.Is(err, storageops.ErrInvalidDirectory):
		return problem.Refuse(problem.AboutBadRequest, err)
	case errors.Is(err, storageops.ErrStorageLocationInvalid):
		return repositoryConflict(err, "storage_location_invalid", "", nil)
	case errors.Is(err, storageops.ErrDirectoryConflict):
		return repositoryConflict(err, "repository_directory_conflict", "", nil)
	case errors.Is(err, repofs.ErrNotEmpty):
		return repositoryConflict(err, "repository_target_not_empty", "", nil)
	case errors.As(err, &conflict):
		return repositoryConflict(err, "repository_identity", conflict.RepositoryID, conflict.Actions)
	case errors.As(err, &existing):
		return repositoryConflict(err, "existing_repository_found", existing.RepositoryID, []string{"open"})
	case errors.As(err, &invalid):
		return repositoryConflict(err, "repository_marker_invalid", "", []string{"diagnose"})
	}
	// Everything else is a 400: a busy cause is made repository/busy by
	// normalized, and a reused Idempotency-Key, a running or unsettled
	// operation stay 400 as the old create commands answered them (legacy:
	// createFailure has no commandFailure branch).
	return normalized(problem.Refuse(problem.AboutBadRequest, err))
}

// adoptFailure maps a refused adoption: a target that is not adoptable is a
// stale review, then the adoption's own refusals, then the create refusals
// (legacy: adoptFailure).
func adoptFailure(err error) problem.Refusal {
	switch {
	case errors.Is(err, ops.ErrNotAdoptable), errors.Is(err, ops.ErrAssessmentStale):
		return problem.Refuse(problem.StorageAssessmentStale, err)
	case errors.Is(err, ops.ErrLayoutObstructed):
		return problem.Refuse(problem.StorageLayoutObstructed, err)
	case errors.Is(err, storageops.ErrOwnershipUnavailable):
		return problem.Refuse(problem.StorageOwnershipUnavailable, err)
	case errors.Is(err, storageops.ErrLifecycleRecoveryRequired):
		return problem.Refuse(problem.StorageRecoveryRequired, err)
	case errors.Is(err, storage.ErrPrimaryRepositoryExists), errors.Is(err, setup.ErrAdminRequired):
		return problem.Refuse(problem.AboutConflict, err)
	}
	return createFailure(err)
}
