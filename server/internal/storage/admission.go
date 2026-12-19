package storage

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/proof"
)

// Reason is a closed admission reason code (GET /api/v1/storage/targets and
// the I/O rechecks). Display summaries may pick one dominant reason;
// admission keeps every simultaneous condition.
type Reason string

// The reason codes.
const (
	ReasonOffline          Reason = "offline"
	ReasonIdentityError    Reason = "identity_error"
	ReasonReadOnly         Reason = "read_only"
	ReasonLowSpace         Reason = "low_space"
	ReasonPaused           Reason = "paused"
	ReasonBusy             Reason = "busy"
	ReasonRecoveryRequired Reason = "recovery_required"
)

// Decision is the per-operation eligibility projection. No reasons means the
// operation is unrestricted.
type Decision struct {
	Allowed bool
	Reasons []Reason
}

// WriteFacts are the live I/O observations of one write. A foreground list
// leaves them zero, so unknown writability and space never become invented
// refusals (the `facts-unknown` column of repository-admission).
type WriteFacts struct {
	Known      bool // Writable is observed
	Writable   bool
	SpaceKnown bool // LowSpace is observed
	LowSpace   bool
}

// WriteFactsFromCapacity maps a capacity inspection into admission facts. The
// zero decision (a lookup that failed) invents no read-only refusal, and a
// read-only volume is not low space even when its size is known.
func WriteFactsFromCapacity(d CapacityDecision) WriteFacts {
	if !d.Inspected {
		return WriteFacts{}
	}
	return WriteFacts{
		Known: true, Writable: d.Writable,
		SpaceKnown: d.CapacityKnown, LowSpace: d.CapacityKnown && d.Writable && !d.Allowed,
	}
}

// OpenOriginal admits opening an original from the catalog's reachability.
// Location status, capacity and a manual write pause do not take part.
func OpenOriginal(r Repository) Decision { return fromReasons(openOriginalReasons(r.Reachability)) }

// Upload admits an upload or a cloud materialization: reachability, a pause
// while the Repository is active, and the live write facts. Verification
// activity does not refuse a write.
func Upload(r Repository, f WriteFacts) Decision {
	reasons := openOriginalReasons(r.Reachability)
	if r.Reachability == ReachActive {
		switch r.Activity {
		case ActivityPausedManual:
			reasons = append(reasons, ReasonPaused)
		case ActivityPausedLowSpace:
			reasons = append(reasons, ReasonLowSpace)
		case ActivityPausedMaintenance:
			reasons = append(reasons, ReasonBusy)
		case ActivityIdle, ActivityScanning, ActivityImporting, ActivityProcessing:
			// A held activity does not refuse a write.
		}
	}
	if f.Known && !f.Writable {
		reasons = appendReason(reasons, ReasonReadOnly)
	}
	if f.SpaceKnown && f.LowSpace {
		reasons = appendReason(reasons, ReasonLowSpace)
	}
	return fromReasons(reasons)
}

func openOriginalReasons(r ReachState) []Reason {
	switch r {
	case ReachActive:
		return nil
	case ReachOffline:
		return []Reason{ReasonOffline}
	case ReachIdentityError:
		return []Reason{ReasonIdentityError}
	case ReachRecoveryRequired:
		return []Reason{ReasonRecoveryRequired}
	case ReachMaintenance:
		return []Reason{ReasonBusy}
	case ReachNone:
		// No row: (none) x handle-open is refused; read as offline below.
	}
	return []Reason{ReasonOffline} // any unknown value reads as offline
}

func fromReasons(reasons []Reason) Decision {
	if len(reasons) == 0 {
		return Decision{Allowed: true}
	}
	return Decision{Reasons: reasons}
}

func appendReason(reasons []Reason, r Reason) []Reason {
	for _, have := range reasons {
		if have == r {
			return reasons
		}
	}
	return append(reasons, r)
}

// admissionOrder is the order CheckUpload's switch reports the first reason in.
var admissionOrder = []struct {
	reason Reason
	state  AdmissionState
	err    error
}{
	{ReasonOffline, AdmissionOffline, ErrRepositoryOffline},
	{ReasonIdentityError, AdmissionIdentityError, ErrRepositoryIdentityError},
	{ReasonRecoveryRequired, AdmissionRecoveryRequired, ErrRepositoryRecoveryRequired},
	{ReasonBusy, AdmissionBusy, ErrRepositoryBusy},
	{ReasonPaused, AdmissionPaused, ErrRepositoryUploadPaused},
	{ReasonLowSpace, AdmissionLowSpace, ErrRepositoryUploadLowSpace},
	{ReasonReadOnly, AdmissionReadOnly, ErrRepositoryReadOnly},
}

// AdmissionOf is the state of repository-admission a decision is: the first
// reason in the order of the old CheckUpload, `allowed` for none.
func AdmissionOf(d Decision) AdmissionState {
	if d.Allowed || len(d.Reasons) == 0 {
		return AdmissionAllowed
	}
	for _, o := range admissionOrder {
		for _, r := range d.Reasons {
			if r == o.reason {
				return o.state
			}
		}
	}
	return AdmissionOffline
}

// Refusal is the error a refused decision is, naming the Repository; nil when
// the decision allows. errors.Is reaches the sentinel of the dominant reason.
func (d Decision) Refusal(name string) error {
	if d.Allowed || len(d.Reasons) == 0 {
		return nil
	}
	state := AdmissionOf(d)
	for _, o := range admissionOrder {
		if o.state == state {
			return fmt.Errorf("%w: %s", o.err, name)
		}
	}
	return fmt.Errorf("%w: %s", ErrRepositoryOffline, name)
}

// Admit is the one decision that makes a proof.Admission (INV-11): the
// Repository's upload admission under the live facts, in a generation. Its
// one caller is storage/ops.Admit, which reads the row and the facts itself
// (DESIGN 11, amendment 303); a refused decision makes no proof.
func Admit(r Repository, f WriteFacts, generation uint64) (proof.Admission, error) {
	if r.ID.IsZero() {
		var none proof.Admission
		return none, fmt.Errorf("%w: no repository", ErrRepositoryNotFound)
	}
	if err := Upload(r, f).Refusal(r.Name); err != nil {
		var none proof.Admission
		return none, err
	}
	return proof.MintAdmission(r.ID, generation), nil
}
