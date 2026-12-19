package access

import (
	"errors"
	"fmt"
	"sort"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/repofs/states"
)

// Spec is the whole set of one operation's lifecycle lease. There is no call
// that adds to a lease (DESIGN 6.6, "one lease call per operation").
type Spec struct {
	// Location is the Storage Location of the operation; zero for none. It is
	// held shared for an operation on one of its Repositories, exclusive for an
	// operation on the Location itself.
	Location          id.ID
	LocationExclusive bool
	// Paths are target paths of a create or adopt, exclusive, already keyed
	// under the volume's rules by the caller (amendment 096).
	Paths []string
	// Repositories are exclusive, taken in UUID order.
	Repositories []id.ID
}

type leaseKey struct {
	key  string
	mode states.LeaseMode
}

// keys is the acquisition order: Location, then target paths, then
// Repositories by UUID, each once.
func (sp Spec) keys() []leaseKey {
	var out []leaseKey
	if !sp.Location.IsZero() {
		m := states.Shared
		if sp.LocationExclusive {
			m = states.Exclusive
		}
		out = append(out, leaseKey{"location/" + sp.Location.String(), m})
	}
	paths := append([]string(nil), sp.Paths...)
	sort.Strings(paths)
	for i, p := range paths {
		if i > 0 && p == paths[i-1] {
			continue
		}
		out = append(out, leaseKey{"path/" + p, states.Exclusive})
	}
	repos := make([]string, 0, len(sp.Repositories))
	for _, r := range sp.Repositories {
		repos = append(repos, r.String())
	}
	sort.Strings(repos)
	for i, r := range repos {
		if i > 0 && r == repos[i-1] {
			continue
		}
		out = append(out, leaseKey{"repo/" + r, states.Exclusive})
	}
	return out
}

type taken struct {
	key    string
	ticket states.Ticket
}

// Lease is one held lifecycle lease. Release is idempotent.
type Lease struct {
	c     *Coordinator
	st    *cell.Cell[leaseState]
	taken []taken
}

type leaseState struct{ released bool }

// Live reports a lease not yet released.
func (l *Lease) Live() bool {
	if l == nil {
		return false
	}
	return !cell.Do(l.st, func(s *leaseState) bool { return s.released })
}

// HoldsRepository reports whether this live lease holds r as an exclusive
// Repository key, that is, r was among its Spec's Repositories (DESIGN 6.6,
// amendment 481). A nil or released lease holds nothing. The Location's id is
// held under "location/", never "repo/", so it is not a Repository here.
func (l *Lease) HoldsRepository(r id.ID) bool {
	if !l.Live() {
		return false
	}
	key := "repo/" + r.String()
	for _, t := range l.taken {
		if t.key == key {
			return true
		}
	}
	return false
}

// Release gives every key back, last first, and wakes the waiters it grants.
func (l *Lease) Release() {
	if l == nil {
		return
	}
	if cell.Do(l.st, func(s *leaseState) bool { was := s.released; s.released = true; return was }) {
		return
	}
	l.c.giveBack(l.taken)
}

func (c *Coordinator) giveBack(ts []taken) {
	cell.Do(c.st, func(s *state) struct{} { s.giveBackTickets(ts); return struct{}{} })
	c.sig.Notify()
}

// AcquireLifecycle takes the whole set of sp, waiting in FIFO order per key
// until dl. A deadline of budget TryOnly never queues past the instant it is
// called, and no wait outlasts wait.Lease. After Quiesce it answers ErrStopped. A deadline already
// cancelled takes no key: ErrBusy and wait.ErrCancelled. A wait that ends answers an
// error that is ErrBusy and the deadline's own (wait.ErrTimeout,
// wait.ErrCancelled). What was taken is given back on failure.
func (c *Coordinator) AcquireLifecycle(dl wait.Deadline, sp Spec) (*Lease, error) {
	if !cell.Do(c.st, func(s *state) bool { return s.beginLifecycle() }) {
		return nil, ErrStopped
	}
	dl = dl.Within(wait.Lease) // DESIGN 6.6: the lease wait is bounded by Lease
	var got []taken
	for _, k := range sp.keys() {
		// A cancelled deadline is refused before the key is queued, as the old
		// acquire refused an ended context before it read the lock
		// (legacy: server/internal/storage/access/coordinator.go:360-362). A
		// passed instant is not: TryOnly still takes a free key once.
		if errors.Is(dl.Err(), wait.ErrCancelled) {
			c.giveBack(got)
			return nil, fmt.Errorf("%w: lifecycle lease %s: %w", ErrBusy, k.key, wait.ErrCancelled)
		}
		t, err := c.take(dl, k)
		if err != nil {
			c.giveBack(got)
			return nil, err
		}
		got = append(got, taken{k.key, t})
	}
	return &Lease{c: c, st: cell.New(leaseState{}), taken: got}, nil
}

func (c *Coordinator) take(dl wait.Deadline, k leaseKey) (states.Ticket, error) {
	w := c.sig.Waiter()
	t := cell.Do(c.st, func(s *state) states.Ticket { return s.queueFor(k.key, k.mode) })
	withdraw := func() {
		cell.Do(c.st, func(s *state) struct{} { s.withdrawTicket(k.key, t); return struct{}{} })
		c.sig.Notify()
	}
	for {
		switch cell.Do(c.st, func(s *state) int { return s.progress(k.key, t) }) {
		case granted:
			return t, nil
		case stoppedWhileWaiting:
			withdraw()
			return 0, ErrStopped
		}
		if err := w.Wait(dl); err != nil {
			withdraw()
			return 0, fmt.Errorf("%w: lifecycle lease %s: %w", ErrBusy, k.key, err)
		}
	}
}

// Quiesce refuses every later AcquireLifecycle (ErrStopped), ends the waits of
// those queued, and waits until no lifecycle lease is held or being taken. It
// returns a Quiesced only when that happened; call it again after a timeout.
func (c *Coordinator) Quiesce(dl wait.Deadline) (Quiesced, error) {
	w := c.sig.Waiter()
	cell.Do(c.st, func(s *state) struct{} { s.stop(); return struct{}{} })
	c.sig.Notify()
	for {
		if cell.Do(c.st, func(s *state) bool { return s.idle() }) {
			return Quiesced{c: c}, nil
		}
		if err := w.Wait(dl); err != nil {
			if cell.Do(c.st, func(s *state) bool { return s.idle() }) {
				return Quiesced{c: c}, nil
			}
			return Quiesced{}, err
		}
	}
}

// Quiesced proves that Quiesce returned nil: no lease is held and none can be
// taken. Its fields are unexported; only Quiesce makes a non-zero one.
type Quiesced struct{ c *Coordinator }

// IsZero reports a Quiesced that proves nothing.
func (q Quiesced) IsZero() bool { return q.c == nil }
