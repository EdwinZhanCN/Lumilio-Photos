package fswatch

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/syncthing/notify"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

var epoch = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

type info string

func (i info) Event() notify.Event { return notify.Create }
func (i info) Path() string        { return string(i) }
func (i info) Sys() any            { return nil }

func fixture(buffered ...string) (*Watch, chan notify.EventInfo) {
	c := make(chan notify.EventInfo, Buffer)
	for _, p := range buffered {
		c <- info(p)
	}
	return newWatch(c), c
}

func TestABufferedEventIsAnsweredEvenWhenTheDeadlineEnded(t *testing.T) {
	w, _ := fixture("/r/a.jpg")
	var ended wait.Deadline // the zero Deadline has already passed
	ev, err := w.Next(ended)
	if err != nil || ev.Path != "/r/a.jpg" || ev.Full {
		t.Fatalf("event = %+v, %v", ev, err)
	}
	if _, err := w.Next(ended); !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("an empty watch with an ended deadline = %v, want a timeout", err)
	}
}

// A receive from a channel of Buffer slots leaves it full only when the library
// sent another event between the receive and the length read: the event taken
// then may have been followed by dropped ones (legacy: watcher.go:242).
func TestFullIsTrueExactlyWhenTheChannelStillHoldsBufferEvents(t *testing.T) {
	w, c := fixture()
	for i := range Buffer - 1 {
		c <- info("/r/x")
		if got := w.event(info("/r/y")); got.Full {
			t.Fatalf("Full with %d buffered", i+1)
		}
	}
	c <- info("/r/x")
	if len(c) != Buffer {
		t.Fatalf("buffered = %d", len(c))
	}
	if got := w.event(info("/r/y")); !got.Full || got.Path != "/r/y" {
		t.Fatalf("event with a full channel = %+v", got)
	}
	// Taking one through Next leaves Buffer-1: not full.
	var ended wait.Deadline
	if ev, err := w.Next(ended); err != nil || ev.Full {
		t.Fatalf("event = %+v, %v", ev, err)
	}
}

func TestAnEmptyWatchEndsWithTheDeadlinesAnswer(t *testing.T) {
	clk := clock.NewFake(epoch)
	w, _ := fixture()

	type answer struct {
		ev  Event
		err error
	}
	got := make(chan answer, 1)
	dl := wait.Quiesce.Start(clk)
	go func() { ev, err := w.Next(dl); got <- answer{ev, err} }()
	clk.BlockUntil(1)
	clk.Advance(time.Hour * 24)
	if a := <-got; !errors.Is(a.err, wait.ErrTimeout) {
		t.Fatalf("answer = %+v, want a timeout", a)
	}

	child, cancel := wait.Quiesce.Start(clk).WithCancel()
	go func() { ev, err := w.Next(child); got <- answer{ev, err} }()
	clk.BlockUntil(1)
	cancel()
	if a := <-got; !errors.Is(a.err, wait.ErrCancelled) {
		t.Fatalf("answer = %+v, want cancelled", a)
	}
}

func TestStopEndsEveryNextEvenWithEventsBufferedAndIsIdempotent(t *testing.T) {
	clk := clock.NewFake(epoch)
	w, _ := fixture("/r/a.jpg")
	w.Stop()
	w.Stop()
	if _, err := w.Next(wait.Quiesce.Start(clk)); !errors.Is(err, wait.ErrClosed) {
		t.Fatalf("next after stop = %v", err)
	}
}

func TestStopWakesAWaitingNext(t *testing.T) {
	clk := clock.NewFake(epoch)
	w, _ := fixture()
	got := make(chan error, 1)
	dl := wait.Quiesce.Start(clk)
	go func() { _, err := w.Next(dl); got <- err }()
	clk.BlockUntil(1)
	w.Stop()
	if err := <-got; !errors.Is(err, wait.ErrClosed) {
		t.Fatalf("next = %v", err)
	}
}

// The start's filter hands skip the slash path of a name below root and never
// skips root itself or a name outside it (amendment 568).
func TestTheFilterAsksSkipAboutThePathBelowRootOnly(t *testing.T) {
	for _, root := range []string{"/r/repo", "/"} {
		var asked []string
		f := filter(root, func(rel string) bool { asked = append(asked, rel); return true })
		below := strings.TrimSuffix(root, "/") + "/inbox/a.jpg"
		if !f(below) {
			t.Fatalf("%s: %q not skipped", root, below)
		}
		if len(asked) != 1 || asked[0] != "inbox/a.jpg" {
			t.Fatalf("%s: skip was asked %q, want [inbox/a.jpg]", root, asked)
		}
		asked = nil
		if f(root) {
			t.Fatalf("root %q skipped", root)
		}
		if root != "/" {
			for _, name := range []string{root + "/", "/r/repository/a.jpg", "/r/repo-old/a.jpg", "/r", "/other/inbox/a.jpg", "r/repo/a.jpg"} {
				if f(name) {
					t.Fatalf("%s: %q outside root skipped", root, name)
				}
			}
		}
		if len(asked) != 0 {
			t.Fatalf("%s: skip was asked %q about root or a name outside it", root, asked)
		}
	}
	keep := filter("/r/repo", func(rel string) bool { return rel == ".lumilio" })
	if !keep("/r/repo/.lumilio") || keep("/r/repo/inbox") {
		t.Fatal("the filter does not answer skip's verdict")
	}
}
