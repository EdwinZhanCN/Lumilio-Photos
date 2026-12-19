package ops_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/fswatch"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/ops"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// barrier is a path the fake stream consumes itself: when the aggregator calls
// Next again after it, everything sent before it has been handled.
const barrier = "\x00barrier"

// fakeStream is a watch whose events a test sends.
type fakeStream struct {
	q       *wait.Queue[fswatch.Event]
	reached wait.Signal
	waiter  *wait.Waiter
	synced  bool // only the goroutine that calls Next touches it
	stopped *wait.Gate
}

func newFakeStream() *fakeStream {
	f := &fakeStream{q: wait.NewQueue[fswatch.Event](2048), stopped: wait.NewGate()}
	f.waiter = f.reached.Waiter()
	return f
}

func (f *fakeStream) Next(dl wait.Deadline) (fswatch.Event, error) {
	for {
		if f.synced {
			f.synced = false
			f.reached.Notify()
		}
		ev, err := f.q.Take(dl)
		if err == nil && ev.Path == barrier {
			f.synced = true
			// A deadline that ended while the barrier was taken is the
			// aggregator's to handle first; it notifies at its next call.
			if err := dl.Err(); err != nil {
				return fswatch.Event{}, err
			}
			continue
		}
		return ev, err
	}
}

func (f *fakeStream) Stop() { f.stopped.Open(); f.q.Close() }

type watchCall struct {
	root   string
	at     time.Time
	stream *fakeStream
}

// listing is the Catalog whose list of Repositories a test sets; a Repository
// is wanted when it is `active`.
type listing struct {
	ops.Catalog
	repos func() []storagestore.Repo
}

func (l *listing) Repositories(r *catalog.Reader, dl wait.Deadline) ([]storagestore.Repo, error) {
	if l.repos != nil {
		return l.repos(), nil
	}
	return l.Catalog.Repositories(r, dl)
}

// watchRig is a rig whose watcher watches through fake streams, and starts its
// goroutines on a group of its own.
type watchRig struct {
	*rig
	group *run.Group
	calls *wait.Queue[watchCall]
	list  *listing
	// fail makes the next Watch calls fail while it is set.
	fail bool
}

func newWatchRig(t *testing.T) *watchRig {
	t.Helper()
	w := &watchRig{calls: wait.NewQueue[watchCall](64)}
	w.rig = newRig(t, func(c *ops.Config) {
		w.list = &listing{Catalog: c.Catalog}
		c.Catalog = w.list
		c.Watch = func(root string) (ops.Stream, error) {
			call := watchCall{root: root, at: w.clk.Now()}
			if w.fail {
				w.calls.TryPut(call)
				return nil, os.ErrPermission
			}
			call.stream = newFakeStream()
			w.calls.TryPut(call)
			return call.stream, nil
		}
		c.Go = func(name string, f func(wait.Deadline)) { w.group.Go(name, f) }
	})
	w.group = run.NewGroup(w.clk)
	t.Cleanup(func() {
		w.group.Stop()
		_, _ = w.group.Wait(wait.Shutdown.Start(w.clk))
	})
	return w
}

func (w *watchRig) take() watchCall {
	w.t.Helper()
	call, err := w.calls.Take(w.dl())
	if err != nil {
		w.t.Fatal(err)
	}
	return call
}

// flush returns once the stream's goroutine has handled everything sent so far
// and waits for its next event.
func (w *watchRig) flush(s *fakeStream) {
	w.t.Helper()
	if err := s.q.Put(w.dl(), fswatch.Event{Path: barrier}); err != nil {
		w.t.Fatal(err)
	}
	if err := s.waiter.Wait(w.dl()); err != nil {
		w.t.Fatal(err)
	}
}

// start runs the loop and returns the stream of the Repository's watch, its
// goroutine already waiting for events.
func (w *watchRig) start() (*fakeStream, string) {
	w.t.Helper()
	w.group.Go("scan-watcher", w.svc.RunWatcher)
	call := w.take()
	w.flush(call.stream)
	// The loop's tick and the stream's wait are armed.
	w.clk.BlockUntil(2)
	return call.stream, call.root
}

func (w *watchRig) send(s *fakeStream, paths ...string) {
	w.t.Helper()
	for _, p := range paths {
		if err := s.q.Put(w.dl(), fswatch.Event{Path: p}); err != nil {
			w.t.Fatal(err)
		}
	}
}

func (w *watchRig) scans() []scan.Scan {
	w.t.Helper()
	list, err := w.cat.List(nil, w.dl(), w.repo, 20, 0)
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// onlyScan is the one scan the watcher requested.
func (w *watchRig) onlyScan(scope string) {
	w.t.Helper()
	got := w.scans()
	if len(got) != 1 || got[0].Trigger != scan.TriggerWatcher || got[0].Scope != scope || got[0].State != scan.ScanQueued {
		w.t.Fatalf("scans = %+v, want one queued watcher scan of %q", got, scope)
	}
}

func TestWatcherRequestsOneScanOfTheCommonAncestorOnceTheDelayPassed(t *testing.T) {
	w := newWatchRig(t)
	s, root := w.start()
	w.send(s, root+"/a/b/x.jpg", root+"/a/c/y.jpg")
	w.flush(s)
	w.clk.Advance(ops.WatchDelay - time.Nanosecond)
	w.flush(s)
	if got := w.scans(); len(got) != 0 {
		t.Fatalf("a scan before the delay: %+v", got)
	}
	w.clk.Advance(time.Nanosecond)
	w.flush(s)
	w.onlyScan("a")
	if got := w.scans()[0]; got.RequestedBy != "" {
		t.Fatalf("a hint has no requester: %+v", got)
	}
}

func TestWatcherIgnoresWhatLumilioOwnsAndWhatIsOutsideTheRoot(t *testing.T) {
	w := newWatchRig(t)
	s, root := w.start()
	w.send(s, root+"/.lumilio/trash/files/x.jpg", filepath.Join(filepath.Dir(root), "elsewhere", "y.jpg"), root)
	w.flush(s)
	w.clk.Advance(2 * ops.WatchDelay)
	w.flush(s)
	if got := w.scans(); len(got) != 0 {
		t.Fatalf("a scan for events that are not the tree's: %+v", got)
	}
}

func TestWatcherAFullEventAndTooManyEventsRequestTheWholeRepository(t *testing.T) {
	w := newWatchRig(t)
	s, root := w.start()
	if err := s.q.Put(w.dl(), fswatch.Event{Path: root + "/a/x.jpg", Full: true}); err != nil {
		t.Fatal(err)
	}
	w.flush(s)
	w.clk.Advance(ops.WatchDelay)
	w.flush(s)
	w.onlyScan("")

	// Finish that scan, then drive one batch past the limit.
	if _, err := w.cat.Cancel(w.dl(), w.repo, w.scans()[0].ID); err != nil {
		t.Fatal(err)
	}
	for i := range ops.WatchFullScanEvents + 1 {
		w.send(s, root+"/d"+string(rune('a'+i%26))+"/"+string(rune('a'+i/26%26))+"/f.jpg")
	}
	w.flush(s)
	w.clk.Advance(ops.WatchDelay)
	w.flush(s)
	got := w.scans()
	if len(got) != 2 || got[0].Scope != "" || got[0].Trigger != scan.TriggerWatcher || got[0].State != scan.ScanQueued {
		t.Fatalf("scans = %+v", got)
	}
}

// A watch that cannot start requests a full scan at once and is tried again
// after 5 s, then twice as long each time and never more than 10 min apart
// (INV-40; legacy: watcher.go:182-202).
func TestWatcherARefusedWatchRequestsAFullScanAndRetriesWithBackoff(t *testing.T) {
	w := newWatchRig(t)
	w.fail = true
	w.group.Go("scan-watcher", w.svc.RunWatcher)
	first := w.take()
	w.clk.BlockUntil(2) // the loop's tick and the retry wait
	w.onlyScan("")
	at := first.at
	for _, gap := range []time.Duration{5 * time.Second, 10 * time.Second, 20 * time.Second, 40 * time.Second, 80 * time.Second,
		160 * time.Second, 320 * time.Second, ops.WatchRetryMax, ops.WatchRetryMax} {
		w.clk.Advance(gap)
		next := w.take()
		if got := next.at.Sub(at); got != gap {
			t.Fatalf("retried after %v, want %v", got, gap)
		}
		at = next.at
		w.clk.BlockUntil(2)
	}
	// The scans coalesce: one queued full scan, however many failures.
	w.onlyScan("")
}

func TestWatcherStopsTheWatchOfARepositoryThatIsNotActive(t *testing.T) {
	w := newWatchRig(t)
	stamped, err := w.cat.Repository(nil, access.Stamper{}, w.dl(), w.repo)
	repo := stamped.Value
	if err != nil || !repo.Found {
		t.Fatalf("repository = %+v, %v", repo, err)
	}
	s, _ := w.start()
	offline := repo.Repo
	offline.Reachability = storage.ReachOffline
	w.list.repos = func() []storagestore.Repo { return []storagestore.Repo{offline} }
	w.clk.Advance(ops.WatchReconcile)
	if err := s.stopped.Wait(w.dl()); err != nil {
		t.Fatal(err)
	}
}

func TestWatcherWatchesTheNewPathOfARepositoryThatMoved(t *testing.T) {
	w := newWatchRig(t)
	stamped, err := w.cat.Repository(nil, access.Stamper{}, w.dl(), w.repo)
	repo := stamped.Value
	if err != nil || !repo.Found {
		t.Fatalf("repository = %+v, %v", repo, err)
	}
	s, root := w.start()
	moved := repo.Repo
	moved.Path = root + "-moved"
	w.list.repos = func() []storagestore.Repo { return []storagestore.Repo{moved} }
	w.clk.Advance(ops.WatchReconcile)
	if err := s.stopped.Wait(w.dl()); err != nil {
		t.Fatal(err)
	}
	if call := w.take(); call.root != moved.Path {
		t.Fatalf("watched %q, want %q", call.root, moved.Path)
	}
}

func TestWatcherStopsEveryStreamWhenTheLoopStopsAndTheGroupJoins(t *testing.T) {
	w := newWatchRig(t)
	s, _ := w.start()
	w.group.Stop()
	if _, err := w.group.Wait(w.dl()); err != nil {
		t.Fatalf("the group does not join: %v", err)
	}
	if !s.stopped.IsOpen() {
		t.Fatal("the stream was not stopped")
	}
}

func TestWatcherWithNoWatchReturnsAtOnce(t *testing.T) {
	r := newRig(t)
	r.svc.RunWatcher(r.dl())
}

// The real watch of a directory delivers the path of a file created in it.
func TestRealWatchDeliversAnEventOfAFileCreatedInTheTree(t *testing.T) {
	r := newRig(t)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w, err := ops.StartWatch(root)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Stop()
	file := filepath.Join(root, "new.jpg")
	if err := os.WriteFile(file, []byte("bytes"), 0o644); err != nil {
		t.Fatal(err)
	}
	for {
		ev, err := w.Next(r.dl())
		if err != nil {
			t.Fatal(err)
		}
		if ev.Path == file {
			return
		}
	}
}
