package ops_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	authcompose "lumilio.dev/server/internal/auth/compose"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	settingsstore "lumilio.dev/server/internal/settings/store"
	"lumilio.dev/server/internal/setup"
	"lumilio.dev/server/internal/setup/ops"
	setupstore "lumilio.dev/server/internal/setup/store"
	"lumilio.dev/server/internal/storage"
	storageops "lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// markerMade is when a leftover marker was created: before the catalog's now.
var markerMade = epoch.Add(-72 * time.Hour)

// testCatalog is the operations' Catalog over catalogtest's real catalog: each
// method runs the store function the production Catalog runs.
type testCatalog struct {
	t *testing.T
	d *catalogtest.DB
	// failWrite, when set, is asked before every write and may refuse it: the
	// seam of the crash-point tests (a write that does not commit).
	failWrite func(name string) error
}

var _ ops.Catalog = (*testCatalog)(nil)

var (
	state  = setupstore.SystemState{}
	repos  = storagestore.Repositories{}
	locs   = storagestore.Locations{}
	opRows = storagestore.Operations{}
)

func rd[T any](c *testCatalog, r db.Read[T]) (T, error) { return catalogtest.Read(c.t, c.d, r) }

func wr[T any](c *testCatalog, name string, w db.Write[T]) (T, error) {
	if c.failWrite != nil {
		if err := c.failWrite(name); err != nil {
			var zero T
			return zero, err
		}
	}
	return catalogtest.Write(c.t, c.d, w)
}

func wrErr[T any](c *testCatalog, name string, w db.Write[T]) error {
	_, err := wr(c, name, w)
	return err
}

func (c *testCatalog) Phase(*catalog.Reader, wait.Deadline) (setup.Phase, error) {
	return rd(c, state.Phase())
}
func (c *testCatalog) Admit(*catalog.Reader, wait.Deadline) error {
	_, err := rd(c, state.Admit())
	return err
}
func (c *testCatalog) RegistrationOpen(*catalog.Reader, wait.Deadline) (bool, error) {
	return rd(c, authcompose.Registrations{}.Open())
}
func (c *testCatalog) RuntimeFacts(*catalog.Reader, wait.Deadline) (storage.RuntimeFacts, error) {
	return rd(c, repos.RuntimeFacts())
}
func (c *testCatalog) Repository(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (storagestore.Found, error) {
	return rd(c, repos.ByID(rid))
}
func (c *testCatalog) RepositoryByPath(_ *catalog.Reader, _ wait.Deadline, p string) (storagestore.Found, error) {
	return rd(c, repos.ByPath(p))
}
func (c *testCatalog) PrimaryRepository(*catalog.Reader, wait.Deadline) (storagestore.Found, error) {
	return rd(c, repos.Primary())
}
func (c *testCatalog) DefaultLocation(*catalog.Reader, wait.Deadline) (storagestore.LocationFound, error) {
	return rd(c, locs.Default())
}
func (c *testCatalog) HostOwner(*catalog.Reader, wait.Deadline) (owner.UserID, error) {
	return rd(c, repos.HostOwner())
}
func (c *testCatalog) OperationByID(_ *catalog.Reader, _ wait.Deadline, opID string) (storagestore.OperationFound, error) {
	return rd(c, opRows.ByID(opID))
}
func (c *testCatalog) IncompleteOperations(*catalog.Reader, wait.Deadline) ([]storage.OperationRow, error) {
	return rd(c, opRows.Incomplete())
}
func (c *testCatalog) Reconcile(storageops.Lane, wait.Deadline) (setup.Phase, error) {
	return wr(c, "reconcile", state.Reconcile())
}
func (c *testCatalog) CreatePrimary(_ storageops.Lane, _ wait.Deadline, p storagestore.NewRepository) (storagestore.Repo, error) {
	return wr(c, "create-primary", state.CreatePrimary(p))
}
func (c *testCatalog) AdoptPrimary(_ storageops.Lane, _ wait.Deadline, p storagestore.NewRepository) (storagestore.Repo, error) {
	return wr(c, "adopt-primary", state.AdoptPrimary(p))
}
func (c *testCatalog) BeginOperation(_ storageops.Lane, _ wait.Deadline, req storagestore.BeginRequest) (storagestore.Began, error) {
	return wr(c, "begin", opRows.Begin(req))
}
func (c *testCatalog) SaveOperation(_ storageops.Lane, _ wait.Deadline, opID string, st json.RawMessage) error {
	return wrErr(c, "save", opRows.Save(opID, st))
}
func (c *testCatalog) AdvanceOperation(_ storageops.Lane, _ wait.Deadline, opID, phase string, st json.RawMessage) error {
	return wrErr(c, "advance", opRows.Advance(opID, phase, st))
}
func (c *testCatalog) CompleteOperation(_ storageops.Lane, _ wait.Deadline, opID string, result json.RawMessage, recovered bool) error {
	return wrErr(c, "complete", opRows.Complete(opID, result, recovered))
}
func (c *testCatalog) FailOperation(_ storageops.Lane, _ wait.Deadline, opID string, st json.RawMessage, cause error, recovered bool) error {
	return wrErr(c, "fail", opRows.Fail(opID, st, cause, recovered))
}
func (c *testCatalog) UndoFailedOperation(_ storageops.Lane, _ wait.Deadline, opID, step string, st json.RawMessage, cause error, recovered bool) error {
	return wrErr(c, "undo-failed", opRows.UndoFailed(opID, step, st, cause, recovered))
}

// fakeStorage answers the assessment and the consent gate the way storage/ops
// does, from the real tree: the facts of the target are read from disk, the
// classification and the consent decision are the policy's own. Only the token
// is a plain digest instead of a keyed one.
type fakeStorage struct{ w *world }

func (f *fakeStorage) AssessPrimary(wait.Deadline) (storageops.Assessed, error) {
	w := f.w
	path := filepath.Join(w.root, "primary")
	facts := policy.TargetFacts{Path: path, Platform: runtime.GOOS, Filesystem: w.fsType(), MountID: "1", MountSource: "/dev/test", Device: "1:1"}
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		facts.Access = policy.AccessPresent
		des, derr := os.ReadDir(path)
		facts.Empty = derr == nil && len(des) == 0
	case os.IsNotExist(err):
		facts.Access = policy.AccessAbsent
	default:
		facts.Access = policy.AccessUnknown
	}
	facts.SamplePath, facts.MountPath = w.root, w.root
	if facts.Access == policy.AccessPresent && facts.Empty {
		facts.SamplePath, facts.MountPath = path, path
	}
	rm := w.fs.Lifecycle.ReadRootMarker(path)
	facts.RootMarker = policy.Marker{State: string(rm.State)}
	rp := w.fs.Lifecycle.ReadRepoMarker(path)
	facts.RepoMarker = policy.Marker{State: string(rp.State)}
	if rp.State == repofs.MarkerValid {
		facts.RepoMarker.ID = rp.Marker.ID().String()
	}
	a := policy.Assess(policy.IntentSetupPrimary, w.loc, "default", "primary", facts, "", "")
	sum := sha256.Sum256([]byte(policy.Fingerprint(a)))
	a.Token = "v1." + hex.EncodeToString(sum[:])
	return storageops.Assessed{Assessment: a, Path: path}, nil
}

func (f *fakeStorage) AdmitTarget(_ wait.Deadline, _ storageops.Request, _ string, c storageops.Consent, a storageops.Assessed) ([]policy.Risk, error) {
	return policy.DecideRisk(policy.Consent{Token: c.Token, Acknowledged: c.Acknowledged, TokenRequired: c.TokenRequired}, a.Assessment)
}

func (w *world) fsType() string {
	if w.filesystem != "" {
		return w.filesystem
	}
	return "ext4"
}

// world is a catalog with a Default Storage Location, its root marker on disk
// and one administrator: a start with no Repository.
type world struct {
	t     *testing.T
	d     *catalogtest.DB
	cat   *testCatalog
	clk   *clock.Fake
	coord *access.Coordinator
	fs    *repofs.Generation
	svc   *ops.Service
	ids   *id.Sequence
	root  string
	loc   id.ID
	// filesystem is what the fake storage observes at the target ("ext4" when
	// empty).
	filesystem string
	fx         *repofstest.Fixture
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, setupstore.Schema, settingsstore.Schema)
	d.SetNow(epoch)
	clk := clock.NewFake(epoch)
	w := &world{t: t, d: d, ids: &id.Sequence{}, cat: &testCatalog{t: t, d: d}, clk: clk, root: t.TempDir(), loc: id.Nth(1001)}
	if err := os.Chmod(w.root, 0o755); err != nil {
		t.Fatal(err)
	}
	w.boot()
	rm, err := repofs.NewRootMarker(w.loc, "Default Storage", epoch)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRootMarker(w.root, rm); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, locs.EnsureDefault(storagestore.NewLocation{ID: w.loc, Name: "Default Storage", Path: w.root})); err != nil {
		t.Fatal(err)
	}
	return w
}

// boot makes the process state: a coordinator with ownership on, the
// capabilities admitted by it, and the service over the catalog.
func (w *world) boot() {
	w.t.Helper()
	w.coord = access.New(w.clk)
	if err := w.coord.StartOwnership(); err != nil {
		w.t.Fatal(err)
	}
	fx := repofstest.New(w.t, "", "", func(e *repofs.Env) { e.Admit = w.coord })
	w.fs, w.fx = fx.Gen, fx
	w.svc = ops.New(ops.Config{
		Catalog: w.cat, Storage: &fakeStorage{w}, Clock: w.clk, IDs: w.ids, Coordinator: w.coord,
		Lifecycle: w.fs.Lifecycle, DefaultPath: w.root, Host: "test-host",
	})
}

// restart discards the process state, as a crash does: every claim the
// coordinator holds is released (its lock files are free) and a new coordinator
// and service are made over the same disk and catalog.
func (w *world) restart() {
	w.t.Helper()
	joined, err := run.NewGroup(w.clk).Wait(wait.TryOnly.Start(w.clk))
	if err != nil {
		w.t.Fatal(err)
	}
	q, err := w.coord.Quiesce(wait.TryOnly.Start(w.clk))
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.coord.ReleaseAll(q, joined); err != nil {
		w.t.Fatal(err)
	}
	w.boot()
}

func (w *world) dl() wait.Deadline { return wait.Quiesce.Start(w.clk) }

func (w *world) admin() {
	w.t.Helper()
	if _, err := catalogtest.Write(w.t, w.d, authstore.Users{}.Register(authstore.Registration{Username: "root", PasswordHash: "h", UserHandle: []byte("handle")})); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) primaryDir() string { return filepath.Join(w.root, "primary") }

// looseTree is a Repository tree at <root>/primary no catalog row registers: its
// layout and a valid marker.
func (w *world) looseTree(rid id.ID, name string) {
	w.t.Helper()
	dir := w.primaryDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.Init(dir); err != nil {
		w.t.Fatal(err)
	}
	m, err := repofs.NewRepoMarker(rid, name, markerMade, "", "")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(dir, m, id.ID{}); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) write(rel, content string) {
	w.t.Helper()
	p := filepath.Join(w.primaryDir(), rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) exists(rel string) bool {
	_, err := os.Lstat(filepath.Join(w.primaryDir(), rel))
	return err == nil
}

func (w *world) primary() storagestore.Found {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, repos.Primary())
	if err != nil {
		w.t.Fatal(err)
	}
	return f
}

func (w *world) journal(key string) *storage.OperationRow {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, opRows.ByRequestID(key))
	if err != nil {
		w.t.Fatal(err)
	}
	if !f.Found {
		return nil
	}
	return &f.Row
}

func req(key string) storageops.Request {
	uid := int64(1)
	return storageops.Request{RequestID: key, Actor: "web:user:1", ActorUserID: &uid}
}

func removeAll(p string) error { return os.RemoveAll(p) }

// storageCatalog is the catalog of a real storageops.Service in these tests:
// the reads its start-up recovery (DESIGN 8.2 step 4) makes, over the same
// catalog the setup service writes. Every other method is the embedded nil
// interface's: a recovery that reached one would panic, not pass.
type storageCatalog struct {
	storageops.Catalog
	c *testCatalog
}

func (s storageCatalog) Repository(r *catalog.Reader, dl wait.Deadline, rid id.ID) (storagestore.Found, error) {
	return s.c.Repository(r, dl, rid)
}
func (s storageCatalog) Repositories(*catalog.Reader, wait.Deadline) ([]storagestore.Repo, error) {
	return rd(s.c, repos.List())
}
func (s storageCatalog) Locations(*catalog.Reader, wait.Deadline) ([]storage.Location, error) {
	return rd(s.c, locs.List())
}
func (s storageCatalog) DefaultLocation(r *catalog.Reader, dl wait.Deadline) (storagestore.LocationFound, error) {
	return s.c.DefaultLocation(r, dl)
}
func (s storageCatalog) IncompleteOperations(r *catalog.Reader, dl wait.Deadline) ([]storage.OperationRow, error) {
	return s.c.IncompleteOperations(r, dl)
}

// recoverAdoptions is the storage service's own start-up recovery (DESIGN 8.2
// step 4, Service.Recover): a real storageops.Service over this world's disk
// and catalog, with the recoverer setup registers for the adoption kind
// (wire_setup.go registers the same one), takes every incomplete row oldest
// first under the lease its own spec of the target gives. An undecided row
// stays, as at start-up.
func (w *world) recoverAdoptions() {
	w.t.Helper()
	st := storageops.New(storageops.Config{
		Catalog: storageCatalog{c: w.cat}, Clock: w.clk, IDs: w.ids, Coordinator: w.coord,
		Lifecycle: w.fs.Lifecycle, DefaultPath: w.root, Host: "test-host",
	})
	st.RegisterRecoverer(storage.KindAdoptPrimaryRepository, w.svc.AdoptRecoverer())
	if err := st.Recover(w.dl()); err != nil {
		w.t.Fatal(err)
	}
}
