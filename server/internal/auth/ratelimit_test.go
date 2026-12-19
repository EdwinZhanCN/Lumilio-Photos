package auth

import (
	"errors"
	"fmt"
	"maps"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

func policy(attempts, maxEntries int) RatePolicy {
	return RatePolicy{Attempts: attempts, Window: time.Minute, Lockout: 2 * time.Minute, MaxEntries: maxEntries}
}

func mustBook(t *testing.T, p RatePolicy) *RateBook {
	t.Helper()
	b, err := NewRateBook(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRatePolicyValidate(t *testing.T) {
	for _, p := range []RatePolicy{{}, {Attempts: 1}, {Attempts: 1, Window: 1}, {Attempts: 1, Window: 1, Lockout: 1}, {Attempts: -1, Window: 1, Lockout: 1, MaxEntries: 1}} {
		if _, err := NewRateBook(p); err == nil {
			t.Errorf("%+v", p)
		}
	}
}

func TestRateBookLocksAndRecovers(t *testing.T) {
	now := t0
	b := mustBook(t, policy(3, 10))
	for i := 1; i <= 3; i++ {
		if d := b.Allow("subject", now); !d.Allowed {
			t.Fatalf("attempt %d denied: %+v", i, d)
		}
	}
	if d := b.Allow("subject", now); d.Allowed || d.RetryAfter != 2*time.Minute {
		t.Fatalf("lockout decision = %+v", d)
	}
	now = now.Add(time.Minute)
	if d := b.Allow("subject", now); d.Allowed || d.RetryAfter != time.Minute {
		t.Fatalf("mid-lockout decision = %+v", d)
	}
	now = now.Add(time.Minute)
	if d := b.Allow("subject", now); !d.Allowed {
		t.Fatalf("post-lockout decision = %+v", d)
	}
	if b.State("subject") != RateCounting {
		t.Fatal("the call after the lockout is counted again")
	}
}

func TestRateBookResetAndEmptyKey(t *testing.T) {
	b := mustBook(t, policy(1, 10))
	if !b.Allow("k", t0).Allowed {
		t.Fatal("first")
	}
	b.Reset("k")
	if b.State("k") != RateAbsent || !b.Allow("k", t0).Allowed {
		t.Fatal("a reset forgets the key")
	}
	if d := b.Allow("", t0); d.Allowed || d.RetryAfter != 2*time.Minute {
		t.Fatalf("an empty key is denied with the lockout: %+v", d)
	}
	b.Reset("")
	if b.Len() != 1 {
		t.Fatal("an empty key is never stored")
	}
}

func TestRateBookEvictsTheOldestUnlockedEntry(t *testing.T) {
	now := t0
	b := mustBook(t, policy(2, 2))
	b.Allow("oldest", now)
	b.Allow("newer", now.Add(time.Second))
	if d := b.Allow("incoming", now.Add(2*time.Second)); !d.Allowed {
		t.Fatalf("incoming: %+v", d)
	}
	if b.State("oldest") != RateAbsent || b.State("newer") == RateAbsent || b.State("incoming") == RateAbsent || b.Len() != 2 {
		t.Fatal("the oldest unlocked entry is evicted, the bound holds")
	}
}

func TestRateBookFailsClosedWhenFullOfLockouts(t *testing.T) {
	b := mustBook(t, RatePolicy{Attempts: 1, Window: time.Minute, Lockout: time.Minute, MaxEntries: 1})
	b.Allow("blocked", t0)
	b.Allow("blocked", t0)
	d, ev := b.AllowEvent("new", t0.Add(10*time.Second))
	if d.Allowed || d.RetryAfter != 50*time.Second || ev != RateAllowWhenFull {
		t.Fatalf("%+v %s", d, ev)
	}
	if b.State("new") != RateAbsent || b.Len() != 1 {
		t.Fatal("a refused new key is not stored")
	}
}

func TestRetryAfterSeconds(t *testing.T) {
	for in, want := range map[time.Duration]int64{0: 1, time.Millisecond: 1, time.Second: 1, time.Second + 1: 2, 90 * time.Second: 90} {
		if got := (RateDecision{RetryAfter: in}).RetryAfterSeconds(); got != want {
			t.Errorf("%v -> %d", in, got)
		}
	}
}

// The old limiter is a fixed-window limiter (legacy: limiter.go:123-154): a
// window starts at the first call after the previous window ends, the lockout
// ends, or the entry is new, and each call after a lockout clears the count.
// So the guarantee is Attempts allowed calls per window, not per sliding
// interval: Attempts calls at the end of one window and Attempts more at the
// start of the next are all allowed.
func TestRateBookFixedWindowAllowsABurstAcrossTheBoundary(t *testing.T) {
	p := RatePolicy{Attempts: 3, Window: 10 * time.Second, Lockout: 20 * time.Second, MaxEntries: 4}
	b := mustBook(t, p)
	allowed := 0
	for _, at := range []int{0, 9, 9, 9, 10, 10, 10, 10} {
		if b.Allow("k", t0.Add(time.Duration(at)*time.Second)).Allowed {
			allowed++
		}
	}
	// t=0 opens the window; the t=9 calls are the 2nd and 3rd and the 4th of
	// them is the lockout; the lockout runs to t=29, so t=10 is denied.
	if allowed != 3 {
		t.Fatalf("allowed = %d", allowed)
	}
	// Without a lockout between them: 3 calls end window one, 3 start window two.
	b = mustBook(t, p)
	allowed = 0
	for _, at := range []int{0, 0, 9, 10, 10, 10} {
		if b.Allow("k", t0.Add(time.Duration(at)*time.Second)).Allowed {
			allowed++
		}
	}
	if allowed != 6 {
		t.Fatalf("six calls across the boundary of two windows are all allowed, got %d", allowed)
	}
	// A lockout clears the count: the call at its end opens a fresh window.
	b = mustBook(t, RatePolicy{Attempts: 1, Window: time.Minute, Lockout: 10 * time.Second, MaxEntries: 4})
	b.Allow("k", t0)
	if b.Allow("k", t0.Add(time.Second)).Allowed {
		t.Fatal("lockout")
	}
	if !b.Allow("k", t0.Add(11*time.Second)).Allowed {
		t.Fatal("the call after the lockout is allowed although the first call is within one window of it")
	}
}

// Prune and eviction of keys other than the one called, against the table
// (amendments 423, 486): every entry, kept or not, is held to its cell of
// (from, PruneOrEvict). A current block stays locked_out, a lapsed lockout
// and an idle counting entry become absent, the oldest unblocked entry of a
// full map is evicted, and a counting entry that is neither idle nor the
// oldest is kept (-> counting).
func TestRateBookPruneAndEvictOfOtherKeysFollowTheTable(t *testing.T) {
	m := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	p := RatePolicy{Attempts: 1, Window: time.Minute, Lockout: 5 * time.Minute, MaxEntries: 4} // retention 10m
	keys := [4]string{"lapsed", "stale", "current", "recent"}
	states := func(b *RateBook) [4]RateState {
		var s [4]RateState
		for i, k := range keys {
			s[i] = b.State(k)
		}
		return s
	}
	from := [4]RateState{RateLockedOut, RateCounting, RateLockedOut, RateCounting}
	check := func(b *RateBook, want [4]RateState) {
		t.Helper()
		got := states(b)
		if got != want {
			t.Fatalf("states %v, want %v", got, want)
		}
		for i := range got {
			if !allows(RateTable, from[i], RatePruneOrEvict, got[i]) {
				t.Errorf("%s: (%s, PruneOrEvict) -> %s is not a cell", keys[i], from[i], got[i])
			}
		}
	}
	// Prune, run by a new key at 10m: "lapsed" (blocked until 5m) and
	// "stale" (last touched at 0) are pruned; "current" (blocked until 13m)
	// and "recent" (touched at 9m) are kept.
	b := mustBook(t, p)
	b.Allow("lapsed", m(0))
	b.Allow("lapsed", m(0))
	b.Allow("stale", m(0))
	b.Allow("current", m(8))
	b.Allow("current", m(8))
	b.Allow("recent", m(9))
	if got := states(b); got != from {
		t.Fatalf("setup %v", got)
	}
	b.Allow("new", m(10))
	check(b, [4]RateState{RateAbsent, RateAbsent, RateLockedOut, RateCounting})
	// Eviction, by a new key at 8m on a full book with nothing old enough to
	// prune: the oldest unblocked entry goes (the lapsed lockout); "stale"
	// and "recent", counting and neither idle nor the oldest, and the blocked
	// "current" stay.
	b = mustBook(t, p)
	b.Allow("lapsed", m(0))
	b.Allow("lapsed", m(0))
	b.Allow("stale", m(6))
	b.Allow("current", m(7))
	b.Allow("current", m(7))
	b.Allow("recent", m(7).Add(30*time.Second))
	if got := states(b); got != from {
		t.Fatalf("setup %v", got)
	}
	if d := b.Allow("new", m(8)); !d.Allowed {
		t.Fatalf("new key: %+v", d)
	}
	check(b, [4]RateState{RateAbsent, RateCounting, RateLockedOut, RateCounting})
	if b.Len() != 4 {
		t.Fatal("bound")
	}
	// An evicted counting entry is absent too.
	b2 := mustBook(t, RatePolicy{Attempts: 2, Window: time.Minute, Lockout: time.Minute, MaxEntries: 1})
	b2.Allow("a", t0)
	if b2.State("a") != RateCounting {
		t.Fatal("setup")
	}
	b2.Allow("b", t0.Add(time.Second))
	if b2.State("a") != RateAbsent || b2.State("b") != RateCounting {
		t.Fatal("evicted counting entry")
	}
	if !allows(RateTable, RateCounting, RatePruneOrEvict, RateAbsent) {
		t.Error("(counting, PruneOrEvict) -> absent is not a cell")
	}
}

// The limiter's own transitions are the cells of auth-rate-limit-entry: for
// any sequence of calls and resets, the state of the key before and the event
// the call was lead, by the table, to the state after; the bound is never
// exceeded; and a key is allowed at most Attempts times in one fixed window:
// the entry's own count never exceeds Attempts and an allowed call is inside
// the window its entry holds. (Not Attempts per sliding interval: see
// TestRateBookFixedWindowAllowsABurstAcrossTheBoundary.)
func TestRateBookFollowsItsTable(t *testing.T) {
	type op struct {
		Key   uint8
		Step  uint8
		Reset bool
	}
	prop := func(ops []op) bool {
		p := RatePolicy{Attempts: 3, Window: 10 * time.Second, Lockout: 20 * time.Second, MaxEntries: 4}
		b, _ := NewRateBook(p)
		now := t0
		for _, o := range ops {
			now = now.Add(time.Duration(o.Step%7) * 3 * time.Second)
			key := fmt.Sprintf("k%d", o.Key%6)
			if o.Reset {
				b.Reset(key)
				continue
			}
			before := b.State(key)
			others := map[string]RateState{}
			for k := range uint8(6) {
				if o := fmt.Sprintf("k%d", k); o != key {
					others[o] = b.State(o)
				}
			}
			// Plan reads and changes nothing; its moves are the table's;
			// Apply makes exactly them.
			held := maps.Clone(b.entries)
			c := b.Plan(key, now)
			if !maps.Equal(held, b.entries) {
				t.Logf("Plan of %s changed the book", key)
				return false
			}
			if err := c.Takes(RateTable); err != nil {
				t.Logf("plan of %s: %v", key, err)
				return false
			}
			b.Apply(c)
			d, ev := c.Decision, c.Move.Event
			after := b.State(key)
			if c.Move.From != before || c.Move.To != after {
				t.Logf("move %+v, book %s -> %s", c.Move, before, after)
				return false
			}
			dropped := map[string]bool{}
			for _, m := range c.Dropped {
				if m.From != others[m.Key] || m.Event != RatePruneOrEvict || m.To != RateAbsent {
					t.Logf("drop %+v of an entry in %s", m, others[m.Key])
					return false
				}
				dropped[m.Key] = true
			}
			for o, was := range others {
				if gone := was != RateAbsent && b.State(o) == RateAbsent; gone != dropped[o] {
					t.Logf("%s gone = %v, listed = %v", o, gone, dropped[o])
					return false
				}
			}
			if !allows(RateTable, before, ev, after) {
				t.Logf("(%s, %s) -> %s is not a cell", before, ev, after)
				return false
			}
			// Every other key: a call on a new key runs PruneOrEvict over
			// the book, held cell by cell, the kept entries included; a call
			// on a held key raises no event for the others and changes none.
			for o, was := range others {
				is := b.State(o)
				if before == RateAbsent {
					if !allows(RateTable, was, RatePruneOrEvict, is) {
						t.Logf("%s: (%s, PruneOrEvict) -> %s is not a cell", o, was, is)
						return false
					}
				} else if is != was {
					t.Logf("%s changed %s -> %s on a call of held key %s", o, was, is, key)
					return false
				}
			}
			if b.Len() > p.MaxEntries {
				return false
			}
			if d.Allowed {
				e := b.entries[key]
				if e.attempts < 1 || e.attempts > p.Attempts || !e.blockedUntil.IsZero() ||
					now.Before(e.windowStarted) || !now.Before(e.windowStarted.Add(p.Window)) {
					t.Logf("allowed call with entry %+v at %v", e, now)
					return false
				}
			} else if d.RetryAfter <= 0 {
				return false
			}
		}
		return true
	}
	// Deterministic inputs: 500 sequences from a fixed xorshift stream, after
	// the explicit sequences (the boundary burst that once failed a sliding
	// window property: three calls at t=9s, then three at t=10s).
	explicit := [][]op{
		{{0, 0, false}, {0, 3, false}, {0, 0, false}, {0, 1, false}, {0, 0, false}, {0, 0, false}},
		{{1, 0, false}, {1, 3, false}, {1, 0, false}, {1, 0, false}, {1, 4, false}, {1, 0, false}, {1, 0, false}},
		{{0, 0, false}, {1, 0, false}, {2, 0, false}, {3, 0, false}, {4, 6, false}, {5, 6, false}, {0, 0, true}, {0, 0, false}},
	}
	for i, ops := range explicit {
		if !prop(ops) {
			t.Fatalf("explicit sequence %d", i)
		}
	}
	x := uint64(0x9E3779B97F4A7C15)
	next := func() uint8 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		return uint8(x >> 32)
	}
	for n := 0; n < 500; n++ {
		ops := make([]op, int(next())%80)
		for i := range ops {
			ops[i] = op{Key: next(), Step: next(), Reset: next()%8 == 0}
		}
		if !prop(ops) {
			t.Fatalf("generated sequence %d: %+v", n, ops)
		}
	}
}

// rateTableWith is RateTable with the cell of (from, event) replaced: the
// table of a test that holds the writer to the cell it reads.
func rateTableWith(c table.Cell[RateState, RateEvent]) *table.Table[RateState, RateEvent] {
	var cells []table.Cell[RateState, RateEvent]
	for _, s := range rateStates {
		for _, e := range rateEvents {
			if s == c.From && e == c.Event {
				cells = append(cells, c)
				continue
			}
			outcomes, refusal := RateTable.Step(s, e)
			var to []RateState
			for _, o := range outcomes {
				to = append(to, o.State)
			}
			var ref *table.Refusal
			switch {
			case errors.As(refusal, &ref) && len(to) == 0:
				cells = append(cells, table.Refuse[RateState, RateEvent](s, e, ref.Reason))
			case errors.As(refusal, &ref):
				cells = append(cells, table.Go(s, e, to...).OrRefuse(ref.Reason))
			default:
				cells = append(cells, table.Go(s, e, to...))
			}
		}
	}
	return table.New("auth-rate-limit-entry", rateStates, rateEvents, cells...)
}

// Takes reads every move of a planned call, the dropped entries' too, and
// answers the cell's refusal for a move the cell refuses; the plan has
// changed nothing, so a writer that applies nothing on that error leaves the
// book as it was.
func TestRateCallTakesEveryMoveBeforeApply(t *testing.T) {
	var ref *table.Refusal
	b := mustBook(t, policy(2, 1))
	c := b.Plan("a", t0)
	if c.Move != (RateMove{Key: "a", From: RateAbsent, Event: RateAllowWithinBudget, To: RateCounting}) || len(c.Dropped) != 0 {
		t.Fatalf("plan %+v", c)
	}
	if err := c.Takes(rateTableWith(table.Refuse[RateState, RateEvent](RateAbsent, RateAllowWithinBudget, "test"))); !errors.As(err, &ref) {
		t.Fatalf("own move refused by its cell: %v", err)
	}
	if err := c.Takes(rateTableWith(table.Go(RateAbsent, RateAllowWithinBudget, RateLockedOut))); err == nil || errors.As(err, &ref) {
		t.Fatalf("own move to a state the cell does not name: %v", err)
	}
	if b.Len() != 0 {
		t.Fatal("a plan wrote the book")
	}
	b.Apply(c)
	// A new key on the full book evicts "a": that drop is stepped too.
	c = b.Plan("b", t0.Add(time.Second))
	if len(c.Dropped) != 1 || c.Dropped[0] != (RateMove{Key: "a", From: RateCounting, Event: RatePruneOrEvict, To: RateAbsent}) {
		t.Fatalf("dropped %+v", c.Dropped)
	}
	if err := c.Takes(RateTable); err != nil {
		t.Fatal(err)
	}
	if err := c.Takes(rateTableWith(table.Refuse[RateState, RateEvent](RateCounting, RatePruneOrEvict, "test"))); !errors.As(err, &ref) || ref.Event != string(RatePruneOrEvict) {
		t.Fatalf("eviction refused by its cell: %v", err)
	}
	if b.State("a") != RateCounting || b.State("b") != RateAbsent {
		t.Fatal("a plan wrote the book")
	}
	// An empty key raises no event and plans nothing.
	if c := b.Plan("", t0); c.Move.Event != "" || len(c.Dropped) != 0 || c.Decision.Allowed {
		t.Fatalf("empty key %+v", c)
	}
}
