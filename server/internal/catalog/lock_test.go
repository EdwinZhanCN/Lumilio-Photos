package catalog_test

import (
	"errors"
	"path/filepath"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

func TestProcessLockIsExclusive(t *testing.T) {
	path := filepath.Join(privateDir(t), "state", "catalog.sqlite3")
	clk := clock.NewFake(epoch)
	warned := false
	first, err := catalog.AcquireProcessLock(wait.ProcessLock.Start(clk), path, func(string) { warned = true })
	if err != nil {
		t.Fatal(err)
	}
	if warned {
		t.Fatal("warned on a filesystem with locks")
	}
	// A lock held elsewhere fails, with the typed answer, once the deadline has ended.
	if _, err := catalog.AcquireProcessLock(pastDeadline(), path, nil); !errors.Is(err, catalog.ErrLockHeld) {
		t.Fatalf("second lock: %v", err)
	}
	if err := first.Release(); err != nil {
		t.Fatal(err)
	}
	if err := first.Release(); err != nil {
		t.Fatalf("second Release: %v", err)
	}
	again, err := catalog.AcquireProcessLock(pastDeadline(), path, nil)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	if err := again.Release(); err != nil {
		t.Fatal(err)
	}
}

// A lock that is released while another process waits for it is taken at the
// next poll, within the budget.
func TestProcessLockWaitsForRelease(t *testing.T) {
	path := filepath.Join(privateDir(t), "catalog.sqlite3")
	holderClk := clock.NewFake(epoch)
	held, err := catalog.AcquireProcessLock(wait.ProcessLock.Start(holderClk), path, nil)
	if err != nil {
		t.Fatal(err)
	}
	waiterClk := clock.NewFake(epoch)
	g := newGroup(waiterClk)
	var got *catalog.ProcessLock
	var gotErr error
	done := wait.NewGate()
	g.Go("waiter", func(wait.Deadline) {
		got, gotErr = catalog.AcquireProcessLock(wait.ProcessLock.Start(waiterClk), path, nil)
		done.Open()
	})
	waiterClk.BlockUntil(1) // the waiter found the lock held and is waiting for the next poll
	if err := held.Release(); err != nil {
		t.Fatal(err)
	}
	waiterClk.Advance(wait.Continuation.Start(waiterClk).At().Sub(waiterClk.Now()))
	if err := done.Wait(wait.Shutdown.Start(clock.NewFake(epoch))); err != nil {
		t.Fatal(err)
	}
	if gotErr != nil {
		t.Fatalf("waiter: %v", gotErr)
	}
	if err := got.Release(); err != nil {
		t.Fatal(err)
	}
}

func TestZeroProcessLockReleasesNothing(t *testing.T) {
	var l *catalog.ProcessLock
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
}
