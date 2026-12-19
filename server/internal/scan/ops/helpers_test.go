package ops_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/compose"
	"lumilio.dev/server/internal/scan/ops"
	scanstore "lumilio.dev/server/internal/scan/store"
	searchstore "lumilio.dev/server/internal/search/store"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	uploadcompose "lumilio.dev/server/internal/upload/compose"
	uploadstore "lumilio.dev/server/internal/upload/store"
	"lumilio.dev/server/internal/work/states"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// old is the modification time the test files get: long before the epoch the
// fake clock stands at, so the walk's racy-clean rule and settle window see a
// file that has been still for a long time.
var old = epoch.Add(-48 * time.Hour)

// rig is a catalog with one user and a primary Repository whose tree is a real
// directory, and the scan service over both.
type rig struct {
	t     *testing.T
	d     *catalogtest.DB
	clk   *clock.Fake
	fx    *repofstest.Fixture
	svc   *ops.Service
	reads *ops.Reads
	alice owner.UserID
	repo  id.ID
	cat   *testCatalog
}

// testCatalog is the operations' Catalog over catalogtest's real catalog: each
// method is one transaction or one snapshot of it.
type testCatalog struct {
	t *testing.T
	d *catalogtest.DB
	// The hooks let a test change the world at a seam between two steps of one
	// turn, which a real race does: after a directory was listed (afterListed,
	// called with the directory's key, when it reads the catalog's rows), before
	// a page of a sweep (beforePage), before a directory commit (beforeApply),
	// and a refusal of the directory commit (applyErr).
	afterListed func(key string)
	beforePage  func()
	beforeApply func()
	applyErr    error
	// applyHook sees the error of every directory commit.
	applyHook func(error)
	onPending func()
	finishes  int
	// hashCommits counts the calls of CommitHash.
	hashCommits int
	// rows, when set, reads the Repository row instead: the production
	// adapter (ops.NewCatalog) over the rig's own catalog through its real
	// reader (amendment 533), so the stamp is access.View's. view changes the
	// row as it was read; afterRead runs once the read returned.
	rows      ops.Catalog
	view      func(storagestore.Repo) storagestore.Repo
	afterRead func()
}

var _ ops.Catalog = (*testCatalog)(nil)

func rd[T any](c *testCatalog, r db.Read[T]) (T, error)  { return catalogtest.Read(c.t, c.d, r) }
func wr[T any](c *testCatalog, w db.Write[T]) (T, error) { return catalogtest.Write(c.t, c.d, w) }

var (
	scans   = scanstore.Scans{}
	commits = scanstore.Commits{}
)

func (c *testCatalog) Repository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	var got access.Stamped[storagestore.Found]
	if c.rows != nil {
		stamped, err := c.rows.Repository(r, st, dl, rid)
		if err != nil {
			return stamped, err
		}
		got = stamped
	} else {
		f, err := rd(c, storagestore.Repositories{}.ByID(rid))
		if err != nil {
			return got, err
		}
		got.Value = f
	}
	if c.view != nil && got.Value.Found {
		got.Value.Repo = c.view(got.Value.Repo)
	}
	if c.afterRead != nil {
		c.afterRead()
	}
	return got, nil
}
func (c *testCatalog) Repositories(*catalog.Reader, wait.Deadline) ([]storagestore.Repo, error) {
	return rd(c, storagestore.Repositories{}.List())
}
func (c *testCatalog) User(_ *catalog.Reader, _ wait.Deadline, user owner.UserID) (authstore.Found, error) {
	return rd(c, authstore.Users{}.Lookup(user))
}
func (c *testCatalog) Get(_ *catalog.Reader, _ wait.Deadline, rid, sid id.ID) (scan.Scan, error) {
	return rd(c, scans.Get(rid, sid))
}
func (c *testCatalog) Latest(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (scan.Scan, error) {
	return rd(c, scans.Latest(rid))
}
func (c *testCatalog) List(_ *catalog.Reader, _ wait.Deadline, rid id.ID, limit, offset int64) ([]scan.Scan, error) {
	return rd(c, scans.List(rid, limit, offset))
}
func (c *testCatalog) Current(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (scanstore.Current, error) {
	return rd(c, scans.Current(rid))
}
func (c *testCatalog) Request(_ ops.Lane, _ wait.Deadline, rid id.ID, req scan.Request) (scanstore.Requested, error) {
	return wr(c, scans.Request(rid, req))
}
func (c *testCatalog) Cancel(_ wait.Deadline, rid, sid id.ID) (scan.Scan, error) {
	return wr(c, scans.Cancel(rid, sid))
}
func (c *testCatalog) Begin(_ wait.Deadline, rid id.ID) (scanstore.Begun, error) {
	return wr(c, scans.Begin(rid))
}
func (c *testCatalog) Advance(_ wait.Deadline, p scanstore.Progress) (scan.Scan, error) {
	return wr(c, scans.Advance(p))
}
func (c *testCatalog) Finish(_ wait.Deadline, e scanstore.Ending) (scan.Scan, error) {
	c.finishes++
	return wr(c, scans.Finish(e))
}
func (c *testCatalog) ApplyDirectory(_ wait.Deadline, d scanstore.DirectoryCommit) (scanstore.Applied, error) {
	if c.beforeApply != nil {
		c.beforeApply()
	}
	if c.applyErr != nil {
		return scanstore.Applied{}, c.applyErr
	}
	got, err := wr(c, commits.ApplyDirectory(d))
	if c.applyHook != nil {
		c.applyHook(err)
	}
	return got, err
}
func (c *testCatalog) Sweep(_ wait.Deadline, s scanstore.SweepCommit) (scanstore.Applied, error) {
	return wr(c, commits.Sweep(s))
}
func (c *testCatalog) Children(_ *catalog.Reader, _ wait.Deadline, rid id.ID, key string) ([]scan.Row, error) {
	if c.afterListed != nil {
		c.afterListed(key)
	}
	return rd(c, compose.Children(rid, key))
}
func (c *testCatalog) LiveDirectory(_ *catalog.Reader, _ wait.Deadline, rid id.ID, key string) (compose.Directory, error) {
	return rd(c, compose.LiveDirectory(rid, key))
}
func (c *testCatalog) LiveUnder(_ *catalog.Reader, _ wait.Deadline, rid id.ID, directory, before string, limit int64) ([]scan.Row, error) {
	if c.beforePage != nil {
		c.beforePage()
	}
	return rd(c, compose.LiveUnder(rid, directory, before, limit))
}
func (c *testCatalog) Pending(_ *catalog.Reader, _ wait.Deadline, rid id.ID, limit int64) ([]scan.Row, error) {
	if c.onPending != nil {
		c.onPending()
	}
	return rd(c, compose.Pending(rid, limit))
}
func (c *testCatalog) CommitHash(_ wait.Deadline, h compose.HashCommit) (compose.Hashed, error) {
	c.hashCommits++
	return wr(c, compose.CommitHash(owner.System(), h))
}
func (c *testCatalog) MarkUnsupported(_ wait.Deadline, entry id.ID, revision int64, st asset.Stat) error {
	_, err := wr(c, compose.MarkUnsupported(entry, revision, st))
	return err
}
func (c *testCatalog) AlbumsHolding(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (int64, error) {
	return rd(c, compose.AlbumsHolding(rid))
}
func (c *testCatalog) PendingInitialScans(wait.Deadline) ([]storage.OperationRow, error) {
	return rd(c, storagestore.Operations{}.PendingInitialScans())
}
func (c *testCatalog) InitialScanQueued(_ wait.Deadline, operation string) error {
	_, err := wr(c, storagestore.Operations{}.PatchInitialScanQueued(operation))
	return err
}

func newRig(t *testing.T, mutate ...func(*ops.Config)) *rig {
	t.Helper()
	return newRigWith(t, nil, mutate...)
}

// newRigWith is newRig over a fixture made with the given options (the
// admission of its handles, DESIGN 11).
func newRigWith(t *testing.T, opts []repofstest.Option, mutate ...func(*ops.Config)) *rig {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, sidecarstore.Schema, albumstore.Schema, uploadstore.Schema, scanstore.Schema)
	d.SetNow(epoch)
	clk := clock.NewFake(epoch)
	r := &rig{t: t, d: d, clk: clk, fx: repofstest.New(t, "", "", opts...), repo: id.Nth(1000)}
	got, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("h")}))
	if err != nil {
		t.Fatal(err)
	}
	r.alice = got.User.ID
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: filepath.Dir(r.fx.Dir)}))
	if err != nil {
		t.Fatal(err)
	}
	owner := r.alice
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: r.repo, Name: "Primary", Path: r.fx.Dir, Location: loc.Location.ID, Owner: &owner,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	r.cat = &testCatalog{t: t, d: d}
	cfg := ops.Config{Catalog: r.cat, Scan: r.fx.Scan, Sidecars: r.fx.Gen.Sidecars, Clock: clk, TurnFiles: 1 << 20, TurnDuration: time.Hour}
	for _, m := range mutate {
		m(&cfg)
	}
	r.svc = ops.New(cfg)
	r.reads = ops.NewReads(ops.ReadsConfig{Catalog: r.cat})
	return r
}

func (r *rig) dl() wait.Deadline { return wait.Quiesce.Start(r.clk) }

// put writes a file whose modification time is long past.
func (r *rig) put(rel, data string) {
	r.t.Helper()
	r.fx.Write(r.t, rel, data, 0o644)
	if err := os.Chtimes(filepath.Join(r.fx.Dir, filepath.FromSlash(rel)), old, old); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) remove(rel string) {
	r.t.Helper()
	if err := os.RemoveAll(filepath.Join(r.fx.Dir, filepath.FromSlash(rel))); err != nil {
		r.t.Fatal(err)
	}
}

// request queues a manual scan of a scope and returns its id.
func (r *rig) request(scope string) id.ID {
	r.t.Helper()
	got, err := r.cat.Request(ops.Background, r.dl(), r.repo, scan.Request{Trigger: scan.TriggerManual, Scope: scope, RequestedBy: "alice"})
	if err != nil {
		r.t.Fatal(err)
	}
	return got.Scan.ID
}

// run turns the walk until the scan ends and hashes what it left pending; it
// returns the scan as the catalog now has it.
func (r *rig) run(sid id.ID) scan.Scan {
	r.t.Helper()
	for i := 0; i < 100; i++ {
		turn, err := r.svc.RunTurn(r.dl(), r.repo)
		if err != nil {
			r.t.Fatalf("turn: %v", err)
		}
		if !turn.More {
			break
		}
	}
	for i := 0; i < 100; i++ {
		h, err := r.svc.HashPending(r.dl(), r.repo, 32)
		if err != nil {
			r.t.Fatalf("hash: %v", err)
		}
		if !h.More {
			break
		}
	}
	got, err := r.cat.Get(nil, r.dl(), r.repo, sid)
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

// row is the live or missing row of a path.
func (r *rig) row(rel string) (scan.Row, bool) {
	r.t.Helper()
	for _, c := range r.children(scan.ParentOf(rel)) {
		if c.Path == rel {
			return c, true
		}
	}
	return scan.Row{}, false
}

// live is the row of a path when it is live (pending_hash or present).
func (r *rig) live(rel string) (scan.Row, bool) {
	r.t.Helper()
	row, ok := r.row(rel)
	return row, ok && row.State != asset.EntryMissing
}

// children are the rows of a directory, live and missing.
func (r *rig) children(rel string) []scan.Row {
	r.t.Helper()
	key, err := r.fx.Repo.Rules.PathKey(rel)
	if err != nil {
		r.t.Fatal(err)
	}
	rows, err := catalogtest.Read(r.t, r.d, compose.Children(r.repo, key))
	if err != nil {
		r.t.Fatal(err)
	}
	return rows
}

// assetOf is the Asset the file at rel has, by the content hash of its bytes
// (zero when no present or trashed entry holds that content).
func (r *rig) assetOf(rel string) id.ID {
	r.t.Helper()
	p, err := repofs.ParseMedia(rel)
	if err != nil {
		r.t.Fatal(err)
	}
	h, err := r.fx.Scan.Hash(r.fx.Repo, p)
	if err != nil {
		r.t.Fatal(err)
	}
	rec, err := catalogtest.Read(r.t, r.d, uploadcompose.Recorded(r.repo, h.Hash))
	if err != nil {
		r.t.Fatal(err)
	}
	if rec == nil {
		return id.ID{}
	}
	return rec.Asset
}

// derive is the deriver's read of the scan work at an instant.
func (r *rig) derive(at time.Time) states.Plan {
	r.t.Helper()
	plan, err := catalogtest.Read(r.t, r.d, r.svc.Source().Read(at))
	if err != nil {
		r.t.Fatal(err)
	}
	return plan
}
