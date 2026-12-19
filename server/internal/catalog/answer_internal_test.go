package catalog

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/states"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// The caller of a started submission whose writer's run loop ended without
// answering gets an error naming the writer's exit, never success and never
// ErrStopped (6.1, amendment 419).
func TestStartedSubmissionUnansweredAtWriterExit(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	k := newCore(clk, nil, nil)
	if err := k.fire(states.Start); err != nil {
		t.Fatal(err)
	}
	dl := wait.WriteBackground.Start(clk)
	var got error
	done := wait.NewGate()
	g := run.NewGroup(clk)
	g.Go("caller", func(wait.Deadline) {
		_, got = Transact(k.fg, dl, db.Write[int](func(db.Tx) (int, error) { return 1, nil }))
		done.Open()
	})
	clk.BlockUntil(1) // queued, and its caller waits on dl
	if p := k.take(); p.s == nil {
		t.Fatal("the submission was not queued")
	}
	k.answer.Cancel() // the run loop's deferred exit, with the submission unanswered
	clk.Advance(dl.At().Sub(clk.Now()))
	if err := done.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(got, errUnanswered) || errors.Is(got, ErrStopped) {
		t.Fatalf("Transact = %v, want the unanswered error", got)
	}
}

// The run loop cancels the answer deadline as its last act, deferred, on every
// way out including a panic outside the body that the writer's group recovers:
// a caller past its own deadline then gets the unanswered error at once, not
// the wait of an answer deadline nobody will ever cancel (6.1).
func TestRunLoopCancelsAnswerDeadlineOnPanicOutsideTheBody(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	k := panickingCore(t, clk)
	if err := k.start(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	callerClk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	dl := wait.WriteBackground.Start(callerClk)
	var got error
	done := wait.NewGate()
	g := run.NewGroup(clk)
	g.Go("caller", func(wait.Deadline) {
		_, got = Transact(k.fg, dl, db.Write[int](func(db.Tx) (int, error) { return 1, nil }))
		done.Open()
	})
	callerClk.BlockUntil(1) // queued, and its caller waits on dl
	// The loop takes the submission and panics; its group recovers and ends.
	if _, err := k.group.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	callerClk.Advance(dl.At().Sub(callerClk.Now()))
	if err := done.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(got, errUnanswered) {
		t.Fatalf("Transact = %v, want the unanswered error", got)
	}
}

// panickingCore is a writer whose run loop panics outside the body's recover
// on the first submission it takes: it has no txClock, so runTx panics at
// k.tc.begin. Its write pool is real and never connected, so a test can see
// whether the loop's exit closed it.
func panickingCore(t *testing.T, clk clock.Clock) *core {
	t.Helper()
	pool := openPool(writerDSN(filepath.Join(t.TempDir(), "c.sqlite3")), nil, 1)
	return newCore(clk, pool, nil)
}

// caller is a Transact call on its own goroutine with a deadline on a clock
// of its own, which only the test advances.
type caller struct {
	clk  *clock.Fake
	dl   wait.Deadline
	done *wait.Gate
	err  error
	ran  bool
}

func call(g *run.Group, k *core, name string) *caller {
	c := &caller{clk: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), done: wait.NewGate()}
	c.dl = wait.WriteBackground.Start(c.clk)
	g.Go(name, func(wait.Deadline) {
		_, c.err = Transact(k.fg, c.dl, db.Write[int](func(db.Tx) (int, error) {
			c.ran = true
			return 1, nil
		}))
		c.done.Open()
	})
	c.clk.BlockUntil(1) // queued: its caller waits on its own deadline
	return c
}

// A run loop that a panic outside the body ends, recovered by the writer's
// group, takes run-loop-exit in its deferred last acts (running -> stopped):
// the submission still queued is answered ErrStopped at once (it never ran,
// and its caller's clock is never advanced), the started one's caller gets
// the unanswered error, a later submission is refused ErrStopped without a
// wait, the write connection is closed, and Close returns the panic (6.1,
// commit-coordinator running x run-loop-exit; amendment 540).
func TestPanickedRunLoopStopsTheWriterAndCloseReturnsThePanic(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	k := panickingCore(t, clk)
	// running, with both submissions queued before the loop takes one.
	if err := k.fire(states.Start); err != nil {
		t.Fatal(err)
	}
	g := run.NewGroup(clk)
	started := call(g, k, "started")
	queued := call(g, k, "queued")
	k.group.Go(writerGoroutine, k.loop)
	if _, err := k.group.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	if got := state(k); got != states.Stopped {
		t.Fatalf("state %s after the run loop panicked, want stopped", got)
	}
	if err := queued.done.Wait(wait.Shutdown.Start(queued.clk)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(queued.err, ErrStopped) || queued.ran {
		t.Fatalf("queued submission: err %v, ran %v; want ErrStopped, not run", queued.err, queued.ran)
	}
	started.clk.Advance(started.dl.At().Sub(started.clk.Now()))
	if err := started.done.Wait(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(started.err, errUnanswered) {
		t.Fatalf("started submission: %v, want the unanswered error", started.err)
	}
	if !k.ready.IsOpen() {
		t.Fatal("the loop's exit did not open ready")
	}
	if err := k.pool.Ping(); err == nil {
		t.Fatal("the write connection of a writer whose loop panicked is open")
	}
	if _, err := Transact(k.fg, wait.WriteBackground.Start(clk), db.Write[int](func(db.Tx) (int, error) { return 1, nil })); !errors.Is(err, ErrStopped) {
		t.Fatalf("submission after the panic: %v, want ErrStopped", err)
	}
	err := k.stop(wait.Shutdown.Start(clk))
	if err == nil || !strings.Contains(err.Error(), writerGoroutine+" panicked") {
		t.Fatalf("Close after the panic = %v, want the panic", err)
	}
	if got := state(k); got != states.Stopped {
		t.Fatalf("state %s after Close, want stopped", got)
	}
}

// A run loop that ends before start is taken leaves the writer stopped from
// created through the same deferred acts, and start is then refused, so Open
// fails (commit-coordinator created x run-loop-exit, stopped x start;
// amendment 540).
func TestRunLoopExitInCreatedStopsTheWriterAndRefusesStart(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	k := panickingCore(t, clk)
	k.exit()
	if got := state(k); got != states.Stopped {
		t.Fatalf("state %s, want stopped", got)
	}
	if err := k.pool.Ping(); err == nil {
		t.Fatal("the write connection is open")
	}
	if !k.ready.IsOpen() {
		t.Fatal("ready is not open")
	}
	if err := k.answer.Deadline().Err(); err == nil {
		t.Fatal("the answer deadline was not cancelled")
	}
	if err := k.fire(states.Start); err == nil {
		t.Fatal("start was taken by a stopped writer")
	}
	if _, err := Transact(k.fg, wait.WriteBackground.Start(clk), db.Write[int](func(db.Tx) (int, error) { return 1, nil })); !errors.Is(err, ErrStopped) {
		t.Fatalf("submission: %v, want ErrStopped", err)
	}
}

// bodyRuns counts the runs of countedBody.
var bodyRuns int

// countedBody is a transaction body that counts its runs. It is generic so that
// the test names no transaction type: Transact instantiates it.
func countedBody[Tx any](Tx) (int, error) {
	bodyRuns++
	return 1, nil
}

// A submission whose deadline has already passed is answered that deadline's
// error before submit, in every state: it is never queued, so the writer is
// not woken and its lanes stay empty, it takes no event and its body never
// runs (6.1; amendment 540). The writer has no run loop, so nothing can take
// or withdraw a submission behind the test's back: in running, a submission
// that were made would be queued and wake the writer.
func TestExpiredDeadlineIsAnsweredBeforeSubmitInEveryState(t *testing.T) {
	for _, tc := range []struct {
		want   states.State
		events []states.Event
	}{
		{states.Created, nil},
		{states.Running, []states.Event{states.Start}},
		{states.Stopping, []states.Event{states.Start, states.Stop}},
		{states.Stopped, []states.Event{states.Start, states.Stop, states.RunLoopExit}},
	} {
		t.Run(string(tc.want), func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
			k := newCore(clk, nil, nil)
			for _, e := range tc.events {
				if err := k.fire(e); err != nil {
					t.Fatal(err)
				}
			}
			woken := k.wake.Waiter()
			bodyRuns = 0
			_, err := Transact[int](k.fg, wait.TryOnly.Start(clk), countedBody)
			if !errors.Is(err, wait.ErrTimeout) {
				t.Fatalf("Transact = %v, want the deadline's error", err)
			}
			if werr := woken.Wait(wait.TryOnly.Start(clk)); werr == nil {
				t.Fatal("the submission was made: the writer was woken")
			}
			queued := cell.Do(k.q, func(q *queues) int { return len(q.lanes[0]) + len(q.lanes[1]) })
			if queued != 0 || bodyRuns != 0 {
				t.Fatalf("%d queued, body ran %d times; want none", queued, bodyRuns)
			}
			if got := state(k); got != tc.want {
				t.Fatalf("state %s, want %s", got, tc.want)
			}
		})
	}
}
