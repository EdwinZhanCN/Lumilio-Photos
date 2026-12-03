package storage

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/problem"
	"server/internal/storage"
	"server/internal/storage/hostfs"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/recovery"
)

// assessmentRefusal maps the one classifier's refusals and the consent
// gate's answers, shared by every command that is admitted by a
// create-target assessment (create, setup, candidate open and resolve).
func assessmentRefusal(err error) (problem.Failure, bool) {
	var consent *storage.StorageRiskConfirmationError
	switch {
	case errors.As(err, &consent):
		return problem.NewStorageConfirmationRequired(err, storage.RiskCodes(consent.Risks), consent.Token), true
	case errors.Is(err, storage.ErrRepositoryRiskConfirmationRequired):
		return problem.NewStorageConfirmationRequired(err, []string{}, ""), true
	case errors.Is(err, storage.ErrStorageAssessmentStale):
		return problem.New(problem.StorageAssessmentStale, err), true
	case errors.Is(err, storage.ErrStorageUnsupportedFilesystem):
		return problem.New(problem.StorageUnsupportedFilesystem, err), true
	case errors.Is(err, storage.ErrRepositoryExistingTargetNotMountPoint):
		return problem.New(problem.StorageNotMountedVolume, err), true
	case errors.Is(err, storage.ErrStoragePermissionDenied):
		return problem.New(problem.StoragePermissionDenied, err), true
	case errors.Is(err, storage.ErrStorageMaterializationRequired), errors.Is(err, hostfs.ErrUnavailableCloudPlaceholder):
		// The bounded review and the command's deep preflight name the same
		// refusal: files that must be downloaded before Lumilio uses the tree.
		return problem.New(problem.StorageMaterializationRequired, err), true
	case errors.Is(err, storage.ErrStorageObservationUnknown):
		return problem.New(problem.StorageObservationUnknown, err), true
	default:
		return problem.Failure{}, false
	}
}

// createFailure maps every provisioning and assessment error of the create
// commands to its registered Problem. Typed storage refusals and the
// consent gate come first; Repository conflicts keep their stable
// conflict_type vocabulary.
func createFailure(err error) problem.Failure {
	if failure, ok := assessmentRefusal(err); ok {
		return failure
	}
	var conflict *storage.RepositoryConflictError
	var existing *storage.ExistingRepositoryFoundError
	var invalidMarker *storage.RepositoryMarkerInvalidError
	switch {
	case errors.Is(err, storage.ErrPrimaryRepositoryExists):
		return repositoryConflict(err, "primary_exists")
	case errors.Is(err, storage.ErrPrimaryRepositoryRequired):
		return repositoryConflict(err, "primary_required")
	case errors.Is(err, storage.ErrStorageLocationOffline):
		return repositoryConflict(err, "storage_location_offline")
	case errors.Is(err, storage.ErrStorageLocationInvalid):
		return repositoryConflict(err, "storage_location_invalid")
	case errors.Is(err, storage.ErrRepositoryExistsAtPath),
		errors.Is(err, storage.ErrInvalidRepositoryName),
		errors.Is(err, storage.ErrInvalidRepositoryDirectory):
		return problem.About(http.StatusBadRequest, err)
	case errors.Is(err, storage.ErrRepositoryDirectoryConflict):
		return repositoryConflict(err, "repository_directory_conflict")
	case errors.Is(err, storage.ErrRepositoryTargetNotEmpty):
		return repositoryConflict(err, "repository_target_not_empty")
	case errors.Is(err, storage.ErrRepositoryStorageNotWritable), errors.Is(err, storage.ErrPathNotAllowed):
		return problem.About(http.StatusBadRequest, err)
	case errors.As(err, &conflict):
		return problem.NewRepositoryConflict(err, "repository_identity", conflict.RepositoryID, conflict.Actions)
	case errors.As(err, &existing):
		return problem.NewRepositoryConflict(err, "existing_repository_found", existing.RepositoryID, existing.Actions())
	case errors.As(err, &invalidMarker):
		return problem.NewRepositoryConflict(err, "repository_marker_invalid", "", invalidMarker.Actions())
	default:
		return problem.About(http.StatusBadRequest, err)
	}
}

func repositoryConflict(cause error, conflictType string) problem.Failure {
	return problem.NewRepositoryConflict(cause, conflictType, "", nil)
}

// commandFailure maps the typed refusals of the Repository commands
// (rename, detach, reconnect) to their Problems. Policy refusals carry the
// withheld action with its blockers and alternatives; barrier, ownership,
// identity, and original-online refusals are their own types. Anything else
// is left to the caller.
func commandFailure(err error) (problem.Failure, bool) {
	var unavailable *storage.RepositoryActionUnavailableError
	var locationUnavailable *storage.StorageLocationActionUnavailableError
	var collision *storage.PathKeyCollisionError
	switch {
	case errors.As(err, &collision):
		pairs := make([]problem.StorageNameCollisionPair, 0, len(collision.Examples))
		for _, pair := range collision.Examples {
			pairs = append(pairs, problem.StorageNameCollisionPair{First: pair.First, Second: pair.Second})
		}
		return problem.NewStorageNameCollision(err, collision.Count, pairs), true
	case errors.Is(err, pathsemantics.ErrUnqualified):
		return problem.New(problem.StorageVolumeUnqualified, err), true
	case errors.As(err, &unavailable):
		return problem.NewStorageActionUnavailable(err, string(unavailable.Action),
			storage.BlockerCodes(unavailable.Blockers), storage.AlternativeCodes(unavailable.Alternatives)), true
	case errors.As(err, &locationUnavailable):
		return problem.NewStorageActionUnavailable(err, string(locationUnavailable.Action),
			storage.BlockerCodes(locationUnavailable.Blockers), storage.AlternativeCodes(locationUnavailable.Alternatives)), true
	case errors.Is(err, storage.ErrLifecycleRequestConflict):
		return problem.About(http.StatusConflict, err), true
	case errors.Is(err, storage.ErrLifecycleOperationRunning), errors.Is(err, storage.ErrRepositoryBusy):
		// The storage command's own busy refusal, which the transport keeps
		// (httpx.Normalize maps every other busy cause to repository/busy).
		return problem.New(problem.StorageBusy, err), true
	case errors.Is(err, storage.ErrRepositoryOwnershipUnavailable):
		return problem.New(problem.StorageOwnershipUnavailable, err), true
	case errors.Is(err, storage.ErrRepositoryIDMismatch):
		return problem.New(problem.StorageIdentityMismatch, err), true
	case errors.Is(err, storage.ErrLifecycleRecoveryRequired):
		return problem.New(problem.StorageRecoveryRequired, err), true
	case errors.Is(err, storage.ErrRepositoryOriginalOnline), errors.Is(err, storage.ErrStorageLocationOriginalOnline):
		return problem.New(problem.StorageOriginalOnline, err), true
	case errors.Is(err, storage.ErrRepositoryOffline):
		return problem.New(problem.RepositoryUnavailable, err), true
	default:
		return problem.Failure{}, false
	}
}

// candidateFailure maps a refused candidate open or resolve: the create
// refusals, then the Repository command refusals, else a 400.
func candidateFailure(err error) problem.Failure {
	if failure, ok := assessmentRefusal(err); ok {
		return failure
	}
	if failure, ok := commandFailure(err); ok {
		return failure
	}
	return problem.About(http.StatusBadRequest, err)
}

// hostActionResolveFailure maps a refused decision to the same Problems the
// HTTP storage commands use, so the Web renders one vocabulary for both
// transports: the consent gate with its risk codes, a stale review, and the
// typed reconnect refusals.
func hostActionResolveFailure(err error) problem.Failure {
	var consent *storage.StorageRiskConfirmationError
	switch {
	case errors.As(err, &consent):
		return problem.NewStorageConfirmationRequired(err, storage.RiskCodes(consent.Risks), "")
	case errors.Is(err, storage.ErrRepositoryRiskConfirmationRequired):
		return problem.NewStorageConfirmationRequired(err, []string{}, "")
	case errors.Is(err, storage.ErrStorageAssessmentStale):
		return problem.New(problem.StorageAssessmentStale, err)
	case errors.Is(err, storage.ErrRepositoryOriginalOnline):
		return problem.New(problem.StorageOriginalOnline, err)
	case errors.Is(err, storage.ErrHostActionDecisionNeeded), errors.Is(err, storage.ErrHostActionNotPending):
		return problem.About(http.StatusConflict, err)
	}
	// The typed refusals of the reconnect and open commands (policy verdicts,
	// identity mismatch, ownership, busy, recovery) are the same Problems the
	// HTTP commands answer; the task also records them.
	if failure, ok := commandFailure(err); ok {
		return failure
	}
	// Any other failure of the resumed command is the task's recorded
	// outcome; the Web reads the task for its reason.
	return problem.New(problem.HostActionFailed, err)
}

// recoveryFailure maps a refused recovery read or decision.
func recoveryFailure(err error) problem.Failure {
	switch {
	case errors.Is(err, recovery.ErrRepositoryOffline):
		return problem.New(problem.RepositoryUnavailable, err)
	case errors.Is(err, recovery.ErrItemNotFound):
		return problem.About(http.StatusNotFound, err)
	case errors.Is(err, recovery.ErrItemNotDeletable):
		return problem.About(http.StatusConflict, err)
	default:
		return problem.About(http.StatusInternalServerError, err)
	}
}

// notFoundOr is a 404 for a missing row and otherwise the given status.
func notFoundOr(err error, status int) problem.Failure {
	if errors.Is(err, sql.ErrNoRows) {
		return problem.About(http.StatusNotFound, err)
	}
	return problem.About(status, err)
}

// hostActionFailureDescriptor projects a failed task's error code: a code
// that names a registered Problem type (the typed storage refusals the
// native path shares with the HTTP commands) is that Problem; any other
// code is the generic host-action failure.
func hostActionFailureDescriptor(code string) problem.Descriptor {
	code = strings.TrimSpace(code)
	if code == "" || strings.Contains(code, "host-action") {
		return problem.HostActionFailed
	}
	if descriptor, ok := problem.Lookup(problem.Namespace + code); ok {
		return descriptor
	}
	return problem.HostActionFailed
}
