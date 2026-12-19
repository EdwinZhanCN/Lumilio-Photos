package wait

import (
	"sync"
	"sync/atomic"
)

// Signal is a broadcast wake (amendment 002). It counts Notify calls; each
// Waiter remembers the count it last returned on, so one Notify returns every
// blocked Wait and the next Wait of every other waiter, and several Notify
// calls between two Waits of one waiter coalesce into one return.
type Signal struct {
	mu sync.Mutex
	n  uint64
	ch chan struct{} // closed and replaced by the next Notify; nil until a Wait needs it
}

// Notify wakes every waiter.
func (s *Signal) Notify() {
	s.mu.Lock()
	s.n++
	if s.ch != nil {
		close(s.ch)
		s.ch = nil
	}
	s.mu.Unlock()
}

// Waiter makes a position on the signal, at the current count: a Notify that
// came before it is not a wake for it. A goroutine makes its Waiter once,
// before its loop.
func (s *Signal) Waiter() *Waiter {
	s.mu.Lock()
	defer s.mu.Unlock()
	return &Waiter{s: s, seen: s.n}
}

// Waiter is one goroutine's position on a Signal.
type Waiter struct {
	s    *Signal
	seen uint64 // guarded by s.mu
	busy atomic.Bool
}

// Wait returns nil when the signal was notified since this waiter last
// returned, or when it is next; ErrTimeout or ErrCancelled when d ends first.
// A second concurrent Wait on one Waiter panics.
func (w *Waiter) Wait(d Deadline) error {
	if !w.busy.CompareAndSwap(false, true) {
		panic("wait: concurrent Wait on one Waiter")
	}
	defer w.busy.Store(false)
	s := w.s
	return d.await(func() (bool, <-chan struct{}) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.n != w.seen {
			w.seen = s.n
			return true, nil
		}
		if s.ch == nil {
			s.ch = make(chan struct{})
		}
		return false, s.ch
	})
}

// Gate is a one-shot: closed until Open, open for good after.
type Gate struct {
	mu   sync.Mutex
	open bool
	ch   chan struct{}
}

// NewGate makes a closed gate.
func NewGate() *Gate { return &Gate{ch: make(chan struct{})} }

// Open opens the gate; further calls do nothing.
func (g *Gate) Open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.open {
		g.open = true
		close(g.ch)
	}
}

// IsOpen reports whether Open has been called.
func (g *Gate) IsOpen() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.open
}

// Wait returns nil once the gate is open.
func (g *Gate) Wait(d Deadline) error {
	return d.await(func() (bool, <-chan struct{}) {
		g.mu.Lock()
		defer g.mu.Unlock()
		return g.open, g.ch
	})
}
