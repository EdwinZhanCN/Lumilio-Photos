package catalog

import (
	"errors"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/states"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

// joinAtCleanup stops and joins the writer's group when the test ends, so a
// run loop that a failed test left held does not outlive it.
func joinAtCleanup(t *testing.T, k *core, clk clock.Clock) {
	t.Cleanup(func() {
		k.group.Stop()
		_, _ = k.group.Wait(wait.Shutdown.Start(clk))
	})
}

// loopPanic is a panic of the run loop outside any body, as panickingCore's:
// the core has no txClock, so beginning a transaction's clock panics.
func loopPanic(k *core) { k.tc.begin(k.clock.Now()) }

// A run loop that start launched and whose ready missed Open's deadline is
// running in created. Open's failure stops it and joins it before returning:
// the loop, not the stop, closes the write connection, once, after its finish
// ran on it, and a panic of the loop is in Open's error (6.1: the run loop
// closes the write connection as its last act, Close joins the writer;
// amendment 540). The loop is held before it opens ready until the stop
// wakes it, so ready misses the deadline every time.
func TestOpenWhoseWriterMissedReadyJoinsTheRunLoop(t *testing.T) {
	for _, panics := range []bool{false, true} {
		name := "clean"
		if panics {
			name = "panic"
		}
		t.Run(name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
			k := panickingCore(t, clk)
			joinAtCleanup(t, k, clk)
			// Made before the loop starts, so the stop's wake is not missed.
			woken := k.wake.Waiter()
			k.beforeReady = func(stop wait.Deadline) {
				if err := woken.Wait(stop); err != nil {
					return
				}
				if panics {
					loopPanic(k)
				}
			}
			err := k.launch(wait.TryOnly.Start(clk))
			if running := k.group.Running(); len(running) != 0 {
				t.Fatalf("Open returned with the writer's run loop running: %v", running)
			}
			if !errors.Is(err, wait.ErrTimeout) {
				t.Fatalf("Open = %v, want the deadline that ready missed", err)
			}
			if strings.Contains(err.Error(), "did not stop") {
				t.Fatalf("Open = %v, want the run loop joined", err)
			}
			if _, jerr := k.group.Wait(wait.TryOnly.Start(clk)); jerr != nil {
				t.Fatalf("join after Open: %v", jerr)
			}
			if got := state(k); got != states.Stopped {
				t.Fatalf("state %s, want stopped", got)
			}
			if !k.closed {
				t.Fatal("the run loop did not close the write connection")
			}
			if err := k.pool.Ping(); err == nil {
				t.Fatal("the write connection is open")
			}
			panicked := strings.Contains(err.Error(), writerGoroutine+" panicked")
			if panicked != panics {
				t.Fatalf("Open = %v; panic reported %v, want %v", err, panicked, panics)
			}
			if !panics && k.closeErr != nil {
				// finish ran on a connection already closed under it.
				t.Fatalf("the run loop's finish: %v", k.closeErr)
			}
		})
	}
}

// A run loop that a panic ends before start is taken opens ready in its
// deferred exit, having taken run-loop-exit (created -> stopped): start finds
// the writer stopped and is refused, and Open fails with that refusal joined
// to the panic its stop's join reports (commit-coordinator created x
// run-loop-exit, stopped x start; 6.1; amendment 540).
func TestOpenFailsWhenTheRunLoopEndedBeforeStart(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	k := panickingCore(t, clk)
	joinAtCleanup(t, k, clk)
	k.beforeReady = func(wait.Deadline) { loopPanic(k) }
	// The fake clock never moves, so only the loop's exit can end start's wait.
	err := k.launch(wait.WriteBackground.Start(clk))
	if err == nil {
		t.Fatal("Open succeeded with a run loop that had ended")
	}
	if errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("Open = %v, want start refused, not a missed deadline", err)
	}
	if _, serr := states.Step(states.Stopped, states.Start); serr == nil || !strings.Contains(err.Error(), serr.Error()) {
		t.Fatalf("Open = %v, want the refusal of start in stopped (%v)", err, serr)
	}
	if !strings.Contains(err.Error(), writerGoroutine+" panicked") {
		t.Fatalf("Open = %v, want the run loop's panic", err)
	}
	if running := k.group.Running(); len(running) != 0 {
		t.Fatalf("Open returned with the writer's run loop running: %v", running)
	}
	if err := k.pool.Ping(); err == nil {
		t.Fatal("the write connection is open")
	}
}
