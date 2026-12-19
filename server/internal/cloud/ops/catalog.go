package ops

import (
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/cloud"
	cloudstore "lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// Catalog is what the operations ask of the catalog. The reads run on the
// generation's reader; a request's own writes run on the foreground lane and
// every write of a run on the background lane (DESIGN 6.1). A test gives the
// operations the catalog of catalogtest, so what is tested is the operations'
// own decisions and the statements are tested in cloud/store and
// upload/compose.
type Catalog interface {
	// Reads.
	Credential(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error)
	CredentialByIdentity(dl wait.Deadline, scope owner.Scope, provider, identityHash string) (*cloud.Credential, error)
	CheckReconnect(dl wait.Deadline, scope owner.Scope, cid id.ID, withPassword bool) (cloud.Credential, error)
	Run(dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error)
	ActiveRun(dl wait.Deadline, scope owner.Scope, repository id.ID) (*cloud.ImportRunState, error)
	Bindings(dl wait.Deadline, scope owner.Scope, repository id.ID) ([]cloud.Binding, error)
	// Repository reads the Repository's row through access.View: a handle made
	// from it carries the Stamped cutover (DESIGN 11, amendment 530).
	Repository(st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error)
	Cursor(dl wait.Deadline, s cloud.Source) (string, error)
	NeedsDownload(dl wait.Deadline, s cloud.Source, key, etag string) (bool, error)
	Commit(dl wait.Deadline, cid id.ID) (*upload.StagingCommit, error)
	Recorded(dl wait.Deadline, repository id.ID, hash string) (*compose.RecordedEntry, error)

	// A request's writes (foreground lane).
	CreateCredential(dl wait.Deadline, scope owner.Scope, actor owner.UserID, n cloudstore.NewCredential) (cloudstore.CreatedCredential, error)
	Verify(dl wait.Deadline, scope owner.Scope, cid id.ID, pending bool, res *cloudstore.AuthResult) (cloud.Credential, error)
	Disconnect(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error)
	ReconnectSession(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error)
	ReconnectPassword(dl wait.Deadline, scope owner.Scope, cid id.ID, res cloudstore.AuthResult) (cloud.Credential, error)
	Remove(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloudstore.Removed, error)
	Bind(dl wait.Deadline, scope owner.Scope, r cloudstore.BindRequest) (cloud.Binding, error)
	StartRun(dl wait.Deadline, scope owner.Scope, r cloudstore.StartRequest) (cloud.ImportRun, error)
	ResumeRun(dl wait.Deadline, scope owner.Scope, previous, run id.ID) (cloud.ImportRun, error)
	BeginCancel(dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error)
	FinalizeCancel(dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error)
	BeginActivity(dl wait.Deadline, repository id.ID, holder string) error

	// A run's writes (background lane).
	FinishActivity(dl wait.Deadline, repository id.ID, holder string) error
	MarkStarted(dl wait.Deadline, rid id.ID) error
	AddCounts(dl wait.Deadline, rid id.ID, c cloudstore.Counts) error
	FinishRun(dl wait.Deadline, rid id.ID, f cloud.Finish, errText string) (cloudstore.Finished, error)
	ForceAuthFailed(dl wait.Deadline, cid id.ID) error
	SaveCursor(dl wait.Deadline, s cloud.Source, cursor string) error
	MarkSynced(dl wait.Deadline, s cloud.Source, key, etag string, asset id.ID) error
	Recover(dl wait.Deadline) (cloudstore.Recovered, error)

	// The steps of a materialize, each one transaction.
	CreateCommit(dl wait.Deadline, n uploadstore.New) (id.ID, error)
	Claim(dl wait.Deadline, cid id.ID) (upload.StagingCommit, error)
	SetTarget(dl wait.Deadline, cid id.ID, target string) error
	MarkOnDisk(dl wait.Deadline, cid id.ID, target string) error
	Complete(dl wait.Deadline, cid, entry, asset id.ID) error
	QuarantineCommit(dl wait.Deadline, cid id.ID, failedPath, code, detail string) error
	BindKnown(dl wait.Deadline, k scanstore.KnownContent, facts *sidecar.Record) (compose.Bound, error)
}

// NewCatalog is the Catalog over the generation's reader and writers.
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{r: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	r      *catalog.Reader
	fg, bg *catalog.Writer
}

var (
	credentials  = cloudstore.Credentials{}
	runs         = cloudstore.ImportRuns{}
	bindings     = cloudstore.Bindings{}
	cursors      = cloudstore.Cursors{}
	syncFiles    = cloudstore.SyncFiles{}
	commits      = uploadstore.StagingCommits{}
	repositories = storagestore.Repositories{}
)

func (c liveCatalog) Credential(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), credentials.Get(scope, cid))
}

func (c liveCatalog) CredentialByIdentity(dl wait.Deadline, scope owner.Scope, provider, identityHash string) (*cloud.Credential, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), credentials.ByIdentity(scope, provider, identityHash))
}

func (c liveCatalog) CheckReconnect(dl wait.Deadline, scope owner.Scope, cid id.ID, withPassword bool) (cloud.Credential, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), credentials.CheckReconnect(scope, cid, withPassword))
}

func (c liveCatalog) Run(dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), runs.Get(scope, rid))
}

func (c liveCatalog) ActiveRun(dl wait.Deadline, scope owner.Scope, repository id.ID) (*cloud.ImportRunState, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), runs.Active(scope, repository))
}

func (c liveCatalog) Bindings(dl wait.Deadline, scope owner.Scope, repository id.ID) ([]cloud.Binding, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), bindings.List(scope, repository))
}

func (c liveCatalog) Repository(st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	return access.View(st, c.r, dl.Within(wait.ReadSnapshot), repositories.ByID(rid))
}

func (c liveCatalog) Cursor(dl wait.Deadline, s cloud.Source) (string, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), cursors.Get(s))
}

func (c liveCatalog) NeedsDownload(dl wait.Deadline, s cloud.Source, key, etag string) (bool, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), syncFiles.NeedsDownload(s, key, etag))
}

func (c liveCatalog) Commit(dl wait.Deadline, cid id.ID) (*upload.StagingCommit, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), commits.Get(owner.System(), cid))
}

func (c liveCatalog) Recorded(dl wait.Deadline, repository id.ID, hash string) (*compose.RecordedEntry, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), compose.Recorded(repository, hash))
}

func (c liveCatalog) CreateCredential(dl wait.Deadline, scope owner.Scope, actor owner.UserID, n cloudstore.NewCredential) (cloudstore.CreatedCredential, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), credentials.Create(scope, actor, n))
}

func (c liveCatalog) Verify(dl wait.Deadline, scope owner.Scope, cid id.ID, pending bool, res *cloudstore.AuthResult) (cloud.Credential, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), credentials.Verify(scope, cid, pending, res))
}

func (c liveCatalog) Disconnect(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), credentials.Disconnect(scope, cid))
}

func (c liveCatalog) ReconnectSession(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloud.Credential, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), credentials.ReconnectSession(scope, cid))
}

func (c liveCatalog) ReconnectPassword(dl wait.Deadline, scope owner.Scope, cid id.ID, res cloudstore.AuthResult) (cloud.Credential, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), credentials.ReconnectPassword(scope, cid, res))
}

func (c liveCatalog) Remove(dl wait.Deadline, scope owner.Scope, cid id.ID) (cloudstore.Removed, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), credentials.Remove(scope, cid))
}

func (c liveCatalog) Bind(dl wait.Deadline, scope owner.Scope, r cloudstore.BindRequest) (cloud.Binding, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), bindings.Bind(scope, r))
}

func (c liveCatalog) StartRun(dl wait.Deadline, scope owner.Scope, r cloudstore.StartRequest) (cloud.ImportRun, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), runs.Start(scope, r))
}

func (c liveCatalog) ResumeRun(dl wait.Deadline, scope owner.Scope, previous, run id.ID) (cloud.ImportRun, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), runs.Resume(scope, previous, run, nil))
}

func (c liveCatalog) BeginCancel(dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), runs.BeginCancel(scope, rid))
}

func (c liveCatalog) FinalizeCancel(dl wait.Deadline, scope owner.Scope, rid id.ID) (cloud.ImportRun, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), runs.FinalizeCancel(scope, rid))
}

func (c liveCatalog) BeginActivity(dl wait.Deadline, repository id.ID, holder string) error {
	_, err := catalog.Transact(c.fg, dl.Within(wait.WriteForeground), repositories.BeginActivity(repository, storage.ActivityImporting, holder))
	return err
}

func (c liveCatalog) FinishActivity(dl wait.Deadline, repository id.ID, holder string) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), repositories.FinishActivity(repository, storage.ActivityImporting, holder))
	return err
}

func (c liveCatalog) MarkStarted(dl wait.Deadline, rid id.ID) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), runs.MarkStarted(owner.System(), rid))
	return err
}

func (c liveCatalog) AddCounts(dl wait.Deadline, rid id.ID, k cloudstore.Counts) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), runs.AddCounts(owner.System(), rid, k))
	return err
}

func (c liveCatalog) FinishRun(dl wait.Deadline, rid id.ID, f cloud.Finish, errText string) (cloudstore.Finished, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), runs.Finish(owner.System(), rid, f, errText))
}

func (c liveCatalog) ForceAuthFailed(dl wait.Deadline, cid id.ID) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), credentials.ForceAuthFailed(owner.System(), cid))
	return err
}

func (c liveCatalog) SaveCursor(dl wait.Deadline, s cloud.Source, cursor string) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), cursors.Save(s, cursor))
	return err
}

func (c liveCatalog) MarkSynced(dl wait.Deadline, s cloud.Source, key, etag string, asset id.ID) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), syncFiles.Mark(s, key, etag, asset))
	return err
}

func (c liveCatalog) Recover(dl wait.Deadline) (cloudstore.Recovered, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), runs.Recover(owner.System()))
}

func (c liveCatalog) CreateCommit(dl wait.Deadline, n uploadstore.New) (id.ID, error) {
	created, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.Create(owner.System(), n))
	return created.Commit, err
}

func (c liveCatalog) Claim(dl wait.Deadline, cid id.ID) (upload.StagingCommit, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.Claim(owner.System(), cid))
}

func (c liveCatalog) SetTarget(dl wait.Deadline, cid id.ID, target string) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.SetTarget(owner.System(), cid, target))
	return err
}

func (c liveCatalog) MarkOnDisk(dl wait.Deadline, cid id.ID, target string) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.MarkOnDisk(owner.System(), cid, target))
	return err
}

func (c liveCatalog) Complete(dl wait.Deadline, cid, entry, asset id.ID) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.Complete(owner.System(), cid, entry, asset))
	return err
}

func (c liveCatalog) QuarantineCommit(dl wait.Deadline, cid id.ID, failedPath, code, detail string) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.Quarantine(owner.System(), cid, failedPath, code, detail))
	return err
}

func (c liveCatalog) BindKnown(dl wait.Deadline, k scanstore.KnownContent, facts *sidecar.Record) (compose.Bound, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.BindKnown(owner.System(), k, facts))
}
