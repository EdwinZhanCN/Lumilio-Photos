package storage

import "errors"

// Refusals of this unit's decisions and stores. The edge maps each to its
// Problem (DESIGN 9.4); the names are the old server's.
var (
	// ErrRepositoryNotFound is no row for a Repository.
	ErrRepositoryNotFound = errors.New("repository not found")
	// ErrRepositoryBusy is a write whose precondition (reachability, activity)
	// no longer holds: the old statements matched no row.
	ErrRepositoryBusy = errors.New("repository is busy")
	// ErrRepositoryOffline is an admission refused for reachability offline.
	ErrRepositoryOffline = errors.New("repository is offline")
	// ErrRepositoryIdentityError is an admission refused for identity_error.
	ErrRepositoryIdentityError = errors.New("repository identity is invalid")
	// ErrRepositoryRecoveryRequired is an admission refused for recovery_required.
	ErrRepositoryRecoveryRequired = errors.New("repository recovery is required")
	// ErrRepositoryUploadPaused is an admission refused for a manual pause.
	ErrRepositoryUploadPaused = errors.New("repository upload is paused")
	// ErrRepositoryUploadLowSpace is an admission refused for the space policy.
	ErrRepositoryUploadLowSpace = errors.New("repository upload is blocked by low space policy")
	// ErrRepositoryReadOnly is an admission refused for a directory known not writable.
	ErrRepositoryReadOnly = errors.New("repository storage is read-only")
	// ErrInsufficientSpace is a write that would cross the capacity reserve.
	ErrInsufficientSpace = errors.New("repository storage has insufficient free space")
	// ErrRepositoryExistsAtPath is a second Repository row at one path.
	ErrRepositoryExistsAtPath = errors.New("a repository is already registered at this path")
	// ErrPrimaryRepositoryExists is a second primary Repository.
	ErrPrimaryRepositoryExists = errors.New("the primary repository already exists")
	// ErrPrimaryRepositoryRequired is a regular Repository before the primary exists.
	ErrPrimaryRepositoryRequired = errors.New("the primary repository must be created first")
	// ErrPathNotAllowed is an existing Repository opened as the primary.
	ErrPathNotAllowed = errors.New("an existing repository cannot become the primary repository")
	// ErrVolumeUnqualified is a Repository whose volume rules were not measured.
	ErrVolumeUnqualified = errors.New("the volume's name rules are not qualified")

	// ErrStorageLocationNotFound is no row for a Storage Location.
	ErrStorageLocationNotFound = errors.New("storage location not found")
	// ErrStorageLocationNotRemovable is a delete or reconnect of the default Location.
	ErrStorageLocationNotRemovable = errors.New("the default storage location is not removable")
	// ErrStorageLocationInUse is a delete of a Location that still has a Repository.
	ErrStorageLocationInUse = errors.New("the storage location still has repositories")
	// ErrStorageLocationExists is a second Location at one path or a second default.
	ErrStorageLocationExists = errors.New("a storage location is already registered")
	// ErrStorageLocationOverlap is a Location whose path is, holds or is held
	// by another registered Location's (legacy ErrStorageLocationOverlap).
	ErrStorageLocationOverlap = errors.New("storage locations overlap")
	// ErrStorageLocationInvalid is a path that cannot be a Storage Location
	// (legacy ErrStorageLocationInvalid), among them a path whose row is
	// another identity than its root marker's.
	ErrStorageLocationInvalid = errors.New("storage location is invalid")

	// ErrLifecycleRequestConflict is a request id reused with another kind or payload.
	ErrLifecycleRequestConflict = errors.New("lifecycle request id was reused with a different request")
	// ErrLifecycleOperationNotFound is no journal row.
	ErrLifecycleOperationNotFound = errors.New("lifecycle operation not found")
	// ErrLifecycleOperationSettled is a write to a row that is no longer running.
	ErrLifecycleOperationSettled = errors.New("lifecycle operation is not running")

	// ErrHostActionNotFound is no host action row.
	ErrHostActionNotFound = errors.New("host action not found")
	// ErrHostActionConflict is a request id reused with a different request.
	ErrHostActionConflict = errors.New("host action request ID was reused with a different request")
	// ErrHostActionNotPending is an event the row's state does not take.
	ErrHostActionNotPending = errors.New("host action is not pending")
	// ErrHostActionNonceInvalid is a wrong nonce.
	ErrHostActionNonceInvalid = errors.New("host action nonce is invalid")
	// ErrHostActionDecisionNeeded is a resolution of a task that is not at a decision.
	ErrHostActionDecisionNeeded = errors.New("host action requires a recovery decision")
	// ErrHostActionNotOwned is a task another administrator created, or one
	// whose creator is gone (legacy errHostActionNotOwned).
	ErrHostActionNotOwned = errors.New("native host action is owned by another administrator")
	// ErrHostActionInvalid is a malformed create request.
	ErrHostActionInvalid = errors.New("host action request is invalid")

	// ErrAuditInvalid is an audit event outside the closed sets of its columns.
	ErrAuditInvalid = errors.New("lifecycle audit event is invalid")
)

// ErrHostActionResolution is a resolution the stopped task's conflict does not
// allow, or one that is unknown.
var ErrHostActionResolution = errors.New("host action resolution is not allowed for this conflict")

// LocationConflictError is a Storage Location identity already registered at
// another path (legacy StorageLocationConflictError). Actions is the follow-up
// the Web may offer: `relocate`, none when the registered root still carries
// the identity (both are online).
type LocationConflictError struct {
	LocationID     string
	RegisteredPath string
	RequestedPath  string
	Actions        []string
}

func (e *LocationConflictError) Error() string {
	return "storage location " + e.LocationID + " is already registered at " + e.RegisteredPath
}
