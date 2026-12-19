package access

import (
	"strconv"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/repofs/states"
)

// Every body run inside the cell is one of these methods: the cell-leaf rule
// reads a literal and lets it call only methods of its own parameter.

func (s *state) gateFor(repo id.ID) *states.Gate {
	g := s.gates[repo]
	if g == nil {
		g = &states.Gate{}
		s.gates[repo] = g
	}
	return g
}

// admitRepo is admission as one cell body: location-check, then admit-handle,
// whose first check is the cutover (amendment 532). A refusal changes no gate.
func (s *state) admitRepo(loc id.ID, repo id.ID, cutover uint64) error {
	if n := s.locations[loc]; n > 0 {
		if err := (states.Gate{Maintenance: n}).LocationCheck(); err != nil {
			return err
		}
	}
	return s.admitHandle(repo, cutover)
}

// drainedUnder reports a Repository the barrier listed whose gate is
// barrier-drained.
func (s *state) drainedUnder(repo id.ID) bool {
	g, ok := s.gates[repo]
	return ok && g.Drained()
}

// admitHandle is the admit-handle cell: every refusal, the stale cutover
// first, is the cell's and leaves the gate as it was.
func (s *state) admitHandle(repo id.ID, cutover uint64) error {
	g := s.gateFor(repo)
	next, err := g.Admit(cutover)
	if err != nil {
		return err
	}
	*g = next
	return nil
}

func (s *state) releaseHandle(repo id.ID) {
	g := s.gateFor(repo)
	*g, _ = g.Release()
}

// sequence is the cutover sequence as it stands (the read of Stamper).
func (s *state) sequence() uint64 { return s.seq }

func (s *state) locationBarred(loc id.ID) bool { return s.locations[loc] > 0 }

func (s *state) enterBarrier(loc id.ID, repos []id.ID) {
	if !loc.IsZero() {
		s.locations[loc]++
	}
	for _, r := range repos {
		g := s.gateFor(r)
		*g = g.Enter()
	}
}

func (s *state) leaveBarrier(loc id.ID, repos []id.ID) {
	if !loc.IsZero() {
		s.locations[loc]--
		if s.locations[loc] <= 0 {
			delete(s.locations, loc)
		}
	}
	for _, r := range repos {
		g := s.gateFor(r)
		*g, _ = g.Leave()
	}
}

// commitBarrier raises the sequence once, listed Repositories or none, and
// records the new value as the committed sequence of each listed one.
func (s *state) commitBarrier(repos []id.ID) {
	s.seq++
	for _, r := range repos {
		g := s.gateFor(r)
		*g = g.Commit(s.seq)
	}
}

func (s *state) openHandles(repos []id.ID) int {
	n := 0
	for _, r := range repos {
		n += s.gateFor(r).InFlight
	}
	return n
}

// beginLifecycle counts a lifecycle call; false after Quiesce.
func (s *state) beginLifecycle() bool {
	if s.stopped {
		return false
	}
	s.active++
	return true
}

func (s *state) idle() bool { return s.active == 0 }

func (s *state) stop() { s.stopped = true }

func (s *state) queueFor(key string, mode states.LeaseMode) states.Ticket {
	s.next++
	t := s.next
	ls := s.leases[key]
	if ls == nil {
		ls = states.NewLease()
		s.leases[key] = ls
	}
	ls.Acquire(t, mode)
	return t
}

const (
	pending = iota
	granted
	stoppedWhileWaiting
)

func (s *state) progress(key string, t states.Ticket) int {
	switch {
	case s.stopped:
		return stoppedWhileWaiting
	case s.leases[key].Holds(t):
		return granted
	}
	return pending
}

func (s *state) dropIfIdle(key string) {
	if ls := s.leases[key]; ls != nil && ls.State() == states.LeaseFree && ls.Queued() == 0 {
		delete(s.leases, key)
	}
}

func (s *state) withdrawTicket(key string, t states.Ticket) {
	if ls := s.leases[key]; ls != nil {
		ls.Withdraw(t)
		s.dropIfIdle(key)
	}
}

func (s *state) giveBackTickets(ts []taken) {
	for i := len(ts) - 1; i >= 0; i-- {
		if ls := s.leases[ts[i].key]; ls != nil {
			ls.Release(ts[i].ticket)
			s.dropIfIdle(ts[i].key)
		}
	}
	s.active--
}

// claimView says what a claim of key must do: nothing, or look at the locks
// held under the same kind of key.
func (s *state) claimIsNoop(key string) bool {
	return s.own.DecideClaim(key, "").Kind == states.ClaimNoop
}

func (s *state) locksOfKind(prefix string) []heldLock {
	var out []heldLock
	for k, l := range s.locks {
		if len(k) >= len(prefix) && k[:len(prefix)] == prefix {
			out = append(out, heldLock{k, l})
		}
	}
	return out
}

func (s *state) followLock(from, to string, lock *hostfs.Lock) bool {
	if s.locks[from] != lock {
		return false
	}
	s.own.Follow(from, to)
	delete(s.locks, from)
	s.locks[to] = lock
	return true
}

// holdLock records a lock just taken; false when ownership is off or the key
// became held meanwhile (the caller closes the new lock).
func (s *state) holdLock(key string, lock *hostfs.Lock) bool {
	if !s.own.On() || s.own.State(key) == states.OwnHeld {
		return false
	}
	s.lockSeq++
	s.own.Hold(key, "lock-"+strconv.FormatUint(s.lockSeq, 10))
	s.locks[key] = lock
	return true
}

func (s *state) dropLock(key string) *hostfs.Lock {
	if !s.own.Release(key) {
		return nil
	}
	l := s.locks[key]
	delete(s.locks, key)
	return l
}

func (s *state) ownedKey(key string) bool { return s.own.State(key) == states.OwnHeld }

func (s *state) heldKeys() int { return s.own.Keys() }

func (s *state) releaseEverything() ([]string, []*hostfs.Lock) {
	keys := s.own.ReleaseAll()
	locks := make([]*hostfs.Lock, 0, len(keys))
	for _, k := range keys {
		locks = append(locks, s.locks[k])
	}
	s.locks = map[string]*hostfs.Lock{}
	return keys, locks
}
