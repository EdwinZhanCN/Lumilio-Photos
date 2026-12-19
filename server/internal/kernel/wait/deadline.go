// Package wait holds every blocking wait of the server (DESIGN 6.5, D7). A
// wait takes a Deadline, a Deadline is made from a named Budget or from
// another Deadline, and a wait ends in one of three typed answers.
package wait

import (
	"context"
	"errors"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
)

var (
	// ErrTimeout: the deadline passed first.
	ErrTimeout = errors.New("wait: deadline passed")
	// ErrCancelled: the context or group the deadline belongs to ended first.
	ErrCancelled = errors.New("wait: cancelled")
	// ErrClosed: the Queue was closed.
	ErrClosed = errors.New("wait: closed")
)

// forever is how far a deadline with no bound of its own reaches (the stop
// deadline of a run.Group). Context always has a deadline, so it is an
// instant, not a flag.
const forever = 100 * 365 * 24 * time.Hour

// Deadline is an instant on a clock and, optionally, the context whose end
// also ends a wait. The zero Deadline has already passed.
type Deadline struct {
	clock  clock.Clock
	at     time.Time
	parent context.Context // nil: nothing cancels it
}

// Start makes a deadline b from now on c.
func (b Budget) Start(c clock.Clock) Deadline {
	return Deadline{clock: c, at: c.Now().Add(b.d)}
}

// Within is a deadline never later than d and no later than b from now. It
// keeps d's cancellation.
func (d Deadline) Within(b Budget) Deadline {
	if d.clock == nil {
		return d
	}
	return d.capAt(d.clock.Now().Add(b.d))
}

// Until is a deadline never later than d and no later than t, an instant read
// from the same clock (the earliest due instant of a ledger, 7.4). It takes no
// duration, so no literal reaches the kernel.
func (d Deadline) Until(t time.Time) Deadline {
	if d.clock == nil {
		return d
	}
	return d.capAt(t)
}

func (d Deadline) capAt(t time.Time) Deadline {
	if t.Before(d.at) {
		d.at = t
	}
	return d
}

// WithCancel is a child of d: it keeps d's instant and cancellation and also
// ends with ErrCancelled once the returned function is called. The function is
// idempotent and safe from any goroutine; the child's owner calls it when the
// work ends. The zero Deadline has no clock: the child is d and the function
// does nothing (amendment 471).
func (d Deadline) WithCancel() (Deadline, func()) {
	if d.clock == nil {
		return d, func() {}
	}
	parent := d.parent
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	d.parent = ctx
	return d, cancel
}

// At is the instant the deadline ends.
func (d Deadline) At() time.Time { return d.at }

// Expired reports whether the instant has been reached.
func (d Deadline) Expired() bool {
	return d.clock == nil || !d.clock.Now().Before(d.at)
}

// Err is the typed answer for a deadline that has ended: ErrCancelled when its
// context ended, ErrTimeout when its instant passed, nil while neither.
func (d Deadline) Err() error {
	if d.parent != nil {
		if d.parent.Err() != nil {
			return causeOf(d.parent)
		}
	}
	if d.Expired() {
		return ErrTimeout
	}
	return nil
}

// causeOf classifies an ended context: ErrTimeout when it ended by a deadline,
// its own or that of a Context() made from a Deadline, ErrCancelled otherwise.
func causeOf(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(context.Cause(ctx), ErrTimeout) {
		return ErrTimeout
	}
	return ErrCancelled
}

// FromRequest is the way in for a request's or a library's context: the
// result ends at b from now whatever the context carries, and also when ctx
// ends. It is the one context-taking function of this package (amendment
// 406). ctx's own deadline is on the wall clock and is not read; its end is.
func FromRequest(ctx context.Context, b Budget, c clock.Clock) Deadline {
	d := b.Start(c)
	d.parent = ctx
	return d
}

// Context makes a context for a library: it ends when the deadline's context
// ends or the instant passes, and reports the instant as its Deadline. The
// cancel function releases the timer; call it when the library call returns.
func (d Deadline) Context() (context.Context, context.CancelFunc) {
	parent := d.parent
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancelCause(parent)
	if d.clock == nil {
		cancel(ErrTimeout)
		return deadlineCtx{ctx, d.at}, func() { cancel(nil) }
	}
	t := d.clock.AfterFunc(d.at.Sub(d.clock.Now()), func() { cancel(ErrTimeout) })
	return deadlineCtx{ctx, d.at}, func() { t.Stop(); cancel(nil) }
}

type deadlineCtx struct {
	context.Context
	at time.Time
}

func (c deadlineCtx) Deadline() (time.Time, bool) { return c.at, true }

// Err reports context.DeadlineExceeded when the instant passed, as Deadline()
// promises one, and context.Canceled when the context ended otherwise. The
// cause stays ErrTimeout or ErrCancelled's source.
func (c deadlineCtx) Err() error {
	err := c.Context.Err()
	if err != nil && errors.Is(context.Cause(c.Context), ErrTimeout) {
		return context.DeadlineExceeded
	}
	return err
}

// block parks the caller until ch is closed (nil), the instant passes
// (ErrTimeout) or the context ends (ErrCancelled). A deadline that has already
// ended answers at once without arming a timer.
func (d Deadline) block(ch <-chan struct{}) error {
	if e := d.Err(); e != nil {
		return e
	}
	var done <-chan struct{}
	if d.parent != nil {
		done = d.parent.Done()
	}
	t := d.clock.NewTimer(d.at.Sub(d.clock.Now()))
	defer t.Stop()
	select {
	case <-ch:
		return nil
	case <-t.C():
		return ErrTimeout
	case <-done:
		return causeOf(d.parent)
	}
}

// await runs try until it reports done. try returns the channel that is
// closed when its state may have changed; it is called again after a wake and
// once more when the wait ends, so a wake and a deadline that arrive together
// answer the wake.
func (d Deadline) await(try func() (done bool, changed <-chan struct{})) error {
	for {
		done, ch := try()
		if done {
			return nil
		}
		if err := d.block(ch); err != nil {
			if done, _ := try(); done {
				return nil
			}
			return err
		}
	}
}

// TODO(port): Stop and NewStop are exported, so any package can mint a
// budget-less Deadline; DESIGN 6.5 allows that only to run.Group. Go visibility
// cannot name one sibling package (an internal/ path would make run import
// cycle with wait, and Deadline's fields are unexported), and the arch checker
// is sealed. Needs an arch rule: only internal/kernel/run may use wait.NewStop.
//
// Stop is the cancellation of a run.Group: Deadline hands out deadlines with
// no instant of their own (forever) that end, with ErrCancelled, when Cancel
// is called. It takes and returns no context, so the one way in for a context
// stays FromRequest.
type Stop struct {
	clock  clock.Clock
	ctx    context.Context
	cancel context.CancelFunc
}

// NewStop makes a Stop on a clock.
func NewStop(c clock.Clock) *Stop {
	ctx, cancel := context.WithCancel(context.Background())
	return &Stop{clock: c, ctx: ctx, cancel: cancel}
}

// Cancel ends every deadline made by Deadline, now and later.
func (s *Stop) Cancel() { s.cancel() }

// Deadline is a deadline that ends when Cancel is called.
func (s *Stop) Deadline() Deadline {
	return Deadline{clock: s.clock, at: s.clock.Now().Add(forever), parent: s.ctx}
}
