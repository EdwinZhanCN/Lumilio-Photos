package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// testHostCatalog is the host actions' HostCatalog over catalogtest's real
// catalog: each method runs the store function the production catalog runs.
type testHostCatalog struct {
	t *testing.T
	d *catalogtest.DB
	// failAdd refuses the add of a Storage Location: a process that died
	// between the root marker and the row.
	failAdd error
	// onAdmit, when set, runs inside each AdmitExternalLocation before the
	// store answers: the probe of what is on disk when the add-external cell
	// is stepped (amendment 535).
	onAdmit func(p storagestore.NewLocation)
	admits  int
}

var _ ops.HostCatalog = (*testHostCatalog)(nil)

var hostStore = storagestore.HostActions{}

func (c *testHostCatalog) HostAction(_ *catalog.Reader, _ wait.Deadline, actionID string, at time.Time) (storagestore.ActionFound, error) {
	return catalogtest.Read(c.t, c.d, hostStore.ByID(actionID, at))
}
func (c *testHostCatalog) HostActionsForActor(_ *catalog.Reader, _ wait.Deadline, userID int64, at time.Time) ([]storage.HostAction, error) {
	return catalogtest.Read(c.t, c.d, hostStore.ListForActor(userID, at))
}
func (c *testHostCatalog) HostActionsPending(_ *catalog.Reader, _ wait.Deadline, at time.Time) ([]storage.HostAction, error) {
	return catalogtest.Read(c.t, c.d, hostStore.ListPending(at))
}
func (c *testHostCatalog) HostActionNames(_ *catalog.Reader, _ wait.Deadline, a storage.HostAction) (compose.HostActionNames, error) {
	return catalogtest.Read(c.t, c.d, compose.NamesOfHostAction(a))
}
func (c *testHostCatalog) CreateHostAction(_ ops.Lane, _ wait.Deadline, in storage.HostActionCreate, nonce string) (storagestore.Created, error) {
	return catalogtest.Write(c.t, c.d, hostStore.Create(in, nonce))
}
func (c *testHostCatalog) BindHostActionVersion(_ ops.Lane, _ wait.Deadline, actionID, nonce string, version uint64) (storage.HostAction, error) {
	return catalogtest.Write(c.t, c.d, hostStore.BindVersion(actionID, nonce, version))
}
func (c *testHostCatalog) ClaimHostAction(_ ops.Lane, _ wait.Deadline, cl storagestore.Claim) (storagestore.Claimed, error) {
	return catalogtest.Write(c.t, c.d, hostStore.Claim(cl))
}
func (c *testHostCatalog) ResolveHostAction(_ ops.Lane, _ wait.Deadline, actionID string, by storage.HostCaller, r storage.Resolution, acked []string) (storage.HostAction, error) {
	return catalogtest.Write(c.t, c.d, hostStore.Resolve(actionID, by, r, acked))
}
func (c *testHostCatalog) StopHostAction(_ ops.Lane, dl wait.Deadline, actionID, path string, cf storage.HostActionConflict) (storage.HostAction, error) {
	if err := dl.Err(); err != nil {
		return storage.HostAction{}, err
	}
	return catalogtest.Write(c.t, c.d, hostStore.StopForDecision(actionID, path, cf))
}
func (c *testHostCatalog) FinishHostAction(_ ops.Lane, dl wait.Deadline, actionID string, ok bool, r *storage.HostActionResult, code, msg string) (storage.HostAction, error) {
	if err := dl.Err(); err != nil {
		return storage.HostAction{}, err
	}
	return catalogtest.Write(c.t, c.d, hostStore.Finish(actionID, ok, r, code, msg))
}
func (c *testHostCatalog) CancelHostAction(_ ops.Lane, _ wait.Deadline, actionID string, by storage.HostCaller) (storage.HostAction, error) {
	return catalogtest.Write(c.t, c.d, hostStore.Cancel(actionID, by))
}
func (c *testHostCatalog) RecoverInterruptedHostActions(ops.Lane, wait.Deadline) (int64, error) {
	return catalogtest.Write(c.t, c.d, hostStore.RecoverInterrupted())
}
func (c *testHostCatalog) ExpirePendingHostActions(ops.Lane, wait.Deadline) (int64, error) {
	return catalogtest.Write(c.t, c.d, hostStore.ExpirePending())
}
func (c *testHostCatalog) AdmitExternalLocation(_ *catalog.Reader, _ wait.Deadline, p storagestore.NewLocation) (storagestore.LocationFound, error) {
	c.admits++
	if c.onAdmit != nil {
		c.onAdmit(p)
	}
	return catalogtest.Read(c.t, c.d, locs.AdmitExternal(p))
}
func (c *testHostCatalog) AddExternalLocation(_ ops.Lane, _ wait.Deadline, p storagestore.NewLocation) (storagestore.Registered, error) {
	if c.failAdd != nil {
		return storagestore.Registered{}, c.failAdd
	}
	return catalogtest.Write(c.t, c.d, locs.AddExternal(p))
}

// hosts makes the host actions over the world's current service, with the
// recoverer registered as the wiring does; native says a Desktop manages the server.
func (w *world) hosts(native bool) (*ops.Hosts, *testHostCatalog) {
	w.t.Helper()
	cat := &testHostCatalog{t: w.t, d: w.d}
	if native {
		// The one user is the Host Owner and the administrator who asks for tasks;
		// a second try is refused by the unique name and changes nothing.
		_, _ = catalogtest.Write(w.t, w.d, authstore.Users{}.Register(authstore.Registration{Username: "root", PasswordHash: "x", UserHandle: []byte{1}}))
	}
	h := ops.NewHosts(w.svc, cat, native)
	w.svc.RegisterRecoverer(storage.KindReconnectStorage, h.RecoverLocationReconnect)
	return h, cat
}

// advance moves the generation's clock and the catalog's together.
func (w *world) advance(d time.Duration) {
	w.clk.Advance(d)
	w.d.SetNow(w.clk.Now())
}

// externalWithChild registers an external Storage Location at a folder with one
// Repository in it.
func (w *world) externalWithChild(lid, rid id.ID, name string) (root, child string) {
	w.t.Helper()
	root = w.addExternal(lid, name)
	child = filepath.Join(root, "kid")
	w.addChild(lid, rid, child, "Kid")
	return root, child
}

// addChild makes a Repository's tree at dir and registers it in Location lid.
func (w *world) addChild(lid, rid id.ID, dir, name string) {
	w.t.Helper()
	w.looseTree(dir, rid, name)
	rules, err := w.fs.Lifecycle.QualifyVolume(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	m := w.fs.Lifecycle.ReadRepoMarker(dir).Marker
	p := storagestore.NewRepository{
		ID: rid, Name: name, Path: dir, Location: lid, Rules: storage.VolumeRules{Case: string(rules.Case), Norm: string(rules.Norm)},
		Config: ops.ConfigJSON(m), Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
	}
	if _, err := catalogtest.Write(w.t, w.d, storagestore.Repositories{}.Create(p)); err != nil {
		w.t.Fatal(err)
	}
}

// locations is every registered Storage Location.
func (w *world) locations() []storage.Location {
	w.t.Helper()
	ls, err := catalogtest.Read(w.t, w.d, storagestore.Locations{}.List())
	if err != nil {
		w.t.Fatal(err)
	}
	return ls
}

// moved renames a folder as a user does when a drive is remounted elsewhere,
// into a synchronised folder, which is a risk.
func (w *world) moved(from string) string {
	w.t.Helper()
	to := filepath.Join(tempDir(w.t), "Dropbox", "moved")
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.Rename(from, to); err != nil {
		w.t.Fatal(err)
	}
	return to
}

// folder is a directory a user picks: in a synchronised folder, which is a
// risk, and not empty, so it is not taken for the mount point of a container
// volume.
func (w *world) folder(name string) string {
	w.t.Helper()
	dir := filepath.Join(tempDir(w.t), "Dropbox", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644); err != nil {
		w.t.Fatal(err)
	}
	return dir
}

var (
	extLoc = id.Nth(3001)
	extKid = id.Nth(3002)
)

// ---- the Location reconnect

func TestReconnectLocationMovesTheLocationAndItsChildren(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	root, _ := w.externalWithChild(extLoc, extKid, "Archive")
	_ = root
	newRoot := w.moved(root)
	got, err := h.ReconnectLocation(w.dl(), req("rl-1"), extLoc, newRoot)
	if err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if got.Path != newRoot || got.Status != storage.LocationStatusActive || got.Kind != storage.LocationKindExternal {
		t.Fatalf("location %+v", got)
	}
	if r := w.repo(extKid); r.Path != filepath.Join(newRoot, "kid") || r.Reachability != storage.ReachActive || r.Activity != storage.ActivityIdle {
		t.Fatalf("child %+v", r)
	}
	if len(w.cat.moves) != 1 || w.cat.moves[0].Default || len(w.cat.moves[0].Children) != 1 {
		t.Fatalf("the cutover: %+v", w.cat.moves)
	}
	row := w.journal("rl-1")
	if row == nil || row.Kind != storage.KindReconnectStorage || row.Status != storage.StatusCompleted || row.TargetType != "storage_location" || row.TargetID != extLoc.String() {
		t.Fatalf("journal %+v", row)
	}
	if w.incomplete() != 0 {
		t.Fatal("a row is left running")
	}
	// The old Location reconnect wrote no journal phase (DESIGN 11): its audit
	// says "prepared".
	if evs := w.audit(storage.KindReconnectStorage, storage.AuditResultSucceeded); len(evs) != 1 || !strings.Contains(string(evs[0].DetailsJSON), `"journal_phase":"prepared"`) {
		t.Fatalf("audit %+v", evs)
	}
	// A retry of the request id is its answer: nothing moves twice.
	again, err := h.ReconnectLocation(w.dl(), req("rl-1"), extLoc, newRoot)
	if err != nil || again.Path != newRoot || len(w.cat.moves) != 1 {
		t.Fatalf("replay: %+v %v (%d cutovers)", again, err, len(w.cat.moves))
	}
	// The same key under another path is another request.
	if _, err := h.ReconnectLocation(w.dl(), req("rl-1"), extLoc, w.folder("other")); !errors.Is(err, storage.ErrLifecycleRequestConflict) {
		t.Fatalf("reused key: %v", err)
	}
}

func TestReconnectLocationRefusals(t *testing.T) {
	t.Run("a foreign root marker", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, child := w.externalWithChild(extLoc, extKid, "Archive")
		other := w.addExternal(id.Nth(3099), "Other")
		if err := os.RemoveAll(root); err != nil {
			t.Fatal(err)
		}
		_, err := h.ReconnectLocation(w.dl(), req("rl-foreign"), extLoc, other)
		if !errors.Is(err, ops.ErrRepositoryIDMismatch) || !errors.Is(err, ops.ErrStorageLocationInvalid) {
			t.Fatalf("reconnect: %v", err)
		}
		if l := w.location(extLoc); l.Path != root || l.Status != storage.LocationStatusActive {
			t.Fatalf("location %+v", l)
		}
		if r := w.repo(extKid); r.Path != child {
			t.Fatalf("child %+v", r)
		}
		if row := w.journal("rl-foreign"); row == nil || row.Status != storage.StatusRolledBack || w.incomplete() != 0 {
			t.Fatalf("journal %+v", row)
		}
		if w.cat.entered != 0 {
			t.Fatal("the maintenance was entered for a refusal")
		}
	})
	t.Run("the original is still online", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		copied := filepath.Join(tempDir(t), "copy")
		w.copyTree(root, copied)
		_, err := h.ReconnectLocation(w.dl(), req("rl-online"), extLoc, copied)
		if !errors.Is(err, ops.ErrStorageLocationOriginalOnline) {
			t.Fatalf("reconnect: %v", err)
		}
		if l := w.location(extLoc); l.Path != root {
			t.Fatalf("location %+v", l)
		}
		if w.journal("rl-online") != nil {
			t.Fatal("the policy refusal is before the journal")
		}
	})
	t.Run("a child whose marker is another id", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		newRoot := w.moved(root)
		dir := filepath.Join(newRoot, "kid")
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
		w.looseTree(dir, id.Nth(9998), "Impostor")
		if _, err := h.ReconnectLocation(w.dl(), req("rl-kid"), extLoc, newRoot); !errors.Is(err, ops.ErrRepositoryIDMismatch) {
			t.Fatalf("reconnect: %v", err)
		}
		if l := w.location(extLoc); l.Path != root {
			t.Fatalf("location %+v", l)
		}
	})
	t.Run("a child whose marker is missing", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		newRoot := w.moved(root)
		if err := os.Remove(filepath.Join(newRoot, "kid", repofs.RepoMarkerName)); err != nil {
			t.Fatal(err)
		}
		_, err := h.ReconnectLocation(w.dl(), req("rl-nomarker"), extLoc, newRoot)
		if !errors.Is(err, ops.ErrRepositoryIDMismatch) || !errors.Is(err, ops.ErrStorageLocationInvalid) {
			t.Fatalf("reconnect: %v", err)
		}
		if l := w.location(extLoc); l.Path != root || w.cat.entered != 0 {
			t.Fatalf("location %+v", l)
		}
	})
	t.Run("a child volume with other name rules", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, child := w.externalWithChild(extLoc, extKid, "Archive")
		// The only writer of a Repository's rules is a cutover in maintenance.
		other := storage.VolumeRules{Case: "insensitive", Norm: "none"}
		if w.repo(extKid).Rules == other {
			other.Case = "sensitive"
		}
		cut := storagestore.Cutover{Path: child, Location: extLoc, Rules: &other}
		for _, step := range []db.Write[storagestore.Repo]{
			storagestore.Repositories{}.BeginMaintenance(extKid), storagestore.Repositories{}.CutOver(extKid, cut),
			storagestore.Repositories{}.EndMaintenance(extKid, storage.ReachActive, storagestore.EndByCommand),
		} {
			if _, err := catalogtest.Write(t, w.d, step); err != nil {
				t.Fatal(err)
			}
		}
		newRoot := w.moved(root)
		if _, err := h.ReconnectLocation(w.dl(), req("rl-rules"), extLoc, newRoot); !errors.Is(err, storage.ErrVolumeUnqualified) {
			t.Fatalf("reconnect: %v", err)
		}
		if l := w.location(extLoc); l.Path != root || w.cat.entered != 0 {
			t.Fatalf("location %+v", l)
		}
	})
	t.Run("the default Storage Location", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		newRoot := w.moved(w.root)
		_, err := h.ReconnectLocation(w.dl(), req("rl-default"), w.loc, newRoot)
		var u *policy.Unavailable
		if !errors.As(err, &u) || u.Action != policy.ActionReconnect || len(u.Blockers) == 0 || u.Blockers[0] != policy.BlockerDefaultProtected {
			t.Fatalf("reconnect: %v", err)
		}
	})
	t.Run("another Repository at a child's new path", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		newRoot := w.moved(root)
		w.addExternal(id.Nth(3003), "Elsewhere")
		p := storagestore.NewRepository{
			ID: id.Nth(2500), Name: "Squatter", Path: filepath.Join(newRoot, "kid"), Location: id.Nth(3003),
			Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"}, Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}
		if _, err := catalogtest.Write(t, w.d, storagestore.Repositories{}.Create(p)); err != nil {
			t.Fatal(err)
		}
		if _, err := h.ReconnectLocation(w.dl(), req("rl-squat"), extLoc, newRoot); !errors.Is(err, storage.ErrRepositoryExistsAtPath) {
			t.Fatalf("reconnect: %v", err)
		}
		if l := w.location(extLoc); l.Path != root || w.cat.entered != 0 {
			t.Fatalf("location %+v", l)
		}
	})
}

func TestReconnectLocationCrashPoints(t *testing.T) {
	dead := errors.New("process died")
	t.Run("after the maintenance recovery replays", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		newRoot := w.moved(root)
		w.cat.failWrite = func(int) error {
			if len(w.cat.moves) >= 1 {
				return dead
			}
			return nil
		}
		if _, err := h.ReconnectLocation(w.dl(), req("rl-crash"), extLoc, newRoot); err == nil {
			t.Fatal("the reconnect survived")
		}
		if l := w.location(extLoc); l.Status != storage.LocationStatusMaintenance || l.Path != root {
			t.Fatalf("location %+v", l)
		}
		w.cat.failWrite = nil
		w.restart()
		w.hosts(false)
		if err := w.start(); err != nil {
			t.Fatalf("recovery: %v", err)
		}
		if l := w.location(extLoc); l.Path != newRoot || l.Status != storage.LocationStatusActive {
			t.Fatalf("location %+v", l)
		}
		if r := w.repo(extKid); r.Path != filepath.Join(newRoot, "kid") || r.Reachability != storage.ReachActive {
			t.Fatalf("child %+v", r)
		}
		if row := w.journal("rl-crash"); row.Status != storage.StatusCompleted || w.incomplete() != 0 {
			t.Fatalf("journal %+v", row)
		}
	})
	t.Run("after the cutover recovery finishes", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		newRoot := w.moved(root)
		armed := false
		w.cat.failWrite = func(int) error {
			if len(w.cat.moves) >= 1 {
				if !armed {
					armed = true
					return nil
				}
				return dead
			}
			return nil
		}
		if _, err := h.ReconnectLocation(w.dl(), req("rl-crash2"), extLoc, newRoot); err == nil {
			t.Fatal("the reconnect survived")
		}
		if l := w.location(extLoc); l.Path != newRoot {
			t.Fatalf("the cutover did not commit: %+v", l)
		}
		w.cat.failWrite = nil
		before := len(w.cat.moves)
		w.restart()
		w.hosts(false)
		if err := w.start(); err != nil {
			t.Fatalf("recovery: %v", err)
		}
		if len(w.cat.moves) != before {
			t.Fatal("the recovery replayed a committed cutover")
		}
		if row := w.journal("rl-crash2"); row.Status != storage.StatusCompleted {
			t.Fatalf("journal %+v", row)
		}
	})
	t.Run("a row without its recoverer stays", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		newRoot := w.moved(root)
		w.cat.failWrite = func(int) error {
			if len(w.cat.moves) >= 1 {
				return dead
			}
			return nil
		}
		_, _ = h.ReconnectLocation(w.dl(), req("rl-nor"), extLoc, newRoot)
		w.cat.failWrite = nil
		w.restart() // no recoverer is registered on the new service
		if err := w.start(); err != nil {
			t.Fatalf("start: %v", err)
		}
		if w.incomplete() != 1 {
			t.Fatalf("%d running rows", w.incomplete())
		}
	})
	t.Run("the new root's marker is gone", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		newRoot := w.moved(root)
		w.cat.failWrite = func(int) error {
			if len(w.cat.moves) >= 1 {
				return dead
			}
			return nil
		}
		_, _ = h.ReconnectLocation(w.dl(), req("rl-nomark"), extLoc, newRoot)
		w.cat.failWrite = nil
		if err := w.fs.Lifecycle.RemoveRootMarker(newRoot); err != nil {
			t.Fatal(err)
		}
		w.restart()
		w.hosts(false)
		if err := w.start(); err != nil {
			t.Fatalf("start: %v", err)
		}
		if w.incomplete() != 1 {
			t.Fatalf("%d running rows", w.incomplete())
		}
		if l := w.location(extLoc); l.Status != storage.LocationStatusMaintenance || l.Path != root {
			t.Fatalf("nothing is released while the marker is missing: %+v", l)
		}
	})
}

// An undo-pending reconnect row with the Location at the old path is settled by
// the recoverer as U12 decides it: rolled back (amendment 481).
func TestReconnectLocationUndoPendingRowIsRolledBack(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	root, _ := w.externalWithChild(extLoc, extKid, "Archive")
	newRoot := w.moved(root)
	// A refused relocation whose undo failed: the claim could not be given back.
	row := w.undoPendingReconnect(extLoc, root, newRoot)
	_ = h
	w.restart()
	w.hosts(false)
	if err := w.start(); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	got := w.journal(row.RequestID)
	if got == nil || got.Status != storage.StatusRolledBack || got.Phase != storage.PhaseFailed {
		t.Fatalf("journal %+v", got)
	}
	if l := w.location(extLoc); l.Path != root || l.Status != storage.LocationStatusActive {
		t.Fatalf("location %+v", l)
	}
}

// undoPendingReconnect writes the row a reconnect leaves when the undo of its
// claim failed: `failed / rollback_required` with `filesystem_applied` kept.
func (w *world) undoPendingReconnect(lid id.ID, oldPath, newPath string) storage.OperationRow {
	w.t.Helper()
	p := []byte(`{"storage_location_id":"` + lid.String() + `","old_path":` + strconv.Quote(oldPath) + `,"new_path":` + strconv.Quote(newPath) + `}`)
	began, err := w.cat.BeginOperation(ops.Foreground, w.dl(), storagestore.BeginRequest{
		RequestID: "rl-undo", Kind: storage.KindReconnectStorage, Payload: p, Actor: "web:user:1",
		TargetType: "storage_location", TargetID: lid.String(),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	state := []byte(`{"storage_location_id":"` + lid.String() + `"}`)
	if err := w.cat.AdvanceOperation(ops.Foreground, w.dl(), began.Row.OperationID, storage.PhaseFilesystemApplied, state); err != nil {
		w.t.Fatal(err)
	}
	if err := w.cat.UndoFailedOperation(ops.Foreground, w.dl(), began.Row.OperationID, storage.PhaseFilesystemApplied, state, errors.New("give back the claim"), false); err != nil {
		w.t.Fatal(err)
	}
	return began.Row
}

// ---- the Location add

func TestAddLocationRegistersAFreshFolder(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	dir := w.folder("photos")
	got, err := h.AddLocation(w.dl(), req("add-1"), dir, "Photos")
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if got.Name != "Photos" || got.Path != dir || got.Kind != storage.LocationKindExternal || got.Status != storage.LocationStatusActive {
		t.Fatalf("location %+v", got)
	}
	rd := w.fs.Lifecycle.ReadRootMarker(dir)
	if rd.State != repofs.MarkerValid || rd.Marker.ID() != got.ID || rd.Marker.Name() != "Photos" {
		t.Fatalf("root marker %+v", rd)
	}
	row := w.journal("add-1")
	if row == nil || row.Kind != storage.KindCreateStorageLocation || row.Status != storage.StatusCompleted || row.TargetID != got.ID.String() {
		t.Fatalf("journal %+v", row)
	}
	// A retry is the answer, a second try of the path is the same row.
	if again, err := h.AddLocation(w.dl(), req("add-1"), dir, "Photos"); err != nil || again.ID != got.ID {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if again, err := h.AddLocation(w.dl(), req("add-2"), dir, "Photos"); err != nil || again.ID != got.ID {
		t.Fatalf("second add: %+v %v", again, err)
	}
	// An unnamed folder is named after its directory.
	if got, err := h.AddLocation(w.dl(), req("add-3"), w.folder("trips"), ""); err != nil || got.Name != "trips" {
		t.Fatalf("unnamed: %+v %v", got, err)
	}
}

func TestAddLocationAdoptsAFoundRootMarker(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	dir := w.folder("found")
	older := epoch.Add(-48 * time.Hour)
	rm, err := repofs.NewRootMarker(id.Nth(3500), "Found", older)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRootMarker(dir, rm); err != nil {
		t.Fatal(err)
	}
	got, err := h.AddLocation(w.dl(), req("add-adopt"), dir, "Ignored")
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if got.ID != id.Nth(3500) || got.Name != "Found" || !got.CreatedAt.Equal(older) {
		t.Fatalf("the marker's identity, name and creation time are the row's: %+v", got)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(dir); rd.Marker.Name() != "Found" || !rd.Marker.CreatedAt().Equal(older) {
		t.Fatalf("the found marker was rewritten: %+v", rd)
	}
}

func TestAddLocationRefusals(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	file := filepath.Join(tempDir(t), "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	inRepo := filepath.Join(w.root, "primary", "inside")
	if err := os.MkdirAll(inRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	// A parent whose marker file does not read is still a Repository directory
	// (legacy repo_manager.go:566-573).
	corrupt := filepath.Join(tempDir(t), "broken")
	corruptInside := filepath.Join(corrupt, "inside")
	if err := os.MkdirAll(corruptInside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(corrupt, repofs.RepoMarkerName), []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		path  string
		want  error
		mkdir bool
	}{
		"absent":                 {filepath.Join(tempDir(t), "nope"), ops.ErrStorageLocationInvalid, false},
		"a file":                 {file, ops.ErrStorageLocationInvalid, false},
		"a Repository directory": {w.oneDir, ops.ErrStorageLocationInvalid, false},
		"inside a Repository":    {inRepo, ops.ErrStorageLocationInvalid, false},
		"inside a corrupt one":   {corruptInside, ops.ErrStorageLocationInvalid, false},
		"inside a Location":      {filepath.Join(w.root, "sub"), ops.ErrStorageLocationOverlap, true},
	} {
		t.Run(name, func(t *testing.T) {
			if c.mkdir {
				if err := os.MkdirAll(c.path, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := h.AddLocation(w.dl(), req("add-"+name), c.path, "X"); !errors.Is(err, c.want) {
				t.Fatalf("add: %v", err)
			}
			if rd := w.fs.Lifecycle.ReadRootMarker(c.path); rd.State == repofs.MarkerValid {
				t.Fatal("a refused add wrote a root marker")
			}
		})
	}
	if n := len(w.operationsOfKind(storage.KindCreateStorageLocation)); n != 1 {
		t.Fatalf("the refusals after the journal left %d rows (the overlap's, rolled back)", n)
	}
	if w.incomplete() != 0 {
		t.Fatal("a row is left running")
	}
}

func (w *world) operationsOfKind(kind string) []storage.OperationRow {
	w.t.Helper()
	var out []storage.OperationRow
	for _, r := range w.operations() {
		if r.Kind == kind {
			out = append(out, r)
		}
	}
	return out
}

func TestAddLocationIdentityRegisteredElsewhere(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	root := w.addExternal(extLoc, "Archive")
	t.Run("the moved original is a relocation", func(t *testing.T) {
		moved := w.moved(root)
		_, err := h.AddLocation(w.dl(), req("add-moved"), moved, "Archive")
		var c *ops.LocationConflict
		if !errors.As(err, &c) || c.LocationID != extLoc.String() || c.RegisteredPath != root || c.RequestedPath != moved || len(c.Actions) != 1 || c.Actions[0] != "relocate" {
			t.Fatalf("add: %v", err)
		}
		if rd := w.fs.Lifecycle.ReadRootMarker(moved); rd.State != repofs.MarkerValid {
			t.Fatal("the found marker was removed")
		}
		if row := w.journal("add-moved"); row == nil || row.Status != storage.StatusRolledBack {
			t.Fatalf("journal %+v", row)
		}
		if l := w.location(extLoc); l.Path != root {
			t.Fatalf("location %+v", l)
		}
	})
	t.Run("both online has no answer", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root := w.addExternal(extLoc, "Archive")
		copied := filepath.Join(tempDir(t), "copy")
		w.copyTree(root, copied)
		_, err := h.AddLocation(w.dl(), req("add-both"), copied, "Archive")
		var c *ops.LocationConflict
		if !errors.As(err, &c) || len(c.Actions) != 0 {
			t.Fatalf("add: %v", err)
		}
	})
}

// A failed add undoes the root marker its own journal wrote.
func TestAddLocationFailureRemovesTheMarkerItWrote(t *testing.T) {
	w := newWorld(t)
	h, cat := w.hosts(false)
	dir := w.folder("fails")
	cat.failAdd = errors.New("the row was refused")
	if _, err := h.AddLocation(w.dl(), req("add-fail"), dir, "Fails"); err == nil {
		t.Fatal("the add survived")
	}
	row := w.journal("add-fail")
	if row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal %+v", row)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(dir); rd.State == repofs.MarkerValid {
		t.Fatal("the undo left the marker it wrote")
	}
}

// crashedAdd is what a process that died after the root marker leaves: the
// journal running at `filesystem_applied`, the marker on disk.
func (w *world) crashedAdd(dir string, lid id.ID, adopted bool) {
	w.t.Helper()
	rm, err := repofs.NewRootMarker(lid, "Crashed", epoch)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRootMarker(dir, rm); err != nil {
		w.t.Fatal(err)
	}
	p := []byte(`{"storage_location_id":"` + lid.String() + `","name":"Crashed","path":` + strconv.Quote(dir) + `}`)
	state := []byte(`{"storage_location_id":"` + lid.String() + `","planned":true,"adopted":` + map[bool]string{true: "true", false: "false"}[adopted] + `}`)
	began, err := w.cat.BeginOperation(ops.Foreground, w.dl(), storagestore.BeginRequest{
		RequestID: "add-died", Kind: storage.KindCreateStorageLocation, Payload: p, Actor: "desktop_host:d", State: state,
		TargetType: "storage_location", TargetID: lid.String(),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.cat.AdvanceOperation(ops.Foreground, w.dl(), began.Row.OperationID, storage.PhaseFilesystemApplied, state); err != nil {
		w.t.Fatal(err)
	}
}

// A process that died between the root marker and the row leaves a journal
// that storage's own recovery rolls back (this unit registers no recoverer for
// the kind), removing only the marker this journal wrote.
func TestAddLocationCrashIsRolledBackByStartupRecovery(t *testing.T) {
	w := newWorld(t)
	w.hosts(false)
	dir := w.folder("died")
	w.crashedAdd(dir, id.Nth(3700), false)
	w.restart()
	if err := w.start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if row := w.journal("add-died"); row == nil || row.Status != storage.StatusRolledBack || w.incomplete() != 0 {
		t.Fatalf("journal %+v", row)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(dir); rd.State == repofs.MarkerValid {
		t.Fatal("the marker this journal wrote is left")
	}
}

func TestAddLocationAdoptedMarkerSurvivesTheRollBack(t *testing.T) {
	w := newWorld(t)
	dir := w.folder("adopted-died")
	w.crashedAdd(dir, id.Nth(3701), true)
	w.restart()
	if err := w.start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if row := w.journal("add-died"); row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal %+v", row)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(dir); rd.State != repofs.MarkerValid {
		t.Fatal("a marker the journal found was removed")
	}
}

func TestAddLocationCrashAfterTheRowIsFinished(t *testing.T) {
	w := newWorld(t)
	dir := w.folder("row-died")
	lid := id.Nth(3702)
	w.crashedAdd(dir, lid, false)
	if _, err := catalogtest.Write(t, w.d, locs.AddExternal(storagestore.NewLocation{ID: lid, Name: "Crashed", Path: dir})); err != nil {
		t.Fatal(err)
	}
	w.restart()
	if err := w.start(); err != nil {
		t.Fatalf("start: %v", err)
	}
	if row := w.journal("add-died"); row == nil || row.Status != storage.StatusCompleted {
		t.Fatalf("journal %+v", row)
	}
	if rd := w.fs.Lifecycle.ReadRootMarker(dir); rd.State != repofs.MarkerValid {
		t.Fatal("the marker of a registered Location was removed")
	}
}

// ---- the control plane

// admin1 is the administrator hostCreate asks as, raising a resolve or a
// cancel through its route.
var admin1 = storage.AdminCaller(1)

func hostCreate(key string, kind storage.HostActionKind) storage.HostActionCreate {
	uid := int64(1)
	return storage.HostActionCreate{RequestID: key, Kind: kind, Actor: "web:user:1", ActorUserID: &uid, Summary: storage.HostActionSummary{Name: "External"}}
}

func TestHostActionCreateNeedsANativeHost(t *testing.T) {
	w := newWorld(t)
	none, _ := w.hosts(false)
	if _, err := none.Create(w.dl(), hostCreate("t-1", storage.HostActionAuthorizeStorageLocation)); !errors.Is(err, ops.ErrNativeHostUnavailable) {
		t.Fatalf("create: %v", err)
	}
	h, _ := w.hosts(true)
	a, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionAuthorizeStorageLocation))
	if err != nil || a.Replay || a.Action.State != storage.HostActionPending || len(a.Action.Nonce) < 32 {
		t.Fatalf("create: %+v %v", a, err)
	}
	if again, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionAuthorizeStorageLocation)); err != nil || !again.Replay || again.Action.ActionID != a.Action.ActionID {
		t.Fatalf("replay: %+v %v", again, err)
	}
	if _, err := h.Create(w.dl(), hostCreate("t-1", storage.HostActionOpenRepository)); !errors.Is(err, storage.ErrHostActionConflict) {
		t.Fatalf("another request under the key: %v", err)
	}
	v, err := h.BindVersion(w.dl(), a.Action.ActionID, a.Action.Nonce, 7)
	if err != nil || v.ExpectedVersion != 7 {
		t.Fatalf("bind: %+v %v", v, err)
	}
	if _, err := h.BindVersion(w.dl(), a.Action.ActionID, "wrong", 8); !errors.Is(err, storage.ErrHostActionNonceInvalid) {
		t.Fatalf("bind with a wrong nonce: %v", err)
	}
	if list, err := h.Pending(w.dl()); err != nil || len(list) != 1 {
		t.Fatalf("pending: %v %v", list, err)
	}
	c, err := h.Cancel(w.dl(), a.Action.ActionID, admin1)
	if err != nil || c.State != storage.HostActionCancelled {
		t.Fatalf("cancel: %+v %v", c, err)
	}
	if _, err := h.Cancel(w.dl(), a.Action.ActionID, admin1); !errors.Is(err, storage.ErrHostActionNotPending) {
		t.Fatalf("cancel twice: %v", err)
	}
	if list, _ := h.Pending(w.dl()); len(list) != 0 {
		t.Fatalf("pending after cancel: %v", list)
	}
}

func TestHostActionReadsAreTheActorsOwn(t *testing.T) {
	w := newWorld(t)
	h, cat := w.hosts(true)
	a, err := h.Create(w.dl(), hostCreate("r-1", storage.HostActionOpenRepository))
	if err != nil {
		t.Fatal(err)
	}
	reads := ops.NewHostReads(ops.HostReadsConfig{Catalog: cat, Clock: w.clk, Native: true})
	if !reads.Capability() {
		t.Fatal("capability")
	}
	list, err := reads.ForActor(nil, w.dl(), 1)
	if err != nil || len(list) != 1 || list[0].ActionID != a.Action.ActionID {
		t.Fatalf("list: %v %v", list, err)
	}
	if list, _ := reads.ForActor(nil, w.dl(), 2); len(list) != 0 {
		t.Fatalf("another administrator's list: %v", list)
	}
	if _, err := reads.Get(nil, w.dl(), a.Action.ActionID, 2); !errors.Is(err, ops.ErrHostActionNotOwned) {
		t.Fatalf("get: %v", err)
	}
	if ops.NewHostReads(ops.HostReadsConfig{Catalog: cat, Clock: w.clk}).Capability() {
		t.Fatal("no native host, no capability")
	}
	// Past its expiry a task is no longer listed, stored so or not.
	w.advance(11 * time.Minute)
	if list, _ := reads.ForActor(nil, w.dl(), 1); len(list) != 0 {
		t.Fatalf("an expired task is listed: %v", list)
	}
	got, err := reads.Get(nil, w.dl(), a.Action.ActionID, 1)
	if err != nil || got.State != storage.HostActionExpired {
		t.Fatalf("get expired: %+v %v", got, err)
	}
}

func TestHostActionRecoverReturnsRunningToPendingAndExpiresStale(t *testing.T) {
	w := newWorld(t)
	h, cat := w.hosts(true)
	run, _ := h.Create(w.dl(), hostCreate("m-1", storage.HostActionAuthorizeStorageLocation))
	stale, _ := h.Create(w.dl(), hostCreate("m-2", storage.HostActionOpenRepository))
	if _, err := cat.ClaimHostAction(ops.Foreground, w.dl(), storagestore.Claim{ActionID: run.Action.ActionID, Nonce: run.Action.Nonce, HostInstanceID: "desktop-1", SelectedPath: w.folder("x")}); err != nil {
		t.Fatal(err)
	}
	if err := h.Recover(w.dl()); err != nil {
		t.Fatal(err)
	}
	got, _ := cat.HostAction(nil, w.dl(), run.Action.ActionID, w.clk.Now())
	if got.Action.State != storage.HostActionPending || got.Action.ErrorCode != "interrupted" || got.Action.HostInstanceID != "" || got.Action.SelectedPath != "" {
		t.Fatalf("interrupted task %+v", got.Action)
	}
	w.advance(31 * time.Minute)
	if err := h.Recover(w.dl()); err != nil {
		t.Fatal(err)
	}
	for _, aid := range []string{run.Action.ActionID, stale.Action.ActionID} {
		got, _ := cat.HostAction(nil, w.dl(), aid, w.clk.Now())
		if got.Action.Status != storage.StatusExpired {
			t.Fatalf("stale task %+v", got.Action)
		}
	}
}

// execute is the Desktop's call on a created task.
func (w *world) execute(h *ops.Hosts, a storage.HostAction, path string, acked ...string) (storage.HostAction, error) {
	w.t.Helper()
	return h.Execute(w.dl(), ops.ExecuteInput{ActionID: a.ActionID, Nonce: a.Nonce, HostInstanceID: "desktop-1", SelectedPath: path, AcknowledgedRisks: acked})
}

// Picking an ordinary folder is the approval: nothing is asked again, though it
// lies outside the Default Storage Location.
func TestHostActionAuthorizesAPlainFolderAtOnce(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	dir := tempDir(t)
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := h.Create(w.dl(), hostCreate("p-1", storage.HostActionAuthorizeStorageLocation))
	done, err := w.execute(h, a.Action, dir)
	if err != nil || done.State != storage.HostActionSucceeded {
		t.Fatalf("execute: %+v %v", done, err)
	}
	if l := w.location(mustID(t, done.Result.StorageLocationID)); l.Path != dir {
		t.Fatalf("location %+v", l)
	}
	evs := w.audit("authorize_storage_location", storage.AuditResultSucceeded)
	if len(evs) != 1 || evs[0].ConfirmationType != "native_directory_selection" {
		t.Fatalf("audit %+v", evs)
	}
}

func TestHostActionAuthorizeStopsAtTheRiskThenSucceeds(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	a, _ := h.Create(w.dl(), hostCreate("x-1", storage.HostActionAuthorizeStorageLocation))
	dir := w.folder("authorized")
	if _, err := h.Execute(w.dl(), ops.ExecuteInput{ActionID: a.Action.ActionID, Nonce: "wrong", SelectedPath: dir}); !errors.Is(err, storage.ErrHostActionNonceInvalid) {
		t.Fatalf("a wrong nonce: %v", err)
	}
	stopped, err := w.execute(h, a.Action, dir)
	var ref *policy.Refusal
	if !errors.As(err, &ref) || ref.Stage != "risk_confirmation" {
		t.Fatalf("first call: %v", err)
	}
	if stopped.State != storage.HostActionNeedsDecisionRisk || stopped.Result == nil || stopped.Result.Conflict == nil ||
		stopped.Result.Conflict.Type != storage.ConflictStorageRisk || len(stopped.Result.Conflict.RiskWarnings) == 0 || stopped.Result.Conflict.Fingerprint == "" {
		t.Fatalf("stopped %+v", stopped)
	}
	risks := stopped.Result.Conflict.RiskWarnings
	// A resolution that does not acknowledge every risk changes nothing.
	var rce *storage.RiskConfirmationError
	if _, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "confirm_risk", nil); !errors.As(err, &rce) {
		t.Fatalf("resolve without the acknowledgement: %v", err)
	}
	if _, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "add_separate", risks); !errors.As(err, &rce) {
		t.Fatalf("an identity answer to a risk: %v", err)
	}
	done, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "confirm_risk", risks)
	if err != nil || done.State != storage.HostActionSucceeded || done.Result == nil || done.Result.StorageLocationID == "" {
		t.Fatalf("resolve: %+v %v", done, err)
	}
	l := w.location(mustID(t, done.Result.StorageLocationID))
	if l.Path != dir || l.Kind != storage.LocationKindExternal || done.Result.Name != l.Name {
		t.Fatalf("location %+v", l)
	}
	evs := w.audit("authorize_storage_location", storage.AuditResultSucceeded)
	if len(evs) != 1 || evs[0].ConfirmationType != "storage_risk_confirmed" {
		t.Fatalf("audit %+v", evs)
	}
	// A finished task takes no more.
	if _, err := w.execute(h, a.Action, dir); !errors.Is(err, storage.ErrHostActionNotPending) {
		t.Fatalf("execute after success: %v", err)
	}
}

func mustID(t *testing.T, s string) id.ID {
	t.Helper()
	v, err := id.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestHostActionStaleAcknowledgementIsReviewedAgain(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	a, _ := h.Create(w.dl(), hostCreate("s-1", storage.HostActionAuthorizeStorageLocation))
	dir := w.folder("stale")
	stopped, _ := w.execute(h, a.Action, dir)
	first := stopped.Result.Conflict.Fingerprint
	// The folder changes under the review: it now carries a Storage Location's marker.
	rm, _ := repofs.NewRootMarker(id.Nth(3600), "Changed", epoch)
	if err := w.fs.Lifecycle.WriteRootMarker(dir, rm); err != nil {
		t.Fatal(err)
	}
	again, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "confirm_risk", stopped.Result.Conflict.RiskWarnings)
	var ref *policy.Refusal
	if !errors.As(err, &ref) || ref.Stage != "assessment_stale" {
		t.Fatalf("resolve: %v", err)
	}
	if again.State != storage.HostActionNeedsDecisionRisk || again.Result.Conflict.Fingerprint == first {
		t.Fatalf("a new review is presented: %+v", again)
	}
	if n := len(w.audit("authorize_storage_location", "")); n != 0 {
		t.Fatalf("nothing was decided: %d audit rows", n)
	}
}

func TestHostActionIdentityConflictIsResolvedByRelocating(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	root, _ := w.externalWithChild(extLoc, extKid, "Archive")
	moved := w.moved(root)
	if err := os.WriteFile(filepath.Join(moved, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := h.Create(w.dl(), hostCreate("i-1", storage.HostActionAuthorizeStorageLocation))
	stopped, _ := w.execute(h, a.Action, moved)
	risks := stopped.Result.Conflict.RiskWarnings
	conflicted, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "confirm_risk", risks)
	var lc *ops.LocationConflict
	if !errors.As(err, &lc) {
		t.Fatalf("resolve the risk: %v", err)
	}
	cf := conflicted.Result.Conflict
	if conflicted.State != storage.HostActionNeedsDecisionIdentity || cf.Type != "storage_location_identity" || cf.StorageLocationID != extLoc.String() ||
		cf.RegisteredPath != root || len(cf.Actions) != 1 || cf.Actions[0] != "relocate" {
		t.Fatalf("conflict %+v", conflicted)
	}
	// The identity cannot be added separately, and a risk answer is no identity answer.
	if _, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "confirm_risk", risks); !errors.Is(err, storage.ErrHostActionResolution) {
		t.Fatalf("confirm_risk on an identity conflict: %v", err)
	}
	if _, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "add_separate", nil); !errors.Is(err, storage.ErrHostActionResolution) {
		t.Fatalf("add_separate without the action: %v", err)
	}
	done, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "update_location", nil)
	if err != nil || done.State != storage.HostActionSucceeded || done.Result.StorageLocationID != extLoc.String() {
		t.Fatalf("update_location: %+v %v", done, err)
	}
	if l := w.location(extLoc); l.Path != moved {
		t.Fatalf("location %+v", l)
	}
	if r := w.repo(extKid); r.Path != filepath.Join(moved, "kid") {
		t.Fatalf("child %+v", r)
	}
	evs := w.audit("authorize_storage_location", storage.AuditResultSucceeded)
	if len(evs) != 1 || evs[0].ConfirmationType != "update_location" || evs[0].OldPath != root {
		t.Fatalf("audit %+v", evs)
	}
}

func TestHostActionBothOnlineFailsTheTask(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	root := w.addExternal(extLoc, "Archive")
	copied := filepath.Join(tempDir(t), "copy")
	w.copyTree(root, copied)
	if err := os.WriteFile(filepath.Join(copied, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	a, _ := h.Create(w.dl(), hostCreate("b-1", storage.HostActionAuthorizeStorageLocation))
	failed, err := w.execute(h, a.Action, copied)
	if err == nil || failed.State != storage.HostActionFailed || failed.ErrorCode != "duplicate_identity_online" {
		t.Fatalf("execute: %+v %v", failed, err)
	}
}

func TestHostActionLocateStorageLocation(t *testing.T) {
	t.Run("the moved Location is found", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(true)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		moved := w.moved(root)
		if err := os.WriteFile(filepath.Join(moved, "keep.txt"), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		in := hostCreate("l-1", storage.HostActionLocateStorageLocation)
		in.Summary.StorageLocationID = extLoc.String()
		a, _ := h.Create(w.dl(), in)
		stopped, _ := w.execute(h, a.Action, moved)
		if stopped.State != storage.HostActionNeedsDecisionRisk || len(stopped.Result.Conflict.RiskWarnings) == 0 {
			t.Fatalf("stopped %+v", stopped)
		}
		done, err := w.execute(h, a.Action, "", stopped.Result.Conflict.RiskWarnings...)
		if err != nil || done.State != storage.HostActionSucceeded || done.Result.StorageLocationID != extLoc.String() {
			t.Fatalf("resume: %+v %v", done, err)
		}
		if l := w.location(extLoc); l.Path != moved {
			t.Fatalf("location %+v", l)
		}
	})
	t.Run("the original online is refused with its Problem", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(true)
		root, _ := w.externalWithChild(extLoc, extKid, "Archive")
		in := hostCreate("l-2", storage.HostActionLocateStorageLocation)
		in.Summary.StorageLocationID = extLoc.String()
		a, _ := h.Create(w.dl(), in)
		failed, err := w.execute(h, a.Action, w.folder("elsewhere"))
		var u *policy.Unavailable
		if !errors.As(err, &u) || failed.State != storage.HostActionFailed || failed.ErrorCode != "storage/action-unavailable" ||
			failed.Result == nil || failed.Result.Refusal == nil || failed.Result.Refusal.Action != "reconnect" || len(failed.Result.Refusal.Blockers) == 0 {
			t.Fatalf("execute: %+v %v", failed, err)
		}
		if l := w.location(extLoc); l.Path != root {
			t.Fatalf("location %+v", l)
		}
	})
}

func TestHostActionLocateRepository(t *testing.T) {
	t.Run("the moved Repository is found", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(true)
		_, child := w.externalWithChild(extLoc, extKid, "Archive")
		dest := filepath.Join(w.addExternal(id.Nth(3003), "Elsewhere"), "kid")
		if err := os.Rename(child, dest); err != nil {
			t.Fatal(err)
		}
		in := hostCreate("lr-1", storage.HostActionLocateRepository)
		in.Summary.RepositoryID = extKid.String()
		a, _ := h.Create(w.dl(), in)
		done, err := w.execute(h, a.Action, dest)
		if err != nil || done.State != storage.HostActionSucceeded || done.Result.RepositoryID != extKid.String() {
			t.Fatalf("execute: %+v %v", done, err)
		}
		if r := w.repo(extKid); r.Path != dest || r.Location != id.Nth(3003) {
			t.Fatalf("repository %+v", r)
		}
	})
	t.Run("the original online is refused with its Problem", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(true)
		_, child := w.externalWithChild(extLoc, extKid, "Archive")
		dest := filepath.Join(w.addExternal(id.Nth(3003), "Elsewhere"), "kid")
		w.copyTree(child, dest)
		in := hostCreate("lr-2", storage.HostActionLocateRepository)
		in.Summary.RepositoryID = extKid.String()
		a, _ := h.Create(w.dl(), in)
		failed, err := w.execute(h, a.Action, dest)
		if !errors.Is(err, policy.ErrOriginalOnline) || failed.State != storage.HostActionFailed || failed.ErrorCode != "storage/original-online" {
			t.Fatalf("execute: %+v %v", failed, err)
		}
		if r := w.repo(extKid); r.Path != child {
			t.Fatalf("repository %+v", r)
		}
	})
}

func TestHostActionUpdateLocationAnswersARepositoryIdentityStop(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	root := w.addExternal(extLoc, "Archive")
	tree := filepath.Join(root, "found")
	w.looseTree(tree, id.Nth(4001), "Found")
	a, _ := h.Create(w.dl(), hostCreate("ul-1", storage.HostActionOpenRepository))
	if _, err := w.execute(h, a.Action, tree); err != nil {
		t.Fatalf("open: %v", err)
	}
	// The registered tree is moved on disk; its copy is what the Desktop picks.
	copied := filepath.Join(root, "found-moved")
	w.copyTree(tree, copied)
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	b, _ := h.Create(w.dl(), hostCreate("ul-2", storage.HostActionOpenRepository))
	conflicted, err := w.execute(h, b.Action, copied)
	var rc *ops.RepositoryConflict
	if !errors.As(err, &rc) || conflicted.Result.Conflict.Type != "repository_identity" {
		t.Fatalf("conflict: %+v %v", conflicted, err)
	}
	done, err := h.Resolve(w.dl(), b.Action.ActionID, admin1, "update_location", nil)
	if err != nil || done.State != storage.HostActionSucceeded || done.Result.RepositoryID != id.Nth(4001).String() {
		t.Fatalf("update_location: %+v %v", done, err)
	}
	if r := w.repo(id.Nth(4001)); r.Path != copied {
		t.Fatalf("repository %+v", r)
	}
}

func TestHostActionOpenRepositoryAndItsIdentityConflict(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	root := w.addExternal(extLoc, "Archive")
	// A tree of another Repository sits in the Location, unregistered.
	tree := filepath.Join(root, "found")
	w.looseTree(tree, id.Nth(4001), "Found")
	a, _ := h.Create(w.dl(), hostCreate("o-1", storage.HostActionOpenRepository))
	done, err := w.execute(h, a.Action, tree)
	if err != nil || done.State != storage.HostActionSucceeded || done.Result.RepositoryID != id.Nth(4001).String() || done.Result.Name != "Found" {
		t.Fatalf("open: %+v %v", done, err)
	}
	if r := w.repo(id.Nth(4001)); r.Path != tree || r.Location != extLoc || r.Role != storage.RoleRegular {
		t.Fatalf("repository %+v", r)
	}

	// The same identity again, copied: the conflict allows an independent copy.
	copied := filepath.Join(root, "found-copy")
	w.copyTree(tree, copied)
	b, _ := h.Create(w.dl(), hostCreate("o-2", storage.HostActionOpenRepository))
	conflicted, err := w.execute(h, b.Action, copied)
	var rc *ops.RepositoryConflict
	if !errors.As(err, &rc) || conflicted.State != storage.HostActionNeedsDecisionIdentity || conflicted.Result.Conflict.Type != "repository_identity" {
		t.Fatalf("conflict: %+v %v", conflicted, err)
	}
	done, err = h.Resolve(w.dl(), b.Action.ActionID, admin1, "add_separate", nil)
	if err != nil || done.State != storage.HostActionSucceeded || done.Result.RepositoryID == "" || done.Result.RepositoryID == id.Nth(4001).String() {
		t.Fatalf("add_separate: %+v %v", done, err)
	}
	if r := w.repo(mustID(t, done.Result.RepositoryID)); r.Path != copied {
		t.Fatalf("copy %+v", r)
	}
	// Each task settles with one audit event of the Desktop; the commands wrote
	// their own through the journal.
	var desk []storage.AuditRecord
	for _, e := range w.audit("open_repository", storage.AuditResultSucceeded) {
		if e.Source == "desktop_host" {
			desk = append(desk, e)
		}
	}
	if len(desk) != 2 || desk[0].ConfirmationType != "independent_identity" || desk[1].ConfirmationType != "native_directory_selection" {
		t.Fatalf("audit %+v", desk)
	}
}

func TestHostActionInvalidPathFailsTheTask(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	a, _ := h.Create(w.dl(), hostCreate("p-1", storage.HostActionAuthorizeStorageLocation))
	failed, err := w.execute(h, a.Action, "  ")
	if err == nil || failed.State != storage.HostActionFailed || failed.ErrorCode != "invalid_path" {
		t.Fatalf("empty path: %+v %v", failed, err)
	}
	b, _ := h.Create(w.dl(), hostCreate("p-2", storage.HostActionAuthorizeStorageLocation))
	failed, err = w.execute(h, b.Action, filepath.Join(tempDir(t), "gone"))
	if err == nil || failed.State != storage.HostActionFailed || failed.ErrorCode != "invalid_path" || !errors.Is(err, ops.ErrStorageLocationInvalid) {
		t.Fatalf("absent path: %+v %v", failed, err)
	}
}

func TestHostActionExecuteOfAnExpiredTaskStoresItExpired(t *testing.T) {
	w := newWorld(t)
	h, cat := w.hosts(true)
	a, _ := h.Create(w.dl(), hostCreate("e-1", storage.HostActionAuthorizeStorageLocation))
	w.advance(11 * time.Minute)
	if _, err := w.execute(h, a.Action, w.folder("late")); !errors.Is(err, storage.ErrHostActionNotPending) {
		t.Fatalf("execute: %v", err)
	}
	got, _ := cat.HostAction(nil, w.dl(), a.Action.ActionID, w.clk.Now())
	if got.Action.Status != storage.StatusExpired {
		t.Fatalf("task %+v", got.Action)
	}
}

// ---- amendment 534: the refusals of the read are the store's cells

// The resolve and cancel routes raise their event as the calling
// administrator, and the store decides the refusals of the read in the old
// route's order (api/storage/hostactions.go:150-152, :168-170, :184-207): an id
// that names no row is not found before any owner is asked, another
// administrator's task is refused before the decision's own refusals, and the
// Desktop's cancel checks no owner (E119) and answers a missing row as not
// pending (host_action.go:835-837).
func TestHostActionMissAndOwnerRefusalsAreTheStoresInTheRoutesOrder(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	a, err := h.Create(w.dl(), hostCreate("o-1", storage.HostActionAuthorizeStorageLocation))
	if err != nil {
		t.Fatal(err)
	}
	other, unknown := storage.AdminCaller(2), id.Nth(5).String()
	if _, err := h.Cancel(w.dl(), unknown, other); !errors.Is(err, storage.ErrHostActionNotFound) || errors.Is(err, storage.ErrHostActionNotOwned) {
		t.Fatalf("cancel of no row by another administrator: %v, want not found", err)
	}
	if _, err := h.Cancel(w.dl(), unknown, storage.DesktopCaller()); !errors.Is(err, storage.ErrHostActionNotPending) || errors.Is(err, storage.ErrHostActionNotFound) {
		t.Fatalf("the Desktop's cancel of no row: %v, want not pending", err)
	}
	if _, err := h.Resolve(w.dl(), unknown, other, "confirm_risk", nil); !errors.Is(err, storage.ErrHostActionNotFound) || errors.Is(err, storage.ErrHostActionNotOwned) {
		t.Fatalf("resolve of no row: %v, want not found", err)
	}
	// The task is pending: the owner refusal comes before the decision's.
	if _, err := h.Resolve(w.dl(), a.Action.ActionID, other, "confirm_risk", nil); !errors.Is(err, storage.ErrHostActionNotOwned) || errors.Is(err, storage.ErrHostActionDecisionNeeded) {
		t.Fatalf("resolve of another's task: %v, want not owned", err)
	}
	if _, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "confirm_risk", nil); !errors.Is(err, storage.ErrHostActionDecisionNeeded) {
		t.Fatalf("resolve of one's own pending task: %v, want decision needed", err)
	}
	if _, err := h.Cancel(w.dl(), a.Action.ActionID, other); !errors.Is(err, storage.ErrHostActionNotOwned) {
		t.Fatalf("cancel of another's task: %v, want not owned", err)
	}
	if list, _ := h.Pending(w.dl()); len(list) != 1 {
		t.Fatalf("a refused cancel changed the task: %v", list)
	}
	if c, err := h.Cancel(w.dl(), a.Action.ActionID, storage.DesktopCaller()); err != nil || c.State != storage.HostActionCancelled {
		t.Fatalf("the Desktop's cancel: %+v %v", c, err)
	}
	// A task whose administrator is gone (E117) is nobody's.
	orphan := hostCreate("o-2", storage.HostActionOpenRepository)
	orphan.ActorUserID = nil
	b, err := h.Create(w.dl(), orphan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.Cancel(w.dl(), b.Action.ActionID, admin1); !errors.Is(err, storage.ErrHostActionNotOwned) {
		t.Fatalf("cancel of an orphaned task: %v, want not owned", err)
	}
}

// The native execute of an id that names no row is the store's `(none)` x D
// cell: not found, and nothing written.
func TestHostActionExecuteOfNoRowIsNotFound(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(true)
	_, err := h.Execute(w.dl(), ops.ExecuteInput{ActionID: id.Nth(6).String(), Nonce: strings.Repeat("n", 64), SelectedPath: w.folder("x")})
	if !errors.Is(err, storage.ErrHostActionNotFound) || !storage.Refused(err) {
		t.Fatalf("execute of no row: %v, want the cell's not found", err)
	}
}

// ---- amendment 534: the add's refusals are AddExternal's

// A path a row of another identity holds refuses the add (legacy
// storage_locations.go:525-527) and changes nothing on disk: a marker of
// another identity is left as it was, and a marker the add wrote for a path
// with none is removed by its undo.
func TestAddLocationOntoAPathAnotherIdentityHolds(t *testing.T) {
	t.Run("the path carries another identity", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root := w.addExternal(extLoc, "Archive")
		stranger, err := repofs.NewRootMarker(id.Nth(3900), "Stranger", epoch)
		if err != nil {
			t.Fatal(err)
		}
		if err := w.fs.Lifecycle.RemoveRootMarker(root); err != nil {
			t.Fatal(err)
		}
		if err := w.fs.Lifecycle.RemoveRootMarker(root); err != nil {
			t.Fatal(err)
		}
		if err := w.fs.Lifecycle.WriteRootMarker(root, stranger); err != nil {
			t.Fatal(err)
		}
		if _, err := h.AddLocation(w.dl(), req("held-1"), root, "X"); !errors.Is(err, ops.ErrStorageLocationInvalid) || !storage.Refused(err) {
			t.Fatalf("add: %v, want the cell's ErrStorageLocationInvalid", err)
		}
		if rd := w.fs.Lifecycle.ReadRootMarker(root); rd.State != repofs.MarkerValid || rd.Marker.ID() != id.Nth(3900) {
			t.Fatalf("the found marker was changed: %+v", rd)
		}
		if l := w.location(extLoc); l.Path != root || l.Name != "Archive" {
			t.Fatalf("the holder changed: %+v", l)
		}
		if row := w.journal("held-1"); row == nil || row.Status != storage.StatusRolledBack {
			t.Fatalf("journal %+v", row)
		}
	})
	t.Run("the path carries no marker", func(t *testing.T) {
		w := newWorld(t)
		h, _ := w.hosts(false)
		root := w.addExternal(extLoc, "Archive")
		if err := w.fs.Lifecycle.RemoveRootMarker(root); err != nil {
			t.Fatal(err)
		}
		if _, err := h.AddLocation(w.dl(), req("held-2"), root, "X"); !errors.Is(err, ops.ErrStorageLocationInvalid) || !storage.Refused(err) {
			t.Fatalf("add: %v, want the cell's ErrStorageLocationInvalid", err)
		}
		if rd := w.fs.Lifecycle.ReadRootMarker(root); rd.State != repofs.MarkerAbsent {
			t.Fatalf("the refused add left a marker: %+v", rd)
		}
		if n := len(w.locations()); n != 2 {
			t.Fatalf("%d Locations after a refused add", n)
		}
	})
}

// The identity refusal's action is decided by the marker at the registered
// path, read before the store's transaction (legacy storage_locations.go:954-958):
// a marker of another identity there does not count as the original online.
func TestAddLocationIdentityElsewhereWithAForeignMarkerAtTheRegisteredPath(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	root := w.addExternal(extLoc, "Archive")
	copied := filepath.Join(tempDir(t), "copy")
	w.copyTree(root, copied)
	foreign, err := repofs.NewRootMarker(id.Nth(3901), "Other", epoch)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.RemoveRootMarker(root); err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRootMarker(root, foreign); err != nil {
		t.Fatal(err)
	}
	_, err = h.AddLocation(w.dl(), req("foreign-1"), copied, "Archive")
	var c *ops.LocationConflict
	if !errors.As(err, &c) || len(c.Actions) != 1 || c.Actions[0] != "relocate" || !storage.Refused(err) {
		t.Fatalf("add: %v, want the cell's conflict offering relocate", err)
	}
}

// ---- amendment 535: the add's refusals come before any disk write

// refusedAdd is one refused add as the probe saw it: the root marker at the
// path when the add-external cell was stepped, and after the add answered.
type refusedAdd struct {
	err            error
	admits         int
	atAdmit, after repofs.ReadState
}

// refuseAdd runs one add that the cell refuses, with the probe on the cell.
func (w *world) refuseAdd(h *ops.Hosts, cat *testHostCatalog, key, path string) refusedAdd {
	w.t.Helper()
	var r refusedAdd
	cat.admits = 0
	cat.onAdmit = func(p storagestore.NewLocation) {
		if p.Path == path {
			r.atAdmit = w.fs.Lifecycle.ReadRootMarker(path).State
		}
	}
	defer func() { cat.onAdmit = nil }()
	_, r.err = h.AddLocation(w.dl(), req(key), path, "X")
	r.admits = cat.admits
	r.after = w.fs.Lifecycle.ReadRootMarker(path).State
	return r
}

// A refused add fails its row at `prepared`: the cell is stepped in the first
// step, after the claim and before the root marker, so no marker is written
// into another Location's root or tree at any moment, and the failure audit
// names `prepared` (legacy storage_locations.go:521-541, failPrepared).
func TestAddLocationRefusalsComeBeforeTheRootMarker(t *testing.T) {
	for name, c := range map[string]struct {
		setup func(w *world) string
		want  func(err error) bool
		// marker is the state of the root marker at the path before the add.
		marker repofs.ReadState
	}{
		"a path another identity holds, with no marker": {
			setup: func(w *world) string {
				root := w.addExternal(extLoc, "Archive")
				if err := w.fs.Lifecycle.RemoveRootMarker(root); err != nil {
					w.t.Fatal(err)
				}
				return root
			},
			want:   func(err error) bool { return errors.Is(err, ops.ErrStorageLocationInvalid) },
			marker: repofs.MarkerAbsent,
		},
		"an empty folder inside a Location": {
			setup: func(w *world) string {
				dir := filepath.Join(w.root, "empty")
				if err := os.Mkdir(dir, 0o755); err != nil {
					w.t.Fatal(err)
				}
				return dir
			},
			want:   func(err error) bool { return errors.Is(err, ops.ErrStorageLocationOverlap) },
			marker: repofs.MarkerAbsent,
		},
		"the identity registered at another path": {
			setup: func(w *world) string { return w.moved(w.addExternal(extLoc, "Archive")) },
			want: func(err error) bool {
				var lc *ops.LocationConflict
				return errors.As(err, &lc)
			},
			marker: repofs.MarkerValid,
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			h, cat := w.hosts(false)
			path := c.setup(w)
			before := len(w.locations())
			r := w.refuseAdd(h, cat, "refused", path)
			if !c.want(r.err) || !storage.Refused(r.err) || errors.Is(r.err, ops.ErrDefaultUnavailable) {
				t.Fatalf("add: %v, want the cell's refusal", r.err)
			}
			if r.admits != 1 || r.atAdmit != c.marker || r.after != c.marker {
				t.Fatalf("the cell was stepped %d times with the marker %s (then %s), want once with %s throughout", r.admits, r.atAdmit, r.after, c.marker)
			}
			row := w.journal("refused")
			if row == nil || row.Kind != storage.KindCreateStorageLocation || row.Status != storage.StatusRolledBack {
				t.Fatalf("journal %+v, want rolled back", row)
			}
			// The settled row's phase is `failed`; the audit names the phase
			// the command left it at.
			evs := w.audit(storage.KindCreateStorageLocation, "")
			if len(evs) != 1 || evs[0].Result == storage.AuditResultSucceeded || !strings.Contains(string(evs[0].DetailsJSON), `"journal_phase":"prepared"`) {
				t.Fatalf("audit %+v", evs)
			}
			if n := len(w.locations()); n != before {
				t.Fatalf("%d Locations after a refused add, want %d", n, before)
			}
			if w.incomplete() != 0 {
				t.Fatal("a row is left running")
			}
		})
	}
}

// A root gone between the path's validation and the add's first step is not
// made again: the marker write fails as the old config.Save did (legacy
// rootcfg/root_config.go:70), the row fails at `prepared` and the task fails
// `storage_location_failed` (legacy host_action.go:612).
func TestAddLocationOfAVanishedRootFailsTheTask(t *testing.T) {
	w := newWorld(t)
	h, cat := w.hosts(true)
	dir := w.folder("vanishing")
	a, _ := h.Create(w.dl(), hostCreate("v-1", storage.HostActionAuthorizeStorageLocation))
	stopped, _ := w.execute(h, a.Action, dir)
	if stopped.Result == nil || stopped.Result.Conflict == nil {
		t.Fatalf("stopped %+v", stopped)
	}
	before := len(w.locations())
	// The add's journal is begun after the path is validated: the folder goes
	// with that write.
	gone := false
	w.cat.failWrite = func(int) error {
		if !gone {
			gone = true
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	failed, err := h.Resolve(w.dl(), a.Action.ActionID, admin1, "confirm_risk", stopped.Result.Conflict.RiskWarnings)
	w.cat.failWrite = nil
	if err == nil || failed.State != storage.HostActionFailed || failed.ErrorCode != "storage_location_failed" {
		t.Fatalf("resolve: %+v %v", failed, err)
	}
	if errors.Is(err, ops.ErrDefaultUnavailable) {
		t.Fatalf("a missing root is a plain error: %v", err)
	}
	if _, serr := os.Stat(dir); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("the vanished root was made again: %v", serr)
	}
	if cat.admits != 1 {
		t.Fatalf("the cell was stepped %d times, want once in the first step", cat.admits)
	}
	row := w.journal("host-action:" + a.Action.ActionID)
	if row == nil || row.Status != storage.StatusRolledBack {
		t.Fatalf("journal %+v, want rolled back", row)
	}
	if evs := w.audit(storage.KindCreateStorageLocation, ""); len(evs) != 1 || evs[0].Result == storage.AuditResultSucceeded || !strings.Contains(string(evs[0].DetailsJSON), `"journal_phase":"prepared"`) {
		t.Fatalf("audit %+v", evs)
	}
	if n := len(w.locations()); n != before {
		t.Fatalf("%d Locations, want %d", n, before)
	}
}

// ---- amendments 477, 479, 480: the Location reconnect re-anchors every child

// The reconnect moves every child of the Location in one cutover, and each
// child's scan index is re-anchored in it: its running scan ends cancelled and
// one full manual scan by the lifecycle is queued for each (DESIGN 11,
// amendment 477; legacy storage_locations.go:829-891, repo_relocate_observation.go:25-65).
func TestReconnectLocationReanchorsEveryChild(t *testing.T) {
	w := newWorld(t)
	h, _ := w.hosts(false)
	root, _ := w.externalWithChild(extLoc, extKid, "Archive")
	second := id.Nth(3003)
	w.addChild(extLoc, second, filepath.Join(root, "kid2"), "Kid2")
	running, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Request(extKid, scan.Request{Trigger: scan.TriggerPeriodic}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, scanstore.Scans{}.Begin(extKid)); err != nil {
		t.Fatal(err)
	}
	newRoot := w.moved(root)
	if _, err := h.ReconnectLocation(w.dl(), req("rl-anchor"), extLoc, newRoot); err != nil {
		t.Fatalf("reconnect: %v", err)
	}
	if len(w.cat.moves) != 1 || len(w.cat.moves[0].Children) != 2 {
		t.Fatalf("one cutover with both children: %+v", w.cat.moves)
	}
	sc, err := catalogtest.Read(t, w.d, scanstore.Scans{}.Get(extKid, running.Scan.ID))
	if err != nil || sc.State != scan.ScanCancelled || sc.FinishedAt == nil {
		t.Fatalf("the running scan: %+v %v", sc, err)
	}
	for _, rid := range []id.ID{extKid, second} {
		if r := w.repo(rid); filepath.Dir(r.Path) != newRoot {
			t.Fatalf("child %s at %s", rid, r.Path)
		}
		scans, err := catalogtest.Read(t, w.d, scanstore.Scans{}.List(rid, 50, 0))
		if err != nil {
			t.Fatal(err)
		}
		queued := 0
		for _, s := range scans {
			if s.State == scan.ScanQueued && s.Trigger == scan.TriggerManual && s.RequestedBy == compose.LifecycleScanBy && s.Scope == "" {
				queued++
			}
		}
		if queued != 1 {
			t.Fatalf("child %s: %d lifecycle scans queued, want 1 (%+v)", rid, queued, scans)
		}
	}
}
