package ops

import (
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/repofs/access"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/sidecar"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/compose"
	uploadstore "lumilio.dev/server/internal/upload/store"
)

// Catalog is what the operations ask of the catalog. The reads run on the
// generation's reader; the commit of an accepted upload is a request's own and
// runs on the foreground lane, every other write is a delivery's and runs on the
// background lane (DESIGN 6.1). A test gives the operations the catalog of
// catalogtest, so what is tested is the operations' own decisions and the
// statements are tested in upload/store and upload/compose.
type Catalog interface {
	// Repository and Primary read a Repository's row through access.View: a
	// handle made from it carries the Stamped cutover (DESIGN 11, amendment 530).
	Repository(st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error)
	Primary(st access.Stamper, dl wait.Deadline) (access.Stamped[storagestore.Found], error)
	Repositories(dl wait.Deadline) ([]storagestore.Repo, error)

	// Enqueue is the upload commit: the staging commit and its ingest receipt.
	Enqueue(dl wait.Deadline, user owner.UserID, n uploadstore.New) (uploadstore.Created, error)
	// Precheck reads the matches of the scope sc only (DESIGN 6.3, amendment 571).
	Precheck(dl wait.Deadline, sc owner.Scope, repository id.ID, files []compose.File) ([]*compose.Match, error)
	PendingPaths(dl wait.Deadline, repository id.ID) ([]string, error)

	// The steps of a materialize, each one transaction.
	Commit(dl wait.Deadline, cid id.ID) (*upload.StagingCommit, error)
	Claim(dl wait.Deadline, cid id.ID) (upload.StagingCommit, error)
	SetTarget(dl wait.Deadline, cid id.ID, target string) error
	MarkOnDisk(dl wait.Deadline, cid id.ID, target string) error
	Complete(dl wait.Deadline, cid, entry, asset id.ID) error
	Quarantine(dl wait.Deadline, cid id.ID, failedPath, code, detail string) error
	Recorded(dl wait.Deadline, repository id.ID, hash string) (*compose.RecordedEntry, error)
	Bind(dl wait.Deadline, k scanstore.KnownContent, facts *sidecar.Record) error
	SettleIngest(dl wait.Deadline, rid, cid id.ID, code string) (receiptstore.Outcome, error)
}

// NewCatalog is the Catalog over the generation's reader and writers.
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{r: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	r      *catalog.Reader
	fg, bg *catalog.Writer
}

var commits = uploadstore.StagingCommits{}

func (c liveCatalog) Repository(st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	return access.View(st, c.r, dl.Within(wait.ReadSnapshot), storagestore.Repositories{}.ByID(rid))
}

func (c liveCatalog) Primary(st access.Stamper, dl wait.Deadline) (access.Stamped[storagestore.Found], error) {
	return access.View(st, c.r, dl.Within(wait.ReadSnapshot), storagestore.Repositories{}.Primary())
}

func (c liveCatalog) Repositories(dl wait.Deadline) ([]storagestore.Repo, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), storagestore.Repositories{}.List())
}

func (c liveCatalog) Enqueue(dl wait.Deadline, user owner.UserID, n uploadstore.New) (uploadstore.Created, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), commits.Enqueue(owner.Of(user), n))
}

func (c liveCatalog) Precheck(dl wait.Deadline, sc owner.Scope, repository id.ID, files []compose.File) ([]*compose.Match, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), compose.Precheck(sc, repository, files))
}

func (c liveCatalog) PendingPaths(dl wait.Deadline, repository id.ID) ([]string, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), compose.PendingPaths(repository))
}

func (c liveCatalog) Commit(dl wait.Deadline, cid id.ID) (*upload.StagingCommit, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), commits.Get(owner.System(), cid))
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

func (c liveCatalog) Quarantine(dl wait.Deadline, cid id.ID, failedPath, code, detail string) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.Quarantine(owner.System(), cid, failedPath, code, detail))
	return err
}

func (c liveCatalog) Recorded(dl wait.Deadline, repository id.ID, hash string) (*compose.RecordedEntry, error) {
	return catalog.View(c.r, dl.Within(wait.ReadSnapshot), compose.Recorded(repository, hash))
}

// Bind is the known-content bind of a materialized file, in one transaction
// (compose.BindKnown); facts is the sidecar read at the target, nil when none.
func (c liveCatalog) Bind(dl wait.Deadline, k scanstore.KnownContent, facts *sidecar.Record) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.BindKnown(owner.System(), k, facts))
	return err
}

func (c liveCatalog) SettleIngest(dl wait.Deadline, rid, cid id.ID, code string) (receiptstore.Outcome, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), receiptstore.Receipts{}.SettleIngest(rid, cid, code))
}
