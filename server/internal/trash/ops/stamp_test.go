package ops_test

import (
	"errors"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/asset"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
	"lumilio.dev/server/internal/trash/ops"
)

// liveRepository is the memory catalog with the Repository row read through
// the production adapter, ops.NewCatalog, over a real catalog through its real
// reader (amendment 533), so the cutover a handle carries is access.View's.
type liveRepository struct {
	*memCatalog
	live ops.Catalog
	// afterRead runs once, right after the next Repository read returned: that
	// read's row and its stamp are older than whatever it commits.
	afterRead func()
	// view, when set, changes the row the read returned.
	view func(storagestore.Repo) storagestore.Repo
}

func (c *liveRepository) Repository(r *catalog.Reader, st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	got, err := c.live.Repository(r, st, dl, rid)
	if c.view != nil && got.Value.Found {
		got.Value.Repo = c.view(got.Value.Repo)
	}
	if f := c.afterRead; f != nil {
		c.afterRead = nil
		f()
	}
	return got, err
}

// stamped is a rig whose Repository row is in a real catalog and whose handles
// a real access.Coordinator admits, with a Service that reads the row with
// that Coordinator's Stamper.
type stamped struct {
	*rig
	coord *access.Coordinator
	cat   *liveRepository
	svc   *ops.Service
}

func newStamped(t *testing.T) *stamped {
	t.Helper()
	coord := access.New(clock.NewFake(epoch))
	r := newRig(t, func(e *repofs.Env) { e.Admit = coord })
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema)
	d.SetNow(epoch)
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: r.fx.Repo.Location, Name: "Default", Path: filepath.Dir(r.fx.Dir)}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: r.repo, Name: "Primary", Path: r.fx.Dir, Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	cat := &liveRepository{memCatalog: r.cat, live: ops.NewCatalog(d.Reader(), nil, nil)}
	svc := ops.New(ops.Config{Catalog: cat, Trash: r.fx.Gen.Trash, Scan: r.fx.Scan, Reads: r.fx.Reads, Clock: r.clk,
		IDs: &seqIDs{}, RetentionDays: 30, Stamper: coord.Stamper()})
	return &stamped{rig: r, coord: coord, cat: cat, svc: svc}
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52).
func (s *stamped) commitBarrier() {
	s.t.Helper()
	b := s.coord.Enter(s.repo)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		s.t.Fatal(err)
	}
}

func (s *stamped) delete(p photoRef) error {
	_, err := s.svc.Delete(s.dl(), s.admin(), []id.ID{p.Asset}, "")
	return err
}

// The trash's handle site, open, makes its handle from the row and the cutover
// of that same access.View (DESIGN 11, amendment 530): after a committed
// barrier the read is stamped at or above the commit, so the handle is
// admitted and the Delete moves the file.
func TestDeleteAfterACommittedBarrierIsAdmitted(t *testing.T) {
	s := newStamped(t)
	a := s.photo(s.alice, "d/a.jpg")
	s.commitBarrier()
	if err := s.delete(a); err != nil {
		t.Fatalf("after a committed barrier: %v", err)
	}
	if s.entry(a.Entry).state != asset.EntryTrashed || s.exists("d/a.jpg") {
		t.Fatal("the file did not move")
	}
}

// A barrier that commits after the row was read and before the handle is
// admitted refuses that handle busy, before any move. The next request reads
// the row again, with a fresh stamp, and moves the file.
func TestDeleteStampedBeforeACommitIsRefusedBusy(t *testing.T) {
	s := newStamped(t)
	a := s.photo(s.alice, "d/a.jpg")
	s.cat.afterRead = s.commitBarrier
	rej := rejection(t, s.delete(a), trash.ReasonRepositoryOffline)
	if !errors.Is(rej.Cause, repofs.ErrBusy) {
		t.Fatalf("want busy: %v", rej.Cause)
	}
	if s.entry(a.Entry).state != asset.EntryPresent || !s.exists("d/a.jpg") || len(s.trashFiles()) != 0 {
		t.Fatal("a refused handle moved a file")
	}
	if err := s.delete(a); err != nil {
		t.Fatalf("the next request: %v", err)
	}
}

// The trash decides no reachability before the handle (amendment 529): the
// barrier admits first, so a Repository a storage command holds is busy
// whatever its row says, an offline row's too; without a barrier an offline
// row is the open's offline.
func TestAnOfflineRowUnderABarrierIsBusy(t *testing.T) {
	for _, barrier := range []bool{false, true} {
		s := newStamped(t)
		a := s.photo(s.alice, "d/a.jpg")
		s.cat.view = func(r storagestore.Repo) storagestore.Repo {
			r.Reachability = storage.ReachOffline
			return r
		}
		if barrier {
			b := s.coord.Enter(s.repo)
			rej := rejection(t, s.delete(a), trash.ReasonRepositoryOffline)
			b.Leave()
			if !errors.Is(rej.Cause, repofs.ErrBusy) || errors.Is(rej.Cause, repofs.ErrOffline) {
				t.Errorf("under a barrier: want busy, got %v", rej.Cause)
			}
			continue
		}
		rej := rejection(t, s.delete(a), trash.ReasonRepositoryOffline)
		if !errors.Is(rej.Cause, repofs.ErrOffline) {
			t.Errorf("no barrier: want offline, got %v", rej.Cause)
		}
	}
}
