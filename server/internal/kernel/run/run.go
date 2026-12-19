// Package run starts every goroutine of the server (DESIGN 6.5, rule
// goroutines). A Group is one generation's: it counts what it started and what
// it was told of, and its Wait is the join that releases the generation.
package run

import (
	"errors"
	"fmt"
	"sort"
	"sync"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

// Joined proves that every goroutine of a group returned. Only Wait returning
// nil makes a non-zero one (amendment 333).
type Joined struct{ ok bool }

// IsZero reports a Joined that proves nothing.
func (j Joined) IsZero() bool { return !j.ok }

// Group counts goroutines.
type Group struct {
	stop *wait.Stop
	done wait.Signal

	mu      sync.Mutex
	running map[string]int
	n       int
	errs    []error
}

// NewGroup makes an empty group on a clock.
func NewGroup(c clock.Clock) *Group {
	return &Group{stop: wait.NewStop(c), running: map[string]int{}}
}

// Stop ends the stop deadline every Go function was given. It is how shutdown
// starts; Wait is how it finishes.
func (g *Group) Stop() { g.stop.Cancel() }

func (g *Group) enter(name string) {
	g.mu.Lock()
	g.n++
	g.running[name]++
	g.mu.Unlock()
}

func (g *Group) leave(name string) {
	g.mu.Lock()
	g.n--
	if g.running[name]--; g.running[name] == 0 {
		delete(g.running, name)
	}
	g.mu.Unlock()
	g.done.Notify()
}

// Go runs f on a new goroutine. stop ends when the group is stopped. A panic
// of f is recorded as an error (Errors) and does not end the process.
func (g *Group) Go(name string, f func(stop wait.Deadline)) {
	g.enter(name)
	stop := g.stop.Deadline()
	go func() {
		defer g.leave(name)
		defer func() {
			if r := recover(); r != nil {
				g.mu.Lock()
				g.errs = append(g.errs, fmt.Errorf("run: %s panicked: %v", name, r))
				g.mu.Unlock()
			}
		}()
		f(stop)
	}()
}

// Attach counts a goroutine the group did not start (an HTTP handler). The
// returned function, called once when it ends, uncounts it; further calls do
// nothing.
func (g *Group) Attach(name string) (done func()) {
	g.enter(name)
	var once sync.Once
	return func() { once.Do(func() { g.leave(name) }) }
}

// Wait returns a non-zero Joined and nil when every goroutine counted so far
// has returned; otherwise a zero Joined and the answer of d (ErrTimeout or
// ErrCancelled).
func (g *Group) Wait(d wait.Deadline) (Joined, error) {
	w := g.done.Waiter()
	for {
		g.mu.Lock()
		n := g.n
		g.mu.Unlock()
		if n == 0 {
			return Joined{ok: true}, nil
		}
		if err := w.Wait(d); err != nil {
			g.mu.Lock()
			n = g.n
			g.mu.Unlock()
			if n == 0 {
				return Joined{ok: true}, nil
			}
			return Joined{}, err
		}
	}
}

// Running names the goroutines that have not returned, sorted, with a
// "name" per instance; a join that failed logs it.
func (g *Group) Running() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []string
	for name, k := range g.running {
		for i := 0; i < k; i++ {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// Errors is what panics of Go functions left behind, or nil.
func (g *Group) Errors() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return errors.Join(g.errs...)
}
