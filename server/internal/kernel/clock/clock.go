// Package clock is the one source of time and of timers (DESIGN 6.5, rule
// clock). Every wait.Deadline is made on a Clock, so a test that owns a Fake
// drives every deadline of the code under test and never sleeps.
package clock

import "time"

// Clock reads the time and arms timers.
type Clock interface {
	Now() time.Time
	// NewTimer arms a timer whose channel receives the time once, d from now.
	NewTimer(d time.Duration) Timer
	// AfterFunc arms a timer that calls f once, d from now, in its own
	// goroutine on the system clock and inside Advance on a Fake.
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is an armed timer. C is nil for a timer made by AfterFunc.
type Timer interface {
	C() <-chan time.Time
	// Stop disarms the timer and reports whether it was still armed.
	Stop() bool
}

type system struct{}

// System is the wall clock.
func System() Clock { return system{} }

func (system) Now() time.Time { return time.Now() }

func (system) NewTimer(d time.Duration) Timer { return sysTimer{t: time.NewTimer(d)} }

func (system) AfterFunc(d time.Duration, f func()) Timer { return sysTimer{t: time.AfterFunc(d, f)} }

type sysTimer struct{ t *time.Timer }

func (s sysTimer) C() <-chan time.Time { return s.t.C }
func (s sysTimer) Stop() bool          { return s.t.Stop() }
