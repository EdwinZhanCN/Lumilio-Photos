package states

import (
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

func TestTablesConformToMachineFiles(t *testing.T) {
	tabletest.Conform(t, BarrierTable)
	tabletest.Conform(t, LeaseTable)
	tabletest.Conform(t, OwnTable)
}

func allows[S, E comparable](t *testing.T, tb *table.Table[S, E], from S, ev E, to S) {
	t.Helper()
	outs, ref := tb.Step(from, ev)
	if ref != nil {
		t.Fatalf("%s: (%v, %v) refused: %v", tb.Name(), from, ev, ref)
	}
	for _, o := range outs {
		if o.State == to {
			return
		}
	}
	t.Fatalf("%s: (%v, %v) -> %v is not among %v", tb.Name(), from, ev, to, outs)
}

// The cells of repository-access-barrier that carry a decision, one by one.
// A case that wants a refusal wants the gate unchanged and the table's own
// refusal; one that does not wants a next state among the cell's outcomes.
func TestBarrierCells(t *testing.T) {
	type cell struct {
		g       Gate
		do      func(Gate) (Gate, error)
		ev      BarrierEvent
		refused bool
		want    BarrierState
	}
	admit := func(seq uint64) func(Gate) (Gate, error) { return func(g Gate) (Gate, error) { return g.Admit(seq) } }
	ok := func(f func(Gate) (Gate, bool)) func(Gate) (Gate, error) {
		return func(g Gate) (Gate, error) {
			next, took := f(g)
			if !took {
				return next, errNotTaken
			}
			return next, nil
		}
	}
	rel := ok(func(g Gate) (Gate, bool) { return g.Release() })
	enter := ok(func(g Gate) (Gate, bool) { return g.Enter(), true })
	leave := ok(func(g Gate) (Gate, bool) { return g.Leave() })
	cases := []cell{
		// admit-handle: a current cutover (amendment 532: the sequence is not below Committed)
		{Gate{0, 0, 0}, admit(0), BarrierEAdmitHandle, false, BarrierOpenBusy},
		{Gate{0, 0, 3}, admit(3), BarrierEAdmitHandle, false, BarrierOpenBusy},
		{Gate{0, 0, 3}, admit(4), BarrierEAdmitHandle, false, BarrierOpenBusy},
		{Gate{0, 2, 0}, admit(0), BarrierEAdmitHandle, false, BarrierOpenBusy},
		{Gate{0, 2, 5}, admit(5), BarrierEAdmitHandle, false, BarrierOpenBusy},
		{Gate{1, 1, 0}, admit(0), BarrierEAdmitHandle, true, BarrierBarrierDraining},
		{Gate{1, 0, 0}, admit(0), BarrierEAdmitHandle, true, BarrierBarrierDrained},
		// admit-handle: a stale cutover is refused first, in every state
		{Gate{0, 0, 1}, admit(0), BarrierEAdmitHandle, true, BarrierOpenIdle},
		{Gate{0, 3, 7}, admit(6), BarrierEAdmitHandle, true, BarrierOpenBusy},
		{Gate{2, 1, 1}, admit(0), BarrierEAdmitHandle, true, BarrierBarrierDraining},
		{Gate{1, 0, 9}, admit(2), BarrierEAdmitHandle, true, BarrierBarrierDrained},
		{Gate{0, 2, 0}, rel, BarrierEReleaseHandle, false, BarrierOpenBusy},
		{Gate{0, 1, 0}, rel, BarrierEReleaseHandle, false, BarrierOpenIdle},
		{Gate{1, 2, 0}, rel, BarrierEReleaseHandle, false, BarrierBarrierDraining},
		{Gate{1, 1, 0}, rel, BarrierEReleaseHandle, false, BarrierBarrierDrained},
		{Gate{0, 0, 0}, rel, BarrierEReleaseHandle, true, BarrierOpenIdle},
		{Gate{1, 0, 0}, rel, BarrierEReleaseHandle, true, BarrierBarrierDrained},
		{Gate{0, 0, 0}, enter, BarrierEEnterBarrier, false, BarrierBarrierDrained},
		{Gate{0, 3, 0}, enter, BarrierEEnterBarrier, false, BarrierBarrierDraining},
		{Gate{1, 1, 0}, enter, BarrierEEnterBarrier, false, BarrierBarrierDraining},
		{Gate{2, 0, 0}, enter, BarrierEEnterBarrier, false, BarrierBarrierDrained},
		{Gate{1, 1, 0}, leave, BarrierELeaveBarrier, false, BarrierOpenBusy},
		{Gate{2, 1, 0}, leave, BarrierELeaveBarrier, false, BarrierBarrierDraining},
		{Gate{1, 0, 0}, leave, BarrierELeaveBarrier, false, BarrierOpenIdle},
		{Gate{2, 0, 0}, leave, BarrierELeaveBarrier, false, BarrierBarrierDrained},
		{Gate{0, 0, 0}, leave, BarrierELeaveBarrier, true, BarrierOpenIdle},
		{Gate{0, 1, 0}, leave, BarrierELeaveBarrier, true, BarrierOpenBusy},
	}
	for _, c := range cases {
		next, err := c.do(c.g)
		outs, ref := BarrierTable.Step(c.g.State(), c.ev)
		if c.refused {
			if err == nil {
				t.Errorf("%+v %s: taken to %+v, want a refusal", c.g, c.ev, next)
				continue
			}
			if ref == nil {
				t.Errorf("%+v %s: refused (%v) where the table does not refuse", c.g, c.ev, err)
			}
			// A refused cell leaves the gate alone.
			if next != c.g || next.State() != c.want {
				t.Errorf("%+v %s: refused but changed to %+v", c.g, c.ev, next)
			}
			continue
		}
		if err != nil {
			t.Errorf("%+v %s: refused: %v", c.g, c.ev, err)
			continue
		}
		if next.State() != c.want {
			t.Errorf("%+v %s: state %s, want %s", c.g, c.ev, next.State(), c.want)
		}
		if next.Committed != c.g.Committed {
			t.Errorf("%+v %s: Committed changed to %d", c.g, c.ev, next.Committed)
		}
		if !slices.ContainsFunc(outs, func(o table.Outcome[BarrierState]) bool { return o.State == next.State() }) {
			t.Errorf("%+v %s: %s is not among the table's outcomes %v", c.g, c.ev, next.State(), outs)
		}
	}
	if err := (Gate{Maintenance: 1}).LocationCheck(); !errors.Is(err, ErrBusy) {
		t.Errorf("location-check under a barrier = %v", err)
	}
	if err := (Gate{InFlight: 4}).LocationCheck(); err != nil {
		t.Errorf("location-check open = %v", err)
	}
	if !(Gate{Maintenance: 1}).Drained() || (Gate{}).Drained() || (Gate{1, 1, 0}).Drained() {
		t.Error("Drained does not match the drain cells")
	}
}

var errNotTaken = errors.New("not taken")

// A refused admit-handle is the table's refusal, wrapped in ErrBusy, and the
// stale cutover is named before the barrier (amendment 532).
func TestAdmitRefusalIsTheTables(t *testing.T) {
	for _, g := range []Gate{{0, 0, 2}, {0, 1, 2}, {1, 1, 2}, {1, 0, 2}} {
		_, err := g.Admit(1)
		var ref *table.Refusal
		if !errors.Is(err, ErrBusy) || !errors.As(err, &ref) || ref.State != string(g.State()) || ref.Event != string(BarrierEAdmitHandle) {
			t.Errorf("%+v stale: %v", g, err)
		}
		if !strings.Contains(err.Error(), "stale cutover, sequence 1 is below the committed 2") {
			t.Errorf("%+v stale: the cutover is not named first: %v", g, err)
		}
	}
	for _, g := range []Gate{{1, 1, 0}, {1, 0, 0}} {
		_, err := g.Admit(0)
		var ref *table.Refusal
		if !errors.Is(err, ErrBusy) || !errors.As(err, &ref) || strings.Contains(err.Error(), "stale cutover, sequence") {
			t.Errorf("%+v barrier: %v", g, err)
		}
	}
}

// Commit records the sequence, never lowers it, and changes no state.
func TestGateCommit(t *testing.T) {
	g := Gate{InFlight: 2}
	g = g.Commit(3)
	if g.Committed != 3 || g.State() != BarrierOpenBusy || g.InFlight != 2 {
		t.Fatalf("commit 3: %+v", g)
	}
	if g = g.Commit(1); g.Committed != 3 {
		t.Fatalf("a lower commit lowered the sequence: %+v", g)
	}
	if _, err := g.Admit(2); !errors.Is(err, ErrBusy) {
		t.Fatalf("a handle from before the commit: %v", err)
	}
	if next, err := g.Admit(3); err != nil || next.InFlight != 3 {
		t.Fatalf("a handle from after the commit: %+v %v", next, err)
	}
}

// Property: any sequence of events keeps the counts non-negative, and every
// step the functions take is a step the table allows; a refusal is one the
// table may make and changes nothing.
func TestBarrierRandomWalkFollowsTable(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	g := Gate{}
	var seq uint64 // the coordinator's sequence: Commit raises it
	for i := 0; i < 20000; i++ {
		before := g
		var ev BarrierEvent
		var ok bool
		switch rng.IntN(5) {
		case 0:
			ev = BarrierEAdmitHandle
			// a handle reads a sequence at or before the current one
			h := seq - uint64(rng.IntN(int(min(seq, 2))+1))
			var err error
			g, err = g.Admit(h)
			ok = err == nil
			if h < before.Committed && ok {
				t.Fatalf("step %d: a stale handle (%d < %d) was admitted", i, h, before.Committed)
			}
		case 1:
			ev = BarrierEReleaseHandle
			g, ok = g.Release()
		case 2:
			ev = BarrierEEnterBarrier
			g, ok = g.Enter(), true
		case 3:
			ev = BarrierELeaveBarrier
			g, ok = g.Leave()
		default:
			seq++
			g = g.Commit(seq)
			continue
		}
		outs, ref := BarrierTable.Step(before.State(), ev)
		if !ok {
			if ref == nil {
				t.Fatalf("step %d %s from %s: refused where the table does not refuse", i, ev, before.State())
			}
			if g != before {
				t.Fatalf("step %d %s: refused but changed %+v to %+v", i, ev, before, g)
			}
		} else if !slices.ContainsFunc(outs, func(o table.Outcome[BarrierState]) bool { return o.State == g.State() }) {
			t.Fatalf("step %d %s: %s -> %s not in %v", i, ev, before.State(), g.State(), outs)
		}
		if g.Maintenance < 0 || g.InFlight < 0 {
			t.Fatalf("negative counts %+v", g)
		}
		// A drained gate admits nobody until every barrier left.
		if g.Maintenance > 0 {
			if _, err := g.Admit(seq); !errors.Is(err, ErrBusy) {
				t.Fatalf("admitted under a barrier: %+v", g)
			}
		}
	}
}

func TestLeaseCells(t *testing.T) {
	l := NewLease()
	if l.State() != LeaseFree {
		t.Fatal("not free")
	}
	// free x acquire-exclusive
	if !l.Acquire(1, Exclusive) || l.State() != LeaseExclusiveHeld {
		t.Fatal("free x acquire-exclusive")
	}
	// exclusive-held x acquire-shared queues
	if l.Acquire(2, Shared) || l.Acquire(3, Shared) || l.Acquire(4, Exclusive) || l.Acquire(5, Shared) {
		t.Fatal("must queue behind an exclusive holder")
	}
	// release-exclusive grants the run of shared waiters at the head (FIFO)
	g, ok := l.Release(1)
	if !ok || !slices.Equal(g, []Ticket{2, 3}) || l.State() != LeaseSharedHeld {
		t.Fatalf("release-exclusive: granted %v ok=%v state %s", g, ok, l.State())
	}
	// shared-held: a new shared request queues behind the exclusive waiter
	if l.Acquire(6, Shared) {
		t.Fatal("a shared request overtook an exclusive waiter")
	}
	// release-shared while others remain
	if g, _ := l.Release(2); len(g) != 0 || l.State() != LeaseSharedHeld {
		t.Fatalf("release-shared with holders left: %v %s", g, l.State())
	}
	// last shared released: the exclusive waiter heads the queue
	g, _ = l.Release(3)
	if !slices.Equal(g, []Ticket{4}) || l.State() != LeaseExclusiveHeld {
		t.Fatalf("shared to exclusive: %v %s", g, l.State())
	}
	// wait-timeout of a queued waiter removes it and grants what it kept behind
	l2 := NewLease()
	l2.Acquire(1, Shared)
	l2.Acquire(2, Exclusive)
	l2.Acquire(3, Shared)
	g, was := l2.Withdraw(2)
	if was || !slices.Equal(g, []Ticket{3}) || l2.State() != LeaseSharedHeld {
		t.Fatalf("withdraw of the exclusive waiter: %v %v %s", g, was, l2.State())
	}
	// wait-timeout of a waiter granted before its wait returned gives it back
	l3 := NewLease()
	l3.Acquire(1, Exclusive)
	l3.Acquire(2, Exclusive)
	l3.Release(1) // 2 is granted
	g, was = l3.Withdraw(2)
	if !was || len(g) != 0 || l3.State() != LeaseFree {
		t.Fatalf("withdraw of a granted waiter: %v %v %s", g, was, l3.State())
	}
	// release without a holder is refused, in every state
	if _, ok := l3.Release(9); ok {
		t.Fatal("release without a holder")
	}
	for _, ev := range []LeaseEvent{LeaseEReleaseExclusive, LeaseEReleaseShared} {
		if _, ref := LeaseTable.Step(LeaseFree, ev); ref == nil {
			t.Errorf("table allows %s in free", ev)
		}
	}
}

// Property: at most one exclusive holder and never together with a shared one;
// every granted ticket was asked for; grants are in arrival order among
// waiters; the lease never sticks (once everything is released it is free);
// each state change is an outcome of the table's cell.
func TestLeaseRandomWalk(t *testing.T) {
	for seed := uint64(0); seed < 40; seed++ {
		rng := rand.New(rand.NewPCG(seed, 99))
		l := NewLease()
		mode := map[Ticket]LeaseMode{}
		var held, waiting []Ticket
		var next Ticket
		var arrival []Ticket // waiters in arrival order
		remove := func(s []Ticket, t Ticket) []Ticket {
			return slices.DeleteFunc(s, func(x Ticket) bool { return x == t })
		}
		applyGrants := func(g []Ticket) {
			// grants come in arrival order: a granted ticket is the oldest waiter still queued
			for _, tk := range g {
				if len(arrival) == 0 || arrival[0] != tk {
					t.Fatalf("seed %d: ticket %d granted out of arrival order (queue %v)", seed, tk, arrival)
				}
				arrival = arrival[1:]
				waiting = remove(waiting, tk)
				held = append(held, tk)
			}
		}
		for i := 0; i < 400; i++ {
			before := l.State()
			var ev LeaseEvent
			switch r := rng.IntN(10); {
			case r < 4:
				next++
				m := Shared
				ev = LeaseEAcquireShared
				if rng.IntN(2) == 0 {
					m, ev = Exclusive, LeaseEAcquireExclusive
				}
				mode[next] = m
				if l.Acquire(next, m) {
					held = append(held, next)
				} else {
					waiting = append(waiting, next)
					arrival = append(arrival, next)
				}
			case r < 8 && len(held) > 0:
				tk := held[rng.IntN(len(held))]
				held = remove(held, tk)
				ev = LeaseEReleaseShared
				if mode[tk] == Exclusive {
					ev = LeaseEReleaseExclusive
				}
				g, ok := l.Release(tk)
				if !ok {
					t.Fatalf("seed %d: release of a held ticket refused", seed)
				}
				applyGrants(g)
			case len(waiting) > 0:
				tk := waiting[rng.IntN(len(waiting))]
				ev = LeaseEWaitTimeout
				waiting = remove(waiting, tk)
				arrival = remove(arrival, tk)
				g, was := l.Withdraw(tk)
				if was {
					t.Fatalf("seed %d: queued waiter reported granted", seed)
				}
				applyGrants(g)
			default:
				continue
			}
			after := l.State()
			if ev == LeaseEWaitTimeout || ev == LeaseEReleaseShared || ev == LeaseEReleaseExclusive || ev == LeaseEAcquireShared || ev == LeaseEAcquireExclusive {
				outs, ref := LeaseTable.Step(before, ev)
				if ref != nil || !slices.ContainsFunc(outs, func(o table.Outcome[LeaseState]) bool { return o.State == after }) {
					t.Fatalf("seed %d step %d: %s x %s -> %s not allowed (%v, %v)", seed, i, before, ev, after, outs, ref)
				}
			}
			ex, sh := 0, 0
			for _, tk := range held {
				if mode[tk] == Exclusive {
					ex++
				} else {
					sh++
				}
				if !l.Holds(tk) {
					t.Fatalf("seed %d: ticket %d lost its lease", seed, tk)
				}
			}
			if ex > 1 || (ex == 1 && sh > 0) {
				t.Fatalf("seed %d: %d exclusive with %d shared", seed, ex, sh)
			}
			if l.Queued() != len(waiting) {
				t.Fatalf("seed %d: queue %d, model %d", seed, l.Queued(), len(waiting))
			}
			// No stuck head: the head waiter would not fit right now.
			if len(waiting) > 0 && len(held) == 0 {
				t.Fatalf("seed %d: waiters %v with nothing held", seed, waiting)
			}
		}
		for len(held) > 0 {
			tk := held[0]
			held = held[1:]
			g, _ := l.Release(tk)
			applyGrants(g)
		}
		if l.State() != LeaseFree || l.Queued() != 0 {
			t.Fatalf("seed %d: not free at the end: %s queue %d", seed, l.State(), l.Queued())
		}
	}
}

func TestOwnershipCells(t *testing.T) {
	o := NewOwnership()
	// ownership-off: claim is a no-op, release-all is a no-op
	if c := o.DecideClaim("/a", "i1"); c.Kind != ClaimNoop || o.State("/a") != OwnOwnershipOff {
		t.Fatalf("off x claim: %+v", c)
	}
	allows(t, OwnTable, OwnOwnershipOff, OwnEClaim, OwnOwnershipOff)
	if keys := o.ReleaseAll(); len(keys) != 0 || o.On() {
		t.Fatalf("off x release-all: %v", keys)
	}
	if err := o.AcquireAll(); err != nil || o.State("/a") != OwnUnclaimed {
		t.Fatalf("acquire-all: %v", err)
	}
	// unclaimed x acquire-all: refused
	if err := o.AcquireAll(); !errors.Is(err, ErrOwnershipActive) {
		t.Fatalf("second acquire-all: %v", err)
	}
	if _, ref := OwnTable.Step(OwnUnclaimed, OwnEAcquireAll); ref == nil {
		t.Fatal("table allows acquire-all while on")
	}
	// unclaimed x claim -> held
	if c := o.DecideClaim("/a", "i1"); c.Kind != ClaimTake {
		t.Fatalf("unclaimed x claim: %+v", c)
	}
	o.Hold("/a", "i1")
	if o.State("/a") != OwnHeld {
		t.Fatal("not held")
	}
	// held x claim: no-op
	if c := o.DecideClaim("/a", "i1"); c.Kind != ClaimNoop {
		t.Fatalf("held x claim: %+v", c)
	}
	// follow-moved-tree: the lock file of /a found under /b
	c := o.DecideClaim("/b", "i1")
	if c.Kind != ClaimFollow || c.From != "/a" {
		t.Fatalf("follow: %+v", c)
	}
	o.Follow("/a", "/b")
	if o.State("/a") != OwnUnclaimed || o.State("/b") != OwnHeld || o.Keys() != 1 {
		t.Fatal("re-key did not move the claim")
	}
	// a different lock file under another key is a take, never a follow
	if c := o.DecideClaim("/c", "i2"); c.Kind != ClaimTake {
		t.Fatalf("other identity: %+v", c)
	}
	o.Hold("/c", "i2")
	// detach and undo-release: held -> unclaimed; unclaimed -> unclaimed
	if !o.Release("/c") || o.Release("/c") || o.State("/c") != OwnUnclaimed {
		t.Fatal("detach")
	}
	o.Hold("/z", "i9")
	// release-all returns every key in reverse order and ends in off
	keys := o.ReleaseAll()
	if !slices.Equal(keys, []string{"/z", "/b"}) || o.On() || o.State("/b") != OwnOwnershipOff {
		t.Fatalf("release-all: %v", keys)
	}
	allows(t, OwnTable, OwnHeld, OwnEReleaseAll, OwnOwnershipOff)
	allows(t, OwnTable, OwnUnclaimed, OwnEReleaseAll, OwnOwnershipOff)
	allows(t, OwnTable, OwnHeld, OwnEFollowMovedTree, OwnHeld)
	allows(t, OwnTable, OwnHeld, OwnEDetach, OwnUnclaimed)
	allows(t, OwnTable, OwnHeld, OwnEUndoRelease, OwnUnclaimed)
	allows(t, OwnTable, OwnHeld, OwnEUndoRelease, OwnHeld)
	allows(t, OwnTable, OwnUnclaimed, OwnEClaimContended, OwnUnclaimed)
}

// Property: a random run never holds one lock-file identity under two keys.
func TestOwnershipIdentityUnique(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	o := NewOwnership()
	_ = o.AcquireAll()
	keys := []string{"/a", "/b", "/c", "/d"}
	ids := []string{"1", "2", "3"}
	for i := 0; i < 5000; i++ {
		k, id := keys[rng.IntN(len(keys))], ids[rng.IntN(len(ids))]
		switch rng.IntN(3) {
		case 0, 1:
			switch c := o.DecideClaim(k, id); c.Kind {
			case ClaimTake:
				o.Hold(k, id)
			case ClaimFollow:
				o.Follow(c.From, k)
			case ClaimNoop:
			}
		default:
			o.Release(k)
		}
		seen := map[string]bool{}
		for _, id := range o.held {
			if seen[id] {
				t.Fatalf("identity %s held under two keys: %v", id, o.held)
			}
			seen[id] = true
		}
	}
}
