package ops_test

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/compose"
	"lumilio.dev/server/internal/asset/ops"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// liveReads is the write operations' Catalog with the Asset's owner, its
// active row and its places read through the production adapter,
// ops.NewCatalog, over a real catalog through its real reader (amendment 533),
// so the cutover a handle carries is access.View's. The writes (the activity,
// the receipt) stay the fake's.
type liveReads struct {
	*fake
	live ops.Catalog
	// afterPlaces runs once, right after the next places read returned: that
	// read's rows and its stamp are older than whatever it commits.
	afterPlaces func()
	// view, when set, changes each Repository row the places read returned.
	view func(storagestore.Repo) storagestore.Repo
}

func (c *liveReads) OwnerOf(r *catalog.Reader, dl wait.Deadline, aid id.ID, anyState bool) (owner.UserID, error) {
	return c.live.OwnerOf(r, dl, aid, anyState)
}

func (c *liveReads) Active(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, aid id.ID) (compose.Active, error) {
	return c.live.Active(r, dl, sc, aid)
}

func (c *liveReads) Places(r *catalog.Reader, st access.Stamper, dl wait.Deadline, sc owner.Scope, aid id.ID) (access.Stamped[[]compose.Place], error) {
	got, err := c.live.Places(r, st, dl, sc, aid)
	c.call("places", sc)
	if c.view != nil {
		for i := range got.Value {
			got.Value[i].Repository = c.view(got.Value[i].Repository)
		}
	}
	if f := c.afterPlaces; f != nil {
		c.afterPlaces = nil
		f()
	}
	return got, err
}

// hookedAdmitter is the Coordinator as repofs admits handles through it, with
// a step that runs once before the next admission.
type hookedAdmitter struct {
	coord  *access.Coordinator
	before func()
	admits int
}

func (h *hookedAdmitter) Admit(repo repofs.Repo) (func(), error) {
	h.admits++
	if f := h.before; f != nil {
		h.before = nil
		f()
	}
	return h.coord.Admit(repo)
}

// stamped is a Repository on disk with its row in a real catalog, one active
// photo of alice's at a.jpg in it, and a Service whose handles a real
// access.Coordinator admits and whose places are read with that Coordinator's
// Stamper.
type stamped struct {
	t      *testing.T
	d      *catalogtest.DB
	fx     *repofstest.Fixture
	coord  *access.Coordinator
	admits *hookedAdmitter
	cat    *liveReads
	reg    *registry
	svc    *ops.Service
	user   owner.UserID
	asset  id.ID
}

func newStamped(t *testing.T) *stamped {
	t.Helper()
	coord := access.New(clock.NewFake(testNow))
	admits := &hookedAdmitter{coord: coord}
	fx := repofstest.New(t, "", "", func(e *repofs.Env) { e.Admit = admits })
	fx.Write(t, "a.jpg", "original", 0o644)

	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema)
	d.SetNow(testNow)
	user, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: "alice", PasswordHash: "h", UserHandle: []byte("handle-alice")}))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: fx.Repo.Location, Name: "Default", Path: filepath.Dir(fx.Dir)}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: fx.Repo.ID, Name: "primary", Path: fx.Dir, Location: loc.Location.ID,
		Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatal(err)
	}
	in, err := catalogtest.Write(t, d, bind(assetstoretest.Insert, assetstoretest.Fixture{Owner: user.User.ID, Repository: fx.Repo.ID, Name: "a.jpg", Type: asset.Photo}))
	if err != nil {
		t.Fatal(err)
	}

	f := newFake()
	reg := &registry{}
	f.reg = reg
	cat := &liveReads{fake: f, live: ops.NewCatalog(nil)}
	svc := ops.New(ops.Config{Catalog: cat, Reader: d.Reader(), Clock: clock.NewFake(testNow), IDs: &id.Sequence{},
		Reads: fx.Reads, Stamper: coord.Stamper(), Activities: reg})
	return &stamped{t: t, d: d, fx: fx, coord: coord, admits: admits, cat: cat, reg: reg, svc: svc, user: user.User.ID, asset: in.Asset}
}

// reprocess asks for the reprocess of the photo as its owner, under a
// deadline of a clock that does not move (the reads take their own budget
// within it).
func (s *stamped) reprocess() (ops.Reprocessed, error) {
	dl := wait.WriteForeground.Start(clock.NewFake(testNow))
	return s.svc.Reprocess(dl, asset.Caller{Signed: true, User: s.user}, s.asset, nil, false)
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52).
func (s *stamped) commitBarrier() {
	s.t.Helper()
	b := s.coord.Enter(s.fx.Repo.ID)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		s.t.Fatal(err)
	}
}

// began is whether the reprocess took the Repository's processing activity.
func (s *stamped) began() bool { return slices.Contains(s.cat.calls, "begin") }

// statusOf is the HTTP status the transport answers a refusal with.
func statusOf(t *testing.T, err error) int {
	t.Helper()
	row, ok := problem.Lookup(problemCode(t, err))
	if !ok {
		t.Fatalf("no row for %v", err)
	}
	return row.Status
}

// The reprocess's one handle site, locate, makes its handle from a row of the
// places read and the cutover of that same access.View (DESIGN 11, amendment
// 530). After a committed barrier on the Repository the read is stamped at or
// above the commit, so the handle is admitted and the reprocess accepted. A
// handle that carried the zero Cutover would be refused busy for good.
func TestReprocessAfterACommittedBarrierIsAdmitted(t *testing.T) {
	s := newStamped(t)
	s.commitBarrier()
	got, err := s.reprocess()
	if err != nil {
		t.Fatalf("after a committed barrier: %v", err)
	}
	if got.Receipt != id.Nth(500) || !s.began() || s.admits.admits != 1 {
		t.Errorf("receipt %v, began %v, admissions %d", got.Receipt, s.began(), s.admits.admits)
	}
}

// A barrier that commits after the places were read and before the handle is
// admitted refuses that handle busy: the row may name the old path (INV-52).
// The reprocess answers repository/busy (503) and takes no activity. A second
// request reads the row again, with a fresh stamp, and is accepted.
func TestReprocessStampedBeforeACommitIsRefusedBusy(t *testing.T) {
	cases := []struct {
		name string
		arm  func(s *stamped)
	}{
		{"committed right after the read", func(s *stamped) { s.cat.afterPlaces = s.commitBarrier }},
		{"committed right before the admission", func(s *stamped) { s.admits.before = s.commitBarrier }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStamped(t)
			c.arm(s)
			_, err := s.reprocess()
			if !errors.Is(err, repofs.ErrBusy) || problemCode(t, err) != problem.RepositoryBusy || statusOf(t, err) != 503 {
				t.Fatalf("stamped before the commit: %v", err)
			}
			if s.began() {
				t.Error("a refused handle took the activity")
			}
			if _, err := s.reprocess(); err != nil || !s.began() {
				t.Fatalf("the next request, stamped after the commit: %v, began %v", err, s.began())
			}
		})
	}
}

// The handle's reachability is the row's, decided by the handle open after the
// barrier admitted it, as the old OpenContext did (DESIGN 11, amendment 529;
// repository-reachability handle-open; legacy: storage/repository_fs.go:
// 124-139, :176-185), and the reprocess answers the open's refusal as the old
// resolveFailure did (DESIGN 11, the table of ErrOffline's callers; legacy:
// api/assets/assets.go:941-944, api/httpx/problem.go:36-41): a row in
// maintenance is busy (503), any other state that is not active, and a row
// read as "", is offline, a conflict (409). A barrier on the Repository wins
// over every row: the admission refuses first, so the answer is busy, an
// offline row's too.
func TestReprocessAnswersTheHandleOpensReachability(t *testing.T) {
	for _, row := range []storage.ReachState{storage.ReachActive, storage.ReachMaintenance, storage.ReachOffline,
		storage.ReachIdentityError, storage.ReachRecoveryRequired, ""} {
		for _, barrier := range []bool{false, true} {
			name := string(row)
			if name == "" {
				name = "no row"
			}
			if barrier {
				name += " under a barrier"
			}
			t.Run(name, func(t *testing.T) {
				s := newStamped(t)
				s.cat.view = func(r storagestore.Repo) storagestore.Repo {
					r.Reachability = row
					return r
				}
				if barrier {
					b := s.coord.Enter(s.fx.Repo.ID)
					defer b.Leave()
				}
				_, err := s.reprocess()
				switch {
				case barrier || row == storage.ReachMaintenance:
					if !errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrOffline) ||
						problemCode(t, err) != problem.RepositoryBusy || statusOf(t, err) != 503 {
						t.Errorf("want busy (503): %v", err)
					}
				case row == storage.ReachActive:
					if err != nil {
						t.Errorf("want accepted: %v", err)
					}
				default:
					want := "reachability=" + string(row)
					if row == "" {
						want = "no repository row"
					}
					if !errors.Is(err, repofs.ErrOffline) || !strings.Contains(err.Error(), repofs.ErrOffline.Error()+": "+want) ||
						problemCode(t, err) != problem.AboutConflict || statusOf(t, err) != 409 {
						t.Errorf("want the open's offline, a conflict (409): %v", err)
					}
				}
				if (row != storage.ReachActive || barrier) && s.began() {
					t.Error("a refused handle took the activity")
				}
			})
		}
	}
}

// The reachability a handle carries is the stored column the production
// adapter read (amendment 529): a reconcile that writes the row offline, or
// identity_error, makes the reprocess a conflict; once the row is active
// again the reprocess is accepted.
func TestReprocessHandleCarriesTheStoredReachability(t *testing.T) {
	for _, c := range []struct {
		seen storagestore.Seen
		want storage.ReachState
	}{{storagestore.SeenAbsent, storage.ReachOffline}, {storagestore.SeenIdentity, storage.ReachIdentityError}} {
		t.Run(string(c.want), func(t *testing.T) {
			s := newStamped(t)
			reconcile := func(seen storagestore.Seen) {
				if _, err := catalogtest.Write(t, s.d, storagestore.Repositories{}.Reconcile(s.fx.Repo.ID, seen, false)); err != nil {
					t.Fatal(err)
				}
			}
			reconcile(c.seen)
			_, err := s.reprocess()
			if err == nil || !strings.Contains(err.Error(), repofs.ErrOffline.Error()+": reachability="+string(c.want)) || problemCode(t, err) != problem.AboutConflict {
				t.Fatalf("want the open's offline for %s: %v", c.want, err)
			}
			reconcile(storagestore.SeenPresentValid)
			if _, err := s.reprocess(); err != nil {
				t.Errorf("active again: %v", err)
			}
		})
	}
}

// bind is a fixture function of a transaction with its value (the fixture seam
// of asset-core): this test names no transaction and writes no body (rule
// tx-capability).
func bind[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}
