package auth

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

// RatePolicy is a fixed-window limiter with a lockout after Attempts calls in
// a window. MaxEntries bounds the memory of a RateBook.
type RatePolicy struct {
	Attempts   int
	Window     time.Duration
	Lockout    time.Duration
	MaxEntries int
}

// Validate refuses a policy the old limiter refused to build.
func (p RatePolicy) Validate() error {
	switch {
	case p.Attempts <= 0:
		return errors.New("rate limit attempts must be positive")
	case p.Window <= 0:
		return errors.New("rate limit window must be positive")
	case p.Lockout <= 0:
		return errors.New("rate limit lockout must be positive")
	case p.MaxEntries <= 0:
		return errors.New("rate limit max entries must be positive")
	}
	return nil
}

// RateDecision is the answer of Allow: whether the call may proceed and, when
// it may not, how long the caller should wait.
type RateDecision struct {
	Allowed    bool
	RetryAfter time.Duration
}

// RetryAfterSeconds is RetryAfter rounded up to whole seconds, at least one:
// the `retry_after_seconds` member of `auth/rate-limited`.
func (d RateDecision) RetryAfterSeconds() int64 {
	s := int64((d.RetryAfter + time.Second - 1) / time.Second)
	if s < 1 {
		return 1
	}
	return s
}

type rateEntry struct {
	attempts       int
	windowStarted  time.Time
	blockedUntil   time.Time
	lastAccessedAt time.Time
}

// RateBook is the bounded map of auth-rate-limit-entry, a pure value: it has
// no lock and no clock, and takes the instant of each call. The one holder
// (ops.RateLimiter) keeps it in a cell.Cell (DESIGN 6.4).
type RateBook struct {
	policy  RatePolicy
	entries map[string]rateEntry
}

// NewRateBook builds an empty book for a policy.
func NewRateBook(p RatePolicy) (*RateBook, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &RateBook{policy: p, entries: make(map[string]rateEntry, p.MaxEntries)}, nil
}

// Len is the number of keys the book holds.
func (b *RateBook) Len() int { return len(b.entries) }

// State is the state of auth-rate-limit-entry of a key: absent; locked_out
// while blockedUntil is set, from the call that exhausted the budget until the
// next call after the lockout clears it (so a lapsed lockout is locked_out
// until that call, a prune or an eviction); counting otherwise.
func (b *RateBook) State(key string) RateState {
	e, ok := b.entries[key]
	switch {
	case !ok:
		return RateAbsent
	case !e.blockedUntil.IsZero():
		return RateLockedOut
	default:
		return RateCounting
	}
}

// RateMove is one move of an entry of auth-rate-limit-entry that a call of a
// RateBook makes: the entry of Key goes from From by Event to To.
type RateMove struct {
	Key   string
	From  RateState
	Event RateEvent
	To    RateState
}

// RateCall is one call of a RateBook decided without changing the book: Plan
// reads the book and Apply writes what Plan decided. Between the two the
// writer steps every move through the table (Takes), so no entry is changed
// before its cell is read (DESIGN 5.3).
type RateCall struct {
	Decision RateDecision
	// Dropped are the PruneOrEvict moves of the other entries a call on a
	// new key deletes, each -> absent: the idle ones pruned, then the oldest
	// unblocked one evicted when the book is still full. Kept entries are
	// not listed: they are not written.
	Dropped []RateMove
	// Move is the key's own move. Its Event is empty for an empty key, which
	// raises no event and writes nothing.
	Move RateMove

	entry rateEntry
	store bool
}

// Takes steps every move of the call through t, the dropped entries first:
// nil when each cell names the move's target; else the cell's refusal when it
// names no outcome, or an error of the table when it names other states
// only. A writer calls it before Apply and applies nothing when it fails.
func (c RateCall) Takes(t *table.Table[RateState, RateEvent]) error {
	for _, m := range c.Dropped {
		if err := takesRate(t, m); err != nil {
			return err
		}
	}
	if c.Move.Event == "" {
		return nil
	}
	return takesRate(t, c.Move)
}

func takesRate(t *table.Table[RateState, RateEvent], m RateMove) error {
	outcomes, refusal := t.Step(m.From, m.Event)
	for _, o := range outcomes {
		if o.Kind == table.To && o.State == m.To {
			return nil
		}
	}
	if refusal != nil && len(outcomes) == 0 {
		return refusal
	}
	return fmt.Errorf("%s: the cell of %v x %v does not lead to %v", t.Name(), m.From, m.Event, m.To)
}

// Allow consumes one attempt for key at now. The first Attempts calls in a
// window are allowed and the next one starts the lockout.
func (b *RateBook) Allow(key string, now time.Time) RateDecision {
	d, _ := b.AllowEvent(key, now)
	return d
}

// AllowEvent is Allow and the event of auth-rate-limit-entry the call was,
// for the tests that hold the book to its table: Plan then Apply, unstepped.
// An empty key is denied with the lockout and raises no event.
func (b *RateBook) AllowEvent(key string, now time.Time) (RateDecision, RateEvent) {
	c := b.Plan(key, now)
	b.Apply(c)
	return c.Decision, c.Move.Event
}

// Plan decides one call for key at now and changes nothing.
func (b *RateBook) Plan(key string, now time.Time) RateCall {
	p := b.policy
	if key == "" {
		return RateCall{Decision: RateDecision{RetryAfter: p.Lockout}}
	}
	from := b.State(key)
	c := RateCall{Move: RateMove{Key: key, From: from, To: from}}
	cur, found := b.entries[key]
	if !found {
		c.Dropped = b.planDrops(now)
		if len(b.entries)-len(c.Dropped) >= p.MaxEntries {
			c.Move.Event = RateAllowWhenFull
			c.Decision = RateDecision{RetryAfter: b.shortestBlockedRetry(now)}
			return c
		}
		cur = rateEntry{windowStarted: now}
	}
	c.store = true
	cur.lastAccessedAt = now
	switch {
	case now.Before(cur.blockedUntil):
		c.Move.Event = RateAllowWhileLocked
		c.Decision = RateDecision{RetryAfter: cur.blockedUntil.Sub(now)}
	default:
		c.Move.Event = RateAllowWithinBudget
		if !cur.blockedUntil.IsZero() {
			cur.attempts = 0
			cur.windowStarted = now
			cur.blockedUntil = time.Time{}
			c.Move.Event = RateAllowAfterLockout
		}
		if cur.windowStarted.IsZero() || !now.Before(cur.windowStarted.Add(p.Window)) {
			if found && c.Move.Event == RateAllowWithinBudget {
				c.Move.Event = RateAllowAfterWindow
			}
			cur.attempts = 0
			cur.windowStarted = now
		}
		if cur.attempts >= p.Attempts {
			cur.blockedUntil = now.Add(p.Lockout)
			c.Move.Event = RateAllowBudgetExhausted
			c.Decision = RateDecision{RetryAfter: p.Lockout}
		} else {
			cur.attempts++
			c.Decision = RateDecision{Allowed: true}
		}
	}
	c.entry = cur
	c.Move.To = RateCounting
	if !cur.blockedUntil.IsZero() {
		c.Move.To = RateLockedOut
	}
	return c
}

// Apply writes a call Plan decided on the book as it still is: it deletes
// the dropped entries and stores the key's entry.
func (b *RateBook) Apply(c RateCall) {
	for _, m := range c.Dropped {
		delete(b.entries, m.Key)
	}
	if c.store {
		b.entries[c.Move.Key] = c.entry
	}
}

// Reset forgets all attempts of key: the subject succeeded.
func (b *RateBook) Reset(key string) {
	if key == "" {
		return
	}
	delete(b.entries, key)
}

// planDrops is the PruneOrEvict moves a new key runs at now: the entries that
// are not blocked and have been idle for twice the longer of the window and
// the lockout (pruned), then, when the book would still be full, the least
// recently used entry that is not blocked (evicted). A lapsed lockout
// (blockedUntil passed, no call since) is pruned or evicted like a counting
// entry; only a current block is skipped (amendment 423). The pruned entries
// are listed in key order and eviction ties are broken by key, so that the
// plan does not depend on map order.
func (b *RateBook) planDrops(now time.Time) []RateMove {
	retention := max(b.policy.Window, b.policy.Lockout) * 2
	var drops []RateMove
	var (
		oldestKey  string
		oldestTime time.Time
		have       bool
	)
	for key, e := range b.entries {
		if now.Before(e.blockedUntil) {
			continue
		}
		if !now.Before(e.lastAccessedAt.Add(retention)) {
			drops = append(drops, RateMove{Key: key, From: b.State(key), Event: RatePruneOrEvict, To: RateAbsent})
			continue
		}
		if !have || e.lastAccessedAt.Before(oldestTime) || (e.lastAccessedAt.Equal(oldestTime) && key < oldestKey) {
			oldestKey, oldestTime, have = key, e.lastAccessedAt, true
		}
	}
	slices.SortFunc(drops, func(x, y RateMove) int { return strings.Compare(x.Key, y.Key) })
	if len(b.entries)-len(drops) >= b.policy.MaxEntries && have {
		drops = append(drops, RateMove{Key: oldestKey, From: b.State(oldestKey), Event: RatePruneOrEvict, To: RateAbsent})
	}
	return drops
}

// shortestBlockedRetry is the shortest remaining block of the book, at most
// the lockout: the wait of a new key refused because every entry is blocked.
func (b *RateBook) shortestBlockedRetry(now time.Time) time.Duration {
	retry := b.policy.Lockout
	for _, e := range b.entries {
		if remaining := e.blockedUntil.Sub(now); remaining > 0 && remaining < retry {
			retry = remaining
		}
	}
	return retry
}
