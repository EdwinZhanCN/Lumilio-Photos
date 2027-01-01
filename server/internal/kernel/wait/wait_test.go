package wait

import (
	"context"
	"errors"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// async runs f on a goroutine; the result is read with <-ch.
func async[R any](f func() R) <-chan R {
	ch := make(chan R, 1)
	go func() { ch <- f() }()
	return ch
}

func TestBudgetsAreTheDesignTable(t *testing.T) {
	want := map[string]time.Duration{
		"TryOnly": 0, "ProcessLock": 5 * time.Second, "Lease": 30 * time.Second,
		"BarrierDrain": 30 * time.Second, "WriteForeground": 5 * time.Second,
		"WriteBackground": 60 * time.Second, "ReadSnapshot": 5 * time.Second,
		"Cleanup": 30 * time.Second, "Shutdown": 10 * time.Second, "Quiesce": 15 * time.Minute,
		"AgentRun": 2 * time.Hour, "DeriverIdle": 30 * time.Second, "DeriverRetry": 5 * time.Second,
		"BusySnooze": 5 * time.Second, "Continuation": 25 * time.Millisecond,
		"DeliveryIngest": 30 * time.Minute, "DeliveryAnalyze": 10 * time.Minute,
		"DeliveryDerivatives": 30 * time.Minute, "DeliveryTranscode": 2 * time.Hour,
		"DeliveryEnrich": 2 * time.Hour, "DeliveryScan": 15 * time.Minute,
		"DeliveryProjection": 30 * time.Minute, "DeliveryBackup": 30 * time.Minute,
		"StreamIdle": 30 * time.Second, "SideEvent": 30 * time.Second,
		"ProviderValidation": 15 * time.Second,
		"CloudProvider":      30 * time.Second, "ImportDrain": 30 * time.Minute,
		"SearchRequest": 30 * time.Second, "ClassifierPrototypes": 5 * time.Minute,
		"VectorTraining": 10 * time.Minute, "HostPoll": 25 * time.Second,
		"SpeciesRequest": 8 * time.Second, "SpeciesLookup": 32 * time.Second,
	}
	all := []Budget{TryOnly, ProcessLock, Lease, BarrierDrain, WriteForeground, WriteBackground, ReadSnapshot,
		Cleanup, Shutdown, Quiesce, AgentRun, DeriverIdle, DeriverRetry, BusySnooze, Continuation,
		DeliveryIngest, DeliveryAnalyze, DeliveryDerivatives, DeliveryTranscode, DeliveryEnrich, DeliveryScan,
		DeliveryProjection, DeliveryBackup, StreamIdle, SideEvent, ProviderValidation,
		SpeciesRequest, SpeciesLookup, CloudProvider, ImportDrain, SearchRequest,
		ClassifierPrototypes, VectorTraining, HostPoll}
	if len(all) != len(want) {
		t.Fatalf("%d budgets, table has %d", len(all), len(want))
	}
	c := clock.NewFake(epoch)
	for _, b := range all {
		d, ok := want[b.Name()]
		if !ok {
			t.Errorf("unexpected budget %q", b.Name())
			continue
		}
		if got := b.Start(c).At().Sub(epoch); got != d {
			t.Errorf("%s = %v, want %v", b.Name(), got, d)
		}
	}
}

func TestWithinNeverLaterProperty(t *testing.T) {
	c := clock.NewFake(epoch)
	budgets := []Budget{TryOnly, Continuation, Lease, Quiesce, AgentRun}
	f := func(i, j uint8, off int32) bool {
		d := budgets[int(i)%len(budgets)].Start(c)
		w := d.Within(budgets[int(j)%len(budgets)])
		u := d.Until(epoch.Add(time.Duration(off) * time.Millisecond))
		return !w.At().After(d.At()) && !u.At().After(d.At()) &&
			(w.At().Equal(d.At()) || w.At().Equal(epoch.Add(budgets[int(j)%len(budgets)].d)))
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func TestZeroDeadlineHasPassed(t *testing.T) {
	var d Deadline
	if !d.Expired() || !errors.Is(d.Err(), ErrTimeout) {
		t.Fatal("zero deadline must be expired")
	}
	if err := NewGate().Wait(d); !errors.Is(err, ErrTimeout) {
		t.Fatalf("Wait = %v", err)
	}
}

func TestTryOnlyAnswersAtOnceWithoutArmingATimer(t *testing.T) {
	c := clock.NewFake(epoch)
	g := NewGate()
	if err := g.Wait(TryOnly.Start(c)); !errors.Is(err, ErrTimeout) {
		t.Fatalf("closed gate: %v", err)
	}
	g.Open()
	if err := g.Wait(TryOnly.Start(c)); err != nil {
		t.Fatalf("open gate: %v", err)
	}
	if c.Armed() != 0 {
		t.Fatal("timer armed")
	}
}

func TestSignalWakeSemantics(t *testing.T) {
	c := clock.NewFake(epoch)
	var s Signal
	w := s.Waiter()
	s.Notify()
	s.Notify() // coalesces
	if err := w.Wait(TryOnly.Start(c)); err != nil {
		t.Fatalf("notified before Wait: %v", err)
	}
	if err := w.Wait(TryOnly.Start(c)); !errors.Is(err, ErrTimeout) {
		t.Fatalf("two Notify calls must coalesce into one return, got %v", err)
	}
	late := s.Waiter() // made after the Notify calls
	if err := late.Wait(TryOnly.Start(c)); !errors.Is(err, ErrTimeout) {
		t.Fatalf("a Notify before the Waiter existed woke it: %v", err)
	}
}

func TestOneNotifyWakesEveryBlockedWaiterAndTheNextWaitOfTheOthers(t *testing.T) {
	c := clock.NewFake(epoch)
	var s Signal
	a, b, idle := s.Waiter(), s.Waiter(), s.Waiter()
	ra := async(func() error { return a.Wait(Lease.Start(c)) })
	rb := async(func() error { return b.Wait(Lease.Start(c)) })
	c.BlockUntil(2)
	s.Notify()
	if err := <-ra; err != nil {
		t.Fatal(err)
	}
	if err := <-rb; err != nil {
		t.Fatal(err)
	}
	if err := idle.Wait(TryOnly.Start(c)); err != nil {
		t.Fatalf("a waiter that was not waiting missed the wake: %v", err)
	}
	if c.Armed() != 0 {
		t.Fatalf("armed = %d after every wait returned", c.Armed())
	}
}

func TestSignalWaitEndsAtDeadline(t *testing.T) {
	c := clock.NewFake(epoch)
	var s Signal
	w := s.Waiter()
	r := async(func() error { return w.Wait(DeriverIdle.Start(c)) })
	c.BlockUntil(1)
	c.Advance(DeriverIdle.d - time.Nanosecond)
	c.Advance(time.Nanosecond)
	if err := <-r; !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v", err)
	}
}

func TestConcurrentWaitOnOneWaiterPanics(t *testing.T) {
	c := clock.NewFake(epoch)
	var s Signal
	w := s.Waiter()
	r := async(func() error { return w.Wait(Lease.Start(c)) })
	c.BlockUntil(1)
	func() {
		defer func() {
			if recover() == nil {
				t.Error("second concurrent Wait did not panic")
			}
		}()
		_ = w.Wait(Lease.Start(c))
	}()
	s.Notify()
	if err := <-r; err != nil {
		t.Fatal(err)
	}
	// the Waiter is usable again afterwards
	if err := w.Wait(TryOnly.Start(c)); !errors.Is(err, ErrTimeout) {
		t.Fatal(err)
	}
}

// Property: against a model (a count of Notify calls and the count each waiter
// last returned on) a random sequence of Notify and non-blocking Waits returns
// exactly when the model says.
func TestSignalMatchesCounterModel(t *testing.T) {
	c := clock.NewFake(epoch)
	f := func(seed int64) bool {
		x := uint64(seed)
		next := func(n int) int { x = x*6364136223846793005 + 1442695040888963407; return int(x >> 33 % uint64(n)) }
		var s Signal
		ws := []*Waiter{s.Waiter(), s.Waiter(), s.Waiter()}
		n, seen := 0, []int{0, 0, 0}
		for i := 0; i < 60; i++ {
			if next(2) == 0 {
				s.Notify()
				n++
				continue
			}
			k := next(len(ws))
			err := ws[k].Wait(TryOnly.Start(c))
			if (err == nil) != (n != seen[k]) {
				return false
			}
			if err == nil {
				seen[k] = n
			}
		}
		return true
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func TestGate(t *testing.T) {
	c := clock.NewFake(epoch)
	g := NewGate()
	r1 := async(func() error { return g.Wait(Lease.Start(c)) })
	r2 := async(func() error { return g.Wait(Lease.Start(c)) })
	c.BlockUntil(2)
	g.Open()
	g.Open()
	if <-r1 != nil || <-r2 != nil || !g.IsOpen() {
		t.Fatal("open gate must release every waiter")
	}
	if g.Wait(TryOnly.Start(c)) != nil {
		t.Fatal("open stays open")
	}
}

func TestQueueFIFOAndBound(t *testing.T) {
	c := clock.NewFake(epoch)
	q := NewQueue[int](2)
	if !q.TryPut(1) || !q.TryPut(2) || q.TryPut(3) || q.Len() != 2 {
		t.Fatal("capacity")
	}
	if err := q.Put(TryOnly.Start(c), 3); !errors.Is(err, ErrTimeout) {
		t.Fatalf("Put on a full queue: %v", err)
	}
	for want := 1; want <= 2; want++ {
		if v, err := q.Take(TryOnly.Start(c)); err != nil || v != want {
			t.Fatalf("Take = %d, %v; want %d", v, err, want)
		}
	}
	if _, err := q.Take(TryOnly.Start(c)); !errors.Is(err, ErrTimeout) {
		t.Fatalf("Take on empty: %v", err)
	}
}

func TestQueueFIFOProperty(t *testing.T) {
	c := clock.NewFake(epoch)
	f := func(xs []int) bool {
		q := NewQueue[int](len(xs) + 1)
		for _, x := range xs {
			if !q.TryPut(x) {
				return false
			}
		}
		for _, x := range xs {
			if v, err := q.Take(TryOnly.Start(c)); err != nil || v != x {
				return false
			}
		}
		return true
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func TestQueueBlockedPutAndTake(t *testing.T) {
	c := clock.NewFake(epoch)
	q := NewQueue[string](1)
	take := async(func() string { v, _ := q.Take(Lease.Start(c)); return v })
	c.BlockUntil(1)
	if err := q.Put(Lease.Start(c), "a"); err != nil {
		t.Fatal(err)
	}
	if v := <-take; v != "a" {
		t.Fatalf("got %q", v)
	}
	q.TryPut("b")
	put := async(func() error { return q.Put(Lease.Start(c), "c") })
	c.BlockUntil(1)
	if v, _ := q.Take(TryOnly.Start(c)); v != "b" {
		t.Fatalf("got %q", v)
	}
	if err := <-put; err != nil {
		t.Fatal(err)
	}
	if v, _ := q.Take(TryOnly.Start(c)); v != "c" {
		t.Fatalf("got %q", v)
	}
}

func TestQueueTakeTimesOutOnFakeTime(t *testing.T) {
	c := clock.NewFake(epoch)
	q := NewQueue[int](1)
	r := async(func() error { _, err := q.Take(StreamIdle.Start(c)); return err })
	c.BlockUntil(1)
	c.Advance(StreamIdle.d)
	if err := <-r; !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v", err)
	}
}

func TestQueueClose(t *testing.T) {
	c := clock.NewFake(epoch)
	q := NewQueue[int](2)
	q.TryPut(1)
	blockedPut := NewQueue[int](1)
	blockedPut.TryPut(0)
	r := async(func() error { return blockedPut.Put(Lease.Start(c), 9) })
	c.BlockUntil(1)
	blockedPut.Close()
	if err := <-r; !errors.Is(err, ErrClosed) {
		t.Fatalf("blocked Put after Close: %v", err)
	}
	q.Close()
	q.Close()
	if q.TryPut(2) {
		t.Fatal("TryPut after Close")
	}
	if err := q.Put(Lease.Start(c), 2); !errors.Is(err, ErrClosed) {
		t.Fatalf("Put after Close with room: %v", err)
	}
	if v, err := q.Take(TryOnly.Start(c)); err != nil || v != 1 {
		t.Fatalf("Take must drain after Close: %d %v", v, err)
	}
	if _, err := q.Take(TryOnly.Start(c)); !errors.Is(err, ErrClosed) {
		t.Fatalf("Take of a drained closed queue: %v", err)
	}
	empty := NewQueue[int](1)
	rt := async(func() error { _, err := empty.Take(Lease.Start(c)); return err })
	c.BlockUntil(1)
	empty.Close()
	if err := <-rt; !errors.Is(err, ErrClosed) {
		t.Fatalf("blocked Take after Close: %v", err)
	}
}

func TestFromRequestCancelAndBudget(t *testing.T) {
	c := clock.NewFake(epoch)
	ctx, cancel := context.WithCancel(context.Background())
	d := FromRequest(ctx, Lease, c)
	g := NewGate()
	r := async(func() error { return g.Wait(d) })
	c.BlockUntil(1)
	cancel()
	if err := <-r; !errors.Is(err, ErrCancelled) {
		t.Fatalf("got %v", err)
	}
	if !errors.Is(d.Err(), ErrCancelled) || !errors.Is(g.Wait(d), ErrCancelled) {
		t.Fatal("a cancelled request must stay cancelled")
	}

	// Whatever the context carries, the budget bounds the wait.
	d2 := FromRequest(context.Background(), ProcessLock, c)
	r2 := async(func() error { return g.Wait(d2) })
	c.BlockUntil(1)
	c.Advance(ProcessLock.d)
	if err := <-r2; !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	// Within keeps the cancellation.
	if !errors.Is(d.Within(Cleanup).Err(), ErrCancelled) {
		t.Fatal("Within dropped the cancellation")
	}
}

func TestDeadlineContext(t *testing.T) {
	c := clock.NewFake(epoch)
	parent, cancelParent := context.WithCancel(context.Background())
	d := FromRequest(parent, Lease, c)
	ctx, release := d.Context()
	at, ok := ctx.Deadline()
	if !ok || !at.Equal(epoch.Add(Lease.d)) {
		t.Fatalf("Deadline() = %v %v", at, ok)
	}
	if ctx.Err() != nil || c.Armed() != 1 {
		t.Fatal("must be live with one timer armed")
	}
	c.Advance(Lease.d)
	if !errors.Is(context.Cause(ctx), ErrTimeout) {
		t.Fatalf("cause = %v", context.Cause(ctx))
	}
	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("Err() = %v, want DeadlineExceeded", ctx.Err())
	}
	if !errors.Is(FromRequest(ctx, Lease, c).Err(), ErrTimeout) {
		t.Fatal("an expired Context() passed back through FromRequest must answer ErrTimeout")
	}
	release()

	// Release stops the timer of a fresh deadline.
	fresh := FromRequest(context.Background(), Lease, c)
	base := c.Armed()
	ctx2, release2 := fresh.Context()
	if c.Armed() != base+1 {
		t.Fatalf("Context must arm one timer: %d -> %d", base, c.Armed())
	}
	release2()
	if c.Armed() != base {
		t.Fatal("release must stop the timer")
	}
	if !errors.Is(ctx2.Err(), context.Canceled) {
		t.Fatalf("a released context is Canceled, got %v", ctx2.Err())
	}

	// A cancelled parent cancels the context, not as a timeout.
	live := FromRequest(parent, Lease, c)
	ctx3, release3 := live.Context()
	defer release3()
	if ctx3.Err() != nil {
		t.Fatal("a live request's context must be live")
	}
	cancelParent()
	if !errors.Is(ctx3.Err(), context.Canceled) {
		t.Fatalf("a cancelled request's context must be Canceled, got %v", ctx3.Err())
	}
}

func TestStopCancelsItsDeadlines(t *testing.T) {
	c := clock.NewFake(epoch)
	s := NewStop(c)
	g := NewGate()
	r := async(func() error { return g.Wait(s.Deadline()) })
	c.BlockUntil(1)
	s.Cancel()
	if err := <-r; !errors.Is(err, ErrCancelled) {
		t.Fatalf("got %v", err)
	}
	if !errors.Is(g.Wait(s.Deadline().Within(Shutdown)), ErrCancelled) {
		t.Fatal("later deadlines of a cancelled Stop are cancelled")
	}
}

func TestWithCancelChildEndsAloneAndParentStays(t *testing.T) {
	c := clock.NewFake(epoch)
	s := NewStop(c)
	parent := s.Deadline()
	child, cancel := parent.WithCancel()
	if child.Err() != nil || !child.At().Equal(parent.At()) {
		t.Fatal("child must start live with the parent's instant")
	}
	cancel()
	if !errors.Is(child.Err(), ErrCancelled) {
		t.Fatalf("child: %v", child.Err())
	}
	if parent.Err() != nil {
		t.Fatalf("parent must stay live, got %v", parent.Err())
	}
}

func TestWithCancelEndsWithParentStop(t *testing.T) {
	c := clock.NewFake(epoch)
	s := NewStop(c)
	child, cancel := s.Deadline().WithCancel()
	defer cancel()
	s.Cancel()
	if !errors.Is(child.Err(), ErrCancelled) {
		t.Fatalf("got %v", child.Err())
	}
}

func TestWithCancelTimesOutAtParentInstant(t *testing.T) {
	c := clock.NewFake(epoch)
	child, cancel := Lease.Start(c).WithCancel()
	defer cancel()
	g := NewGate()
	r := async(func() error { return g.Wait(child) })
	c.BlockUntil(1)
	c.Advance(Lease.d)
	if err := <-r; !errors.Is(err, ErrTimeout) {
		t.Fatalf("got %v", err)
	}
	if !errors.Is(child.Err(), ErrTimeout) {
		t.Fatalf("got %v", child.Err())
	}
}

func TestWithCancelContextClosesAndDoubleCancelIsSafe(t *testing.T) {
	c := clock.NewFake(epoch)
	child, cancel := NewStop(c).Deadline().WithCancel()
	ctx, release := child.Context()
	defer release()
	cancel()
	if ctx.Err() == nil {
		t.Fatal("Context() did not close after cancel")
	}
	cancel()
	cancel()
}

func TestWithCancelConcurrentCancel(t *testing.T) {
	c := clock.NewFake(epoch)
	child, cancel := NewStop(c).Deadline().WithCancel()
	done := make(chan struct{})
	for i := 0; i < 4; i++ {
		go func() { cancel(); done <- struct{}{} }()
	}
	for i := 0; i < 4; i++ {
		<-done
	}
	if !errors.Is(child.Err(), ErrCancelled) {
		t.Fatal("not cancelled")
	}
}

func TestWithCancelEndsWaiterAndGateWaits(t *testing.T) {
	c := clock.NewFake(epoch)
	child, cancel := NewStop(c).Deadline().WithCancel()
	var sig Signal
	w := sig.Waiter()
	g := NewGate()
	r1 := async(func() error { return w.Wait(child) })
	r2 := async(func() error { return g.Wait(child) })
	c.BlockUntil(2)
	go cancel()
	if err := <-r1; !errors.Is(err, ErrCancelled) {
		t.Fatalf("waiter: %v", err)
	}
	if err := <-r2; !errors.Is(err, ErrCancelled) {
		t.Fatalf("gate: %v", err)
	}
}

func TestWithCancelOfZeroDeadlineIsNoOp(t *testing.T) {
	var z Deadline
	child, cancel := z.WithCancel()
	cancel()
	if !child.Expired() || !errors.Is(child.Err(), ErrTimeout) {
		t.Fatal("zero child must stay the zero deadline")
	}
}
