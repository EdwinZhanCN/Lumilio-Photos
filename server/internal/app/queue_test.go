package app

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

// steps records the steps of queue-database a process takes, as "from -E-> to"
// with the event's number.
type steps struct{ got *cell.Cell[[]string] }

func newSteps() *steps { return &steps{got: cell.New[[]string](nil)} }

func (s *steps) record(from states.GenState, ev states.GenEvent, to states.GenState) {
	num, _, _ := strings.Cut(string(ev), " ")
	cell.Do(s.got, func(got *[]string) struct{} {
		*got = append(*got, string(from)+" -"+num+"-> "+string(to))
		return struct{}{}
	})
}

func (s *steps) String() string {
	return cell.Do(s.got, func(got *[]string) string { return strings.Join(*got, ", ") })
}

// A clean shutdown drains (E9, E14), and a restore restart starts the next
// generation from closed (E12) (amendment 489, "What app-core must step").
func TestQueueDatabaseCleanShutdownAndRestoreRestart(t *testing.T) {
	isolate(t)
	fr := &fakeRestorer{applyFirst: true}
	RegisterRestorer(fr)
	var gens []*Gen
	Register(Wiring{Unit: "backup", Batch: 26, Wire: func(g *Gen) error {
		gens = append(gens, g)
		return nil
	}})
	rec := newSteps()
	s := startServerWith(t, t.TempDir(), Options{stepped: rec.record})
	s.awaitReady()
	gens[0].RequestRestart()
	s.awaitStarts(2)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	want := "unowned -E3-> owned, owned -E8-> running, running -E9-> draining, draining -E14-> closed, " +
		"closed -E12-> owned, owned -E8-> running, running -E9-> draining, draining -E14-> closed"
	if got := rec.String(); got != want {
		t.Errorf("queue-database stepped\n %s\nwant\n %s", got, want)
	}
}

// A generation that fails before dispatch starts is closed by E9 straight
// from owned, and the generation after its rollback starts with E12.
func TestQueueDatabaseAFailedStartClosesWithoutADrain(t *testing.T) {
	isolate(t)
	fr := &fakeRestorer{applyFirst: true}
	RegisterRestorer(fr)
	failed := false
	Register(Wiring{Unit: "x", Batch: 1, Wire: func(g *Gen) error {
		return g.Step(StepRecover, "fails once", func(wait.Deadline) error {
			if !failed {
				failed = true
				return errors.New("the restored catalog does not verify")
			}
			return nil
		})
	}})
	rec := newSteps()
	s := startServerWith(t, t.TempDir(), Options{stepped: rec.record})
	s.awaitReady()
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	want := "unowned -E3-> owned, owned -E9-> closed, " +
		"closed -E12-> owned, owned -E8-> running, running -E9-> draining, draining -E14-> closed"
	if got := rec.String(); got != want || fr.rollbacks != 1 {
		t.Errorf("queue-database stepped (%d rollbacks)\n %s\nwant\n %s", fr.rollbacks, got, want)
	}
}

// A join that runs out steps E10, before the generation retains ownership
// (amendment 489; DESIGN 8.3).
func TestQueueDatabaseAJoinThatRunsOutStepsE10(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	rec := newSteps()
	q := newQueueDatabase(discardLog(), rec.record)
	if err := q.claimed(nil, ""); err != nil {
		t.Fatal(err)
	}
	if err := q.step(states.GenE8StartDispatch); err != nil {
		t.Fatal(err)
	}
	g := &Gen{
		Clock: clk, Group: run.NewGroup(clk), Log: discardLog(),
		Catalog: &catalog.Catalog{}, queue: q, stopStream: func() {},
	}
	// A worker that ignores its stop.
	hold := wait.NewGate()
	g.Group.Go("hung-worker", func(wait.Deadline) { _ = hold.Wait(wait.Quiesce.Start(clock.System())) })
	defer hold.Open()

	tg := run.NewGroup(clock.System())
	ended := wait.NewGate()
	var shutErr error
	tg.Go("shutdown", func(wait.Deadline) {
		defer ended.Open()
		shutErr = g.shutdown()
	})
	clk.BlockUntil(1)      // the join waits on its Shutdown deadline
	clk.Advance(time.Hour) // far past the budget Shutdown
	if err := ended.Wait(wait.Quiesce.Start(clock.System())); err != nil {
		t.Fatalf("shutdown did not return: %v", err)
	}
	if !errors.Is(shutErr, ErrOwnershipRetained) {
		t.Errorf("shutdown = %v, want ErrOwnershipRetained", shutErr)
	}
	want := "unowned -E3-> owned, owned -E8-> running, running -E9-> draining, draining -E10-> closed"
	if got := rec.String(); got != want {
		t.Errorf("queue-database stepped\n %s\nwant\n %s", got, want)
	}
	hold.Open()
	if _, err := tg.Wait(wait.Quiesce.Start(clock.System())); err != nil {
		t.Fatal(err)
	}
}

// A lock held elsewhere (E4) is refused in every row: startup fails with the
// claim's error and the machine stays unowned; a filesystem without locks is
// E5.
func TestQueueDatabaseClaims(t *testing.T) {
	held := errors.New("claim the catalog: held elsewhere")
	q := newQueueDatabase(discardLog(), nil)
	if err := q.claimed(held, ""); !errors.Is(err, held) || q.state != states.GenUnowned {
		t.Errorf("claimed(held) = %v in %s, want the claim's error in unowned", err, q.state)
	}
	q = newQueueDatabase(discardLog(), nil)
	if err := q.claimed(nil, "no locks here"); err != nil || q.state != states.GenOpenUnproven || q.hasLock {
		t.Errorf("claimed(unproven) = %v in %s (lock %v)", err, q.state, q.hasLock)
	}
	// Without the lock, the next generation starts open_unproven again.
	for _, ev := range []states.GenEvent{states.GenE8StartDispatch, states.GenE9Shutdown, states.GenE14DrainDone, states.GenE12NextGeneration} {
		if err := q.step(ev); err != nil {
			t.Fatal(err)
		}
	}
	if q.state != states.GenOpenUnproven {
		t.Errorf("after E12 without the lock: %s", q.state)
	}
}

func discardLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// console is a log destination a test reads while the server writes to it.
type console struct{ got *cell.Cell[[]byte] }

func newConsole() *console { return &console{got: cell.New[[]byte](nil)} }

func (c *console) Write(p []byte) (int, error) {
	return cell.Do(c.got, func(got *[]byte) int { *got = append(*got, p...); return len(p) }), nil
}

func (c *console) String() string {
	return cell.Do(c.got, func(got *[]byte) string { return string(*got) })
}

// On a filesystem without locks, open_unproven logs the ownership warning at
// every start, once per generation: E5 for the first, E8 after a restore
// restart ("with the warning repeated"; legacy logged it from
// claimQueueOwnership in each generation, app/queue_ownership.go:35-38).
func TestQueueDatabaseWarnsAtEveryStartWithoutLocks(t *testing.T) {
	isolate(t)
	fr := &fakeRestorer{applyFirst: true}
	RegisterRestorer(fr)
	var gens []*Gen
	Register(Wiring{Unit: "backup", Batch: 26, Wire: func(g *Gen) error {
		gens = append(gens, g)
		return nil
	}})
	const warning = "catalog ownership cannot be proved on this filesystem (test): network filesystem"
	out := newConsole()
	rec := newSteps()
	s := startServerWith(t, t.TempDir(), Options{
		Console: out, stepped: rec.record,
		lockProcess: func(_ wait.Deadline, _ string, warn func(string)) (*catalog.ProcessLock, error) {
			warn(warning)
			return &catalog.ProcessLock{}, nil
		},
	})
	s.awaitReady()
	if n := strings.Count(out.String(), warning); n != 1 {
		t.Errorf("first generation logged the warning %d times, want 1", n)
	}
	gens[0].RequestRestart()
	s.awaitStarts(2)
	if err := s.stop(); err != nil {
		t.Fatal(err)
	}
	want := "unowned -E5-> open_unproven, open_unproven -E8-> running, running -E9-> draining, draining -E14-> closed, " +
		"closed -E12-> open_unproven, open_unproven -E8-> running, running -E9-> draining, draining -E14-> closed"
	if got := rec.String(); got != want {
		t.Errorf("queue-database stepped\n %s\nwant\n %s", got, want)
	}
	if n := strings.Count(out.String(), warning); n != 2 {
		t.Errorf("two generations logged the warning %d times, want 2:\n%s", n, out.String())
	}
}
