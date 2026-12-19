package catalog

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog/states"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
)

// A writer that was never started refuses submissions as not running, and
// its stop closes its own connection and leaves it stopped at once
// (commit-coordinator, created x submit, created x stop; amendment 010).
func TestWriterStoppedBeforeItWasStarted(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	tc := &txClock{ids: &id.Sequence{}}
	pool := openPool(writerDSN(t.TempDir()+"/c.sqlite3"), writerHook(tc), 1)
	k := newCore(clk, pool, tc)

	_, err := Transact(k.fg, wait.WriteBackground.Start(clk), func(tx db.Tx) (int, error) { return 1, nil })
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("submit before start: %v", err)
	}
	if err := k.stop(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	if got := state(k); got != states.Stopped {
		t.Fatalf("state %s, want stopped", got)
	}
	if err := pool.Ping(); err == nil {
		t.Fatal("the connection pool of a stopped writer is open")
	}
	_, err = Transact(k.fg, wait.WriteBackground.Start(clk), func(tx db.Tx) (int, error) { return 1, nil })
	if !errors.Is(err, ErrStopped) {
		t.Fatalf("submit after stop: %v", err)
	}
}

func state(k *core) states.State {
	return cell.Do(k.q, func(q *queues) states.State { return q.state })
}

// A submission whose deadline has already passed is answered that deadline's
// error before submit, in every state: not ErrNotRunning in created, not
// ErrStopped in stopped, and the body never runs (6.1; legacy:
// server/internal/ingest/commit/coordinator.go:174-176; amendment 540).
func TestExpiredDeadlineIsAnsweredBeforeSubmit(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	tc := &txClock{ids: &id.Sequence{}}
	pool := openPool(writerDSN(t.TempDir()+"/c.sqlite3"), writerHook(tc), 1)
	k := newCore(clk, pool, tc)
	expired := wait.TryOnly.Start(clk)
	ran := false
	body := func(tx db.Tx) (int, error) { ran = true; return 1, nil }
	if _, err := Transact(k.fg, expired, body); !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("created: %v, want the deadline's error", err)
	}
	if _, err := Transact[int](nil, expired, body); !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("nil handle: %v, want the deadline's error", err)
	}
	if err := k.stop(wait.Shutdown.Start(clk)); err != nil {
		t.Fatal(err)
	}
	if _, err := Transact(k.fg, expired, body); !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("stopped: %v, want the deadline's error", err)
	}
	if ran {
		t.Fatal("a body ran")
	}
}
