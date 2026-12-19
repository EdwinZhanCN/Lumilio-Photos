package clock

import (
	"sort"
	"sync"
	"time"
)

// Fake is the clock of tests: time moves only when Advance says so. It is
// constructed only in _test.go files and test helper packages (rule
// fake-clock, amendment 410).
type Fake struct {
	mu     sync.Mutex
	armed  *sync.Cond
	now    time.Time
	seq    uint64
	timers []*fakeTimer
}

// NewFake returns a fake clock standing at start.
func NewFake(start time.Time) *Fake {
	f := &Fake{now: start}
	f.armed = sync.NewCond(&f.mu)
	return f
}

// Now is the fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Armed is the number of timers armed and neither fired nor stopped.
func (f *Fake) Armed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.timers)
}

// BlockUntil returns once n timers are armed. It is test synchronisation and
// the one blocking call without a wait.Deadline: it cannot take one (wait
// imports clock), a fake-time deadline would never fire because the caller is
// the one that advances time, and a wall-clock bound or a poll of Armed is
// refused (DESIGN 6.5, 13; CLAUDE.md rule 7). The test binary's -timeout
// bounds it (amendment 410).
func (f *Fake) BlockUntil(n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for len(f.timers) < n {
		f.armed.Wait()
	}
}

// Advance moves time forward by d, firing every timer that falls due in the
// order of its instant (ties in the order they were armed). While a timer
// fires, Now reads that timer's instant.
func (f *Fake) Advance(d time.Duration) {
	f.mu.Lock()
	target := f.now.Add(d)
	for {
		var next *fakeTimer
		for _, t := range f.timers {
			if t.when.After(target) {
				continue
			}
			if next == nil || t.when.Before(next.when) || t.when.Equal(next.when) && t.seq < next.seq {
				next = t
			}
		}
		if next == nil {
			break
		}
		f.remove(next)
		if next.when.After(f.now) {
			f.now = next.when
		}
		fire := next.fire
		f.mu.Unlock()
		fire()
		f.mu.Lock()
	}
	if target.After(f.now) {
		f.now = target
	}
	f.mu.Unlock()
}

type fakeTimer struct {
	f    *Fake
	when time.Time
	seq  uint64
	ch   chan time.Time
	fn   func()
}

func (t *fakeTimer) C() <-chan time.Time {
	if t.ch == nil {
		return nil
	}
	return t.ch
}

func (t *fakeTimer) fire() {
	if t.fn != nil {
		t.fn()
		return
	}
	t.f.mu.Lock()
	now := t.f.now
	t.f.mu.Unlock()
	t.ch <- now // capacity 1, sent once
}

func (t *fakeTimer) Stop() bool {
	t.f.mu.Lock()
	defer t.f.mu.Unlock()
	for _, x := range t.f.timers {
		if x == t {
			t.f.remove(t)
			return true
		}
	}
	return false
}

// remove drops t from the armed list; f.mu is held.
func (f *Fake) remove(t *fakeTimer) {
	i := sort.Search(len(f.timers), func(i int) bool { return f.timers[i].seq >= t.seq })
	if i < len(f.timers) && f.timers[i] == t {
		f.timers = append(f.timers[:i], f.timers[i+1:]...)
	}
}

func (f *Fake) arm(d time.Duration, t *fakeTimer) Timer {
	f.mu.Lock()
	t.f = f
	t.when = f.now.Add(d)
	f.seq++
	t.seq = f.seq
	if d <= 0 {
		now := f.now
		f.mu.Unlock()
		if t.fn != nil {
			t.fn()
		} else {
			t.ch <- now
		}
		return t
	}
	f.timers = append(f.timers, t) // seq order is append order
	f.armed.Broadcast()
	f.mu.Unlock()
	return t
}

// NewTimer arms a channel timer. A timer with d <= 0 has fired already.
func (f *Fake) NewTimer(d time.Duration) Timer {
	return f.arm(d, &fakeTimer{ch: make(chan time.Time, 1)})
}

// AfterFunc arms a function timer; f runs inside Advance (or at once for
// d <= 0), never while the clock's lock is held.
func (f *Fake) AfterFunc(d time.Duration, fn func()) Timer {
	return f.arm(d, &fakeTimer{fn: fn})
}
