package compose_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	scanstore "lumilio.dev/server/internal/scan/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	storagestore "lumilio.dev/server/internal/storage/store"
	trashstore "lumilio.dev/server/internal/trash/store"
)

type world struct {
	t      *testing.T
	d      *catalogtest.DB
	alice  owner.UserID
	r1, r2 id.ID
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, eventstore.Schema, stackstore.Schema, trashstore.Schema, scanstore.Schema)
	d.SetNow(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC))
	w := &world{t: t, d: d}
	u, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatalf("register: %v", err)
	}
	w.alice = u.User.ID
	loc := w.do(storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"})).Location
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	mk := func(n uint64, path string) id.ID {
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(n), Name: path, Path: path, Location: loc.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		return r.ID
	}
	w.r1, w.r2 = mk(2001, "/data/one"), mk(2002, "/data/two")
	return w
}

func (w *world) do(x db.Write[storagestore.Registered]) storagestore.Registered {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func (w *world) run(f func(tx db.Tx) error) error {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, f(tx) }))
	return err
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	n, err := catalogtest.Read(w.t, w.d, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		return n, q.Row(query, args...).Scan(&n)
	}))
	if err != nil {
		w.t.Fatalf("count: %v", err)
	}
	return n
}

func (w *world) text(query string, args ...any) string {
	w.t.Helper()
	s, err := catalogtest.Read(w.t, w.d, db.Read[string](func(q db.Query) (string, error) {
		var s string
		return s, q.Row(query, args...).Scan(&s)
	}))
	if err != nil {
		w.t.Fatalf("text: %v", err)
	}
	return s
}

func (w *world) photo(repo id.ID, name, seed string) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	if err := w.run(func(tx db.Tx) error {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: repo, Name: name, Seed: seed, Type: asset.Photo})
		return err
	}); err != nil {
		w.t.Fatalf("insert %s: %v", name, err)
	}
	return in
}

func (w *world) maintenance(repo id.ID) {
	w.t.Helper()
	if _, err := catalogtest.Write(w.t, w.d, storagestore.Repositories{}.BeginMaintenance(repo)); err != nil {
		w.t.Fatalf("maintenance: %v", err)
	}
}

func (w *world) remove(repo id.ID) (compose.Removed, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, compose.RemoveRepository(compose.Removal{
		Repository: repo, Name: "one", Path: "/data/one",
		Audit: storage.AuditInput{Actor: "web:user:1", RequestID: "req-1"},
	}))
}

// The order of the calls is held here (DESIGN 10): a stack is re-homed with
// the media item that moved to another Repository in the first step. Run the
// stack rehome first and the stack would be deleted with the Repository.
func TestRemovalRehomesTheStackWithItsMediaItem(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.photo(w.r1, "a.jpg", "a"), w.photo(w.r1, "b.jpg", "b"), w.photo(w.r1, "c.jpg", "c")
	if _, err := catalogtest.Write(t, w.d, stackstore.Stacks{}.CreateManual(owner.Of(w.alice), []id.ID{a.Asset, b.Asset, c.Asset})); err != nil {
		t.Fatalf("stack: %v", err)
	}
	w.photo(w.r2, "b-copy.jpg", "b") // b and c have a present file elsewhere
	w.photo(w.r2, "c-copy.jpg", "c")
	w.maintenance(w.r1)
	got, err := w.remove(w.r1)
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if got.MediaItems != 2 || got.Stacks != 1 {
		t.Fatalf("rehomed %d media items and %d stacks, want 2 and 1", got.MediaItems, got.Stacks)
	}
	if n := w.count(`SELECT count(*) FROM asset_stacks`); n != 1 {
		t.Fatalf("%d stacks survive, want the re-homed one", n)
	}
	if repo := w.text(`SELECT repository_id FROM asset_stacks`); repo != w.r2.String() {
		t.Fatalf("the stack is in %s, want %s", repo, w.r2)
	}
	if n := w.count(`SELECT count(*) FROM repositories WHERE repo_id = ?1`, w.r1.String()); n != 0 {
		t.Fatal("the Repository row stays")
	}
	// The Asset with a copy elsewhere survives; the one with no other entry is purged.
	if n := w.count(`SELECT count(*) FROM assets WHERE asset_id = ?1`, b.Asset.String()); n != 1 {
		t.Fatal("an Asset with an entry elsewhere was purged")
	}
	if n := w.count(`SELECT count(*) FROM assets WHERE asset_id = ?1`, a.Asset.String()); n != 0 {
		t.Fatal("an Asset whose last entry was here survives")
	}
	if n := w.count(`SELECT count(*) FROM lifecycle_audit_events WHERE action = 'remove_repository' AND target_id = ?1 AND result = 'succeeded'`, w.r1.String()); n != 1 {
		t.Fatalf("%d removal audit rows, want 1", n)
	}
}

// A removal that fails after its early steps writes nothing: the Repository
// is not in maintenance, so the table refuses the delete and the rehomes and
// the purge roll back with it.
func TestRemovalIsOneTransaction(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.r1, "a.jpg", "a")
	_, err := w.remove(w.r1)
	if !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("remove of a Repository not in maintenance: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM assets WHERE asset_id = ?1`, a.Asset.String()); n != 1 {
		t.Fatal("the purge of a refused removal was kept")
	}
	if n := w.count(`SELECT count(*) FROM lifecycle_audit_events`); n != 0 {
		t.Fatal("a refused removal wrote an audit row")
	}
}

// The primary Repository is protected.
func TestRemovalRefusesThePrimary(t *testing.T) {
	w := newWorld(t)
	w.maintenance(id.Nth(2000))
	_, err := catalogtest.Write(t, w.d, compose.RemoveRepository(compose.Removal{Repository: id.Nth(2000), Name: "primary", Path: "/data/primary"}))
	if !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("removal of the primary: %v", err)
	}
}

func (w *world) location(n uint64, path string) id.ID {
	w.t.Helper()
	r := w.do(storagestore.Locations{}.AddExternal(storagestore.NewLocation{ID: id.Nth(n), Name: "Archive", Path: path}))
	return r.Location.ID
}

func TestDetachLocation(t *testing.T) {
	w := newWorld(t)
	lid := w.location(3001, "/mnt/archive")
	detach := func(l id.ID) error {
		_, err := catalogtest.Write(t, w.d, compose.DetachLocation(compose.LocationDetach{
			Location: l, Name: "Archive", Path: "/mnt/archive", Audit: storage.AuditInput{Actor: "web:user:1", RequestID: "req-loc"},
		}))
		return err
	}
	// A running journal that names the Location refuses the removal; nothing is written.
	if _, err := catalogtest.Write(t, w.d, storagestore.Operations{}.Begin(storagestore.BeginRequest{
		RequestID: "r1", Kind: storage.KindReconnectStorage, Payload: []byte(`{"x":1}`), Actor: "web:user:1",
		TargetType: "storage_location", TargetID: lid.String(), State: []byte(`{}`),
	})); err != nil {
		t.Fatalf("begin: %v", err)
	}
	if err := detach(lid); !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("detach under a running journal: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM storage_locations WHERE storage_location_id = ?1`, lid.String()); n != 1 {
		t.Fatal("a refused detach removed the row")
	}
	if n := w.count(`SELECT count(*) FROM storage_operations WHERE target_id = ?1`, lid.String()); n != 1 {
		t.Fatal("the journal row is gone")
	}
	// The default is protected, and a Location with a Repository is in use.
	if err := detach(id.Nth(1001)); !errors.Is(err, storage.ErrStorageLocationNotRemovable) {
		t.Fatalf("detach of the default: %v", err)
	}
	// A Location with a Repository is in use (its journal first settles).
	w3 := newWorld(t)
	used := w3.location(3003, "/mnt/used")
	if _, err := catalogtest.Write(t, w3.d, storagestore.Repositories{}.Create(storagestore.NewRepository{
		ID: id.Nth(2010), Name: "in-used", Path: "/mnt/used/x", Location: used, Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"},
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	})); err != nil {
		t.Fatalf("repository: %v", err)
	}
	if _, err := catalogtest.Write(t, w3.d, compose.DetachLocation(compose.LocationDetach{Location: used})); !errors.Is(err, storage.ErrStorageLocationInUse) {
		t.Fatalf("detach of a Location with a Repository: %v", err)
	}
	w2 := newWorld(t)
	free := w2.location(3002, "/mnt/free")
	if err := func() error {
		_, err := catalogtest.Write(t, w2.d, compose.DetachLocation(compose.LocationDetach{Location: free, Name: "Archive", Path: "/mnt/free"}))
		return err
	}(); err != nil {
		t.Fatalf("detach of an empty external Location: %v", err)
	}
	if n := w2.count(`SELECT count(*) FROM storage_locations WHERE storage_location_id = ?1`, free.String()); n != 0 {
		t.Fatal("the row stays")
	}
	if n := w2.count(`SELECT count(*) FROM lifecycle_audit_events WHERE action = 'remove_storage_location' AND target_name = 'Archive' AND result = 'succeeded'`); n != 1 {
		t.Fatalf("%d audit rows, want 1", n)
	}
}

func TestCountsAndImpact(t *testing.T) {
	w := newWorld(t)
	w.photo(w.r1, "a.jpg", "a")
	w.photo(w.r1, "b.jpg", "b")
	w.photo(w.r2, "c.jpg", "c")
	c, err := catalogtest.Read(t, w.d, compose.RepositoryCounts(w.r1))
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	if c.Assets != 2 || c.Missing != 0 || c.Trash != 0 {
		t.Fatalf("counts %+v", c)
	}
	i, err := catalogtest.Read(t, w.d, compose.RemovalImpact(w.r1))
	if err != nil {
		t.Fatalf("impact: %v", err)
	}
	if i.Assets != 2 || i.ActiveTasks != 0 {
		t.Fatalf("impact %+v", i)
	}
}
