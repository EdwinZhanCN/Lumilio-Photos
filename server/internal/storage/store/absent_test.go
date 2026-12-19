package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/store"
)

// fromNone holds an error to the refusal of a `(none)` row: the sentinel of
// the old read that missed, joined with the table's refusal in state (none)
// for the event (DESIGN 5.3, amendments 443, 504).
func fromNone(t *testing.T, err error, sentinel error, machine, ev string) {
	t.Helper()
	var r *table.Refusal
	if !errors.Is(err, sentinel) || !errors.As(err, &r) || r.State != "(none)" || r.Machine != machine || r.Event != ev {
		t.Fatalf("err = %v, want %v from %s (none) x %s", err, sentinel, machine, ev)
	}
}

// Every command on a Location id that names no row is the `(none)` row's
// cell: refused with ErrStorageLocationNotFound, or, for crash-restart,
// nothing written and no error.
func TestLocationCommandsOnNoRowStepTheNoneRow(t *testing.T) {
	d := open(t)
	defaultLocation(t, d)
	missing := id.Nth(4040)
	const status, kind = "storage-location-status", "storage-location-kind"
	_, err := catalogtest.Write(t, d, locs.BeginReconnect(missing))
	fromNone(t, err, storage.ErrStorageLocationNotFound, status, "reconnect-begin")
	_, err = catalogtest.Write(t, d, locs.AbortReconnect(missing, storage.LocationStatusActive))
	fromNone(t, err, storage.ErrStorageLocationNotFound, status, "reconnect-abort")
	_, err = catalogtest.Write(t, d, locs.CommitReconnect(store.Move{ID: missing, Name: "m", Path: "/m"}, false))
	fromNone(t, err, storage.ErrStorageLocationNotFound, kind, "reconnect-external")
	_, err = catalogtest.Write(t, d, locs.CommitReconnect(store.Move{ID: missing, Name: "m", Path: "/m"}, true))
	fromNone(t, err, storage.ErrStorageLocationNotFound, kind, "switch-default")
	for o, ev := range map[store.Observation]string{store.ObservedHealthy: "reconcile-healthy", store.ObservedAbsent: "reconcile-absent", store.ObservedBadMarker: "reconcile-bad-marker"} {
		_, err = catalogtest.Write(t, d, locs.Reconcile(missing, o, "", false))
		fromNone(t, err, storage.ErrStorageLocationNotFound, status, ev)
	}
	_, err = catalogtest.Write(t, d, locs.Delete(missing))
	fromNone(t, err, storage.ErrStorageLocationNotFound, kind, "delete")
	_, err = catalogtest.Write(t, d, locs.ReplaceUnusedDefault(missing, store.NewLocation{ID: id.Nth(4041), Name: "f", Path: "/fresh"}))
	fromNone(t, err, storage.ErrStorageLocationNotFound, status, "delete")
	// (none) x crash-restart: `-> (none)`, no row and nothing written.
	got, err := catalogtest.Write(t, d, locs.ReleaseMaintenance(missing))
	if err != nil || !got.ID.IsZero() {
		t.Fatalf("release of no row = %+v, %v", got, err)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM storage_locations"); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

// Every command on a Repository id that names no row is the `(none)` row's
// cell of repository-reachability.
func TestRepositoryCommandsOnNoRowStepTheNoneRow(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	missing := id.Nth(4040)
	const reach = "repository-reachability"
	_, err := catalogtest.Write(t, d, repos.BeginMaintenance(missing))
	fromNone(t, err, storage.ErrRepositoryNotFound, reach, "maintenance-begin")
	_, err = catalogtest.Write(t, d, repos.EndMaintenance(missing, storage.ReachActive, store.EndByCommand))
	fromNone(t, err, storage.ErrRepositoryNotFound, reach, "maintenance-end")
	_, err = catalogtest.Write(t, d, repos.EndMaintenance(missing, storage.ReachActive, store.EndByRekey))
	fromNone(t, err, storage.ErrRepositoryNotFound, reach, "rekey-finish")
	_, err = catalogtest.Write(t, d, repos.CutOver(missing, store.Cutover{Path: "/data/x", Location: loc.ID}))
	fromNone(t, err, storage.ErrRepositoryNotFound, reach, "path-cutover")
	// begin-activity's guarded update matching no row is the old busy
	// answer, not a miss (server/internal/storage/repo_manager.go:1236-1238).
	_, err = catalogtest.Write(t, d, repos.BeginActivity(missing, storage.ActivityImporting, "h"))
	fromNone(t, err, storage.ErrRepositoryBusy, reach, "begin-activity")
	if errors.Is(err, storage.ErrRepositoryNotFound) {
		t.Fatalf("begin-activity of no row = %v, want busy only", err)
	}
	for s, ev := range map[store.Seen]string{
		store.SeenPresentValid: "reconcile-present-valid", store.SeenAbsent: "reconcile-absent", store.SeenIdentity: "reconcile-identity",
		store.SeenUnreadable: "reconcile-unreadable", store.SeenOwnershipLost: "ownership-lost",
	} {
		_, err = catalogtest.Write(t, d, repos.Reconcile(missing, s, false))
		fromNone(t, err, storage.ErrRepositoryNotFound, reach, ev)
	}
	_, err = catalogtest.Write(t, d, func(tx dbTx) (struct{}, error) { return struct{}{}, store.DeleteRepository(tx, missing) })
	fromNone(t, err, storage.ErrRepositoryNotFound, reach, "detach")
	// (none) x crash-restart: `-> (none)`; (none) x capacity-recovered: the
	// guarded update matches no row. Neither writes or fails.
	if got, err := catalogtest.Write(t, d, repos.EndMaintenance(missing, storage.ReachActive, store.EndByRecovery)); err != nil || !got.ID.IsZero() {
		t.Fatalf("recovery end of no row = %+v, %v", got, err)
	}
	if ok, err := catalogtest.Write(t, d, repos.ResumeLowSpace(missing)); ok || err != nil {
		t.Fatalf("resume of no row = %v, %v", ok, err)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM repositories"); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

// A create's state is the `(none)` cell's outcome, and its refusals are
// that cell's: a Repository at a path another row holds, a default at a
// path another Location holds, an external Location that overlaps one.
func TestCreatesStepTheNoneRow(t *testing.T) {
	d := open(t)
	externalLocation(t, d, 1002, "/data")
	_, err := catalogtest.Write(t, d, locs.EnsureDefault(store.NewLocation{ID: id.Nth(1001), Name: "D", Path: "/data"}))
	fromNone(t, err, storage.ErrStorageLocationExists, "storage-location-kind", "ensure-default")

	d = open(t)
	loc := defaultLocation(t, d)
	if loc.Kind != storage.LocationKindDefault || loc.Status != storage.LocationStatusActive {
		t.Fatalf("default = %+v", loc)
	}
	ext := externalLocation(t, d, 1002, "/mnt/e")
	if ext.Kind != storage.LocationKindExternal || ext.Status != storage.LocationStatusActive {
		t.Fatalf("external = %+v", ext)
	}
	for _, p := range []string{"/mnt/e/inner", "/mnt", "/data/sub"} {
		_, err := catalogtest.Write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(1003), Name: "o", Path: p}))
		fromNone(t, err, storage.ErrStorageLocationOverlap, "storage-location-kind", "add-external")
	}
	if got := write(t, d, locs.AddExternal(store.NewLocation{ID: id.Nth(1003), Name: "e2", Path: "/mnt/e2"})); !got.Created {
		t.Fatalf("a sibling path was refused: %+v", got)
	}
	if n := count(t, d, "SELECT COUNT(*) FROM storage_locations"); n != 3 {
		t.Fatalf("%d rows", n)
	}
	p := primary(t, d, loc)
	if p.Reachability != storage.ReachActive || p.Activity != storage.ActivityIdle {
		t.Fatalf("primary = %s / %s", p.Reachability, p.Activity)
	}
	_, err = catalogtest.Write(t, d, repos.Create(store.NewRepository{ID: id.Nth(2031), Name: "z", Path: "/data/primary", Location: loc.ID, Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}))
	fromNone(t, err, storage.ErrRepositoryExistsAtPath, "repository-reachability", "create")
}

// maintenance x path-cutover onto another Repository's path is the cell's
// refusal: nothing written, the row keeps its path and stays in maintenance
// (amendment 504). A row not in maintenance is refused by its own cell
// first, whatever the path.
func TestCutoverOntoAnotherRepositorysPathIsTheCellsRefusal(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2002, loc, "/data/r")
	_, err := catalogtest.Write(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/data/primary", Location: loc.ID}))
	var ref *table.Refusal
	if !errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, storage.ErrRepositoryExistsAtPath) || !errors.As(err, &ref) || ref.State != "active" {
		t.Fatalf("cutover of an active row = %v", err)
	}
	write(t, d, repos.BeginMaintenance(r.ID))
	_, err = catalogtest.Write(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/data/primary", Location: loc.ID}))
	if !errors.Is(err, storage.ErrRepositoryExistsAtPath) || !errors.As(err, &ref) || ref.State != "maintenance" || ref.Event != "path-cutover" {
		t.Fatalf("cutover onto another row's path = %v", err)
	}
	got := read(t, d, repos.ByID(r.ID)).Repo
	if got.Path != "/data/r" || got.Reachability != storage.ReachMaintenance {
		t.Fatalf("row after the refusal = %s, %s", got.Path, got.Reachability)
	}
	// Its own path is no other row's.
	if moved := write(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/data/r", Location: loc.ID})); moved.Reachability != storage.ReachMaintenance {
		t.Fatalf("cutover onto its own path = %+v", moved)
	}
}

// maintenance x reconnect-commit onto another Location's path is the cell's
// refusal: nothing written, the row keeps its path and its maintenance.
func TestReconnectCommitOntoAnotherLocationsPathIsTheCellsRefusal(t *testing.T) {
	d := open(t)
	defaultLocation(t, d)
	ext := externalLocation(t, d, 1002, "/mnt/e")
	externalLocation(t, d, 1003, "/mnt/f")
	_, err := catalogtest.Write(t, d, locs.CommitReconnect(store.Move{ID: ext.ID, Name: "m", Path: "/mnt/f"}, false))
	var ref *table.Refusal
	if !errors.Is(err, storage.ErrRepositoryBusy) || errors.Is(err, storage.ErrStorageLocationExists) || !errors.As(err, &ref) || ref.State != "active" {
		t.Fatalf("commit of an active row = %v", err)
	}
	write(t, d, locs.BeginReconnect(ext.ID))
	_, err = catalogtest.Write(t, d, locs.CommitReconnect(store.Move{ID: ext.ID, Name: "m", Path: "/mnt/f"}, false))
	if !errors.Is(err, storage.ErrStorageLocationExists) || !errors.As(err, &ref) || ref.State != "maintenance" || ref.Event != "reconnect-commit" {
		t.Fatalf("commit onto another Location's path = %v", err)
	}
	got := read(t, d, locs.ByID(ext.ID)).Location
	if got.Path != "/mnt/e" || got.Status != storage.LocationStatusMaintenance {
		t.Fatalf("row after the refusal = %s, %s", got.Path, got.Status)
	}
}

// replace-unused-default: the old row's delete, then the fresh row's
// insert, `(none)` x replace-unused-default `-> default`, status `active`.
func TestReplaceUnusedDefaultInsertsFromTheNoneRow(t *testing.T) {
	d := open(t)
	old := defaultLocation(t, d)
	fresh := write(t, d, locs.ReplaceUnusedDefault(old.ID, store.NewLocation{ID: id.Nth(1009), Name: "Fresh", Path: "/fresh"}))
	if fresh.ID != id.Nth(1009) || fresh.Kind != storage.LocationKindDefault || fresh.Status != storage.LocationStatusActive {
		t.Fatalf("fresh = %+v", fresh)
	}
	if got := read(t, d, locs.ByID(old.ID)); got.Found {
		t.Fatal("the old default is still registered")
	}
	// A fresh path another row holds: the (none) cell's refusal,
	// ErrStorageLocationExists; the transaction writes nothing and the old
	// default is kept (amendment 505, TODO(port)).
	ext := externalLocation(t, d, 1010, "/mnt/e")
	_, err := catalogtest.Write(t, d, locs.ReplaceUnusedDefault(fresh.ID, store.NewLocation{ID: id.Nth(1011), Name: "F2", Path: ext.Path}))
	fromNone(t, err, storage.ErrStorageLocationExists, "storage-location-kind", "replace-unused-default")
	got := read(t, d, locs.ByID(fresh.ID))
	if !got.Found || got.Location.Kind != storage.LocationKindDefault || got.Location.Path != "/fresh" {
		t.Fatalf("default after the refusal = %+v", got)
	}
	if got := read(t, d, locs.ByID(id.Nth(1011))); got.Found {
		t.Fatal("the refused fresh default was inserted")
	}
	if n := count(t, d, "SELECT COUNT(*) FROM storage_locations"); n != 2 {
		t.Fatalf("%d rows", n)
	}
}

// A create naming a Location with no row, or with rules that are not
// qualified, is (none) x create's refusal: nothing written (amendment 505).
func TestCreateLocationAndVolumeRefusalsAreTheNoneCells(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	const reach = "repository-reachability"
	_, err := catalogtest.Write(t, d, repos.Create(store.NewRepository{ID: id.Nth(2040), Name: "n", Path: "/data/n", Location: id.Nth(4049), Rules: rules,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}))
	fromNone(t, err, storage.ErrStorageLocationNotFound, reach, "create")
	_, err = catalogtest.Write(t, d, repos.Create(store.NewRepository{ID: id.Nth(2041), Name: "u", Path: "/data/u", Location: loc.ID,
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular}))
	fromNone(t, err, storage.ErrVolumeUnqualified, reach, "create")
	if n := count(t, d, "SELECT COUNT(*) FROM repositories"); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

// maintenance x path-cutover to a Location with no row, or with re-measured
// rules that are not qualified, is the cell's refusal: nothing written, the
// row keeps its path and its maintenance (amendment 505).
func TestCutoverLocationAndVolumeRefusalsAreTheCells(t *testing.T) {
	d := open(t)
	loc := defaultLocation(t, d)
	primary(t, d, loc)
	r := regular(t, d, 2042, loc, "/data/r")
	write(t, d, repos.BeginMaintenance(r.ID))
	var ref *table.Refusal
	_, err := catalogtest.Write(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/data/r2", Location: id.Nth(4049)}))
	if !errors.Is(err, storage.ErrStorageLocationNotFound) || !errors.As(err, &ref) || ref.State != "maintenance" || ref.Event != "path-cutover" {
		t.Fatalf("cutover to no Location = %v", err)
	}
	_, err = catalogtest.Write(t, d, repos.CutOver(r.ID, store.Cutover{Path: "/data/r2", Location: loc.ID, Rules: &storage.VolumeRules{}}))
	if !errors.Is(err, storage.ErrVolumeUnqualified) || !errors.As(err, &ref) || ref.State != "maintenance" || ref.Event != "path-cutover" {
		t.Fatalf("cutover with unqualified rules = %v", err)
	}
	got := read(t, d, repos.ByID(r.ID)).Repo
	if got.Path != "/data/r" || got.Reachability != storage.ReachMaintenance || got.Location != loc.ID {
		t.Fatalf("row after the refusals = %+v", got)
	}
}
