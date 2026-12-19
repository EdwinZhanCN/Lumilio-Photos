package ops

import (
	"encoding/json"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/store"
)

// Lane is the writer a transaction goes through (DESIGN 6.1, amendment 413):
// a request's own writes on the foreground writer, the loops' and the
// recoveries' on the background one.
type Lane uint8

// The two lanes.
const (
	Foreground Lane = iota
	Background
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of the stores that a command, a read or a loop makes. Its
// production form (NewCatalog) puts each read on a snapshot of the reader and
// each write on its lane under its budget; a test gives the operations a
// Catalog of its own, so what is tested is the operations' decisions and the
// transaction bodies are tested in storage/store and storage/compose. A read
// takes the request's reader, or the generation's own when it is nil (a Write
// route has none).
type Catalog interface {
	Repository(r *catalog.Reader, dl wait.Deadline, rid id.ID) (store.Found, error)
	Repositories(r *catalog.Reader, dl wait.Deadline) ([]store.Repo, error)
	// StampedRepository and StampedRepositories are Repository and
	// Repositories through access.View, for the rows a handle or an admission
	// is made from: the Stamped cutover was read before the snapshot (DESIGN
	// 11, amendment 530).
	StampedRepository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[store.Found], error)
	StampedRepositories(r *catalog.Reader, st access.Stamper, dl wait.Deadline) (access.Stamped[[]store.Repo], error)
	Location(r *catalog.Reader, dl wait.Deadline, lid id.ID) (store.LocationFound, error)
	Locations(r *catalog.Reader, dl wait.Deadline) ([]storage.Location, error)
	DefaultLocation(r *catalog.Reader, dl wait.Deadline) (store.LocationFound, error)
	LocationChildren(r *catalog.Reader, dl wait.Deadline, lid id.ID) (int64, error)
	// FreshFacts are the counts DecideFreshDefault decides on for the registered
	// default old (DESIGN 8.2 step 4, amendment 455).
	FreshFacts(r *catalog.Reader, dl wait.Deadline, old id.ID) (storage.FreshFacts, error)
	OperationByID(r *catalog.Reader, dl wait.Deadline, opID string) (store.OperationFound, error)
	OperationByRequest(r *catalog.Reader, dl wait.Deadline, requestID string) (store.OperationFound, error)
	IncompleteOperations(r *catalog.Reader, dl wait.Deadline) ([]storage.OperationRow, error)
	Audit(r *catalog.Reader, dl wait.Deadline, f store.Filter) ([]storage.AuditRecord, error)
	Counts(r *catalog.Reader, dl wait.Deadline, rid id.ID) (compose.Counts, error)
	Impact(r *catalog.Reader, dl wait.Deadline, rid id.ID) (compose.Impact, error)
	LatestScan(r *catalog.Reader, dl wait.Deadline, rid id.ID) (scan.Scan, error)
	PendingStaging(r *catalog.Reader, dl wait.Deadline, rid id.ID) ([]string, error)
	RepositoryByPath(r *catalog.Reader, dl wait.Deadline, path string) (store.Found, error)
	PrimaryRepository(r *catalog.Reader, dl wait.Deadline) (store.Found, error)
	HostOwner(r *catalog.Reader, dl wait.Deadline) (owner.UserID, error)
	// The reads of the Studio re-association (DESIGN 11): content, the live
	// entry at a key, and whether any entry waits for its hash.
	PresentByContent(r *catalog.Reader, dl wait.Deadline, rid id.ID, hash string, size int64) ([]assetstore.Entry, error)
	LiveEntryByKey(r *catalog.Reader, dl wait.Deadline, rid id.ID, key string) (assetstore.Entry, bool, error)
	PendingHash(r *catalog.Reader, dl wait.Deadline, rid id.ID) (bool, error)

	BeginOperation(l Lane, dl wait.Deadline, req store.BeginRequest) (store.Began, error)
	SaveOperation(l Lane, dl wait.Deadline, opID string, state json.RawMessage) error
	AdvanceOperation(l Lane, dl wait.Deadline, opID, phase string, state json.RawMessage) error
	CompleteOperation(l Lane, dl wait.Deadline, opID string, result json.RawMessage, recovered bool) error
	FailOperation(l Lane, dl wait.Deadline, opID string, state json.RawMessage, cause error, recovered bool) error
	UndoFailedOperation(l Lane, dl wait.Deadline, opID, step string, state json.RawMessage, cause error, recovered bool) error

	CreateRepository(l Lane, dl wait.Deadline, p store.NewRepository) (store.Repo, error)
	CutOverRepository(l Lane, dl wait.Deadline, rid id.ID, c store.Cutover, audit storage.AuditInput) (store.Repo, error)
	RecordAudit(l Lane, dl wait.Deadline, in storage.AuditInput) error
	UpdateRepository(l Lane, dl wait.Deadline, rid id.ID, u store.Update) (store.Repo, error)
	BeginMaintenance(l Lane, dl wait.Deadline, rid id.ID) (store.Repo, error)
	EndMaintenance(l Lane, dl wait.Deadline, rid id.ID, to storage.ReachState, by store.EndEvent) (store.Repo, error)
	StaleClear(l Lane, dl wait.Deadline, rid id.ID, c store.Clear) (bool, error)
	ReconcileRepository(l Lane, dl wait.Deadline, rid id.ID, seen store.Seen, released bool) (store.Reached, error)
	PauseLowSpace(l Lane, dl wait.Deadline, rid id.ID) (bool, error)
	ResumeLowSpace(l Lane, dl wait.Deadline, rid id.ID) (bool, error)
	ResetHeld(l Lane, dl wait.Deadline) (int64, error)
	RemoveRepository(l Lane, dl wait.Deadline, r compose.Removal) (compose.Removed, error)

	ReconcileLocation(l Lane, dl wait.Deadline, lid id.ID, o store.Observation, name string, released bool) (store.Reconciled, error)
	ReleaseLocationMaintenance(l Lane, dl wait.Deadline, lid id.ID) (storage.Location, error)
	DetachLocation(l Lane, dl wait.Deadline, d compose.LocationDetach) error
	EnsureDefault(l Lane, dl wait.Deadline, p store.NewLocation) (store.Registered, error)
	// The three transactions of the relocation of a Storage Location and its
	// children (compose/location_move.go; amendments 479, 480).
	EnterLocationMaintenance(l Lane, dl wait.Deadline, lid id.ID, children []id.ID) (compose.LocationEntered, error)
	AbortLocationMaintenance(l Lane, dl wait.Deadline, lid id.ID, oldPath string, previous storage.LocationStatus, children []compose.ChildRestore, by store.EndEvent) error
	CommitLocationMove(l Lane, dl wait.Deadline, m compose.LocationMove) (storage.Location, error)
	ReplaceUnusedDefault(l Lane, dl wait.Deadline, old id.ID, fresh store.NewLocation) (storage.Location, error)
}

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

func (c liveCatalog) tx(l Lane, dl wait.Deadline) (*catalog.Writer, wait.Deadline) {
	if l == Background {
		return c.bg, dl.Within(wait.WriteBackground)
	}
	return c.fg, dl.Within(wait.WriteForeground)
}

var (
	repositories = store.Repositories{}
	locations    = store.Locations{}
	operations   = store.Operations{}
)

func (c liveCatalog) Repository(r *catalog.Reader, dl wait.Deadline, rid id.ID) (store.Found, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.ByID(rid))
}
func (c liveCatalog) Repositories(r *catalog.Reader, dl wait.Deadline) ([]store.Repo, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.List())
}
func (c liveCatalog) StampedRepository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[store.Found], error) {
	return access.View(st, c.rd(r), dl.Within(wait.ReadSnapshot), repositories.ByID(rid))
}
func (c liveCatalog) StampedRepositories(r *catalog.Reader, st access.Stamper, dl wait.Deadline) (access.Stamped[[]store.Repo], error) {
	return access.View(st, c.rd(r), dl.Within(wait.ReadSnapshot), repositories.List())
}
func (c liveCatalog) Location(r *catalog.Reader, dl wait.Deadline, lid id.ID) (store.LocationFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), locations.ByID(lid))
}
func (c liveCatalog) Locations(r *catalog.Reader, dl wait.Deadline) ([]storage.Location, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), locations.List())
}
func (c liveCatalog) DefaultLocation(r *catalog.Reader, dl wait.Deadline) (store.LocationFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), locations.Default())
}
func (c liveCatalog) FreshFacts(r *catalog.Reader, dl wait.Deadline, old id.ID) (storage.FreshFacts, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), locations.FreshFacts(old))
}
func (c liveCatalog) LocationChildren(r *catalog.Reader, dl wait.Deadline, lid id.ID) (int64, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), locations.ChildCount(lid))
}
func (c liveCatalog) OperationByID(r *catalog.Reader, dl wait.Deadline, opID string) (store.OperationFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), operations.ByID(opID))
}
func (c liveCatalog) OperationByRequest(r *catalog.Reader, dl wait.Deadline, requestID string) (store.OperationFound, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), operations.ByRequestID(requestID))
}
func (c liveCatalog) IncompleteOperations(r *catalog.Reader, dl wait.Deadline) ([]storage.OperationRow, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), operations.Incomplete())
}
func (c liveCatalog) Audit(r *catalog.Reader, dl wait.Deadline, f store.Filter) ([]storage.AuditRecord, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), store.Audit{}.List(f))
}
func (c liveCatalog) Counts(r *catalog.Reader, dl wait.Deadline, rid id.ID) (compose.Counts, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.RepositoryCounts(rid))
}
func (c liveCatalog) Impact(r *catalog.Reader, dl wait.Deadline, rid id.ID) (compose.Impact, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.RemovalImpact(rid))
}
func (c liveCatalog) LatestScan(r *catalog.Reader, dl wait.Deadline, rid id.ID) (scan.Scan, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), scanstore.Scans{}.Latest(rid))
}
func (c liveCatalog) PendingStaging(r *catalog.Reader, dl wait.Deadline, rid id.ID) ([]string, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.PendingStaging(rid))
}

func (c liveCatalog) RepositoryByPath(r *catalog.Reader, dl wait.Deadline, path string) (store.Found, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.ByPath(path))
}
func (c liveCatalog) PrimaryRepository(r *catalog.Reader, dl wait.Deadline) (store.Found, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.Primary())
}
func (c liveCatalog) HostOwner(r *catalog.Reader, dl wait.Deadline) (owner.UserID, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.HostOwner())
}
func (c liveCatalog) PresentByContent(r *catalog.Reader, dl wait.Deadline, rid id.ID, hash string, size int64) ([]assetstore.Entry, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.PresentByContent(rid, hash, size))
}
func (c liveCatalog) LiveEntryByKey(r *catalog.Reader, dl wait.Deadline, rid id.ID, key string) (assetstore.Entry, bool, error) {
	got, err := catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.LiveEntryByKey(rid, key))
	return got.Entry, got.Found, err
}
func (c liveCatalog) PendingHash(r *catalog.Reader, dl wait.Deadline, rid id.ID) (bool, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), compose.PendingHash(rid))
}

func (c liveCatalog) CreateRepository(l Lane, dl wait.Deadline, p store.NewRepository) (store.Repo, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.Create(p))
}
func (c liveCatalog) CutOverRepository(l Lane, dl wait.Deadline, rid id.ID, cut store.Cutover, audit storage.AuditInput) (store.Repo, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, compose.CutOverRepository(rid, cut, audit))
}
func (c liveCatalog) RecordAudit(l Lane, dl wait.Deadline, in storage.AuditInput) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, store.Audit{}.Record(in))
	return err
}

func (c liveCatalog) BeginOperation(l Lane, dl wait.Deadline, req store.BeginRequest) (store.Began, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, operations.Begin(req))
}
func (c liveCatalog) SaveOperation(l Lane, dl wait.Deadline, opID string, state json.RawMessage) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Save(opID, state))
	return err
}
func (c liveCatalog) AdvanceOperation(l Lane, dl wait.Deadline, opID, phase string, state json.RawMessage) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Advance(opID, phase, state))
	return err
}
func (c liveCatalog) CompleteOperation(l Lane, dl wait.Deadline, opID string, result json.RawMessage, recovered bool) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Complete(opID, result, recovered))
	return err
}
func (c liveCatalog) FailOperation(l Lane, dl wait.Deadline, opID string, state json.RawMessage, cause error, recovered bool) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.Fail(opID, state, cause, recovered))
	return err
}
func (c liveCatalog) UndoFailedOperation(l Lane, dl wait.Deadline, opID, step string, state json.RawMessage, cause error, recovered bool) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, operations.UndoFailed(opID, step, state, cause, recovered))
	return err
}

func (c liveCatalog) UpdateRepository(l Lane, dl wait.Deadline, rid id.ID, u store.Update) (store.Repo, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.Update(rid, u))
}
func (c liveCatalog) BeginMaintenance(l Lane, dl wait.Deadline, rid id.ID) (store.Repo, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.BeginMaintenance(rid))
}
func (c liveCatalog) EndMaintenance(l Lane, dl wait.Deadline, rid id.ID, to storage.ReachState, by store.EndEvent) (store.Repo, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.EndMaintenance(rid, to, by))
}
func (c liveCatalog) StaleClear(l Lane, dl wait.Deadline, rid id.ID, cl store.Clear) (bool, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.StaleClear(rid, cl))
}
func (c liveCatalog) ReconcileRepository(l Lane, dl wait.Deadline, rid id.ID, seen store.Seen, released bool) (store.Reached, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.Reconcile(rid, seen, released))
}
func (c liveCatalog) PauseLowSpace(l Lane, dl wait.Deadline, rid id.ID) (bool, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.PauseLowSpace(rid))
}
func (c liveCatalog) ResumeLowSpace(l Lane, dl wait.Deadline, rid id.ID) (bool, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.ResumeLowSpace(rid))
}
func (c liveCatalog) ResetHeld(l Lane, dl wait.Deadline) (int64, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, repositories.ResetHeld())
}
func (c liveCatalog) RemoveRepository(l Lane, dl wait.Deadline, r compose.Removal) (compose.Removed, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, compose.RemoveRepository(r))
}

func (c liveCatalog) ReconcileLocation(l Lane, dl wait.Deadline, lid id.ID, o store.Observation, name string, released bool) (store.Reconciled, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, locations.Reconcile(lid, o, name, released))
}
func (c liveCatalog) ReleaseLocationMaintenance(l Lane, dl wait.Deadline, lid id.ID) (storage.Location, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, locations.ReleaseMaintenance(lid))
}
func (c liveCatalog) DetachLocation(l Lane, dl wait.Deadline, det compose.LocationDetach) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, compose.DetachLocation(det))
	return err
}
func (c liveCatalog) EnsureDefault(l Lane, dl wait.Deadline, p store.NewLocation) (store.Registered, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, locations.EnsureDefault(p))
}
func (c liveCatalog) EnterLocationMaintenance(l Lane, dl wait.Deadline, lid id.ID, children []id.ID) (compose.LocationEntered, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, compose.EnterLocationMaintenance(lid, children))
}
func (c liveCatalog) AbortLocationMaintenance(l Lane, dl wait.Deadline, lid id.ID, oldPath string, previous storage.LocationStatus, children []compose.ChildRestore, by store.EndEvent) error {
	w, d := c.tx(l, dl)
	_, err := catalog.Transact(w, d, compose.AbortLocationMaintenance(lid, oldPath, previous, children, by))
	return err
}
func (c liveCatalog) CommitLocationMove(l Lane, dl wait.Deadline, m compose.LocationMove) (storage.Location, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, compose.CommitLocationMove(m))
}
func (c liveCatalog) ReplaceUnusedDefault(l Lane, dl wait.Deadline, old id.ID, fresh store.NewLocation) (storage.Location, error) {
	w, d := c.tx(l, dl)
	return catalog.Transact(w, d, locations.ReplaceUnusedDefault(old, fresh))
}
