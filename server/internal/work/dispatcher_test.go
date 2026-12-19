package work

import (
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

type dRig struct {
	t       *testing.T
	fk      *clock.Fake
	ledger  *Ledger
	d       *Dispatcher
	group   *run.Group
	settled *wait.Queue[struct{}]
}

// rigWaker is the signal handed to the dispatcher: it counts each settle in a
// queue the test takes from, and passes the call on to a spy.
type rigWaker struct {
	q     *wait.Queue[struct{}]
	inner Waker
}

func (w *rigWaker) Notify() {
	if w.inner != nil {
		w.inner.Notify()
	}
	w.q.TryPut(struct{}{})
}

func newDRig(t *testing.T, workers int, settled func(*Ledger) Waker) *dRig {
	t.Helper()
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	var inner Waker
	if settled != nil {
		inner = settled(l)
	}
	q := wait.NewQueue[struct{}](64)
	return &dRig{t: t, fk: fk, ledger: l, group: run.NewGroup(fk), settled: q,
		d: NewDispatcher(DispatcherConfig{Clock: fk, Ledger: l, Workers: workers, Settled: &rigWaker{q, inner}})}
}

// awaitSettled returns once n outcomes are in the ledger and their signal
// has been raised.
func (r *dRig) awaitSettled(n int) {
	r.t.Helper()
	for i := 0; i < n; i++ {
		if _, err := r.settled.Take(r.dl()); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *dRig) dl() wait.Deadline { return wait.Quiesce.Start(r.fk) }

func (r *dRig) register(kind string, h Handler) {
	r.t.Helper()
	if err := r.d.Register(Registration{Kind: kind, Budget: wait.DeliveryAnalyze, Handler: h}); err != nil {
		r.t.Fatal(err)
	}
}

func (r *dRig) deliver(items ...states.Insert) {
	r.ledger.Insert(r.ledger.Mark(), items)
	r.ledger.Work().Notify() // W1: the deriver raises the work signal after a pass that inserted
}

func (r *dRig) await(g *wait.Gate) {
	r.t.Helper()
	if err := g.Wait(r.dl()); err != nil {
		r.t.Fatal(err)
	}
}

func (r *dRig) finish() {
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

// Two idle workers, two inserts in one pass: both deliveries start before the
// first finishes (DESIGN 7.4 W3; I-5 A).
func TestTwoIdleWorkersStartTwoDeliveriesTogether(t *testing.T) {
	r := newDRig(t, 2, nil)
	startedA, startedB, release := wait.NewGate(), wait.NewGate(), wait.NewGate()
	hold := func(started *wait.Gate) Handler {
		return func(dl wait.Deadline, _ Delivery) Outcome {
			started.Open()
			if err := release.Wait(dl); err != nil {
				return Retry(err)
			}
			return Done()
		}
	}
	r.register("analyze_asset", hold(startedA))
	r.register("enrich_asset", hold(startedB))
	r.d.Start(r.group)
	r.fk.BlockUntil(2) // both workers are idle
	r.deliver(ins("analyze_asset", "a"), ins("enrich_asset", "b"))
	r.await(startedA)
	r.await(startedB)
	if f := r.ledger.Snapshot(); f.Running != 2 {
		t.Fatalf("running = %d, want 2", f.Running)
	}
	release.Open()
	r.awaitSettled(2)
	if f := r.ledger.Snapshot(); f.Completed != 2 {
		t.Fatalf("%+v", f)
	}
	r.finish()
}

// A snoozed delivery starts again at its instant with no commit and no idle pass.
func TestSnoozedDeliveryStartsAtItsInstant(t *testing.T) {
	r := newDRig(t, 1, nil)
	first, second := wait.NewGate(), wait.NewGate()
	var calls atomic.Int64
	r.register("scan_repository_batch", func(_ wait.Deadline, d Delivery) Outcome {
		if calls.Add(1) == 1 {
			first.Open()
			return Snooze(10 * time.Second)
		}
		if d.Attempt != 1 {
			t.Errorf("a snooze spends no attempt: %d", d.Attempt)
		}
		second.Open()
		return Done()
	})
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(ins("scan_repository_batch", "repo"))
	r.await(first)
	r.fk.BlockUntil(1) // parked until the snooze's instant
	if f := r.ledger.Snapshot(); f.Scheduled != 1 {
		t.Fatalf("a ten second snooze is scheduled: %+v", f)
	}
	r.fk.Advance(10 * time.Second)
	r.await(second)
	r.finish()
	if f := r.ledger.Snapshot(); f.Completed != 1 || calls.Load() != 2 {
		t.Fatalf("%+v calls=%d", f, calls.Load())
	}
}

func TestPanicIsAnErrorOfThatDeliveryAndRetried(t *testing.T) {
	r := newDRig(t, 1, nil)
	done := wait.NewGate()
	var calls atomic.Int64
	r.register("analyze_asset", func(_ wait.Deadline, d Delivery) Outcome {
		if calls.Add(1) == 1 {
			panic("kaput") //nolint:forbidigo // the test is that a handler's panic is an error of its delivery
		}
		if d.Attempt != 2 {
			t.Errorf("attempt = %d, want 2", d.Attempt)
		}
		done.Open()
		return Done()
	})
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(ins("analyze_asset", "a"))
	r.awaitSettled(1)
	r.fk.BlockUntil(1) // after the panic: parked for the one second backoff
	f := r.ledger.Snapshot()
	if f.Available != 1 || len(f.Queues[0].Samples) != 0 {
		t.Fatalf("%+v", f)
	}
	r.fk.Advance(time.Second)
	r.await(done)
	r.finish()
}

// E8 is the delivery's own deadline passing: the handler blocks on it, the
// budget passes, and the timeout takes the error's choice (amendment 490): on
// the first attempt the 1 s retry is within the scheduler interval, so the
// delivery is `available`; on the second the 16 s retry is beyond it, so it is
// `retryable`. A shutdown ends the third as an error.
//
// Each Advance ends exactly at the instant of the timer whose effect is then
// asserted, never past it: the worker settles while Advance is still firing,
// so an Advance past the handler's deadline would also fire the retry timer
// the worker arms at deadline+1s whenever the worker gets there first, and the
// snapshot would see the next attempt running.
func TestOwnDeadlinePassingIsE8AndShutdownIsAnError(t *testing.T) {
	r := newDRig(t, 1, nil)
	first, second, third := wait.NewGate(), wait.NewGate(), wait.NewGate()
	var calls atomic.Int64
	var deadline atomic.Value // time.Time: the deadline of the running attempt
	untilDeadline := func() time.Duration { return deadline.Load().(time.Time).Sub(r.fk.Now()) }
	r.register("transcode_media", func(dl wait.Deadline, _ Delivery) Outcome {
		deadline.Store(dl.At())
		switch calls.Add(1) {
		case 1:
			first.Open()
		case 2:
			second.Open()
		default:
			third.Open()
		}
		// never opened: ends when the budget passes, or with the generation's stop
		return Retry(wait.NewGate().Wait(dl))
	})
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(ins("transcode_media", "m"))
	r.await(first)
	r.fk.BlockUntil(1)                             // the handler is parked on its deadline
	if d := untilDeadline(); d != 10*time.Minute { // DeliveryAnalyze
		t.Fatalf("the first attempt's deadline is %v away, want the rig's budget DeliveryAnalyze, 10m", d)
	}
	r.fk.Advance(untilDeadline()) // to DeliveryAnalyze, the budget of the rig
	r.awaitSettled(1)
	r.fk.BlockUntil(1)
	if f := r.ledger.Snapshot(); f.Available != 1 || f.Retryable != 0 || len(f.Queues[0].Samples) != 0 {
		t.Fatalf("a first-attempt E8 timeout is available: %+v", f)
	}
	r.fk.Advance(time.Second)
	r.await(second)
	r.fk.BlockUntil(1)
	if d := untilDeadline(); d != 10*time.Minute { // DeliveryAnalyze
		t.Fatalf("the second attempt's deadline is %v away, want the rig's budget DeliveryAnalyze, 10m", d)
	}
	r.fk.Advance(untilDeadline())
	r.awaitSettled(1)
	r.fk.BlockUntil(1)
	if f := r.ledger.Snapshot(); f.Retryable != 1 || f.Available != 0 || f.Queues[0].Samples[0].LastError != wait.ErrTimeout.Error() ||
		f.Queues[0].Samples[0].Attempt != 2 {
		t.Fatalf("a second-attempt E8 timeout is retryable: %+v", f)
	}
	r.fk.Advance(16 * time.Second)
	r.await(third)
	r.finish() // the stop cancels the handler's deadline: an error, recorded
	f := r.ledger.Snapshot()
	if f.Retryable != 1 || f.Queues[0].Samples[0].LastError != wait.ErrCancelled.Error() || f.Queues[0].Samples[0].Attempt != 3 {
		t.Fatalf("%+v", f.Queues[0].Samples)
	}
}

// A timeout of a call the handler made, with the delivery's own deadline
// still ahead, is an ordinary error: E4, a 1 s backoff, `available`.
func TestInnerTimeoutIsE4(t *testing.T) {
	r := newDRig(t, 1, nil)
	var calls atomic.Int64
	done := wait.NewGate()
	r.register("transcode_media", func(_ wait.Deadline, d Delivery) Outcome {
		if calls.Add(1) == 1 {
			return Retry(wait.ErrTimeout)
		}
		done.Open()
		return Done()
	})
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(ins("transcode_media", "m"))
	r.awaitSettled(1)
	r.fk.BlockUntil(1)
	if f := r.ledger.Snapshot(); f.Available != 1 || f.Retryable != 0 {
		t.Fatalf("an inner timeout is E4: %+v", f)
	}
	r.fk.Advance(time.Second)
	r.await(done)
	r.finish()
}

// The deadline of a handler ends at the stop when the stop comes first.
func TestDeadlineIsTheStopWhenTheStopComesFirst(t *testing.T) {
	r := newDRig(t, 1, nil)
	var at time.Time
	r.register("analyze_asset", func(dl wait.Deadline, _ Delivery) Outcome {
		at = dl.At()
		return Done()
	})
	r.ledger.Insert(r.ledger.Mark(), []states.Insert{ins("analyze_asset", "a")})
	tk := r.ledger.Take()
	if !tk.Found {
		t.Fatal("nothing to take")
	}
	stop := wait.Shutdown.Start(r.fk) // 10 s, before the 10 minute budget
	r.d.run(stop, tk.Delivery)
	if !at.Equal(stop.At()) {
		t.Fatalf("deadline %v, want the stop %v", at, stop.At())
	}
	if f := r.ledger.Snapshot(); f.Completed != 1 {
		t.Fatalf("%+v", f)
	}
}

func TestDeadlineOfAHandlerIsItsBudgetNeverPastTheStop(t *testing.T) {
	r := newDRig(t, 1, nil)
	got := wait.NewGate()
	var at atomic.Int64
	r.register("analyze_asset", func(dl wait.Deadline, _ Delivery) Outcome {
		at.Store(dl.At().Unix())
		got.Open()
		return Done()
	})
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(ins("analyze_asset", "a"))
	r.await(got)
	if want := epoch.Add(10 * time.Minute).Unix(); at.Load() != want {
		t.Fatalf("deadline %d, want the analyze budget %d", at.Load(), want)
	}
	r.finish()
}

func TestKindWithoutAHandlerIsCancelled(t *testing.T) {
	r := newDRig(t, 1, nil)
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(ins("backup_catalog", "b"))
	r.awaitSettled(1)
	f := r.ledger.Snapshot()
	if f.Cancelled != 1 || f.Queues[0].Samples[0].State != states.JobCancelled {
		t.Fatalf("%+v", f)
	}
	r.finish()
}

// The signal handed to the dispatcher is raised after the ledger holds the
// outcome: a spy whose Notify reads the ledger never sees the delivery as
// running (DESIGN 7.3 (b), amendment 003).
func TestSettledSignalFollowsTheLedger(t *testing.T) {
	var spy *orderSpy
	r := newDRig(t, 1, func(l *Ledger) Waker { spy = &orderSpy{l: l}; return spy })
	r.register("analyze_asset", func(wait.Deadline, Delivery) Outcome { return Done() })
	r.register("enrich_asset", func(wait.Deadline, Delivery) Outcome { return Retry(errors.New("no")) })
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(ins("analyze_asset", "a"))
	r.awaitSettled(1)
	r.deliver(ins("enrich_asset", "b"))
	r.awaitSettled(1)
	r.finish()
	if spy.calls.Load() != 2 {
		t.Fatalf("notified %d times, want once per delivery", spy.calls.Load())
	}
	if spy.running.Load() != 0 {
		t.Fatal("the spy saw the delivery whose outcome caused the call as running")
	}
	if spy.completed.Load() != 1 || spy.retryable.Load() != 1 {
		t.Fatalf("the spy saw the outcome: completed=%d retryable=%d", spy.completed.Load(), spy.retryable.Load())
	}
}

type orderSpy struct {
	l                    *Ledger
	calls, running       atomic.Int64
	completed, retryable atomic.Int64
}

func (s *orderSpy) Notify() {
	f := s.l.Snapshot()
	s.calls.Add(1)
	s.running.Add(f.Running)
	if f.Completed == 1 {
		s.completed.Store(1)
	}
	if f.Retryable == 1 || f.Available == 1 {
		s.retryable.Store(1)
	}
}

func TestRegisterRefusals(t *testing.T) {
	d := NewDispatcher(DispatcherConfig{Clock: clock.NewFake(epoch), Ledger: NewLedger(clock.NewFake(epoch)), Workers: 0})
	h := func(wait.Deadline, Delivery) Outcome { return Done() }
	if d.Register(Registration{Kind: "nope", Handler: h}) == nil {
		t.Error("unknown kind")
	}
	if d.Register(Registration{Kind: "analyze_asset"}) == nil {
		t.Error("no handler")
	}
	if err := d.Register(Registration{Kind: "analyze_asset", Handler: h}); err != nil {
		t.Fatal(err)
	}
	if d.Register(Registration{Kind: "analyze_asset", Handler: h}) == nil {
		t.Error("twice")
	}
	for _, bad := range []Registration{
		{Kind: "rebuild_projection_batch", Handler: h},
		{Kind: "rebuild_projection_batch", Group: "nope", Handler: h},
		{Kind: "analyze_asset", Group: "ocr", Handler: h},
	} {
		if d.Register(bad) == nil {
			t.Errorf("route (%q, %q) accepted", bad.Kind, bad.Group)
		}
	}
	rb := Registration{Kind: "rebuild_projection_batch", Group: "ocr", Handler: h}
	if err := d.Register(rb); err != nil {
		t.Fatal(err)
	}
	if d.Register(rb) == nil {
		t.Error("route twice")
	}
	if d.workers != 1 {
		t.Errorf("workers = %d, at least one", d.workers)
	}
}

func TestOutcomes(t *testing.T) {
	if Done().result != states.ResultOK || Stale().result != states.ResultStale || Retry(nil).result != states.ResultError ||
		Cancel(nil).result != states.ResultCancel || Snooze(time.Second).result != states.ResultSnooze || Snooze(time.Second).delay != time.Second {
		t.Fatal("outcomes")
	}
}

// Two groups of rebuild_projection_batch registered side by side: each
// delivery reaches its own handler (DESIGN 7.4 "Routing").
func TestGroupsRouteToTheirOwnHandler(t *testing.T) {
	r := newDRig(t, 1, nil)
	got := map[string]*atomic.Value{"ocr": {}, "event": {}}
	for _, g := range []string{"ocr", "event"} {
		err := r.d.Register(Registration{Kind: "rebuild_projection_batch", Group: g, Budget: wait.DeliveryProjection,
			Handler: func(_ wait.Deadline, d Delivery) Outcome {
				got[g].Store(d.Key)
				return Done()
			}})
		if err != nil {
			t.Fatal(err)
		}
	}
	r.d.Start(r.group)
	r.fk.BlockUntil(1)
	r.deliver(
		states.Insert{Kind: "rebuild_projection_batch", Key: "k-ocr", Group: "ocr", Priority: states.Background},
		states.Insert{Kind: "rebuild_projection_batch", Key: "k-event", Group: "event", Priority: states.Background},
		states.Insert{Kind: "rebuild_projection_batch", Key: "k-loc", Group: "location", Priority: states.Background})
	r.awaitSettled(3)
	if got["ocr"].Load() != "k-ocr" || got["event"].Load() != "k-event" {
		t.Fatalf("routes: ocr=%v event=%v", got["ocr"].Load(), got["event"].Load())
	}
	if f := r.ledger.Snapshot(); f.Cancelled != 1 {
		t.Fatalf("unregistered group is cancelled: %+v", f)
	}
	r.finish()
}

// A handler's More is floored from the clock at the record, not from its own
// deadline: the delivery runs through run with its deadline 1 ms away, the
// clock moves while the handler runs, and the delivery is available exactly
// wait.Continuation (More(1s): its own delay) after the record, never before
// (DESIGN 7.4, amendment 445). No worker runs, so nothing else takes it.
func TestMoreOutcomeIsFlooredAtTheRecord(t *testing.T) {
	cases := []struct {
		name  string
		out   Outcome
		after time.Duration // available this long after the record, not before
	}{
		{"More(0)", More(0), 25 * time.Millisecond},
		{"More(10ms)", More(10 * time.Millisecond), 25 * time.Millisecond},
		{"More(1s)", More(time.Second), time.Second},
		{"Snooze(0)", Snooze(0), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newDRig(t, 1, nil)
			r.register("scan_repository_batch", func(dl wait.Deadline, _ Delivery) Outcome {
				r.fk.Advance(10 * time.Millisecond) // past the 1 ms deadline
				if !dl.Expired() {
					t.Error("the handler's deadline is 1 ms away and has passed")
				}
				return c.out
			})
			r.ledger.Insert(r.ledger.Mark(), []states.Insert{ins("scan_repository_batch", "repo")})
			tk := r.ledger.Take()
			if !tk.Found {
				t.Fatal("nothing to take")
			}
			stop := wait.Quiesce.Start(r.fk).Until(r.fk.Now().Add(time.Millisecond))
			r.d.run(stop, tk.Delivery)
			record := r.fk.Now()
			if c.after > 0 {
				r.fk.Advance(c.after - time.Nanosecond)
				if x := r.ledger.Take(); x.Found {
					t.Fatalf("available %v before the floor, at %v after the record: %+v", time.Nanosecond, c.after-time.Nanosecond, x)
				}
				r.fk.Advance(time.Nanosecond)
			}
			if x := r.ledger.Take(); !x.Found {
				t.Fatalf("not available at record+%v (%v)", c.after, record)
			}
		})
	}
}
