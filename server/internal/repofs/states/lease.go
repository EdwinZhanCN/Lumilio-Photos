package states

// LeaseMode is how a lease is held.
type LeaseMode uint8

const (
	// Shared is a Storage Location held for an operation on one of its Repositories.
	Shared LeaseMode = iota + 1
	// Exclusive is a Repository, a Storage Location or a target path.
	Exclusive
)

// Ticket names one waiter.
type Ticket uint64

type waiter struct {
	t    Ticket
	mode LeaseMode
}

// Lease is the pure state of one lifecycle lease: the holders and a FIFO queue
// of waiters (repository-lifecycle-lease). Granting is strict FIFO: a shared
// request queues behind an exclusive waiter, and the run of shared waiters at
// the head is granted together.
type Lease struct {
	shared    int
	exclusive bool
	queue     []waiter
	granted   map[Ticket]LeaseMode
}

// NewLease returns a free lease.
func NewLease() *Lease { return &Lease{granted: map[Ticket]LeaseMode{}} }

// State is the machine state.
func (l *Lease) State() LeaseState {
	switch {
	case l.exclusive:
		return LeaseExclusiveHeld
	case l.shared > 0:
		return LeaseSharedHeld
	default:
		return LeaseFree
	}
}

// Queued is the number of waiters.
func (l *Lease) Queued() int { return len(l.queue) }

// Holds reports a ticket granted and not yet released.
func (l *Lease) Holds(t Ticket) bool { _, ok := l.granted[t]; return ok }

// Acquire asks for the lease. It reports whether the ticket holds the lease at
// once; otherwise it is queued and a later Release or Withdraw grants it.
func (l *Lease) Acquire(t Ticket, m LeaseMode) bool {
	if len(l.queue) == 0 && l.canTake(m) {
		l.take(t, m)
		return true
	}
	l.queue = append(l.queue, waiter{t, m})
	return false
}

func (l *Lease) canTake(m LeaseMode) bool {
	if m == Exclusive {
		return !l.exclusive && l.shared == 0
	}
	return !l.exclusive
}

func (l *Lease) take(t Ticket, m LeaseMode) {
	if m == Exclusive {
		l.exclusive = true
	} else {
		l.shared++
	}
	l.granted[t] = m
}

// grant hands the lease to the head of the queue while it fits and returns the
// tickets granted, in order.
func (l *Lease) grant() []Ticket {
	var out []Ticket
	for len(l.queue) > 0 && l.canTake(l.queue[0].mode) {
		w := l.queue[0]
		l.queue = l.queue[1:]
		l.take(w.t, w.mode)
		out = append(out, w.t)
	}
	return out
}

// Release gives the lease back (events release-exclusive, release-shared) and
// returns the tickets granted in the same step. A ticket that holds nothing is
// the table's refusal, reported as ok false.
func (l *Lease) Release(t Ticket) (granted []Ticket, ok bool) {
	m, held := l.granted[t]
	if !held {
		return nil, false
	}
	delete(l.granted, t)
	if m == Exclusive {
		l.exclusive = false
	} else {
		l.shared--
	}
	return l.grant(), true
}

// Withdraw is event wait-timeout: the waiter's wait ended. A waiter still in
// the queue is removed; one granted before its wait returned gives the lease
// back in the same step (amendment 106, remedy a). The tickets granted by the
// step are returned; withdrawn says the ticket had been granted.
func (l *Lease) Withdraw(t Ticket) (granted []Ticket, withdrawn bool) {
	for i, w := range l.queue {
		if w.t == t {
			l.queue = append(l.queue[:i:i], l.queue[i+1:]...)
			return l.grant(), false
		}
	}
	if _, held := l.granted[t]; held {
		g, _ := l.Release(t)
		return g, true
	}
	return nil, false
}
