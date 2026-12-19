package ops

import (
	"errors"
	"time"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/storage"
)

// The periods of the two loops of step 8 (DESIGN 8.2; legacy: app/app.go
// startStorageReconciler, monitorRepositoryCapacity).
const (
	// ReconcileInterval is the storage-reconciler's: the portable correctness
	// backstop of mount notifications that are platform-specific and lossy.
	ReconcileInterval = time.Minute
	// CapacityInterval is the capacity-monitor's.
	CapacityInterval = 30 * time.Second
)

// every runs pass, then waits interval on a signal nobody notifies (a timer),
// until the generation's stop ends. A failed pass is logged and the loop goes on.
func (s *Service) every(stop wait.Deadline, name string, interval time.Duration, pass func(dl wait.Deadline) error) {
	var tick wait.Signal
	w := tick.Waiter()
	for {
		if err := pass(stop.Within(wait.Quiesce)); err != nil && stop.Err() == nil {
			s.log.Warn("storage loop pass failed", "loop", name, "error", err)
		}
		if err := w.Wait(stop.Until(s.cfg.Clock.Now().Add(interval))); !errors.Is(err, wait.ErrTimeout) {
			return
		}
	}
}

// RunReconciler is the `storage-reconciler` loop (1 minute): reachability facts
// stay current even when nobody has the Storage page open, and a journal row
// whose command is gone is recovered in the live process (amendment 046).
func (s *Service) RunReconciler(stop wait.Deadline) {
	s.every(stop, "storage-reconciler", ReconcileInterval, s.Reconcile)
}

// RunCapacityMonitor is the `capacity-monitor` loop.
func (s *Service) RunCapacityMonitor(stop wait.Deadline) {
	s.every(stop, "capacity-monitor", CapacityInterval, s.CapacityPass)
}

// CapacityPass is one pass of the capacity monitor: an active Repository whose
// directory is not writable or whose space crossed the reserve is paused
// (`low_space`), and a pause for low space is lifted when space is known and
// back; it never resumes a pause that is not low_space, since a pause may be an
// administrator's or a lifecycle gate (legacy: ReconcileRepositoryCapacity;
// storage.DecideCapacityPass).
func (s *Service) CapacityPass(dl wait.Deadline) error {
	repos, err := s.cfg.Catalog.Repositories(nil, dl)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range repos {
		if r.Reachability != storage.ReachActive {
			continue
		}
		info := hostfs.InspectPath(r.Path)
		act := storage.DecideCapacityPass(r.Activity, storage.PathInfo{
			Writable: info.Writable, CapacityKnown: info.CapacityKnown, TotalBytes: info.TotalBytes, AvailableBytes: info.AvailableBytes,
		})
		switch act {
		case storage.CapacityPause:
			_, err = s.cfg.Catalog.PauseLowSpace(Background, dl, r.ID)
		case storage.CapacityResume:
			_, err = s.cfg.Catalog.ResumeLowSpace(Background, dl, r.ID)
		case storage.CapacityLeave:
			continue
		}
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// SettleActivity is startup step 6 for Repositories: every held activity is
// stale at start (the holder registry is empty), so scanning, importing and
// processing rows go back to idle (`repository-activity` crash-restart).
func (s *Service) SettleActivity(dl wait.Deadline) error {
	n, err := s.cfg.Catalog.ResetHeld(Background, dl)
	if err != nil {
		return err
	}
	if n > 0 {
		s.log.Info("repository activity reset at start", "repositories", n)
	}
	return nil
}
