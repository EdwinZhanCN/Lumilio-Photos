package ops_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// The default switch relocates the Location and every child with it, through
// the one relocation of a Storage Location (amendment 480; legacy
// storage_locations.go:184-253, :644-907).

// movedDefault moves the Default Storage Location's folder (root marker, the
// Primary and the other Repository) to a new place and points `storage.path` at
// it, as an owner who moved the folder does; the next start finds the root
// marker of the registered default there.
func (w *world) movedDefault() string {
	w.t.Helper()
	newRoot := filepath.Join(w.t.TempDir(), "moved")
	if err := os.Rename(w.root, newRoot); err != nil {
		w.t.Fatal(err)
	}
	w.defaultPath = newRoot
	w.restart()
	return newRoot
}

func (w *world) start() error {
	w.t.Helper()
	if err := w.svc.Claim(w.dl()); err != nil {
		w.t.Fatal(err)
	}
	return w.svc.Recover(w.dl())
}

func (w *world) location(lid id.ID) storage.Location {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, storagestore.Locations{}.ByID(lid))
	if err != nil || !f.Found {
		w.t.Fatalf("location %s: %v", lid, err)
	}
	return f.Location
}

func (w *world) switchRow() storage.OperationRow {
	w.t.Helper()
	for _, r := range w.operations() {
		if r.Kind == storage.KindSwitchDefaultStorage {
			return r
		}
	}
	w.t.Fatal("no switch_default_storage_location row")
	return storage.OperationRow{}
}

// unchanged asserts that a refused or aborted relocation left the Location and
// both children where and as they were.
func (w *world) unchanged(oldRoot string) {
	w.t.Helper()
	if l := w.location(w.loc); l.Path != oldRoot || l.Status != storage.LocationStatusActive {
		w.t.Fatalf("location %+v", l)
	}
	for _, c := range []struct {
		id  id.ID
		dir string
	}{{w.primary, "primary"}, {w.one, "one"}} {
		if r := w.repo(c.id); r.Path != filepath.Join(oldRoot, c.dir) || r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle {
			w.t.Fatalf("child %s: %+v", c.dir, r)
		}
	}
}

// refused asserts the row a refused switch leaves, as the old server did
// (legacy storage_locations.go:240 failLifecycleOperation(..., false, ...)):
// failed / rollback_required with filesystem_applied kept, and one audit
// `failed` at stage rollback_required, `rolled_back: false`, with the error.
func (w *world) refused() storage.OperationRow {
	w.t.Helper()
	row := w.switchRow()
	if row.Status != storage.StatusFailed || row.Phase != storage.PhaseRollbackRequired || row.UndoStep != storage.PhaseFilesystemApplied || row.Error == "" {
		w.t.Fatalf("row %s/%s undo %q error %q", row.Status, row.Phase, row.UndoStep, row.Error)
	}
	evs := w.audit(storage.KindSwitchDefaultStorage, storage.AuditResultFailed)
	if len(evs) != 1 || evs[0].FailureStage != storage.PhaseRollbackRequired {
		w.t.Fatalf("audit %+v", evs)
	}
	var d struct {
		Outcome struct {
			Error      string `json:"error"`
			RolledBack *bool  `json:"rolled_back"`
		} `json:"outcome"`
	}
	if err := json.Unmarshal(evs[0].DetailsJSON, &d); err != nil || d.Outcome.Error == "" || d.Outcome.RolledBack == nil || *d.Outcome.RolledBack {
		w.t.Fatalf("audit details %s: %v", evs[0].DetailsJSON, err)
	}
	if n := len(w.audit("", "")); n != 1 {
		w.t.Fatalf("%d audit rows", n)
	}
	return row
}

func TestSwitchDefaultMovesTheLocationAndEveryChild(t *testing.T) {
	w := newWorld(t)
	newRoot := w.movedDefault()
	if err := w.start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if l := w.location(w.loc); l.Path != newRoot || l.Status != storage.LocationStatusActive || l.Kind != storage.LocationKindDefault {
		t.Fatalf("location %+v", l)
	}
	for id, dir := range map[id.ID]string{w.primary: "primary", w.one: "one"} {
		if r := w.repo(id); r.Path != filepath.Join(newRoot, dir) || r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle || r.Location != w.loc {
			t.Fatalf("child %s: %+v", dir, r)
		}
	}
	if len(w.cat.moves) != 1 || len(w.cat.moves[0].Children) != 2 || !w.cat.moves[0].Default || w.cat.moves[0].Path != newRoot {
		t.Fatalf("the cutover: %+v", w.cat.moves)
	}
	if row := w.switchRow(); row.Status != storage.StatusCompleted {
		t.Fatalf("row %+v", row)
	}
	if w.incomplete() != 0 {
		t.Fatal("a row is left running")
	}
	// A second start finds everything at the new path and writes nothing new.
	w.restart()
	if err := w.start(); err != nil {
		t.Fatalf("second start: %v", err)
	}
	if len(w.cat.moves) != 1 {
		t.Fatal("a second start moved again")
	}
}

// One refusal of the relocation refuses the start with the rejection, before
// any row changes: no maintenance, the row failed, the claims given back.
func TestSwitchDefaultRefusals(t *testing.T) {
	cases := []struct {
		name   string
		break_ func(w *world, oldRoot, newRoot string)
		want   error
	}{
		{"a child's marker is missing", func(w *world, _, newRoot string) {
			if err := os.RemoveAll(filepath.Join(newRoot, "one")); err != nil {
				t.Fatal(err)
			}
		}, ops.ErrRepositoryIDMismatch},
		{"a child's marker is another id", func(w *world, _, newRoot string) {
			dir := filepath.Join(newRoot, "one")
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			w.looseTree(dir, id.Nth(9999), "Other")
		}, ops.ErrRepositoryIDMismatch},
		{"another Repository is registered at a child's new path", func(w *world, _, newRoot string) {
			w.addExternal(id.Nth(3001), "Elsewhere")
			p := storagestore.NewRepository{
				ID: id.Nth(2500), Name: "Squatter", Path: filepath.Join(newRoot, "one"), Location: id.Nth(3001),
				Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"}, Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
			}
			if _, err := catalogtest.Write(w.t, w.d, storagestore.Repositories{}.Create(p)); err != nil {
				t.Fatal(err)
			}
		}, storage.ErrRepositoryExistsAtPath},
		{"the destination follows other name rules", func(w *world, _, _ string) {
			// The only writer of a Repository's rules is a cutover in maintenance.
			other := storage.VolumeRules{Case: "insensitive", Norm: "none"}
			if w.repo(w.one).Rules == other {
				other.Case = "sensitive"
			}
			cut := storagestore.Cutover{Path: w.repo(w.one).Path, Location: w.loc, Rules: &other}
			for _, step := range []db.Write[storagestore.Repo]{
				storagestore.Repositories{}.BeginMaintenance(w.one), storagestore.Repositories{}.CutOver(w.one, cut),
				storagestore.Repositories{}.EndMaintenance(w.one, storage.ReachActive, storagestore.EndByCommand),
			} {
				if _, err := catalogtest.Write(w.t, w.d, step); err != nil {
					t.Fatal(err)
				}
			}
		}, storage.ErrVolumeUnqualified},
		{"the original is still online at the old path", func(w *world, oldRoot, _ string) {
			if err := os.MkdirAll(oldRoot, 0o755); err != nil {
				t.Fatal(err)
			}
			rm, err := repofs.NewRootMarker(w.loc, "Default storage", epoch)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.fs.Lifecycle.WriteRootMarker(oldRoot, rm); err != nil {
				t.Fatal(err)
			}
		}, ops.ErrStorageLocationOriginalOnline},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			oldRoot := w.root
			newRoot := w.movedDefault()
			c.break_(w, oldRoot, newRoot)
			err := w.start()
			if !errors.Is(err, ops.ErrDefaultMigrationRejected) || !errors.Is(err, c.want) {
				t.Fatalf("start: %v", err)
			}
			if w.cat.entered != 0 || len(w.cat.moves) != 0 {
				t.Fatalf("a row changed: entered %d, moves %d", w.cat.entered, len(w.cat.moves))
			}
			w.refused()
			w.unchanged(oldRoot)
			if w.coord.Owns(access.KindStorageLocation, newRoot) || w.coord.Owns(access.KindRepository, filepath.Join(newRoot, "primary")) {
				t.Fatal("a claim this command took is kept")
			}
		})
	}
}

// A refusal after the maintenance (the cutover did not commit) gives back the
// entered states: the Location's status, each child's reachability.
func TestSwitchDefaultGivesTheMaintenanceBackWhenTheCutoverFails(t *testing.T) {
	w := newWorld(t)
	oldRoot := w.root
	newRoot := w.movedDefault()
	stop := errors.New("the catalog refuses")
	fired := false
	w.cat.failWrite = func(int) error {
		if len(w.cat.moves) == 1 && !fired {
			fired = true
			return stop
		}
		return nil
	}
	err := w.start()
	if !errors.Is(err, ops.ErrDefaultMigrationRejected) || !errors.Is(err, stop) {
		t.Fatalf("start: %v", err)
	}
	if w.cat.entered != 1 || len(w.cat.aborted) != 1 {
		t.Fatalf("entered %d, aborted %d", w.cat.entered, len(w.cat.aborted))
	}
	a := w.cat.aborted[0]
	if a.Location != w.loc || a.Previous != storage.LocationStatusActive || a.By != storagestore.EndByCommand || len(a.Children) != 2 {
		t.Fatalf("abort %+v", a)
	}
	for _, c := range a.Children {
		if c.To != storage.ReachActive {
			t.Fatalf("child restored to %s", c.To)
		}
	}
	w.unchanged(oldRoot)
	w.refused()
	if w.coord.Owns(access.KindStorageLocation, newRoot) {
		t.Fatal("the claim is kept")
	}
}

// A crash after the maintenance leaves the Location and its children in
// maintenance with the phase `filesystem_applied`: the next start releases them
// and replays the relocation; a crash after the cutover finishes the row; a row
// whose new root marker is gone stays (recovery required).
func TestSwitchDefaultCrashPoints(t *testing.T) {
	dead := errors.New("process died")
	t.Run("after the maintenance", func(t *testing.T) {
		w := newWorld(t)
		newRoot := w.movedDefault()
		w.cat.failWrite = func(int) error {
			if len(w.cat.moves) >= 1 {
				return dead
			}
			return nil
		}
		if err := w.start(); err == nil {
			t.Fatal("start succeeded")
		}
		if l := w.location(w.loc); l.Status != storage.LocationStatusMaintenance {
			t.Fatalf("location %+v", l)
		}
		if r := w.repo(w.primary); r.Reachability != storage.ReachMaintenance {
			t.Fatalf("primary %+v", r)
		}
		if w.incomplete() != 1 {
			t.Fatalf("%d running rows", w.incomplete())
		}
		w.cat.failWrite = nil
		w.restart()
		if err := w.start(); err != nil {
			t.Fatalf("recovery: %v", err)
		}
		if n := len(w.cat.aborted); n == 0 || w.cat.aborted[n-1].By != storagestore.EndByRecovery {
			t.Fatalf("the maintenance is not released by the recovery: %+v", w.cat.aborted)
		}
		if l := w.location(w.loc); l.Path != newRoot || l.Status != storage.LocationStatusActive {
			t.Fatalf("location %+v", l)
		}
		for id, dir := range map[id.ID]string{w.primary: "primary", w.one: "one"} {
			if r := w.repo(id); r.Path != filepath.Join(newRoot, dir) || r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle {
				t.Fatalf("child %s: %+v", dir, r)
			}
		}
		if row := w.switchRow(); row.Status != storage.StatusCompleted || w.incomplete() != 0 {
			t.Fatalf("row %+v", row)
		}
	})
	t.Run("after the cutover", func(t *testing.T) {
		w := newWorld(t)
		newRoot := w.movedDefault()
		armed := false
		w.cat.failWrite = func(int) error {
			if len(w.cat.moves) >= 1 {
				if !armed {
					armed = true // the cutover itself commits
					return nil
				}
				return dead
			}
			return nil
		}
		if err := w.start(); err == nil {
			t.Fatal("start succeeded")
		}
		if l := w.location(w.loc); l.Path != newRoot {
			t.Fatalf("the cutover did not commit: %+v", l)
		}
		if w.incomplete() != 1 {
			t.Fatalf("%d running rows", w.incomplete())
		}
		w.cat.failWrite = nil
		before := len(w.cat.moves)
		w.restart()
		if err := w.start(); err != nil {
			t.Fatalf("recovery: %v", err)
		}
		if len(w.cat.moves) != before {
			t.Fatal("the recovery replayed a committed cutover")
		}
		if row := w.switchRow(); row.Status != storage.StatusCompleted || w.incomplete() != 0 {
			t.Fatalf("row %+v", row)
		}
	})
	t.Run("the new root's marker is gone", func(t *testing.T) {
		w := newWorld(t)
		oldRoot := w.root
		newRoot := w.movedDefault()
		w.cat.failWrite = func(int) error {
			if len(w.cat.moves) >= 1 {
				return dead
			}
			return nil
		}
		_ = w.start()
		w.cat.failWrite = nil
		if err := w.fs.Lifecycle.RemoveRootMarker(newRoot); err != nil {
			t.Fatal(err)
		}
		w.restart()
		err := w.start()
		if !errors.Is(err, ops.ErrLifecycleRecoveryRequired) {
			t.Fatalf("recovery: %v", err)
		}
		if w.incomplete() != 1 {
			t.Fatalf("%d running rows", w.incomplete())
		}
		// Nothing was released: the maintenance stays with its journal.
		if l := w.location(w.loc); l.Path != oldRoot || l.Status != storage.LocationStatusMaintenance {
			t.Fatalf("location %+v", l)
		}
		if r := w.repo(w.one); r.Reachability != storage.ReachMaintenance {
			t.Fatalf("child %+v", r)
		}
	})
}

// The lease of the switch holds the children: a command that holds one of them
// (a Repository reconnect leases its destination's Location, not this one)
// refuses the start before anything is journaled.
func TestSwitchDefaultLeaseHoldsTheChildren(t *testing.T) {
	w := newWorld(t)
	oldRoot := w.root
	w.movedDefault()
	held, err := w.coord.AcquireLifecycle(w.dl(), access.Spec{Repositories: []id.ID{w.one}})
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	if err := w.start(); !errors.Is(err, ops.ErrDefaultUnavailable) {
		t.Fatalf("start: %v", err)
	}
	if len(w.operations()) != 0 || w.cat.entered != 0 {
		t.Fatal("the busy start changed something")
	}
	w.unchanged(oldRoot)
}

// The release is the old recovery's: it runs only when the Location is in
// maintenance (legacy lifecycle_operation.go:849-865). A child in maintenance
// under an active Location is not this relocation's barrier and is not given
// back.
func TestSwitchDefaultRecoveryDoesNotReleaseAChildOfAnActiveLocation(t *testing.T) {
	w := newWorld(t)
	oldRoot := w.root
	newRoot := w.movedDefault()
	if err := w.svc.JournalStartup(w.dl(), storage.KindSwitchDefaultStorage, w.loc, newRoot, oldRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, storagestore.Repositories{}.BeginMaintenance(w.one)); err != nil {
		t.Fatal(err)
	}
	w.restart()
	_ = w.start()
	for _, a := range w.cat.aborted {
		if a.By == storagestore.EndByRecovery {
			t.Fatalf("the recovery released a barrier it did not find: %+v", a)
		}
	}
	if r := w.repo(w.one); r.Reachability != storage.ReachMaintenance {
		t.Fatalf("the child was released: %+v", r)
	}
}

// A refused switch's row is settled by the next start (U12, amendment 481): the
// Location at the old path (the usual case: the relocation restored it, or the
// maintenance is still there) is rolled back with one more audit `recovered`,
// the maintenance released and the claim given back; the same row with the
// Location at the new path, or not registered, stays and is not touched.
func TestSwitchDefaultRefusedRowIsRecoveredAtTheNextStart(t *testing.T) {
	refuse := func(w *world) (oldRoot, newRoot string) {
		oldRoot = w.root
		newRoot = w.movedDefault()
		if err := os.RemoveAll(filepath.Join(newRoot, "one")); err != nil {
			t.Fatal(err)
		}
		if err := w.start(); !errors.Is(err, ops.ErrDefaultMigrationRejected) {
			t.Fatalf("start: %v", err)
		}
		w.refused()
		return oldRoot, newRoot
	}
	settled := func(w *world, newRoot string) {
		t.Helper()
		row := w.switchRow()
		if row.Status != storage.StatusRolledBack {
			t.Fatalf("row %s/%s", row.Status, row.Phase)
		}
		if n := len(w.audit(storage.KindSwitchDefaultStorage, storage.AuditResultRecovered)); n != 1 {
			t.Fatalf("%d recovered audit rows", n)
		}
		if w.coord.Owns(access.KindStorageLocation, newRoot) {
			t.Fatal("the claim is kept")
		}
	}
	t.Run("the Location is at the old path", func(t *testing.T) {
		w := newWorld(t)
		oldRoot, newRoot := refuse(w)
		// The refused bootstrap would try again under a new request; the
		// recovery settles the old row first.
		_ = os.RemoveAll(filepath.Join(newRoot, "one"))
		w.restart()
		_ = w.start()
		settled(w, newRoot)
		if l := w.location(w.loc); l.Path != oldRoot && l.Path != newRoot {
			t.Fatalf("location %+v", l)
		}
	})
	t.Run("the Location is still in maintenance", func(t *testing.T) {
		w := newWorld(t)
		_, newRoot := refuse(w)
		if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.BeginReconnect(w.loc)); err != nil {
			t.Fatal(err)
		}
		w.restart()
		_ = w.start()
		settled(w, newRoot)
		var released bool
		for _, a := range w.cat.aborted {
			released = released || a.By == storagestore.EndByRecovery
		}
		if !released {
			t.Fatalf("the maintenance is not released: %+v", w.cat.aborted)
		}
	})
	stays := func(t *testing.T, at string) {
		w := newWorld(t)
		_, newRoot := refuse(w)
		if at == "" {
			at = newRoot
		}
		if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.BeginReconnect(w.loc)); err != nil {
			t.Fatal(err)
		}
		if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.CommitReconnect(storagestore.Move{ID: w.loc, Name: "Default storage", Path: at}, true)); err != nil {
			t.Fatal(err)
		}
		w.restart()
		// The recovery leaves the row (the start goes on, degraded); the bootstrap
		// is the one that fails when the Location is not at the configured path.
		if err := w.start(); (at == newRoot) != (err == nil) || (err != nil && !errors.Is(err, ops.ErrDefaultUnavailable)) {
			t.Fatalf("start: %v", err)
		}
		w.refused() // the row and its one audit row are not touched
		if n := len(w.audit(storage.KindSwitchDefaultStorage, storage.AuditResultRecovered)); n != 0 {
			t.Fatalf("%d recovered audit rows", n)
		}
	}
	t.Run("the Location is at the new path", func(t *testing.T) { stays(t, "") })
	// TODO(port): a Location with children cannot be unregistered through the
	// store, so "not registered" is covered by TestDecideLocationMove; the row
	// of a Location at neither path stays the same way.
	t.Run("the Location is at neither path", func(t *testing.T) { stays(t, filepath.Join(t.TempDir(), "elsewhere")) })
}

// A child registered between locationSpec's read and the lease is not held by
// it: the relocation refuses `ErrRepositoryBusy` (step 5, lease.HoldsRepository,
// amendment 481), from the switch's Run (the row is refused like any other
// refusal) and from a recovery under such a lease (the row stays running).
func TestSwitchDefaultRefusesAChildTheLeaseDoesNotHold(t *testing.T) {
	late := func(w *world) access.Spec {
		spec, err := w.svc.LocationSpec(w.dl(), w.loc)
		if err != nil {
			t.Fatal(err)
		}
		w.addRepo(id.Nth(2002), "Late", filepath.Join(w.root, "late"), storage.RoleRegular)
		return spec
	}
	t.Run("from Run", func(t *testing.T) {
		w := newWorld(t)
		oldRoot := w.root
		spec := late(w)
		newRoot := w.movedDefault()
		err := w.svc.SwitchUnder(w.dl(), spec, w.loc, oldRoot, newRoot)
		if !errors.Is(err, storage.ErrRepositoryBusy) {
			t.Fatalf("switch: %v", err)
		}
		if w.cat.entered != 0 || len(w.cat.moves) != 0 {
			t.Fatalf("a row changed: entered %d, moves %d", w.cat.entered, len(w.cat.moves))
		}
		w.refused()
		w.unchanged(oldRoot)
	})
	t.Run("from recoverStartup", func(t *testing.T) {
		w := newWorld(t)
		oldRoot := w.root
		spec := late(w)
		newRoot := w.movedDefault()
		if err := w.svc.JournalStartup(w.dl(), storage.KindSwitchDefaultStorage, w.loc, newRoot, oldRoot); err != nil {
			t.Fatal(err)
		}
		rows, err := w.cat.IncompleteOperations(nil, w.dl())
		if err != nil || len(rows) != 1 {
			t.Fatalf("rows %v: %v", rows, err)
		}
		err = w.svc.RecoverUnder(w.dl(), spec, rows[0])
		if !errors.Is(err, ops.ErrLifecycleRecoveryRequired) || !errors.Is(err, storage.ErrRepositoryBusy) {
			t.Fatalf("recover: %v", err)
		}
		if w.cat.entered != 0 || len(w.cat.moves) != 0 {
			t.Fatalf("a row changed: entered %d, moves %d", w.cat.entered, len(w.cat.moves))
		}
		if rows, _ := w.cat.IncompleteOperations(nil, w.dl()); len(rows) != 1 || rows[0].Status != storage.StatusRunning {
			t.Fatalf("rows %+v", rows)
		}
		w.unchanged(oldRoot)
	})
}
