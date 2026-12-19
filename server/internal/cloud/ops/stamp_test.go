package ops_test

import (
	"bytes"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/ops"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// armed is a step and how many events are left before it runs.
type armed struct {
	left int
	f    func()
}

// arm makes f the step that runs at the n-th event counted by fire.
func arm(c *cell.Cell[armed], n int, f func()) {
	cell.Do(c, func(a *armed) struct{} {
		*a = armed{left: n, f: f}
		return struct{}{}
	})
}

// fire counts one event and runs the armed step when it is the one.
func fire(c *cell.Cell[armed]) {
	prev := cell.Do(c, func(a *armed) armed {
		prev := *a
		a.left = prev.left - 1
		return prev
	})
	if prev.left == 1 && prev.f != nil {
		prev.f()
	}
}

// liveRepos is the operations' Catalog with the Repository rows read through
// the production adapter, ops.NewCatalog, over the rig's own catalog through
// its real reader (amendment 533), so every stamp is access.View's.
type liveRepos struct {
	ops.Catalog
	live ops.Catalog
	read *cell.Cell[armed]
}

func (c *liveRepos) Repository(st access.Stamper, dl wait.Deadline, rid id.ID) (access.Stamped[storagestore.Found], error) {
	got, err := c.live.Repository(st, dl, rid)
	fire(c.read)
	return got, err
}

// afterRead runs f once, right after the n-th Repository row read from now:
// that row and its stamp are older than whatever f commits.
func (c *liveRepos) afterRead(n int, f func()) { arm(c.read, n, f) }

// hookedAdmitter is the Coordinator as repofs admits handles through it, with
// a step that runs once before a chosen admission.
type hookedAdmitter struct {
	coord *access.Coordinator
	hook  *cell.Cell[armed]
}

func (h *hookedAdmitter) Admit(repo repofs.Repo) (func(), error) {
	fire(h.hook)
	return h.coord.Admit(repo)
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
	r := newRigWith(t, func(r *rig) {
		r.stamper = coord.Stamper()
		r.wrap = func(c ops.Catalog) ops.Catalog {
			rows = &liveRepos{Catalog: c, live: ops.NewCatalog(r.d.Reader(), nil, nil), read: cell.New(armed{})}
			return rows
		}
	}, func(e *repofs.Env) { e.Admit = admits })
	return &stampedRig{rig: r, coord: coord, rows: rows, admits: admits}
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52). It may run on the
// import's goroutine, so it reports with Error.
func (s *stampedRig) commitBarrier() {
	b := s.coord.Enter(s.repo)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		s.t.Error(err)
	}
}

// importOnce binds a credential of alice's and runs the import to its end.
func (r *rig) importOnce() cloud.ImportRun {
	r.t.Helper()
	c := r.credential(r.alice, "a")
	started, err := r.svc.BindAndStart(r.rq(), ops.BindIn{Repository: r.repo, Credential: c.ID, Access: r.access(r.alice)})
	if err != nil {
		r.t.Fatal(err)
	}
	r.settle()
	return r.runOf(started.ID)
}

func (r *rig) runOf(rid id.ID) cloud.ImportRun {
	r.t.Helper()
	run, err := r.svc.Run(r.rq(), rid, r.access(r.alice))
	if err != nil {
		r.t.Fatal(err)
	}
	return run
}

// resume resumes a run and runs it to its end.
func (r *rig) resume(prev id.ID) cloud.ImportRun {
	r.t.Helper()
	resumed, err := r.svc.ResumeRun(r.rq(), prev, r.access(r.alice))
	if err != nil {
		r.t.Fatal(err)
	}
	r.settle()
	return r.runOf(resumed.ID)
}

func (r *rig) quarantined() bool {
	for name := range repofstest.Snapshot(r.t, r.fx.Dir) {
		if strings.HasPrefix(name, repofs.QuarantineUploadsDir().String()+"/") {
			return true
		}
	}
	return false
}

const busyText = "repository is busy"

var errNetwork = errors.New("network down")

// Every handle of an import carries the cutover of the access.View that read
// the row it was made from (DESIGN 11, amendment 530): the run's read (the
// staging, every append, the hash, a failed download's quarantine), the
// capacity resample of a long download, the materialize's read and its move's
// reopen. After a committed barrier each of them is admitted, because each
// row was read after the commit. A handle that carried the zero Cutover, or
// one read before the commit, is refused busy here.
func TestEveryHandleSiteIsAdmittedAfterACommit(t *testing.T) {
	t.Run("import and materialize", func(t *testing.T) {
		s := newStampedRig(t)
		s.commitBarrier()
		// One file longer than a capacity resample, so the download reopens the
		// Repository part way.
		big := bytes.Repeat([]byte{'x'}, 16<<20+1)
		s.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}, {Key: "k2", Filename: "b.jpg", Size: int64(len(big)), ETag: "e2"}}}
		s.prov.content = map[string][]byte{"k1": []byte("hello"), "k2": big}
		run := s.importOnce()
		if run.Status != cloud.RunCompleted || run.ImportedCount != 2 || run.FailedCount != 0 {
			t.Fatalf("run = %+v", run)
		}
		files := s.mediaFiles()
		if files["inbox/a.jpg"] != "hello" || len(files["inbox/b.jpg"]) != len(big) {
			t.Errorf("files = %d", len(files))
		}
	})
	// Committed after the file was staged and hashed under the run's stamp and
	// before its staging commit is materialized: the materialize reads its own
	// row and stamp, so it is admitted though the run's stamp is now refused.
	t.Run("materialize after a commit mid-file", func(t *testing.T) {
		s := newStampedRig(t)
		s.onCommit = s.commitBarrier
		s.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
		s.prov.content = map[string][]byte{"k1": []byte("hello")}
		run := s.importOnce()
		if run.Status != cloud.RunCompleted || run.ImportedCount != 1 || s.mediaFiles()["inbox/a.jpg"] != "hello" {
			t.Fatalf("run = %+v", run)
		}
	})
	t.Run("a failed download's quarantine", func(t *testing.T) {
		s := newStampedRig(t)
		s.commitBarrier()
		s.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
		s.prov.download = map[string]error{"k1": errNetwork}
		run := s.importOnce()
		if run.Status != cloud.RunFailed || !strings.Contains(run.Error, "download cloud file k1") || strings.Contains(run.Error, busyText) {
			t.Fatalf("run = %+v", run)
		}
		if !s.quarantined() {
			t.Error("the staged session was not quarantined")
		}
	})
}

// A handle whose row was read before a barrier committed is refused busy: the
// file's operation fails, so the run fails (DESIGN 11, "No other caller maps
// it": a cloud import's staging answers it as any failed file operation, as the
// old one did, legacy: ingest/cloud/ingest_source.go:157-182, consumer.go:42-53;
// cloud-import-run running x finish-error). A resume reads a fresh stamp and is
// admitted.
func TestAStampReadBeforeACommitIsRefusedThenAFreshOneAdmitted(t *testing.T) {
	one := [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
	cases := []struct {
		name string
		// arm places the commit.
		arm func(s *stampedRig)
		// stage is the step of the file that was refused.
		stage string
	}{
		// The start reads the row first, the run second.
		{"the run's read", func(s *stampedRig) { s.rows.afterRead(2, s.commitBarrier) }, "create cloud staging file for k1"},
		{"the materialize's read", func(s *stampedRig) { s.rows.afterRead(3, s.commitBarrier) }, "materialize cloud asset"},
		// Mid-file, between the staging (the first admission) and the first
		// append: the run's stamp is held for the whole run.
		{"a commit between two handles of the run", func(s *stampedRig) { arm(s.admits.hook, 2, s.commitBarrier) }, "download cloud file k1"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := newStampedRig(t)
			s.prov.pages = one
			s.prov.content = map[string][]byte{"k1": []byte("hello")}
			c.arm(s)
			run := s.importOnce()
			if run.Status != cloud.RunFailed || !strings.Contains(run.Error, c.stage) || !strings.Contains(run.Error, busyText) || run.FailedCount != 1 {
				t.Fatalf("stamped before the commit: %+v", run)
			}
			if len(s.mediaFiles()) != 0 {
				t.Errorf("a refused import placed %v", s.mediaFiles())
			}
			again := s.resume(run.ID)
			if again.Status != cloud.RunCompleted || again.ImportedCount != 1 || s.mediaFiles()["inbox/a.jpg"] != "hello" {
				t.Errorf("the resume: %+v, files %v", again, s.mediaFiles())
			}
		})
	}
}

// The run's handles carry the row's reachability, which the handle open
// decides after the barrier admitted the handle, as the old OpenContext did
// (DESIGN 11, amendment 529; repository-reachability handle-open; legacy:
// storage/repository_fs.go:124-139, :176-185). The run fails on it as on any
// failed file operation: busy for a row in maintenance and for every row under
// a barrier (the admission comes first), the open's offline for any other
// state that is not active and for a Repo made from no row.
func TestTheRunAnswersTheHandleOpensReachability(t *testing.T) {
	for _, row := range []storage.ReachState{storage.ReachActive, storage.ReachMaintenance, storage.ReachOffline,
		storage.ReachIdentityError, storage.ReachRecoveryRequired, ""} {
		for _, barrier := range []bool{false, true} {
			t.Run(string(row), func(t *testing.T) {
				coord := access.New(clock.NewFake(epoch))
				r := newRigWith(t, nil, func(e *repofs.Env) { e.Admit = coord })
				r.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
				r.prov.content = map[string][]byte{"k1": []byte("hello")}
				// The start reads the row active; the run reads it as row.
				var reads atomic.Int32
				r.view = func(repo storagestore.Repo) storagestore.Repo {
					if reads.Add(1) >= 2 {
						repo.Reachability = row
					}
					return repo
				}
				var b *access.Barrier
				if barrier {
					r.afterStartRun = func() { b = coord.Enter(r.repo) }
				}
				run := r.importOnce()
				b.Leave()
				switch {
				case barrier || row == storage.ReachMaintenance:
					if run.Status != cloud.RunFailed || !strings.Contains(run.Error, busyText) || strings.Contains(run.Error, repofs.ErrOffline.Error()) {
						t.Errorf("barrier %v: %+v, want busy", barrier, run)
					}
				case row == storage.ReachActive:
					if run.Status != cloud.RunCompleted || run.ImportedCount != 1 {
						t.Errorf("%+v, want imported", run)
					}
				default:
					want := "reachability=" + string(row)
					if row == "" {
						want = "no repository row"
					}
					if run.Status != cloud.RunFailed || !strings.Contains(run.Error, repofs.ErrOffline.Error()+": "+want) || strings.Contains(run.Error, busyText) {
						t.Errorf("%+v, want the open's offline", run)
					}
				}
				if row != storage.ReachActive || barrier {
					if len(r.mediaFiles()) != 0 {
						t.Errorf("placed %v", r.mediaFiles())
					}
				}
			})
		}
	}
}

// The reachability a handle carries is the stored column the production
// adapter read (amendment 529): a reconcile that writes the row offline, or
// identity_error, between the start and the run's read fails the run with the
// open's offline; once the row is active again a resume imports.
func TestTheRunsHandleCarriesTheStoredReachability(t *testing.T) {
	for _, c := range []struct {
		seen storagestore.Seen
		want storage.ReachState
	}{{storagestore.SeenAbsent, storage.ReachOffline}, {storagestore.SeenIdentity, storage.ReachIdentityError}} {
		t.Run(string(c.want), func(t *testing.T) {
			s := newStampedRig(t)
			s.prov.pages = [][]ops.RemoteFile{{{Key: "k1", Filename: "a.jpg", Size: 5, ETag: "e1"}}}
			s.prov.content = map[string][]byte{"k1": []byte("hello")}
			reconcile := func(seen storagestore.Seen) {
				if _, err := catalogtest.Write(t, s.d, storagestore.Repositories{}.Reconcile(s.repo, seen, false)); err != nil {
					t.Error(err)
				}
			}
			s.afterStartRun = func() { reconcile(c.seen) }
			run := s.importOnce()
			if run.Status != cloud.RunFailed || !strings.Contains(run.Error, repofs.ErrOffline.Error()+": reachability="+string(c.want)) {
				t.Fatalf("run = %+v", run)
			}
			s.afterStartRun = nil
			reconcile(storagestore.SeenPresentValid)
			if again := s.resume(run.ID); again.Status != cloud.RunCompleted || again.ImportedCount != 1 {
				t.Errorf("the resume: %+v", again)
			}
		})
	}
}
