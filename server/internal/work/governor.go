package work

import (
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

// Waker is what the dispatcher and the governor raise when something a
// waiter may be waiting for has happened: the catalog's changed signal in
// production (DESIGN 7.3), a spy in a test. *wait.Signal is one.
type Waker interface{ Notify() }

// Demand is what one step of a delivery asks of the host: its class and the
// resources it reserves (the catalogue is states.DemandCatalog).
type Demand struct {
	Class     states.ExecClass
	Resources states.Resources
}

// Release returns the resources of an admitted claim; calling it again does
// nothing (execution-claim E7).
type Release func()

// Governor admits steps of deliveries against the six resources of
// `[execution]` (execution-claim; legacy: server/internal/work/execution).
// Its state is one cell; a waiter waits outside it on a signal, bounded by
// its deadline.
type Governor struct {
	clock  clock.Clock
	budget states.Budget
	c      *cell.Cell[govState]
	sig    wait.Signal
	freed  Waker
}

// BudgetFromConfig is the `[execution]` table as a budget. hardwareAccel is
// the transcode backend already resolved by the caller (internal/app, from
// transcode.hardware_accel through ffmpeg.ResolveAccel and the host's facts:
// "auto" is vaapi, videotoolbox or none); it makes the video transcode ask for
// one CPU (legacy app/app.go:411-418).
func BudgetFromConfig(e config.ExecutionConfig, hardwareAccel string) states.Budget {
	return states.Budget{
		Capacity: states.Resources{CPU: int64(e.CPU), DiskIO: int64(e.DiskIO), ImageCodec: int64(e.ImageCodec),
			VideoCodec: int64(e.VideoCodec), Inference: int64(e.Inference), MemoryBytes: e.MemoryMiB << 20},
		MacroWorkers: e.MacroWorkers,
		MaxWaiting:   e.MaxWaiting,
		Tools: states.ToolSession{Threads: e.FFmpegThreads, SoftwarePreset: e.FFmpegSoftwarePreset,
			HardwareAccel: hardwareAccel},
	}
}

// NewGovernor builds the governor of a budget. freed, when not nil, is
// notified whenever capacity is returned (DESIGN 7.3 (c)): internal/app
// hands the catalog's changed signal.
func NewGovernor(c clock.Clock, b states.Budget, freed Waker) (*Governor, error) {
	if err := b.Validate(); err != nil {
		return nil, fmt.Errorf("invalid execution budget: %w", err)
	}
	return &Governor{clock: c, budget: b, freed: freed,
		c: cell.New(govState{capacity: b.Capacity, maxWait: b.WaitBound(), claims: map[uint64]*govClaim{}})}, nil
}

// Budget is the budget the governor was built from.
func (g *Governor) Budget() states.Budget { return g.budget }

// Session is what the tools (ffmpeg, libvips) are told: the thread count and
// the software preset, which the CPU demand of a transcode matches.
func (g *Governor) Session() states.ToolSession { return g.budget.Tools }

// Demands is the closed catalogue of demands of this budget.
func (g *Governor) Demands() states.DemandCatalog { return states.NewDemandCatalog(g.budget.Tools) }

type govClaim struct {
	id       uint64
	class    states.ExecClass
	res      states.Resources
	state    states.ClaimState
	enqueued time.Time
}

type govState struct {
	capacity   states.Resources
	inUse      states.Resources
	waiters    []*govClaim
	claims     map[uint64]*govClaim
	maxWait    int
	next       uint64
	admitted   uint64
	canceled   uint64
	rejected   uint64
	peakWait   int
	wait       states.Histogram
	waitBy     [6]states.Histogram
	violations int
}

type acquired struct {
	id       uint64
	state    states.ClaimState
	err      error
	admitted int // claims admitted by the scan this step ran
}

func (s *govState) step(from states.ClaimState, ev states.ClaimEvent, to states.ClaimState) {
	if states.ClaimStep(from, ev, to) != nil {
		s.violations++
	}
}

func (s *govState) acquire(now time.Time, d Demand, ctxErr error) acquired {
	if !d.Resources.Valid() || !d.Resources.Fits(s.capacity) {
		s.step(states.ClaimNone, states.ClaimE4AcquireOversize, states.ClaimInvalid)
		return acquired{state: states.ClaimInvalid, err: fmt.Errorf("%w: request=%+v capacity=%+v",
			states.ErrInvalidRequest, d.Resources, s.capacity)}
	}
	if ctxErr != nil {
		s.step(states.ClaimNone, states.ClaimE5AcquireCtxDoneEarly, states.ClaimCanceled)
		s.canceled++
		return acquired{state: states.ClaimCanceled, err: ctxErr}
	}
	if len(s.waiters) == 0 && s.inUse.Add(d.Resources).Fits(s.capacity) {
		s.step(states.ClaimNone, states.ClaimE1AcquireFitsNoWaiters, states.ClaimAdmitted)
		s.inUse = s.inUse.Add(d.Resources)
		s.admitted++
		return acquired{state: states.ClaimAdmitted}
	}
	if len(s.waiters) >= s.maxWait {
		s.step(states.ClaimNone, states.ClaimE3AcquireQueueFull, states.ClaimRejected)
		s.rejected++
		return acquired{state: states.ClaimRejected, err: states.ErrWaitQueueFull}
	}
	s.step(states.ClaimNone, states.ClaimE2AcquireMustWait, states.ClaimWaiting)
	s.next++
	c := &govClaim{id: s.next, class: d.Class, res: d.Resources, state: states.ClaimWaiting, enqueued: now}
	s.waiters = append(s.waiters, c)
	s.claims[c.id] = c
	if len(s.waiters) > s.peakWait {
		s.peakWait = len(s.waiters)
	}
	n := s.admit(now)
	return acquired{id: c.id, state: states.ClaimWaiting, admitted: n}
}

// admit is the admission scan (E6): it admits waiters until none is
// admissible and returns how many.
func (s *govState) admit(now time.Time) int {
	n := 0
	for len(s.waiters) > 0 {
		ws := make([]states.Waiter, len(s.waiters))
		for i, w := range s.waiters {
			ws[i] = states.Waiter{Class: w.class, Resources: w.res}
		}
		i := states.NextAdmissible(s.inUse, s.capacity, ws)
		if i < 0 {
			return n
		}
		c := s.waiters[i]
		s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
		s.step(states.ClaimWaiting, states.ClaimE6AdmitScan, states.ClaimAdmitted)
		c.state = states.ClaimAdmitted
		s.inUse = s.inUse.Add(c.res)
		s.admitted++
		s.observe(c.res, now.Sub(c.enqueued))
		n++
	}
	return n
}

func (s *govState) observe(r states.Resources, d time.Duration) {
	s.wait.Record(d)
	for i, v := range [6]int64{r.CPU, r.DiskIO, r.ImageCodec, r.VideoCodec, r.Inference, r.MemoryBytes} {
		if v > 0 {
			s.waitBy[i].Record(d)
		}
	}
}

// collect is the waiter's look at its claim: true when it has been admitted.
func (s *govState) collect(id uint64) bool {
	c, ok := s.claims[id]
	if !ok || c.state != states.ClaimAdmitted {
		return false
	}
	delete(s.claims, id)
	return true
}

// abandon is a waiter whose deadline ended (E8): an admission that raced the
// cancellation is released at once (admitted x E8), else the request leaves
// the queue (waiting x E8).
func (s *govState) abandon(now time.Time, id uint64) (wasAdmitted bool, admitted int) {
	c, ok := s.claims[id]
	if !ok {
		return false, 0
	}
	delete(s.claims, id)
	if c.state == states.ClaimAdmitted {
		s.step(states.ClaimAdmitted, states.ClaimE8CtxDoneWhileWaiting, states.ClaimReleased)
		s.inUse = s.inUse.Sub(c.res)
		return true, s.admit(now)
	}
	s.step(states.ClaimWaiting, states.ClaimE8CtxDoneWhileWaiting, states.ClaimCanceled)
	c.state = states.ClaimCanceled
	for i, w := range s.waiters {
		if w == c {
			s.waiters = append(s.waiters[:i], s.waiters[i+1:]...)
			break
		}
	}
	s.canceled++
	s.observe(c.res, now.Sub(c.enqueued))
	return false, s.admit(now)
}

func (s *govState) release(now time.Time, r states.Resources) int {
	s.step(states.ClaimAdmitted, states.ClaimE7Release, states.ClaimReleased)
	s.inUse = s.inUse.Sub(r)
	return s.admit(now)
}

// Acquire waits at most until dl for the resources of d, then returns the
// function that gives them back. A request above the capacity or with a
// negative component, a full queue and a deadline already past are refused at
// once.
func (g *Governor) Acquire(dl wait.Deadline, d Demand) (Release, error) {
	if !d.Class.Valid() {
		d.Class = states.ClassBackground
	}
	w := g.sig.Waiter() // before the claim exists: an admission cannot fall between the step and the wait
	now := g.clock.Now()
	ctxErr := dl.Err()
	a := cell.Do(g.c, func(s *govState) acquired { return s.acquire(now, d, ctxErr) })
	if a.admitted > 0 {
		g.sig.Notify()
	}
	if a.err != nil {
		return nil, a.err
	}
	if a.state == states.ClaimAdmitted {
		return g.releaser(d.Resources), nil
	}
	for {
		if cell.Do(g.c, func(s *govState) bool { return s.collect(a.id) }) {
			return g.releaser(d.Resources), nil
		}
		if err := w.Wait(dl); err != nil {
			now = g.clock.Now()
			r := cell.Do(g.c, func(s *govState) [2]int {
				was, n := s.abandon(now, a.id)
				if was {
					return [2]int{1, n}
				}
				return [2]int{0, n}
			})
			if r[1] > 0 {
				g.sig.Notify()
			}
			if r[0] == 1 {
				g.freedNotify()
			}
			return nil, err
		}
	}
}

func (g *Governor) freedNotify() {
	if g.freed != nil {
		g.freed.Notify()
	}
}

func (g *Governor) releaser(r states.Resources) Release {
	var done atomic.Bool
	return func() {
		if !done.CompareAndSwap(false, true) {
			return // execution-claim released x E7: a no-op
		}
		now := g.clock.Now()
		n := cell.Do(g.c, func(s *govState) int { return s.release(now, r) })
		if n > 0 {
			g.sig.Notify()
		}
		g.freedNotify()
	}
}

// Run acquires the resources of d, runs work, and releases them whatever
// happens: a panic of work is an error (execution-claim E9).
func (g *Governor) Run(dl wait.Deadline, d Demand, work func() error) (err error) {
	if work == nil {
		return errors.New("execution work is nil")
	}
	release, err := g.Acquire(dl, d)
	if err != nil {
		return err
	}
	defer release()
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("execution panic: %v", r)
		}
	}()
	return work()
}

// GovernorSnapshot is the governor's diagnostics.
type GovernorSnapshot struct {
	Capacity         states.Resources
	InUse            states.Resources
	QueueCapacity    int
	Waiting          int
	PeakWaiting      int
	WaitingResources states.Resources
	Wait             states.Distribution
	WaitByResource   [6]states.Distribution // cpu, disk_io, image_codec, video_codec, inference, memory
	Admitted         uint64
	Canceled         uint64
	Rejected         uint64
	// Violations counts moves the table of execution-claim refused. Not zero is a bug.
	Violations int
}

// Snapshot is the governor's state now.
func (g *Governor) Snapshot() GovernorSnapshot {
	return cell.Do(g.c, func(s *govState) GovernorSnapshot { return s.snapshot() })
}

func (s *govState) snapshot() GovernorSnapshot {
	var waiting states.Resources
	for _, w := range s.waiters {
		waiting = waiting.Add(w.res)
	}
	out := GovernorSnapshot{Capacity: s.capacity, InUse: s.inUse, QueueCapacity: s.maxWait, Waiting: len(s.waiters),
		PeakWaiting: s.peakWait, WaitingResources: waiting, Wait: s.wait.Snapshot(),
		Admitted: s.admitted, Canceled: s.canceled, Rejected: s.rejected, Violations: s.violations}
	for i := range s.waitBy {
		out.WaitByResource[i] = s.waitBy[i].Snapshot()
	}
	return out
}
