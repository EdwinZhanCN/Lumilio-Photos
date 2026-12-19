package store_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

func TestEnsureDefault(t *testing.T) {
	d := open(t)
	got := write(t, d, locs.EnsureDefault(store.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data", MountFingerprint: "m1"}))
	if !got.Created || got.Location.Kind != storage.LocationKindDefault || got.Location.Status != storage.LocationStatusActive || got.Location.MountFingerprint != "m1" {
		t.Fatalf("first ensure = %+v", got)
	}
	// Another start at the same path writes nothing new, even under a new id.
	again := write(t, d, locs.EnsureDefault(store.NewLocation{ID: id.Nth(1999), Name: "Other", Path: "/data"}))
	if again.Created || again.Location.ID != id.Nth(1001) || again.Location.Name != "Default" {
		t.Fatalf("second ensure = %+v", again)
	}
	// A default registered at another path is the switch flows', not this one's.
	writeErr(t, d, locs.EnsureDefault(store.NewLocation{ID: id.Nth(1998), Name: "Moved", Path: "/data2"}), storage.ErrStorageLocationExists)
	if n := count(t, d, "SELECT COUNT(*) FROM storage_locations"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	if got := read(t, d, locs.Default()); !got.Found || got.Location.ID != id.Nth(1001) {
		t.Fatalf("Default = %+v", got)
	}
}

func TestEnsureDefaultOnAnExternalPath(t *testing.T) {
	d := open(t)
	externalLocation(t, d, 1002, "/data")
	writeErr(t, d, locs.EnsureDefault(store.NewLocation{ID: id.Nth(1001), Name: "D", Path: "/data"}), storage.ErrStorageLocationExists)
}

func TestAddExternal(t *testing.T) {
	d := open(t)
	defaultLocation(t, d)
	got := write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(1002), Name: "ext", Path: "/mnt/e"}))
	if !got.Created || got.Location.Kind != storage.LocationKindExternal {
		t.Fatalf("add = %+v", got)
	}
	// The identity of a row's own path answers the row unchanged, the default
	// or an external (`-> default`, `-> external`): nothing is written, not
	// even the name.
	for _, c := range []struct {
		n    uint64
		path string
		kind storage.LocationKind
	}{{1001, "/data", storage.LocationKindDefault}, {1002, "/mnt/e", storage.LocationKindExternal}} {
		before := read(t, d, locs.ByPath(c.path)).Location
		d.SetNow(epoch.Add(time.Hour))
		again := write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(c.n), Name: "dup", Path: c.path}))
		if again.Created || again.Location.ID != id.Nth(c.n) || again.Location.Kind != c.kind || again.Location.Name != before.Name ||
			!again.Location.UpdatedAt.Equal(before.UpdatedAt) {
			t.Fatalf("%s: a registered path was written again: %+v", c.path, again)
		}
	}
	if n := count(t, d, "SELECT COUNT(*) FROM storage_locations"); n != 2 {
		t.Fatalf("%d rows", n)
	}
	list := read(t, d, locs.List())
	if len(list) != 2 || list[0].Kind != storage.LocationKindDefault {
		t.Fatalf("List = %v", list)
	}
	if got := read(t, d, locs.ByPath("/mnt/e")); !got.Found {
		t.Fatal("ByPath")
	}
}

// refusedIn says err is sentinel (a nil sentinel: any cause) joined with the
// refusal of the instance's add-external cell, in state.
func refusedIn(t *testing.T, err error, sentinel error, state string) {
	t.Helper()
	var r *table.Refusal
	if (sentinel != nil && !errors.Is(err, sentinel)) || !errors.As(err, &r) || r.Machine != "storage-location-kind" || r.Event != "add-external" || r.State != state {
		t.Fatalf("err = %v, want %v from storage-location-kind %s x add-external", err, sentinel, state)
	}
}

// The add's refusals are the instance's cell's, in the old order: the held
// path, then the overlap, then the identity registered elsewhere
// (storage_locations.go:525-561, 949-961; amendment 534). Nothing is written.
func TestAddExternalRefusalsAreTheInstancesCellInTheOldOrder(t *testing.T) {
	d := open(t)
	defaultLocation(t, d)
	externalLocation(t, d, 1002, "/mnt/e")
	add := func(n uint64, path string, markedAt string) error {
		_, err := catalogtest.Write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(n), Name: "x", Path: path, MarkedAt: markedAt}))
		return err
	}
	// Another row holds the path: the marker's id names no row, or another.
	refusedIn(t, add(1500, "/data", ""), storage.ErrStorageLocationInvalid, "(none)")
	refusedIn(t, add(1500, "/mnt/e", ""), storage.ErrStorageLocationInvalid, "(none)")
	refusedIn(t, add(1002, "/data", ""), storage.ErrStorageLocationInvalid, "external")
	refusedIn(t, add(1001, "/mnt/e", ""), storage.ErrStorageLocationInvalid, "default")
	// The held path comes before the overlap: /mnt/e is held and overlaps.
	if err := add(1500, "/mnt/e", ""); errors.Is(err, storage.ErrStorageLocationOverlap) {
		t.Fatalf("the overlap came first: %v", err)
	}
	// The overlap comes before the identity registered elsewhere.
	refusedIn(t, add(1002, "/data/sub", ""), storage.ErrStorageLocationOverlap, "external")
	refusedIn(t, add(1001, "/mnt/e/in", ""), storage.ErrStorageLocationOverlap, "default")
	// The identity registered elsewhere: relocate, none while the old root
	// still carries the marker.
	var conflict *storage.LocationConflictError
	err := add(1002, "/mnt/f", "")
	refusedIn(t, err, nil, "external")
	if !errors.As(err, &conflict) || conflict.LocationID != id.Nth(1002).String() || conflict.RegisteredPath != "/mnt/e" ||
		conflict.RequestedPath != "/mnt/f" || len(conflict.Actions) != 1 || conflict.Actions[0] != "relocate" {
		t.Fatalf("conflict = %+v", conflict)
	}
	err = add(1002, "/mnt/f", "/mnt/e")
	refusedIn(t, err, nil, "external")
	if !errors.As(err, &conflict) || conflict.RegisteredPath != "/mnt/e" || len(conflict.Actions) != 0 {
		t.Fatalf("still marked: conflict = %+v", conflict)
	}
	// A marker read at a path the id is not registered at offers relocate.
	err = add(1002, "/mnt/f", "/mnt/f")
	if !errors.As(err, &conflict) || len(conflict.Actions) != 1 || conflict.Actions[0] != "relocate" {
		t.Fatalf("marked elsewhere: conflict = %+v", conflict)
	}
	err = add(1001, "/srv/d", "")
	refusedIn(t, err, nil, "default")
	if !errors.As(err, &conflict) || conflict.RegisteredPath != "/data" || len(conflict.Actions) != 1 {
		t.Fatalf("default conflict = %+v", conflict)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM storage_locations"); n != 2 {
		t.Fatalf("%d rows", n)
	}
	for _, l := range read(t, d, locs.List()) {
		if (l.ID == id.Nth(1001) && l.Path != "/data") || (l.ID == id.Nth(1002) && l.Path != "/mnt/e") {
			t.Fatalf("a refusal moved a row: %+v", l)
		}
	}
}

func TestAddExternalCreatedAt(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	older := def.CreatedAt.Add(-48 * time.Hour)
	// A zero CreatedAt is the catalog's now.
	zero := write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(1002), Name: "later", Path: "/mnt/a"}))
	if !zero.Location.CreatedAt.Equal(def.CreatedAt) {
		t.Fatalf("zero CreatedAt = %v, want the catalog's now %v", zero.Location.CreatedAt, def.CreatedAt)
	}
	got := write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(1003), Name: "older", Path: "/mnt/b", CreatedAt: older}))
	if !got.Location.CreatedAt.Equal(older) {
		t.Fatalf("CreatedAt = %v, want %v", got.Location.CreatedAt, older)
	}
	list := read(t, d, locs.List())
	if len(list) != 3 || list[0].Kind != storage.LocationKindDefault || list[1].ID != id.Nth(1003) || list[2].ID != id.Nth(1002) {
		t.Fatalf("List = %+v", list)
	}
}

func TestOneDefaultIsEnforcedByTheSchema(t *testing.T) {
	d := open(t)
	defaultLocation(t, d)
	// The only way to a second default is a replace, which deletes the first.
	_, err := catalogtestWrite(t, d, func(tx dbTx) (struct{}, error) {
		_, err := tx.Exec("INSERT INTO storage_locations (storage_location_id, name, path, kind, created_at, updated_at) VALUES ('00000000-0000-4000-8000-0000000007d0', 'x', '/y', 'default', 1, 1)")
		return struct{}{}, err
	})
	if err == nil {
		t.Fatal("a second default row was accepted")
	}
}

func TestReconnectLifecycle(t *testing.T) {
	d := open(t)
	defaultLocation(t, d)
	ext := externalLocation(t, d, 1002, "/mnt/e")
	prev := write(t, d, locs.BeginReconnect(ext.ID))
	if prev != storage.LocationStatusActive {
		t.Fatalf("previous = %s", prev)
	}
	if got := read(t, d, locs.ByID(ext.ID)).Location; got.Status != storage.LocationStatusMaintenance {
		t.Fatalf("status = %s", got.Status)
	}
	// A second reconnect cannot enter, and a deletion is busy.
	writeErr(t, d, locs.BeginReconnect(ext.ID), storage.ErrRepositoryBusy)
	writeErr(t, d, locs.Delete(ext.ID), storage.ErrRepositoryBusy)
	// The cutover moves the path, writes active, keeps a set fingerprint.
	write(t, d, locs.SetMountFingerprint(ext.ID, "fp1"))
	moved := write(t, d, locs.CommitReconnect(store.Move{ID: ext.ID, Name: "moved", Path: "/mnt/e2", MountFingerprint: "fp2"}, false))
	if moved.Path != "/mnt/e2" || moved.Status != storage.LocationStatusActive || moved.Name != "moved" || moved.MountFingerprint != "fp1" {
		t.Fatalf("commit = %+v", moved)
	}
	// A commit with no maintenance entered is refused (reconnect-commit on active).
	writeErr(t, d, locs.CommitReconnect(store.Move{ID: ext.ID, Name: "m", Path: "/mnt/e3"}, false), storage.ErrRepositoryBusy)
}

func TestReconnectAbortRestoresThePreviousStatus(t *testing.T) {
	d := open(t)
	defaultLocation(t, d)
	for i, status := range []store.Observation{store.ObservedAbsent, store.ObservedBadMarker, store.ObservedHealthy} {
		path := "/mnt/e" + string(rune('a'+i))
		ext := externalLocation(t, d, uint64(1100+i), path)
		write(t, d, locs.Reconcile(ext.ID, status, "", false))
		before := read(t, d, locs.ByID(ext.ID)).Location.Status
		prev := write(t, d, locs.BeginReconnect(ext.ID))
		if prev != before {
			t.Fatalf("previous = %s, want %s", prev, before)
		}
		got := write(t, d, locs.AbortReconnect(ext.ID, prev))
		if got.Status != before {
			t.Fatalf("abort restored %s, want %s", got.Status, before)
		}
	}
	// An abort never restores `maintenance`; an abort of an offline row that never entered is refused.
	ext := externalLocation(t, d, 1200, "/mnt/z")
	if _, err := catalogtestWrite(t, d, func(tx dbTx) (struct{}, error) { return struct{}{}, nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtestWriteLoc(t, d, locs.AbortReconnect(ext.ID, storage.LocationStatusMaintenance)); err == nil {
		t.Fatal("an abort restored maintenance")
	}
	write(t, d, locs.Reconcile(ext.ID, store.ObservedAbsent, "", false))
	writeErr(t, d, locs.AbortReconnect(ext.ID, storage.LocationStatusOffline), storage.ErrRepositoryBusy)
	// An active row's abort is the table's no-op.
	other := externalLocation(t, d, 1201, "/mnt/y")
	if got := write(t, d, locs.AbortReconnect(other.ID, storage.LocationStatusActive)); got.Status != storage.LocationStatusActive {
		t.Fatalf("no-op abort = %s", got.Status)
	}
}

func TestReconnectOfTheDefaultNeedsAllowDefault(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	write(t, d, locs.BeginReconnect(def.ID))
	writeErr(t, d, locs.CommitReconnect(store.Move{ID: def.ID, Name: "d", Path: "/new"}, false), storage.ErrStorageLocationNotRemovable)
	got := write(t, d, locs.CommitReconnect(store.Move{ID: def.ID, Name: "d", Path: "/new"}, true))
	if got.Kind != storage.LocationKindDefault || got.Path != "/new" || got.Status != storage.LocationStatusActive {
		t.Fatalf("switch-default = %+v", got)
	}
	// A path another Location holds is refused.
	externalLocation(t, d, 1002, "/mnt/e")
	write(t, d, locs.BeginReconnect(def.ID))
	writeErr(t, d, locs.CommitReconnect(store.Move{ID: def.ID, Name: "d", Path: "/mnt/e"}, true), storage.ErrStorageLocationExists)
}

func TestReconcileLocation(t *testing.T) {
	d := open(t)
	ext := externalLocation(t, d, 1002, "/mnt/e")
	cases := []struct {
		obs  store.Observation
		name string
		want storage.LocationStatus
		wn   string
	}{
		{store.ObservedAbsent, "", storage.LocationStatusOffline, "ext"},
		{store.ObservedBadMarker, "", storage.LocationStatusError, "ext"},
		{store.ObservedHealthy, "from marker", storage.LocationStatusActive, "from marker"},
		{store.ObservedHealthy, "", storage.LocationStatusActive, "from marker"},
	}
	for i, c := range cases {
		got := write(t, d, locs.Reconcile(ext.ID, c.obs, c.name, false))
		if got.Skipped || got.Location.Status != c.want || got.Location.Name != c.wn {
			t.Fatalf("case %d: %+v", i, got)
		}
	}
	// A Location in maintenance is skipped unless the pass owns the flag.
	write(t, d, locs.BeginReconnect(ext.ID))
	if got := write(t, d, locs.Reconcile(ext.ID, store.ObservedAbsent, "", false)); !got.Skipped || got.Location.Status != storage.LocationStatusMaintenance {
		t.Fatalf("skipped = %+v", got)
	}
	got := write(t, d, locs.Reconcile(ext.ID, store.ObservedAbsent, "x", true))
	if got.Skipped || got.Location.Status != storage.LocationStatusActive || got.Location.Name != "from marker" {
		t.Fatalf("released = %+v", got)
	}
	writeErr(t, d, locs.Reconcile(id.Nth(9998), store.ObservedAbsent, "", false), storage.ErrStorageLocationNotFound)
}

func TestReleaseMaintenanceAfterRecovery(t *testing.T) {
	d := open(t)
	ext := externalLocation(t, d, 1002, "/mnt/e")
	// An active row is untouched.
	if got := write(t, d, locs.ReleaseMaintenance(ext.ID)); got.Status != storage.LocationStatusActive {
		t.Fatalf("status = %s", got.Status)
	}
	write(t, d, locs.BeginReconnect(ext.ID))
	if got := write(t, d, locs.ReleaseMaintenance(ext.ID)); got.Status != storage.LocationStatusActive {
		t.Fatalf("released = %s", got.Status)
	}
}

func TestDeleteLocation(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	ext := externalLocation(t, d, 1002, "/mnt/e")
	primary(t, d, def)
	regular(t, d, 2002, ext, "/mnt/e/r")
	writeErr(t, d, locs.Delete(def.ID), storage.ErrStorageLocationNotRemovable)
	writeErr(t, d, locs.Delete(ext.ID), storage.ErrStorageLocationInUse)
	writeErr(t, d, locs.Delete(id.Nth(9998)), storage.ErrStorageLocationNotFound)
	empty := externalLocation(t, d, 1003, "/mnt/f")
	write(t, d, locs.Delete(empty.ID))
	if got := read(t, d, locs.ByID(empty.ID)); got.Found {
		t.Fatal("row survived")
	}
	// The reference holds even for a path that skipped the store's guard.
	_, err := catalogtestWrite(t, d, func(tx dbTx) (struct{}, error) {
		_, err := tx.Exec("DELETE FROM storage_locations WHERE storage_location_id = ?1", ext.ID.String())
		return struct{}{}, err
	})
	if err == nil {
		t.Fatal("ON DELETE RESTRICT did not hold")
	}
	if n := read(t, d, locs.ChildCount(ext.ID)); n != 1 {
		t.Fatalf("children = %d", n)
	}
}

func TestReplaceUnusedDefault(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	fresh := store.NewLocation{ID: id.Nth(1500), Name: "New", Path: "/newdata"}
	got := write(t, d, locs.ReplaceUnusedDefault(def.ID, fresh))
	if got.ID != id.Nth(1500) || got.Kind != storage.LocationKindDefault {
		t.Fatalf("replace = %+v", got)
	}
	if read(t, d, locs.ByID(def.ID)).Found {
		t.Fatal("the old default is still registered")
	}
	// In use: a Repository refuses, and nothing changes.
	primary(t, d, got)
	writeErr(t, d, locs.ReplaceUnusedDefault(got.ID, store.NewLocation{ID: id.Nth(1501), Name: "X", Path: "/x"}), storage.ErrPrimaryRepositoryExists)
	if n := count(t, d, "SELECT COUNT(*) FROM storage_locations"); n != 1 {
		t.Fatalf("%d rows", n)
	}
	// An external row is not replaced as a default.
	ext := externalLocation(t, d, 1502, "/mnt/e")
	if _, err := catalogtestWriteLoc(t, d, locs.ReplaceUnusedDefault(ext.ID, store.NewLocation{ID: id.Nth(1503), Name: "X", Path: "/x"})); err == nil {
		t.Fatal("an external Location was replaced as a default")
	}
	_ = errors.New
}

func TestReplaceUnusedDefaultRefusesAMaintenanceDefault(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	write(t, d, locs.BeginReconnect(def.ID))
	writeErr(t, d, locs.ReplaceUnusedDefault(def.ID, store.NewLocation{ID: id.Nth(1600), Name: "N", Path: "/n"}), storage.ErrRepositoryBusy)
	if !read(t, d, locs.ByID(def.ID)).Found {
		t.Fatal("the default in maintenance was deleted")
	}
}

// freshRefusalLeavesRows asserts a refused replace changed neither the old row
// nor wrote the fresh one.
func freshRefusalLeavesRows(t *testing.T, d *catalogtest.DB, def storage.Location, fresh store.NewLocation, want error) {
	t.Helper()
	writeErr(t, d, locs.ReplaceUnusedDefault(def.ID, fresh), want)
	got := read(t, d, locs.ByID(def.ID))
	if !got.Found || got.Location != def {
		t.Fatalf("the old default changed: %+v", got)
	}
	if read(t, d, locs.ByID(fresh.ID)).Found {
		t.Fatal("the fresh Location was written")
	}
}

func journalOn(t *testing.T, d *catalogtest.DB, request, target string) string {
	t.Helper()
	b := write(t, d, ops.Begin(store.BeginRequest{RequestID: request, Kind: storage.KindSwitchDefaultStorage,
		Payload: json.RawMessage(`{}`), Actor: "web:admin", TargetType: "storage_location", TargetID: target}))
	return b.Row.OperationID
}

func TestReplaceUnusedDefaultRefusesAPrimaryUnderAnotherLocation(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	ext := externalLocation(t, d, 1502, "/mnt/e")
	primary(t, d, ext)
	freshRefusalLeavesRows(t, d, def, store.NewLocation{ID: id.Nth(1700), Name: "N", Path: "/n"}, storage.ErrPrimaryRepositoryExists)
	if !read(t, d, locs.ByID(ext.ID)).Found {
		t.Fatal("the other Location vanished")
	}
}

func TestReplaceUnusedDefaultRefusesAChild(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	// A regular Repository needs a Primary first; the Primary is made regular
	// again so only the child fact holds.
	ext := externalLocation(t, d, 1502, "/mnt/e")
	p := primary(t, d, ext)
	regular(t, d, 2002, def, "/data/r")
	if _, err := catalogtestWrite(t, d, func(tx dbTx) (struct{}, error) {
		_, err := tx.Exec("UPDATE repositories SET role = 'regular' WHERE repo_id = ?1", p.ID.String())
		return struct{}{}, err
	}); err != nil {
		t.Fatal(err)
	}
	freshRefusalLeavesRows(t, d, def, store.NewLocation{ID: id.Nth(1701), Name: "N", Path: "/n"}, storage.ErrStorageLocationInUse)
	if n := count(t, d, "SELECT COUNT(*) FROM repositories"); n != 2 {
		t.Fatalf("%d repositories", n)
	}
}

func TestReplaceUnusedDefaultRefusesARunningJournalOnTheOldDefault(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	op := journalOn(t, d, "req-run", def.ID.String())
	freshRefusalLeavesRows(t, d, def, store.NewLocation{ID: id.Nth(1702), Name: "N", Path: "/n"}, storage.ErrRepositoryBusy)
	if n := count(t, d, "SELECT COUNT(*) FROM storage_operations WHERE operation_id = ?1 AND status = 'running'", op); n != 1 {
		t.Fatal("the journal row changed")
	}
}

func TestReplaceUnusedDefaultRefusesAFailedRollbackRequiredJournalOnTheOldDefault(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	op := journalOn(t, d, "req-failed", def.ID.String())
	write(t, d, ops.UndoFailed(op, "undo-x", json.RawMessage(`{}`), errors.New("boom"), false))
	if n := count(t, d, "SELECT COUNT(*) FROM storage_operations WHERE operation_id = ?1 AND status = 'failed' AND phase = 'rollback_required'", op); n != 1 {
		t.Fatalf("the row is not failed/rollback_required")
	}
	freshRefusalLeavesRows(t, d, def, store.NewLocation{ID: id.Nth(1703), Name: "N", Path: "/n"}, storage.ErrRepositoryBusy)
	if n := count(t, d, "SELECT COUNT(*) FROM storage_operations WHERE operation_id = ?1 AND status = 'failed' AND phase = 'rollback_required'", op); n != 1 {
		t.Fatal("the journal row changed")
	}
}

func TestReplaceUnusedDefaultIgnoresAJournalOnAnotherID(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	journalOn(t, d, "req-other", id.Nth(1704).String())
	got := write(t, d, locs.ReplaceUnusedDefault(def.ID, store.NewLocation{ID: id.Nth(1704), Name: "N", Path: "/n"}))
	if got.ID != id.Nth(1704) || got.Kind != storage.LocationKindDefault {
		t.Fatalf("replace = %+v", got)
	}
	if read(t, d, locs.ByID(def.ID)).Found {
		t.Fatal("the old default is still registered")
	}
}

func TestFreshFactsCountsThreeThings(t *testing.T) {
	d := open(t)
	def := defaultLocation(t, d)
	ext := externalLocation(t, d, 1502, "/mnt/e")
	primary(t, d, ext)
	regular(t, d, 2002, def, "/data/r")
	journalOn(t, d, "req-1", def.ID.String())
	journalOn(t, d, "req-2", ext.ID.String())
	if got := read(t, d, locs.FreshFacts(def.ID)); got != (storage.FreshFacts{Primaries: 1, Children: 1, Pending: 1}) {
		t.Fatalf("facts = %+v", got)
	}
}
