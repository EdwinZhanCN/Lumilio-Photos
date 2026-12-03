package admission

import (
	"errors"
	"fmt"

	"server/internal/storage"
	"server/internal/storage/storagestate"
)

var (
	// ErrRepositoryIdentityError reports that the repository marker identity is invalid.
	ErrRepositoryIdentityError = errors.New("repository identity is invalid")
	// ErrRepositoryRecoveryRequired reports that the repository needs explicit recovery.
	ErrRepositoryRecoveryRequired = errors.New("repository recovery is required")
	// ErrRepositoryUploadPaused reports that manual pause blocks upload and import.
	ErrRepositoryUploadPaused = errors.New("repository upload is paused")
	// ErrRepositoryUploadLowSpace reports that low-space policy blocks upload at the catalog boundary.
	ErrRepositoryUploadLowSpace = errors.New("repository upload is blocked by low space policy")
)

// Closed admission reason codes for GET /api/v1/storage/targets and I/O
// rechecks. Display summaries may pick one dominant reason; admission retains
// every simultaneous condition.
const (
	Offline          = "offline"
	IdentityError    = "identity_error"
	ReadOnly         = "read_only"
	LowSpace         = "low_space"
	Paused           = "paused"
	Busy             = "busy"
	RecoveryRequired = "recovery_required"
)

// Decision is the per-operation eligibility projection. An empty
// Reasons slice means the operation is unrestricted.
type Decision struct {
	Allowed bool
	Reasons []string
}

// WriteFacts are optional live I/O observations. Foreground list/status reads
// leave them zero so unknown writability and space never become invented
// refusals. Upload/cloud materialization rechecks them at the I/O boundary.
type WriteFacts struct {
	Known      bool
	Writable   bool
	SpaceKnown bool
	LowSpace   bool
}

// OpenOriginal admits opening an original from catalog reachability.
// Location status, capacity, and manual write pause do not participate.
func OpenOriginal(repository storage.Repository) Decision {
	return fromReasons(openOriginalReasons(repository))
}

// Upload admits upload and cloud materialization. Verification
// activity does not refuse writes. Manual pause and space policy do.
func Upload(repository storage.Repository, facts WriteFacts) Decision {
	reasons := openOriginalReasons(repository)
	if repository.Reachability == storagestate.RepositoryReachabilityActive &&
		repository.Activity == storagestate.RepositoryActivityPaused {
		switch repository.PauseReason {
		case "manual":
			reasons = append(reasons, Paused)
		case "low_space":
			reasons = append(reasons, LowSpace)
		case "maintenance":
			reasons = append(reasons, Busy)
		default:
			reasons = append(reasons, Paused)
		}
	}
	if facts.Known && !facts.Writable {
		reasons = appendReason(reasons, ReadOnly)
	}
	if facts.SpaceKnown && facts.LowSpace {
		reasons = appendReason(reasons, LowSpace)
	}
	return fromReasons(reasons)
}

func openOriginalReasons(repository storage.Repository) []string {
	switch repository.Reachability {
	case storagestate.RepositoryReachabilityActive:
		return nil
	case storagestate.RepositoryReachabilityOffline:
		return []string{Offline}
	case storagestate.RepositoryReachabilityIdentityError:
		return []string{IdentityError}
	case storagestate.RepositoryReachabilityRecoveryRequired:
		return []string{RecoveryRequired}
	case storagestate.RepositoryReachabilityMaintenance:
		return []string{Busy}
	default:
		return []string{Offline}
	}
}

func fromReasons(reasons []string) Decision {
	if len(reasons) == 0 {
		return Decision{Allowed: true}
	}
	return Decision{Allowed: false, Reasons: reasons}
}

func appendReason(reasons []string, reason string) []string {
	for _, existing := range reasons {
		if existing == reason {
			return reasons
		}
	}
	return append(reasons, reason)
}

// WriteFactsFromCapacity maps a live capacity inspection into upload admission
// facts. Callers must not treat unknown capacity as low space. A zero decision
// (lookup/parse failure) must not invent a read-only refusal. Read-only is not
// low space even when the volume size is known.
func WriteFactsFromCapacity(decision storage.CapacityDecision) WriteFacts {
	if decision.RepositoryID == "" && decision.RepositoryPath == "" {
		return WriteFacts{}
	}
	return WriteFacts{
		Known:      true,
		Writable:   decision.Writable,
		SpaceKnown: decision.CapacityKnown,
		LowSpace:   decision.CapacityKnown && decision.Writable && !decision.Allowed,
	}
}

// CheckUpload evaluates upload/cloud materialization admission and
// returns a stable sentinel error for HTTP and service boundaries.
func CheckUpload(repository storage.Repository, facts WriteFacts) error {
	decision := Upload(repository, facts)
	if decision.Allowed {
		return nil
	}
	name := repository.Name
	for _, reason := range decision.Reasons {
		switch reason {
		case Offline:
			return fmt.Errorf("%w: %s", storage.ErrRepositoryOffline, name)
		case IdentityError:
			return fmt.Errorf("%w: %s", ErrRepositoryIdentityError, name)
		case RecoveryRequired:
			return fmt.Errorf("%w: %s", ErrRepositoryRecoveryRequired, name)
		case Busy:
			return fmt.Errorf("%w: %s", storage.ErrRepositoryBusy, name)
		case Paused:
			return fmt.Errorf("%w: %s", ErrRepositoryUploadPaused, name)
		case LowSpace:
			return fmt.Errorf("%w: %s", ErrRepositoryUploadLowSpace, name)
		case ReadOnly:
			return fmt.Errorf("%w: %s", storage.ErrRepositoryReadOnly, name)
		}
	}
	return fmt.Errorf("%w: %s", storage.ErrRepositoryOffline, name)
}
