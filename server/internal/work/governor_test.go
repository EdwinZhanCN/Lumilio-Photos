package work

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

type spyWaker struct{ n atomic.Int64 }

func (s *spyWaker) Notify() { s.n.Add(1) }

func testBudget(cpu int64, maxWait int) states.Budget {
	return states.Budget{
		Capacity:     states.Resources{CPU: cpu, DiskIO: 1, MemoryBytes: 1 << 30},
		MacroWorkers: 2, MaxWaiting: maxWait, Tools: states.ToolSession{Threads: 1},
	}
}

func cpu(n int64) Demand {
	return Demand{Class: states.ClassBackground, Resources: states.Resources{CPU: n}}
}

type acq struct {
	rel Release
	err error
}

type govRig struct {
	t     *testing.T
	fk    *clock.Fake
	g     *Governor
	group *run.Group
	out   *wait.Queue[acq]
	freed *spyWaker
}

func newGovRig(t *testing.T, b states.Budget) *govRig {
	t.Helper()
	fk := clock.NewFake(epoch)
	freed := &spyWaker{}
	g, err := NewGovernor(fk, b, freed)
	if err != nil {
		t.Fatal(err)
	}
	return &govRig{t: t, fk: fk, g: g, group: run.NewGroup(fk), out: wait.NewQueue[acq](16), freed: freed}
}

func (r *govRig) dl() wait.Deadline { return wait.Quiesce.Start(r.fk) }

// acquireAsync starts an Acquire on the group and returns once its goroutine
// is parked on a timer (n timers armed in all).
func (r *govRig) acquireAsync(d Demand, armed int) {
	r.t.Helper()
	dl := r.dl()
	r.group.Go("acquire", func(wait.Deadline) {
		rel, err := r.g.Acquire(dl, d)
		r.out.TryPut(acq{rel, err})
	})
	r.fk.BlockUntil(armed)
}

func (r *govRig) result() acq {
	r.t.Helper()
	a, err := r.out.Take(r.dl())
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

func (r *govRig) join() {
	r.t.Helper()
	if j, err := r.group.Wait(r.dl()); err != nil || j.IsZero() {
		r.t.Fatalf("join: %v", err)
	}
}

func (r *govRig) clean() {
	r.t.Helper()
	if v := r.g.Snapshot().Violations; v != 0 {
		r.t.Fatalf("table violations: %d", v)
	}
}

func TestAcquireFastPathAndIdempotentRelease(t *testing.T) {
	r := newGovRig(t, testBudget(2, 4))
	rel, err := r.g.Acquire(r.dl(), cpu(1))
	if err != nil {
		t.Fatal(err)
	}
	s := r.g.Snapshot()
	if s.InUse.CPU != 1 || s.Admitted != 1 || s.Waiting != 0 {
		t.Fatalf("%+v", s)
	}
	rel()
	rel() // a second call is a no-op
	if s := r.g.Snapshot(); s.InUse.CPU != 0 || s.Admitted != 1 {
		t.Fatalf("%+v", s)
	}
	if r.freed.n.Load() != 1 {
		t.Fatalf("capacity freed notified %d times, want once", r.freed.n.Load())
	}
	r.clean()
}

func TestWaiterIsAdmittedByARelease(t *testing.T) {
	r := newGovRig(t, testBudget(1, 4))
	a, err := r.g.Acquire(r.dl(), cpu(1))
	if err != nil {
		t.Fatal(err)
	}
	r.acquireAsync(cpu(1), 1)
	if s := r.g.Snapshot(); s.Waiting != 1 || s.PeakWaiting != 1 || s.WaitingResources.CPU != 1 {
		t.Fatalf("%+v", s)
	}
	r.fk.Advance(3 * time.Second)
	a()
	b := r.result()
	if b.err != nil {
		t.Fatal(b.err)
	}
	s := r.g.Snapshot()
	if s.InUse.CPU != 1 || s.Waiting != 0 || s.Admitted != 2 || s.Wait.Count != 1 || s.Wait.Total != 3*time.Second ||
		s.WaitByResource[0].Count != 1 || s.WaitByResource[1].Count != 0 {
		t.Fatalf("%+v", s)
	}
	b.rel()
	r.join()
	if s := r.g.Snapshot(); s.InUse.CPU != 0 {
		t.Fatalf("%+v", s)
	}
	r.clean()
}

func TestWaiterWhoseDeadlinePassesLeavesTheQueue(t *testing.T) {
	r := newGovRig(t, testBudget(1, 4))
	a, _ := r.g.Acquire(r.dl(), cpu(1))
	r.acquireAsync(cpu(1), 1)
	r.fk.Advance(16 * time.Minute)
	b := r.result()
	if !errors.Is(b.err, wait.ErrTimeout) || b.rel != nil {
		t.Fatalf("%+v", b)
	}
	s := r.g.Snapshot()
	if s.Waiting != 0 || s.Canceled != 1 || s.InUse.CPU != 1 {
		t.Fatalf("%+v", s)
	}
	a()
	if s := r.g.Snapshot(); s.InUse.CPU != 0 || s.Admitted != 1 {
		t.Fatalf("a cancelled waiter is never admitted: %+v", s)
	}
	r.join()
	r.clean()
}

func TestDeadlineAlreadyPastIsCountedNotQueued(t *testing.T) {
	r := newGovRig(t, testBudget(1, 4))
	_, err := r.g.Acquire(wait.TryOnly.Start(r.fk), cpu(1))
	if !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("%v", err)
	}
	if s := r.g.Snapshot(); s.Canceled != 1 || s.Waiting != 0 || s.InUse.CPU != 0 {
		t.Fatalf("%+v", s)
	}
	r.clean()
}

func TestAdmissionRacingACancelIsReleased(t *testing.T) {
	// A waiter that was admitted at the instant its deadline passed gives its
	// resources back at once (admitted x ctx_done_while_waiting). The two steps
	// are driven on the state, in the order the race produces.
	r := newGovRig(t, testBudget(1, 4))
	now := r.fk.Now()
	one := cpu(1)
	got := cell.Do(r.g.c, func(s *govState) [3]int64 {
		s.acquire(now, one, nil)               // admitted at once
		queued := s.acquire(now, one, nil)     // waiting
		freed := s.release(now, one.Resources) // the release admits the waiter
		wasAdmitted, n := s.abandon(now, queued.id)
		b := int64(0)
		if wasAdmitted {
			b = 1
		}
		return [3]int64{int64(freed), b, s.inUse.CPU + 100*int64(n)}
	})
	if got[0] != 1 || got[1] != 1 || got[2] != 0 {
		t.Fatalf("freed=%d wasAdmitted=%d inUse+n=%d", got[0], got[1], got[2])
	}
	if s := r.g.Snapshot(); s.InUse.CPU != 0 || s.Waiting != 0 {
		t.Fatalf("%+v", s)
	}
	r.clean()
}

func TestQueueFullInvalidAndOversize(t *testing.T) {
	r := newGovRig(t, testBudget(1, 1))
	a, _ := r.g.Acquire(r.dl(), cpu(1))
	r.acquireAsync(cpu(1), 1)
	if _, err := r.g.Acquire(r.dl(), cpu(1)); !errors.Is(err, states.ErrWaitQueueFull) {
		t.Fatalf("%v", err)
	}
	for _, d := range []Demand{cpu(2), cpu(-1), {Resources: states.Resources{MemoryBytes: 2 << 30}}} {
		if _, err := r.g.Acquire(r.dl(), d); !errors.Is(err, states.ErrInvalidRequest) {
			t.Fatalf("%+v: %v", d, err)
		}
	}
	s := r.g.Snapshot()
	if s.Rejected != 1 || s.Waiting != 1 || s.QueueCapacity != 1 {
		t.Fatalf("%+v", s)
	}
	a()
	b := r.result()
	b.rel()
	r.join()
	r.clean()
}

// A higher class bypasses a blocked lower-class head; the head stays queued.
func TestHigherClassBypassesABlockedHead(t *testing.T) {
	r := newGovRig(t, testBudget(2, 8))
	a, _ := r.g.Acquire(r.dl(), cpu(2))
	r.acquireAsync(Demand{Class: states.ClassBackground, Resources: states.Resources{CPU: 2}}, 1)
	r.acquireAsync(Demand{Class: states.ClassInteractive, Resources: states.Resources{CPU: 1}}, 2)
	a()
	c := r.result()
	if c.err != nil {
		t.Fatal(c.err)
	}
	if s := r.g.Snapshot(); s.InUse.CPU != 1 || s.Waiting != 1 {
		t.Fatalf("the interactive request is admitted, the background head waits: %+v", s)
	}
	c.rel()
	b := r.result()
	if b.err != nil {
		t.Fatal(b.err)
	}
	b.rel()
	r.join()
	r.clean()
}

func TestRunReleasesOnPanicAndError(t *testing.T) {
	r := newGovRig(t, testBudget(1, 4))
	err := r.g.Run(r.dl(), cpu(1), func() error { panic("kaput") }) //nolint:forbidigo // the test is that a panic of the work still releases
	if err == nil || r.g.Snapshot().InUse.CPU != 0 {
		t.Fatalf("panic: %v %+v", err, r.g.Snapshot())
	}
	sentinel := errors.New("work failed")
	if err := r.g.Run(r.dl(), cpu(1), func() error { return sentinel }); !errors.Is(err, sentinel) || r.g.Snapshot().InUse.CPU != 0 {
		t.Fatalf("error: %v", err)
	}
	if err := r.g.Run(r.dl(), cpu(1), nil); err == nil {
		t.Fatal("nil work")
	}
	if err := r.g.Run(r.dl(), cpu(5), func() error { return nil }); !errors.Is(err, states.ErrInvalidRequest) {
		t.Fatalf("%v", err)
	}
	r.clean()
}

// A class outside the three is ranked as background (legacy
// execution/governor.go:132-133, :237): behind interactive, behind a
// background waiter that came first, ahead of a maintenance one that came
// before it.
func TestUnknownClassIsRankedAsBackground(t *testing.T) {
	r := newGovRig(t, testBudget(2, 8))
	holder, err := r.g.Acquire(r.dl(), cpu(2))
	if err != nil {
		t.Fatal(err)
	}
	order := wait.NewQueue[string](8)
	armed := 0
	park := func(tag string, class states.ExecClass) {
		armed++
		dl := r.dl()
		r.group.Go(tag, func(wait.Deadline) {
			rel, err := r.g.Acquire(dl, Demand{Class: class, Resources: states.Resources{CPU: 2}})
			if err != nil {
				t.Error(err)
				return
			}
			order.TryPut(tag) // before the release that admits the next
			rel()
		})
		r.fk.BlockUntil(armed)
	}
	park("background", states.ClassBackground)
	park("maintenance", states.ClassMaintenance)
	park("unknown", 99)
	park("interactive", states.ClassInteractive)
	holder()
	var got []string
	for i := 0; i < 4; i++ {
		tag, err := order.Take(r.dl())
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, tag)
	}
	if want := "interactive background unknown maintenance"; strings.Join(got, " ") != want {
		t.Fatalf("admitted %v, want %s", got, want)
	}
	r.join()
	r.clean()
}

func TestUnknownClassIsBackground(t *testing.T) {
	r := newGovRig(t, testBudget(1, 4))
	rel, err := r.g.Acquire(r.dl(), Demand{Class: 99, Resources: states.Resources{CPU: 1}})
	if err != nil {
		t.Fatal(err)
	}
	rel()
}

func TestGovernorFromConfig(t *testing.T) {
	b := BudgetFromConfig(config.ExecutionConfig{CPU: 4, DiskIO: 2, ImageCodec: 2, VideoCodec: 1, Inference: 1,
		MemoryMiB: 1024, MacroWorkers: 8, FFmpegThreads: 2, FFmpegSoftwarePreset: "fast"}, "none")
	g, err := NewGovernor(clock.NewFake(epoch), b, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := g.Snapshot(); got.Capacity.MemoryBytes != 1<<30 || got.Capacity.CPU != 4 || got.QueueCapacity != 256 {
		t.Fatalf("%+v", got)
	}
	if g.Session().Threads != 2 || g.Session().FFmpegPresetArg()[1] != "fast" || g.Budget().MacroWorkers != 8 {
		t.Fatalf("%+v", g.Session())
	}
	if d, err := g.Demands().Demand(states.StepTranscodeCompute, states.MediaVideo); err != nil || d.CPU != 2 {
		t.Fatalf("the transcode demand matches ffmpeg -threads: %+v %v", d, err)
	}
	// hardware acceleration: one CPU for video, all the threads for audio
	// (legacy app/app.go:411-418).
	ex := config.ExecutionConfig{CPU: 4, DiskIO: 2, ImageCodec: 2, VideoCodec: 1, Inference: 1,
		MemoryMiB: 1024, MacroWorkers: 8, FFmpegThreads: 2, FFmpegSoftwarePreset: "fast"}
	hw := states.NewDemandCatalog(BudgetFromConfig(ex, "vaapi").Tools)
	if d, err := hw.Demand(states.StepTranscodeCompute, states.MediaVideo); err != nil || d.CPU != 1 {
		t.Fatalf("vaapi video transcode: %+v %v", d, err)
	}
	if d, err := hw.Demand(states.StepTranscodeCompute, states.MediaAudio); err != nil || d.CPU != 2 {
		t.Fatalf("vaapi audio transcode: %+v %v", d, err)
	}
	if _, err := NewGovernor(clock.NewFake(epoch), states.Budget{}, nil); err == nil {
		t.Fatal("an empty budget is refused")
	}
}
