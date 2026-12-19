package ops

import (
	"cmp"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// entry is the thread's entry of the counters' cell, and whether it has one.
func entry(c *RefCounters, user owner.UserID, thread string) (refCounter, bool) {
	type read struct {
		e  refCounter
		ok bool
	}
	r := cell.Do(c.book, func(b *refCounterBook) read { e, ok := (*b)[threadKey{user, thread}]; return read{e, ok} })
	return r.e, r.ok
}

// nextFloor is the floor a Reserve would hand now, read from the entry
// without a step (RefCounters has none that reads N, amendment 557): 0 when
// the thread is unseeded or a floor-0 reservation or a read is in flight,
// else N.
func nextFloor(c *RefCounters, user owner.UserID, thread string) int64 {
	e, _ := entry(c, user, thread)
	if e.unseeded > 0 || e.reads > 0 {
		return 0
	}
	return e.n
}

// b2i is 1 for true: a step's boolean answer in a table of int64 answers.
func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// seedRead is a whole read of thread that answered seq, BeginRead then
// EndRead, as readRefs runs it with nothing between; it answers whether
// BeginRead began it (amendment 559). It seeds or raises the counter as a get
// does.
func seedRead(c *RefCounters, user owner.UserID, thread string, seq int64, now time.Time) bool {
	if !c.BeginRead(user, thread, now) {
		return false
	}
	c.EndRead(user, thread, seq, now)
	return true
}

// bookRaise is the raise inside a Settle or an EndRead taken on its own, at
// the level of the book: the cell's guarantee that a give-back never undoes a
// raise, whatever raised (amendment 558), tested where no read can now raise
// (inside a seeded block in flight, amendment 559).
func bookRaise(c *RefCounters, user owner.UserID, thread string, seq int64, now time.Time) {
	k := threadKey{user, thread}
	cell.Do(c.book, func(b *refCounterBook) struct{} { b.raise(k, seq, now); return struct{}{} })
}

// counterWant is the thread's entry after a step: whether it has one, its
// N, its floor-0 and seeded reservations in flight and whether a Forget
// waits for them.
type counterWant struct {
	present   bool
	n         int64
	raised    int64
	unseeded  int
	seeded    int
	forgotten bool
	reads     int
}

// counterStep is one cell of a counters' table: the step, what it answers
// (0 for none) and the entry of user 1's thread "t" it leaves.
type counterStep struct {
	name   string
	do     func(c *RefCounters) int64
	answer int64
	after  counterWant
}

// runCounterSteps takes the steps in order on c, checking each cell.
func runCounterSteps(t *testing.T, c *RefCounters, steps []counterStep) {
	t.Helper()
	for _, s := range steps {
		if got := s.do(c); got != s.answer {
			t.Fatalf("%s answered %d, want %d", s.name, got, s.answer)
		}
		e, ok := entry(c, 1, "t")
		got := counterWant{ok, e.n, e.raised, e.unseeded, e.seeded, e.forgotten, e.reads}
		if got != s.after {
			t.Fatalf("%s left %+v, want %+v", s.name, got, s.after)
		}
	}
}

// TestRefCounterSteps checks each step of the counters' cell, cell by cell:
// the answer, whether the thread has an entry, its N, its floor-0 and seeded
// reservations in flight and whether a Forget waits for them (DESIGN 6.4
// "Agent ref counters", amendments 553, 555, 556).
func TestRefCounterSteps(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	const u owner.UserID = 1
	type want = counterWant
	type step = counterStep
	none := func(f func(c *RefCounters)) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { f(c); return 0 }
	}
	floor := func(c *RefCounters) int64 { return nextFloor(c, u, "t") }
	reserve := func(c *RefCounters) int64 { return c.Reserve(u, "t", 1, t0) }
	// Settle and Release answer 1 when they left no seeded reservation in
	// flight from some, the notify of seededEnded (amendment 559).
	settle := func(f, seq int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Settle(u, "t", f, 1, seq, t0)) }
	}
	release := func(f int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Release(u, "t", f, 1)) }
	}
	// read is a whole read that answered seq: 1 when BeginRead began it.
	read := func(seq int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(seedRead(c, u, "t", seq, t0)) }
	}
	forget := none(func(c *RefCounters) { c.Forget(u, "t") })
	absent := want{}
	steps := []step{
		// No entry: nothing but a reservation or a raise makes one.
		{"floor with no entry", floor, 0, absent},
		{"release 0 with no entry", release(0), 0, absent},
		{"release seeded with no entry", release(4), 0, absent},
		{"a read of 0 leaves no entry", read(0), 1, absent},
		{"settle seq 0 with no entry", settle(0, 0), 0, absent},
		{"forget with no entry", forget, 0, absent},
		// Unseeded, no entry: floor 0, one in flight, the entry made.
		{"reserve with no entry", reserve, 0, want{true, 0, 0, 1, 0, false, 0}},
		// Unseeded, N = 0 and one in flight: floor 0 again.
		{"reserve unseeded in flight", reserve, 0, want{true, 0, 0, 2, 0, false, 0}},
		{"floor with floor-0 reservations in flight", floor, 0, want{true, 0, 0, 2, 0, false, 0}},
		{"release 0 keeps the others", release(0), 0, want{true, 0, 0, 1, 0, false, 0}},
		// The last floor-0 release of an unseeded entry removes it.
		{"release 0 removes the empty entry", release(0), 0, absent},
		{"reserve again", reserve, 0, want{true, 0, 0, 1, 0, false, 0}},
		{"settle 0 raises and ends it", settle(0, 1), 0, want{true, 1, 1, 0, 0, false, 0}},
		// Settle and Release never take a count below 0.
		{"release 0 with none in flight", release(0), 0, want{true, 1, 1, 0, 0, false, 0}},
		{"settle 0 with none in flight", settle(0, 0), 0, want{true, 1, 1, 0, 0, false, 0}},
		{"raise higher", read(3), 1, want{true, 3, 3, 0, 0, false, 0}},
		{"raise lower keeps", read(2), 1, want{true, 3, 3, 0, 0, false, 0}},
		{"floor seeded", floor, 3, want{true, 3, 3, 0, 0, false, 0}},
		// Seeded, none in flight: the floor is N, N moves on and the seeded
		// reservation is counted (amendment 556).
		{"reserve seeded", reserve, 3, want{true, 4, 3, 0, 1, false, 0}},
		{"reserve seeded again", reserve, 4, want{true, 5, 3, 0, 2, false, 0}},
		{"floor with seeded reservations in flight", floor, 5, want{true, 5, 3, 0, 2, false, 0}},
		{"release seeded not last keeps N", release(3), 0, want{true, 5, 3, 0, 1, false, 0}},
		{"release seeded last gives back", release(4), 1, want{true, 4, 3, 0, 0, false, 0}},
		{"release seeded with none in flight", release(4), 0, want{true, 4, 3, 0, 0, false, 0}},
		{"reserve seeded once more", reserve, 4, want{true, 5, 3, 0, 1, false, 0}},
		{"settle seeded raises and ends it", settle(4, 5), 1, want{true, 5, 5, 0, 0, false, 0}},
		{"settle seeded lower with none in flight", settle(3, 4), 0, want{true, 5, 5, 0, 0, false, 0}},
		// Forget with nothing in flight removes the entry.
		{"forget", forget, 0, absent},
		{"reserve after forget", reserve, 0, want{true, 0, 0, 1, 0, false, 0}},
		// A get seeds N while a floor-0 reservation is in flight: no seeded
		// floor is handed until it ends (amendment 555), and Floor answers 0
		// (amendment 556).
		{"raise with one in flight", read(6), 1, want{true, 6, 6, 1, 0, false, 0}},
		{"floor seeded with a floor-0 one in flight", floor, 0, want{true, 6, 6, 1, 0, false, 0}},
		{"reserve seeded with one in flight", reserve, 0, want{true, 6, 6, 2, 0, false, 0}},
		{"settle 0 one of two", settle(0, 7), 0, want{true, 7, 7, 1, 0, false, 0}},
		{"release 0 keeps a seeded entry", release(0), 0, want{true, 7, 7, 0, 0, false, 0}},
		{"floor once none in flight", floor, 7, want{true, 7, 7, 0, 0, false, 0}},
		{"reserve seeded once none in flight", reserve, 7, want{true, 8, 7, 0, 1, false, 0}},
		// Forget with a seeded reservation in flight marks the entry and
		// changes nothing else; the step that ends the last one removes it
		// (amendment 556).
		{"forget with seeded in flight", forget, 0, want{true, 8, 7, 0, 1, true, 0}},
		{"forget it again", forget, 0, want{true, 8, 7, 0, 1, true, 0}},
		{"floor of a forgotten entry", floor, 8, want{true, 8, 7, 0, 1, true, 0}},
		{"reserve on a forgotten entry", reserve, 8, want{true, 9, 7, 0, 2, true, 0}},
		// A read is refused beside them and changes nothing (amendment 559).
		{"a read of a forgotten entry with seeded in flight", read(10), 0, want{true, 9, 7, 0, 2, true, 0}},
		{"settle seeded one of two forgotten", settle(7, 8), 0, want{true, 9, 8, 0, 1, true, 0}},
		{"release seeded last removes the forgotten", release(8), 1, absent},
		// The same with floor-0 reservations in flight.
		{"reserve unseeded", reserve, 0, want{true, 0, 0, 1, 0, false, 0}},
		{"raise beside it", read(3), 1, want{true, 3, 3, 1, 0, false, 0}},
		{"forget with floor-0 in flight", forget, 0, want{true, 3, 3, 1, 0, true, 0}},
		{"floor of it", floor, 0, want{true, 3, 3, 1, 0, true, 0}},
		{"reserve on it", reserve, 0, want{true, 3, 3, 2, 0, true, 0}},
		{"release 0 one of two forgotten", release(0), 0, want{true, 3, 3, 1, 0, true, 0}},
		{"settle 0 last removes the forgotten", settle(0, 4), 0, absent},
		// A forgotten entry's last Settle of a seeded floor removes it, as a
		// Release that gives the number back does.
		{"seed 2", read(2), 1, want{true, 2, 2, 0, 0, false, 0}},
		{"reserve 2", reserve, 2, want{true, 3, 2, 0, 1, false, 0}},
		{"forget beside 2", forget, 0, want{true, 3, 2, 0, 1, true, 0}},
		{"settle 2 removes", settle(2, 3), 1, absent},
		{"seed 2 again", read(2), 1, want{true, 2, 2, 0, 0, false, 0}},
		{"reserve 2 again", reserve, 2, want{true, 3, 2, 0, 1, false, 0}},
		{"forget beside 2 again", forget, 0, want{true, 3, 2, 0, 1, true, 0}},
		{"release 2 gives back and removes", release(2), 1, absent},
		{"reserve unseeded again", reserve, 0, want{true, 0, 0, 1, 0, false, 0}},
		{"forget beside it", forget, 0, want{true, 0, 0, 1, 0, true, 0}},
		{"release 0 removes the forgotten", release(0), 0, absent},
		// An absent entry, which only a bug leaves, is made again by
		// Settle's raise with both counts 0.
		{"settle 0 with no entry", settle(0, 2), 0, want{true, 2, 2, 0, 0, false, 0}},
		{"forget that", forget, 0, absent},
		{"settle seeded with no entry", settle(5, 6), 0, want{true, 6, 6, 0, 0, false, 0}},
		{"other thread unseeded", func(c *RefCounters) int64 { return c.Reserve(u, "other", 1, t0) }, 0, want{true, 6, 6, 0, 0, false, 0}},
		{"other user unseeded", func(c *RefCounters) int64 { return c.Reserve(2, "t", 1, t0) }, 0, want{true, 6, 6, 0, 0, false, 0}},
	}
	c := NewRefCounters()
	runCounterSteps(t, c, steps)
	if e, _ := entry(c, u, "other"); e.unseeded != 1 {
		t.Fatalf("the other thread's reservation: %+v", e)
	}
	if e, _ := entry(c, 2, "t"); e.unseeded != 1 {
		t.Fatalf("the other user's reservation: %+v", e)
	}
}

// TestRefCounterBlockSteps checks the steps of a reservation of n numbers,
// cell by cell (DESIGN 6.4 "Agent ref counters", amendment 557): a seeded
// block moves N by n; its Settle gives back the numbers past the largest
// created when no later reservation took one, its Release the whole block on
// the same condition; a floor-0 block moves no N; a block of 0 is one.
func TestRefCounterBlockSteps(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	const u owner.UserID = 1
	none := func(f func(c *RefCounters)) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { f(c); return 0 }
	}
	reserve := func(n int) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return c.Reserve(u, "t", n, t0) }
	}
	settle := func(f int64, n int, seq int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Settle(u, "t", f, n, seq, t0)) }
	}
	release := func(f int64, n int) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Release(u, "t", f, n)) }
	}
	read := func(seq int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(seedRead(c, u, "t", seq, t0)) }
	}
	// raise is the book's raise on its own (bookRaise): inside a seeded
	// block no read begins (amendment 559), and the give-back's guarantee
	// holds whatever raised.
	raise := func(seq int64) func(c *RefCounters) int64 {
		return none(func(c *RefCounters) { bookRaise(c, u, "t", seq, t0) })
	}
	forget := none(func(c *RefCounters) { c.Forget(u, "t") })
	type want = counterWant
	absent := want{}
	runCounterSteps(t, NewRefCounters(), []counterStep{
		// Unseeded: the block's floor is 0 and N does not move; the write
		// numbers its refs from MAX + 1 in its transaction.
		{"reserve 3 with no entry", reserve(3), 0, want{true, 0, 0, 1, 0, false, 0}},
		{"reserve 2 beside it", reserve(2), 0, want{true, 0, 0, 2, 0, false, 0}},
		{"release 0 of 2", release(0, 2), 0, want{true, 0, 0, 1, 0, false, 0}},
		{"settle 0 of 3 at 2", settle(0, 3, 2), 0, want{true, 2, 2, 0, 0, false, 0}},
		// Seeded: N moves by the block.
		{"reserve 3 seeded", reserve(3), 2, want{true, 5, 2, 0, 1, false, 0}},
		// One of the three refused: created 3 and 4, and 5 goes back.
		{"settle 3 at 4 gives back 5", settle(2, 3, 4), 1, want{true, 4, 4, 0, 0, false, 0}},
		{"reserve 3 again", reserve(3), 4, want{true, 7, 4, 0, 1, false, 0}},
		{"settle all 3 at 7", settle(4, 3, 7), 1, want{true, 7, 7, 0, 0, false, 0}},
		// A later reservation past the block: nothing goes back.
		{"reserve 3 once more", reserve(3), 7, want{true, 10, 7, 0, 1, false, 0}},
		{"reserve 1 past the block", reserve(1), 10, want{true, 11, 7, 0, 2, false, 0}},
		{"settle 3 at 8 keeps N", settle(7, 3, 8), 0, want{true, 11, 8, 0, 1, false, 0}},
		{"settle the 1 at 11", settle(10, 1, 11), 1, want{true, 11, 11, 0, 0, false, 0}},
		// Release gives the block back only when it is still the last.
		{"reserve 2", reserve(2), 11, want{true, 13, 11, 0, 1, false, 0}},
		{"release 2 gives back", release(11, 2), 1, want{true, 11, 11, 0, 0, false, 0}},
		{"reserve 2 again", reserve(2), 11, want{true, 13, 11, 0, 1, false, 0}},
		{"reserve 1 past it", reserve(1), 13, want{true, 14, 11, 0, 2, false, 0}},
		{"release 2 keeps N", release(11, 2), 0, want{true, 14, 11, 0, 1, false, 0}},
		{"release the 1 gives back", release(13, 1), 1, want{true, 13, 11, 0, 0, false, 0}},
		{"reserve 2 then", reserve(2), 13, want{true, 15, 11, 0, 1, false, 0}},
		{"a raise past it", raise(20), 0, want{true, 20, 20, 0, 1, false, 0}},
		{"release 2 below a raise keeps N", release(13, 2), 1, want{true, 20, 20, 0, 0, false, 0}},
		{"reserve 2 after the raise", reserve(2), 20, want{true, 22, 20, 0, 1, false, 0}},
		{"a raise inside the block", raise(21), 0, want{true, 22, 21, 0, 1, false, 0}},
		{"settle 2 at 21 gives back 22", settle(20, 2, 21), 1, want{true, 21, 21, 0, 0, false, 0}},
		// A forgotten entry goes with its block's last step.
		{"reserve 2 forgotten", reserve(2), 21, want{true, 23, 21, 0, 1, false, 0}},
		{"forget beside it", forget, 0, want{true, 23, 21, 0, 1, true, 0}},
		{"settle 2 at 22 removes", settle(21, 2, 22), 1, absent},
		{"reserve 2 unseeded", reserve(2), 0, want{true, 0, 0, 1, 0, false, 0}},
		{"release 0 of 2 removes the empty entry", release(0, 2), 0, absent},
		// A block of 0 is a block of 1: never a floor handed twice.
		{"seed 3", read(3), 1, want{true, 3, 3, 0, 0, false, 0}},
		{"reserve 0 takes one", reserve(0), 3, want{true, 4, 3, 0, 1, false, 0}},
		{"release 0 gives the one back", release(3, 0), 1, want{true, 3, 3, 0, 0, false, 0}},
		{"reserve 0 again", reserve(0), 3, want{true, 4, 3, 0, 1, false, 0}},
		{"settle 0 at 4", settle(3, 0, 4), 1, want{true, 4, 4, 0, 0, false, 0}},
	})
}

// TestRefCounterSweep: an entry untouched for more than RefTTL is forgotten,
// one at exactly RefTTL kept; a raise or a reservation touches it again, and
// an entry with a reservation in flight, floor 0 or seeded, forgotten or
// not, is never swept (amendments 555, 556).
func TestRefCounterSweep(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	c := NewRefCounters()
	seedRead(c, 1, "old", 2, t0)
	seedRead(c, 1, "edge", 3, t0)
	seedRead(c, 1, "busy", 4, t0)
	seedRead(c, 1, "busy", 1, t0.Add(time.Hour))
	seedRead(c, 1, "reserved", 5, t0)
	c.Reserve(1, "inflight", 1, t0)
	seedRead(c, 1, "seeded", 2, t0)
	if f := c.Reserve(1, "seeded", 1, t0); f != 2 {
		t.Fatalf("seeded reserved %d", f)
	}
	seedRead(c, 1, "forgotten", 4, t0)
	if f := c.Reserve(1, "forgotten", 1, t0); f != 4 {
		t.Fatalf("forgotten reserved %d", f)
	}
	c.Forget(1, "forgotten")
	if n := c.Sweep(t0.Add(agent.RefTTL)); n != 0 {
		t.Fatalf("swept %d at exactly RefTTL", n)
	}
	seedRead(c, 1, "edge", 3, t0.Add(time.Minute))
	if f := c.Reserve(1, "reserved", 1, t0.Add(time.Minute)); f != 5 {
		t.Fatalf("reserved %d", f)
	}
	if n := c.Sweep(t0.Add(agent.RefTTL + time.Second)); n != 1 {
		t.Fatalf("swept %d, want 1", n)
	}
	for th, want := range map[string]int64{"old": 0, "edge": 3, "busy": 4, "reserved": 6, "seeded": 3, "forgotten": 5} {
		if f := nextFloor(c, 1, th); f != want {
			t.Errorf("%s: %d, want %d", th, f, want)
		}
	}
	if n := c.Sweep(t0.Add(100 * agent.RefTTL)); n != 2 {
		t.Fatalf("swept %d long after, want 2 (edge, busy)", n)
	}
	for th, seeded := range map[string]int{"reserved": 1, "seeded": 1, "forgotten": 1, "inflight": 0} {
		if e, ok := entry(c, 1, th); !ok || e.seeded != seeded || e.unseeded != 1-seeded {
			t.Fatalf("%s with a reservation in flight was swept or changed: %v %+v", th, ok, e)
		}
	}
	c.Release(1, "inflight", 0, 1)
	if _, ok := entry(c, 1, "inflight"); ok {
		t.Fatal("the released entry is kept")
	}
	c.Settle(1, "reserved", 5, 1, 6, t0)
	c.Release(1, "seeded", 2, 1)
	c.Release(1, "forgotten", 4, 1)
	if _, ok := entry(c, 1, "forgotten"); ok {
		t.Fatal("the forgotten entry outlived its last reservation")
	}
	if n := c.Sweep(t0.Add(100 * agent.RefTTL)); n != 2 {
		t.Fatalf("swept %d once nothing is in flight, want 2 (reserved, seeded)", n)
	}
}

// TestRefCounterSweepUnseededTouch: a floor-0 Reserve touches the entry
// though it moves no number: a seeded entry with a floor-0 reservation in
// flight takes a second one later, both are released, and the sweep past
// RefTTL from the first touch keeps the entry, as the second is within it
// (DESIGN 6.4 "Agent ref counters": Reserve touches either way).
func TestRefCounterSweepUnseededTouch(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	later := t0.Add(agent.RefTTL / 2)
	c := NewRefCounters()
	c.Reserve(1, "t", 1, t0)
	seedRead(c, 1, "t", 5, t0)
	if f := c.Reserve(1, "t", 1, later); f != 0 {
		t.Fatalf("a reservation beside a floor-0 one took %d", f)
	}
	c.Release(1, "t", 0, 1)
	c.Release(1, "t", 0, 1)
	if e, ok := entry(c, 1, "t"); !ok || e.n != 5 || e.unseeded != 0 || !e.touched.Equal(later) {
		t.Fatalf("after the releases: %v %+v", ok, e)
	}
	if n := c.Sweep(t0.Add(agent.RefTTL + time.Second)); n != 0 {
		t.Fatalf("swept %d: the second reservation's touch was lost", n)
	}
	if f := nextFloor(c, 1, "t"); f != 5 {
		t.Fatalf("floor %d, want 5", f)
	}
	if n := c.Sweep(later.Add(agent.RefTTL + time.Second)); n != 1 {
		t.Fatalf("swept %d past RefTTL from the touch, want 1", n)
	}
}

// TestRefCounterGiveBackKeepsRaise is DESIGN 6.4's cell test of amendment
// 558, cell by cell: a raise to a value inside a reserved block, then the
// block given back, by Settle and by Release, of n > 1 and of n = 1, finds N
// at the raised value, not at seq or the floor, since a get or the ledger
// read a row there that a later create must not take again (legacy:
// ref/store.go:219, :308, the raise never undone). A raise at the block's
// top stops the give-back whole; a raise before the reservation, at most its
// floor, stops none of it. For Settle of n = 1 the block's one number is seq
// itself, so the cell finds the same N either way.
func TestRefCounterGiveBackKeepsRaise(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	const u owner.UserID = 1
	none := func(f func(c *RefCounters)) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { f(c); return 0 }
	}
	reserve := func(n int) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return c.Reserve(u, "t", n, t0) }
	}
	settle := func(f int64, n int, seq int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Settle(u, "t", f, n, seq, t0)) }
	}
	release := func(f int64, n int) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Release(u, "t", f, n)) }
	}
	read := func(seq int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(seedRead(c, u, "t", seq, t0)) }
	}
	// raise is the book's raise on its own (bookRaise): inside a seeded
	// block no read begins (amendment 559), and the give-back's guarantee
	// holds whatever raised.
	raise := func(seq int64) func(c *RefCounters) int64 {
		return none(func(c *RefCounters) { bookRaise(c, u, "t", seq, t0) })
	}
	type want = counterWant
	runCounterSteps(t, NewRefCounters(), []counterStep{
		// The reviewers' trace: a get seeds 1 beside stored rows 2 and 3.
		{"a get seeds 1", read(1), 1, want{true, 1, 1, 0, 0, false, 0}},
		{"a chat of 3 reserves (1, 4]", reserve(3), 1, want{true, 4, 1, 0, 1, false, 0}},
		{"a get of r3 raises inside it", raise(3), 0, want{true, 4, 3, 0, 1, false, 0}},
		{"settle at 2 stops at the raise", settle(1, 3, 2), 1, want{true, 3, 3, 0, 0, false, 0}},
		// Release of n > 1.
		{"reserve 3 from 3", reserve(3), 3, want{true, 6, 3, 0, 1, false, 0}},
		{"a raise to 5 inside it", raise(5), 0, want{true, 6, 5, 0, 1, false, 0}},
		{"release stops at the raise", release(3, 3), 1, want{true, 5, 5, 0, 0, false, 0}},
		// A raise at the block's top: nothing goes back.
		{"reserve 2 from 5", reserve(2), 5, want{true, 7, 5, 0, 1, false, 0}},
		{"a raise to its top", raise(7), 0, want{true, 7, 7, 0, 1, false, 0}},
		{"release keeps the top", release(5, 2), 1, want{true, 7, 7, 0, 0, false, 0}},
		{"reserve 2 from 7", reserve(2), 7, want{true, 9, 7, 0, 1, false, 0}},
		{"a raise to its top again", raise(9), 0, want{true, 9, 9, 0, 1, false, 0}},
		{"settle at 8 keeps the top", settle(7, 2, 8), 1, want{true, 9, 9, 0, 0, false, 0}},
		// n = 1.
		{"reserve 1 from 9", reserve(1), 9, want{true, 10, 9, 0, 1, false, 0}},
		{"a raise to its one number", raise(10), 0, want{true, 10, 10, 0, 1, false, 0}},
		{"release of 1 keeps the raise", release(9, 1), 1, want{true, 10, 10, 0, 0, false, 0}},
		{"reserve 1 from 10", reserve(1), 10, want{true, 11, 10, 0, 1, false, 0}},
		{"a raise to its one number again", raise(11), 0, want{true, 11, 11, 0, 1, false, 0}},
		{"settle of 1 at 11", settle(10, 1, 11), 1, want{true, 11, 11, 0, 0, false, 0}},
		// A raise before the reservation is at most its floor: the
		// give-back goes on to seq or the floor.
		{"reserve 3 from 11", reserve(3), 11, want{true, 14, 11, 0, 1, false, 0}},
		{"settle at 12 gives back", settle(11, 3, 12), 1, want{true, 12, 12, 0, 0, false, 0}},
		{"reserve 2 from 12", reserve(2), 12, want{true, 14, 12, 0, 1, false, 0}},
		{"release gives back", release(12, 2), 1, want{true, 12, 12, 0, 0, false, 0}},
		// A raise below the floor during the block holds nothing back.
		{"reserve 2 from 12 again", reserve(2), 12, want{true, 14, 12, 0, 1, false, 0}},
		{"a raise below the floor", raise(4), 0, want{true, 14, 12, 0, 1, false, 0}},
		{"release gives the block back", release(12, 2), 1, want{true, 12, 12, 0, 0, false, 0}},
	})
}

// TestRefCounterReadSteps checks the read steps of the counters' cell and
// the steps beside a read, cell by cell (DESIGN 6.4 "Agent ref counters",
// amendment 559): BeginRead answers false and changes nothing while a
// seeded reservation is in flight; Reserve hands floor 0 while a read is in
// flight, N > 0 or not; EndRead raises and ends the read, never below 0, and
// removes an entry left with N = 0, or forgotten, with nothing in flight;
// Forget keeps an entry with a read in flight; Settle and Release answer the
// notify exactly when they leave no seeded reservation from some.
func TestRefCounterReadSteps(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	const u owner.UserID = 1
	none := func(f func(c *RefCounters)) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { f(c); return 0 }
	}
	begin := func(c *RefCounters) int64 { return b2i(c.BeginRead(u, "t", t0)) }
	end := func(seq int64) func(c *RefCounters) int64 {
		return none(func(c *RefCounters) { c.EndRead(u, "t", seq, t0) })
	}
	reserve := func(n int) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return c.Reserve(u, "t", n, t0) }
	}
	settle := func(f int64, n int, seq int64) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Settle(u, "t", f, n, seq, t0)) }
	}
	release := func(f int64, n int) func(c *RefCounters) int64 {
		return func(c *RefCounters) int64 { return b2i(c.Release(u, "t", f, n)) }
	}
	forget := none(func(c *RefCounters) { c.Forget(u, "t") })
	type want = counterWant
	absent := want{}
	runCounterSteps(t, NewRefCounters(), []counterStep{
		// A read of a thread with no entry makes one at N = 0; ending it
		// with 0 leaves none.
		{"begin with no entry", begin, 1, want{true, 0, 0, 0, 0, false, 1}},
		{"end 0 leaves no entry", end(0), 0, absent},
		{"end 0 with no entry", end(0), 0, absent},
		// A reservation beside a read is floor 0, unseeded or not.
		{"begin again", begin, 1, want{true, 0, 0, 0, 0, false, 1}},
		{"reserve beside a read, unseeded", reserve(1), 0, want{true, 0, 0, 1, 0, false, 1}},
		{"end the read at 3", end(3), 0, want{true, 3, 3, 1, 0, false, 0}},
		{"settle the floor-0 write at 4, no notify", settle(0, 1, 4), 0, want{true, 4, 4, 0, 0, false, 0}},
		{"begin on a seeded entry", begin, 1, want{true, 4, 4, 0, 0, false, 1}},
		{"reserve beside a read with N > 0", reserve(2), 0, want{true, 4, 4, 1, 0, false, 1}},
		{"a second read beside it", begin, 1, want{true, 4, 4, 1, 0, false, 2}},
		{"end one below N", end(2), 0, want{true, 4, 4, 1, 0, false, 1}},
		{"settle the floor-0 write of 2 at 6", settle(0, 2, 6), 0, want{true, 6, 6, 0, 0, false, 1}},
		{"end the last read", end(0), 0, want{true, 6, 6, 0, 0, false, 0}},
		// No read in flight: a seeded floor, and no read begins beside it.
		{"reserve seeded once no read is in flight", reserve(2), 6, want{true, 8, 6, 0, 1, false, 0}},
		{"begin refused beside a seeded block", begin, 0, want{true, 8, 6, 0, 1, false, 0}},
		{"begin refused again", begin, 0, want{true, 8, 6, 0, 1, false, 0}},
		{"reserve seeded past it", reserve(1), 8, want{true, 9, 6, 0, 2, false, 0}},
		{"settle one of two, no notify", settle(6, 2, 7), 0, want{true, 9, 7, 0, 1, false, 0}},
		{"begin refused beside the other", begin, 0, want{true, 9, 7, 0, 1, false, 0}},
		{"settle the last notifies", settle(8, 1, 9), 1, want{true, 9, 9, 0, 0, false, 0}},
		{"begin after it", begin, 1, want{true, 9, 9, 0, 0, false, 1}},
		// Forget keeps an entry with a read in flight; the EndRead that ends
		// the last thing in flight removes it.
		{"forget beside a read", forget, 0, want{true, 9, 9, 0, 0, true, 1}},
		{"a read of the forgotten entry", begin, 1, want{true, 9, 9, 0, 0, true, 2}},
		{"end one at 10", end(10), 0, want{true, 10, 10, 0, 0, true, 1}},
		{"end the last removes the forgotten", end(0), 0, absent},
		// Forget beside a read and a floor-0 write: the entry outlives the
		// read and goes with the write.
		{"begin once more", begin, 1, want{true, 0, 0, 0, 0, false, 1}},
		{"reserve beside it", reserve(1), 0, want{true, 0, 0, 1, 0, false, 1}},
		{"forget beside both", forget, 0, want{true, 0, 0, 1, 0, true, 1}},
		{"end the read at 2 keeps it", end(2), 0, want{true, 2, 2, 1, 0, true, 0}},
		{"release the write removes it, no notify", release(0, 1), 0, absent},
		// An absent entry, which only a bug leaves, is made again by
		// EndRead's raise with every count 0; reads never go below 0.
		{"end 5 with no entry", end(5), 0, want{true, 5, 5, 0, 0, false, 0}},
		{"end with none in flight", end(0), 0, want{true, 5, 5, 0, 0, false, 0}},
		// Release answers the notify as Settle does.
		{"reserve seeded 1", reserve(1), 5, want{true, 6, 5, 0, 1, false, 0}},
		{"reserve seeded 1 past it", reserve(1), 6, want{true, 7, 5, 0, 2, false, 0}},
		{"release one of two, no notify", release(5, 1), 0, want{true, 7, 5, 0, 1, false, 0}},
		{"begin refused", begin, 0, want{true, 7, 5, 0, 1, false, 0}},
		{"release the last notifies", release(6, 1), 1, want{true, 6, 5, 0, 0, false, 0}},
		{"begin then", begin, 1, want{true, 6, 5, 0, 0, false, 1}},
		{"end it", end(0), 0, want{true, 6, 5, 0, 0, false, 0}},
	})
}

// TestRefCounterSweepKeepsReads: the sweep never forgets an entry with a
// read in flight, forgotten or not, however long untouched; once the read
// ended the entry is swept as any (DESIGN 6.4, Sweep; amendment 559).
func TestRefCounterSweepKeepsReads(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	far := t0.Add(100 * agent.RefTTL)
	c := NewRefCounters()
	c.BeginRead(1, "reading", t0)
	c.BeginRead(1, "forgotten", t0)
	c.Forget(1, "forgotten")
	seedRead(c, 1, "idle", 2, t0)
	if n := c.Sweep(far); n != 1 {
		t.Fatalf("swept %d, want 1 (idle)", n)
	}
	if e, ok := entry(c, 1, "reading"); !ok || e.reads != 1 {
		t.Fatalf("the entry with a read in flight: %v %+v", ok, e)
	}
	if e, ok := entry(c, 1, "forgotten"); !ok || e.reads != 1 || !e.forgotten {
		t.Fatalf("the forgotten entry with a read in flight: %v %+v", ok, e)
	}
	c.EndRead(1, "reading", 4, t0)
	c.EndRead(1, "forgotten", 4, t0)
	if _, ok := entry(c, 1, "forgotten"); ok {
		t.Fatal("the forgotten entry outlived its read")
	}
	if e, ok := entry(c, 1, "reading"); !ok || e.n != 4 || e.reads != 0 {
		t.Fatalf("after the read: %v %+v", ok, e)
	}
	if n := c.Sweep(far); n != 1 {
		t.Fatalf("swept %d once the read ended, want 1", n)
	}
	// BeginRead touches the entry though a read of 0 raises nothing: the
	// sweep forgets no entry read within the last RefTTL.
	later := t0.Add(agent.RefTTL / 2)
	seedRead(c, 1, "touched", 4, t0)
	seedRead(c, 1, "touched", 0, later)
	if n := c.Sweep(t0.Add(agent.RefTTL + time.Second)); n != 0 {
		t.Fatalf("swept %d: the read's touch was lost", n)
	}
	if n := c.Sweep(later.Add(agent.RefTTL + time.Second)); n != 1 {
		t.Fatalf("swept %d past RefTTL from the read, want 1", n)
	}
}

// numberingModel is the model of DESIGN 6.4's test of the numbering
// invariant (amendments 557, 558, 559): the thread's rows, the writes that
// reserved and have not committed (open), those that committed or failed and
// have not settled or released (done), the reads that began (each a window
// from its BeginRead through its snapshot to its EndRead), the reads refused
// inside a seeded write's window and still to attempt again, the epoch the
// entry is in, and a tick that orders every action. Every ref has one hint,
// so a sequence names one ref id and a create of a stored row's sequence is
// the upsert that replaces it.
type numberingModel struct {
	t       *testing.T
	seed    uint64
	c       *RefCounters
	clk     *clock.Fake
	rows    []*modelRow
	reads   []*modelRead
	flying  []*modelRead
	refused []modelTarget
	open    []*modelWrite
	done    []*modelWrite
	epoch   int
	present bool
	tick    int
	drawn   map[string]int
}

// modelWrite is one write inside the bracket: a tool's (n = 1), a chat's
// (n >= 1, some refs refused) or a tool of a cancelled run that reserves
// after the finish. fails is a write refused or failed as a whole; tick is
// when it reserved.
type modelWrite struct {
	kind    string
	n       int
	refused []bool
	fails   bool
	floor   int64
	epoch   int
	tick    int
	largest int64
}

// modelRow is a stored row: the earlier generation's (created false, epoch
// 0) or one a create of epoch committed at tick, seeded when its write's
// floor was; replaced when its commit replaced an older row of its id. It is
// live until a bound cancelled finish deletes it (D) or a later epoch's
// create replaces it.
type modelRow struct {
	seq      int64
	created  bool
	seeded   bool
	replaced bool
	epoch    int
	tick     int
	live     bool
}

// modelTarget is what a read reads: a get of the ref of seq, or the ledger.
type modelTarget struct {
	ledger bool
	seq    int64
}

// modelRead is one read's window: it began at begun in epoch, took its
// snapshot at snap (0 before) and answered the rows answered (a get one or
// none, the ledger every live row); retried when an earlier attempt was
// refused inside a seeded write's window.
type modelRead struct {
	target   modelTarget
	retried  bool
	epoch    int
	begun    int
	snap     int
	answered []*modelRow
}

// step runs one cell step and follows the entry's epoch: an entry made
// where there was none starts the next one.
func (m *numberingModel) step(f func()) {
	m.tick++
	f()
	_, ok := entry(m.c, 1, "t")
	if ok && !m.present {
		m.epoch++
	}
	m.present = ok
}

// live is the live rows, by sequence.
func (m *numberingModel) live() []*modelRow {
	var out []*modelRow
	for _, r := range m.rows {
		if r.live {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b *modelRow) int { return cmp.Compare(a.seq, b.seq) })
	return out
}

// liveAt is the live row of seq, nil for none (one hint: one row per id).
func (m *numberingModel) liveAt(seq int64) *modelRow {
	for _, r := range m.rows {
		if r.live && r.seq == seq {
			return r
		}
	}
	return nil
}

// seededInFlight says whether a seeded write of the thread has reserved and
// not settled or released, read off the model.
func (m *numberingModel) seededInFlight() bool {
	for _, w := range slices.Concat(m.open, m.done) {
		if w.floor > 0 {
			return true
		}
	}
	return false
}

// insideBlocks is the live rows inside the block of a seeded write in
// flight, above its floor: a get of one is attempted inside the write's
// window (amendments 558, 559).
func (m *numberingModel) insideBlocks() []*modelRow {
	var out []*modelRow
	for _, row := range m.live() {
		for _, w := range slices.Concat(m.open, m.done) {
			if w.floor > 0 && row.seq > w.floor && row.seq <= w.floor+block(w.n) {
				out = append(out, row)
				break
			}
		}
	}
	return out
}

func (m *numberingModel) largestRow() int64 {
	var l int64
	for _, r := range m.live() {
		l = max(l, r.seq)
	}
	return l
}

func (m *numberingModel) reserve(w *modelWrite) {
	m.step(func() { w.floor = m.c.Reserve(1, "t", w.n, m.clk.Now()) })
	w.epoch, w.tick = m.epoch, m.tick
	if len(m.flying) > 0 {
		m.drawn["reserve while a read was in flight"]++
		if w.floor != 0 {
			m.t.Fatalf("seed %d: a %s reserved floor %d while %d reads were in flight", m.seed, w.kind, w.floor, len(m.flying))
		}
	}
	m.open = append(m.open, w)
}

// noReads is a refReader that counts its reads and answers none: the model
// runs readRefs only where it must refuse before reading.
type noReads struct{ calls *int }

func (n noReads) get(wait.Deadline, db.Read[agentcompose.RefRead]) (agentcompose.RefRead, error) {
	*n.calls++
	return agentcompose.RefRead{}, errors.New("the model reads no catalog")
}

func (n noReads) list(wait.Deadline, db.Read[[]agent.Ref]) ([]agent.Ref, error) {
	*n.calls++
	return nil, errors.New("the model reads no catalog")
}

func (n noReads) pin(wait.Deadline, db.Write[agentcompose.PinMade]) (agentcompose.PinMade, error) {
	*n.calls++
	return agentcompose.PinMade{}, errors.New("the model reads no catalog")
}

// attempt is a read of target. Inside a seeded write's window it runs
// readRefs with a deadline made from wait.TryOnly, so the bracket's wait
// ends at once: the read must run nothing and change no entry, and it is
// kept to attempt again once the write ended. Otherwise BeginRead must begin
// it and its window opens.
func (m *numberingModel) attempt(target modelTarget, retried bool) {
	if m.seededInFlight() {
		before, had := entry(m.c, 1, "t")
		calls := 0
		rd := getRef("t", fmt.Sprintf("r%d_x", target.seq))
		if target.ledger {
			rd = ledgerRef("t")
		}
		_, err := readRefs(m.c, m.clk, noReads{&calls}, wait.TryOnly.Start(m.clk), 1, rd)
		after, has := entry(m.c, 1, "t")
		if !errors.Is(err, wait.ErrTimeout) || calls != 0 || had != has || before != after {
			m.t.Fatalf("seed %d: a read inside a seeded window answered %v after %d reads, the entry %+v -> %+v", m.seed, err, calls, before, after)
		}
		m.refused = append(m.refused, target)
		m.drawn["read refused in a seeded window"]++
		return
	}
	var begun bool
	m.step(func() { begun = m.c.BeginRead(1, "t", m.clk.Now()) })
	if !begun {
		m.t.Fatalf("seed %d: BeginRead refused with no seeded write in flight", m.seed)
	}
	rd := &modelRead{target: target, retried: retried, epoch: m.epoch, begun: m.tick}
	m.reads = append(m.reads, rd)
	m.flying = append(m.flying, rd)
}

// snapshot is the read's snapshot, at its own tick: a get answers the live
// row of its sequence, or none (refused) when there is none or the schedule
// refuses it; the ledger every live row.
func (m *numberingModel) snapshot(rd *modelRead, refuses bool) {
	m.tick++
	rd.snap = m.tick
	switch {
	case rd.target.ledger:
		rd.answered = m.live()
	case !refuses:
		if row := m.liveAt(rd.target.seq); row != nil {
			rd.answered = []*modelRow{row}
		}
	}
	for _, row := range rd.answered {
		if rd.retried && row.replaced && row.seeded {
			m.drawn["read answered a row a seeded write replaced"]++
			break
		}
	}
}

// endRead is the bracket's EndRead at the largest sequence the read
// answered, in the epoch it began in.
func (m *numberingModel) endRead(i int) {
	rd := m.flying[i]
	m.flying = slices.Delete(m.flying, i, i+1)
	if m.epoch != rd.epoch || !m.present {
		m.t.Fatalf("seed %d: a read of epoch %d ended in epoch %d (present %v)", m.seed, rd.epoch, m.epoch, m.present)
	}
	var seq int64
	for _, row := range rd.answered {
		seq = max(seq, row.seq)
	}
	m.step(func() { m.c.EndRead(1, "t", seq, m.clk.Now()) })
}

// whole is a read with nothing in its window.
func (m *numberingModel) whole(target modelTarget, retried bool) {
	m.attempt(target, retried)
	rd := m.flying[len(m.flying)-1]
	m.snapshot(rd, false)
	m.endRead(len(m.flying) - 1)
}

// check is the numbering invariant, as DESIGN 6.4 words it (amendment 559),
// for a create of w committing seq at the current tick: (i) no live row
// another create of the epoch committed has seq, and (ii) seq is above every
// live row that a create of the epoch committed before w's reservation or
// that a read of the epoch answered from a snapshot taken before this
// commit, whatever its place relative to the reservation. A row a bound
// finish deleted is out of it, the one exemption.
func (m *numberingModel) check(w *modelWrite, seq int64) {
	for _, r := range m.rows {
		if !r.live || !r.created || r.epoch != w.epoch {
			continue
		}
		if r.seq == seq {
			m.t.Fatalf("seed %d: a %s (floor %d of %d) took %d, a live row the epoch's create took at tick %d", m.seed, w.kind, w.floor, w.n, seq, r.tick)
		}
		if r.tick < w.tick && seq <= r.seq {
			m.t.Fatalf("seed %d: a %s took %d, not above live row %d committed before its reservation", m.seed, w.kind, seq, r.seq)
		}
	}
	for _, rd := range m.reads {
		if rd.epoch != w.epoch || rd.snap == 0 || rd.snap >= m.tick {
			continue
		}
		for _, row := range rd.answered {
			if row.live && seq <= row.seq {
				m.t.Fatalf("seed %d: a %s (floor %d of %d) took %d, not above live row %d a read answered at tick %d before its commit", m.seed, w.kind, w.floor, w.n, seq, row.seq, rd.snap)
			}
		}
	}
}

// replace is the upsert of a commit of w over old, the live row of its
// sequence: allowed only for a row of an earlier epoch that no read of w's
// epoch answered (DESIGN 6.4, the across-epoch replacement); only then is
// old marked replaced. No other end of a row is an exemption.
func (m *numberingModel) replace(w *modelWrite, old *modelRow) {
	if old.created && old.epoch >= w.epoch {
		m.t.Fatalf("seed %d: a %s replaced row %d of epoch %d in epoch %d", m.seed, w.kind, old.seq, old.epoch, w.epoch)
	}
	for _, rd := range m.reads {
		if rd.epoch == w.epoch && slices.Contains(rd.answered, old) {
			m.t.Fatalf("seed %d: a %s replaced row %d, which a read of its epoch answered at tick %d", m.seed, w.kind, old.seq, rd.snap)
		}
	}
	old.live = false
	m.drawn["commit replaced an older epoch's row"]++
}

// commit is the write's transaction: a floor-0 write numbers from the
// model's MAX + 1, a seeded one from floor + 1, each created ref the next
// number and a refused one none, as Refs.Create and compose.Chat do. Each
// created sequence is checked against the invariant, then replaces the live
// row of its id, if any.
func (m *numberingModel) commit(i int) {
	w := m.open[i]
	m.open = slices.Delete(m.open, i, i+1)
	m.done = append(m.done, w)
	m.tick++
	if w.fails {
		return
	}
	if m.epoch != w.epoch || !m.present {
		m.t.Fatalf("seed %d: a %s committed in epoch %d (present %v), reserved in %d", m.seed, w.kind, m.epoch, m.present, w.epoch)
	}
	floor := w.floor
	for _, refused := range w.refused {
		if refused {
			continue
		}
		seq := floor + 1
		if floor == 0 {
			seq = m.largestRow() + 1
		}
		m.check(w, seq)
		row := &modelRow{seq: seq, created: true, seeded: w.floor > 0, epoch: w.epoch, tick: m.tick, live: true}
		if old := m.liveAt(seq); old != nil {
			m.replace(w, old)
			row.replaced = true
		}
		m.rows = append(m.rows, row)
		w.largest = max(w.largest, seq)
		floor = seq
	}
}

// end is the bracket's last step: Settle at the largest created, or
// Release when the write created none; the notify is answered exactly when
// the last seeded write of the thread ended.
func (m *numberingModel) end(i int) {
	w := m.done[i]
	m.done = slices.Delete(m.done, i, i+1)
	var notified bool
	if w.largest > 0 {
		m.step(func() { notified = m.c.Settle(1, "t", w.floor, w.n, w.largest, m.clk.Now()) })
	} else {
		m.step(func() { notified = m.c.Release(1, "t", w.floor, w.n) })
	}
	if want := w.floor > 0 && !m.seededInFlight(); notified != want {
		m.t.Fatalf("seed %d: a %s of floor %d ended answering notify %v, want %v", m.seed, w.kind, w.floor, notified, want)
	}
}

// settleAll ends every write and every read in flight, then attempts the
// refused reads again.
func (m *numberingModel) settleAll(r *rand.Rand) {
	for len(m.open) > 0 {
		m.commit(r.IntN(len(m.open)))
	}
	for len(m.done) > 0 {
		m.end(r.IntN(len(m.done)))
	}
	for len(m.flying) > 0 {
		i := r.IntN(len(m.flying))
		if m.flying[i].snap == 0 {
			m.snapshot(m.flying[i], false)
		}
		m.endRead(i)
	}
	for len(m.refused) > 0 {
		target := m.refused[0]
		m.refused = m.refused[1:]
		m.whole(target, true)
	}
}

// TestRefNumberingInvariant is DESIGN 6.4's test of the numbering invariant
// (amendments 557, 558, 559): within one counter epoch no create takes the
// sequence of a live row another create of the epoch committed, and each is
// above every live row that a create of the epoch committed before its
// reservation or that a read of the epoch answered from a snapshot taken
// before its commit. Each write is three separate actions, its Reserve, its
// commit and its Settle or Release; each read is three, its BeginRead, its
// snapshot and its EndRead; so both windows are interleaving points like
// any. Tools (n = 1), chats (n of 1 to 3, some refs refused), tools of a
// cancelled run reserving after the finish, and writes refused as a whole
// interleave with gets of any stored row (one inside a seeded block in
// flight included) and the ledger's list, cancelled finishes' forgets and
// the janitor's sweeps in every order a seeded schedule picks. A read
// attempted inside a seeded write's window runs readRefs with a TryOnly
// deadline, must run no read and change no entry, and is attempted again
// once the writes in flight ended. The cell takes each step alone, so a
// sequence of steps is every interleaving there is. Half the schedules'
// finishes are bound and delete the thread's rows: a row a finish deleted is
// out of the check, the design's one exemption (legacy:
// ref/store.go:104-136, :277-283). A commit of a stored row's id replaces it
// only when the row is of an earlier epoch and no read of the commit's epoch
// answered it. Once every write and read ended, nothing is in flight and no
// forgotten entry is left.
func TestRefNumberingInvariant(t *testing.T) {
	t0 := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	drawn := map[string]int{}
	for seed := uint64(1); seed <= 300; seed++ {
		r := rand.New(rand.NewPCG(seed, 559))
		deletes := seed%2 == 0
		m := &numberingModel{t: t, seed: seed, c: NewRefCounters(), clk: clock.NewFake(t0), drawn: drawn}
		for i := range int64(r.IntN(6)) { // the earlier generation's rows
			m.rows = append(m.rows, &modelRow{seq: i + 1, live: true})
		}
		abandoned := 0
		newWrite := func() *modelWrite {
			w := &modelWrite{kind: "tool", n: 1, fails: r.IntN(8) == 0}
			switch {
			case abandoned > 0 && r.IntN(2) == 0:
				abandoned--
				w.kind = "cancelled run's tool"
			case r.IntN(3) == 0:
				w.kind, w.n = "chat", 1+r.IntN(3)
			}
			for range w.n {
				w.refused = append(w.refused, r.IntN(4) == 0)
			}
			drawn[w.kind]++
			return w
		}
		// A get of a stored row, the ledger, or a get of a row inside a
		// seeded block in flight when there is one.
		target := func() modelTarget {
			live := m.live()
			if len(live) == 0 || r.IntN(4) == 0 {
				return modelTarget{ledger: true}
			}
			row := live[r.IntN(len(live))]
			if inside := m.insideBlocks(); len(inside) > 0 && r.IntN(2) == 0 {
				row = inside[r.IntN(len(inside))]
			}
			return modelTarget{seq: row.seq}
		}
		for range 400 {
			if r.IntN(25) == 0 {
				// Everything in flight ends and a cancelled finish of a run
				// no longer bound forgets the counter, the rows kept; a get
				// of any stored row then seeds the next epoch, often below
				// stored rows, as a get after a restart or a sweep does
				// (the reviewers' traces of amendments 558 and 559).
				m.settleAll(r)
				m.step(func() { m.c.Forget(1, "t") })
				if live := m.live(); len(live) > 0 {
					m.whole(modelTarget{seq: live[r.IntN(len(live))].seq}, false)
					drawn["reseed"]++
				}
			}
			switch k := r.IntN(14); {
			case k <= 1 || len(m.open)+len(m.done)+len(m.flying) == 0:
				m.reserve(newWrite())
			case k <= 3 && len(m.open) > 0:
				m.commit(r.IntN(len(m.open)))
			case k <= 5 && len(m.done) > 0:
				m.end(r.IntN(len(m.done)))
			case k == 6:
				if len(m.refused) > 0 && !m.seededInFlight() {
					m.attempt(m.refused[0], true)
					m.refused = m.refused[1:]
				} else {
					m.attempt(target(), false)
				}
			case k == 7 && len(m.flying) > 0:
				i := r.IntN(len(m.flying))
				if m.flying[i].snap == 0 {
					m.snapshot(m.flying[i], r.IntN(6) == 0)
				} else {
					m.endRead(i)
				}
			case k == 8:
				// A cancelled finish, its run's tools still to reserve; a
				// bound one deletes the thread's rows.
				if deletes && r.IntN(2) == 0 {
					for _, x := range m.rows {
						x.live = false
					}
					drawn["bound delete"]++
				}
				abandoned += r.IntN(3)
				m.step(func() { m.c.Forget(1, "t") })
			case k == 9:
				if r.IntN(2) == 0 {
					m.clk.Advance(agent.RefTTL + time.Second)
				}
				m.step(func() { m.c.Sweep(m.clk.Now()) })
			default:
				m.reserve(newWrite())
			}
		}
		m.settleAll(r)
		if e, ok := entry(m.c, 1, "t"); e.unseeded != 0 || e.seeded != 0 || e.reads != 0 || (ok && e.forgotten) {
			t.Fatalf("seed %d: %+v after every write and read ended", seed, e)
		}
	}
	for _, k := range []string{"tool", "chat", "cancelled run's tool", "read refused in a seeded window",
		"read answered a row a seeded write replaced", "reserve while a read was in flight",
		"commit replaced an older epoch's row", "bound delete", "reseed"} {
		if drawn[k] == 0 {
			t.Fatalf("no schedule drew a %s", k)
		}
	}
}

// TestChatBindings: a pin mention whose create was refused is left out of
// the attached refs and put back among the dropped mentions at its place;
// the largest created sequence, which the bracket settles at, skips the
// refused ones (amendments 553, 554, 557).
func TestChatBindings(t *testing.T) {
	pinDrop := func(n string) *DroppedMention { return &DroppedMention{"pin", n, n, "not_found"} }
	p := prepared{
		refs: []pendingRef{
			{label: "ctx", contextType: "selected"},
			{label: "p1", contextType: "pin", mention: pinDrop("p1"), dropAt: 0},
			{label: "p2", contextType: "pin", mention: pinDrop("p2"), dropAt: 1},
			{label: "p3", contextType: "pin", mention: pinDrop("p3"), dropAt: 2},
		},
		dropped: []DroppedMention{{"person", "x", "x", "invalid_id"}, {"album", "y", "y", "not_found"}},
	}
	made := []agent.Ref{
		{ID: "r4_selected", Sequence: 4, AssetIDs: []id.ID{id.Nth(1)}},
		{},
		{ID: "r5_p2", Sequence: 5},
		{},
	}
	attached, dropped := chatBindings(p, made)
	if largest := largestSeq(made); largest != 5 {
		t.Fatalf("largest %d", largest)
	}
	if len(attached) != 2 || attached[0].RefID != "r4_selected" || attached[0].Count != 1 || attached[1].RefID != "r5_p2" {
		t.Fatalf("attached %+v", attached)
	}
	var order []string
	for _, d := range dropped {
		order = append(order, d.ID)
	}
	if !slices.Equal(order, []string{"p1", "x", "y", "p3"}) {
		t.Fatalf("dropped order %v", order)
	}
	if a, d := chatBindings(prepared{}, nil); a != nil || len(d) != 0 || largestSeq(nil) != 0 {
		t.Fatalf("nothing attached: %v %v", a, d)
	}
}

// TestReplayLimit: every replay reads at the ref cap, with no one more
// (DESIGN 6.3 "The replay of a plan", amendment 554; legacy: pins.go:350,
// :366, :372, :387).
func TestReplayLimit(t *testing.T) {
	if replayLimit != agent.MaxSnapshotSize {
		t.Fatalf("replay limit %d, want %d", replayLimit, agent.MaxSnapshotSize)
	}
	if f := replayFilterOf(AssetFilterInput{EventID: " e1 "}); f.Limit != agent.MaxSnapshotSize || f.Event != "e1" {
		t.Fatalf("filter replay %+v", f)
	}
}

// TestFinishedForgetsOnCancel: a committed finish answered cancelled forgets
// the thread's counter; one answered otherwise keeps it (agent-ref D,
// amendment 553).
func TestFinishedForgetsOnCancel(t *testing.T) {
	s, _ := newTestSession(t)
	seedRead(s.counters, 1, "t", 3, s.cfg.Clock.Now())
	s.finished(1, "t", agentstore.Finished{Status: agent.RunCompleted})
	if f := nextFloor(s.counters, 1, "t"); f != 3 {
		t.Fatalf("a completed finish changed the counter: %d", f)
	}
	s.finished(1, "t", agentstore.Finished{Status: agent.RunCancelled})
	if f := nextFloor(s.counters, 1, "t"); f != 0 {
		t.Fatalf("a cancelled finish kept the counter: %d", f)
	}
}

// stubReads is a refReader that answers what it holds and counts its reads;
// before and after, when set, run inside the read's window, before and after
// its snapshot (DESIGN 6.4 "The test of the invariant").
type stubReads struct {
	got           agentcompose.RefRead
	ledger        []agent.Ref
	made          agentcompose.PinMade
	err           error
	calls         *int
	before, after func()
}

func (s stubReads) around() func() {
	*s.calls++
	if s.before != nil {
		s.before()
	}
	return func() {
		if s.after != nil {
			s.after()
		}
	}
}

func (s stubReads) get(wait.Deadline, db.Read[agentcompose.RefRead]) (agentcompose.RefRead, error) {
	defer s.around()()
	return s.got, s.err
}

func (s stubReads) list(wait.Deadline, db.Read[[]agent.Ref]) ([]agent.Ref, error) {
	defer s.around()()
	return s.ledger, s.err
}

func (s stubReads) pin(wait.Deadline, db.Write[agentcompose.PinMade]) (agentcompose.PinMade, error) {
	defer s.around()()
	return s.made, s.err
}

// TestReadRefsRaises: the read bracket ends every read with the one EndRead
// of the sequence it answered (DESIGN 6.4 "Agent ref counters", amendment
// 559; agent-ref G, L): a get that answered raises to the ref's sequence, an
// unauthorized or failed one raises nothing; the ledger raises to the
// largest it read, before any membership filter, and an empty one leaves no
// entry; a pin made raises to its ref's sequence, a failed one nothing.
// Each read is in flight inside its window and none after; a read of a
// thread with nothing stored leaves no entry (legacy: store.go:199-219,
// :235, :308).
func TestReadRefsRaises(t *testing.T) {
	failed := errors.New("failed")
	cases := []struct {
		name  string
		rd    refRead
		stub  stubReads
		want  int64
		entry bool
	}{
		{"get answered", getRef("t", "r7_x"), stubReads{got: agentcompose.RefRead{Ref: agent.Ref{Sequence: 7}, Authorized: true}}, 7, true},
		{"get unauthorized", getRef("t", "r7_x"), stubReads{got: agentcompose.RefRead{Ref: agent.Ref{Sequence: 7}}}, 0, false},
		{"get failed", getRef("t", "r7_x"), stubReads{err: failed}, 0, false},
		{"ledger", ledgerRef("t"), stubReads{ledger: []agent.Ref{{Sequence: 2}, {Sequence: 7}, {Sequence: 7}, {Sequence: 3}}}, 7, true},
		{"empty ledger", ledgerRef("t"), stubReads{}, 0, false},
		{"ledger failed", ledgerRef("t"), stubReads{ledger: []agent.Ref{{Sequence: 9}}, err: failed}, 0, false},
		{"pin made", pinRef(agentstore.NewPin{Thread: "t", Ref: "r5_x"}), stubReads{made: agentcompose.PinMade{Seq: 5}}, 5, true},
		{"pin failed", pinRef(agentstore.NewPin{Thread: "t", Ref: "r5_x"}), stubReads{made: agentcompose.PinMade{Seq: 5}, err: failed}, 0, false},
	}
	for _, tc := range cases {
		clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
		c := NewRefCounters()
		calls := 0
		var during refCounter
		tc.stub.calls = &calls
		tc.stub.before = func() { during, _ = entry(c, 1, "t") }
		_, err := readRefs(c, clk, tc.stub, wait.Cleanup.Start(clk), 1, tc.rd)
		if !errors.Is(err, tc.stub.err) || calls != 1 {
			t.Fatalf("%s: answered %v after %d reads", tc.name, err, calls)
		}
		if during.reads != 1 {
			t.Fatalf("%s: in the read's window %+v, want one read in flight", tc.name, during)
		}
		e, ok := entry(c, 1, "t")
		if ok != tc.entry || e.n != tc.want || e.raised != tc.want || e.reads != 0 {
			t.Fatalf("%s: left %v %+v, want N = %d", tc.name, ok, e, tc.want)
		}
	}
}

// TestReadRefsRefusedBesideSeeded: with a seeded reservation of the thread
// in flight, the read bracket under a deadline made from wait.TryOnly runs
// no read, changes no entry and answers the wait's timeout, the read's
// failure at its site (amendment 559); a read of another thread, or once the
// reservation ended, runs.
func TestReadRefsRefusedBesideSeeded(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	c := NewRefCounters()
	seedRead(c, 1, "t", 2, clk.Now())
	floor := c.Reserve(1, "t", 2, clk.Now())
	before, _ := entry(c, 1, "t")
	calls := 0
	stub := stubReads{got: agentcompose.RefRead{Ref: agent.Ref{Sequence: 3}, Authorized: true}, calls: &calls}
	_, err := readRefs(c, clk, stub, wait.TryOnly.Start(clk), 1, getRef("t", "r3_x"))
	if !errors.Is(err, wait.ErrTimeout) || calls != 0 {
		t.Fatalf("beside a seeded block: %v after %d reads", err, calls)
	}
	if after, _ := entry(c, 1, "t"); after != before {
		t.Fatalf("the refused read changed the entry: %+v -> %+v", before, after)
	}
	if _, err := readRefs(c, clk, stub, wait.TryOnly.Start(clk), 1, getRef("u", "r3_x")); err != nil || calls != 1 {
		t.Fatalf("another thread's read: %v after %d reads", err, calls)
	}
	if !c.Settle(1, "t", floor, 2, 3, clk.Now()) {
		t.Fatal("the last seeded settle did not answer the notify")
	}
	if _, err := readRefs(c, clk, stub, wait.TryOnly.Start(clk), 1, getRef("t", "r3_x")); err != nil || calls != 2 {
		t.Fatalf("after the settle: %v after %d reads", err, calls)
	}
	if e, _ := entry(c, 1, "t"); e.n != 3 || e.reads != 0 {
		t.Fatalf("after the read %+v", e)
	}
}
