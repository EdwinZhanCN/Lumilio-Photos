package ops_test

import (
	"bytes"
	"mime/multipart"
	"path/filepath"
	"testing"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	scanstore "lumilio.dev/server/internal/scan/store"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/sidecar"
	sidecarstore "lumilio.dev/server/internal/sidecar/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	"lumilio.dev/server/internal/upload/ops"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// rig is a catalog with two users and a primary Repository whose tree is a real
// directory, the service over both, and the manifest writer running.
type rig struct {
	t        *testing.T
	d        *catalogtest.DB
	clk      *clock.Fake
	fx       *repofstest.Fixture
	svc      *ops.Service
	reads    *ops.Reads
	sessions *ops.Sessions
	alice    owner.UserID
	bob      owner.UserID
	repo     id.ID
	admit    func(rid id.ID) error
	cat      *testCatalog
	// admitBytes, when set, also sees the bytes an admission asks for.
	admitBytes func(rid id.ID, bytes uint64) error
}

// testCatalog is the operations' Catalog over catalogtest's real catalog: each
// method is one transaction or one snapshot of it.
type testCatalog struct {
	t *testing.T
	d *catalogtest.DB
	// view, when set, is the state of every Repository row the operations see:
	// a test's way to put a row in a state the storage machines reach by paths
	// the upload unit does not own (paused_manual, offline).
	view func(storagestore.Repo) storagestore.Repo
}

var _ ops.Catalog = (*testCatalog)(nil)

func rd[T any](c *testCatalog, r db.Read[T]) (T, error)  { return catalogtest.Read(c.t, c.d, r) }
func wr[T any](c *testCatalog, w db.Write[T]) (T, error) { return catalogtest.Write(c.t, c.d, w) }

var commits = uploadstore.StagingCommits{}

func (c *testCatalog) Repository(_ access.Stamper, _ wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	f, err := rd(c, storagestore.Repositories{}.ByID(rid))
	if err != nil {
		return access.Stamped[storagestore.Found]{}, err
	}
	if c.view != nil && f.Found {
		f.Repo = c.view(f.Repo)
	}
	return access.Stamped[storagestore.Found]{Value: f}, nil
}
func (c *testCatalog) Primary(access.Stamper, wait.Deadline) (access.Stamped[storagestore.Found], error) {
	f, err := rd(c, storagestore.Repositories{}.Primary())
	if err != nil {
		return access.Stamped[storagestore.Found]{}, err
	}
	return access.Stamped[storagestore.Found]{Value: f}, nil
}
func (c *testCatalog) Repositories(wait.Deadline) ([]storagestore.Repo, error) {
	rows, err := rd(c, storagestore.Repositories{}.List())
	if c.view != nil {
		for i := range rows {
			rows[i] = c.view(rows[i])
		}
	}
	return rows, err
}
func (c *testCatalog) Enqueue(_ wait.Deadline, user owner.UserID, n uploadstore.New) (uploadstore.Created, error) {
	return wr(c, commits.Enqueue(owner.Of(user), n))
}
func (c *testCatalog) Precheck(_ wait.Deadline, sc owner.Scope, repository id.ID, files []compose.File) ([]*compose.Match, error) {
	return rd(c, compose.Precheck(sc, repository, files))
}
func (c *testCatalog) PendingPaths(_ wait.Deadline, repository id.ID) ([]string, error) {
	return rd(c, compose.PendingPaths(repository))
}
func (c *testCatalog) Commit(_ wait.Deadline, cid id.ID) (*upload.StagingCommit, error) {
	return rd(c, commits.Get(owner.System(), cid))
}
func (c *testCatalog) Claim(_ wait.Deadline, cid id.ID) (upload.StagingCommit, error) {
	return wr(c, commits.Claim(owner.System(), cid))
}
func (c *testCatalog) SetTarget(_ wait.Deadline, cid id.ID, target string) error {
	_, err := wr(c, commits.SetTarget(owner.System(), cid, target))
	return err
}
func (c *testCatalog) MarkOnDisk(_ wait.Deadline, cid id.ID, target string) error {
	_, err := wr(c, commits.MarkOnDisk(owner.System(), cid, target))
	return err
}
func (c *testCatalog) Complete(_ wait.Deadline, cid, entry, asset id.ID) error {
	_, err := wr(c, commits.Complete(owner.System(), cid, entry, asset))
	return err
}
func (c *testCatalog) Quarantine(_ wait.Deadline, cid id.ID, failedPath, code, detail string) error {
	_, err := wr(c, commits.Quarantine(owner.System(), cid, failedPath, code, detail))
	return err
}
func (c *testCatalog) Recorded(_ wait.Deadline, repository id.ID, hash string) (*compose.RecordedEntry, error) {
	return rd(c, compose.Recorded(repository, hash))
}
func (c *testCatalog) Bind(_ wait.Deadline, k scanstore.KnownContent, facts *sidecar.Record) error {
	_, err := wr(c, compose.BindKnown(owner.System(), k, facts))
	return err
}
func (c *testCatalog) SettleIngest(_ wait.Deadline, rid, cid id.ID, code string) (receiptstore.Outcome, error) {
	return wr(c, receiptstore.Receipts{}.SettleIngest(rid, cid, code))
}

// readCatalog is the read seam of the Read routes over the same catalog.
type readCatalog struct{ c *testCatalog }

func (r readCatalog) Operations(_ *catalog.Reader, _ wait.Deadline, user owner.UserID, ids []id.ID) ([]upload.Operation, error) {
	return rd(r.c, uploadstore.OperationStatuses(owner.Of(user), ids))
}

func newRig(t *testing.T, strategy repofs.Strategy) *rig {
	t.Helper()
	return newRigWith(t, strategy, nil)
}

// newRigWith is newRig whose tree's Env takes opts and whose configuration
// adjust changes before the service and its manifest writer are made.
func newRigWith(t *testing.T, strategy repofs.Strategy, adjust func(*rig, *ops.Config), opts ...repofstest.Option) *rig {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, sidecarstore.Schema, albumstore.Schema, uploadstore.Schema, scanstore.Schema)
	d.SetNow(epoch)
	clk := clock.NewFake(epoch)
	ids := &id.Sequence{}
	r := &rig{t: t, d: d, clk: clk, fx: repofstest.New(t, strategy, "", opts...), repo: id.Nth(1000)}
	reg := func(name string) owner.UserID {
		got, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{
			Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name),
		}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return got.User.ID
	}
	r.alice, r.bob = reg("alice"), reg("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: filepath.Dir(r.fx.Dir)}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: r.repo, Name: "Primary", Path: r.fx.Dir, Location: loc.Location.ID, Config: configOf(r.fx.Marker),
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"}, Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	r.sessions = ops.NewSessions()
	cat := &testCatalog{t: t, d: d}
	r.cat = cat
	cfg := ops.Config{
		Catalog: cat,
		Admit: func(_ *catalog.Reader, _ wait.Deadline, rid id.ID, bytes uint64) (proof.Admission, error) {
			if r.admit != nil {
				if err := r.admit(rid); err != nil {
					return proof.Admission{}, err
				}
			}
			if r.admitBytes != nil {
				if err := r.admitBytes(rid, bytes); err != nil {
					return proof.Admission{}, err
				}
			}
			return proof.MintAdmission(rid, 1), nil
		},
		Upload: r.fx.Gen.Upload, Scan: r.fx.Scan, Reads: r.fx.Reads, Sidecars: r.fx.Gen.Sidecars, Clock: clk, IDs: ids, Sessions: r.sessions,
	}
	if adjust != nil {
		adjust(r, &cfg)
	}
	r.svc = ops.New(cfg)
	r.reads = ops.NewReads(ops.ReadsConfig{Catalog: readCatalog{cat}, Progress: r.sessions.ProgressOf, Clock: clk})
	group := run.NewGroup(clk)
	group.Go("upload-manifest-writer", r.svc.RunManifestWriter)
	t.Cleanup(func() {
		group.Stop()
		_, _ = group.Wait(wait.Shutdown.Start(clk))
	})
	return r
}

func configOf(m repofs.RepoMarker) []byte {
	return []byte(`{"storage_strategy":"` + string(m.Strategy()) + `","local_settings":{"handle_duplicate_filenames":"` + string(m.Duplicate()) + `"}}`)
}

// rq is the request of a step of a test: every budget starts at the test's clock.
func (r *rig) rq() ops.Request { return ops.Within(wait.Quiesce.Start(r.clk)) }

// form builds a multipart body and returns its reader.
func form(t *testing.T, parts ...part) *multipart.Reader {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, p := range parts {
		if p.filename == "" {
			if err := w.WriteField(p.field, p.data); err != nil {
				t.Fatal(err)
			}
			continue
		}
		fw, err := w.CreateFormFile(p.field, p.filename)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = fw.Write([]byte(p.data))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return multipart.NewReader(&buf, w.Boundary())
}

type part struct{ field, filename, data string }

// settled waits until the manifest writer has applied every operation queued
// so far (amendment 111): the writes and removals of a request are the writer's.
func settled(t *testing.T, r *rig) {
	t.Helper()
	if err := r.svc.Flush(r.rq()); err != nil {
		t.Fatal(err)
	}
}

// rebootService is a service over the same catalog and tree with an empty
// memory: a restart of the generation.
func rebootService(r *rig) *rig {
	r.t.Helper()
	next := *r
	next.sessions = ops.NewSessions()
	next.svc = ops.New(ops.Config{
		Catalog: &testCatalog{t: r.t, d: r.d},
		Admit: func(_ *catalog.Reader, _ wait.Deadline, rid id.ID, _ uint64) (proof.Admission, error) {
			return proof.MintAdmission(rid, 1), nil
		},
		Upload: r.fx.Gen.Upload, Scan: r.fx.Scan, Reads: r.fx.Reads, Sidecars: r.fx.Gen.Sidecars, Clock: r.clk, IDs: &id.Sequence{}, Sessions: next.sessions,
	})
	group := run.NewGroup(r.clk)
	group.Go("upload-manifest-writer", next.svc.RunManifestWriter)
	r.t.Cleanup(func() {
		group.Stop()
		_, _ = group.Wait(wait.Shutdown.Start(r.clk))
	})
	return &next
}
