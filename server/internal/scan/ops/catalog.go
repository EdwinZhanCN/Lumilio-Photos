package ops

import (
	"errors"

	"lumilio.dev/server/internal/asset"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/compose"
	scanstore "lumilio.dev/server/internal/scan/store"
	storage "lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of the stores that a request, a delivery or a loop makes. The
// production form (NewCatalog) puts each read on a snapshot of the reader and
// each write on its lane under its budget; a test gives the operations a
// Catalog of its own, so what is tested is the operations' decisions and the
// transaction bodies are tested in scan/store and scan/compose. A read takes
// the request's reader, or the generation's own when it is nil.
type Catalog interface {
	// Repository reads the Repository's row through access.View: a handle made
	// from it carries the Stamped cutover (DESIGN 11, amendment 530).
	Repository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error)
	Repositories(r *catalog.Reader, dl wait.Deadline) ([]storagestore.Repo, error)
	User(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (authstore.Found, error)

	Current(r *catalog.Reader, dl wait.Deadline, rid id.ID) (scanstore.Current, error)

	// Request is the request of a person (Foreground) or of a loop (Background).
	Request(l Lane, dl wait.Deadline, rid id.ID, req scan.Request) (scanstore.Requested, error)
	Cancel(dl wait.Deadline, rid, sid id.ID) (scan.Scan, error)

	// The steps of a walk turn, each one transaction on the background lane.
	Begin(dl wait.Deadline, rid id.ID) (scanstore.Begun, error)
	Advance(dl wait.Deadline, p scanstore.Progress) (scan.Scan, error)
	Finish(dl wait.Deadline, e scanstore.Ending) (scan.Scan, error)
	ApplyDirectory(dl wait.Deadline, c scanstore.DirectoryCommit) (scanstore.Applied, error)
	Sweep(dl wait.Deadline, c scanstore.SweepCommit) (scanstore.Applied, error)

	// The reads of the walk and the hash pass.
	Children(r *catalog.Reader, dl wait.Deadline, rid id.ID, directoryKey string) ([]scan.Row, error)
	LiveDirectory(r *catalog.Reader, dl wait.Deadline, rid id.ID, pathKey string) (compose.Directory, error)
	LiveUnder(r *catalog.Reader, dl wait.Deadline, rid id.ID, directory, before string, limit int64) ([]scan.Row, error)
	Pending(r *catalog.Reader, dl wait.Deadline, rid id.ID, limit int64) ([]scan.Row, error)

	CommitHash(dl wait.Deadline, h compose.HashCommit) (compose.Hashed, error)
	MarkUnsupported(dl wait.Deadline, entry id.ID, revision int64, st asset.Stat) error

	// AlbumsHolding is the album_count of a detach preview.
	AlbumsHolding(r *catalog.Reader, dl wait.Deadline, rid id.ID) (int64, error)

	// The hand-off of the initial scan of a registered Repository.
	PendingInitialScans(dl wait.Deadline) ([]storage.OperationRow, error)
	InitialScanQueued(dl wait.Deadline, operation string) error
}

// Lane is the writer a transaction goes through (DESIGN 6.1, amendment 413): a
// request's own writes on the foreground writer, the loops' and the
// deliveries' on the background one.
type Lane uint8

// The two lanes.
const (
	Foreground Lane = iota
	Background
)

// NewCatalog is the Catalog over the generation's catalog.
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg, bg *catalog.Writer
}

func (c liveCatalog) rd(r *catalog.Reader) *catalog.Reader {
	if r == nil {
		return c.reader
	}
	return r
}

var (
	repositories = storagestore.Repositories{}
	operations   = storagestore.Operations{}
	scans        = scanstore.Scans{}
	commits      = scanstore.Commits{}
)

func (c liveCatalog) Repository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	return access.View(st, c.rd(r), dl.Within(wait.ReadSnapshot), repositories.ByID(rid))
}

func (c liveCatalog) Repositories(r *catalog.Reader, dl wait.Deadline) ([]storagestore.Repo, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.List())
}

func (c liveCatalog) User(r *catalog.Reader, dl wait.Deadline, user owner.UserID) (authstore.Found, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), authstore.Users{}.Lookup(user))
}

func (c liveCatalog) Current(r *catalog.Reader, dl wait.Deadline, rid id.ID) (scanstore.Current, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), scans.Current(rid))
}

func (c liveCatalog) Request(l Lane, dl wait.Deadline, rid id.ID, req scan.Request) (scanstore.Requested, error) {
	if l == Foreground {
		return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), scans.Request(rid, req))
	}
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), scans.Request(rid, req))
}

func (c liveCatalog) Cancel(dl wait.Deadline, rid, sid id.ID) (scan.Scan, error) {
	return catalog.Transact(c.fg, dl.Within(wait.WriteForeground), scans.Cancel(rid, sid))
}

func (c liveCatalog) Begin(dl wait.Deadline, rid id.ID) (scanstore.Begun, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), scans.Begin(rid))
}

func (c liveCatalog) Advance(dl wait.Deadline, p scanstore.Progress) (scan.Scan, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), scans.Advance(p))
}

func (c liveCatalog) Finish(dl wait.Deadline, e scanstore.Ending) (scan.Scan, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), scans.Finish(e))
}

func (c liveCatalog) ApplyDirectory(dl wait.Deadline, d scanstore.DirectoryCommit) (scanstore.Applied, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.ApplyDirectory(d))
}

func (c liveCatalog) Sweep(dl wait.Deadline, s scanstore.SweepCommit) (scanstore.Applied, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), commits.Sweep(s))
}

func (c liveCatalog) Children(r *catalog.Reader, dl wait.Deadline, rid id.ID, key string) ([]scan.Row, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.Children(rid, key))
}

func (c liveCatalog) LiveDirectory(r *catalog.Reader, dl wait.Deadline, rid id.ID, key string) (compose.Directory, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.LiveDirectory(rid, key))
}

func (c liveCatalog) LiveUnder(r *catalog.Reader, dl wait.Deadline, rid id.ID, directory, before string, limit int64) ([]scan.Row, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.LiveUnder(rid, directory, before, limit))
}

func (c liveCatalog) Pending(r *catalog.Reader, dl wait.Deadline, rid id.ID, limit int64) ([]scan.Row, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.Pending(rid, limit))
}

func (c liveCatalog) CommitHash(dl wait.Deadline, h compose.HashCommit) (compose.Hashed, error) {
	return catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.CommitHash(owner.System(), h))
}

func (c liveCatalog) MarkUnsupported(dl wait.Deadline, entry id.ID, revision int64, st asset.Stat) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), compose.MarkUnsupported(entry, revision, st))
	return err
}

func (c liveCatalog) PendingInitialScans(dl wait.Deadline) ([]storage.OperationRow, error) {
	return catalog.View(c.reader, dl.Within(wait.ReadSnapshot), operations.PendingInitialScans())
}

func (c liveCatalog) InitialScanQueued(dl wait.Deadline, operation string) error {
	_, err := catalog.Transact(c.bg, dl.Within(wait.WriteBackground), operations.PatchInitialScanQueued(operation))
	return err
}

func (c liveCatalog) AlbumsHolding(r *catalog.Reader, dl wait.Deadline, rid id.ID) (int64, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.AlbumsHolding(rid))
}

// NewReadCatalog is the ReadCatalog over the request's reader (DESIGN 9.3): it
// holds nothing, and each method reads on the reader it is given.
func NewReadCatalog() ReadCatalog { return liveReads{} }

type liveReads struct{}

func (liveReads) Get(r *catalog.Reader, dl wait.Deadline, rid, sid id.ID) (scan.Scan, error) {
	if r == nil {
		return scan.Scan{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), scans.Get(rid, sid))
}

func (liveReads) Latest(r *catalog.Reader, dl wait.Deadline, rid id.ID) (scan.Scan, error) {
	if r == nil {
		return scan.Scan{}, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), scans.Latest(rid))
}

func (liveReads) List(r *catalog.Reader, dl wait.Deadline, rid id.ID, limit, offset int64) ([]scan.Scan, error) {
	if r == nil {
		return nil, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), scans.List(rid, limit, offset))
}

var errNoReader = errors.New("scan: a read needs the request's reader")
