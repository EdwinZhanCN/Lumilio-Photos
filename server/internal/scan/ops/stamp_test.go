package ops_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/ops"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
)

// admitter is the Coordinator as repofs admits the rig's handles through it.
// before, when set, runs before the admission it counts as n (from 1): the
// place a test puts a barrier between two handles of one turn.
type admitter struct {
	coord  *access.Coordinator
	n      int
	at     int
	before func()
}

func (a *admitter) Admit(repo repofs.Repo) (func(), error) {
	a.n++
	if a.n == a.at && a.before != nil {
		a.before()
	}
	return a.coord.Admit(repo)
}

// stampedRig is a rig whose handles a real access.Coordinator admits and whose
// Repository rows the production adapter reads through access.View with that
// Coordinator's Stamper, so every handle carries a real stamp (DESIGN 11,
// amendment 530).
type stampedRig struct {
	*rig
	coord  *access.Coordinator
	admits *admitter
}

func newStampedRig(t *testing.T, mutate ...func(*ops.Config)) *stampedRig {
	t.Helper()
	coord := access.New(clock.NewFake(epoch))
	admits := &admitter{coord: coord}
	r := newRigWith(t, []repofstest.Option{func(e *repofs.Env) { e.Admit = admits }},
		append([]func(*ops.Config){func(c *ops.Config) { c.Stamper = coord.Stamper() }}, mutate...)...)
	r.cat.rows = ops.NewCatalog(r.d.Reader(), nil, nil)
	return &stampedRig{rig: r, coord: coord, admits: admits}
}

// commitBarrier is a committed path or identity change of the Repository: a
// handle stamped before it is refused from now on (INV-52).
func (s *stampedRig) commitBarrier() {
	b := s.coord.Enter(s.repo)
	defer b.Leave()
	if err := b.Commit(); err != nil {
		s.t.Fatal(err)
	}
}

// afterNextRead commits a barrier right after the next Repository row read:
// that row and its stamp are older than the commit.
func (s *stampedRig) afterNextRead() {
	s.cat.afterRead = func() {
		s.cat.afterRead = nil
		s.commitBarrier()
	}
}

func (s *stampedRig) state(t *testing.T) scan.ScanState {
	t.Helper()
	latest, err := s.reads.Latest(nil, s.dl(), s.repo.String())
	if err != nil {
		t.Fatal(err)
	}
	return latest.State
}

// Every handle of a scan carries the cutover of the access.View that read the
// row it was made from (DESIGN 11, amendment 530): the walk's listings, its
// nested-marker checks, its proofs and sweeps, the hash, the stability check
// and the sidecar read. After a committed barrier each of them is admitted,
// because each turn reads its row after the commit. A handle that carried the
// zero Cutover, or one read before the commit, is refused busy here.
func TestEveryHandleSiteIsAdmittedAfterACommit(t *testing.T) {
	s := newStampedRig(t)
	s.commitBarrier()
	s.put(one, "bytes of one")
	s.put(deep, "bytes of three")
	s.put(other, "bytes of four")
	s.fx.Write(t, "nested/.lumiliorepo", "{}", 0o644)
	first := s.run(s.request(""))
	if first.State != scan.ScanCompleted || first.Counters.Hashed != 3 || first.Counters.Errors != 0 {
		t.Fatalf("first scan = %+v", first)
	}
	// A second commit, then a file and a directory gone: the proofs and the
	// sweep run on handles of rows read after it.
	s.commitBarrier()
	s.remove(one)
	s.remove("albums/trip")
	second := s.run(s.request(""))
	if second.State != scan.ScanCompleted || second.Counters.Missing == 0 || second.Counters.Errors != 0 {
		t.Fatalf("second scan = %+v", second)
	}
	if _, ok := s.live(deep); ok {
		t.Error("the swept directory's file is still live")
	}
}

// A row read before a barrier committed gives a handle the barrier refuses
// busy: the walk turn is a turn error, the scan stays walking with nothing
// written, and the delivery snoozes (questions.md E227; repository-scan
// walking x turn-error). The next turn reads a fresh stamp and is admitted.
func TestAWalkStampedBeforeACommitIsBusyThenAFreshOneIsAdmitted(t *testing.T) {
	s := newStampedRig(t)
	s.put(one, "bytes of one")
	sid := s.request("")
	s.afterNextRead()
	_, err := s.svc.RunTurn(s.dl(), s.repo)
	if !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("turn: %v, want busy", err)
	}
	if got := s.state(t); got != scan.ScanWalking {
		t.Fatalf("state = %s, want walking", got)
	}
	if rows := s.children(""); len(rows) != 0 {
		t.Fatalf("a refused turn wrote %+v", rows)
	}
	got := s.run(sid)
	if got.State != scan.ScanCompleted || got.Counters.Hashed != 1 {
		t.Fatalf("scan = %+v", got)
	}
}

func TestAHashStampedBeforeACommitIsBusyThenAFreshOneBinds(t *testing.T) {
	s := newStampedRig(t)
	s.put(one, "bytes of one")
	s.request("")
	s.walkOnly()
	s.afterNextRead()
	if _, err := s.svc.HashPending(s.dl(), s.repo, 32); !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("hash: %v, want busy", err)
	}
	if row, ok := s.live(one); !ok || row.State != asset.EntryPendingHash {
		t.Fatalf("row = %+v, %v, want pending", row, ok)
	}
	if h, err := s.svc.HashPending(s.dl(), s.repo, 32); err != nil || h.Bound != 1 {
		t.Fatalf("hash = %+v, %v", h, err)
	}
}

// The delivery answers a busy turn with a snooze, never a retry or a failure.
func TestABusyTurnSnoozesTheDelivery(t *testing.T) {
	s := newStampedRig(t)
	s.put(one, "bytes of one")
	s.request("")
	s.afterNextRead()
	got := s.svc.Registration().Handler(s.dl(), work.Delivery{Kind: ops.KindScan, Key: s.repo.String()})
	at := s.clk.Now()
	if want := work.Snooze(wait.BusySnooze.Start(s.clk).At().Sub(at)); got != want {
		t.Fatalf("outcome = %+v, want %+v", got, want)
	}
}

// One handle of the walk's rebuild refused busy (a barrier entered and left
// around it) is the turn's error: the position it would give is not used, so
// no directory of the resumed walk is skipped (legacy: walk.go:279-298, one
// handle for the whole chain).
func TestARebuildWhoseHandleIsRefusedIsATurnErrorAndSkipsNothing(t *testing.T) {
	// The rebuild's handles: the listing of the root (1), then the
	// nested-marker check of a (2) and of b (3).
	for n := 1; n <= 3; n++ {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			// One directory a turn: the first turn commits the root and leaves
			// the cursor there, so the next turn rebuilds the root's
			// subdirectories.
			s := newStampedRig(t, func(c *ops.Config) { c.TurnFiles = 1 })
			s.put("a/one.jpg", "1")
			s.put("b/two.jpg", "2")
			sid := s.request("")
			if turn, err := s.svc.RunTurn(s.dl(), s.repo); err != nil || !turn.More {
				t.Fatalf("first turn = %+v, %v", turn, err)
			}
			var b *access.Barrier
			s.refuseNext(n, &b)
			_, err := s.svc.RunTurn(s.dl(), s.repo)
			b.Leave()
			if !errors.Is(err, repofs.ErrBusy) {
				t.Fatalf("turn: %v, want busy", err)
			}
			got := s.run(sid)
			if got.State != scan.ScanCompleted {
				t.Fatalf("scan = %+v", got)
			}
			for _, rel := range []string{"a/one.jpg", "b/two.jpg"} {
				if _, ok := s.live(rel); !ok {
					t.Errorf("%s was skipped", rel)
				}
			}
		})
	}
}

// refuseNext enters a barrier before the n-th admission from now, which it
// refuses; *b is left by the caller, after which nothing else is refused.
func (s *stampedRig) refuseNext(n int, b **access.Barrier) {
	s.admits.n, s.admits.at = 0, n
	s.admits.before = func() { *b = s.coord.Enter(s.repo) }
}

// The sidecar is read on a handle of its own; its refusal is the hash pass's
// busy, never a bind without the facts the sidecar holds (legacy: hash.go
// inspect read the sidecar under the handle that hashed the file).
func TestASidecarReadRefusedBusyLeavesTheRowPending(t *testing.T) {
	s := newStampedRig(t)
	s.put(one, "bytes of one")
	s.request("")
	s.walkOnly()
	// The hash, the stability check, then the sidecar read.
	var b *access.Barrier
	s.refuseNext(3, &b)
	_, err := s.svc.HashPending(s.dl(), s.repo, 32)
	if b == nil {
		t.Fatal("no third admission")
	}
	b.Leave()
	if !errors.Is(err, repofs.ErrBusy) {
		t.Fatalf("hash: %v, want busy", err)
	}
	if row, ok := s.live(one); !ok || row.State != asset.EntryPendingHash {
		t.Fatalf("row = %+v, %v, want pending", row, ok)
	}
}

// The sidecar read is on the generation's fenced SidecarFS, while the hash is on
// ScanFS, which no fence closes; a shutdown or a generation switch closes the
// fence between the two (DESIGN 11). That refusal (repofs.ErrStopped, nothing
// touched) is the hash pass's like busy: nothing is committed, the row stays
// pending, and the delivery snoozes rather than counting a failed attempt
// (legacy: hash.go inspect read the sidecar under the handle that hashed the
// file).
func TestASidecarReadStoppedLeavesTheRowPendingAndSnoozes(t *testing.T) {
	s := newStampedRig(t)
	s.put(one, "bytes of one")
	s.request("")
	s.walkOnly()
	if err := s.fx.Fence.Close(s.dl()); err != nil {
		t.Fatal(err)
	}
	_, err := s.svc.HashPending(s.dl(), s.repo, 32)
	if !errors.Is(err, repofs.ErrStopped) {
		t.Fatalf("hash: %v, want stopped", err)
	}
	got := s.svc.Registration().Handler(s.dl(), work.Delivery{Kind: ops.KindScan, Key: s.repo.String()})
	if want := work.Snooze(wait.BusySnooze.Start(s.clk).At().Sub(s.clk.Now())); got != want {
		t.Fatalf("outcome = %+v, want %+v", got, want)
	}
	if s.cat.hashCommits != 0 {
		t.Fatalf("CommitHash called %d times, want none", s.cat.hashCommits)
	}
	if row, ok := s.live(one); !ok || row.State != asset.EntryPendingHash {
		t.Fatalf("row = %+v, %v, want pending", row, ok)
	}
}

// The handle carries the row's reachability, which the handle's open decides
// after the barrier admitted the handle, as the old OpenContext did (DESIGN 11,
// amendment 529; repository-reachability handle-open; legacy:
// storage/repository_fs.go:124-139, :176-185). A barrier wins over every row:
// busy. A row in maintenance is busy. Any other row that is not active, and a
// Repo made from no row, is the open's offline: the walk ends the scan
// `offline` (DESIGN 11, the table of repofs.ErrOffline's callers) and the hash
// pass keeps its rows pending.
func TestTheTurnsAnswerTheHandleOpensReachability(t *testing.T) {
	rows := []storage.ReachState{storage.ReachActive, storage.ReachMaintenance, storage.ReachOffline,
		storage.ReachIdentityError, storage.ReachRecoveryRequired, ""}
	for _, row := range rows {
		for _, barrier := range []bool{false, true} {
			t.Run(fmt.Sprintf("%q barrier %v", row, barrier), func(t *testing.T) {
				busy := barrier || row == storage.ReachMaintenance
				// The walk.
				s := newStampedRig(t)
				s.put(one, "bytes of one")
				s.request("")
				s.cat.view = func(r storagestore.Repo) storagestore.Repo { r.Reachability = row; return r }
				var b *access.Barrier
				if barrier {
					b = s.coord.Enter(s.repo)
				}
				turn, err := s.svc.RunTurn(s.dl(), s.repo)
				b.Leave()
				state := s.state(t)
				switch {
				case busy:
					if !errors.Is(err, repofs.ErrBusy) || errors.Is(err, repofs.ErrOffline) || state != scan.ScanWalking {
						t.Errorf("walk: %+v, %v, %s; want busy, walking", turn, err, state)
					}
				case row == storage.ReachActive:
					if err != nil || state != scan.ScanCompleted {
						t.Errorf("walk: %+v, %v, %s; want completed", turn, err, state)
					}
				default:
					if err != nil || state != scan.ScanOffline {
						t.Errorf("walk: %+v, %v, %s; want offline", turn, err, state)
					}
				}
				if row != storage.ReachActive || barrier {
					if rows := s.children(""); len(rows) != 0 {
						t.Errorf("a refused walk wrote %+v", rows)
					}
				}

				// The hash pass, over a row the walk left pending.
				h := newStampedRig(t)
				h.put(one, "bytes of one")
				h.request("")
				h.walkOnly()
				h.cat.view = func(r storagestore.Repo) storagestore.Repo { r.Reachability = row; return r }
				if barrier {
					b = h.coord.Enter(h.repo)
				}
				got, err := h.svc.HashPending(h.dl(), h.repo, 1)
				b.Leave()
				switch {
				case busy:
					if !errors.Is(err, repofs.ErrBusy) || got.Bound != 0 {
						t.Errorf("hash: %+v, %v; want busy", got, err)
					}
				case row == storage.ReachActive:
					if err != nil || got.Bound != 1 {
						t.Errorf("hash: %+v, %v; want bound", got, err)
					}
				default:
					if err != nil || got.Bound != 0 || !got.More {
						t.Errorf("hash: %+v, %v; want nothing bound and More", got, err)
					}
				}
				if r, ok := h.live(one); row != storage.ReachActive || barrier {
					if !ok || r.State != asset.EntryPendingHash {
						t.Errorf("row = %+v, %v, want pending", r, ok)
					}
				}
			})
		}
	}
}

// The reachability a handle carries is the stored column the production
// adapter read (amendment 529): a reconcile that wrote the row offline or
// identity_error ends the walk offline; once the row is active again the next
// scan completes.
func TestTheWalkCarriesTheStoredReachability(t *testing.T) {
	for _, c := range []struct {
		seen storagestore.Seen
		want storage.ReachState
	}{{storagestore.SeenAbsent, storage.ReachOffline}, {storagestore.SeenIdentity, storage.ReachIdentityError}} {
		t.Run(string(c.want), func(t *testing.T) {
			s := newStampedRig(t)
			s.put(one, "bytes of one")
			reconcile := func(seen storagestore.Seen) {
				t.Helper()
				if _, err := catalogtest.Write(t, s.d, storagestore.Repositories{}.Reconcile(s.repo, seen, false)); err != nil {
					t.Fatal(err)
				}
			}
			reconcile(c.seen)
			first := s.run(s.request(""))
			if first.State != scan.ScanOffline {
				t.Fatalf("first scan = %+v", first)
			}
			reconcile(storagestore.SeenPresentValid)
			if again := s.run(s.request("")); again.State != scan.ScanCompleted || again.Counters.Hashed != 1 {
				t.Fatalf("second scan = %+v", again)
			}
		})
	}
}

// Amendment 527: a known-content bind that made a row live at a path key
// after the walk read the directory refuses the walk's insert there (the
// unique live path, repository-entry (none) x A1). That is a turn error: the
// scan stays walking, never failed under E223, and the delivery retries; the
// next turn re-plans the directory and the scan completes.
func TestALivePathTakenAfterTheListingIsATurnErrorNotAFailure(t *testing.T) {
	r := newRig(t)
	r.put(one, "bytes of one")
	sid := r.request("")
	applies := 0
	r.cat.beforeApply = func() {
		// The root's batch inserts inbox; inbox's batch, planned off the
		// listing and the rows read before this, inserts one.
		if applies++; applies != 2 {
			return
		}
		if _, err := catalogtest.Write(t, r.d, bindFixture(assetstoretest.Insert, assetstoretest.Fixture{Owner: r.alice, Repository: r.repo, Name: one})); err != nil {
			t.Fatal(err)
		}
	}
	var err error
	r.cat.applyHook = func(e error) {
		if e != nil {
			err = e
		}
	}
	out := r.svc.Registration().Handler(r.dl(), work.Delivery{Kind: ops.KindScan, Key: r.repo.String()})
	if out == work.Done() || out == work.More(0) || out == work.Stale() || out == work.Snooze(wait.BusySnooze.Start(r.clk).At().Sub(r.clk.Now())) {
		t.Fatalf("outcome = %+v, want a retry", out)
	}
	if !errors.Is(err, asset.ErrRefused) || errors.Is(err, scan.ErrInvalid) || !strings.Contains(err.Error(), asset.RefuseLivePathTaken) {
		t.Fatalf("the batch: %v, want the live path's refusal", err)
	}
	got, gerr := r.cat.Get(nil, r.dl(), r.repo, sid)
	if gerr != nil || got.State != scan.ScanWalking || got.FinishedAt != nil {
		t.Fatalf("scan = %+v, %v; want walking", got, gerr)
	}
	if final := r.run(sid); final.State != scan.ScanCompleted {
		t.Fatalf("scan = %+v", final)
	}
}

// bindFixture is f with its fixture bound, a write the rig runs.
func bindFixture[Tx, V, R any](f func(Tx, V) (R, error), v V) func(Tx) (R, error) {
	return func(tx Tx) (R, error) { return f(tx, v) }
}

// The hash pass opens a pending file before it judges the file's name, as the
// old pass inspected it first (legacy: hash.go:68-98): a Repository whose
// handle is refused offline marks no pending row unsupported, whatever its
// name.
func TestAnOfflineHashMarksNothingUnsupported(t *testing.T) {
	s := newStampedRig(t)
	s.put(one, "bytes of one")
	s.request("")
	s.walkOnly()
	if h, err := s.svc.HashPending(s.dl(), s.repo, 32); err != nil || h.Bound != 1 {
		t.Fatalf("hash = %+v, %v", h, err)
	}
	// A pending row whose name the server does not index, as an older build
	// may have left one.
	const notes = "inbox/notes.txt"
	s.put(notes, "not media")
	if _, err := catalogtest.Write(t, s.d, bindFixture(assetstore.Entries{}.Insert, assetstore.NewEntry{
		Event: asset.EntryOnA1FileAppeared, Repository: s.repo, Path: notes, PathKey: s.key(notes), ParentKey: s.key("inbox"),
		Kind: asset.File, State: asset.EntryPendingHash, Stat: asset.Stat{Size: 9, MtimeNS: old.UnixNano()},
	})); err != nil {
		t.Fatal(err)
	}
	s.cat.view = func(r storagestore.Repo) storagestore.Repo { r.Reachability = storage.ReachOffline; return r }
	if h, err := s.svc.HashPending(s.dl(), s.repo, 32); err != nil || h.Bound != 0 {
		t.Fatalf("hash = %+v, %v", h, err)
	}
	if row, ok := s.row(notes); !ok || row.State != asset.EntryPendingHash {
		t.Errorf("%s = %+v, %v, want pending", notes, row, ok)
	}
	// Reachable again, the name is judged: B2.
	s.cat.view = nil
	if _, err := s.svc.HashPending(s.dl(), s.repo, 32); err != nil {
		t.Fatal(err)
	}
	if row, ok := s.row(notes); !ok || row.State != asset.EntryUnsupported {
		t.Errorf("%s = %+v, %v, want unsupported", notes, row, ok)
	}
}
