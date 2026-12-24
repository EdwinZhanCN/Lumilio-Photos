package setup

import (
	"errors"
	"testing"
	"testing/quick"

	"lumilio.dev/server/internal/kernel/table"

	"lumilio.dev/server/internal/storage"
)

func TestDeriveCells(t *testing.T) {
	cases := []struct {
		g    Gates
		want Phase
	}{
		{Gates{0, 0}, PhaseCatalogReady},
		{Gates{0, 1}, PhaseCatalogReady},
		{Gates{0, 2}, PhaseCatalogReady},
		{Gates{1, 0}, PhaseAdminCreated},
		{Gates{1, 1}, PhaseReady},
		{Gates{3, 1}, PhaseReady},
		{Gates{1, 2}, PhaseAdminCreated},
	}
	for _, c := range cases {
		if got := Derive(c.g); got != c.want {
			t.Errorf("Derive(%+v) = %s, want %s", c.g, got, c.want)
		}
	}
}

// Derive agrees with the table's derived cells: after AdminRegistered the
// phase is admin_created or, with the primary present, ready.
func TestDeriveIsAnOutcomeOfTheTable(t *testing.T) {
	check := func(admins, primaries int8) bool {
		g := Gates{int64(admins), int64(primaries)}
		got := Derive(g)
		if got == PhaseFresh {
			return false
		}
		// From any stored non-ready phase the start-up reconcile may write
		// exactly the derived phase.
		for _, from := range []Phase{PhaseFresh, PhaseCatalogReady, PhaseAdminCreated} {
			if err := storage.Take(BootstrapTable, from, BootstrapOnStartupReconcile, got); err != nil {
				return false
			}
		}
		return true
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}

var allPhases = []Phase{PhaseFresh, PhaseCatalogReady, PhaseAdminCreated, PhaseReady}

var someGates = []Gates{{0, 0}, {0, 1}, {0, 2}, {1, 0}, {1, 1}, {1, 2}, {3, 1}}

func refusedByTable(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// StartupReconcile, every row: a stored ready is left alone and writes
// nothing (bootstrap.go:81-83); any other row writes the derived phase.
func TestDecideReconcileEveryRow(t *testing.T) {
	for _, s := range allPhases {
		for _, g := range someGates {
			got, err := DecideReconcile(s, g)
			if err != nil {
				t.Fatalf("DecideReconcile(%s, %+v): %v", s, g, err)
			}
			want := Reconcile{To: Derive(g), Write: true}
			if s == PhaseReady {
				want = Reconcile{To: PhaseReady}
			}
			if got != want {
				t.Errorf("DecideReconcile(%s, %+v) = %+v, want %+v", s, g, got, want)
			}
		}
	}
}

// A stored ready is sticky: nothing the gates show moves it (bootstrap.go:59-61).
func TestReadyIsSticky(t *testing.T) {
	check := func(admins, primaries int8) bool {
		g := Gates{int64(admins), int64(primaries)}
		r, err := DecideReconcile(PhaseReady, g)
		return err == nil && Effective(PhaseReady, g) == PhaseReady && r == Reconcile{To: PhaseReady}
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}

func TestEffectiveAndReconcileOfAStoredNonReady(t *testing.T) {
	check := func(admins, primaries int8, stored uint8) bool {
		g := Gates{int64(admins), int64(primaries)}
		s := allPhases[int(stored)%3]
		r, err := DecideReconcile(s, g)
		return err == nil && Effective(s, g) == Derive(g) && r == Reconcile{To: Derive(g), Write: true}
	}
	if err := quick.Check(check, nil); err != nil {
		t.Fatal(err)
	}
}

// PrimaryCreated, every row and every gate: the cell leads to ready, or its
// refusals in order, ErrPrimaryRepositoryExists then ErrAdminRequired
// (amendment 506); a stored ready only refuses, with the 409.
func TestDecidePrimaryCreatedEveryRow(t *testing.T) {
	for _, s := range allPhases {
		for _, g := range someGates {
			var want error
			switch {
			case s == PhaseReady || g.Primaries > 0:
				want = storage.ErrPrimaryRepositoryExists
			case g.ActiveAdmins <= 0:
				want = ErrAdminRequired
			}
			got, err := DecidePrimaryCreated(s, g)
			if want == nil {
				if err != nil || got != PhaseReady {
					t.Errorf("DecidePrimaryCreated(%s, %+v) = %s, %v, want ready", s, g, got, err)
				}
				continue
			}
			if !errors.Is(err, want) || !refusedByTable(err) || got != "" {
				t.Errorf("DecidePrimaryCreated(%s, %+v) = %q, %v, want %v from the cell", s, g, got, err, want)
			}
			if errors.Is(want, storage.ErrPrimaryRepositoryExists) && errors.Is(err, ErrAdminRequired) {
				t.Errorf("DecidePrimaryCreated(%s, %+v): both refusals %v", s, g, err)
			}
		}
	}
}

// BusinessRequest, every row and gate: the guard passes exactly when the
// phase a request sees is ready; otherwise the cell's refusal.
func TestDecideBusinessRequestEveryRow(t *testing.T) {
	for _, s := range allPhases {
		for _, g := range someGates {
			err := DecideBusinessRequest(s, g)
			pass := s == PhaseReady || (g.ActiveAdmins > 0 && g.Primaries == 1)
			if pass && err != nil {
				t.Errorf("DecideBusinessRequest(%s, %+v) = %v, want pass", s, g, err)
			}
			if !pass && (!errors.Is(err, ErrNotInitialized) || !refusedByTable(err)) {
				t.Errorf("DecideBusinessRequest(%s, %+v) = %v, want ErrNotInitialized from the cell", s, g, err)
			}
		}
	}
}

// A phase outside the table is refused by every decision.
func TestDecideUnknownPhase(t *testing.T) {
	g := Gates{1, 1}
	if _, err := DecideReconcile("done", g); !refusedByTable(err) {
		t.Errorf("reconcile: %v", err)
	}
	if _, err := DecidePrimaryCreated("done", g); !refusedByTable(err) || errors.Is(err, storage.ErrPrimaryRepositoryExists) {
		t.Errorf("primary created: %v", err)
	}
	if err := DecideBusinessRequest("done", g); !refusedByTable(err) {
		t.Errorf("business request: %v", err)
	}
}

func TestStatusOf(t *testing.T) {
	active := storage.RuntimeStatusValue{State: storage.RuntimeActive}
	degraded := storage.RuntimeStatusValue{State: storage.RuntimeDegraded, Reason: storage.RuntimeReasonRecoveryRequired}
	cases := []struct {
		p    Phase
		rt   storage.RuntimeStatusValue
		want Status
	}{
		{PhaseCatalogReady, active, Status{RuntimeState: "initializing", NextRegistrationRole: "admin"}},
		{PhaseFresh, active, Status{RuntimeState: "initializing", NextRegistrationRole: "admin"}},
		{PhaseAdminCreated, active, Status{AdminInitialized: true, RuntimeState: "initializing", NextRegistrationRole: "user"}},
		{PhaseReady, active, Status{Initialized: true, AdminInitialized: true, PrimaryRepositoryInitialized: true, RuntimeState: "active", NextRegistrationRole: "user"}},
		{PhaseReady, degraded, Status{Initialized: true, AdminInitialized: true, PrimaryRepositoryInitialized: true, RuntimeState: "degraded", RuntimeReason: "storage_recovery_required", NextRegistrationRole: "user"}},
	}
	for _, c := range cases {
		for _, open := range []bool{false, true} {
			c.want.RegistrationOpen = open
			if got := StatusOf(c.p, c.rt, open); got != c.want {
				t.Errorf("StatusOf(%s) = %+v, want %+v", c.p, got, c.want)
			}
		}
	}
}

func TestParsePhase(t *testing.T) {
	for _, p := range []Phase{PhaseFresh, PhaseCatalogReady, PhaseAdminCreated, PhaseReady} {
		got, err := ParsePhase(string(p))
		if err != nil || got != p {
			t.Errorf("ParsePhase(%q) = %q, %v", p, got, err)
		}
	}
	if _, err := ParsePhase("done"); err == nil {
		t.Error("ParsePhase accepted an unknown phase")
	}
}
