package work

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

// Outcome is how a handler ends a delivery (DESIGN 7.4).
type Outcome struct {
	result states.Result
	delay  time.Duration
	more   bool // a snooze whose delay has the Continuation floor
	err    error
}

// Done: the work was done (queue-job E3).
func Done() Outcome { return Outcome{result: states.ResultOK} }

// Stale: the generation this delivery was derived for is no longer wanted;
// nothing was done and nothing is retried (queue-job E12).
func Stale() Outcome { return Outcome{result: states.ResultStale} }

// Retry: the handler failed; it is retried with backoff until the last
// attempt (queue-job E4, E5). When the delivery's own deadline (its kind's
// budget) has passed by the time the handler returns, the failure is E8
// instead; an inner timeout of a call the handler made is an ordinary E4.
func Retry(err error) Outcome { return Outcome{result: states.ResultError, err: err} }

// Snooze: run again after d (no floor), no attempt spent (queue-job E6): a busy
// Repository (wait.BusySnooze), a "more" continuation (wait.Continuation).
func Snooze(d time.Duration) Outcome { return Outcome{result: states.ResultSnooze, delay: d} }

// More: the bounded turn did part of the work and there is more (queue-job E6,
// legacy: macro_boundary_workers.go:109-114). The ledger makes the delivery
// available again at the later of d and wait.Continuation after the instant it
// records the outcome, both from its own clock read at the record, so a handler
// never computes the floor from its own deadline (DESIGN 7.4, amendment 445).
func More(d time.Duration) Outcome {
	return Outcome{result: states.ResultSnooze, delay: d, more: true}
}

// Cancel: the delivery ends without retry (queue-job E7).
func Cancel(err error) Outcome { return Outcome{result: states.ResultCancel, err: err} }

// Handler is what a unit registers for a kind. It is given a deadline made
// from the kind's budget, never later than the generation's stop; it first
// compares its arguments with the catalog and returns Stale when the work is
// no longer wanted (queue-job E12).
type Handler func(dl wait.Deadline, d Delivery) Outcome

// Registration is one route's handler and the budget bounding one delivery.
// The route is (Kind, Group): Group is the projection kind of a
// rebuild_projection_batch delivery and empty for every other kind (DESIGN 7.4).
type Registration struct {
	Kind    string
	Group   string
	Budget  wait.Budget
	Handler Handler
}

type route struct{ kind, group string }

// Dispatcher runs `macro_workers` workers that take deliveries from the
// ledger, call the handler of their kind and record the outcome.
type Dispatcher struct {
	clock    clock.Clock
	ledger   *Ledger
	workers  int
	settled  Waker
	log      *slog.Logger
	handlers map[route]Registration
}

// DispatcherConfig is what NewDispatcher needs.
type DispatcherConfig struct {
	Clock   clock.Clock
	Ledger  *Ledger
	Workers int
	// Settled is raised after the ledger holds the outcome of a delivery,
	// outside the ledger's step (DESIGN 7.3 (b)): the catalog's changed
	// signal in production.
	Settled Waker
	Log     *slog.Logger
}

// NewDispatcher returns a dispatcher with no handler.
func NewDispatcher(cfg DispatcherConfig) *Dispatcher {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Dispatcher{clock: cfg.Clock, ledger: cfg.Ledger, workers: max(cfg.Workers, 1), settled: cfg.Settled,
		log: log, handlers: map[route]Registration{}}
}

// Register adds the handler of a route. It is called before Start; a route
// outside the closed thirteen (the bare rebuild_projection_batch, an unknown
// group, a group on another kind) or registered twice is an error.
func (d *Dispatcher) Register(r Registration) error {
	if !states.KnownKind(r.Kind) {
		return fmt.Errorf("work: unknown delivery kind %q", r.Kind)
	}
	if !states.KnownRoute(r.Kind, r.Group) {
		return fmt.Errorf("work: unknown route (%q, %q)", r.Kind, r.Group)
	}
	if r.Handler == nil {
		return fmt.Errorf("work: no handler for route (%q, %q)", r.Kind, r.Group)
	}
	k := route{r.Kind, r.Group}
	if _, dup := d.handlers[k]; dup {
		return fmt.Errorf("work: route (%q, %q) registered twice", r.Kind, r.Group)
	}
	d.handlers[k] = r
	return nil
}

// Start puts the workers on the generation's group.
func (d *Dispatcher) Start(g *run.Group) {
	for i := 0; i < d.workers; i++ {
		g.Go(fmt.Sprintf("work-dispatcher-%d", i+1), d.worker)
	}
}

// worker is one worker's loop (DESIGN 7.4 W1, W3). Its Waiter is made once,
// before the loop, so a raise between a take and the wait is not lost.
func (d *Dispatcher) worker(stop wait.Deadline) {
	w := d.ledger.Work().Waiter()
	for stop.Err() == nil {
		t := d.ledger.Take()
		if t.Found {
			d.run(stop, t.Delivery)
			continue
		}
		dl := stop
		if t.HasWake {
			dl = stop.Until(t.Wake)
		}
		if err := w.Wait(dl); err != nil && errors.Is(err, wait.ErrCancelled) {
			return
		}
	}
}

func (d *Dispatcher) run(stop wait.Deadline, del Delivery) {
	reg, ok := d.handlers[route{del.Kind, del.Group}]
	var out Outcome
	var dl wait.Deadline
	if !ok {
		out = Cancel(fmt.Errorf("no handler is registered for kind %q group %q", del.Kind, del.Group))
	} else {
		dl = stop.Within(reg.Budget)
		out = d.call(reg.Handler, dl, del)
	}
	r := out.result
	var msg string
	if out.err != nil {
		msg = out.err.Error()
	}
	// E8 is the delivery's own per-kind deadline having passed; any other error,
	// an inner timeout of a call the handler made included, is E4 (RV:526-528).
	if r == states.ResultError && ok && errors.Is(dl.Err(), wait.ErrTimeout) {
		r = states.ResultTimeout
	}
	if r == states.ResultError {
		d.log.Warn("delivery failed", "kind", del.Kind, "attempt", del.Attempt, "err", msg)
	}
	if out.more && r == states.ResultSnooze {
		d.ledger.settle(del.Seq, r, msg, out.delay, true)
	} else {
		d.ledger.Settle(del.Seq, r, msg, out.delay)
	}
	// The outcome is in the ledger: now the deriver may derive again (I-5 B).
	if d.settled != nil {
		d.settled.Notify()
	}
}

// Cancel cancels the delivery of this kind and arguments when no worker holds
// it (queue-job E7 on available, scheduled and retryable) and reports whether
// it did. A cancel is an outcome the ledger records like a terminal settle, so
// the deriver's signal is raised after the ledger holds it, outside its step
// (DESIGN 7.3 (b)): the pass whose mark refused the key (7.2) is followed by
// one that derives it.
func (d *Dispatcher) Cancel(kind, key string) bool {
	if !d.ledger.cancel(kind, key) {
		return false
	}
	if d.settled != nil {
		d.settled.Notify()
	}
	return true
}

// call runs the handler; a panic is an error of that delivery.
func (d *Dispatcher) call(h Handler, dl wait.Deadline, del Delivery) (out Outcome) {
	defer func() {
		if r := recover(); r != nil {
			out = Retry(fmt.Errorf("handler panic: %v", r))
		}
	}()
	return h(dl, del)
}
