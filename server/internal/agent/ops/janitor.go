package ops

import (
	"errors"
	"time"

	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// JanitorInterval is the period of agent-janitor, the old interval of both
// agent janitors (DESIGN 6.4 "Agent conversations", 8.2 step 8; legacy:
// server/app/app.go:593-595).
const JanitorInterval = 10 * time.Minute

// RunJanitor is the loop agent-janitor: every JanitorInterval, the first one
// interval after the start as the old tickers, the refs' sweep on the
// background writer (a failure is logged and the loop goes on), then the
// conversations' sweep, then the ref counters' sweep (amendment 553). It
// returns when stop ends.
func (s *Service) RunJanitor(stop wait.Deadline) {
	var never wait.Signal
	w := never.Waiter()
	next := s.cfg.Clock.Now().Add(JanitorInterval)
	for {
		if err := w.Wait(stop.Until(next)); !errors.Is(err, wait.ErrTimeout) {
			return
		}
		if stop.Err() != nil {
			return
		}
		s.Sweep(stop)
		next = s.cfg.Clock.Now().Add(JanitorInterval)
	}
}

// Sweep is one pass of agent-janitor: each sweep on its own.
func (s *Service) Sweep(stop wait.Deadline) {
	now := s.cfg.Clock.Now()
	if n, err := background(s, stop, agentstore.Refs{}.Sweep(owner.System(), now)); err != nil {
		s.cfg.Log.Warn("agent ref sweep failed", "error", err)
	} else if n > 0 {
		s.cfg.Log.Debug("agent refs swept", "count", n)
	}
	s.conversations.Sweep(now)
	s.counters.Sweep(now)
}
