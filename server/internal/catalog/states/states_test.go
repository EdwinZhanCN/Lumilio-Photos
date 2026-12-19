package states

import (
	"errors"
	"testing"
	"testing/quick"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

func TestTableConformsToMachineFile(t *testing.T) {
	tabletest.Conform(t, Table)
}

// Every cell, as the machine file says it, read through Step.
func TestCellByCell(t *testing.T) {
	type want struct {
		next    State
		refuses bool
	}
	cells := map[State]map[Event]want{
		Created: {Start: {Running, false}, Submit: {"", true}, BatchOK: {"", true}, BatchError: {"", true},
			BatchTimeout: {Created, false}, Stop: {Stopped, false}, CrashRestart: {Created, false}, RunLoopExit: {Stopped, false}},
		Running: {Start: {Running, false}, Submit: {Running, false}, BatchOK: {Running, false}, BatchError: {Running, false},
			BatchTimeout: {Running, false}, Stop: {Stopping, false}, CrashRestart: {Created, false}, RunLoopExit: {Stopped, false}},
		Stopping: {Start: {"", true}, Submit: {"", true}, BatchOK: {Stopping, false}, BatchError: {Stopping, false},
			BatchTimeout: {Stopping, false}, Stop: {Stopping, false}, CrashRestart: {Created, false}, RunLoopExit: {Stopped, false}},
		Stopped: {Start: {"", true}, Submit: {"", true}, BatchOK: {"", true}, BatchError: {"", true},
			BatchTimeout: {Stopped, false}, Stop: {Stopped, false}, CrashRestart: {Created, false}, RunLoopExit: {"", true}},
	}
	for _, s := range allStates {
		for _, e := range allEvents {
			w, ok := cells[s][e]
			if !ok {
				t.Fatalf("test has no cell (%s, %s)", s, e)
			}
			outcomes, refusal := Table.Step(s, e)
			if (refusal != nil) != w.refuses {
				t.Errorf("(%s, %s): refusal %v, want refuses=%v", s, e, refusal, w.refuses)
			}
			if w.refuses {
				if len(outcomes) != 0 {
					t.Errorf("(%s, %s): refusing cell has outcomes %v", s, e, outcomes)
				}
				continue
			}
			if len(outcomes) != 1 || outcomes[0].Kind != table.To || outcomes[0].State != w.next {
				t.Errorf("(%s, %s): outcomes %v, want -> %s", s, e, outcomes, w.next)
			}
		}
	}
}

func TestStepKeepsStateWhenRefused(t *testing.T) {
	next, err := Step(Stopped, Submit)
	if err == nil || next != Stopped {
		t.Fatalf("Step(stopped, submit) = %v, %v", next, err)
	}
	next, err = Step(Created, Stop)
	if err != nil || next != Stopped {
		t.Fatalf("a writer stopped before it was started is stopped at once (amendment 010): %v, %v", next, err)
	}
}

func TestDecideSubmit(t *testing.T) {
	cases := []struct {
		s    State
		want error
	}{
		{Created, ErrNotRunning}, {Running, nil}, {Stopping, ErrStopped}, {Stopped, ErrStopped}, {"nonsense", ErrNotRunning},
	}
	for _, c := range cases {
		if got := DecideSubmit(c.s); !errors.Is(got, c.want) {
			t.Errorf("DecideSubmit(%s) = %v, want %v", c.s, got, c.want)
		}
	}
}

// Whatever sequence of events happens, a stopped writer never runs again and
// a state is always one of the four: the table has no way out of stopped but
// a crash (which is a new process).
func TestStoppedIsTerminalExceptCrash(t *testing.T) {
	f := func(events []uint8) bool {
		s := Created
		for _, b := range events {
			e := allEvents[int(b)%len(allEvents)]
			if e == CrashRestart {
				continue
			}
			before := s
			next, _ := Step(s, e)
			s = next
			if before == Stopped && s != Stopped {
				return false
			}
			if before == Stopping && s == Running {
				return false
			}
		}
		return true
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

func TestNextLaneCases(t *testing.T) {
	cases := []struct {
		name   string
		streak int
		fg, bg bool
		lane   Lane
		next   int
		ok     bool
	}{
		{"nothing", 3, false, false, Foreground, 3, false},
		{"foreground only counts", 0, true, false, Foreground, 1, true},
		{"foreground only caps", ForegroundRun, true, false, Foreground, ForegroundRun, true},
		{"background only resets", 5, false, true, Background, 0, true},
		{"both, short streak", 7, true, true, Foreground, 8, true},
		{"both, full streak", ForegroundRun, true, true, Background, 0, true},
	}
	for _, c := range cases {
		lane, next, ok := NextLane(c.streak, c.fg, c.bg)
		if lane != c.lane || next != c.next || ok != c.ok {
			t.Errorf("%s: got (%v, %d, %v), want (%v, %d, %v)", c.name, lane, next, ok, c.lane, c.next, c.ok)
		}
	}
}

// With both lanes always waiting the order is eight foreground, one
// background, repeated; and whatever arrives, no more than eight foreground
// submissions are served between two background ones while one waits.
func TestNextLaneNeverStarvesBackground(t *testing.T) {
	streak, run := 0, 0
	for i := 0; i < 1000; i++ {
		lane, next, ok := NextLane(streak, true, true)
		if !ok {
			t.Fatal("both waiting but nothing picked")
		}
		streak = next
		if lane == Foreground {
			run++
			if run > ForegroundRun {
				t.Fatalf("%d foreground in a row with a background waiting", run)
			}
		} else {
			if run != ForegroundRun {
				t.Fatalf("background served after %d foreground, want %d", run, ForegroundRun)
			}
			run = 0
		}
	}
	f := func(arrivals []uint8) bool {
		streak, run := 0, 0
		for _, a := range arrivals {
			fg, bg := a&1 != 0, a&2 != 0
			lane, next, ok := NextLane(streak, fg, bg)
			if ok != (fg || bg) {
				return false
			}
			if !ok {
				continue
			}
			if fg && !bg && lane != Foreground || bg && !fg && lane != Background {
				return false
			}
			streak = next
			switch {
			case lane == Background:
				run = 0
			case bg:
				run++
				if run > ForegroundRun {
					return false
				}
			default:
				run = 0
			}
			if streak < 0 || streak > ForegroundRun {
				return false
			}
		}
		return true
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}

// Whatever events came before, a run loop that exits leaves the writer
// stopped, and a stopped writer answers every submission ErrStopped: a loop
// that a recovered panic ended is never a running writer with no loop
// (amendment 540).
func TestRunLoopExitAlwaysStops(t *testing.T) {
	f := func(events []uint8) bool {
		s := Created
		for _, b := range events {
			e := allEvents[int(b)%len(allEvents)]
			if e == CrashRestart || e == RunLoopExit {
				continue
			}
			s, _ = Step(s, e)
		}
		next, _ := Step(s, RunLoopExit)
		return next == Stopped && errors.Is(DecideSubmit(next), ErrStopped)
	}
	if err := quick.Check(f, nil); err != nil {
		t.Fatal(err)
	}
}
