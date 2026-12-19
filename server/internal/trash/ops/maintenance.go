package ops

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/trash"
)

// MaintenanceInterval paces the Repository trash upkeep. Retention is counted
// in days, so an hourly pass expires files within an hour of their deadline
// (legacy: trashMaintenanceInterval).
const MaintenanceInterval = time.Hour

// PassResult is what one maintenance pass found: the error of each of its three
// steps (a failed step is logged and the pass goes on with the next,
// trash-maintenance-pass M3), the files adopted and the files expired.
type PassResult struct {
	Recover   error
	Reconcile error
	Expire    error
	Adopted   int
	Expired   PurgeResult
}

// Maintenance is the memory machine `trash-maintenance-pass`: the state of the
// one `trash-maintenance` loop of a generation. The loop's goroutine owns it
// (DESIGN 6.5), and every change is a step of trash.PassTable.
type Maintenance struct{ state trash.PassState }

// NewMaintenance is the machine before its loop starts.
func NewMaintenance() *Maintenance { return &Maintenance{state: trash.PassNotStarted} }

// State is the machine's state.
func (m *Maintenance) State() trash.PassState { return m.state }

// step takes ev into to, or answers the table's refusal and stays.
func (m *Maintenance) step(ev trash.PassEvent, to trash.PassState) error {
	if err := trash.Take(trash.PassTable, m.state, ev, to); err != nil {
		return fmt.Errorf("trash maintenance: %w", err)
	}
	m.state = to
	return nil
}

// ended is M2 or M3 of a pass step: the step's error (or nil) moves the pass on.
func (m *Maintenance) ended(stepErr error, to trash.PassState) error {
	if stepErr != nil {
		return m.step(trash.PassOnM3StepError, to)
	}
	return m.step(trash.PassOnM2StepOk, to)
}

// Pass is one pass of the maintenance loop on a machine of its own (M1, then
// the three steps); the loop runs pass on its own machine.
func (s *Service) Pass(dl wait.Deadline) PassResult {
	m := NewMaintenance()
	res := s.pass(dl, m, func() error { return m.step(trash.PassOnM1Start, trash.PassPassRecover) })
	return res
}

// pass is one pass, in the old order (legacy: app/trash_maintenance.go
// `pass`): step 1 `pass_recover` reconciles the journals left running, step 2
// `pass_reconcile` rebuilds the inherited Trash of every `active` Repository
// (held) and reassociates its Studio records, step 3 `pass_expire` deletes
// permanently the unheld files past retention. Holds precede expiry in every
// pass. begin is the event that starts it (M1 at the loop's start, M4 after).
// A failed step is logged and the pass goes on (M3). The stop is checked
// between two steps and, by each step, between two file steps (amendments 065,
// 070); a pass the stop or the deadline cut short leaves the machine in its
// step's state (M5 keeps it there), and the loop returns.
func (s *Service) pass(dl wait.Deadline, m *Maintenance, begin func() error) PassResult {
	var res PassResult
	leave, err := s.claims.Enter()
	if err != nil {
		res.Recover, res.Reconcile, res.Expire = err, err, err
		return res
	}
	defer leave()
	if err := begin(); err != nil {
		res.Recover = err
		return res
	}
	if res.Recover = s.recoverAll(dl); res.Recover != nil && dl.Err() == nil {
		s.log.Warn("interrupted trash operations wait for their repositories", "error", res.Recover)
	}
	if dl.Err() != nil || s.claims.Stopped() {
		return res
	}
	if err := m.ended(res.Recover, trash.PassPassReconcile); err != nil {
		res.Reconcile = err
		return res
	}
	res.Adopted, res.Reconcile = s.reconcileAll(dl)
	switch {
	case res.Reconcile != nil && dl.Err() == nil:
		s.log.Warn("private recovery pass", "error", res.Reconcile)
	case res.Adopted > 0:
		s.log.Info("private recovery pass", "trash_adopted", res.Adopted)
	}
	if dl.Err() != nil || s.claims.Stopped() {
		return res
	}
	if err := m.ended(res.Reconcile, trash.PassPassExpire); err != nil {
		res.Expire = err
		return res
	}
	res.Expired, res.Expire = s.expire(dl)
	switch {
	case res.Expire != nil && dl.Err() == nil:
		s.log.Warn("expire trashed files", "error", res.Expire)
	case res.Expired.Files > 0 || res.Expired.Entries > 0:
		s.log.Info("trashed files expired", "files", res.Expired.Files, "bytes", res.Expired.Bytes, "assets", res.Expired.Assets)
	}
	if dl.Err() != nil || s.claims.Stopped() {
		return res
	}
	if err := m.ended(res.Expire, trash.PassIdle); err != nil && res.Expire == nil {
		res.Expire = err
	}
	return res
}

// reconcileAll is pass_reconcile: for each `active` Repository, its trash
// rebuild and then its Studio records (legacy: recovery.Service.ReconcileAll,
// Reconcile). A failed rebuild ends that Repository's step before the Studio
// half; an offline Repository is not a failure.
func (s *Service) reconcileAll(dl wait.Deadline) (int, error) {
	rows, err := s.cfg.Catalog.Repositories(nil, dl)
	if err != nil {
		return 0, err
	}
	total := 0
	var failures []error
	for _, r := range rows {
		if err := dl.Err(); err != nil {
			return total, errors.Join(append(failures, err)...)
		}
		if r.Reachability != storage.ReachActive {
			continue
		}
		adopted, err := s.rebuild(dl, r.ID)
		total += adopted
		if err != nil {
			if !offline(err) {
				failures = append(failures, err)
			}
			continue
		}
		if s.cfg.Studio != nil {
			if err := s.cfg.Studio(dl, r.ID); err != nil && !offline(err) && !errors.Is(err, storage.ErrRepositoryOffline) {
				failures = append(failures, err)
			}
		}
	}
	return total, errors.Join(failures...)
}

// RunMaintenance is the `trash-maintenance` loop (trash-maintenance-pass): a
// pass at start (M1), then one at every mark of the hourly cadence (M4), or at
// once when a Delete or Restore was refused because a running journal named its
// entries (the wake of amendment 051, a raiser of M4, amendment 536). It ends
// when its stop does (M5), and Quiesce joins a pass that is running.
//
// The cadence is the old ticker's, made after the first pass (legacy:
// app/trash_maintenance.go:42-43): marks every MaintenanceInterval from then.
// A mark or a wake that comes during a pass is held, and the two coalesce
// (E277): the next pass starts as soon as this one ends, and the next mark is
// the first of the cadence after now, as a time.Ticker drops the marks its
// reader missed. The wake's Waiter is made before the first pass, so a wake
// before it is no wake for the loop (`not_started` x M4).
//
// The stop is checked before the first pass: a loop whose stop has already
// ended runs no pass and is `stopped` (`not_started` x M5, QUESTIONS E276).
func (s *Service) RunMaintenance(stop wait.Deadline) { s.runMaintenance(stop, NewMaintenance()) }

func (s *Service) runMaintenance(stop wait.Deadline, m *Maintenance) {
	if stop.Err() != nil {
		s.stopLoop(m)
		return
	}
	w := s.wake.Waiter()
	res := s.pass(stop, m, func() error { return m.step(trash.PassOnM1Start, trash.PassPassRecover) })
	if s.ended(stop, m, res) {
		return
	}
	base := s.cfg.Clock.Now()
	next := base.Add(MaintenanceInterval)
	for {
		err := w.Wait(stop.Until(next))
		if err != nil && !errors.Is(err, wait.ErrTimeout) {
			s.stopLoop(m)
			return
		}
		// The wake or the mark: either is M4, and a mark already due is
		// coalesced with it.
		if now := s.cfg.Clock.Now(); !now.Before(next) {
			next = nextMark(base, now)
		}
		res := s.pass(stop, m, func() error { return m.step(trash.PassOnM4Tick, trash.PassPassRecover) })
		if s.ended(stop, m, res) {
			return
		}
	}
}

// ended reports whether the loop returns after a pass: the stop ended (M5), or
// the generation is stopping (Quiesce), or the machine refused a step.
func (s *Service) ended(stop wait.Deadline, m *Maintenance, res PassResult) bool {
	switch {
	case errors.Is(res.Recover, ErrStopped), s.claims.Stopped():
		return true
	case stop.Err() != nil:
		s.stopLoop(m)
		return true
	case m.State() != trash.PassIdle:
		s.log.Error("trash maintenance stops", "state", string(m.State()), "recover", res.Recover, "reconcile", res.Reconcile, "expire", res.Expire)
		return true
	}
	return false
}

// stopLoop is M5: in `not_started` and `idle` the loop is `stopped`; in a
// step's state the step saw the cancelled stop and the machine stays
// (trash-maintenance-pass M5).
func (s *Service) stopLoop(m *Maintenance) {
	to := m.State()
	if to == trash.PassIdle || to == trash.PassNotStarted {
		to = trash.PassStopped
	}
	if err := m.step(trash.PassOnM5CtxDone, to); err != nil {
		s.log.Error("trash maintenance stop", "error", err)
	}
}

// nextMark is the first mark of the cadence that starts at base after now.
func nextMark(base, now time.Time) time.Time {
	next := base.Add(now.Sub(base).Truncate(MaintenanceInterval))
	for !next.After(now) {
		next = next.Add(MaintenanceInterval)
	}
	return next
}
