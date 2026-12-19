package ops_test

import (
	"encoding/json"
	"testing"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/scan"
	scanstore "lumilio.dev/server/internal/scan/store"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/compose"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/store"
)

// testCatalog is the operations' Catalog over catalogtest's real catalog: each
// method runs the store function the production Catalog runs.
type testCatalog struct {
	t *testing.T
	d *catalogtest.DB
	// failWrite, when set, is asked before every write and may refuse it: the
	// seam of the crash-point tests (a write that does not commit).
	failWrite func(n int) error
	writes    int
	// hostOwnerErr, when set, is the answer of every Host Owner read: the
	// seam of the read-fault tests.
	hostOwnerErr error
	// duringStamp, when set, runs once inside the next stamped read's
	// snapshot, after its cutover sequence was read (inSnapshot).
	duringStamp func()
	// What the relocation of a Location asked of the catalog, for the tests of
	// the command's decisions (amendment 480).
	entered int
	aborted []abortCall
	moves   []compose.LocationMove
}

// abortCall is one AbortLocationMaintenance as the command made it.
type abortCall struct {
	Location id.ID
	Previous storage.LocationStatus
	Children []compose.ChildRestore
	By       store.EndEvent
}

var _ ops.Catalog = (*testCatalog)(nil)

func rd[T any](c *testCatalog, r db.Read[T]) (T, error) { return catalogtest.Read(c.t, c.d, r) }

func wr[T any](c *testCatalog, w db.Write[T]) (T, error) {
	c.writes++
	if c.failWrite != nil {
		if err := c.failWrite(c.writes); err != nil {
			var zero T
			return zero, err
		}
	}
	return catalogtest.Write(c.t, c.d, w)
}

func wrErr[T any](c *testCatalog, w db.Write[T]) error { _, err := wr(c, w); return err }

var (
	repos = store.Repositories{}
	locs  = store.Locations{}
	opsOf = store.Operations{}
)

func (c *testCatalog) Repository(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (store.Found, error) {
	return rd(c, repos.ByID(rid))
}
func (c *testCatalog) Repositories(*catalog.Reader, wait.Deadline) ([]store.Repo, error) {
	return rd(c, repos.List())
}

// The stamped reads are the production ones: access.View with the Stamper
// the operations pass, on catalogtest's real reader (amendments 530, 533), so a
// Repo made from their row carries the sequence read before the snapshot.
func (c *testCatalog) StampedRepository(_ *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[store.Found], error) {
	return access.View(st, c.d.Reader(), dl.Within(wait.ReadSnapshot), inSnapshot(c, repos.ByID(rid)))
}
func (c *testCatalog) StampedRepositories(_ *catalog.Reader, st access.Stamper, dl wait.Deadline) (access.Stamped[[]store.Repo], error) {
	return access.View(st, c.d.Reader(), dl.Within(wait.ReadSnapshot), inSnapshot(c, repos.List()))
}

// inSnapshot runs the catalog's one-shot duringStamp, when set, inside the
// snapshot of a stamped read and before its row is read: the seam of a barrier
// committed after the sequence was read. It names no query (rule
// tx-capability).
func inSnapshot[Q, R any](c *testCatalog, read func(Q) (R, error)) func(Q) (R, error) {
	return func(q Q) (R, error) {
		if hook := c.duringStamp; hook != nil {
			c.duringStamp = nil
			hook()
		}
		return read(q)
	}
}
func (c *testCatalog) Location(_ *catalog.Reader, _ wait.Deadline, lid id.ID) (store.LocationFound, error) {
	return rd(c, locs.ByID(lid))
}
func (c *testCatalog) Locations(*catalog.Reader, wait.Deadline) ([]storage.Location, error) {
	return rd(c, locs.List())
}
func (c *testCatalog) DefaultLocation(*catalog.Reader, wait.Deadline) (store.LocationFound, error) {
	return rd(c, locs.Default())
}
func (c *testCatalog) LocationChildren(_ *catalog.Reader, _ wait.Deadline, lid id.ID) (int64, error) {
	return rd(c, locs.ChildCount(lid))
}
func (c *testCatalog) FreshFacts(_ *catalog.Reader, _ wait.Deadline, old id.ID) (storage.FreshFacts, error) {
	return rd(c, locs.FreshFacts(old))
}
func (c *testCatalog) OperationByID(_ *catalog.Reader, _ wait.Deadline, opID string) (store.OperationFound, error) {
	return rd(c, opsOf.ByID(opID))
}
func (c *testCatalog) OperationByRequest(_ *catalog.Reader, _ wait.Deadline, key string) (store.OperationFound, error) {
	return rd(c, opsOf.ByRequestID(key))
}
func (c *testCatalog) IncompleteOperations(*catalog.Reader, wait.Deadline) ([]storage.OperationRow, error) {
	return rd(c, opsOf.Incomplete())
}
func (c *testCatalog) Audit(_ *catalog.Reader, _ wait.Deadline, f store.Filter) ([]storage.AuditRecord, error) {
	return rd(c, store.Audit{}.List(f))
}
func (c *testCatalog) Counts(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (compose.Counts, error) {
	return rd(c, compose.RepositoryCounts(rid))
}
func (c *testCatalog) Impact(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (compose.Impact, error) {
	return rd(c, compose.RemovalImpact(rid))
}
func (c *testCatalog) LatestScan(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (scan.Scan, error) {
	return rd(c, scanstore.Scans{}.Latest(rid))
}
func (c *testCatalog) PendingStaging(_ *catalog.Reader, _ wait.Deadline, rid id.ID) ([]string, error) {
	return rd(c, compose.PendingStaging(rid))
}

func (c *testCatalog) BeginOperation(_ ops.Lane, _ wait.Deadline, req store.BeginRequest) (store.Began, error) {
	return wr(c, opsOf.Begin(req))
}
func (c *testCatalog) SaveOperation(_ ops.Lane, _ wait.Deadline, opID string, state json.RawMessage) error {
	return wrErr(c, opsOf.Save(opID, state))
}
func (c *testCatalog) AdvanceOperation(_ ops.Lane, _ wait.Deadline, opID, phase string, state json.RawMessage) error {
	return wrErr(c, opsOf.Advance(opID, phase, state))
}
func (c *testCatalog) CompleteOperation(_ ops.Lane, _ wait.Deadline, opID string, result json.RawMessage, recovered bool) error {
	return wrErr(c, opsOf.Complete(opID, result, recovered))
}
func (c *testCatalog) FailOperation(_ ops.Lane, _ wait.Deadline, opID string, state json.RawMessage, cause error, recovered bool) error {
	return wrErr(c, opsOf.Fail(opID, state, cause, recovered))
}
func (c *testCatalog) UndoFailedOperation(_ ops.Lane, _ wait.Deadline, opID, step string, state json.RawMessage, cause error, recovered bool) error {
	return wrErr(c, opsOf.UndoFailed(opID, step, state, cause, recovered))
}

func (c *testCatalog) UpdateRepository(_ ops.Lane, _ wait.Deadline, rid id.ID, u store.Update) (store.Repo, error) {
	return wr(c, repos.Update(rid, u))
}
func (c *testCatalog) BeginMaintenance(_ ops.Lane, _ wait.Deadline, rid id.ID) (store.Repo, error) {
	return wr(c, repos.BeginMaintenance(rid))
}
func (c *testCatalog) EndMaintenance(_ ops.Lane, _ wait.Deadline, rid id.ID, to storage.ReachState, by store.EndEvent) (store.Repo, error) {
	return wr(c, repos.EndMaintenance(rid, to, by))
}
func (c *testCatalog) StaleClear(_ ops.Lane, _ wait.Deadline, rid id.ID, cl store.Clear) (bool, error) {
	return wr(c, repos.StaleClear(rid, cl))
}
func (c *testCatalog) ReconcileRepository(_ ops.Lane, _ wait.Deadline, rid id.ID, seen store.Seen, released bool) (store.Reached, error) {
	return wr(c, repos.Reconcile(rid, seen, released))
}
func (c *testCatalog) PauseLowSpace(_ ops.Lane, _ wait.Deadline, rid id.ID) (bool, error) {
	return wr(c, repos.PauseLowSpace(rid))
}
func (c *testCatalog) ResumeLowSpace(_ ops.Lane, _ wait.Deadline, rid id.ID) (bool, error) {
	return wr(c, repos.ResumeLowSpace(rid))
}
func (c *testCatalog) ResetHeld(ops.Lane, wait.Deadline) (int64, error) {
	return wr(c, repos.ResetHeld())
}
func (c *testCatalog) RemoveRepository(_ ops.Lane, _ wait.Deadline, r compose.Removal) (compose.Removed, error) {
	return wr(c, compose.RemoveRepository(r))
}
func (c *testCatalog) ReconcileLocation(_ ops.Lane, _ wait.Deadline, lid id.ID, o store.Observation, name string, released bool) (store.Reconciled, error) {
	return wr(c, locs.Reconcile(lid, o, name, released))
}
func (c *testCatalog) ReleaseLocationMaintenance(_ ops.Lane, _ wait.Deadline, lid id.ID) (storage.Location, error) {
	return wr(c, locs.ReleaseMaintenance(lid))
}
func (c *testCatalog) DetachLocation(_ ops.Lane, _ wait.Deadline, d compose.LocationDetach) error {
	return wrErr(c, compose.DetachLocation(d))
}
func (c *testCatalog) EnsureDefault(_ ops.Lane, _ wait.Deadline, p store.NewLocation) (store.Registered, error) {
	return wr(c, locs.EnsureDefault(p))
}
func (c *testCatalog) EnterLocationMaintenance(_ ops.Lane, _ wait.Deadline, lid id.ID, children []id.ID) (compose.LocationEntered, error) {
	c.entered++
	return wr(c, compose.EnterLocationMaintenance(lid, children))
}
func (c *testCatalog) AbortLocationMaintenance(_ ops.Lane, _ wait.Deadline, lid id.ID, oldPath string, previous storage.LocationStatus, children []compose.ChildRestore, by store.EndEvent) error {
	c.aborted = append(c.aborted, abortCall{Location: lid, Previous: previous, Children: children, By: by})
	return wrErr(c, compose.AbortLocationMaintenance(lid, oldPath, previous, children, by))
}
func (c *testCatalog) CommitLocationMove(_ ops.Lane, _ wait.Deadline, m compose.LocationMove) (storage.Location, error) {
	c.moves = append(c.moves, m)
	return wr(c, compose.CommitLocationMove(m))
}
func (c *testCatalog) ReplaceUnusedDefault(_ ops.Lane, _ wait.Deadline, old id.ID, fresh store.NewLocation) (storage.Location, error) {
	return wr(c, locs.ReplaceUnusedDefault(old, fresh))
}

func (c *testCatalog) RepositoryByPath(_ *catalog.Reader, _ wait.Deadline, path string) (store.Found, error) {
	return rd(c, repos.ByPath(path))
}
func (c *testCatalog) PrimaryRepository(*catalog.Reader, wait.Deadline) (store.Found, error) {
	return rd(c, repos.Primary())
}
func (c *testCatalog) HostOwner(*catalog.Reader, wait.Deadline) (owner.UserID, error) {
	if c.hostOwnerErr != nil {
		return 0, c.hostOwnerErr
	}
	return rd(c, repos.HostOwner())
}
func (c *testCatalog) PresentByContent(_ *catalog.Reader, _ wait.Deadline, rid id.ID, hash string, size int64) ([]assetstore.Entry, error) {
	return rd(c, compose.PresentByContent(rid, hash, size))
}
func (c *testCatalog) LiveEntryByKey(_ *catalog.Reader, _ wait.Deadline, rid id.ID, key string) (assetstore.Entry, bool, error) {
	got, err := rd(c, compose.LiveEntryByKey(rid, key))
	return got.Entry, got.Found, err
}
func (c *testCatalog) PendingHash(_ *catalog.Reader, _ wait.Deadline, rid id.ID) (bool, error) {
	return rd(c, compose.PendingHash(rid))
}
func (c *testCatalog) CreateRepository(_ ops.Lane, _ wait.Deadline, p store.NewRepository) (store.Repo, error) {
	return wr(c, repos.Create(p))
}
func (c *testCatalog) CutOverRepository(_ ops.Lane, _ wait.Deadline, rid id.ID, cut store.Cutover, audit storage.AuditInput) (store.Repo, error) {
	return wr(c, compose.CutOverRepository(rid, cut, audit))
}
func (c *testCatalog) RecordAudit(_ ops.Lane, _ wait.Deadline, in storage.AuditInput) error {
	return wrErr(c, store.Audit{}.Record(in))
}
