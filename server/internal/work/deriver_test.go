package work

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

// fakeViewer answers a View from the plan registered under the source's name,
// and refuses the first `refuse` of them.
type fakeViewer struct {
	refuse atomic.Int64
	views  atomic.Int64
	// refused receives one value for every refused View (nil: none is sent).
	refused *wait.Queue[struct{}]
	plans   map[string]func() (states.Plan, error) // written before the loop starts

	nows *cell.Cell[[]time.Time] // the instant of every View, in order
}

func (v *fakeViewer) seen() []time.Time {
	return cell.Do(v.nows, func(n *[]time.Time) []time.Time { return append([]time.Time(nil), *n...) })
}

var errNoConn = errors.New("no connection")

func (v *fakeViewer) View(_ wait.Deadline, now time.Time, src Source) (states.Plan, error) {
	v.views.Add(1)
	cell.Do(v.nows, func(n *[]time.Time) struct{} { *n = append(*n, now); return struct{}{} })
	if v.refuse.Add(-1) >= 0 {
		if v.refused != nil {
			v.refused.TryPut(struct{}{})
		}
		return states.Plan{}, errNoConn
	}
	return v.plans[src.Name]()
}

type fakeSubmitter struct {
	fail    atomic.Int64
	calls   atomic.Int64
	repairs map[string]func() error
}

func (s *fakeSubmitter) Submit(_ wait.Deadline, r Repair) error {
	s.calls.Add(1)
	if s.fail.Add(-1) >= 0 {
		return wait.ErrTimeout
	}
	return s.repairs[r.Name]()
}

type dvRig struct {
	t      *testing.T
	fk     *clock.Fake
	ledger *Ledger
	wake   *wait.Signal
	viewer *fakeViewer
	sub    *fakeSubmitter
	group  *run.Group
	work   *wait.Waiter // the test's position on the ledger's work signal
}

func newDvRig(t *testing.T) *dvRig {
	t.Helper()
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	return &dvRig{t: t, fk: fk, ledger: l, wake: &wait.Signal{}, viewer: &fakeViewer{nows: cell.New([]time.Time(nil)), plans: map[string]func() (states.Plan, error){}}, sub: &fakeSubmitter{repairs: map[string]func() error{}},
		group: run.NewGroup(fk), work: l.Work().Waiter()}
}

func (r *dvRig) dl() wait.Deadline { return wait.Quiesce.Start(r.fk) }

func (r *dvRig) start(sources []Source, repairs []Repair) {
	r.t.Helper()
	d := NewDeriver(DeriverConfig{Clock: r.fk, Ledger: r.ledger, Viewer: r.viewer, Submitter: r.sub, Wake: r.wake,
		Sources: sources, Repairs: repairs})
	r.group.Go("deriver", d.Run)
}

// delivered returns once a pass has inserted something (W1 raised the work signal).
func (r *dvRig) delivered() {
	r.t.Helper()
	if err := r.work.Wait(r.dl()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *dvRig) finish() {
	r.t.Helper()
	r.group.Stop()
	if j, err := r.group.Wait(r.dl()); err != nil || j.IsZero() {
		r.t.Fatalf("join: %v", err)
	}
	if err := r.group.Errors(); err != nil {
		r.t.Fatal(err)
	}
	if v := r.ledger.Violations(); v != 0 {
		r.t.Fatalf("table violations: %d", v)
	}
}

// source registers a plan under a name and returns the source that names it.
func (r *dvRig) source(name string, f func() (states.Plan, error)) Source {
	r.viewer.plans[name] = f
	return Source{Name: name}
}

func (r *dvRig) fixed(name string, items ...states.Insert) Source {
	return r.source(name, func() (states.Plan, error) { return states.Plan{Due: items}, nil })
}

// The first pass runs at once, with no commit.
func TestFirstPassDerivesAtOnce(t *testing.T) {
	r := newDvRig(t)
	r.start([]Source{r.fixed("f", ins("analyze_asset", "a"), ins("enrich_asset", "b"))}, nil)
	r.delivered()
	if f := r.ledger.Snapshot(); f.Available != 2 {
		t.Fatalf("%+v", f)
	}
	r.fk.BlockUntil(1) // at rest on its signal, within DeriverIdle
	r.finish()
}

// A pass that ended in an error waits DeriverRetry, not DeriverIdle: a View
// refused once, one commit before it; the delivery exists after DeriverRetry
// with no further commit (DESIGN 7.3, amendment 008).
func TestFailedPassRetriesAfterDeriverRetry(t *testing.T) {
	r := newDvRig(t)
	r.viewer.refused = wait.NewQueue[struct{}](4)
	var wanted atomic.Bool
	src := r.source("f", func() (states.Plan, error) {
		if wanted.Load() {
			return states.Plan{Due: []states.Insert{ins("analyze_asset", "a")}}, nil
		}
		return states.Plan{}, nil
	})
	r.start([]Source{src}, nil)
	r.fk.BlockUntil(1) // the first pass found nothing; the deriver is parked on its signal
	if r.viewer.views.Load() != 1 {
		t.Fatalf("views = %d", r.viewer.views.Load())
	}
	wanted.Store(true)
	r.viewer.refuse.Store(1)
	r.wake.Notify() // the commit that wants the work; the pass it starts is refused
	if _, err := r.viewer.refused.Take(r.dl()); err != nil {
		t.Fatal(err)
	}
	r.fk.BlockUntil(1) // the failed pass is over and the deriver is parked again
	if f := r.ledger.Snapshot(); f.Available != 0 || r.viewer.views.Load() != 2 {
		t.Fatalf("a failed pass inserts nothing: %+v views %d", f, r.viewer.views.Load())
	}
	r.fk.Advance(wait.DeriverRetry.Start(r.fk).At().Sub(r.fk.Now()) - time.Nanosecond)
	if f := r.ledger.Snapshot(); f.Available != 0 {
		t.Fatalf("not yet: %+v", f)
	}
	r.fk.Advance(time.Nanosecond)
	r.delivered()
	if f := r.ledger.Snapshot(); f.Available != 1 {
		t.Fatalf("%+v", f)
	}
	if r.viewer.views.Load() != 3 {
		t.Fatalf("views = %d", r.viewer.views.Load())
	}
	r.finish()
}

// A due instant a read returned bounds the wait: the delivery appears at it
// with no commit and no idle pass (I-5 C).
func TestDueInstantEndsTheWait(t *testing.T) {
	r := newDvRig(t)
	due := epoch.Add(3 * time.Second)
	src := r.source("deferred", func() (states.Plan, error) {
		if r.fk.Now().Before(due) {
			return states.Plan{Next: due}, nil
		}
		return states.Plan{Due: []states.Insert{ins("scan_repository_batch", "repo")}}, nil
	})
	r.start([]Source{src}, nil)
	r.fk.BlockUntil(1)
	if f := r.ledger.Snapshot(); f.Available != 0 {
		t.Fatalf("%+v", f)
	}
	r.fk.Advance(3 * time.Second)
	r.delivered()
	if f := r.ledger.Snapshot(); f.Available != 1 {
		t.Fatalf("%+v", f)
	}
	r.finish()
}

// An instant not after the start of the pass is a source's mistake and is
// dropped: the wait is DeriverIdle, not a spin.
func TestDueInstantNotInTheFutureIsDropped(t *testing.T) {
	r := newDvRig(t)
	var reads atomic.Int64
	src := r.source("late", func() (states.Plan, error) {
		reads.Add(1)
		return states.Plan{Next: epoch}, nil
	})
	r.start([]Source{src}, nil)
	r.fk.BlockUntil(1)
	r.fk.Advance(wait.DeriverIdle.Start(r.fk).At().Sub(r.fk.Now()) - time.Nanosecond)
	if reads.Load() != 1 {
		t.Fatalf("reads = %d: the deriver spun", reads.Load())
	}
	r.fk.Advance(time.Nanosecond) // the idle pass
	r.fk.BlockUntil(1)
	if reads.Load() != 2 {
		t.Fatalf("reads = %d", reads.Load())
	}
	r.finish()
}

// An instant that came due while the pass was reading is kept: the wait ends
// at once and the next pass derives it, with no advance of DeriverIdle (I-5 C;
// legacy scheduler.go:85-97 clamps at zero).
func TestDueInstantReachedDuringThePassEndsTheWaitAtOnce(t *testing.T) {
	r := newDvRig(t)
	due := epoch.Add(time.Second)
	var reads atomic.Int64
	src := r.source("racing", func() (states.Plan, error) {
		if reads.Add(1) == 1 {
			r.fk.Advance(2 * time.Second) // the instant passes while the pass runs
			return states.Plan{Next: due}, nil
		}
		return states.Plan{Due: []states.Insert{ins("scan_repository_batch", "repo")}}, nil
	})
	r.start([]Source{src}, nil)
	r.delivered()
	if f := r.ledger.Snapshot(); f.Available != 1 || reads.Load() != 2 {
		t.Fatalf("%+v reads %d", f, reads.Load())
	}
	r.finish()
}

// A commit wakes the deriver: the next pass derives what it announced.
func TestCommitSignalStartsAPass(t *testing.T) {
	r := newDvRig(t)
	var wanted atomic.Bool
	src := r.source("flag", func() (states.Plan, error) {
		if wanted.Load() {
			return states.Plan{Due: []states.Insert{ins("analyze_asset", "late")}}, nil
		}
		return states.Plan{}, nil
	})
	r.start([]Source{src}, nil)
	r.fk.BlockUntil(1)
	wanted.Store(true)
	r.wake.Notify()
	r.delivered()
	if f := r.ledger.Snapshot(); f.Available != 1 {
		t.Fatalf("%+v", f)
	}
	r.finish()
}

func TestRepairsRunBeforeSourcesAndAFailedRepairAbortsThePass(t *testing.T) {
	r := newDvRig(t)
	var order []string // only the deriver's goroutine appends; read after the join
	r.sub.repairs["ocr"] = func() error { order = append(order, "repair"); return nil }
	repair := Repair{Name: "ocr"}
	src := r.source("s", func() (states.Plan, error) {
		order = append(order, "source")
		return states.Plan{Due: []states.Insert{ins("enrich_asset", "x")}}, nil
	})
	r.sub.fail.Store(1) // the first repair is withdrawn
	r.start([]Source{src}, []Repair{repair})
	r.fk.BlockUntil(1)
	if f := r.ledger.Snapshot(); f.Available != 0 || r.viewer.views.Load() != 0 {
		t.Fatalf("a withdrawn repair aborts the pass before any read: %+v", f)
	}
	r.fk.Advance(wait.DeriverRetry.Start(r.fk).At().Sub(r.fk.Now()))
	r.delivered()
	r.finish()
	if len(order) != 2 || order[0] != "repair" || order[1] != "source" {
		t.Fatalf("order = %v", order)
	}
}

// Every source is asked before anything is inserted; one that fails keeps the
// pass from inserting, and the others' due instants still bound the retry.
func TestOneRefusedReadInsertsNothing(t *testing.T) {
	r := newDvRig(t)
	r.viewer.refuse.Store(0)
	calls := 0
	bad := r.source("bad", func() (states.Plan, error) {
		calls++
		if calls == 1 {
			return states.Plan{}, errors.New("sql: no such table")
		}
		return states.Plan{}, nil
	})
	next := epoch.Add(2 * time.Second)
	ok := r.source("ok", func() (states.Plan, error) {
		return states.Plan{Due: []states.Insert{ins("analyze_asset", "a")}, Next: next}, nil
	})
	r.start([]Source{ok, bad}, nil)
	r.fk.BlockUntil(1)
	if f := r.ledger.Snapshot(); f.Available != 0 {
		t.Fatalf("%+v", f)
	}
	r.fk.Advance(2 * time.Second) // the due instant known from the failed pass bounds the retry
	r.delivered()
	if f := r.ledger.Snapshot(); f.Available != 1 {
		t.Fatalf("%+v", f)
	}
	r.finish()
}

func TestStopEndsTheLoop(t *testing.T) {
	r := newDvRig(t)
	r.start(nil, nil)
	r.fk.BlockUntil(1)
	r.finish()
}

func TestPlanDeriversInsertOnlyKnownKindsOnce(t *testing.T) {
	r := newDvRig(t)
	r.start([]Source{r.fixed("f1", ins("analyze_asset", "a"), ins("analyze_asset", "a"), ins("bogus", "z")), r.fixed("f2", ins("analyze_asset", "a"))}, nil)
	r.delivered()
	if f := r.ledger.Snapshot(); f.Available != 1 {
		t.Fatalf("%+v", f)
	}
	r.finish()
}

// One instant per pass: the clock is read once, in UTC and truncated to the
// microsecond, and every source of the pass is handed that value (DESIGN 7.3,
// amendment 445).
func TestPassHandsOneInstantToEverySource(t *testing.T) {
	r := newDvRig(t)
	zone := time.FixedZone("UTC+5", 5*3600)
	r.fk = clock.NewFake(epoch.In(zone))
	r.ledger = NewLedger(r.fk)
	r.group = run.NewGroup(r.fk)
	r.work = r.ledger.Work().Waiter()
	r.fk.Advance(1234 * time.Nanosecond)
	var passes atomic.Int64
	a := r.source("a", func() (states.Plan, error) { passes.Add(1); return states.Plan{}, nil })
	b := r.source("b", func() (states.Plan, error) {
		r.fk.Advance(time.Millisecond) // the clock moves during the pass
		return states.Plan{}, nil
	})
	c := r.fixed("c")
	r.start([]Source{a, b, c}, nil)
	r.fk.BlockUntil(1)
	got := r.viewer.seen()
	want := epoch.Add(time.Microsecond)
	if len(got) != 3 || passes.Load() != 1 {
		t.Fatalf("views = %v, source a read %d times", got, passes.Load())
	}
	for i, n := range got {
		if !n.Equal(want) || n.Location() != time.UTC {
			t.Errorf("source %d saw %v, want %v", i, n, want)
		}
	}
	r.finish()
}

// An instant at the pass's instant (the clock truncated to the microsecond) is
// dropped; one a microsecond later is the Next that bounds the wait.
//
// The idle pass is reached by an Advance that ends exactly at the first
// pass's DeriverIdle deadline, never past it: the second pass runs while
// Advance is still firing, so an Advance past that deadline would also fire
// the wait a microsecond on that the second pass arms whenever the deriver
// gets there first.
func TestNextAtTheInstantIsDroppedAndLaterOneIsKept(t *testing.T) {
	r := newDvRig(t)
	r.fk.Advance(500 * time.Nanosecond) // the clock is not on a microsecond
	var reads atomic.Int64
	src := r.source("next", func() (states.Plan, error) {
		start := r.fk.Now().UTC().Truncate(time.Microsecond) // the pass's instant
		switch reads.Add(1) {
		case 1:
			return states.Plan{Next: start}, nil // at the instant: dropped, the wait is DeriverIdle
		case 2:
			return states.Plan{Next: start.Add(time.Microsecond)}, nil // kept: ends the wait a microsecond on
		}
		return states.Plan{}, nil
	})
	r.start([]Source{src}, nil)
	r.fk.BlockUntil(1)
	// The first pass's wait: the clock has not moved since the deriver made it.
	idle := wait.DeriverIdle.Start(r.fk).At()
	r.fk.Advance(time.Microsecond) // far short of DeriverIdle: no pass
	if reads.Load() != 1 {
		t.Fatalf("reads = %d: an instant at the pass's was kept", reads.Load())
	}
	r.fk.Advance(idle.Sub(r.fk.Now()) - time.Nanosecond)
	if reads.Load() != 1 {
		t.Fatalf("reads = %d: a pass before DeriverIdle", reads.Load())
	}
	r.fk.Advance(time.Nanosecond) // the idle pass, at the deadline exactly
	r.fk.BlockUntil(1)
	if reads.Load() != 2 {
		t.Fatalf("reads = %d", reads.Load())
	}
	r.fk.Advance(time.Microsecond) // the later instant, far short of DeriverIdle
	r.fk.BlockUntil(1)
	if reads.Load() != 3 {
		t.Fatalf("reads = %d: the instant a microsecond after the pass's was not the wait", reads.Load())
	}
	r.finish()
}

// A cancel is a finish that raises the deriver's signal (DESIGN 7.2, 7.3 (b),
// amendment 550): a Viewer cancels the available delivery of c through the
// dispatcher between its read and its return. The pass inserts x and nothing
// for c, and the pass the cancel's signal starts derives c, still due, with no
// commit and before DeriverIdle.
func TestCancelDuringThePassIsDerivedByTheNextPass(t *testing.T) {
	r := newDvRig(t)
	d := NewDispatcher(DispatcherConfig{Clock: r.fk, Ledger: r.ledger, Settled: r.wake})
	r.ledger.Insert(r.ledger.Mark(), []states.Insert{ins("analyze_asset", "c")})
	reads := 0 // the deriver's goroutine only
	var availableAtSecondRead atomic.Int64
	availableAtSecondRead.Store(-1)
	src := r.source("s", func() (states.Plan, error) {
		switch reads++; reads {
		case 1:
			if !d.Cancel("analyze_asset", "c") {
				t.Error("cancel c")
			}
		case 2:
			availableAtSecondRead.Store(r.ledger.Snapshot().Available)
		}
		return states.Plan{Due: []states.Insert{ins("analyze_asset", "c"), ins("analyze_asset", "x")}}, nil
	})
	r.start([]Source{src}, nil)
	r.delivered()
	r.fk.BlockUntil(1)
	if got := availableAtSecondRead.Load(); got != 1 {
		t.Fatalf("available at the second pass's read = %d, want 1 (x only: the first pass refused c)", got)
	}
	if f := r.ledger.Snapshot(); f.Available != 2 || f.Cancelled != 1 {
		t.Fatalf("the pass after the cancel: %+v", f)
	}
	r.finish()
}

// The pass's mark is taken before the repairs and the reads (DESIGN 7.3,
// amendment 550): a repair settles the running delivery of r and a Viewer
// settles that of v, each raising the deriver's signal after the ledger holds
// the outcome as the dispatcher does (7.3 (b)); the source reads both due. The
// pass inserts nothing for them, and the pass the signal starts derives both,
// still due.
func TestKeyFinishedDuringThePassIsNotInsertedByIt(t *testing.T) {
	r := newDvRig(t)
	r.ledger.Insert(r.ledger.Mark(), []states.Insert{ins("analyze_asset", "r"), ins("analyze_asset", "v")})
	seqs := map[string]uint64{}
	for range 2 {
		x := r.ledger.Take()
		if !x.Found {
			t.Fatalf("take = %+v", x)
		}
		seqs[x.Delivery.Key] = x.Delivery.Seq
	}
	settle := func(key string) {
		if !r.ledger.Settle(seqs[key], states.ResultOK, "", 0) {
			t.Errorf("settle %s", key)
		}
		r.wake.Notify()
	}
	repairs := 0 // the deriver's goroutine only
	r.sub.repairs["fix"] = func() error {
		if repairs++; repairs == 1 {
			settle("r")
		}
		return nil
	}
	reads := 0
	var availableAtSecondRead atomic.Int64
	availableAtSecondRead.Store(-1)
	src := r.source("s", func() (states.Plan, error) {
		switch reads++; reads {
		case 1:
			settle("v") // between the read and its return
		case 2:
			availableAtSecondRead.Store(r.ledger.Snapshot().Available)
		}
		return states.Plan{Due: []states.Insert{ins("analyze_asset", "r"), ins("analyze_asset", "v")}}, nil
	})
	r.start([]Source{src}, []Repair{{Name: "fix"}})
	r.delivered()
	r.fk.BlockUntil(1)
	if got := availableAtSecondRead.Load(); got != 0 {
		t.Fatalf("the first pass inserted %d deliveries of keys that finished after its mark", got)
	}
	if f := r.ledger.Snapshot(); f.Available != 2 || f.Completed != 2 {
		t.Fatalf("the second pass: %+v", f)
	}
	r.finish()
}
