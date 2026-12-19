package run

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

var epoch = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func TestEmptyGroupIsJoined(t *testing.T) {
	c := clock.NewFake(epoch)
	g := NewGroup(c)
	j, err := g.Wait(wait.TryOnly.Start(c))
	if err != nil || j.IsZero() {
		t.Fatalf("%v %v", j, err)
	}
	if !(Joined{}).IsZero() {
		t.Fatal("the zero Joined proves nothing")
	}
}

func TestStopEndsEveryGoFunctionAndWaitJoins(t *testing.T) {
	c := clock.NewFake(epoch)
	g := NewGroup(c)
	gate := wait.NewGate() // never opened
	results := wait.NewQueue[error](4)
	for _, name := range []string{"a", "b"} {
		g.Go(name, func(stop wait.Deadline) {
			results.TryPut(gate.Wait(stop))
		})
	}
	c.BlockUntil(2)
	g.Stop()
	j, err := g.Wait(wait.Shutdown.Start(c))
	if err != nil || j.IsZero() {
		t.Fatalf("%v %v", j, err)
	}
	for i := 0; i < 2; i++ {
		if e, _ := results.Take(wait.TryOnly.Start(c)); !errors.Is(e, wait.ErrCancelled) {
			t.Fatalf("stop answered %v", e)
		}
	}
	if len(g.Running()) != 0 || g.Errors() != nil {
		t.Fatal("nothing should be left")
	}
}

func TestPanicBecomesAnErrorAndStillCounts(t *testing.T) {
	c := clock.NewFake(epoch)
	g := NewGroup(c)
	g.Go("boom", func(wait.Deadline) { panic("kaput") })
	j, err := g.Wait(wait.Shutdown.Start(c))
	if err != nil || j.IsZero() {
		t.Fatalf("%v %v", j, err)
	}
	if e := g.Errors(); e == nil {
		t.Fatal("panic not recorded")
	}
}

func TestAttachCountsUntilDoneAndDoneIsIdempotent(t *testing.T) {
	c := clock.NewFake(epoch)
	g := NewGroup(c)
	d1 := g.Attach("req")
	d2 := g.Attach("req")
	d1()
	d1() // must not uncount the second
	if got := g.Running(); len(got) != 1 || got[0] != "req" {
		t.Fatalf("Running = %v", got)
	}
	if j, err := g.Wait(wait.TryOnly.Start(c)); !j.IsZero() || !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("joined with a request in flight: %v %v", j, err)
	}
	d2()
	if j, err := g.Wait(wait.TryOnly.Start(c)); j.IsZero() || err != nil {
		t.Fatalf("%v %v", j, err)
	}
}

func TestWaitTimesOutOnFakeTimeWithoutAProof(t *testing.T) {
	c := clock.NewFake(epoch)
	g := NewGroup(c)
	done := g.Attach("slow")
	type res struct {
		j   Joined
		err error
	}
	ch := make(chan res, 1)
	go func() { j, err := g.Wait(wait.Shutdown.Start(c)); ch <- res{j, err} }()
	c.BlockUntil(1)
	c.Advance(10 * time.Second)
	if r := <-ch; !r.j.IsZero() || !errors.Is(r.err, wait.ErrTimeout) {
		t.Fatalf("%v %v", r.j, r.err)
	}
	if got := g.Running(); len(got) != 1 || got[0] != "slow" {
		t.Fatalf("the join must name what did not return: %v", got)
	}
	// the same group joins later, once it has returned
	go func() { j, err := g.Wait(wait.Shutdown.Start(c)); ch <- res{j, err} }()
	c.BlockUntil(1)
	done()
	if r := <-ch; r.j.IsZero() || r.err != nil {
		t.Fatalf("%v %v", r.j, r.err)
	}
}
