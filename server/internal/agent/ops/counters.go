package ops

import (
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// refCounter is a thread's counter: N is the largest sequence the
// generation knows the thread holds or reserved, raised the largest sequence
// any raise of the epoch set (the raise inside EndRead and inside Settle; N
// >= raised always, and no give-back goes below it, amendment 558),
// unseeded the floor-0 reservations in flight (amendment 555), seeded the
// reservations of a floor > 0 in flight, reads the reads in flight
// (amendment 559), forgotten that a Forget waits for them (amendment 556),
// touched the last instant a reservation, a read or a raise touched it.
type refCounter struct {
	n         int64
	raised    int64
	unseeded  int
	seeded    int
	reads     int
	forgotten bool
	touched   time.Time
}

// inFlight says whether anything of the entry is in flight: a reservation
// of either kind or a read (amendment 559).
func (e refCounter) inFlight() bool { return e.unseeded > 0 || e.seeded > 0 || e.reads > 0 }

// refCounterBook is the value of the counters' cell. Its methods are the
// cell's steps; each reads no clock and calls no wait (rule cell-leaf). A
// thread with no entry, or whose entry has N = 0, is unseeded.
type refCounterBook map[threadKey]refCounter

// RefCounters is the ref counter of each thread in process memory, one cell
// per generation (DESIGN 6.4 "Agent ref counters", amendments 553, 555, 556,
// 557, 558, 559; no step reads N, so a floor exists only inside numbered;
// legacy: ref/store.go:38-41 scopeRefs.counter). It starts empty, so after a
// restart every thread is unseeded until a create, a get that answered or
// the chat's ledger list raises it (agent-ref H). seededEnded is notified,
// outside the cell step, after every Settle or Release that left an entry
// with no seeded reservation in flight from some (amendment 559): the read
// bracket readRefs waits on it.
type RefCounters struct {
	book        *cell.Cell[refCounterBook]
	seededEnded wait.Signal
}

// NewRefCounters makes an empty book.
func NewRefCounters() *RefCounters {
	return &RefCounters{book: cell.New(refCounterBook{})}
}

// block is a reservation's size: n numbers, never fewer than one (numbered
// reserves 1 for a tool's ref and one per NewRef for the chat, and a chat with
// none reserves nothing; DESIGN 6.4 "Agent ref counters", amendment 557).
func block(n int) int64 { return int64(max(n, 1)) }

// reserve takes the floor of a write of n refs at now. While the thread is
// unseeded, a floor-0 reservation is in flight or a read is in flight, the
// floor is 0 and one more is in flight (the entry made when absent): the
// write numbers its refs from MAX + 1 in its transaction. Otherwise the
// floor is N, N moves n on and one more seeded reservation is in flight
// (amendments 556, 557): the write numbers its refs floor + 1 onward. Either
// way the entry is touched.
func (b refCounterBook) reserve(k threadKey, n int, now time.Time) int64 {
	e := b[k]
	e.touched = now
	// TODO(port): with a read in flight the old mutex numbered this create
	// N + 1 (before the get) or max(N, s) + 1 (after it); MAX + 1 of the
	// rows at its commit can be neither. Only the numbering differs under
	// that race, and no row is overwritten (DESIGN 6.4 "Why (ii) holds for
	// reads", amendment 559; legacy: ref/store.go:104-136, :164-165, :219).
	if e.n == 0 || e.unseeded > 0 || e.reads > 0 {
		e.unseeded++
		b[k] = e
		return 0
	}
	floor := e.n
	e.n += block(n)
	e.seeded++
	b[k] = e
	return floor
}

// ended is one reservation of the floor fewer in flight, never below 0.
func (e refCounter) ended(floor int64) refCounter {
	switch {
	case floor == 0 && e.unseeded > 0:
		e.unseeded--
	case floor > 0 && e.seeded > 0:
		e.seeded--
	}
	return e
}

// put stores e, or removes the entry when a Forget waits for nothing more
// in flight (amendment 556).
func (b refCounterBook) put(k threadKey, e refCounter) {
	if e.forgotten && !e.inFlight() {
		delete(b, k)
		return
	}
	b[k] = e
}

// seededIn is the number of seeded reservations of k in flight, 0 for no
// entry.
func (b refCounterBook) seededIn(k threadKey) int { return b[k].seeded }

// settle follows a reserved write of n refs that committed and created refs,
// seq the largest: the raise to seq and one reservation of its floor fewer in
// flight; a seeded block no later reservation took a number past gives back
// the numbers after seq, but never below a raise (N = max(seq, raised) when
// N = floor + n: a refused pin mention takes no number, amendments 554, 557;
// whatever raised N inside the block, a later create must not take it
// again, amendment 558; legacy: store.go:219, :308, the raise never undone).
// Then a forgotten entry with none in flight is removed. It answers whether
// it left the entry with no seeded reservation in flight from some
// (amendment 559).
func (b refCounterBook) settle(k threadKey, floor int64, n int, seq int64, now time.Time) bool {
	before := b.seededIn(k)
	b.raise(k, seq, now)
	e, ok := b[k]
	if !ok {
		return false
	}
	e = e.ended(floor)
	if floor > 0 && e.n == floor+block(n) {
		e.n = max(seq, e.raised)
	}
	b.put(k, e)
	return before > 0 && b.seededIn(k) == 0
}

// release follows a reserved write of n refs that did not commit or created
// none: one reservation of its floor fewer in flight. A floor of 0 then
// removes an entry left with N = 0 and none in flight; a seeded block is
// given back when it is still the last one, but never below a raise: N
// returns to max(floor, raised) when N is floor + n (amendment 558). Then a
// forgotten entry with none in flight is removed. It answers as settle.
func (b refCounterBook) release(k threadKey, floor int64, n int) bool {
	e, ok := b[k]
	if !ok {
		return false
	}
	before := e.seeded
	e = e.ended(floor)
	if floor == 0 && e.n == 0 && !e.inFlight() {
		delete(b, k)
		return false
	}
	if floor > 0 && e.n == floor+block(n) {
		e.n = max(floor, e.raised)
	}
	b.put(k, e)
	return before > 0 && b.seededIn(k) == 0
}

// raise is N = max(N, seq) and raised = max(raised, seq) at now, the entry
// made when absent; seq 0 is no step. It is a part of settle and endRead,
// never a step of its own (amendment 559: Raise is gone).
func (b refCounterBook) raise(k threadKey, seq int64, now time.Time) {
	if seq <= 0 {
		return
	}
	e := b[k]
	e.n = max(e.n, seq)
	e.raised = max(e.raised, seq)
	e.touched = now
	b[k] = e
}

// beginRead begins a read of k at now: refused, nothing changed, while a
// seeded reservation is in flight; otherwise one more read in flight, the
// entry touched and made with N = 0 when absent (amendment 559).
func (b refCounterBook) beginRead(k threadKey, now time.Time) bool {
	e := b[k]
	if e.seeded > 0 {
		return false
	}
	e.reads++
	e.touched = now
	b[k] = e
	return true
}

// endRead ends a read of k that answered seq (0: it refused, failed or read
// none): one read fewer in flight, never below 0, and the raise to seq.
// Then an entry left with N = 0 and nothing in flight is removed (a read of
// a thread with no stored ref leaves no entry), and so is a forgotten entry
// with nothing in flight (amendment 559).
func (b refCounterBook) endRead(k threadKey, seq int64, now time.Time) {
	b.raise(k, seq, now)
	e, ok := b[k]
	if !ok {
		return
	}
	if e.reads > 0 {
		e.reads--
	}
	if e.n == 0 && !e.inFlight() {
		delete(b, k)
		return
	}
	b.put(k, e)
}

// forget removes the entry, or, with anything in flight, marks it
// forgotten and changes nothing else: the Settle, Release or EndRead that
// ends the last thing in flight removes it (amendments 556, 559).
func (b refCounterBook) forget(k threadKey) {
	e, ok := b[k]
	if !ok {
		return
	}
	e.forgotten = true
	b.put(k, e)
}

// sweep forgets every entry with nothing in flight untouched for more than
// agent.RefTTL at now, and answers how many it forgot.
func (b refCounterBook) sweep(now time.Time) int {
	n := 0
	for k, e := range b {
		if !e.inFlight() && now.Sub(e.touched) > agent.RefTTL {
			delete(b, k)
			n++
		}
	}
	return n
}

// Reserve is the floor of a write of n refs at now (n >= 1); the write ends
// in exactly one Settle or Release of it with the same n. Only the bracket
// numbered calls it, for every create, the chat's included (DESIGN 6.4 "Agent
// ref counters", amendment 557). A seeded floor is handed only while no
// floor-0 write and no read is in flight, so two creates of one counter
// epoch never share a number and no read is in flight beside a seeded write
// (amendments 555, 559; legacy: store.go:104-136, the mutex held through the
// reload, counter++ and the upsert). Reserve never waits.
func (c *RefCounters) Reserve(user owner.UserID, thread string, n int, now time.Time) int64 {
	k := threadKey{user, thread}
	return cell.Do(c.book, func(b *refCounterBook) int64 { return b.reserve(k, n, now) })
}

// Settle follows a reserved write of n refs that committed and created refs,
// seq the largest: the raise to seq, the end of its reservation and the
// numbers of its block past seq given back when no later reservation took
// one, never below a raise of the epoch, in one step; a forgotten entry is
// removed with the last thing in flight (amendments 556, 557, 558). It
// answers whether it left the entry with no seeded reservation in flight
// from some; its caller then notifies seededEnded (amendment 559).
func (c *RefCounters) Settle(user owner.UserID, thread string, floor int64, n int, seq int64, now time.Time) bool {
	k := threadKey{user, thread}
	return cell.Do(c.book, func(b *refCounterBook) bool { return b.settle(k, floor, n, seq, now) })
}

// Release follows a reserved write of n refs that did not commit or created
// none: its reservation ends, a seeded block is given back when no later
// reservation stands, never below a raise of the epoch, and a forgotten
// entry is removed with the last thing in flight (amendments 556, 557, 558;
// legacy: store.go:93-98, :116, the counter moved only after the
// authorization; :219, :308, a raise never undone). It answers as Settle.
func (c *RefCounters) Release(user owner.UserID, thread string, floor int64, n int) bool {
	k := threadKey{user, thread}
	return cell.Do(c.book, func(b *refCounterBook) bool { return b.release(k, floor, n) })
}

// BeginRead begins a read of the thread at now: false, and nothing changed,
// while a seeded reservation of the thread is in flight; otherwise true, one
// more read in flight. Only the read bracket readRefs calls it (DESIGN 6.4
// "Agent ref counters", amendment 559; legacy: store.go:164-165, the mutex
// taken before the row read).
func (c *RefCounters) BeginRead(user owner.UserID, thread string, now time.Time) bool {
	k := threadKey{user, thread}
	return cell.Do(c.book, func(b *refCounterBook) bool { return b.beginRead(k, now) })
}

// EndRead ends a read BeginRead began, seq the sequence it answered: the
// answered ref's, the largest the ledger read before its membership filter,
// or 0 for a read that refused, failed or read none, which raises nothing
// (amendment 559; legacy: store.go:219, :235, :308). Only readRefs calls it.
func (c *RefCounters) EndRead(user owner.UserID, thread string, seq int64, now time.Time) {
	k := threadKey{user, thread}
	cell.Do(c.book, func(b *refCounterBook) struct{} { b.endRead(k, seq, now); return struct{}{} })
}

// Forget follows every committed finish answered cancelled (legacy:
// store.go:277-283, DeleteScope). An entry with anything in flight is
// removed only when the last of it ends, as the old DeleteScope waited on
// the create's and the get's mutex (amendments 556, 559; legacy:
// store.go:104-136, :164-165).
func (c *RefCounters) Forget(user owner.UserID, thread string) {
	k := threadKey{user, thread}
	cell.Do(c.book, func(b *refCounterBook) struct{} { b.forget(k); return struct{}{} })
}

// Sweep is the counters' step of agent-janitor (legacy: store.go:411-420):
// it forgets the entries with nothing in flight untouched past RefTTL.
func (c *RefCounters) Sweep(now time.Time) int {
	return cell.Do(c.book, func(b *refCounterBook) int { return b.sweep(now) })
}
