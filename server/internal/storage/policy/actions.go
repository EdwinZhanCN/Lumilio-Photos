package policy

import (
	"fmt"
	"strings"

	"lumilio.dev/server/internal/storage"
)

// Action is one command an administrator may run against a registered
// Repository (legacy: storage/repository_actions.go). The vocabulary is
// closed: the Web menu and the commands consume the same verdicts.
type Action string

// The actions of a Repository, in the stable order of the old policy.
const (
	ActionVerify    Action = "verify"
	ActionRename    Action = "rename"
	ActionDetach    Action = "detach"
	ActionReconnect Action = "reconnect"
)

// Actions is every Repository action in the stable order.
var Actions = []Action{ActionVerify, ActionRename, ActionDetach, ActionReconnect}

// Blocker names why an action is withheld; the codes are the public vocabulary.
type Blocker string

// The blockers.
const (
	BlockerPrimaryProtected       Blocker = "primary_protected"
	BlockerRepositoryOffline      Blocker = "repository_offline"
	BlockerIdentityProblem        Blocker = "identity_problem"
	BlockerRecoveryRequired       Blocker = "recovery_required"
	BlockerMaintenance            Blocker = "maintenance"
	BlockerRepositoryBusy         Blocker = "repository_busy"
	BlockerPendingOperation       Blocker = "pending_operation"
	BlockerOriginalAvailable      Blocker = "original_available"
	BlockerOriginalInaccessible   Blocker = "original_inaccessible"
	BlockerDefaultProtected       Blocker = "default_protected"
	BlockerRegisteredRepositories Blocker = "registered_repositories"
)

// Alternative names a legal entry to take instead of a withheld action.
type Alternative string

// The alternatives.
const (
	AlternativeDefaultConfiguration Alternative = "default_configuration"
	AlternativeRecoverOperation     Alternative = "recover_operation"
	AlternativeWaitForIdle          Alternative = "wait_for_idle"
	AlternativeCheckAccess          Alternative = "check_access"
)

// Facts are the catalog facts the policy reads. The policy performs no I/O.
type Facts struct {
	Role         storage.RoleState
	Reachability storage.ReachState
	Activity     storage.ActivityState
	// PendingOperation: a journaled storage command that targets the
	// Repository is running (or failed with its undo pending).
	PendingOperation bool
	// OriginalInaccessible is set by a command that read the registered path
	// and could not: the original is neither online nor positively absent.
	OriginalInaccessible bool
}

// Verdict is the policy's answer for one action.
type Verdict struct {
	Action       Action
	Blockers     []Blocker
	Alternatives []Alternative
}

// Allowed is true when nothing withholds the action.
func (v Verdict) Allowed() bool { return len(v.Blockers) == 0 }

// Policy is the verdict set of one Repository.
type Policy struct{ Verdicts []Verdict }

// Verdict returns the verdict of one action; an unknown action is withheld.
func (p Policy) Verdict(a Action) Verdict {
	for _, v := range p.Verdicts {
		if v.Action == a {
			return v
		}
	}
	return Verdict{Action: a, Blockers: []Blocker{BlockerPendingOperation}}
}

// DeriveActions is the pure role-aware action policy (legacy:
// storage/repository_actions.go DeriveRepositoryActions). A command admits an
// action only when this policy allows it on the facts re-read under its lease.
func DeriveActions(f Facts) Policy {
	primary := f.Role == storage.RolePrimary
	out := make([]Verdict, 0, len(Actions))
	for _, a := range Actions {
		v := Verdict{Action: a}
		block := func(b Blocker, alts ...Alternative) {
			v.Blockers = append(v.Blockers, b)
			v.Alternatives = append(v.Alternatives, alts...)
		}
		if primary && a != ActionVerify {
			block(BlockerPrimaryProtected, AlternativeDefaultConfiguration)
		}
		switch f.Reachability {
		case storage.ReachRecoveryRequired:
			block(BlockerRecoveryRequired, AlternativeRecoverOperation)
		case storage.ReachMaintenance:
			block(BlockerMaintenance, AlternativeWaitForIdle)
		case storage.ReachOffline:
			if a == ActionVerify || a == ActionRename {
				block(BlockerRepositoryOffline)
			}
		case storage.ReachIdentityError:
			if a == ActionVerify || a == ActionRename {
				block(BlockerIdentityProblem)
			}
		case storage.ReachActive:
			if a == ActionReconnect && !f.OriginalInaccessible {
				block(BlockerOriginalAvailable)
			}
		case storage.ReachNone:
			// No row: a policy is asked of a read Repository only.
		}
		if f.PendingOperation && a != ActionVerify {
			block(BlockerPendingOperation, AlternativeWaitForIdle)
		}
		if f.OriginalInaccessible && a == ActionReconnect {
			block(BlockerOriginalInaccessible, AlternativeCheckAccess)
		}
		// Detach and reconnect need an idle Repository unless the original is
		// positively unavailable, where stale activity cannot be finished.
		if (a == ActionDetach || a == ActionReconnect) && f.Activity != storage.ActivityIdle && !allowsStaleActivity(f.Reachability) {
			block(BlockerRepositoryBusy, AlternativeWaitForIdle)
		}
		v.Blockers, v.Alternatives = uniq(v.Blockers), uniq(v.Alternatives)
		out = append(out, v)
	}
	return Policy{Verdicts: out}
}

// allowsStaleActivity is the old repositoryReachabilityAllowsStaleActivityDetach:
// an offline or identity-error Repository's recorded activity cannot be
// finished by anything, so detach clears it.
func allowsStaleActivity(r storage.ReachState) bool {
	return r == storage.ReachOffline || r == storage.ReachIdentityError
}

func uniq[T comparable](in []T) []T {
	seen := make(map[T]bool, len(in))
	var out []T
	for _, v := range in {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// Codes are the wire forms of blockers and alternatives.
func Codes[T ~string](in []T) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		out = append(out, string(v))
	}
	return out
}

// Unavailable is the typed refusal of a command whose action the policy
// withholds on the facts read under its lease.
type Unavailable struct {
	Subject      string
	Action       Action
	Blockers     []Blocker
	Alternatives []Alternative
}

func (e *Unavailable) Error() string {
	return fmt.Sprintf("%s action %s is unavailable: %s", e.Subject, e.Action, strings.Join(Codes(e.Blockers), ", "))
}

// LocationAction is a command on a Storage Location.
type LocationAction string

// The Location actions.
const (
	LocationReconnect LocationAction = "reconnect"
	LocationDetach    LocationAction = "detach"
)

// LocationActions is every Location action in the stable order.
var LocationActions = []LocationAction{LocationReconnect, LocationDetach}

// OriginalState is what the registered path of a Location showed.
type OriginalState uint8

// The three answers of a read of a registered path.
const (
	OriginalUnknown      OriginalState = iota // not read: no blocker either way
	OriginalOnline                            // the root is present and carries the identity
	OriginalOffline                           // positively absent
	OriginalInaccessible                      // denied or unreadable
)

// LocationFacts are what the Location policy reads.
type LocationFacts struct {
	Kind             storage.LocationKind
	Status           storage.LocationStatus
	RepositoryCount  int64
	PendingOperation bool
	Original         OriginalState
}

// LocationVerdict is the verdict of one Location action.
type LocationVerdict struct {
	Action       LocationAction
	Blockers     []Blocker
	Alternatives []Alternative
}

// Allowed is true when nothing withholds the action.
func (v LocationVerdict) Allowed() bool { return len(v.Blockers) == 0 }

// LocationPolicy is the verdict set of one Location.
type LocationPolicy struct{ Verdicts []LocationVerdict }

// Verdict returns one action's verdict.
func (p LocationPolicy) Verdict(a LocationAction) LocationVerdict {
	for _, v := range p.Verdicts {
		if v.Action == a {
			return v
		}
	}
	return LocationVerdict{Action: a, Blockers: []Blocker{BlockerPendingOperation}}
}

// DeriveLocationActions is the kind-aware Location policy (legacy:
// storage/storage_location_actions.go).
func DeriveLocationActions(f LocationFacts) LocationPolicy {
	out := make([]LocationVerdict, 0, len(LocationActions))
	for _, a := range LocationActions {
		v := LocationVerdict{Action: a}
		block := func(b Blocker, alts ...Alternative) {
			v.Blockers = append(v.Blockers, b)
			v.Alternatives = append(v.Alternatives, alts...)
		}
		if f.Kind != storage.LocationKindExternal {
			block(BlockerDefaultProtected, AlternativeDefaultConfiguration)
		}
		if f.Status == storage.LocationStatusMaintenance {
			block(BlockerMaintenance, AlternativeWaitForIdle)
		}
		if f.PendingOperation {
			block(BlockerPendingOperation, AlternativeWaitForIdle)
		}
		switch a {
		case LocationReconnect:
			switch f.Original {
			case OriginalOnline:
				block(BlockerOriginalAvailable)
			case OriginalInaccessible:
				block(BlockerOriginalInaccessible, AlternativeCheckAccess)
			case OriginalUnknown, OriginalOffline:
			}
		case LocationDetach:
			if f.RepositoryCount != 0 {
				block(BlockerRegisteredRepositories)
			}
		}
		v.Blockers, v.Alternatives = uniq(v.Blockers), uniq(v.Alternatives)
		out = append(out, v)
	}
	return LocationPolicy{Verdicts: out}
}

// Is lets a caller that only knows the sentinel errors keep matching (legacy:
// RepositoryActionUnavailableError.Is): a protected Primary detach is the
// primary's refusal, a busy Repository is ErrRepositoryBusy.
func (e *Unavailable) Is(target error) bool {
	for _, b := range e.Blockers {
		switch {
		case target == storage.ErrRepositoryBusy && (b == BlockerRepositoryBusy || b == BlockerPendingOperation || b == BlockerMaintenance):
			return true
		case target == storage.ErrRepositoryOffline && b == BlockerRepositoryOffline:
			return true
		}
	}
	return false
}
