package work

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

// Viewer is how the deriver reads the catalog: one snapshot per registered
// source. A test fake can refuse one View (DESIGN 7.3); it takes the source,
// not a db.Read, because only a store may build one (rule tx-capability).
type Viewer interface {
	View(dl wait.Deadline, now time.Time, src Source) (states.Plan, error)
}

// Submitter is how the deriver submits a repair: one write transaction, which
// internal/app puts on the background lane (amendment 413).
type Submitter interface {
	Submit(dl wait.Deadline, r Repair) error
}

// CatalogViewer reads through a catalog reader.
func CatalogViewer(r *catalog.Reader) Viewer { return catalogViewer{r} }

type catalogViewer struct{ r *catalog.Reader }

func (v catalogViewer) View(dl wait.Deadline, now time.Time, src Source) (states.Plan, error) {
	return catalog.View(v.r, dl, src.Read(now))
}

// CatalogSubmitter submits through the writer it is given. internal/app must
// pass the background handle (catalog.Writer.Background, amendment 413): this
// type does not enforce the lane.
func CatalogSubmitter(w *catalog.Writer) Submitter { return catalogSubmitter{w} }

type catalogSubmitter struct{ w *catalog.Writer }

func (s catalogSubmitter) Submit(dl wait.Deadline, r Repair) error {
	_, err := catalog.Transact(s.w, dl, r.Write)
	return err
}

// Source is a unit's deriver: a read of its store that returns the due
// deliveries and the earliest instant at which something not yet due becomes
// due. Read is a function of the pass's instant: the deriver reads its clock
// once per pass and hands that value to every source (DESIGN 7.3).
type Source struct {
	Name string
	Read func(now time.Time) db.Read[states.Plan]
}

// Repair is a unit's repair, applied at the start of every pass (today one:
// the OCR pass of search/store, amendment 005).
type Repair struct {
	Name  string
	Write db.Write[struct{}]
}

// DeriverConfig is what NewDeriver needs.
type DeriverConfig struct {
	Clock     clock.Clock
	Ledger    *Ledger
	Viewer    Viewer
	Submitter Submitter
	// Wake is the signal the deriver waits on: the catalog's changed signal,
	// which the dispatcher and the governor raise too (DESIGN 6.1, 7.3).
	Wake    *wait.Signal
	Sources []Source
	Repairs []Repair
	Log     *slog.Logger
}

// Deriver is the one loop that turns catalog facts into deliveries
// (catalog-scheduler): a pass submits the repairs, asks every source and
// inserts the results; then it waits on one signal with a deadline of
// min(DeriverIdle, earliest due instant), or after a failed pass
// min(DeriverRetry, earliest due instant known) (amendment 008).
type Deriver struct {
	cfg    DeriverConfig
	waiter *wait.Waiter
	state  states.SchedState
	log    *slog.Logger
	// failing is true from the first failed pass until the first success.
	failing bool
}

// NewDeriver builds the deriver. Its Waiter is made here, before the loop
// starts, so a commit before Run is kept (catalog-scheduler not_started x E2).
func NewDeriver(cfg DeriverConfig) *Deriver {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Deriver{cfg: cfg, waiter: cfg.Wake.Waiter(), state: states.SchedNotStarted, log: log}
}

func (d *Deriver) fire(ev states.SchedEvent) {
	next, err := states.SchedStep(d.state, ev)
	if err != nil {
		// Not reachable from this loop; the table refused, so the state stays.
		d.log.Error("deriver: event refused by its table", "state", d.state, "event", ev, "err", err)
		return
	}
	d.state = next
}

// Run is the loop; internal/app puts it on the generation's run.Group.
func (d *Deriver) Run(stop wait.Deadline) {
	d.fire(states.SchedE1Start)
	for {
		if stop.Err() != nil {
			d.fire(states.SchedE5CtxDone)
			return
		}
		earliest, err := d.pass(stop)
		if stop.Err() != nil {
			d.fire(states.SchedE5CtxDone)
			return
		}
		d.report(err)
		if err != nil {
			d.fire(states.SchedE4PassError)
		} else {
			d.fire(states.SchedE7PassDone)
		}
		w := states.DecideWake(states.WakeFacts{Failed: err != nil, Earliest: earliest})
		dl := stop.Within(wait.DeriverIdle)
		if w.Retry {
			dl = stop.Within(wait.DeriverRetry)
		}
		if w.HasUntil {
			dl = dl.Until(w.Until)
		}
		switch werr := d.waiter.Wait(dl); {
		case werr == nil:
			d.fire(states.SchedE2Wake)
		case errors.Is(werr, wait.ErrTimeout):
			d.fire(states.SchedE3Timer)
		default:
			d.fire(states.SchedE5CtxDone)
			return
		}
	}
}

// report logs the first failure of a run of failed passes and the first
// success after it.
func (d *Deriver) report(err error) {
	switch {
	case err != nil && !d.failing:
		d.failing = true
		d.log.Warn("deriver: pass failed; retrying", "err", err)
	case err == nil && d.failing:
		d.failing = false
		d.log.Info("deriver: pass succeeded after a failed one")
	}
}

// pass is one pass: its mark, repairs, then every source, then one insert. It returns
// the earliest due instant it learned (zero for none), also when it fails
// after learning some. On an error nothing is inserted.
func (d *Deriver) pass(stop wait.Deadline) (time.Time, error) {
	var plan states.Plan
	var errs []error
	start := d.cfg.Clock.Now().UTC().Truncate(time.Microsecond)
	// With now, before the repairs and every read: an item whose key finishes
	// after this is not inserted by this pass (DESIGN 7.2, 7.3, amendment 550).
	mark := d.cfg.Ledger.Mark()
	for _, r := range d.cfg.Repairs {
		if err := d.cfg.Submitter.Submit(stop.Within(wait.WriteBackground), r); err != nil {
			return plan.Next, fmt.Errorf("repair %s: %w", r.Name, err)
		}
	}
	for _, src := range d.cfg.Sources {
		p, err := d.cfg.Viewer.View(stop.Within(wait.ReadSnapshot), start, src)
		if err != nil {
			errs = append(errs, fmt.Errorf("derive %s: %w", src.Name, err))
			continue
		}
		plan = plan.Merge(p)
	}
	// An instant not after the start of the pass is a source's mistake (the
	// reads of this pass saw it already due) and is dropped, so the wait cannot
	// spin. One that came due during the pass is kept: the wait expires at once
	// and the next pass derives it (DESIGN 7.3, I-5 C).
	if !plan.Next.After(start) {
		plan.Next = time.Time{}
	}
	if len(errs) > 0 {
		return plan.Next, errors.Join(errs...)
	}
	if d.cfg.Ledger.Insert(mark, plan.Due) > 0 {
		d.cfg.Ledger.Work().Notify() // W1
	}
	return plan.Next, nil
}
