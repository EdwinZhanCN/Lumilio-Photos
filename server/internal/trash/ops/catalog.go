package ops

import (
	"time"

	assetcompose "lumilio.dev/server/internal/asset/compose"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/store"
)

// Lane is the writer a transaction goes through (DESIGN 6.1, amendment 413): a
// request's own writes on the foreground writer, the loops' and the recovery's
// on the background one.
type Lane uint8

// The two lanes.
const (
	Foreground Lane = iota
	Background
)

// Catalog is what the operations ask of the catalog: one method for each read
// and each write of trash/store (and of the stores a read joins) that a request,
// a loop or a recovery makes. The production form (NewCatalog) puts each read
// on a snapshot of a reader and each write on its lane under its budget; a test
// gives the operations a Catalog of its own, so what is tested is the
// operations' decisions and the transaction bodies are tested in trash/store. A
// read takes the request's reader, or the generation's own when it is nil.
type Catalog interface {
	// Repository reads the Repository's row through access.View: a handle made
	// from it carries the Stamped cutover (DESIGN 11, amendment 530).
	Repository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error)
	Repositories(r *catalog.Reader, dl wait.Deadline) ([]storagestore.Repo, error)
	// OwnerOf is the request path's one unscoped read of an Asset (DESIGN 6.3,
	// amendment 445); assetstore.ErrNotFound when there is none.
	OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error)
	// Active is the Asset a scope sees when it is active; assetcompose.ErrNoAsset
	// when it is not (the Asset is trashed or missing, or gone).
	Active(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (assetcompose.Active, error)

	DeleteFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]trash.AssetFacts, error)
	Content(r *catalog.Reader, dl wait.Deadline, contents []id.ID) (map[id.ID]store.ContentIdentity, error)
	TrashedOf(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]store.Listed, error)
	MissingOf(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]store.Listed, error)
	MissingIn(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository, after id.ID, limit int64) ([]store.Listed, error)
	Trashed(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, after store.Cursor, limit int64) ([]store.Listed, error)
	Expired(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, cutoff time.Time, after store.Cursor, limit int64) ([]store.Listed, error)
	Held(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error)
	Incomplete(r *catalog.Reader, dl wait.Deadline) ([]trash.OperationRow, error)

	BeginDelete(l Lane, dl wait.Deadline, a store.Actor, plan trash.DeletePlan) (trash.OperationRow, error)
	BeginRestore(l Lane, dl wait.Deadline, a store.Actor, payload trash.RestorePayload) (trash.OperationRow, error)
	Advance(l Lane, dl wait.Deadline, operation string) error
	FailDelete(l Lane, dl wait.Deadline, in store.FailDeleteIn) (trash.OperationRow, error)
	FailRestore(l Lane, dl wait.Deadline, operation string, repositoryUnavailable bool, stage string, cause error) (trash.OperationRow, error)
	CommitTrash(l Lane, dl wait.Deadline, in store.CommitTrashIn) (store.Committed, error)
	CommitRestore(l Lane, dl wait.Deadline, in store.CommitRestoreIn) (store.Restored, error)
	FinishRestore(l Lane, dl wait.Deadline, in store.FinishRestoreIn) error
	Purge(l Lane, dl wait.Deadline, in store.PurgeIn) (store.PurgeOut, error)
	Accept(l Lane, dl wait.Deadline, sc owner.Scope, in store.AcceptIn) (store.Accepted, error)
	Adopt(l Lane, dl wait.Deadline, sc owner.Scope, in store.AdoptIn) (store.Adopted, error)
}

// NewCatalog is the Catalog over the generation's catalog.
func NewCatalog(reader *catalog.Reader, foreground, background *catalog.Writer) Catalog {
	return liveCatalog{reader: reader, fg: foreground, bg: background}
}

type liveCatalog struct {
	reader *catalog.Reader
	fg, bg *catalog.Writer
}

var (
	repositories = storagestore.Repositories{}
	listings     = store.Listings{}
	operations   = store.Operations{}
	retention    = store.Retention{}
	purges       = store.Purges{}
	facts        = assetcompose.Facts{}
	assetsOf     = assetstore.Assets{}
)

func (c liveCatalog) rd(r *catalog.Reader) *catalog.Reader {
	if r == nil {
		return c.reader
	}
	return r
}

func (c liveCatalog) Repository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	return access.View(st, c.rd(r), dl.Within(wait.ReadSnapshot), repositories.ByID(rid))
}

func (c liveCatalog) Repositories(r *catalog.Reader, dl wait.Deadline) ([]storagestore.Repo, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), repositories.List())
}

func (c liveCatalog) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), assetsOf.OwnerOf(aid, anyState))
}

func (c liveCatalog) Active(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (assetcompose.Active, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), facts.Active(sc, aid))
}

func (c liveCatalog) DeleteFacts(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]trash.AssetFacts, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), listings.DeleteFacts(sc, assets))
}

func (c liveCatalog) Content(r *catalog.Reader, dl wait.Deadline, contents []id.ID) (map[id.ID]store.ContentIdentity, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), listings.Content(contents))
}

func (c liveCatalog) TrashedOf(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]store.Listed, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), listings.TrashedOf(sc, assets))
}

func (c liveCatalog) MissingOf(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, assets []id.ID) ([]store.Listed, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), listings.MissingOf(sc, assets))
}

func (c liveCatalog) MissingIn(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository, after id.ID, limit int64) ([]store.Listed, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), listings.MissingIn(sc, repository, after, limit))
}

func (c liveCatalog) Trashed(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, after store.Cursor, limit int64) ([]store.Listed, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), listings.Trashed(sc, repository, after, limit))
}

func (c liveCatalog) Expired(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID, cutoff time.Time, after store.Cursor, limit int64) ([]store.Listed, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), listings.Expired(sc, repository, cutoff, after, limit))
}

func (c liveCatalog) Held(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository id.ID) ([]id.ID, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), retention.Held(sc, repository))
}

func (c liveCatalog) Incomplete(r *catalog.Reader, dl wait.Deadline) ([]trash.OperationRow, error) {
	return catalog.View(c.rd(r), dl.Within(wait.ReadSnapshot), operations.Incomplete())
}

// lane is the writer and the budget of a lane.
func (c liveCatalog) lane(l Lane, dl wait.Deadline) (*catalog.Writer, wait.Deadline) {
	if l == Foreground {
		return c.fg, dl.Within(wait.WriteForeground)
	}
	return c.bg, dl.Within(wait.WriteBackground)
}

func (c liveCatalog) BeginDelete(l Lane, dl wait.Deadline, a store.Actor, plan trash.DeletePlan) (trash.OperationRow, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, operations.BeginDelete(a, plan))
}

func (c liveCatalog) BeginRestore(l Lane, dl wait.Deadline, a store.Actor, payload trash.RestorePayload) (trash.OperationRow, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, operations.BeginRestore(a, payload))
}

func (c liveCatalog) Advance(l Lane, dl wait.Deadline, operation string) error {
	w, d := c.lane(l, dl)
	_, err := catalog.Transact(w, d, operations.Advance(operation))
	return err
}

func (c liveCatalog) FailDelete(l Lane, dl wait.Deadline, in store.FailDeleteIn) (trash.OperationRow, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, operations.FailDelete(in))
}

func (c liveCatalog) FailRestore(l Lane, dl wait.Deadline, operation string, unavailable bool, stage string, cause error) (trash.OperationRow, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, operations.FailRestore(operation, unavailable, stage, cause))
}

func (c liveCatalog) CommitTrash(l Lane, dl wait.Deadline, in store.CommitTrashIn) (store.Committed, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, operations.CommitTrash(in))
}

func (c liveCatalog) CommitRestore(l Lane, dl wait.Deadline, in store.CommitRestoreIn) (store.Restored, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, operations.CommitRestore(in))
}

func (c liveCatalog) FinishRestore(l Lane, dl wait.Deadline, in store.FinishRestoreIn) error {
	w, d := c.lane(l, dl)
	_, err := catalog.Transact(w, d, operations.FinishRestore(in))
	return err
}

func (c liveCatalog) Purge(l Lane, dl wait.Deadline, in store.PurgeIn) (store.PurgeOut, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, purges.Batch(in))
}

func (c liveCatalog) Accept(l Lane, dl wait.Deadline, sc owner.Scope, in store.AcceptIn) (store.Accepted, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, retention.Accept(sc, in))
}

func (c liveCatalog) Adopt(l Lane, dl wait.Deadline, sc owner.Scope, in store.AdoptIn) (store.Adopted, error) {
	w, d := c.lane(l, dl)
	return catalog.Transact(w, d, retention.Adopt(sc, in))
}
