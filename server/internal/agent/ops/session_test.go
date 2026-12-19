package ops

import (
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// newTestSession is a session of a service with no catalog: every write fails, so
// a finish resolves to the status it was asked for, which is what the end
// handshake decides (the finish's own resolution is the store's, tested
// there).
func newTestSession(t *testing.T) (*Service, *Session) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	s := New(Config{Clock: clk, Log: slog.New(slog.DiscardHandler)})
	s.runs.Register(1, "t1", id.Nth(9), nil)
	return s, s.newSession(1, "t1", id.Nth(9))
}

func dl(s *Service) wait.Deadline { return wait.Cleanup.Start(s.cfg.Clock) }

// TestEndTaken: the stream took the iterator's end, so the run finishes with
// the item's status, End answers it, and the run leaves the registry.
func TestEndTaken(t *testing.T) {
	s, ss := newTestSession(t)
	// The stream's half of End before the pump's end (End's first two steps).
	ss.took.Store(true)
	ss.ended.Open()
	draining := false
	ss.end(dl(s), Item{Kind: ItemClose, Status: agent.RunAwaitingConfirmation}, agent.FinishStream, func(Item) {}, &draining)
	if got := ss.End(Item{Kind: ItemClose, Status: agent.RunAwaitingConfirmation}); got != agent.RunAwaitingConfirmation {
		t.Fatalf("End answered %q", got)
	}
	if s.runs.Live(1, "t1", ss.run) {
		t.Fatal("a finished run is still registered")
	}
}

// TestEndAfterDisconnect: the stream left before it took the end (the old
// drain), so the run finishes cancelled, whatever the item said.
func TestEndAfterDisconnect(t *testing.T) {
	s, ss := newTestSession(t)
	ss.Disconnect()
	draining := false
	ss.end(dl(s), Item{Kind: ItemClose, Status: agent.RunCompleted}, agent.FinishStream, func(Item) {}, &draining)
	if ss.resolved != agent.RunCancelled || !ss.finished.IsOpen() {
		t.Fatalf("resolved %q, finished %v", ss.resolved, ss.finished.IsOpen())
	}
	if ss.queue.TryPut(Item{}) {
		t.Fatal("the disconnect left the queue open")
	}
}

// TestEndDraining: a pump whose put failed finishes the run cancelled without
// waiting for the stream.
func TestEndDraining(t *testing.T) {
	s, ss := newTestSession(t)
	draining := true
	ss.end(dl(s), Item{Kind: ItemFailed, Status: agent.RunFailed}, agent.FinishStream, func(Item) {}, &draining)
	if ss.resolved != agent.RunCancelled || ss.ended.IsOpen() {
		t.Fatalf("resolved %q, ended %v", ss.resolved, ss.ended.IsOpen())
	}
}

// TestEndUnanswered: a stream that neither takes the end nor leaves before
// the pump's stop leaves the run cancelled.
func TestEndUnanswered(t *testing.T) {
	s, ss := newTestSession(t)
	stop, cancel := dl(s).WithCancel()
	cancel()
	draining := false
	ss.end(stop, Item{Kind: ItemClose, Status: agent.RunCompleted}, agent.FinishStream, func(Item) {}, &draining)
	if ss.resolved != agent.RunCancelled {
		t.Fatalf("resolved %q", ss.resolved)
	}
}

// TestJanitorStops: the loop returns when its stop ends, before any pass.
func TestJanitorStops(t *testing.T) {
	s, _ := newTestSession(t)
	stop, cancel := dl(s).WithCancel()
	cancel()
	s.RunJanitor(stop)
	if !errors.Is(stop.Err(), wait.ErrCancelled) {
		t.Fatalf("stop: %v", stop.Err())
	}
}

// TestDisconnectOrder: a disconnect cancels the run in memory, then requests
// cancel_requested, then closes the queue (DESIGN 9.5, amendment 333).
func TestDisconnectOrder(t *testing.T) {
	s := New(Config{Clock: clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)), Log: slog.New(slog.DiscardHandler)})
	cancelled := false
	s.runs.Register(1, "t1", id.Nth(9), func(...adk.AgentCancelOption) (*adk.CancelHandle, bool) {
		cancelled = true
		return nil, true
	})
	ss := s.newSession(1, "t1", id.Nth(9))
	var steps []string
	ss.disconnect(func(wait.Deadline, owner.UserID, string, id.ID, bool) (string, error) {
		if !cancelled {
			steps = append(steps, "request before the in-memory cancel")
		}
		if !ss.queue.TryPut(Item{}) {
			steps = append(steps, "request after the queue closed")
		}
		steps = append(steps, "request")
		return "", nil
	})
	if len(steps) != 1 || steps[0] != "request" {
		t.Fatalf("steps: %v", steps)
	}
	if ss.queue.TryPut(Item{}) || !ss.ended.IsOpen() {
		t.Fatal("the disconnect left the queue open or the end closed")
	}
}
