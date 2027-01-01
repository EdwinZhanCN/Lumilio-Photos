package ops_test

import (
	"bytes"
	"cmp"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	scanstore "lumilio.dev/server/internal/scan/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	storagestore "lumilio.dev/server/internal/storage/store"
	trashstore "lumilio.dev/server/internal/trash/store"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// tempDir is t.TempDir() at its canonical path, the one the service stores
// and answers: macOS's temporary directory is below /var, a link to
// /private/var.
func tempDir(t testing.TB) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

// world is a catalog with a Default Storage Location, a primary Repository and
// one regular Repository, each with a real tree on disk.
type world struct {
	t     *testing.T
	d     *catalogtest.DB
	cat   *testCatalog
	clk   *clock.Fake
	coord *access.Coordinator
	fs    *repofs.Generation
	svc   *ops.Service
	ids   *id.Sequence
	// defaultPath is `storage.path` of the next boot; empty is the fixture's root.
	defaultPath string
	scanFS      repofs.ScanFS
	reads       repofs.Reads
	root        string
	loc         id.ID
	primary     id.ID
	one         id.ID
	oneDir      string
}

func newWorld(t *testing.T) *world { return buildWorld(t, true) }

// buildWorld is the fixture; without a primary it holds no Repository at all
// (a regular one cannot precede the primary).
func buildWorld(t *testing.T, withPrimary bool) *world {
	t.Helper()
	w := bareWorld(t)
	// The Default Storage Location, its root marker, a primary and a regular Repository.
	rm, err := repofs.NewRootMarker(w.loc, "Default storage", epoch)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRootMarker(w.root, rm); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: w.loc, Name: "Default storage", Path: w.root})); err != nil {
		t.Fatal(err)
	}
	w.oneDir = filepath.Join(w.root, "one")
	if withPrimary {
		w.addRepo(w.primary, "Primary", filepath.Join(w.root, "primary"), storage.RolePrimary)
		w.addRepo(w.one, "One", w.oneDir, storage.RoleRegular)
	}
	return w
}

// bareWorld is a catalog with no Storage Location and an empty root: a first
// start.
func bareWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, eventstore.Schema, stackstore.Schema, uploadstoreSchema(), trashstore.Schema, scanstore.Schema)
	d.SetNow(epoch)
	clk := clock.NewFake(epoch)
	w := &world{t: t, d: d, ids: &id.Sequence{}, cat: &testCatalog{t: t, d: d}, clk: clk, root: tempDir(t), loc: id.Nth(1001), primary: id.Nth(2000), one: id.Nth(2001)}
	if err := os.Chmod(w.root, 0o755); err != nil {
		t.Fatal(err)
	}
	w.boot()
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
	// The fixture's own tree is not used: it is the seam that makes a
	// generation of capabilities whose admission is this test's coordinator.
	fx := repofstest.New(w.t, "", "", func(e *repofs.Env) { e.Admit = w.coord })
	w.fs, w.scanFS, w.reads = fx.Gen, fx.Scan, fx.Reads
	w.svc = ops.New(ops.Config{
		Catalog: w.cat, Clock: w.clk, IDs: w.ids, Coordinator: w.coord, Lifecycle: w.fs.Lifecycle,
		DefaultPath: cmp.Or(w.defaultPath, w.root), Host: "test-host", Scan: fx.Scan, Reads: fx.Reads, TokenKey: bytes.Repeat([]byte{7}, 32),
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

func uploadstoreSchema() string { return uploadstore.Schema }

// addRepo makes the tree (layout and marker) and the catalog row of a Repository.
func (w *world) addRepo(rid id.ID, name, dir string, role storage.RoleState) {
	w.t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.Init(dir); err != nil {
		w.t.Fatal(err)
	}
	m, err := repofs.NewRepoMarker(rid, name, epoch, "", "")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(dir, m, id.ID{}); err != nil {
		w.t.Fatal(err)
	}
	rules, err := w.fs.Lifecycle.QualifyVolume(dir)
	if err != nil {
		w.t.Fatal(err)
	}
	p := storagestore.NewRepository{
		ID: rid, Name: name, Path: dir, Location: w.loc, Rules: storage.VolumeRules{Case: string(rules.Case), Norm: string(rules.Norm)},
		Config: ops.ConfigJSON(m),
	}
	var write db.Write[storagestore.Repo]
	if role == storage.RolePrimary {
		write = storagestore.Repositories{}.CreatePrimary(p)
	} else {
		p.Event, p.Role = storage.RoleOnCreateRegular, storage.RoleRegular
		write = storagestore.Repositories{}.Create(p)
	}
	if _, err := catalogtest.Write(w.t, w.d, write); err != nil {
		w.t.Fatalf("repository %s: %v", name, err)
	}
}

func (w *world) dl() wait.Deadline { return wait.Quiesce.Start(w.clk) }

func (w *world) repo(rid id.ID) storagestore.Repo {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, storagestore.Repositories{}.ByID(rid))
	if err != nil {
		w.t.Fatal(err)
	}
	if !f.Found {
		w.t.Fatalf("repository %s is gone", rid)
	}
	return f.Repo
}

func (w *world) gone(rid id.ID) bool {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, storagestore.Repositories{}.ByID(rid))
	if err != nil {
		w.t.Fatal(err)
	}
	return !f.Found
}

// journal is the journal row of a request key, nil when none.
func (w *world) journal(key string) *storage.OperationRow {
	w.t.Helper()
	f, err := catalogtest.Read(w.t, w.d, storagestore.Operations{}.ByRequestID(key))
	if err != nil {
		w.t.Fatal(err)
	}
	if !f.Found {
		return nil
	}
	return &f.Row
}

// audit lists every audit event of an action.
func (w *world) audit(action, result string) []storage.AuditRecord {
	w.t.Helper()
	all, err := catalogtest.Read(w.t, w.d, storagestore.Audit{}.List(storagestore.Filter{Limit: 200}))
	if err != nil {
		w.t.Fatal(err)
	}
	var out []storage.AuditRecord
	for _, e := range all {
		if (action == "" || e.Action == action) && (result == "" || e.Result == result) {
			out = append(out, e)
		}
	}
	return out
}

// incomplete is the number of journal rows a recovery still owns.
func (w *world) incomplete() int {
	w.t.Helper()
	rows, err := catalogtest.Read(w.t, w.d, storagestore.Operations{}.Incomplete())
	if err != nil {
		w.t.Fatal(err)
	}
	return len(rows)
}

func (w *world) markerName(dir string) string {
	w.t.Helper()
	rd := w.fs.Lifecycle.ReadRepoMarker(dir)
	if rd.State != repofs.MarkerValid {
		w.t.Fatalf("marker at %s is %s", dir, rd.State)
	}
	return rd.Marker.Name()
}

func req(key string) ops.Request {
	return ops.Request{RequestID: key, Actor: "web:user:1"}
}

// looseTree is a Repository tree no catalog row registers: its layout and a
// valid marker.
func (w *world) looseTree(dir string, rid id.ID, name string) {
	w.t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.Init(dir); err != nil {
		w.t.Fatal(err)
	}
	m, err := repofs.NewRepoMarker(rid, name, epoch, "", "")
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRepoMarkerGuarded(dir, m, id.ID{}); err != nil {
		w.t.Fatal(err)
	}
}

// withoutLocks hides the lock files of a tree: they say who runs here, not
// what the tree is, and Windows lets nobody read one that is held.
type withoutLocks struct{ fs.FS }

func (f withoutLocks) ReadDir(name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(f.FS, name)
	return slices.DeleteFunc(entries, func(e fs.DirEntry) bool { return strings.HasSuffix(e.Name(), ".lock") }), err
}

// copyTree copies a tree as a user would copy a Repository folder.
func (w *world) copyTree(src, dst string) {
	w.t.Helper()
	if err := os.CopyFS(dst, withoutLocks{os.DirFS(src)}); err != nil {
		w.t.Fatal(err)
	}
}

// addExternal registers an external Storage Location with its root marker.
func (w *world) addExternal(lid id.ID, name string) string {
	w.t.Helper()
	dir := tempDir(w.t)
	if err := os.Chmod(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	rm, err := repofs.NewRootMarker(lid, name, epoch)
	if err != nil {
		w.t.Fatal(err)
	}
	if err := w.fs.Lifecycle.WriteRootMarker(dir, rm); err != nil {
		w.t.Fatal(err)
	}
	if _, err := catalogtest.Write(w.t, w.d, storagestore.Locations{}.AddExternal(storagestore.NewLocation{ID: lid, Name: name, Path: dir})); err != nil {
		w.t.Fatal(err)
	}
	return dir
}
