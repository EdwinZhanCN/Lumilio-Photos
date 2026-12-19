package store_test

import (
	"errors"
	"testing"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/setup/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	state = store.SystemState{}
	locs  = storagestore.Locations{}
	repos = storagestore.Repositories{}
	users = authstore.Users{}
)

func open(t *testing.T) *catalogtest.DB {
	t.Helper()
	return catalogtest.Open(t, authstore.Schema, storagestore.Schema, store.Schema)
}

func write[T any](t *testing.T, d *catalogtest.DB, w db.Write[T]) T {
	t.Helper()
	v, err := catalogtest.Write(t, d, w)
	if err != nil {
		t.Fatalf("write: %v", err)
	}
	return v
}

func read[T any](t *testing.T, d *catalogtest.DB, r db.Read[T]) T {
	t.Helper()
	v, err := catalogtest.Read(t, d, r)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return v
}

func admin(t *testing.T, d *catalogtest.DB) {
	t.Helper()
	write(t, d, users.Register(authstore.Registration{Username: "root", PasswordHash: "h", UserHandle: []byte("handle")}))
}

func primary(t *testing.T, d *catalogtest.DB) {
	t.Helper()
	loc := write(t, d, locs.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"})).Location
	write(t, d, repos.CreatePrimary(storagestore.NewRepository{ID: id.Nth(2001), Name: "p", Path: "/data/primary", Location: loc.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}}))
}

func TestPhaseFollowsTheGates(t *testing.T) {
	d := open(t)
	// A brand-new catalog: no row, phase fresh, derived catalog_ready.
	if st := read(t, d, state.Stored()); st.Found || st.Phase != setup.PhaseFresh {
		t.Fatalf("stored = %+v", st)
	}
	if got := read(t, d, state.Phase()); got != setup.PhaseCatalogReady {
		t.Fatalf("empty catalog: %s", got)
	}
	// The first account is the admin.
	admin(t, d)
	if got := read(t, d, state.Phase()); got != setup.PhaseAdminCreated {
		t.Fatalf("admin only: %s", got)
	}
	if g := read(t, d, state.Gates()); g != (setup.Gates{ActiveAdmins: 1, Primaries: 0}) {
		t.Fatalf("gates = %+v", g)
	}
	primary(t, d)
	if got := read(t, d, state.Phase()); got != setup.PhaseReady {
		t.Fatalf("admin and primary: %s", got)
	}
	// Reading never writes: the column is still unset.
	if st := read(t, d, state.Stored()); st.Found {
		t.Fatalf("a read wrote the row: %+v", st)
	}
}

func TestReconcilePersistsOnceAndReadyIsSticky(t *testing.T) {
	d := open(t)
	if got := write(t, d, state.Reconcile()); got != setup.PhaseCatalogReady {
		t.Fatalf("reconcile on an empty catalog: %s", got)
	}
	first := read(t, d, state.Stored())
	if !first.Found || first.Phase != setup.PhaseCatalogReady || len(first.LibraryID) != 32 {
		t.Fatalf("stored = %+v", first)
	}
	admin(t, d)
	primary(t, d)
	if got := write(t, d, state.Reconcile()); got != setup.PhaseReady {
		t.Fatalf("reconcile with both gates: %s", got)
	}
	second := read(t, d, state.Stored())
	if second.Phase != setup.PhaseReady || second.LibraryID != first.LibraryID {
		t.Fatalf("stored after = %+v, before %+v", second, first)
	}
	// Ready is sticky: whatever the gates show later moves nothing (bootstrap.go:59-61).
	// The gates are made to show nothing by a stored ready on a catalog with no
	// admin and no primary.
	e := open(t)
	storeReady(t, e)
	if got := read(t, e, state.Phase()); got != setup.PhaseReady {
		t.Fatalf("phase of a stored ready with no gates: %s", got)
	}
	d = e
	before := read(t, d, state.Stored())
	if got := write(t, d, state.Reconcile()); got != setup.PhaseReady {
		t.Fatalf("reconcile of a stored ready: %s", got)
	}
	if after := read(t, d, state.Stored()); after != before {
		t.Fatalf("a reconcile of a stored ready wrote: %+v -> %+v", before, after)
	}
}

// The Initialized guard (BusinessRequest) passes exactly when the phase a
// request sees is ready, from the derived gates as well as a stored ready.
func TestAdmitFollowsThePhaseARequestSees(t *testing.T) {
	d := open(t)
	if _, err := catalogtest.Read(t, d, state.Admit()); !errors.Is(err, setup.ErrNotInitialized) {
		t.Fatalf("empty catalog: %v", err)
	}
	admin(t, d)
	if _, err := catalogtest.Read(t, d, state.Admit()); !errors.Is(err, setup.ErrNotInitialized) {
		t.Fatalf("admin only: %v", err)
	}
	// A Primary whose transaction wrote no phase (as one rolled forward by
	// storage's recovery): the gates derive ready and the guard passes (E64).
	primary(t, d)
	if _, err := catalogtest.Read(t, d, state.Admit()); err != nil {
		t.Fatalf("gates ready: %v", err)
	}
	e := open(t)
	storeReady(t, e)
	if _, err := catalogtest.Read(t, e, state.Admit()); err != nil {
		t.Fatalf("stored ready: %v", err)
	}
}

func newPrimary(path string, n uint64, loc id.ID) storagestore.NewRepository {
	return storagestore.NewRepository{ID: id.Nth(n), Name: "p", Path: path, Location: loc,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"}}
}

func TestPrimaryWritesStepPrimaryCreatedInsideTheTransaction(t *testing.T) {
	d := open(t)
	loc := write(t, d, locs.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"})).Location
	// No administrator: both writes refuse from the cell and write nothing.
	for name, w := range map[string]db.Write[storagestore.Repo]{
		"create": state.CreatePrimary(newPrimary("/data/primary", 2001, loc.ID)),
		"adopt":  state.AdoptPrimary(newPrimary("/data/primary", 2001, loc.ID)),
	} {
		_, err := catalogtest.Write(t, d, w)
		if !errors.Is(err, setup.ErrAdminRequired) || !storage.Refused(err) {
			t.Fatalf("%s without an admin: %v", name, err)
		}
	}
	if got := read(t, d, repos.Primary()); got.Found {
		t.Fatal("a refused write inserted a primary")
	}
	if st := read(t, d, state.Stored()); st.Found {
		t.Fatalf("a refused write wrote the phase: %+v", st)
	}
	admin(t, d)
	// From an absent row (fresh): the insert, and the row inserted with ready.
	got := write(t, d, state.AdoptPrimary(newPrimary("/data/primary", 2001, loc.ID)))
	if got.Role != storage.RolePrimary {
		t.Fatalf("adopted row = %+v", got)
	}
	st := read(t, d, state.Stored())
	if !st.Found || st.Phase != setup.PhaseReady || len(st.LibraryID) != 32 {
		t.Fatalf("stored after the adoption = %+v", st)
	}
	// The second one is the 409 of the setup, by either write: the stored ready
	// row's refusal, nothing written.
	for name, w := range map[string]db.Write[storagestore.Repo]{
		"create": state.CreatePrimary(newPrimary("/data/other", 2002, loc.ID)),
		"adopt":  state.AdoptPrimary(newPrimary("/data/other", 2002, loc.ID)),
	} {
		_, err := catalogtest.Write(t, d, w)
		if !errors.Is(err, storage.ErrPrimaryRepositoryExists) || !storage.Refused(err) {
			t.Fatalf("%s with a primary: %v", name, err)
		}
	}
	if after := read(t, d, state.Stored()); after != st {
		t.Fatalf("a refused write changed the row: %+v -> %+v", st, after)
	}
	// A stored ready refuses even with no primary row and no admin (sticky).
	e := open(t)
	storeReady(t, e)
	eloc := write(t, e, locs.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"})).Location
	if _, err := catalogtest.Write(t, e, state.CreatePrimary(newPrimary("/data/again", 2003, eloc.ID))); !errors.Is(err, storage.ErrPrimaryRepositoryExists) {
		t.Fatalf("create after a stored ready: %v", err)
	}
}

// The normal first run: the start's reconcile stores catalog_ready, the
// administrator registers (no phase write), and the create steps
// catalog_ready x PrimaryCreated and writes ready over the same row (E63).
func TestCreatePrimaryFromAStoredCatalogReadyWritesReady(t *testing.T) {
	d := open(t)
	if got := write(t, d, state.Reconcile()); got != setup.PhaseCatalogReady {
		t.Fatalf("reconcile: %s", got)
	}
	before := read(t, d, state.Stored())
	admin(t, d)
	if st := read(t, d, state.Stored()); st != before {
		t.Fatalf("the registration wrote the phase: %+v", st)
	}
	loc := write(t, d, locs.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"})).Location
	write(t, d, state.CreatePrimary(newPrimary("/data/primary", 2001, loc.ID)))
	after := read(t, d, state.Stored())
	if after.Phase != setup.PhaseReady || after.LibraryID != before.LibraryID {
		t.Fatalf("stored after the create = %+v, before %+v", after, before)
	}
	// A primary already registered while the column is not ready (a stale
	// column): the cell's first refusal.
	e := open(t)
	write(t, e, state.Reconcile())
	admin(t, e)
	primary(t, e)
	eloc := read(t, e, locs.Default())
	if _, err := catalogtest.Write(t, e, state.CreatePrimary(newPrimary("/data/again", 2003, eloc.Location.ID))); !errors.Is(err, storage.ErrPrimaryRepositoryExists) || errors.Is(err, setup.ErrAdminRequired) {
		t.Fatalf("create with a primary and a stored catalog_ready: %v", err)
	}
	if st := read(t, e, state.Stored()); st.Phase != setup.PhaseCatalogReady {
		t.Fatalf("a refused write wrote the phase: %+v", st)
	}
}

// storeReady writes the row a start-up reconcile of a finished setup left.
func storeReady(t *testing.T, d *catalogtest.DB) {
	t.Helper()
	if _, err := catalogtest.Write(t, d, func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec("INSERT INTO system_state (id, library_id, bootstrap_phase, updated_at) VALUES (1, ?1, 'ready', 0)", "0123456789abcdef0123456789abcdef")
		return struct{}{}, err
	}); err != nil {
		t.Fatal(err)
	}
}

// A stored ready is trusted without the gates (bootstrap.go:55-61, :81-83):
// on a catalog whose gates cannot be read (no users or repositories table),
// Phase, Admit and Reconcile still answer ready and write nothing, while a
// row that is not ready needs the gates and fails.
func TestStoredReadyDecidesWithoutTheGates(t *testing.T) {
	d := catalogtest.Open(t, store.Schema)
	if _, err := catalogtest.Read(t, d, state.Gates()); err == nil {
		t.Fatal("the gates read on a catalog without users or repositories did not fail")
	}
	if _, err := catalogtest.Read(t, d, state.Phase()); err == nil {
		t.Fatal("phase of an absent row read no gates")
	}
	storeReady(t, d)
	before := read(t, d, state.Stored())
	if got, err := catalogtest.Read(t, d, state.Phase()); err != nil || got != setup.PhaseReady {
		t.Errorf("phase of a stored ready with a failing gates read: %s, %v", got, err)
	}
	if _, err := catalogtest.Read(t, d, state.Admit()); err != nil {
		t.Errorf("admit of a stored ready with a failing gates read: %v", err)
	}
	if got, err := catalogtest.Write(t, d, state.Reconcile()); err != nil || got != setup.PhaseReady {
		t.Errorf("reconcile of a stored ready with a failing gates read: %s, %v", got, err)
	}
	if after := read(t, d, state.Stored()); after != before {
		t.Fatalf("a reconcile of a stored ready wrote: %+v -> %+v", before, after)
	}
}
