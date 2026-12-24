// Package setup is the first-run unit: the bootstrap phase of the catalog, the
// review of the Primary Repository target and the status the Web reads before
// anyone has signed in. This package is the pure model; its store is
// setup/store, its operations setup/ops and its routes setup/http.
//
// The phase is derived from two facts of the catalog, the active administrators
// and the primary Repositories, by one function (Derive). Only a stored `ready`
// is trusted afterwards (bootstrap.go:59-61): it is what keeps an established
// instance out of owner registration when a Repository later goes away.
package setup

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
)

// Phase is the bootstrap phase (machine bootstrap-phase).
type Phase = BootstrapState

// The four phases, under the names of the column `system_state.bootstrap_phase`.
const (
	PhaseFresh        = BootstrapFresh
	PhaseCatalogReady = BootstrapCatalogReady
	PhaseAdminCreated = BootstrapAdminCreated
	PhaseReady        = BootstrapReady
)

// ErrAdminRequired is a Primary creation or adoption while no active
// administrator exists (questions E59: the write refuses; the route's `User`
// guard already needs an account, and an account needs an administrator first).
var ErrAdminRequired = errors.New("setup: no active administrator exists")

// Gates are the two facts the phase is derived from, read in one snapshot.
type Gates struct {
	// ActiveAdmins is the number of active users of role admin.
	ActiveAdmins int64
	// Primaries is the number of Repositories of role primary.
	Primaries int64
}

// Derive is the phase the gates show (legacy: bootstrap.go compute, the only
// place the gates are evaluated). It never returns `fresh`.
func Derive(g Gates) Phase {
	switch {
	case g.ActiveAdmins <= 0:
		return PhaseCatalogReady
	case g.Primaries != 1:
		return PhaseAdminCreated
	}
	return PhaseReady
}

// Effective is the phase a request sees (legacy: Phase): a stored `ready` is
// trusted, anything else is derived from the gates as they are now.
func Effective(stored Phase, g Gates) Phase {
	if stored == PhaseReady {
		return PhaseReady
	}
	return Derive(g)
}

// ErrNotInitialized is a guarded request while first-run setup is not
// complete (legacy: the `Initialized` guard's 409 `app_not_initialized`,
// setup_guards.go:45-52).
var ErrNotInitialized = errors.New("setup: first-run setup is not complete")

// Every Decide… function below steps BootstrapTable from the stored column
// (the rows of the table, amendment 506; an absent row is `fresh`) and returns
// a state only from the cell's outcomes. The gates select among them.

// Reconcile is the decision of StartupReconcile (legacy: Reconcile,
// bootstrap.go:73-93): a stored `ready` is left alone and writes nothing
// (bootstrap.go:81-83); any other stored value is replaced by the phase the
// gates derive. write says whether the store writes the column; it is decided
// here, by the old code's early return, not inferred from to == stored.
type Reconcile struct {
	To    Phase
	Write bool
}

// DecideReconcile steps (stored, StartupReconcile).
func DecideReconcile(stored Phase, g Gates) (Reconcile, error) {
	outs, refusal := BootstrapTable.Step(stored, BootstrapOnStartupReconcile)
	if refusal != nil {
		return Reconcile{}, refusal
	}
	if stored == PhaseReady {
		// The early return: the cell's one outcome, no write.
		to, err := only(stored, BootstrapOnStartupReconcile, outs)
		return Reconcile{To: to}, err
	}
	to := Derive(g)
	if !leadsTo(outs, to) {
		return Reconcile{}, fmt.Errorf("setup: %s x %s does not lead to the derived %s", stored, BootstrapOnStartupReconcile, to)
	}
	return Reconcile{To: to, Write: true}, nil
}

// DecidePrimaryCreated steps (stored, PrimaryCreated) in the transaction that
// inserts the Primary's row, before the insert (amendment 506, QUESTIONS E59,
// E60, E63). The cell's refusals are selected in their order from the gates
// read in that transaction: a Primary row registered is
// storage.ErrPrimaryRepositoryExists, no active administrator ErrAdminRequired.
// A cell that only refuses (a stored `ready`) is the 409 its reason names,
// storage.ErrPrimaryRepositoryExists (storage/setup.go:53-60). The returned
// state, `ready`, is what the transaction writes after the insert.
func DecidePrimaryCreated(stored Phase, g Gates) (Phase, error) {
	outs, refusal := BootstrapTable.Step(stored, BootstrapOnPrimaryCreated)
	if !leadsTo(outs, PhaseReady) {
		if refusal == nil {
			return "", fmt.Errorf("setup: %s x %s does not lead to %s", stored, BootstrapOnPrimaryCreated, PhaseReady)
		}
		if _, err := ParsePhase(string(stored)); err != nil || len(outs) != 0 {
			// A pair outside the table has no 409 to name.
			return "", refusal
		}
		return "", fmt.Errorf("%w: %w", storage.ErrPrimaryRepositoryExists, refusal)
	}
	var refuse error
	switch {
	case g.Primaries > 0:
		refuse = storage.ErrPrimaryRepositoryExists
	case g.ActiveAdmins <= 0:
		refuse = ErrAdminRequired
	}
	if refuse == nil {
		return PhaseReady, nil
	}
	if refusal == nil {
		return "", fmt.Errorf("setup: %s x %s has no refusal for %w", stored, BootstrapOnPrimaryCreated, refuse)
	}
	return "", fmt.Errorf("%w: %w", refuse, refusal)
}

// DecideBusinessRequest steps (stored, BusinessRequest), the `Initialized`
// guard (setup_guards.go:45-52). It writes nothing: the cell's `-> stored` is
// taken when the phase the request sees is `ready` (a stored ready, or gates
// that derive it, E64), else its refusal, ErrNotInitialized.
func DecideBusinessRequest(stored Phase, g Gates) error {
	outs, refusal := BootstrapTable.Step(stored, BootstrapOnBusinessRequest)
	if Effective(stored, g) == PhaseReady {
		if !leadsTo(outs, stored) {
			if refusal != nil {
				return refusal
			}
			return fmt.Errorf("setup: %s x %s does not lead to %s", stored, BootstrapOnBusinessRequest, stored)
		}
		return nil
	}
	if refusal == nil {
		return fmt.Errorf("setup: %s x %s has no refusal for %w", stored, BootstrapOnBusinessRequest, ErrNotInitialized)
	}
	return fmt.Errorf("%w: %w", ErrNotInitialized, refusal)
}

func leadsTo(outs []table.Outcome[Phase], to Phase) bool {
	for _, o := range outs {
		if o.Kind == table.To && o.State == to {
			return true
		}
	}
	return false
}

// only is the one `-> state` outcome of a cell.
func only(s Phase, e BootstrapEvent, outs []table.Outcome[Phase]) (Phase, error) {
	if len(outs) != 1 || outs[0].Kind != table.To {
		return "", fmt.Errorf("setup: %s x %s has no single outcome: %v", s, e, outs)
	}
	return outs[0].State, nil
}

// Status is the public, phase-only status of first-run setup (legacy:
// SetupStatus). It carries no host path, marker reading or review token.
type Status struct {
	Initialized                  bool
	AdminInitialized             bool
	PrimaryRepositoryInitialized bool
	RuntimeState                 string
	RuntimeReason                string
	NextRegistrationRole         string
	// RegistrationOpen says whether a registration would be admitted.
	RegistrationOpen bool
}

// RuntimeInitializing is the runtime state of a status whose setup is not
// complete (legacy: SetupRuntimeStateInitializing).
const RuntimeInitializing = "initializing"

// The roles the next registration receives.
const (
	RoleAdmin = "admin"
	RoleUser  = "user"
)

// StatusOf is the status of a phase. runtime is the storage runtime status and
// is read only once the instance is initialized, as the old Status did; its
// zero value keeps `initializing`.
func StatusOf(p Phase, runtime storage.RuntimeStatusValue, registrationOpen bool) Status {
	s := Status{RuntimeState: RuntimeInitializing, NextRegistrationRole: RoleAdmin, RegistrationOpen: registrationOpen}
	s.AdminInitialized = p == PhaseAdminCreated || p == PhaseReady
	s.PrimaryRepositoryInitialized = p == PhaseReady
	s.Initialized = p == PhaseReady
	if s.Initialized {
		s.RuntimeState, s.RuntimeReason = string(runtime.State), runtime.Reason
	}
	if s.AdminInitialized {
		s.NextRegistrationRole = RoleUser
	}
	return s
}

// ParsePhase reads the column; a value outside the four is an error.
func ParsePhase(v string) (Phase, error) {
	switch p := Phase(v); p {
	case PhaseFresh, PhaseCatalogReady, PhaseAdminCreated, PhaseReady:
		return p, nil
	}
	return "", fmt.Errorf("setup: unknown bootstrap phase %q", v)
}
