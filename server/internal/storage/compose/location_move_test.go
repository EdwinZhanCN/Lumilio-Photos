package compose_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// extWithChildren registers an external Location at path with two Repositories
// directly under it and answers the Location and the children in
// Repositories.ByLocation order.
func (w *world) extWithChildren(path string) (id.ID, []storagestore.Repo) {
	w.t.Helper()
	lid := w.location(3001, path)
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	for n, name := range map[uint64]string{2101: "a", 2102: "b"} {
		if _, err := catalogtest.Write(w.t, w.d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(n), Name: name, Path: path + "/" + name, Location: lid, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		})); err != nil {
			w.t.Fatalf("child %s: %v", name, err)
		}
	}
	kids, err := catalogtest.Read(w.t, w.d, storagestore.Repositories{}.ByLocation(lid))
	if err != nil || len(kids) != 2 {
		w.t.Fatalf("children %v, %v", kids, err)
	}
	return lid, kids
}

func (w *world) move(lid id.ID, root string, kids []storagestore.Repo, def bool) compose.LocationMove {
	m := compose.LocationMove{Location: lid, Name: "Moved", Path: root, MountFingerprint: "fp-new", Default: def}
	for _, k := range kids {
		m.Children = append(m.Children, compose.LocationChild{
			Repository: k.ID, Path: root + "/" + k.Name, Name: k.Name + " renamed", Config: db.JSON(`{"name":"` + k.Name + ` renamed"}`),
		})
	}
	return m
}

func (w *world) enter(lid id.ID, kids []storagestore.Repo) (compose.LocationEntered, error) {
	w.t.Helper()
	var ids []id.ID
	for _, k := range kids {
		ids = append(ids, k.ID)
	}
	return catalogtest.Write(w.t, w.d, compose.EnterLocationMaintenance(lid, ids))
}

func (w *world) location_(lid id.ID) storage.Location {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, storagestore.Locations{}.ByID(lid))
	if err != nil || !f.Found {
		w.t.Fatalf("location %s: %v", lid, err)
	}
	return f.Location
}

func (w *world) repo(rid id.ID) storagestore.Repo {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, storagestore.Repositories{}.ByID(rid))
	if err != nil || !f.Found {
		w.t.Fatalf("repository %s: %v", rid, err)
	}
	return f.Repo
}

// A Location with two children, one with a running scan and an entry with a
// change time, moves whole: path, marker name and config, `active`/`idle`, the
// scan index re-anchored (amendment 477), and the fingerprint overwritten even
// when one was set (legacy storage_locations.go:829-892).
func TestLocationMoveRelocatesEveryChild(t *testing.T) {
	w := newWorld(t)
	lid, kids := w.extWithChildren("/mnt/archive")
	if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.SetMountFingerprint(lid, "fp-old")); err != nil {
		t.Fatal(err)
	}
	w.identity(w.photo(kids[0].ID, "a.jpg", "a"))
	running, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Request(kids[0].ID, scan.Request{Trigger: scan.TriggerPeriodic}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Begin(kids[0].ID)); err != nil {
		t.Fatal(err)
	}
	entered, err := w.enter(lid, kids)
	if err != nil {
		t.Fatalf("enter: %v", err)
	}
	if entered.Previous != storage.LocationStatusActive || len(entered.Children) != 2 || entered.Children[0].Reachability != storage.ReachActive {
		t.Fatalf("entered %+v", entered)
	}
	if w.location_(lid).Status != storage.LocationStatusMaintenance || w.repo(kids[1].ID).Reachability != storage.ReachMaintenance {
		t.Fatal("the maintenance is not entered")
	}
	got, err := catalogtest.Write(t, w.d, compose.CommitLocationMove(w.move(lid, "/mnt/new", kids, false)))
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got.Path != "/mnt/new" || got.Name != "Moved" || got.Status != storage.LocationStatusActive || got.Kind != storage.LocationKindExternal || got.MountFingerprint != "fp-new" {
		t.Fatalf("location %+v", got)
	}
	for _, k := range kids {
		r := w.repo(k.ID)
		if r.Path != "/mnt/new/"+k.Name || r.Name != k.Name+" renamed" || r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle || r.Location != lid {
			t.Fatalf("child %s: %+v", k.Name, r)
		}
		if string(r.Config) != `{"name":"`+k.Name+` renamed"}` {
			t.Fatalf("config %s", r.Config)
		}
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE repository_id = ?1 AND (ctime_ns IS NOT NULL OR file_id IS NOT NULL)`, kids[0].ID.String()); n != 0 {
		t.Fatalf("%d entries keep an identity of the old volume", n)
	}
	sc, err := catalogtest.Read(t, w.d, scanstore.Scans{}.Get(kids[0].ID, running.Scan.ID))
	if err != nil || sc.State != scan.ScanCancelled || sc.FinishedAt == nil {
		t.Fatalf("the running scan: %+v, %v", sc, err)
	}
	for _, k := range kids {
		if n := w.count(`SELECT count(*) FROM repository_scans WHERE repository_id = ?1 AND status = 'queued' AND trigger = 'manual' AND requested_by = ?2`, k.ID.String(), compose.LifecycleScanBy); n != 1 {
			t.Fatalf("child %s: %d lifecycle scans queued", k.Name, n)
		}
	}
}

// The default Location with its Primary and the other Repositories moves with
// Default true: the kind stays `default`, every child is re-anchored; with
// Default false the move refuses and nothing moved (legacy :653-655).
func TestLocationMoveOfTheDefault(t *testing.T) {
	w := newWorld(t)
	def, err := catalogtest.Read(t, w.d, storagestore.Locations{}.Default())
	if err != nil || !def.Found {
		t.Fatal("no default")
	}
	kids, err := catalogtest.Read(t, w.d, storagestore.Repositories{}.ByLocation(def.Location.ID))
	if err != nil || len(kids) != 3 {
		t.Fatalf("children %v, %v", kids, err)
	}
	w.identity(w.photo(w.r1, "a.jpg", "a"))
	if _, err := w.enter(def.Location.ID, kids); err != nil {
		t.Fatal(err)
	}
	_, err = catalogtest.Write(t, w.d, compose.CommitLocationMove(w.move(def.Location.ID, "/data2", kids, false)))
	if !errors.Is(err, storage.ErrStorageLocationNotRemovable) {
		t.Fatalf("a default moved without Default: %v", err)
	}
	if l := w.location_(def.Location.ID); l.Path != "/data" || l.Status != storage.LocationStatusMaintenance {
		t.Fatalf("the refused move changed the Location: %+v", l)
	}
	for _, k := range kids {
		if r := w.repo(k.ID); r.Path != k.Path || r.Reachability != storage.ReachMaintenance {
			t.Fatalf("the refused move changed %s: %+v", k.Name, r)
		}
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE repository_id = ?1 AND ctime_ns IS NOT NULL`, w.r1.String()); n != 1 {
		t.Fatal("the refused move re-anchored the scan index")
	}
	got, err := catalogtest.Write(t, w.d, compose.CommitLocationMove(w.move(def.Location.ID, "/data2", kids, true)))
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if got.Kind != storage.LocationKindDefault || got.Status != storage.LocationStatusActive || got.Path != "/data2" || got.MountFingerprint != "fp-new" {
		t.Fatalf("location %+v", got)
	}
	for _, k := range kids {
		r := w.repo(k.ID)
		if r.Path != "/data2/"+k.Name || r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle {
			t.Fatalf("child %s: %+v", k.Name, r)
		}
	}
	if w.repo(id.Nth(2000)).Role != storage.RolePrimary {
		t.Fatal("the Primary lost its role")
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE repository_id = ?1 AND ctime_ns IS NOT NULL`, w.r1.String()); n != 0 {
		t.Fatal("a moved child keeps the identity of the old volume")
	}
}

// A second Repository already at a later child's new path refuses the whole
// transaction: the first child, the Location, the scan index are as they were.
func TestLocationMoveRefusesWholeWhenAChildPathIsTaken(t *testing.T) {
	w := newWorld(t)
	lid, kids := w.extWithChildren("/mnt/archive")
	w.identity(w.photo(kids[0].ID, "a.jpg", "a"))
	if _, err := w.enter(lid, kids); err != nil {
		t.Fatal(err)
	}
	m := w.move(lid, "/mnt/new", kids, false)
	// The last child's new path is another Repository's.
	if _, err := catalogtest.Write(t, w.d, storagestore.Repositories{}.Create(storagestore.NewRepository{
		ID: id.Nth(2200), Name: "x", Path: m.Children[1].Path, Location: id.Nth(1001), Rules: storage.VolumeRules{Case: "sensitive", Norm: "nfc"},
		Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	})); err != nil {
		t.Fatal(err)
	}
	_, err := catalogtest.Write(t, w.d, compose.CommitLocationMove(m))
	if !errors.Is(err, storage.ErrRepositoryExistsAtPath) {
		t.Fatalf("commit: %v", err)
	}
	if l := w.location_(lid); l.Path != "/mnt/archive" || l.Status != storage.LocationStatusMaintenance {
		t.Fatalf("location %+v", l)
	}
	for _, k := range kids {
		if r := w.repo(k.ID); r.Path != k.Path || r.Name != k.Name || r.Reachability != storage.ReachMaintenance {
			t.Fatalf("child %s moved: %+v", k.Name, r)
		}
	}
	if n := w.count(`SELECT count(*) FROM repository_scans WHERE repository_id = ?1`, kids[0].ID.String()); n != 0 {
		t.Fatalf("%d scans queued by a refused move", n)
	}
	if n := w.count(`SELECT count(*) FROM repository_entries WHERE repository_id = ?1 AND ctime_ns IS NOT NULL`, kids[0].ID.String()); n != 1 {
		t.Fatal("a refused move re-anchored the scan index")
	}
}

// One busy child refuses the maintenance of all: the Location and every other
// child are as they were (legacy :768-794).
func TestEnterLocationMaintenanceWithABusyChild(t *testing.T) {
	w := newWorld(t)
	lid, kids := w.extWithChildren("/mnt/archive")
	if _, err := catalogtest.Write(t, w.d, storagestore.Repositories{}.BeginActivity(kids[1].ID, storage.ActivityImporting, "holder")); err != nil {
		t.Fatal(err)
	}
	if _, err := w.enter(lid, kids); !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Fatalf("enter: %v", err)
	}
	if w.location_(lid).Status != storage.LocationStatusActive {
		t.Fatal("the Location entered maintenance")
	}
	if r := w.repo(kids[0].ID); r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle {
		t.Fatalf("the idle child entered maintenance: %+v", r)
	}
}

// The restore gives back the status and each reachability that was read; once
// the Location is at the new path it writes nothing; the recovery's release
// ends in `active`.
func TestAbortLocationMaintenance(t *testing.T) {
	w := newWorld(t)
	lid, kids := w.extWithChildren("/mnt/archive")
	if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.Reconcile(lid, storagestore.ObservedAbsent, "", false)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, storagestore.Repositories{}.Reconcile(kids[1].ID, storagestore.SeenAbsent, false)); err != nil {
		t.Fatal(err)
	}
	entered, err := w.enter(lid, kids)
	if err != nil || entered.Previous != storage.LocationStatusOffline {
		t.Fatalf("enter %+v, %v", entered, err)
	}
	var restore []compose.ChildRestore
	for _, c := range entered.Children {
		restore = append(restore, compose.ChildRestore{Repository: c.ID, To: c.Reachability})
	}
	// Committed elsewhere: the Location is not at oldPath, nothing is written.
	if _, err := catalogtest.Write(t, w.d, compose.AbortLocationMaintenance(lid, "/mnt/elsewhere", entered.Previous, restore, storagestore.EndByCommand)); err != nil {
		t.Fatal(err)
	}
	if w.location_(lid).Status != storage.LocationStatusMaintenance || w.repo(kids[0].ID).Reachability != storage.ReachMaintenance {
		t.Fatal("an abort after the cutover wrote")
	}
	if _, err := catalogtest.Write(t, w.d, compose.AbortLocationMaintenance(lid, "/mnt/archive", entered.Previous, restore, storagestore.EndByCommand)); err != nil {
		t.Fatalf("abort: %v", err)
	}
	if l := w.location_(lid); l.Status != storage.LocationStatusOffline {
		t.Fatalf("the previous status is not restored: %+v", l)
	}
	for _, c := range entered.Children {
		if r := w.repo(c.ID); r.Reachability != c.Reachability || r.Activity != storage.ActivityIdle {
			t.Fatalf("child %s: %+v, was %s", c.Name, r, c.Reachability)
		}
	}
	// The recovery's release: active, whatever was read.
	if _, err := w.enter(lid, kids); err != nil {
		t.Fatal(err)
	}
	var active []compose.ChildRestore
	for _, k := range kids {
		active = append(active, compose.ChildRestore{Repository: k.ID, To: storage.ReachActive})
	}
	if _, err := catalogtest.Write(t, w.d, compose.AbortLocationMaintenance(lid, "/mnt/archive", storage.LocationStatusOffline, active, storagestore.EndByRecovery)); err != nil {
		t.Fatalf("release: %v", err)
	}
	if l := w.location_(lid); l.Status != storage.LocationStatusActive {
		t.Fatalf("the release leaves %s", l.Status)
	}
	for _, k := range kids {
		if r := w.repo(k.ID); r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle {
			t.Fatalf("child %s: %+v", k.Name, r)
		}
	}
}

// A Location that names no row is the store's answer for the event (amendment
// 504): the command's abort refuses NotFound, the recovery's release writes
// nothing and answers nil.
func TestAbortLocationMaintenanceNoRow(t *testing.T) {
	w := newWorld(t)
	missing := id.Nth(3999)
	_, err := catalogtest.Write(t, w.d, compose.AbortLocationMaintenance(missing, "/mnt/gone", storage.LocationStatusActive, nil, storagestore.EndByCommand))
	if !errors.Is(err, storage.ErrStorageLocationNotFound) {
		t.Fatalf("command abort of no row: %v", err)
	}
	if _, err := catalogtest.Write(t, w.d, compose.AbortLocationMaintenance(missing, "/mnt/gone", storage.LocationStatusActive, nil, storagestore.EndByRecovery)); err != nil {
		t.Fatalf("recovery release of no row: %v", err)
	}
}
