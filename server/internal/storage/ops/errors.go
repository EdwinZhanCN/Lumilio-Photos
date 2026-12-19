package ops

import (
	"errors"

	"lumilio.dev/server/internal/storage"
)

// Refusals of the storage commands that the lifecycle journal answers. The
// names are the old server's (legacy: storage/lifecycle_operation.go).
var (
	// ErrLifecycleOperationRunning is a request id whose row is still running
	// after the recovery of amendment 046 could not settle it.
	ErrLifecycleOperationRunning = errors.New("lifecycle operation is still running")
	// ErrLifecycleOperationFailed is a request id whose operation failed.
	ErrLifecycleOperationFailed = errors.New("lifecycle operation failed")
	// ErrLifecycleRecoveryRequired is a journal that recovery cannot decide:
	// every action on its target is refused until it is settled (DESIGN 8.2
	// step 4).
	ErrLifecycleRecoveryRequired = errors.New("lifecycle operation requires recovery")
	// ErrRepositoryIDMismatch is a marker that names another Repository.
	ErrRepositoryIDMismatch = errors.New("repository identity does not match")
	// ErrRepositoryMarkerInvalid is a marker that cannot be read.
	ErrRepositoryMarkerInvalid = errors.New("repository marker is invalid")
	// ErrOwnershipUnavailable is a Repository tree another process owns.
	ErrOwnershipUnavailable = errors.New("another process owns the repository tree")
	// ErrInvalidName is a Repository name the format refuses.
	ErrInvalidName = errors.New("invalid repository name")
)

// Refusals of the create and open commands (legacy: storage/repo_provisioning.go).
var (
	// ErrInvalidDirectory is a storage folder name the portable segment rule refuses.
	ErrInvalidDirectory = errors.New("invalid repository storage folder")
	// ErrDirectoryConflict is a folder whose name differs from an existing one only by case.
	ErrDirectoryConflict = errors.New("repository storage folder conflicts with an existing directory")
	// ErrStorageLocationInvalid is a registered Storage Location whose
	// `.lumilioroot` is missing or names another id (legacy:
	// ErrStorageLocationInvalid): nothing is created or assessed in it. It is
	// the store's, which refuses an add onto a path another row holds with it.
	ErrStorageLocationInvalid = storage.ErrStorageLocationInvalid
	// ErrNoTokenKey is a Service made without the generation's consent key.
	ErrNoTokenKey = errors.New("storage: no consent token key")
	// ErrNoHostOwner is a command that needs the Host Owner when there is none.
	ErrNoHostOwner = errors.New("Host Owner is unavailable") //nolint:staticcheck // the old answer's detail, spelled as the Web shows it (legacy: api/storage/candidates.go:131)
)

// HostOwnerError is a command refused at its Host Owner read, before it took
// its request key: the read failed, or a candidate command found no Host Owner
// (Err is then ErrNoHostOwner). The old handlers read the Host Owner before
// requestKey and answered these without the Idempotency-Key (legacy:
// api/storage/candidates.go:79-82, :101-104, :123-131; repositories.go:93-96,
// :240-244). The message is Err's.
type HostOwnerError struct{ Err error }

func (e *HostOwnerError) Error() string { return e.Err.Error() }
func (e *HostOwnerError) Unwrap() error { return e.Err }

// RepositoryConflict is an identity already registered at another path
// (legacy: RepositoryConflictError). Actions is the follow-ups the Web may
// offer: "relocate", "copy".
type RepositoryConflict struct {
	RepositoryID   string
	RegisteredPath string
	Actions        []string
}

func (e *RepositoryConflict) Error() string {
	return "repository " + e.RepositoryID + " is already registered at " + e.RegisteredPath
}

// ExistingFound is a create target that carries a valid, unregistered marker:
// the explicit open task is the answer (legacy: ExistingRepositoryFoundError).
type ExistingFound struct{ RepositoryID string }

func (e *ExistingFound) Error() string {
	return "existing repository " + e.RepositoryID + " found at the target"
}

// MarkerInvalid is a create target whose marker cannot be read (legacy:
// RepositoryMarkerInvalidError); it is a recovery candidate, never overwritten.
type MarkerInvalid struct{ Cause error }

func (e *MarkerInvalid) Error() string {
	return "invalid repository marker at the target: " + e.Cause.Error()
}
func (e *MarkerInvalid) Unwrap() error { return e.Cause }
