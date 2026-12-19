package ops_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/upload"
	"lumilio.dev/server/internal/upload/ops"
	"lumilio.dev/server/internal/work"
)

// liveRepos is the rig's catalog with the Repository rows read through the
// production adapter, ops.NewCatalog, over the same catalog's real reader
// (amendment 533), so every stamp is access.View's. after, when set, runs once
// after the next such read returned.
type liveRepos struct {
	*testCatalog
	live  ops.Catalog
	after *cell.Cell[func()]
}

func (c *liveRepos) Repository(st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	got, err := c.live.Repository(st, dl, rid)
	c.ran()
	return got, err
}

func (c *liveRepos) Primary(st access.Stamper, dl wait.Deadline) (access.Stamped[storagestore.Found], error) {
	got, err := c.live.Primary(st, dl)
	c.ran()
	return got, err
}

func (c *liveRepos) ran() {
	f := cell.Do(c.after, func(after *func()) func() {
		f := *after
		*after = nil
		return f
	})
	if f != nil {
		f()
	}
}

// afterNextRead runs f once, right after the next Repository row is read: the
// row and its stamp are then older than whatever f commits.
func (c *liveRepos) afterNextRead(f func()) {
	cell.Do(c.after, func(after *func()) struct{} {
		*after = f
		return struct{}{}
	})
}

// stampedRig is a rig whose handles a real access.Coordinator admits and whose
// Repository rows are read with that Coordinator's Stamper.
type stampedRig struct {
	*rig
	coord  *access.Coordinator
	rows   *liveRepos
	admits *hookedAdmitter
}

func newStampedRig(t *testing.T) *stampedRig {
	t.Helper()
	coord := access.New(clock.NewFake(epoch))
	admits := &hookedAdmitter{coord: coord, hook: cell.New(armed{})}
	var rows *liveRepos
	r := newRigWith(t, repofs.StrategyFlat, func(r *rig, cfg *ops.Config) {
		rows = &liveRepos{testCatalog: r.cat, live: ops.NewCatalog(r.d.Reader(), nil, nil), after: cell.New[func()](nil)}
		cfg.Catalog = rows
		cfg.Stamper = coord.Stamper()
	}, func(e *repofs.Env) { e.Admit = admits })
	return &stampedRig{rig: r, coord: coord, rows: rows, admits: admits}
}

// hookedAdmitter is the Coordinator as repofs admits handles through it, with a
// step that runs once before a chosen admission: the handles admitted before it
// were stamped and used, the ones after it meet whatever it committed.
type hookedAdmitter struct {
	coord *access.Coordinator
	hook  *cell.Cell[armed]
}

// armed is the step and how many admissions are left before it runs.
type armed struct {
	left int
	f    func()
}

func (h *hookedAdmitter) Admit(repo repofs.Repo) (func(), error) {
	prev := cell.Do(h.hook, func(a *armed) armed {
		prev := *a
		a.left = prev.left - 1
		return prev
	})
	if prev.left == 1 && prev.f != nil {
		prev.f()
	}
	return h.coord.Admit(repo)
}

// beforeAdmission runs f once, before the n-th handle admitted from now on.
func (h *hookedAdmitter) beforeAdmission(n int, f func()) {
	cell.Do(h.hook, func(a *armed) struct{} {
		*a = armed{left: n, f: f}
		return struct{}{}
	})
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52). It may run on the
// manifest writer's goroutine, so it reports with Error.
func (s *stampedRig) commitBarrier() {
	b := s.coord.Enter(s.repo)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		s.t.Error(err)
	}
}

// idleSession is a session directory older than upload.StagingMaxAge that
// nothing names, which the sweep removes.
func (s *stampedRig) idleSession(sid string) string {
	s.t.Helper()
	p := ".lumilio/work/uploads/" + sid + "/old.jpg"
	s.fx.Write(s.t, p, "x", 0o600)
	old := epoch.Add(-2 * upload.StagingMaxAge)
	if err := os.Chtimes(filepath.Join(s.fx.Dir, filepath.FromSlash(p)), old, old); err != nil {
		s.t.Fatal(err)
	}
	return p
}

// manifestOf is the manifest of a session of the rig's Repository with chunk 0
// of 1 byte received.
func (s *stampedRig) manifestOf(sid string) repofs.UploadManifest {
	return repofs.UploadManifest{
		SessionID: sid, Filename: "a.jpg", TotalSize: 2, TotalChunks: 2, RepositoryID: s.repo.String(), UserID: ops.User(s.alice),
		Status: "uploading", ReceivedChunks: []int{0}, ChunkSizes: map[int]int64{0: 1}, BytesReceived: 1, CreatedAt: epoch, LastActivity: epoch,
	}
}

func (s *stampedRig) has(rel string) bool {
	_, ok := repofstest.Snapshot(s.t, s.fx.Dir)[rel]
	return ok
}

// Every handle the unit opens after a committed barrier on its Repository is
// admitted: each is made from a row read through access.View with the
// generation's Stamper, so it carries the sequence read before the row, which
// the commit does not exceed (DESIGN 11, amendment 530). The sites: the single
// upload's staging and hash, the batch's, the ingest delivery's observation and
// its reopen for the move, the manifest write (targetOf), the restore of a
// session from its manifest, the removals (reachable) and the sweep.
func TestEveryHandleAfterACommittedBarrierIsAdmitted(t *testing.T) {
	t.Run("single upload and its delivery", func(t *testing.T) {
		s := newStampedRig(t)
		s.commitBarrier()
		a := s.accept("a.jpg", "hello")
		if out := s.deliver(a); out != work.Done() {
			t.Fatalf("outcome = %+v", out)
		}
		if c := s.commit(a.commit); c.State != upload.StagingCompleted || c.TargetPath == "" || !s.has(c.TargetPath) {
			t.Errorf("commit = %+v", c)
		}
	})
	t.Run("batch", func(t *testing.T) {
		s := newStampedRig(t)
		s.commitBarrier()
		res, err := s.batch(ops.User(s.alice), part{"single_" + sidA, "one.jpg", "first"})
		if err != nil || len(res) != 1 || !res[0].Success {
			t.Fatalf("%+v %v", res, err)
		}
	})
	t.Run("manifest write", func(t *testing.T) {
		s := newStampedRig(t)
		s.commitBarrier()
		if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); err != nil {
			t.Fatal(err)
		}
		if !s.has(".lumilio/work/uploads/" + sidA + "/session.json") {
			t.Error("no manifest written")
		}
	})
	t.Run("session restore", func(t *testing.T) {
		s := newStampedRig(t)
		if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); err != nil {
			t.Fatal(err)
		}
		s.fx.Write(t, ".lumilio/work/uploads/"+sidA+"/chunk-0", "x", 0o600)
		s.commitBarrier()
		snap, err := s.svc.CreateSession(s.rq(), ops.CreateIn{ID: sidA, User: ops.User(s.alice), Filename: "a.jpg", TotalSize: 2, TotalChunks: 2})
		if err != nil || snap.Status() != "uploading" || len(snap.Received) != 1 {
			t.Errorf("snap = %+v err = %v: the manifest was not read", snap, err)
		}
	})
	for _, whole := range []bool{false, true} {
		t.Run("removal", func(t *testing.T) {
			s := newStampedRig(t)
			if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); err != nil {
				t.Fatal(err)
			}
			s.commitBarrier()
			if err := s.svc.ApplyRemoval(sidA, s.repo.String(), whole); err != nil {
				t.Fatalf("whole %v: %v", whole, err)
			}
			if s.has(".lumilio/work/uploads/" + sidA + "/session.json") {
				t.Errorf("whole %v: the manifest stays", whole)
			}
		})
	}
	t.Run("sweep", func(t *testing.T) {
		s := newStampedRig(t)
		p := s.idleSession(sidA)
		s.commitBarrier()
		if err := s.svc.Sweep(wait.Quiesce.Start(s.clk)); err != nil || s.has(p) {
			t.Errorf("err %v, the idle directory stays %v", err, s.has(p))
		}
	})
	// The Stamper is what admits them: the zero one reads the zero Cutover,
	// older than the commit, and is refused busy for good.
	t.Run("with the zero stamper", func(t *testing.T) {
		coord := access.New(clock.NewFake(epoch))
		r := newRigWith(t, repofs.StrategyFlat, func(r *rig, cfg *ops.Config) {
			cfg.Catalog = &liveRepos{testCatalog: r.cat, live: ops.NewCatalog(r.d.Reader(), nil, nil), after: cell.New[func()](nil)}
		}, func(e *repofs.Env) { e.Admit = coord })
		s := &stampedRig{rig: r, coord: coord}
		s.commitBarrier()
		for range 2 {
			if _, err := r.svc.UploadOne(r.rq(), ops.SingleIn{Filename: "a.jpg", Size: 1, Body: strings.NewReader("x"), User: r.alice}); !errors.Is(err, repofs.ErrBusy) {
				t.Fatalf("a zero Cutover after a commit: %v", err)
			}
		}
	})
}

// A handle stamped before a commit on its Repository is refused busy, as the
// old OpenContext made a barrier wait for a counted handle before it changed
// the path (INV-52; legacy: storage/repository_fs.go:103-108). The refusal is
// the request's or the delivery's only: the next one reads the row again, with
// a new stamp, and is admitted.
func TestAHandleStampedBeforeACommitIsRefusedBusyOnce(t *testing.T) {
	t.Run("single upload", func(t *testing.T) {
		s := newStampedRig(t)
		s.rows.afterNextRead(s.commitBarrier)
		if _, err := s.svc.UploadOne(s.rq(), ops.SingleIn{Filename: "a.jpg", Size: 1, Body: strings.NewReader("x"), User: s.alice}); !errors.Is(err, repofs.ErrBusy) {
			t.Fatalf("stamped before the commit: %v", err)
		}
		a := s.accept("a.jpg", "x")
		if c := s.commit(a.commit); c.State != upload.StagingPrepared || !s.has(a.staged) {
			t.Errorf("the next request: commit = %+v", c)
		}
	})
	t.Run("batch", func(t *testing.T) {
		s := newStampedRig(t)
		s.rows.afterNextRead(s.commitBarrier)
		if _, err := s.batch(ops.User(s.alice), part{"single_" + sidA, "one.jpg", "first"}); !errors.Is(err, repofs.ErrBusy) {
			t.Fatalf("stamped before the commit: %v", err)
		}
		res, err := s.batch(ops.User(s.alice), part{"single_" + sidB, "two.jpg", "second"})
		if err != nil || len(res) != 1 || !res[0].Success {
			t.Fatalf("the next request: %+v %v", res, err)
		}
	})
	t.Run("ingest delivery", func(t *testing.T) {
		s := newStampedRig(t)
		a := s.accept("a.jpg", "x")
		s.rows.afterNextRead(s.commitBarrier)
		if out := s.deliver(a); out != work.Snooze(5*time.Second) {
			t.Fatalf("stamped before the commit: %+v", out)
		}
		if c := s.commit(a.commit); c.State != upload.StagingCommitting || !s.has(a.staged) {
			t.Errorf("commit = %+v, staged bytes there %v", c, s.has(a.staged))
		}
		if out := s.deliver(a); out != work.Done() {
			t.Fatalf("the next delivery: %+v", out)
		}
		if c := s.commit(a.commit); c.State != upload.StagingCompleted {
			t.Errorf("commit = %+v", c)
		}
	})
	t.Run("manifest write", func(t *testing.T) {
		s := newStampedRig(t)
		s.rows.afterNextRead(s.commitBarrier)
		if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); !errors.Is(err, upload.ErrBusy) || !errors.Is(err, repofs.ErrBusy) {
			t.Fatalf("stamped before the commit: %v", err)
		}
		if s.has(".lumilio/work/uploads/" + sidA + "/session.json") {
			t.Error("a refused write landed")
		}
		if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); err != nil || !s.has(".lumilio/work/uploads/"+sidA+"/session.json") {
			t.Errorf("the next write: %v", err)
		}
	})
	for _, whole := range []bool{false, true} {
		t.Run("removal", func(t *testing.T) {
			s := newStampedRig(t)
			if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); err != nil {
				t.Fatal(err)
			}
			s.rows.afterNextRead(s.commitBarrier)
			if err := s.svc.ApplyRemoval(sidA, s.repo.String(), whole); !errors.Is(err, upload.ErrBusy) || !errors.Is(err, repofs.ErrBusy) {
				t.Fatalf("whole %v, stamped before the commit: %v", whole, err)
			}
			if !s.has(".lumilio/work/uploads/" + sidA + "/session.json") {
				t.Errorf("whole %v: a refused removal removed", whole)
			}
			if err := s.svc.ApplyRemoval(sidA, s.repo.String(), whole); err != nil || s.has(".lumilio/work/uploads/"+sidA+"/session.json") {
				t.Errorf("whole %v, the next removal: %v", whole, err)
			}
		})
	}
	t.Run("sweep", func(t *testing.T) {
		s := newStampedRig(t)
		p := s.idleSession(sidA)
		s.rows.afterNextRead(s.commitBarrier)
		if err := s.svc.Sweep(wait.Quiesce.Start(s.clk)); !errors.Is(err, repofs.ErrBusy) || !s.has(p) {
			t.Fatalf("stamped before the commit: %v, directory there %v", err, s.has(p))
		}
		if err := s.svc.Sweep(wait.Quiesce.Start(s.clk)); err != nil || s.has(p) {
			t.Errorf("the next sweep: %v, directory there %v", err, s.has(p))
		}
	})
}

// A removal's Repo carries the row's reachability, and the handle open decides
// it after the barrier admitted the handle, as the old OpenContext did (DESIGN
// 11, amendment 529; repository-reachability handle-open; legacy:
// storage/repository_fs.go:124-139, :176-185). No barrier: active removes, a row
// in maintenance is busy, any other state, and a Repo made from no row, is the
// open's offline, a failed manifest operation. Under a barrier every row is
// busy, an offline one included: the admission comes first, so busy wins.
func TestARemovalAnswersAsTheOldOpen(t *testing.T) {
	const manifest = ".lumilio/work/uploads/" + sidA + "/session.json"
	for _, row := range []storage.ReachState{storage.ReachActive, storage.ReachMaintenance, storage.ReachOffline,
		storage.ReachIdentityError, storage.ReachRecoveryRequired, ""} {
		for _, barrier := range []bool{false, true} {
			t.Run(string(row), func(t *testing.T) {
				coord := access.New(clock.NewFake(epoch))
				r := newRigWith(t, repofs.StrategyFlat, nil, func(e *repofs.Env) { e.Admit = coord })
				m := (&stampedRig{rig: r}).manifestOf(sidA)
				if err := r.svc.ApplyWrite(sidA, r.repo.String(), m); err != nil {
					t.Fatal(err)
				}
				setRepository(r, row, storage.ActivityIdle)
				if barrier {
					b := coord.Enter(r.repo)
					defer b.Leave()
				}
				err := r.svc.ApplyRemoval(sidA, r.repo.String(), false)
				_, stays := repofstest.Snapshot(t, r.fx.Dir)[manifest]
				switch {
				case barrier || row == storage.ReachMaintenance:
					if !errors.Is(err, upload.ErrBusy) || !errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrOffline) || !stays {
						t.Errorf("barrier %v: %v, stays %v: want busy", barrier, err, stays)
					}
				case row == storage.ReachActive:
					if err != nil || stays {
						t.Errorf("%v, stays %v: want removed", err, stays)
					}
				default:
					if !errors.Is(err, ops.ErrManifest) || !errors.Is(err, repofs.ErrOffline) || errors.Is(err, upload.ErrBusy) || !stays {
						t.Errorf("%v, stays %v: want the open's offline", err, stays)
					}
				}
			})
		}
	}
}

// The handle's reachability is the stored column the read through the
// production adapter found (amendment 529): a row the catalog put in
// maintenance answers a removal busy, a row a maintenance left offline answers
// it offline; an upload request on either is refused by the upload admission
// before any handle, as the old ResolveRepository did (legacy:
// ingest/upload/service.go:143-149).
func TestAHandleReadsTheStoredReachability(t *testing.T) {
	s := newStampedRig(t)
	if err := s.svc.ApplyWrite(sidA, s.repo.String(), s.manifestOf(sidA)); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, s.d, storagestore.Repositories{}.BeginMaintenance(s.repo)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.ApplyRemoval(sidA, s.repo.String(), false); !errors.Is(err, repofs.ErrBusy) {
		t.Errorf("a row in maintenance: %v", err)
	}
	if _, err := s.svc.UploadOne(s.rq(), ops.SingleIn{Filename: "a.jpg", Size: 1, Body: strings.NewReader("x"), User: s.alice}); !errors.Is(err, storage.ErrRepositoryBusy) {
		t.Errorf("an upload to a row in maintenance: %v", err)
	}
	if _, err := catalogtest.Write(t, s.d, storagestore.Repositories{}.EndMaintenance(s.repo, storage.ReachOffline, storagestore.EndByCommand)); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.ApplyRemoval(sidA, s.repo.String(), false); !errors.Is(err, repofs.ErrOffline) || errors.Is(err, upload.ErrBusy) {
		t.Errorf("an offline row: %v", err)
	}
	var refused *ops.RepositoryError
	if _, err := s.svc.UploadOne(s.rq(), ops.SingleIn{Filename: "a.jpg", Size: 1, Body: strings.NewReader("x"), User: s.alice}); !errors.As(err, &refused) || !errors.Is(err, storage.ErrRepositoryOffline) {
		t.Errorf("an upload to an offline row: %v", err)
	}
	if !s.has(".lumilio/work/uploads/" + sidA + "/session.json") {
		t.Error("a refused removal removed")
	}
}
