// Package fswatch is the one place a filesystem watch's channel lives
// (DESIGN 6.5, amendment 475): a Repository's tree is watched with
// github.com/syncthing/notify, which sends events on a channel the caller makes
// and reads, and rule `waits` allows a channel only in a package of the role
// sync. Every other package receives an event through Next, which takes a
// wait.Deadline. The package starts no goroutine, takes no context and reads no
// clock; the library's own goroutines are started at its package init and live
// for the process, as in the old server.
package fswatch

import (
	"strings"
	"sync"

	"github.com/syncthing/notify"

	"lumilio.dev/server/internal/kernel/wait"
)

// Buffer is the capacity of a watch's channel (legacy:
// server/internal/storage/scan/watcher.go:185).
const Buffer = 1024

// Event is one event of a watch. Path is the library's (absolute, below the
// root); Full is true when the channel still held Buffer events after this one
// was taken, so the library may have dropped some (legacy: watcher.go:242).
type Event struct {
	Path string
	Full bool
}

// Watch is one recursive watch of a tree on a channel of its own.
type Watch struct {
	events  chan notify.EventInfo
	stopped chan struct{}
	once    sync.Once
}

// Start begins the watch of root and everything below it (legacy:
// watcher.go:49-51). root is canonical: the caller resolved every symlink in
// it, since the library walks and reports the canonical path and the filter
// compares names with root. The start's walk asks skip about each entry, by
// its slash-separated path below root, before it lstats the entry: a skipped
// entry is never lstatted and a skipped directory gets no watch at the start
// (DESIGN 6.5, amendment 568). Its error is the library's; nothing stays
// registered after one (notify.Stop also clears the recursive watchpoint a
// failed walk left on root).
func Start(root string, skip func(rel string) bool) (*Watch, error) {
	c := make(chan notify.EventInfo, Buffer)
	if err := notify.WatchWithFilter(root+"/...", c, filter(root, skip), notify.All); err != nil {
		notify.Stop(c)
		return nil, err
	}
	return newWatch(c), nil
}

// filter is the library's doNotWatch of a watch of root: skip of the path of
// name below root, and false for root itself and for a name not below it.
func filter(root string, skip func(rel string) bool) func(name string) bool {
	prefix := root
	if !strings.HasSuffix(prefix, "/") {
		prefix += "/"
	}
	return func(name string) bool {
		rel, ok := strings.CutPrefix(name, prefix)
		if !ok || rel == "" {
			return false
		}
		return skip(rel)
	}
}

func newWatch(c chan notify.EventInfo) *Watch {
	return &Watch{events: c, stopped: make(chan struct{})}
}

// Next answers the oldest buffered event, waiting for one until dl ends. After
// Stop it answers wait.ErrClosed at once; otherwise an event already buffered
// is answered even when dl has ended; otherwise dl's typed answer
// (wait.ErrTimeout, wait.ErrCancelled).
func (w *Watch) Next(dl wait.Deadline) (Event, error) {
	select {
	case <-w.stopped:
		return Event{}, wait.ErrClosed
	default:
	}
	select {
	case ei := <-w.events:
		return w.event(ei), nil
	default:
	}
	ctx, cancel := dl.Context()
	defer cancel()
	select {
	case ei := <-w.events:
		return w.event(ei), nil
	case <-w.stopped:
		return Event{}, wait.ErrClosed
	case <-ctx.Done():
		if err := dl.Err(); err != nil {
			return Event{}, err
		}
		return Event{}, wait.ErrTimeout
	}
}

func (w *Watch) event(ei notify.EventInfo) Event {
	return Event{Path: ei.Path(), Full: len(w.events) == Buffer}
}

// Stop ends the watch. It is idempotent and safe from any goroutine.
func (w *Watch) Stop() {
	w.once.Do(func() {
		notify.Stop(w.events)
		close(w.stopped)
	})
}
