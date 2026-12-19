package ops_test

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	albumstore "lumilio.dev/server/internal/album/store"
	assetstore "lumilio.dev/server/internal/asset/store"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/ops"
	cloudstore "lumilio.dev/server/internal/cloud/store"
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
	uploadstore "lumilio.dev/server/internal/upload/store"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fakeProvider is a provider that signs in without a network: an account's
// password decides what the sign-in answers, the importer lists what a test put
// in pages and serves what it put in content.
type fakeProvider struct {
	t *testing.T
	// dir is the state directory of the sessions.
	dir string
	// challenge makes a sign-in with this password answer pending_challenge.
	challenge string
	// refuse is the answer of a challenge's code, "bad" fails.
	pages    [][]ops.RemoteFile
	content  map[string][]byte
	download map[string]error
	// hold, when set, is waited for before the first List; downloadHold before
	// every Download. Both end with the deadline they are given.
	hold         *wait.Gate
	downloadHold *wait.Gate
	// authHold, when set, is waited for in ForceAuth until the run's deadline ends
	// (the provider call that ignores a cancel until its own deadline).
	authHold *wait.Gate
	// stuck, when set, is waited for in Download without regard to the run's
	// deadline (the provider call that ignores a cancel); entered opens once the
	// Download is reached.
	stuck   *wait.Gate
	entered *wait.Gate
	clk     clock.Clock
	// sessionOK is whether a stored session is still valid (ForceAuth).
	sessionOK bool
	// spin makes a download of this key write until the sink refuses.
	spin string
	// listed counts the Lists.
	listed int
	cursor []string
}

func (p *fakeProvider) Descriptor() ops.Descriptor {
	return ops.Descriptor{ID: "fake", Title: "fake.title", Status: ops.ProviderEnabled}
}

func (p *fakeProvider) Identity(in map[string]string) (ops.Identity, error) {
	if in["username"] == "" || in["password"] == "" {
		return ops.Identity{}, errors.New("username and password are required")
	}
	return ops.Identity{Hash: "hash:" + in["username"], Masked: "m***" + in["username"], DefaultName: "name " + in["username"], Public: map[string]string{"domain": "com"}}, nil
}

func (p *fakeProvider) DefaultArtifactDir(c id.ID) string { return filepath.Join(p.dir, c.String()) }

func (p *fakeProvider) Authenticate(_ wait.Deadline, in ops.AuthInput) (ops.AuthResult, error) {
	if err := os.MkdirAll(in.ArtifactDir, 0o700); err != nil {
		return ops.AuthResult{}, err
	}
	if in.Inputs["password"] == "wrong" {
		return ops.AuthResult{}, errors.New("fake authentication failed")
	}
	if p.challenge != "" && in.Inputs["password"] == p.challenge {
		return ops.AuthResult{Status: cloud.CredPendingChallenge, AuthStatus: ops.AuthChallengeRequired, Public: in.Identity.Public,
			ArtifactDir: in.ArtifactDir, Challenge: &ops.Challenge{Type: "verification_code", Title: "t", Description: "d", Fields: []ops.Field{{Name: "code"}}},
			Pending: "pending"}, nil
	}
	return ops.AuthResult{Status: cloud.CredConnected, AuthStatus: ops.AuthConnected, Public: in.Identity.Public, ArtifactDir: in.ArtifactDir}, nil
}

func (p *fakeProvider) VerifyChallenge(_ wait.Deadline, in ops.ChallengeInput) (ops.AuthResult, error) {
	if in.Inputs["code"] != "123456" {
		return ops.AuthResult{}, errors.New("fake verification failed")
	}
	return ops.AuthResult{Status: cloud.CredConnected, AuthStatus: ops.AuthConnected}, nil
}

func (p *fakeProvider) NewImporter(_ wait.Deadline, _ cloud.Credential) (ops.Importer, error) {
	return &fakeImporter{p: p}, nil
}

type fakeImporter struct{ p *fakeProvider }

func (i *fakeImporter) ForceAuth(dl wait.Deadline) error {
	if i.p.authHold != nil {
		if err := i.p.authHold.Wait(dl); err != nil {
			return fmt.Errorf("force auth: %w", err)
		}
	}
	if !i.p.sessionOK {
		return errors.New("session expired")
	}
	return nil
}

func (i *fakeImporter) List(dl wait.Deadline, cursor string, _ map[string]string) (ops.Page, error) {
	p := i.p
	if p.hold != nil {
		if err := p.hold.Wait(dl); err != nil {
			return ops.Page{}, err
		}
	}
	p.listed++
	p.cursor = append(p.cursor, cursor)
	index := 0
	if cursor != "" {
		index = int(cursor[0] - '0')
	}
	if index >= len(p.pages) {
		return ops.Page{}, nil
	}
	page := ops.Page{Files: p.pages[index]}
	if index+1 < len(p.pages) {
		page.Cursor, page.HasMore = string(rune('0'+index+1)), true
	}
	return page, nil
}

func (i *fakeImporter) Download(dl wait.Deadline, key string, dst io.Writer) (int64, error) {
	p := i.p
	if p.stuck != nil {
		p.entered.Open()
		if err := p.stuck.Wait(wait.Quiesce.Start(p.clk)); err != nil {
			return 0, err
		}
	}
	if p.downloadHold != nil {
		if err := p.downloadHold.Wait(dl); err != nil {
			return 0, err
		}
	}
	if err := p.download[key]; err != nil {
		return 0, err
	}
	if key == p.spin {
		chunk := make([]byte, 64<<10)
		for {
			if _, err := dst.Write(chunk); err != nil {
				return 0, err
			}
		}
	}
	n, err := dst.Write(p.content[key])
	return int64(n), err
}

// rig is a catalog with two users and a primary Repository whose tree is a real
// directory, and the service over both.
type rig struct {
	t     *testing.T
	d     *catalogtest.DB
	clk   *clock.Fake
	fx    *repofstest.Fixture
	svc   *ops.Service
	reads *ops.Reads
	prov  *fakeProvider
	alice owner.UserID
	bob   owner.UserID
	admin owner.UserID
	repo  id.ID
	group *run.Group
	// admit, when set, refuses an admission.
	admit func(rid id.ID) error
	view  func(storagestore.Repo) storagestore.Repo
	// beforeStartRun, when set, runs as a start's run row is about to be written.
	beforeStartRun func()
	// afterStartRun runs once a start's run row is committed.
	afterStartRun func()
	// afterBeginCancel runs once a cancel's row is `cancelling`.
	afterBeginCancel func()
	// finishHold, when set, is waited for as the first run to release the
	// Repository's importing activity does so, after its row is final: the
	// goroutine has not yet returned. finishEntered opens as it is reached.
	finishHold, finishEntered *wait.Gate
	// commitsMade counts the staging commits created.
	commitsMade int
	// knowns is what each materialized file was bound with.
	knowns []scanstore.KnownContent
	// onCommit, when set, runs as a staging commit is about to be created.
	onCommit func()
	// stamper is the operations' Stamper (the zero one unless a test sets it);
	// wrap, when set, replaces the operations' Catalog with its answer.
	stamper access.Stamper
	wrap    func(ops.Catalog) ops.Catalog
}

// testCatalog is the operations' Catalog over catalogtest's real catalog: each
// method is one transaction or one snapshot of it.
type testCatalog struct {
	t    *testing.T
	d    *catalogtest.DB
	view func(storagestore.Repo) storagestore.Repo
	// beforeStartRun runs as StartRun begins, where a writer wait can run out.
	beforeStartRun   func()
	afterStartRun    func()
	afterBeginCancel func()
	onCommit         func()
	// bound sees what a materialized file is bound with.
	bound func(scanstore.KnownContent)
	// finishHold runs as a Repository's importing activity is released.
	finishHold func()
}

var _ ops.Catalog = (*testCatalog)(nil)

func rd[T any](c *testCatalog, r db.Read[T]) (T, error)  { return catalogtest.Read(c.t, c.d, r) }
func wr[T any](c *testCatalog, w db.Write[T]) (T, error) { return catalogtest.Write(c.t, c.d, w) }

var (
	credentials  = cloudstore.Credentials{}
	runs         = cloudstore.ImportRuns{}
	bindings     = cloudstore.Bindings{}
	cursors      = cloudstore.Cursors{}
	syncFiles    = cloudstore.SyncFiles{}
	commits      = uploadstore.StagingCommits{}
	repositories = storagestore.Repositories{}
)

func (c *testCatalog) Credential(_ wait.Deadline, s owner.Scope, cid id.ID) (cloud.Credential, error) {
	return rd(c, credentials.Get(s, cid))
}
func (c *testCatalog) CredentialByIdentity(_ wait.Deadline, s owner.Scope, p, h string) (*cloud.Credential, error) {
	return rd(c, credentials.ByIdentity(s, p, h))
}
func (c *testCatalog) CheckReconnect(_ wait.Deadline, s owner.Scope, cid id.ID, w bool) (cloud.Credential, error) {
	return rd(c, credentials.CheckReconnect(s, cid, w))
}
func (c *testCatalog) Run(_ wait.Deadline, s owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return rd(c, runs.Get(s, rid))
}
func (c *testCatalog) ActiveRun(_ wait.Deadline, s owner.Scope, repo id.ID) (*cloud.ImportRunState, error) {
	return rd(c, runs.Active(s, repo))
}
func (c *testCatalog) Bindings(_ wait.Deadline, s owner.Scope, repo id.ID) ([]cloud.Binding, error) {
	return rd(c, bindings.List(s, repo))
}
func (c *testCatalog) Repository(_ access.Stamper, _ wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	f, err := rd(c, repositories.ByID(rid))
	if err != nil {
		return access.Stamped[storagestore.Found]{}, err
	}
	if c.view != nil && f.Found {
		f.Repo = c.view(f.Repo)
	}
	return access.Stamped[storagestore.Found]{Value: f}, nil
}
func (c *testCatalog) Cursor(_ wait.Deadline, s cloud.Source) (string, error) {
	return rd(c, cursors.Get(s))
}
func (c *testCatalog) NeedsDownload(_ wait.Deadline, s cloud.Source, k, e string) (bool, error) {
	return rd(c, syncFiles.NeedsDownload(s, k, e))
}
func (c *testCatalog) Commit(_ wait.Deadline, cid id.ID) (*upload.StagingCommit, error) {
	return rd(c, commits.Get(owner.System(), cid))
}
func (c *testCatalog) Recorded(_ wait.Deadline, repo id.ID, hash string) (*compose.RecordedEntry, error) {
	return rd(c, compose.Recorded(repo, hash))
}
func (c *testCatalog) CreateCredential(_ wait.Deadline, s owner.Scope, a owner.UserID, n cloudstore.NewCredential) (cloudstore.CreatedCredential, error) {
	return wr(c, credentials.Create(s, a, n))
}
func (c *testCatalog) Verify(_ wait.Deadline, s owner.Scope, cid id.ID, p bool, r *cloudstore.AuthResult) (cloud.Credential, error) {
	return wr(c, credentials.Verify(s, cid, p, r))
}
func (c *testCatalog) Disconnect(_ wait.Deadline, s owner.Scope, cid id.ID) (cloud.Credential, error) {
	return wr(c, credentials.Disconnect(s, cid))
}
func (c *testCatalog) ReconnectSession(_ wait.Deadline, s owner.Scope, cid id.ID) (cloud.Credential, error) {
	return wr(c, credentials.ReconnectSession(s, cid))
}
func (c *testCatalog) ReconnectPassword(_ wait.Deadline, s owner.Scope, cid id.ID, r cloudstore.AuthResult) (cloud.Credential, error) {
	return wr(c, credentials.ReconnectPassword(s, cid, r))
}
func (c *testCatalog) Remove(_ wait.Deadline, s owner.Scope, cid id.ID) (cloudstore.Removed, error) {
	return wr(c, credentials.Remove(s, cid))
}
func (c *testCatalog) Bind(_ wait.Deadline, s owner.Scope, r cloudstore.BindRequest) (cloud.Binding, error) {
	return wr(c, bindings.Bind(s, r))
}
func (c *testCatalog) StartRun(dl wait.Deadline, s owner.Scope, r cloudstore.StartRequest) (cloud.ImportRun, error) {
	if c.beforeStartRun != nil {
		c.beforeStartRun()
	}
	if err := dl.Err(); err != nil {
		return cloud.ImportRun{}, err
	}
	got, err := wr(c, runs.Start(s, r))
	if err == nil && c.afterStartRun != nil {
		c.afterStartRun()
	}
	return got, err
}
func (c *testCatalog) ResumeRun(dl wait.Deadline, s owner.Scope, previous, rid id.ID) (cloud.ImportRun, error) {
	if c.beforeStartRun != nil {
		c.beforeStartRun()
	}
	if err := dl.Err(); err != nil {
		return cloud.ImportRun{}, err
	}
	got, err := wr(c, runs.Resume(s, previous, rid, nil))
	if err == nil && c.afterStartRun != nil {
		c.afterStartRun()
	}
	return got, err
}
func (c *testCatalog) BeginCancel(_ wait.Deadline, s owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	got, err := wr(c, runs.BeginCancel(s, rid))
	if err == nil && c.afterBeginCancel != nil {
		c.afterBeginCancel()
	}
	return got, err
}
func (c *testCatalog) FinalizeCancel(_ wait.Deadline, s owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return wr(c, runs.FinalizeCancel(s, rid))
}
func (c *testCatalog) BeginActivity(dl wait.Deadline, repo id.ID, holder string) error {
	if err := dl.Err(); err != nil {
		return err
	}
	_, err := wr(c, repositories.BeginActivity(repo, storage.ActivityImporting, holder))
	return err
}
func (c *testCatalog) FinishActivity(dl wait.Deadline, repo id.ID, holder string) error {
	if c.finishHold != nil {
		c.finishHold()
	}
	if err := dl.Err(); err != nil {
		return err
	}
	_, err := wr(c, repositories.FinishActivity(repo, storage.ActivityImporting, holder))
	return err
}
func (c *testCatalog) MarkStarted(dl wait.Deadline, rid id.ID) error {
	if err := dl.Err(); err != nil {
		return err
	}
	_, err := wr(c, runs.MarkStarted(owner.System(), rid))
	return err
}
func (c *testCatalog) AddCounts(dl wait.Deadline, rid id.ID, k cloudstore.Counts) error {
	if err := dl.Err(); err != nil {
		return err
	}
	_, err := wr(c, runs.AddCounts(owner.System(), rid, k))
	return err
}
func (c *testCatalog) FinishRun(dl wait.Deadline, rid id.ID, f cloud.Finish, text string) (cloudstore.Finished, error) {
	if err := dl.Err(); err != nil {
		return cloudstore.Finished{}, err
	}
	return wr(c, runs.Finish(owner.System(), rid, f, text))
}
func (c *testCatalog) ForceAuthFailed(_ wait.Deadline, cid id.ID) error {
	_, err := wr(c, credentials.ForceAuthFailed(owner.System(), cid))
	return err
}
func (c *testCatalog) SaveCursor(_ wait.Deadline, s cloud.Source, cursor string) error {
	_, err := wr(c, cursors.Save(s, cursor))
	return err
}
func (c *testCatalog) MarkSynced(_ wait.Deadline, s cloud.Source, k, e string, a id.ID) error {
	_, err := wr(c, syncFiles.Mark(s, k, e, a))
	return err
}
func (c *testCatalog) Recover(wait.Deadline) (cloudstore.Recovered, error) {
	return wr(c, runs.Recover(owner.System()))
}
func (c *testCatalog) CreateCommit(_ wait.Deadline, n uploadstore.New) (id.ID, error) {
	if c.onCommit != nil {
		c.onCommit()
	}
	created, err := wr(c, commits.Create(owner.System(), n))
	return created.Commit, err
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
func (c *testCatalog) QuarantineCommit(_ wait.Deadline, cid id.ID, failed, code, detail string) error {
	_, err := wr(c, commits.Quarantine(owner.System(), cid, failed, code, detail))
	return err
}
func (c *testCatalog) BindKnown(_ wait.Deadline, k scanstore.KnownContent, facts *sidecar.Record) (compose.Bound, error) {
	if c.bound != nil {
		c.bound(k)
	}
	return wr(c, compose.BindKnown(owner.System(), k, facts))
}

// readCatalog is the read seam of the Read routes over the same catalog.
type readCatalog struct{ c *testCatalog }

func (r readCatalog) Credentials(_ *catalog.Reader, _ wait.Deadline, s owner.Scope) ([]cloud.Credential, error) {
	return rd(r.c, credentials.List(s))
}
func (r readCatalog) Credential(_ *catalog.Reader, _ wait.Deadline, s owner.Scope, cid id.ID) (cloud.Credential, error) {
	return rd(r.c, credentials.Get(s, cid))
}
func (r readCatalog) Run(_ *catalog.Reader, _ wait.Deadline, s owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return rd(r.c, runs.Get(s, rid))
}
func (r readCatalog) Bindings(_ *catalog.Reader, _ wait.Deadline, s owner.Scope, repo id.ID) ([]cloud.Binding, error) {
	return rd(r.c, bindings.List(s, repo))
}

func newRig(t *testing.T) *rig {
	t.Helper()
	return newRigWith(t, nil)
}

// newRigWith is newRig with the fixture's options; adjust, when set, sees the
// rig before its service is built.
func newRigWith(t *testing.T, adjust func(*rig), opts ...repofstest.Option) *rig {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		pipelinestore.Schema, sidecarstore.Schema, albumstore.Schema, uploadstore.Schema, scanstore.Schema, cloudstore.Schema)
	d.SetNow(epoch)
	clk := clock.NewFake(epoch)
	r := &rig{t: t, d: d, clk: clk, fx: repofstest.New(t, repofs.StrategyFlat, "", opts...), repo: id.Nth(1000), group: run.NewGroup(clk)}
	reg := func(name string) owner.UserID {
		got, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{
			Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name),
		}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return got.User.ID
	}
	r.admin, r.alice, r.bob = reg("admin"), reg("alice"), reg("bob")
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
	r.prov = &fakeProvider{t: t, dir: t.TempDir(), sessionOK: true, clk: clk, content: map[string][]byte{}, download: map[string]error{}}
	if adjust != nil {
		adjust(r)
	}
	r.build(r.runsInGroup)
	t.Cleanup(func() {
		r.group.Stop()
		_, _ = r.group.Wait(wait.Shutdown.Start(clk))
	})
	return r
}

// build makes the service; how a run's goroutine starts is the test's choice.
func (r *rig) build(goFn func(string, func(wait.Deadline))) {
	cat := &testCatalog{t: r.t, d: r.d, bound: func(k scanstore.KnownContent) { r.knowns = append(r.knowns, k) }, beforeStartRun: func() {
		if r.beforeStartRun != nil {
			r.beforeStartRun()
		}
	}}
	cat.afterStartRun = func() {
		if r.afterStartRun != nil {
			r.afterStartRun()
		}
	}
	cat.afterBeginCancel = func() {
		if r.afterBeginCancel != nil {
			r.afterBeginCancel()
		}
	}
	cat.onCommit = func() {
		r.commitsMade++
		if r.onCommit != nil {
			r.onCommit()
		}
	}
	var held atomic.Bool
	cat.finishHold = func() {
		// Only the first release is held: a later one is another run's.
		if r.finishHold == nil || held.Swap(true) {
			return
		}
		r.finishEntered.Open()
		_ = r.finishHold.Wait(wait.Quiesce.Start(r.clk))
	}
	cat.view = func(row storagestore.Repo) storagestore.Repo {
		if r.view != nil {
			return r.view(row)
		}
		return row
	}
	var opsCat ops.Catalog = cat
	if r.wrap != nil {
		opsCat = r.wrap(cat)
	}
	r.svc = ops.New(ops.Config{
		Catalog:   opsCat,
		Stamper:   r.stamper,
		Providers: ops.NewRegistry(r.prov),
		Admit: func(_ *catalog.Reader, _ wait.Deadline, rid id.ID, _ uint64) (proof.Admission, error) {
			if r.admit != nil {
				if err := r.admit(rid); err != nil {
					return proof.Admission{}, err
				}
			}
			return proof.MintAdmission(rid, 1), nil
		},
		Upload: r.fx.Gen.Upload, Scan: r.fx.Scan, Sidecars: r.fx.Gen.Sidecars, Go: goFn,
		Clock: r.clk, IDs: &id.Sequence{},
	})
	r.reads = ops.NewReads(ops.ReadsConfig{Catalog: readCatalog{cat}, Providers: ops.NewRegistry(r.prov).Descriptors(), Clock: r.clk})
}

// runsInGroup starts a run's goroutine on the rig's group.
func (r *rig) runsInGroup(name string, f func(wait.Deadline)) { r.group.Go(name, f) }

// settle waits for every goroutine of the rig's group to end.
func (r *rig) settle() {
	r.t.Helper()
	if _, err := r.group.Wait(wait.Quiesce.Start(r.clk)); err != nil {
		r.t.Fatal(err)
	}
}

func configOf(m repofs.RepoMarker) []byte {
	return []byte(`{"storage_strategy":"` + string(m.Strategy()) + `","local_settings":{"handle_duplicate_filenames":"` + string(m.Duplicate()) + `"}}`)
}

// rq is the request of a step of a test: every budget starts at the test's clock.
func (r *rig) rq() ops.Request { return ops.Within(wait.Quiesce.Start(r.clk)) }

func (r *rig) access(u owner.UserID) ops.Access { return ops.Access{User: u, Admin: u == r.admin} }

// credential creates a connected credential of a user.
func (r *rig) credential(u owner.UserID, name string) cloud.Credential {
	r.t.Helper()
	out, err := r.svc.CreateCredential(r.rq(), ops.CreateIn{Provider: "fake", Inputs: map[string]string{"username": name, "password": "pw"}, Access: r.access(u)})
	if err != nil {
		r.t.Fatal(err)
	}
	return out.Credential
}

// snapshotFiles are the media files of the tree outside `.lumilio`.
func (r *rig) mediaFiles() map[string]string {
	r.t.Helper()
	out := map[string]string{}
	for name, node := range repofstest.Snapshot(r.t, r.fx.Dir) {
		if strings.HasPrefix(name, ".lumilio") || node.Mode.IsDir() {
			continue
		}
		out[name] = node.Content
	}
	return out
}

func cloudCredential(dir string) cloud.Credential { return cloud.Credential{ArtifactDir: dir} }
