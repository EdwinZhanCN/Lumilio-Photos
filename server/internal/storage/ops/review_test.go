package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// A Storage Location whose `.lumilioroot` is missing or names another id is
// refused by a create and by an assessment: nothing is created, no journal
// begins (legacy: resolveStorageLocationForCreate, storage_locations.go:1161-1190).
func TestCreateAndAssessRefuseALocationWhoseRootMarkerIsNotItsOwn(t *testing.T) {
	for name, damage := range map[string]func(w *world){
		"missing": func(w *world) {
			if err := os.Remove(filepath.Join(w.root, repofs.RootMarkerName)); err != nil {
				t.Fatal(err)
			}
		},
		"another id": func(w *world) {
			if err := os.Remove(filepath.Join(w.root, repofs.RootMarkerName)); err != nil {
				t.Fatal(err)
			}
			other, err := repofs.NewRootMarker(id.Nth(4242), "Other", epoch)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.fs.Lifecycle.WriteRootMarker(w.root, other); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			damage(w)
			if _, err := w.create("inv", "Invalid", "invalid", ops.Consent{}); !errors.Is(err, ops.ErrStorageLocationInvalid) {
				t.Fatalf("create: %v", err)
			}
			if _, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, id.ID{}, "invalid"); !errors.Is(err, ops.ErrStorageLocationInvalid) {
				t.Fatalf("assess: %v", err)
			}
			if _, err := w.svc.Assess(w.dl(), policy.IntentCreateRepository, w.loc, "invalid"); !errors.Is(err, ops.ErrStorageLocationInvalid) {
				t.Fatalf("assess by id: %v", err)
			}
			if _, err := os.Stat(filepath.Join(w.root, "invalid")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("a folder was made: %v", err)
			}
			if w.journal("inv") != nil || len(w.audit("", "")) != 0 {
				t.Fatal("a refusal before the journal wrote a row or an audit")
			}
		})
	}
}

// The crash points of a create (DESIGN 6.8): the step list runs to every point,
// the process state is discarded, Recover runs, and disk and journal are those
// of the decision table: no row rolls the target back, a row finishes.
func TestCreateCrashPointsAreRecovered(t *testing.T) {
	type point struct {
		name    string
		at      int
		afterDo bool
		// registered: the row was committed before the crash.
		registered bool
	}
	for _, pt := range []point{
		{"after the plan, before the folder", 0, false, false},
		{"after the folder and marker, before the phase is written", 0, true, false},
		{"after the first phase, before the row", 1, false, false},
		{"after the row, before its phase", 1, true, true},
		{"after the last phase, before the completion", 2, false, true},
	} {
		t.Run(pt.name, func(t *testing.T) {
			w := newWorld(t)
			dir := filepath.Join(w.root, "crash")
			err := w.svc.CrashCreate(w.dl(), ops.Request{RequestID: "crash", Actor: "server:test"}, ops.CreateSpec{Name: "Crash", Directory: "crash"}, pt.at, pt.afterDo)
			if err != nil {
				t.Fatalf("crash point: %v", err)
			}
			if j := w.journal("crash"); j == nil || j.Status != storage.StatusRunning {
				t.Fatalf("the dead process left %+v", j)
			}
			w.restart()
			if err := w.svc.Recover(w.dl()); err != nil {
				t.Fatalf("recover: %v", err)
			}
			if w.incomplete() != 0 {
				t.Fatalf("%d rows left", w.incomplete())
			}
			j := w.journal("crash")
			rows, err := catalogtest.Read(t, w.d, storagestore.Repositories{}.ByPath(dir))
			if err != nil {
				t.Fatal(err)
			}
			lock := filepath.Join(dir, ".lumiliorepo.lock")
			if pt.registered {
				if j.Status != storage.StatusCompleted || !rows.Found {
					t.Fatalf("row %v: %+v", rows.Found, j)
				}
				if rd := w.fs.Lifecycle.ReadRepoMarker(dir); rd.State != repofs.MarkerValid || rd.Marker.ID() != rows.Repo.ID {
					t.Fatalf("marker %s", rd.State)
				}
				if !w.coord.Owns(access.KindRepository, dir) {
					t.Fatal("a finished create does not hold its claim")
				}
				return
			}
			if j.Status != storage.StatusRolledBack || rows.Found {
				t.Fatalf("row %v: %+v", rows.Found, j)
			}
			if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the folder this journal made is still there: %v", err)
			}
			if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("the runtime lock is still there: %v", err)
			}
			if w.coord.Owns(access.KindRepository, dir) {
				t.Fatal("the claim of a rolled-back create is held")
			}
			if n := len(w.audit("", "recovered")); n != 1 {
				t.Fatalf("recovered audit rows: %d", n)
			}
		})
	}
}

// A recovery claims its target path's runtime lock first; a lock another process
// holds refuses it and the row stays as it is (lifecycle-operation, "Startup
// recovery by kind"; legacy lifecycle_operation.go:540-542, 620-657).
func TestRecoveryRefusesWhileAnotherProcessHoldsTheTargetLock(t *testing.T) {
	w := newWorld(t)
	dir := filepath.Join(w.root, "crash")
	if err := w.svc.CrashCreate(w.dl(), ops.Request{RequestID: "crash", Actor: "server:test"}, ops.CreateSpec{Name: "Crash", Directory: "crash"}, 1, false); err != nil {
		t.Fatal(err)
	}
	w.restart()
	foreign, err := hostfs.TryLock(filepath.Join(dir, ".lumiliorepo.lock"), true, epoch)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Recover(w.dl()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if j := w.journal("crash"); j == nil || j.Status != storage.StatusRunning {
		t.Fatalf("a recovery over a foreign lock settled the row: %+v", j)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("the folder was touched: %v", err)
	}
	// A retry of the key is refused the same way: the journal is not decided.
	if _, err := w.svc.CreateRepository(w.dl(), ops.Request{RequestID: "crash", Actor: "server:test"}, ops.CreateSpec{Name: "Crash", Directory: "crash"}); err == nil {
		t.Fatal("a create over a held target succeeded")
	}
	foreign.Release()
	if err := w.svc.Recover(w.dl()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if j := w.journal("crash"); j == nil || j.Status != storage.StatusRolledBack {
		t.Fatalf("after the lock is free: %+v", j)
	}
}

// The candidates resolve the Host Owner first: without one the command is a 400
// before any assessment or audit (legacy: api/storage/candidates.go:79-82, 106-109, 123-132).
func TestCandidatesResolveTheHostOwnerFirst(t *testing.T) {
	w := newWorld(t)
	w.looseTree(filepath.Join(w.root, "stranger"), id.Nth(4100), "Stranger")
	if _, err := w.svc.OpenCandidate(w.dl(), req("o1"), "stranger", ops.Consent{}); !errors.Is(err, ops.ErrNoHostOwner) || !strings.Contains(err.Error(), "Host Owner is unavailable") {
		t.Fatalf("open: %v", err)
	}
	if _, err := w.svc.ResolveCandidate(w.dl(), req("o2"), "stranger", "add_separate", ops.Consent{}); !errors.Is(err, ops.ErrNoHostOwner) {
		t.Fatalf("resolve: %v", err)
	}
	// A directory name the portable rule refuses is the open's first answer.
	if _, err := w.svc.OpenCandidate(w.dl(), req("o3"), "../x", ops.Consent{}); !errors.Is(err, ops.ErrInvalidDirectory) {
		t.Fatalf("invalid name: %v", err)
	}
	if n := len(w.audit("", "")); n != 0 || w.journal("o1") != nil || w.journal("o2") != nil {
		t.Fatalf("an audit or a journal before the owner: %d", n)
	}
}

// A failed Host Owner read is a HostOwnerError carrying the fault, answered
// before anything else is read or written: the candidates' and the create's
// (legacy: api/storage/candidates.go:79-82, :101-104; repositories.go:93-96,
// where the read precedes the Location's resolution in CreateRepository).
func TestHostOwnerReadFaultComesFirst(t *testing.T) {
	w := newWorld(t)
	w.looseTree(filepath.Join(w.root, "stranger"), id.Nth(4100), "Stranger")
	fault := errors.New("catalog read failed")
	w.cat.hostOwnerErr = fault
	before := w.cat.writes
	isFault := func(err error) bool {
		var owner *ops.HostOwnerError
		return errors.As(err, &owner) && errors.Is(owner.Err, fault) && err.Error() == fault.Error()
	}
	if _, err := w.svc.OpenCandidate(w.dl(), req("h1"), "stranger", ops.Consent{}); !isFault(err) {
		t.Fatalf("open: %v", err)
	}
	if _, err := w.svc.ResolveCandidate(w.dl(), req("h2"), "stranger", "add_separate", ops.Consent{}); !isFault(err) {
		t.Fatalf("resolve: %v", err)
	}
	// An unknown Location would refuse the create, but the owner is read first.
	if _, err := w.svc.CreateRepository(w.dl(), req("h3"), ops.CreateSpec{Name: "X", Directory: "x", Location: id.Nth(9999)}); !isFault(err) {
		t.Fatalf("create: %v", err)
	}
	if w.cat.writes != before || len(w.audit("", "")) != 0 || w.journal("h1") != nil || w.journal("h2") != nil || w.journal("h3") != nil {
		t.Fatalf("a write before the owner: %d", w.cat.writes-before)
	}
	// No Host Owner is a HostOwnerError on the candidates too.
	w.cat.hostOwnerErr = nil
	var owner *ops.HostOwnerError
	if _, err := w.svc.OpenCandidate(w.dl(), req("h4"), "stranger", ops.Consent{}); !errors.As(err, &owner) || !errors.Is(owner.Err, ops.ErrNoHostOwner) {
		t.Fatalf("open without an owner: %v", err)
	}
}

// operations lists the journal rows that have an audit event, oldest first
// (a settled row has one).
func (w *world) operations() []storage.OperationRow {
	w.t.Helper()
	var out []storage.OperationRow
	seen := map[string]bool{}
	events := w.audit("", "")
	for i := len(events) - 1; i >= 0; i-- {
		opID := events[i].OperationID
		if opID == "" || seen[opID] {
			continue
		}
		seen[opID] = true
		f, err := catalogtest.Read(w.t, w.d, storagestore.Operations{}.ByID(opID))
		if err != nil {
			w.t.Fatal(err)
		}
		out = append(out, f.Row)
	}
	return out
}

// moveForReconnect moves the Repository's tree and reconciles it offline.
func moveForReconnect(t *testing.T, w *world) string {
	t.Helper()
	moved := filepath.Join(w.root, "moved")
	if err := os.Rename(w.oneDir, moved); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Reconcile(w.dl()); err != nil {
		t.Fatal(err)
	}
	return moved
}

// The reconnect's audit carries the risk confirmation and is written with the
// cutover (legacy: repo_reconnect.go:387-397).
func TestReconnectAuditsTheRiskConfirmation(t *testing.T) {
	w := newWorld(t)
	moved := moveForReconnect(t, w)
	if _, err := w.svc.ReconnectRepository(w.dl(), req("rc"), w.one, ops.ReconnectDest{Location: w.loc, Path: moved, RiskConfirmation: true}); err != nil {
		t.Fatal(err)
	}
	got := w.audit("update_repository_location", "succeeded")
	if len(got) != 1 || !strings.Contains(string(got[0].DetailsJSON), `"risk_confirmation":true`) {
		t.Fatalf("audit %+v", got)
	}
}

// An audit that cannot be written fails the cutover: nothing moves.
func TestReconnectFailsWhenItsAuditCannotBeWritten(t *testing.T) {
	w := newWorld(t)
	moved := moveForReconnect(t, w)
	bad := ops.Request{RequestID: "rc", Actor: strings.Repeat("a", 201)} // an actor the audit refuses
	if _, err := w.svc.ReconnectRepository(w.dl(), bad, w.one, ops.ReconnectDest{Location: w.loc, Path: moved}); err == nil {
		t.Fatal("a reconnect whose audit failed succeeded")
	}
	if got := w.repo(w.one).Path; got != w.oneDir {
		t.Fatalf("the row moved to %s", got)
	}
	if n := len(w.audit("update_repository_location", "")); n != 0 {
		t.Fatalf("%d audit rows", n)
	}
}

// A retry of a reconnect whose row is still running is recovered and answered,
// never re-admitted (amendment 046).
func TestReconnectRetryOfARunningRow(t *testing.T) {
	t.Run("the cutover landed", func(t *testing.T) {
		w := newWorld(t)
		moved := moveForReconnect(t, w)
		stop := errors.New("process died")
		w.cat.writes = 0
		w.cat.failWrite = func(n int) error {
			if n >= 7 { // 1 begin, 2 save, 3 maintenance, 4 advance, 5 cutover, 6 end maintenance, 7 advance
				return stop
			}
			return nil
		}
		dest := ops.ReconnectDest{Location: w.loc, Path: moved}
		if _, err := w.svc.ReconnectRepository(w.dl(), req("rc"), w.one, dest); err == nil {
			t.Fatal("reconnect succeeded")
		}
		w.cat.failWrite = nil
		if j := w.journal("rc"); j == nil || j.Status != storage.StatusRunning {
			t.Fatalf("running row: %+v", j)
		}
		got, err := w.svc.ReconnectRepository(w.dl(), req("rc"), w.one, dest)
		if err != nil || !got.Receipt.Replayed || got.Receipt.Status != "completed" || got.Repository.Path != moved || got.Repository.Reachability != storage.ReachActive {
			t.Fatalf("retry %+v %v", got, err)
		}
	})
	t.Run("the cutover did not land", func(t *testing.T) {
		w := newWorld(t)
		moved := moveForReconnect(t, w)
		stop := errors.New("process died")
		w.cat.writes = 0
		w.cat.failWrite = func(n int) error {
			if n >= 5 {
				return stop
			}
			return nil
		}
		dest := ops.ReconnectDest{Location: w.loc, Path: moved}
		if _, err := w.svc.ReconnectRepository(w.dl(), req("rc"), w.one, dest); err == nil {
			t.Fatal("reconnect succeeded")
		}
		w.cat.failWrite = nil
		if _, err := w.svc.ReconnectRepository(w.dl(), req("rc"), w.one, dest); !errors.Is(err, ops.ErrLifecycleOperationFailed) {
			t.Fatalf("retry: %v", err)
		}
		if j := w.journal("rc"); j == nil || j.Status != storage.StatusRolledBack {
			t.Fatalf("row %+v", j)
		}
	})
}

// The startup commands of the default are journaled under a request id that
// names the attempt (DESIGN 8.2 step 4; amendments 081, 082).
func TestBootstrapRegistersTheDefaultUnderAJournal(t *testing.T) {
	w := bareWorld(t)
	if err := w.svc.Claim(w.dl()); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Recover(w.dl()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	def, err := catalogtest.Read(t, w.d, storagestore.Locations{}.Default())
	if err != nil || !def.Found || def.Location.Path != w.root {
		t.Fatalf("default %+v %v", def, err)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(w.root); rd.State != repofs.MarkerValid || rd.Marker.ID() != def.Location.ID {
		t.Fatalf("root marker %s", rd.State)
	}
	// The legacy name, exactly: the web client and the recordings show it.
	if def.Location.Name != "Default storage" {
		t.Fatalf("location name %q", def.Location.Name)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(w.root); rd.Marker.Name() != "Default storage" {
		t.Fatalf("marker name %q", rd.Marker.Name())
	}
	rows := w.operations()
	if len(rows) != 1 || rows[0].Kind != storage.KindCreateStorageLocation || rows[0].Status != storage.StatusCompleted || !strings.HasPrefix(rows[0].RequestID, "ensure-default:") {
		t.Fatalf("journal %+v", rows)
	}
	// A second start finds the registered default at its path and writes nothing new.
	w.restart()
	if err := w.svc.Recover(w.dl()); err != nil {
		t.Fatalf("second start: %v", err)
	}
	if rows = w.operations(); len(rows) != 1 {
		t.Fatalf("a second start journaled %d rows", len(rows))
	}
}

// The crash between ReplaceUnusedDefault and WriteRootMarker is recovered by
// the next start: the marker is written, the row stays, the journal completes.
func TestBootstrapCrashBetweenTheReplacementAndTheRootMarkerRecovers(t *testing.T) {
	w := buildWorld(t, false) // a default nothing uses
	fresh := tempDir(t)
	if err := os.Chmod(fresh, 0o755); err != nil {
		t.Fatal(err)
	}
	w.defaultPath = fresh
	w.restart()
	lid, err := w.svc.CrashFreshDefault(w.dl(), fresh)
	if err != nil {
		t.Fatal(err)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(fresh); rd.State == repofs.MarkerValid {
		t.Fatal("the crash left a marker")
	}
	if w.incomplete() != 1 {
		t.Fatalf("%d running rows", w.incomplete())
	}
	w.restart()
	if err := w.svc.Claim(w.dl()); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Recover(w.dl()); err != nil {
		t.Fatalf("recover: %v", err)
	}
	if w.incomplete() != 0 {
		t.Fatalf("%d rows left", w.incomplete())
	}
	def, err := catalogtest.Read(t, w.d, storagestore.Locations{}.Default())
	if err != nil || !def.Found || def.Location.ID != lid || def.Location.Path != fresh {
		t.Fatalf("default %+v %v", def, err)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(fresh); rd.State != repofs.MarkerValid || rd.Marker.ID() != lid {
		t.Fatalf("root marker %s", rd.State)
	}
	old, _ := catalogtest.Read(t, w.d, storagestore.Locations{}.ByID(w.loc))
	if old.Found {
		t.Fatal("the unused default is still registered")
	}
}

// A journal of a startup command that recovery cannot decide refuses the
// bootstrap on its target: the default is not changed again.
func TestBootstrapIsRefusedByAnUndecidedJournal(t *testing.T) {
	w := buildWorld(t, false)
	if err := w.svc.JournalStartup(w.dl(), storage.KindSwitchDefaultStorage, w.loc, "/nowhere/new", "/nowhere/old"); err != nil {
		t.Fatal(err)
	}
	fresh := tempDir(t)
	if err := os.Chmod(fresh, 0o755); err != nil {
		t.Fatal(err)
	}
	w.defaultPath = fresh
	w.restart()
	err := w.svc.Recover(w.dl())
	if !errors.Is(err, ops.ErrDefaultUnavailable) || !errors.Is(err, ops.ErrLifecycleRecoveryRequired) {
		t.Fatalf("bootstrap over an undecided journal: %v", err)
	}
	if w.incomplete() != 1 {
		t.Fatalf("%d running rows", w.incomplete())
	}
	def, _ := catalogtest.Read(t, w.d, storagestore.Locations{}.Default())
	if !def.Found || def.Location.ID != w.loc || def.Location.Path != w.root {
		t.Fatalf("the default changed: %+v", def)
	}
}

// A registered default with a Primary and a changed, marker-less storage.path
// refuses the bootstrap before the journal begins (INV-03, amendment 455): no
// journal row, no claim and no directory at the new path.
func TestBootstrapRefusesAFreshDefaultOverAPrimary(t *testing.T) {
	w := buildWorld(t, true)
	fresh := tempDir(t) // an existing, marker-less folder: the configured path changed
	if err := os.Chmod(fresh, 0o755); err != nil {
		t.Fatal(err)
	}
	w.defaultPath = fresh
	w.restart()
	before := len(w.operations())
	err := w.svc.Recover(w.dl())
	if !errors.Is(err, ops.ErrDefaultMigrationRejected) || !errors.Is(err, storage.ErrPrimaryRepositoryExists) {
		t.Fatalf("bootstrap: %v", err)
	}
	if n := len(w.operations()); n != before {
		t.Fatalf("journal rows %d, were %d", n, before)
	}
	if ents, err := os.ReadDir(fresh); err != nil || len(ents) != 0 {
		// A claim of the path would leave its lock file here even after the
		// claim is undone, so this also shows no claim was attempted.
		t.Fatalf("the new path was written to: %v, %v", ents, err)
	}
	def, _ := catalogtest.Read(t, w.d, storagestore.Locations{}.Default())
	if !def.Found || def.Location.ID != w.loc || def.Location.Path != w.root {
		t.Fatalf("the default changed: %+v", def)
	}
}

// Before there is a Primary the default follows storage.path to any folder: back
// to one it was at, and to the root of a library from before, each with the
// identity its marker carries.
func TestBootstrapReplacesAnUnusedDefaultByAMarkedFolder(t *testing.T) {
	w := buildWorld(t, false)
	first := w.root
	at := func(dir string, want id.ID) id.ID {
		t.Helper()
		w.defaultPath = dir
		w.restart()
		if err := w.start(); err != nil {
			t.Fatalf("start at %s: %v", dir, err)
		}
		def, err := catalogtest.Read(t, w.d, storagestore.Locations{}.Default())
		if err != nil || !def.Found || def.Location.Path != dir || (!want.IsZero() && def.Location.ID != want) {
			t.Fatalf("default %+v %v", def, err)
		}
		if rd := w.fs.Lifecycle.ReadRootMarker(dir); rd.State != repofs.MarkerValid || rd.Marker.ID() != def.Location.ID {
			t.Fatalf("root marker %s", rd.State)
		}
		return def.Location.ID
	}
	folder := func() string {
		dir := tempDir(t)
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	at(folder(), id.ID{})
	at(first, w.loc)

	library, lid := folder(), id.Nth(7001)
	rm, err := repofs.NewRootMarker(lid, "My library", epoch)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRootMarker(library, rm); err != nil {
		t.Fatal(err)
	}
	w.looseTree(filepath.Join(library, "primary"), id.Nth(7002), "Primary")
	at(library, lid)
	if got := w.location(lid).Name; got != "My library" {
		t.Fatalf("name %q", got)
	}
}

// A marked folder is refused while something uses the default, when its
// Location is registered already, and when it is a Repository.
func TestBootstrapRefusesAMarkedFolder(t *testing.T) {
	cases := map[string]struct {
		primary bool
		folder  func(w *world) string
		want    []error
	}{
		"over a Primary": {true, func(w *world) string {
			dir := tempDir(t)
			rm, err := repofs.NewRootMarker(id.Nth(7001), "Other", epoch)
			if err != nil {
				t.Fatal(err)
			}
			if err := w.fs.Lifecycle.WriteRootMarker(dir, rm); err != nil {
				t.Fatal(err)
			}
			return dir
		}, []error{ops.ErrDefaultMigrationRejected, storage.ErrPrimaryRepositoryExists}},
		"a registered Location": {false, func(w *world) string { return w.addExternal(id.Nth(3001), "Elsewhere") },
			[]error{ops.ErrDefaultMigrationRejected, storage.ErrStorageLocationExists}},
		"a Repository": {false, func(w *world) string {
			dir := filepath.Join(tempDir(t), "primary")
			w.looseTree(dir, id.Nth(7002), "Primary")
			return dir
		}, []error{ops.ErrDefaultUnavailable}},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			w := buildWorld(t, c.primary)
			w.defaultPath = c.folder(w)
			w.restart()
			before := len(w.operations())
			err := w.start()
			for _, want := range c.want {
				if !errors.Is(err, want) {
					t.Fatalf("start: %v, want %v", err, want)
				}
			}
			if n := len(w.operations()); n != before {
				t.Fatalf("journal rows %d, were %d", n, before)
			}
			if def, _ := catalogtest.Read(t, w.d, storagestore.Locations{}.Default()); !def.Found || def.Location.ID != w.loc || def.Location.Path != w.root {
				t.Fatalf("the default changed: %+v", def)
			}
		})
	}
}
