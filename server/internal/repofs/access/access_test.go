package access

import (
	"errors"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/repofs/states"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func ids(n int) []id.ID {
	out := make([]id.ID, n)
	for i := range out {
		out[i] = id.Nth(uint64(i + 1))
	}
	return out
}

// homeLocation is the Storage Location the test rows name.
var homeLocation = id.Nth(900)

func repoRow(r id.ID, cutover uint64) repofs.Repo {
	return repofs.Repo{ID: r, Location: homeLocation, Cutover: repofs.MintCutover(cutover)}
}

func fixture() (*Coordinator, *clock.Fake) {
	c := clock.NewFake(epoch)
	return New(c), c
}

func mustLease(t *testing.T, co *Coordinator, c clock.Clock, sp Spec) *Lease {
	t.Helper()
	l, err := co.AcquireLifecycle(wait.Lease.Start(c), sp)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestAdmitterContract(t *testing.T) {
	var _ repofs.Admitter = (*Coordinator)(nil)
	if !errors.Is(ErrBusy, repofs.ErrBusy) {
		t.Fatal("ErrBusy is repofs.ErrBusy")
	}
}

func TestSpecKeyOrderIsLocationPathsThenRepositoriesByUUID(t *testing.T) {
	r := ids(3)
	loc := id.Nth(100)
	sp := Spec{Location: loc, Paths: []string{"/b", "/a", "/a"}, Repositories: []id.ID{r[2], r[0], r[1], r[0]}}
	var got []string
	for _, k := range sp.keys() {
		got = append(got, k.key)
	}
	want := []string{"location/" + loc.String(), "path//a", "path//b"}
	var rs []string
	for _, x := range r {
		rs = append(rs, "repo/"+x.String())
	}
	slices.Sort(rs)
	want = append(want, rs...)
	if !slices.Equal(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if sp.keys()[0].mode == 0 || (Spec{Location: loc, LocationExclusive: true}).keys()[0].mode == sp.keys()[0].mode {
		t.Fatal("location mode follows LocationExclusive")
	}
}

func TestLeaseWaitsFIFOAndIsGrantedOnRelease(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	first := mustLease(t, co, c, Spec{Repositories: []id.ID{r}})
	g := run.NewGroup(c)
	order := cell.New([]int{})
	const waiters = 4
	for i := 0; i < waiters; i++ {
		g.Go("waiter", func(wait.Deadline) {
			l, err := co.AcquireLifecycle(wait.Lease.Start(c), Spec{Repositories: []id.ID{r}})
			if err != nil {
				t.Errorf("waiter %d: %v", i, err)
				return
			}
			cell.Do(order, func(o *[]int) struct{} { *o = append(*o, i); return struct{}{} })
			l.Release()
		})
		c.BlockUntil(i + 1) // waiter i is queued before waiter i+1 starts
	}
	first.Release()
	first.Release() // idempotent
	if j, err := g.Wait(wait.Shutdown.Start(c)); err != nil || j.IsZero() {
		t.Fatal(err)
	}
	if got := cell.Do(order, func(o *[]int) []int { return slices.Clone(*o) }); !slices.Equal(got, []int{0, 1, 2, 3}) {
		t.Fatalf("grant order %v, want queue order", got)
	}
	if n := cell.Do(co.st, func(s *state) int { return len(s.leases) + s.active }); n != 0 {
		t.Fatalf("lease state leaked: %d", n)
	}
}

func TestQueuedExclusiveKeepsLaterSharedWaitersBehindIt(t *testing.T) {
	co, c := fixture()
	loc := id.Nth(50)
	holder := mustLease(t, co, c, Spec{Location: loc}) // shared
	g := run.NewGroup(c)
	order := cell.New([]string{})
	grab := func(name string, excl bool) {
		g.Go(name, func(wait.Deadline) {
			l, err := co.AcquireLifecycle(wait.Lease.Start(c), Spec{Location: loc, LocationExclusive: excl})
			if err != nil {
				t.Errorf("%s: %v", name, err)
				return
			}
			cell.Do(order, func(o *[]string) struct{} { *o = append(*o, name); return struct{}{} })
			l.Release()
		})
	}
	grab("exclusive", true)
	c.BlockUntil(1)
	// A shared lease is compatible with the held one, yet it must queue behind
	// the exclusive waiter.
	grab("shared1", false)
	c.BlockUntil(2)
	grab("shared2", false)
	c.BlockUntil(3)
	holder.Release()
	if j, err := g.Wait(wait.Shutdown.Start(c)); err != nil || j.IsZero() {
		t.Fatal(err)
	}
	got := cell.Do(order, func(o *[]string) []string { return slices.Clone(*o) })
	// The two shared waiters are granted together, so only their set is fixed.
	if len(got) != 3 || got[0] != "exclusive" || !slices.Contains(got, "shared1") || !slices.Contains(got, "shared2") {
		t.Fatalf("grant order %v", got)
	}
	if n := cell.Do(co.st, func(s *state) int { return len(s.leases) + s.active }); n != 0 {
		t.Fatalf("lease state leaked: %d", n)
	}
}

func TestLeaseWaitIsCappedAtLeaseWhateverTheCallerAllows(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	first := mustLease(t, co, c, Spec{Repositories: []id.ID{r}})
	g := run.NewGroup(c)
	out := wait.NewQueue[error](1)
	g.Go("waiter", func(wait.Deadline) {
		_, err := co.AcquireLifecycle(wait.Quiesce.Start(c), Spec{Repositories: []id.ID{r}})
		out.TryPut(err)
	})
	c.BlockUntil(1)
	c.Advance(30 * time.Second) // Lease, though the caller allowed 15 minutes
	g.Wait(wait.Shutdown.Start(c))
	err, _ := out.Take(wait.TryOnly.Start(c))
	if !errors.Is(err, ErrBusy) || !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	first.Release()
}

func TestLeaseWaitEndsAtItsBudgetAndWithdraws(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	first := mustLease(t, co, c, Spec{Repositories: []id.ID{r}})
	g := run.NewGroup(c)
	out := wait.NewQueue[error](1)
	g.Go("waiter", func(wait.Deadline) {
		_, err := co.AcquireLifecycle(wait.Lease.Start(c), Spec{Repositories: []id.ID{r}})
		out.TryPut(err)
	})
	c.BlockUntil(1)
	c.Advance(30 * time.Second)
	g.Wait(wait.Shutdown.Start(c))
	err, _ := out.Take(wait.TryOnly.Start(c))
	if !errors.Is(err, ErrBusy) || !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	first.Release()
	if n := cell.Do(co.st, func(s *state) int { return len(s.leases) + s.active }); n != 0 {
		t.Fatalf("withdrawn waiter left state: %d", n)
	}
	mustLease(t, co, c, Spec{Repositories: []id.ID{r}}).Release()
}

func TestTryOnlyNeverQueues(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	held := mustLease(t, co, c, Spec{Repositories: []id.ID{r}})
	_, err := co.AcquireLifecycle(wait.TryOnly.Start(c), Spec{Repositories: []id.ID{r}})
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("got %v", err)
	}
	held.Release()
	if l, err := co.AcquireLifecycle(wait.TryOnly.Start(c), Spec{Repositories: []id.ID{r}}); err != nil {
		t.Fatal(err)
	} else {
		l.Release()
	}
}

func TestSharedLocationLeasesRunTogetherAndExcludeTheLocation(t *testing.T) {
	co, c := fixture()
	loc := ids(1)[0]
	a := mustLease(t, co, c, Spec{Location: loc})
	b := mustLease(t, co, c, Spec{Location: loc})
	if _, err := co.AcquireLifecycle(wait.TryOnly.Start(c), Spec{Location: loc, LocationExclusive: true}); !errors.Is(err, ErrBusy) {
		t.Fatalf("exclusive over shared: %v", err)
	}
	a.Release()
	b.Release()
	mustLease(t, co, c, Spec{Location: loc, LocationExclusive: true}).Release()
}

func TestLeaseHoldsRepository(t *testing.T) {
	co, c := fixture()
	r := ids(3)
	a, b, other := r[0], r[1], r[2]
	loc := id.Nth(100)
	l := mustLease(t, co, c, Spec{Location: loc, LocationExclusive: true, Repositories: []id.ID{a, b}})
	if !l.HoldsRepository(a) || !l.HoldsRepository(b) {
		t.Fatal("holds the Spec's Repositories")
	}
	if l.HoldsRepository(other) {
		t.Fatal("does not hold another id")
	}
	if l.HoldsRepository(loc) {
		t.Fatal("the Location id is not a Repository")
	}
	l.Release()
	if l.HoldsRepository(a) || l.HoldsRepository(b) {
		t.Fatal("holds nothing after Release")
	}
	var nilLease *Lease
	if nilLease.HoldsRepository(a) {
		t.Fatal("nil lease holds nothing")
	}
	d := mustLease(t, co, c, Spec{Repositories: []id.ID{a, a}})
	defer d.Release()
	if !d.HoldsRepository(a) {
		t.Fatal("duplicate id is held once and still answers true")
	}
}

func TestFailedSetGivesBackWhatItTook(t *testing.T) {
	co, c := fixture()
	r := ids(2)
	// The acquisition order is by UUID string; r[0] sorts first, r[1] second.
	if k := (Spec{Repositories: []id.ID{r[1], r[0]}}).keys(); len(k) != 2 || k[0].key != "repo/"+r[0].String() {
		t.Fatalf("ids do not sort as the test assumes: %v", k)
	}
	blocker := mustLease(t, co, c, Spec{Repositories: []id.ID{r[1]}})
	// r[0] is taken first, then r[1] is refused: r[0] must be given back.
	if _, err := co.AcquireLifecycle(wait.TryOnly.Start(c), Spec{Repositories: r}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	// A leak fails here at once (ErrBusy), it cannot hang: TryOnly never queues.
	got, err := co.AcquireLifecycle(wait.TryOnly.Start(c), Spec{Repositories: []id.ID{r[0]}})
	if err != nil {
		t.Fatalf("the key taken before the refusal leaked: %v", err)
	}
	got.Release()
	blocker.Release()
	if n := cell.Do(co.st, func(s *state) int { return len(s.leases) + s.active }); n != 0 {
		t.Fatalf("lease state leaked: %d", n)
	}
	mustLease(t, co, c, Spec{Repositories: r}).Release()
}

// Property: overlapping sets taken in any argument order by many goroutines
// never deadlock and never overlap in their critical sections.
func TestLeaseSetsNeverDeadlockOrOverlap(t *testing.T) {
	co, c := fixture()
	pool := ids(5)
	loc := id.Nth(100)
	g := run.NewGroup(c)
	inside := cell.New(map[id.ID]int{})
	bad := cell.New(0)
	for w := 0; w < 8; w++ {
		rng := rand.New(rand.NewPCG(uint64(w), 99))
		g.Go("w", func(wait.Deadline) {
			for i := 0; i < 40; i++ {
				var set []id.ID
				for _, r := range pool {
					if rng.IntN(2) == 0 {
						set = append(set, r)
					}
				}
				rng.Shuffle(len(set), func(a, b int) { set[a], set[b] = set[b], set[a] })
				sp := Spec{Repositories: set}
				if rng.IntN(3) == 0 {
					sp.Location = loc
				}
				l, err := co.AcquireLifecycle(wait.Lease.Start(c), sp)
				if err != nil {
					cell.Do(bad, func(n *int) struct{} { *n++; return struct{}{} })
					return
				}
				for _, r := range set {
					if cell.Do(inside, func(m *map[id.ID]int) int { (*m)[r]++; return (*m)[r] }) > 1 {
						cell.Do(bad, func(n *int) struct{} { *n++; return struct{}{} })
					}
				}
				for _, r := range set {
					cell.Do(inside, func(m *map[id.ID]int) struct{} { (*m)[r]--; return struct{}{} })
				}
				l.Release()
			}
		})
	}
	if j, err := g.Wait(wait.Shutdown.Start(c)); err != nil || j.IsZero() {
		t.Fatal(err)
	}
	if n := cell.Do(bad, func(n *int) int { return *n }); n != 0 {
		t.Fatalf("%d violations", n)
	}
}

func TestQuiesceRefusesLaterLeasesAndWaitsForHeldOnes(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	held := mustLease(t, co, c, Spec{Repositories: []id.ID{r}})
	g := run.NewGroup(c)
	out := wait.NewQueue[error](2)
	g.Go("queued", func(wait.Deadline) {
		_, err := co.AcquireLifecycle(wait.Lease.Start(c), Spec{Repositories: []id.ID{r}})
		out.TryPut(err)
	})
	c.BlockUntil(1)
	var q Quiesced
	g.Go("quiesce", func(wait.Deadline) {
		var err error
		q, err = co.Quiesce(wait.Shutdown.Start(c))
		out.TryPut(err)
	})
	// the queued waiter ends with ErrStopped
	if e, _ := out.Take(wait.Cleanup.Start(c)); !errors.Is(e, ErrStopped) || !errors.Is(e, ErrBusy) {
		t.Fatalf("queued: %v", e)
	}
	c.BlockUntil(1) // Quiesce waits for the held lease
	if _, err := co.AcquireLifecycle(wait.Lease.Start(c), Spec{}); !errors.Is(err, ErrStopped) || !errors.Is(err, ErrBusy) {
		t.Fatalf("after quiesce: %v", err)
	}
	held.Release()
	if e, _ := out.Take(wait.Cleanup.Start(c)); e != nil {
		t.Fatalf("quiesce: %v", e)
	}
	g.Wait(wait.Shutdown.Start(c))
	if q.IsZero() {
		t.Fatal("no proof")
	}
}

func TestQuiesceTimesOutWithoutProof(t *testing.T) {
	co, c := fixture()
	held := mustLease(t, co, c, Spec{Repositories: ids(1)})
	g := run.NewGroup(c)
	out := wait.NewQueue[Quiesced](1)
	g.Go("q", func(wait.Deadline) {
		q, _ := co.Quiesce(wait.Shutdown.Start(c))
		out.TryPut(q)
	})
	c.BlockUntil(1)
	c.Advance(10 * time.Second)
	g.Wait(wait.Shutdown.Start(c))
	if q, _ := out.Take(wait.TryOnly.Start(c)); !q.IsZero() {
		t.Fatal("a timed-out quiesce proves nothing")
	}
	held.Release()
	if q, err := co.Quiesce(wait.TryOnly.Start(c)); err != nil || q.IsZero() {
		t.Fatalf("second round: %v", err)
	}
}

func TestBarrierRefusesAtOnceAndDrainWaitsForHandles(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	rel, err := co.Admit(repoRow(r, 0))
	if err != nil {
		t.Fatal(err)
	}
	b := co.Enter(r)
	if _, err := co.Admit(repoRow(r, 0)); !errors.Is(err, ErrBusy) {
		t.Fatalf("under barrier: %v", err)
	}
	g := run.NewGroup(c)
	out := wait.NewQueue[error](1)
	g.Go("drain", func(wait.Deadline) { out.TryPut(b.Drain(wait.Shutdown.Start(c))) })
	c.BlockUntil(1)
	rel()
	rel() // idempotent
	g.Wait(wait.Shutdown.Start(c))
	if e, _ := out.Take(wait.TryOnly.Start(c)); e != nil {
		t.Fatalf("drain: %v", e)
	}
	b.Leave()
	b.Leave()
	if r2, err := co.Admit(repoRow(r, 0)); err != nil {
		t.Fatal(err)
	} else {
		r2()
	}
	if err := b.Drain(wait.TryOnly.Start(c)); !errors.Is(err, ErrBarrierLeft) {
		t.Fatalf("drain after leave: %v", err)
	}
}

func TestDrainTimesOutBusyAndKeepsTheBarrier(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	rel, _ := co.Admit(repoRow(r, 0))
	b := co.Enter(r)
	g := run.NewGroup(c)
	out := wait.NewQueue[error](1)
	g.Go("drain", func(wait.Deadline) { out.TryPut(b.Drain(wait.Quiesce.Start(c))) })
	c.BlockUntil(1)
	c.Advance(30 * time.Second) // BarrierDrain, though the caller allowed 15 minutes
	g.Wait(wait.Shutdown.Start(c))
	err, _ := out.Take(wait.TryOnly.Start(c))
	if !errors.Is(err, ErrBusy) || !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	if _, err := co.Admit(repoRow(r, 0)); !errors.Is(err, ErrBusy) {
		t.Fatal("barrier must stay entered")
	}
	rel()
	b.Leave()
}

func TestBarriersCountAndLocationBarrierCoversChildren(t *testing.T) {
	co, _ := fixture()
	r := ids(2)
	loc := id.Nth(50)
	a := co.Enter(r[0])
	b := co.EnterLocation(loc, r[0], r[1])
	if !co.LocationInMaintenance(loc) {
		t.Fatal("location barrier")
	}
	b.Leave()
	if co.LocationInMaintenance(loc) {
		t.Fatal("location barrier left")
	}
	if _, err := co.Admit(repoRow(r[0], 0)); !errors.Is(err, ErrBusy) {
		t.Fatal("the first barrier still covers r0")
	}
	if rel, err := co.Admit(repoRow(r[1], 0)); err != nil {
		t.Fatal(err)
	} else {
		rel()
	}
	a.Leave()
}

// A Repo stamped by View before a Commit is refused on the committed
// Repository for good; one stamped after it is admitted (INV-52, amendment 530).
func TestCommitRefusesOlderHandlesForGood(t *testing.T) {
	co, _ := fixture()
	rd, clk := reader(t)
	r := ids(1)[0]
	old := stamp(t, co.Stamper(), rd, clk)
	b := co.Enter(r)
	if err := b.Commit(); err != nil {
		t.Fatal(err)
	}
	b.Leave()
	if err := b.Commit(); !errors.Is(err, ErrBarrierLeft) {
		t.Fatal(err)
	}
	if _, err := co.Admit(stampedRow(r, old)); !errors.Is(err, ErrBusy) {
		t.Fatalf("stale handle: %v", err)
	}
	if rel, err := co.Admit(stampedRow(r, stamp(t, co.Stamper(), rd, clk))); err != nil {
		t.Fatal(err)
	} else {
		rel()
	}
	if _, err := co.Admit(stampedRow(r, old)); !errors.Is(err, ErrBusy) {
		t.Fatalf("a stale handle is refused for good, not once: %v", err)
	}
}

// Property: random admit/release/enter/leave runs keep the counts the table
// says: no handle opens under a barrier, and a drained barrier has no handle.
func TestGateRandomRun(t *testing.T) {
	co, _ := fixture()
	r := ids(1)[0]
	rng := rand.New(rand.NewPCG(3, 4))
	var rels []func()
	var bars []*Barrier
	for i := 0; i < 4000; i++ {
		switch rng.IntN(4) {
		case 0:
			rel, err := co.Admit(repoRow(r, 0))
			if (err == nil) == (len(bars) > 0) {
				t.Fatalf("admit under %d barriers: %v", len(bars), err)
			}
			if err == nil {
				rels = append(rels, rel)
			}
		case 1:
			if len(rels) > 0 {
				k := rng.IntN(len(rels))
				rels[k]()
				rels = slices.Delete(rels, k, k+1)
			}
		case 2:
			bars = append(bars, co.Enter(r))
		case 3:
			if len(bars) > 0 {
				k := rng.IntN(len(bars))
				bars[k].Leave()
				bars = slices.Delete(bars, k, k+1)
			}
		}
		g := cell.Do(co.st, func(s *state) states.Gate { return *s.gateFor(r) })
		if g.InFlight != len(rels) || g.Maintenance != len(bars) {
			t.Fatalf("counts %+v vs %d handles %d barriers", g, len(rels), len(bars))
		}
	}
}

func claimDir(t *testing.T) string {
	t.Helper()
	return t.TempDir()
}

func TestOwnershipClaimFollowUndoRelease(t *testing.T) {
	co, c := fixture()
	if err := co.StartOwnership(); err != nil {
		t.Fatal(err)
	}
	if err := co.StartOwnership(); err == nil {
		t.Fatal("acquire-all while on is refused")
	}
	base := claimDir(t)
	p1 := filepath.Join(base, "a")
	if err := os.Mkdir(p1, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := co.Claim(nil, KindRepository, p1); !errors.Is(err, ErrNoLease) {
		t.Fatalf("a claim needs a lease: %v", err)
	}
	l := mustLease(t, co, c, Spec{Repositories: ids(1)})
	cl, err := co.Claim(l, KindRepository, p1)
	if err != nil || !cl.Took() || !co.Owns(KindRepository, p1) {
		t.Fatalf("claim: %v %v", cl, err)
	}
	if _, err := os.Stat(filepath.Join(p1, ".lumiliorepo.lock")); err != nil {
		t.Fatal(err)
	}
	again, err := co.Claim(l, KindRepository, p1)
	if err != nil || again.Took() {
		t.Fatalf("held claim is a no-op: %v %v", again, err)
	}
	if err := co.Undo(l, again); err != nil || !co.Owns(KindRepository, p1) {
		t.Fatal("the undo of a no-op claim keeps the key")
	}
	// the tree moves; the claim follows it
	p2 := filepath.Join(base, "b")
	err = os.Rename(p1, p2)
	if runtime.GOOS == "windows" {
		if err == nil {
			t.Fatal("Windows moved a folder with an open file in it")
		}
		_, _ = co.Release(l, KindRepository, p1)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	moved, err := co.Claim(l, KindRepository, p2)
	if err != nil || moved.Took() || !co.Owns(KindRepository, p2) || co.Owns(KindRepository, p1) || co.Held() != 1 {
		t.Fatalf("follow: %v %v held=%d", moved, err, co.Held())
	}
	// a second process (another open file) is refused, once, at once
	other := New(c)
	other.StartOwnership()
	if _, err := other.ClaimBoot(KindRepository, p2); !errors.Is(err, ErrContended) {
		t.Fatalf("contended: %v", err)
	}
	if rel, err := co.Release(l, KindRepository, p2); err != nil || !rel || co.Held() != 0 {
		t.Fatal("detach")
	}
	if cl2, err := other.ClaimBoot(KindRepository, p2); err != nil || !cl2.Took() {
		t.Fatalf("free after detach: %v", err)
	}
	// undo of a claim this operation took
	p3 := filepath.Join(base, "c")
	os.Mkdir(p3, 0o755)
	took, err := co.Claim(l, KindRepository, p3)
	if err != nil || !took.Took() {
		t.Fatal(err)
	}
	if err := co.Undo(l, took); err != nil || co.Owns(KindRepository, p3) {
		t.Fatal("undo releases what the operation took")
	}
	l.Release()
	if _, err := co.Claim(l, KindRepository, p3); !errors.Is(err, ErrNoLease) {
		t.Fatal("a released lease claims nothing")
	}
}

func TestClaimsAreNoOpsWhileOwnershipIsOff(t *testing.T) {
	co, _ := fixture()
	cl, err := co.ClaimBoot(KindRepository, claimDir(t))
	if err != nil || cl.Took() || co.Held() != 0 {
		t.Fatalf("%v %v", cl, err)
	}
}

func TestStorageLocationLockName(t *testing.T) {
	co, _ := fixture()
	co.StartOwnership()
	d := claimDir(t)
	if _, err := co.ClaimBoot(KindStorageLocation, d); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d, ".lumilioroot.lock")); err != nil {
		t.Fatal(err)
	}
	p, err := co.Probe(KindStorageLocation, d)
	if err != nil || !p.Ours {
		t.Fatalf("%v %v", p, err)
	}
}

func TestReleaseAllNeedsBothProofsAndFreesInReverseOrder(t *testing.T) {
	co, c := fixture()
	co.StartOwnership()
	base := claimDir(t)
	var paths []string
	for _, n := range []string{"a", "b", "c"} {
		p := filepath.Join(base, n)
		os.Mkdir(p, 0o755)
		if _, err := co.ClaimBoot(KindRepository, p); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	g := run.NewGroup(c)
	joined, _ := g.Wait(wait.TryOnly.Start(c))
	q, err := co.Quiesce(wait.TryOnly.Start(c))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := co.ReleaseAll(Quiesced{}, joined); !errors.Is(err, ErrNotQuiesced) {
		t.Fatal("no quiesce proof")
	}
	if _, err := co.ReleaseAll(q, run.Joined{}); !errors.Is(err, ErrNotQuiesced) {
		t.Fatal("no join proof")
	}
	if _, err := New(c).ReleaseAll(q, joined); !errors.Is(err, ErrNotQuiesced) {
		t.Fatal("proof of another coordinator")
	}
	keys, err := co.ReleaseAll(q, joined)
	if err != nil || len(keys) != 3 || !slices.IsSortedFunc(keys, func(a, b string) int { return compareStr(b, a) }) {
		t.Fatalf("%v %v", keys, err)
	}
	if co.Held() != 0 {
		t.Fatal("ownership is off")
	}
	// the lock files are free: another coordinator takes them
	other := New(c)
	other.StartOwnership()
	for _, p := range paths {
		if _, err := other.ClaimBoot(KindRepository, p); err != nil {
			t.Fatalf("%s still locked: %v", p, err)
		}
	}
	if keys, err := co.ReleaseAll(q, joined); err != nil || len(keys) != 0 {
		t.Fatal("a second release frees nothing")
	}
}

func compareStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestUnlistedRepositoryOfABarrieredLocationIsRefusedUntilLeave(t *testing.T) {
	co, _ := fixture()
	r := ids(2)
	b := co.EnterLocation(homeLocation, r[0]) // r[1] is not listed
	for i := 0; i < 2; i++ {
		if _, err := co.Admit(repoRow(r[1], 0)); !errors.Is(err, ErrBusy) {
			t.Fatalf("unlisted child while draining/drained: %v", err)
		}
	}
	// A refusal changed no gate: the unlisted Repository's own gate is open.
	other := repofs.Repo{ID: r[1], Location: id.Nth(901)}
	rel, err := co.Admit(other)
	if err != nil {
		t.Fatalf("a row of another Location is admitted: %v", err)
	}
	rel()
	b.Leave()
	rel, err = co.Admit(repoRow(r[1], 0))
	if err != nil {
		t.Fatalf("after leave: %v", err)
	}
	rel()
	if s := cell.Do(co.st, func(s *state) int { return s.gateFor(r[1]).InFlight }); s != 0 {
		t.Fatalf("in flight %d", s)
	}
}

func TestLocationRefusalCountsNoHandleAndKeepsOthers(t *testing.T) {
	co, _ := fixture()
	r := ids(2)
	b := co.EnterLocation(homeLocation)
	if _, err := co.Admit(repoRow(r[0], 0)); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if n := cell.Do(co.st, func(s *state) int { return s.gateFor(r[0]).InFlight }); n != 0 {
		t.Fatalf("a refused Admit counted %d handle(s)", n)
	}
	rel, err := co.Admit(repofs.Repo{ID: r[1], Location: id.Nth(901)})
	if err != nil {
		t.Fatalf("a Repository of another Location is unaffected: %v", err)
	}
	rel()
	b.Leave()
	b.Leave()
	if co.LocationInMaintenance(homeLocation) {
		t.Fatal("left")
	}
}

// The token Lifecycle binds, asked directly. TestLifecycleBindsTheTokenOfItsBarrier
// drives the same decisions through a real LifecycleFS.
func ownsOf(b *Barrier, r id.ID) error { return barrierToken{b}.Owns(r) }

func TestLifecycleOfAnEmptyGenerationStaysEmpty(t *testing.T) {
	co, _ := fixture()
	b := co.Enter(ids(1)[0])
	defer b.Leave()
	if got := b.Lifecycle(repofs.LifecycleFS{}); got != (repofs.LifecycleFS{}) {
		t.Fatal("binding the zero LifecycleFS must stay unusable")
	}
}

func TestBoundCallOnAListedDrainedRepositoryWorksWhileAPlainHandleIsRefused(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	b := co.Enter(r)
	if err := b.Drain(wait.TryOnly.Start(c)); err != nil {
		t.Fatal(err)
	}
	if err := ownsOf(b, r); err != nil {
		t.Fatalf("listed and drained: %v", err)
	}
	if _, err := co.Admit(repoRow(r, 0)); !errors.Is(err, ErrBusy) {
		t.Fatalf("plain handle: %v", err)
	}
	if n := cell.Do(co.st, func(s *state) int { return s.gateFor(r).InFlight }); n != 0 {
		t.Fatalf("Owns counted %d handle(s)", n)
	}
	b.Leave()
	if err := ownsOf(b, r); !errors.Is(err, ErrBarrierLeft) {
		t.Fatalf("after leave: %v", err)
	}
}

func TestBoundCallRefusedForAnUnlistedRepository(t *testing.T) {
	co, c := fixture()
	r := ids(2)
	b := co.Enter(r[0])
	defer b.Leave()
	if err := b.Drain(wait.TryOnly.Start(c)); err != nil {
		t.Fatal(err)
	}
	if err := ownsOf(b, r[1]); !errors.Is(err, ErrBusy) {
		t.Fatalf("unlisted: %v", err)
	}
	loc := co.EnterLocation(homeLocation) // a Location barrier lists no child here
	defer loc.Leave()
	if err := ownsOf(loc, r[1]); !errors.Is(err, ErrBusy) {
		t.Fatalf("unlisted child of a Location barrier: %v", err)
	}
}

func TestBoundCallRefusedForARepositoryDrainedUnderAnotherBarrier(t *testing.T) {
	co, c := fixture()
	r := ids(2)
	b := co.Enter(r[0])
	defer b.Leave()
	other := co.Enter(r[1])
	defer other.Leave()
	if err := b.Drain(wait.TryOnly.Start(c)); err != nil {
		t.Fatal(err)
	}
	if err := other.Drain(wait.TryOnly.Start(c)); err != nil {
		t.Fatal(err)
	}
	if err := ownsOf(other, r[1]); err != nil {
		t.Fatalf("its own barrier: %v", err)
	}
	if err := ownsOf(b, r[1]); !errors.Is(err, ErrBusy) {
		t.Fatalf("drained under another barrier, not listed: %v", err)
	}
}

func TestLifecycleBindsTheTokenOfItsBarrier(t *testing.T) {
	co, c := fixture()
	f := repofstest.New(t, "", "")
	call := func(l repofs.LifecycleFS) error {
		_, _, err := l.ListReceipts(f.Repo)
		return err
	}
	if err := call(f.Gen.Lifecycle); err != nil {
		t.Fatalf("unbound call (fixture admits all): %v", err)
	}
	// A barrier that does not list the Repository refuses the bound call; the
	// unbound one is unaffected.
	not := co.Enter(ids(1)[0])
	if err := not.Drain(wait.TryOnly.Start(c)); err != nil {
		t.Fatal(err)
	}
	if err := call(not.Lifecycle(f.Gen.Lifecycle)); !errors.Is(err, ErrBusy) {
		t.Fatalf("bound, unlisted: %v", err)
	}
	if err := call(f.Gen.Lifecycle); err != nil {
		t.Fatalf("unbound after a refusal: %v", err)
	}
	not.Leave()
	// Listed: refused until drained, then allowed.
	rel, err := co.Admit(f.Repo) // a handle open before the barrier is entered
	if err != nil {
		t.Fatal(err)
	}
	b := co.Enter(f.Repo.ID)
	bound := b.Lifecycle(f.Gen.Lifecycle)
	if err := call(bound); !errors.Is(err, ErrBusy) {
		t.Fatalf("bound, listed, not drained: %v", err)
	}
	rel()
	if err := b.Drain(wait.TryOnly.Start(c)); err != nil {
		t.Fatal(err)
	}
	if err := call(bound); err != nil {
		t.Fatalf("bound, listed, drained: %v", err)
	}
	if _, err := co.Admit(f.Repo); !errors.Is(err, ErrBusy) {
		t.Fatalf("plain admission while drained: %v", err)
	}
	b.Leave()
	if err := call(bound); !errors.Is(err, ErrBarrierLeft) {
		t.Fatalf("bound after Leave: %v", err)
	}
	if err := call(f.Gen.Lifecycle); err != nil {
		t.Fatalf("unbound after Leave: %v", err)
	}
}

func TestBoundCallRefusedWhileAHandleIsOpenBeforeTheDrain(t *testing.T) {
	co, c := fixture()
	r := ids(1)[0]
	rel, err := co.Admit(repoRow(r, 0))
	if err != nil {
		t.Fatal(err)
	}
	b := co.Enter(r)
	defer b.Leave()
	if err := ownsOf(b, r); !errors.Is(err, ErrBusy) {
		t.Fatalf("draining: %v", err)
	}
	rel()
	if err := b.Drain(wait.TryOnly.Start(c)); err != nil {
		t.Fatal(err)
	}
	if err := ownsOf(b, r); err != nil {
		t.Fatalf("drained: %v", err)
	}
}
