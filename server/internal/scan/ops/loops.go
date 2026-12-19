package ops

import (
	"errors"
	"path/filepath"
	"time"

	"lumilio.dev/server/internal/kernel/fswatch"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/storage"
)

// ticks waits for the next tick of a loop: one interval from now, or the
// signal when it has one. It reports false when the generation is stopping.
func ticks(w *wait.Waiter, stop wait.Deadline, at time.Time) bool {
	err := w.Wait(stop.Until(at))
	return err == nil || errors.Is(err, wait.ErrTimeout)
}

// RunPeriodic is the `scan-periodic` loop (legacy: app/repository_verifier.go):
// an authoritative sweep at startup and on every tick of the interval, each
// delay drawn from 3/4 to 5/4 of it so Repositories do not scan in lockstep. A
// failed sweep is logged and the next tick retries; the full scan is the
// authority, with no help from the watcher (INV-40).
func (s *Service) RunPeriodic(stop wait.Deadline) {
	var tick wait.Signal
	w := tick.Waiter()
	draw := drawer(uint64(s.cfg.Clock.Now().UnixNano()))
	for stop.Err() == nil {
		if err := s.RequestAllPeriodic(stop.Within(wait.Quiesce)); err != nil && stop.Err() == nil {
			s.log.Warn("periodic authoritative repository verification failed", "error", err)
		}
		if !ticks(w, stop, s.cfg.Clock.Now().Add(PeriodicDelay(s.cfg.Interval, draw))) {
			return
		}
	}
}

// RunInitialRetry is the `initial-scan-retry` loop: it hands the initial scan
// of every registered Repository that has none to the scan queue, at start and
// then at most a minute after the last pass. The pass runs again at every
// commit of the catalog, so a Repository just opened is scanned at once, as the
// old open queued its scan itself.
func (s *Service) RunInitialRetry(stop wait.Deadline) {
	var tick wait.Signal
	signal := &tick
	if s.cfg.Changed != nil {
		signal = s.cfg.Changed
	}
	w := signal.Waiter()
	for stop.Err() == nil {
		if err := s.RetryInitialScans(stop.Within(wait.Quiesce)); err != nil && stop.Err() == nil {
			s.log.Warn("failed to retry pending initial repository scans", "error", err)
		}
		if !ticks(w, stop, s.cfg.Clock.Now().Add(RetryInterval)) {
			return
		}
	}
}

// ---- the watcher ----

// The watcher's reconcile and the backoff of a watch that cannot start (legacy:
// scan/watcher.go withDefaults, :76-84).
const (
	WatchReconcile = time.Minute
	WatchRetryMin  = 5 * time.Second
	WatchRetryMax  = 10 * time.Minute
)

// Stream is what a scan-watch goroutine uses of a *fswatch.Watch.
type Stream interface {
	Next(dl wait.Deadline) (fswatch.Event, error)
	Stop()
}

var _ Stream = (*fswatch.Watch)(nil)

// StartWatch is the real Watch of a Repository's root (DESIGN 8.2 "The
// watcher" step 1, amendment 568): the root resolved to its canonical path,
// whose error is the start's (a root that vanished or cannot be resolved is a
// failed start), watched with the start's walk skipping every reserved name,
// the predicate WatchedRelative drops events by. A reserved entry that vanishes
// mid-walk (the capacity monitor's probes, private atomic writes, upload
// chunks) cannot fail the start; any other failure is a failed start, tried
// again only by the watcher's backoff.
func StartWatch(root string) (Stream, error) {
	return startWatch(root, repofs.IsReserved)
}

// startWatch is StartWatch with the walk's predicate handed in, so a test can
// make the race of amendment 568 a certainty. A failed start answers (nil,
// err), never a nil *fswatch.Watch inside a Stream.
func startWatch(root string, skip func(rel string) bool) (Stream, error) {
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	w, err := fswatch.Start(canonical, skip)
	if err != nil {
		return nil, err
	}
	return w, nil
}

// watching is the watch of one Repository: the path it was started at and the
// cancel function of its goroutine's deadline.
type watching struct {
	path   string
	cancel func()
}

// RunWatcher is the `scan-watcher` loop (legacy: scan/watcher.go Run, :117-178;
// DESIGN 8.2 "The watcher", amendment 475): at its start and then every
// WatchReconcile it wants one watch of each Repository that is `active`, at its
// row's path, cancels a watch no longer wanted or at another path, and starts a
// `scan-watch` goroutine of the generation's group for each wanted one without
// a watch. It does not wait for a cancelled watch to return (the group's join
// does). Events only shorten latency; the periodic full scan is the authority
// (INV-40). With no Watch or no Go it returns at once.
func (s *Service) RunWatcher(stop wait.Deadline) {
	if s.cfg.Watch == nil || s.cfg.Go == nil {
		return
	}
	var tick wait.Signal
	w := tick.Waiter()
	watches := map[id.ID]watching{}
	defer func() {
		for _, x := range watches {
			x.cancel()
		}
	}()
	for stop.Err() == nil {
		s.reconcileWatches(stop, watches)
		if !ticks(w, stop, s.cfg.Clock.Now().Add(WatchReconcile)) {
			return
		}
	}
}

func (s *Service) reconcileWatches(stop wait.Deadline, watches map[id.ID]watching) {
	repos, err := s.cfg.Catalog.Repositories(nil, stop.Within(wait.ReadSnapshot))
	if err != nil {
		// The watches stay as they are (legacy: watcher.go:134-140).
		if stop.Err() == nil {
			s.log.Warn("list repositories to watch", "error", err)
		}
		return
	}
	wanted := map[id.ID]string{}
	for _, r := range repos {
		if r.Reachability == storage.ReachActive {
			wanted[r.ID] = r.Path
		}
	}
	for rid, w := range watches {
		if path, ok := wanted[rid]; !ok || path != w.path {
			w.cancel()
			delete(watches, rid)
		}
	}
	for _, r := range repos {
		path, ok := wanted[r.ID]
		if _, has := watches[r.ID]; !ok || has {
			continue
		}
		dl, cancel := stop.WithCancel()
		watches[r.ID] = watching{path: path, cancel: cancel}
		rid := r.ID
		s.cfg.Go("scan-watch", func(wait.Deadline) { s.watch(dl, rid, path) })
	}
}

// watch is one `scan-watch` goroutine (legacy: watchRepository, :180-202): it
// starts the watch, and a start that fails requests a full scan at once and is
// tried again after a doubling wait, until dl ends.
func (s *Service) watch(dl wait.Deadline, rid id.ID, root string) {
	var tick wait.Signal
	w := tick.Waiter()
	retry := WatchRetryMin
	for dl.Err() == nil {
		stream, err := s.cfg.Watch(root)
		if err == nil {
			s.aggregate(dl, rid, root, stream)
			return
		}
		if dl.Err() != nil {
			return
		}
		s.log.Warn("repository watch failed; scheduling a full scan", "repository", rid.String(), "path", root, "error", err)
		s.requestWatched(dl, rid, "")
		if !ticks(w, dl, s.cfg.Clock.Now().Add(retry)) {
			return
		}
		retry = min(2*retry, WatchRetryMax)
	}
}

// aggregate owns the batch of one watch (legacy: aggregate, :204-255): the
// first event opens it and WatchDelay later one scan of the smallest subtree
// that covers its directories is requested, of the whole Repository when it grew
// past WatchFullScanEvents or the library may have dropped events. It stops the
// stream when dl ends.
func (s *Service) aggregate(dl wait.Deadline, rid id.ID, root string, stream Stream) {
	defer stream.Stop()
	var (
		batch Batch
		due   time.Time
	)
	for {
		d := dl
		if !due.IsZero() {
			d = dl.Until(due)
		}
		ev, err := stream.Next(d)
		switch {
		case err == nil:
			relative, ok := WatchedRelative(root, ev.Path)
			if !ok {
				continue
			}
			if ev.Full {
				batch.Overflow()
			} else {
				batch.Add(relative)
			}
			if due.IsZero() {
				due = s.cfg.Clock.Now().Add(WatchDelay)
			}
		case errors.Is(err, wait.ErrTimeout) && dl.Err() == nil && !due.IsZero():
			s.requestWatched(dl, rid, batch.Scope())
			batch, due = Batch{}, time.Time{}
		default:
			return
		}
	}
}

// requestWatched queues the scan of a batch on the background lane. A Repository
// that went between the list and the batch, and an error once dl ended, are not
// logged; any other is logged and not retried (legacy: requestScan, :257-264).
func (s *Service) requestWatched(dl wait.Deadline, rid id.ID, scope string) {
	_, err := s.RequestScan(dl.Within(wait.WriteBackground), rid, scan.TriggerWatcher, scope, "")
	if err != nil && dl.Err() == nil && !errors.Is(err, scan.ErrRepositoryGone) {
		s.log.Warn("request watcher scan", "repository", rid.String(), "error", err)
	}
}
