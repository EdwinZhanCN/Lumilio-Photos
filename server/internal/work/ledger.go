// Package work is the delivery machinery of one run generation: the ledger of
// deliveries (an in-memory replacement of the old queue database), the deriver
// that fills it from catalog facts, the dispatcher that runs handlers, and the
// governor that admits their work against the host's resources (DESIGN 7).
//
// It knows no unit: units register derivers, repairs and handlers with it in
// internal/app.
package work

import (
	"sort"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/work/states"
)

// Delivery is what a handler is given: the delivery taken from the ledger.
type Delivery struct {
	Seq     uint64
	Kind    string
	Key     string // the canonical arguments the deriver inserted
	Group   string
	Attempt int // 1-based; this run is already counted
	Created time.Time
}

// Taken is the answer of Ledger.Take (DESIGN 7.4 W3): a delivery, or the
// earliest instant at which a delivery that is not yet due becomes due.
type Taken struct {
	Found    bool
	Delivery Delivery
	Wake     time.Time
	HasWake  bool
}

// Ledger is the record of the deliveries of one run generation (queue-job).
// A restart starts with an empty ledger and the deriver derives everything
// again from the catalog (DESIGN 7.2).
//
// TODO(port): after a restart the old server still reported the deliveries
// completed before it (its queue file kept them for a day); this ledger
// reports zero. If the owner wants the old numbers, the counters are written
// through statefs at shutdown and nothing else changes (DESIGN 7.2).
type Ledger struct {
	clock clock.Clock
	c     *cell.Cell[ledgerState]
	work  wait.Signal
}

// NewLedger returns an empty ledger.
func NewLedger(c clock.Clock) *Ledger {
	st := newLedgerState()
	st.started = c.Now()
	return &Ledger{clock: c, c: cell.New(st)}
}

// Work is the work signal (DESIGN 7.4): the deriver raises it after a pass
// that inserted, each worker has its own Waiter on it.
func (l *Ledger) Work() *wait.Signal { return &l.work }

// Mark is a pass's mark (DESIGN 7.2, amendment 550): the ledger's finish
// number and the mark's number when the pass took it. The zero Mark is no
// mark: an Insert with it inserts nothing.
type Mark struct {
	finish uint64
	n      uint64
}

// Mark begins a pass: it forgets every key recorded as finished and returns
// the current finish number with a new mark number. The deriver takes it
// before it reads anything and hands it to its one Insert.
func (l *Ledger) Mark() Mark {
	return cell.Do(l.c, func(s *ledgerState) Mark { return s.mark() })
}

// Insert adds the deliveries whose kind and arguments equal no active one
// and whose key did not finish since m (queue-job E1) and returns how many
// were new. A kind outside the closed eight is skipped. A mark that is not the
// latest, or the zero Mark, inserts nothing and returns 0: a later pass has
// begun and derives the same facts. There is no insert without a mark.
func (l *Ledger) Insert(m Mark, items []states.Insert) int {
	now := l.clock.Now()
	return cell.Do(l.c, func(s *ledgerState) int { return s.insert(now, m, items) })
}

// Take is one worker's take: one step of the ledger that returns the next
// due delivery, now running, or the earliest instant at which one becomes
// due (queue-job E2).
func (l *Ledger) Take() Taken {
	now := l.clock.Now()
	return cell.Do(l.c, func(s *ledgerState) Taken { return s.take(now) })
}

// Settle records the outcome of a running delivery (queue-job E3 to E8, E12).
// delay is the snooze of states.ResultSnooze. It returns false when no
// delivery with this sequence is running. The caller raises the deriver's
// signal after it returns, never inside it (DESIGN 7.3 (b)).
func (l *Ledger) Settle(seq uint64, r states.Result, lastErr string, delay time.Duration) bool {
	return l.settle(seq, r, lastErr, delay, false)
}

// settle is Settle; floored makes a snooze available no sooner than
// wait.Continuation after a second read of the clock taken after the record's
// instant (work.More, DESIGN 7.4).
func (l *Ledger) settle(seq uint64, r states.Result, lastErr string, delay time.Duration, floored bool) bool {
	now := l.clock.Now()
	if floored {
		floor := wait.Continuation.Start(l.clock).At().Sub(now)
		delay = max(delay, floor)
	}
	r2 := cell.Do(l.c, func(s *ledgerState) [2]bool { return s.settle(now, seq, r, lastErr, delay) })
	if r2[1] {
		// The delivery is active again (a retry or a snooze): idle workers
		// recompute the instant they wait for.
		l.work.Notify()
	}
	return r2[0]
}

// cancel cancels the delivery of this kind and arguments when no worker holds
// it (queue-job E7 on available, scheduled and retryable). A running delivery
// ends through its handler. It is a finish, so the deriver's signal must be
// raised after it returns, never inside it: Dispatcher.Cancel is its one
// caller and does (DESIGN 7.2, 7.3 (b)). TODO(port): the old server has no
// caller of JobCancel; a running delivery is not interrupted from outside.
func (l *Ledger) cancel(kind, key string) bool {
	now := l.clock.Now()
	return cell.Do(l.c, func(s *ledgerState) bool { return s.cancel(now, kind, key) })
}

// Snapshot is the one snapshot of the ledger (amendment 251).
func (l *Ledger) Snapshot() states.LedgerFacts {
	now := l.clock.Now()
	return cell.Do(l.c, func(s *ledgerState) states.LedgerFacts { return s.snapshot(now) })
}

// Violations counts moves the table of queue-job refused. Not zero is a bug.
func (l *Ledger) Violations() int {
	return cell.Do(l.c, func(s *ledgerState) int { return s.violations })
}

type delivery struct {
	seq       uint64
	ins       states.Insert
	state     states.JobState
	attempt   int
	created   time.Time
	notBefore time.Time // zero: none
	scheduled time.Time // the instant shown as scheduled_at
	attempted time.Time // the start of the last attempt; zero: never run
	lastErr   string
	ver       uint64 // bumped when a queued entry of this delivery becomes stale
}

type entry struct {
	d   *delivery
	ver uint64
}

// bucketKey groups the finished deliveries finalized in one minute: fine
// enough that retention is compared to within a minute (DESIGN 7.2).
type bucketKey struct {
	minute int64
	kind   string
	group  string
	state  states.JobState
}

type bucket struct {
	count      int64
	latencySum time.Duration
	runtimeSum time.Duration
	runtimeN   int64
	last       time.Time // the latest finalized_at: the group's last activity
	latest     time.Time // the latest of created, scheduled, attempted, finalized
}

const pruneEvery = time.Minute

// finish is a key's latest finish since the latest mark: its finish number
// and its terminal state.
type finish struct {
	n     uint64
	state states.JobState
}

type ledgerState struct {
	next       uint64
	finishes   uint64            // the finish number: one per move to a terminal state
	marks      uint64            // the latest mark's number; 0: none taken
	finished   map[string]finish // keys finished since the latest mark, by identity
	active     map[string]*delivery
	running    map[uint64]*delivery
	ready      heap[entry]
	timed      heap[entry]
	done       map[bucketKey]*bucket
	samples    []states.ErrorSample
	lastPrune  time.Time
	started    time.Time // the ledger's creation: the queue's activity when it holds nothing
	violations int
}

func newLedgerState() ledgerState {
	return ledgerState{
		active:   map[string]*delivery{},
		finished: map[string]finish{},
		running:  map[uint64]*delivery{},
		done:     map[bucketKey]*bucket{},
		ready: heap[entry]{less: func(a, b entry) bool {
			if a.d.ins.Priority != b.d.ins.Priority {
				return a.d.ins.Priority < b.d.ins.Priority
			}
			if a.d.ins.Rank != b.d.ins.Rank {
				return a.d.ins.Rank < b.d.ins.Rank
			}
			return a.d.seq < b.d.seq
		}},
		timed: heap[entry]{less: func(a, b entry) bool {
			if !a.d.notBefore.Equal(b.d.notBefore) {
				return a.d.notBefore.Before(b.d.notBefore)
			}
			return a.d.seq < b.d.seq
		}},
	}
}

func (s *ledgerState) live(e entry) bool {
	return e.ver == e.d.ver && (e.d.state == states.JobAvailable || e.d.state == states.JobScheduled || e.d.state == states.JobRetryable)
}

// enqueue puts an available, scheduled or retryable delivery where take finds it.
func (s *ledgerState) enqueue(now time.Time, d *delivery) {
	e := entry{d: d, ver: d.ver}
	if d.notBefore.IsZero() || !d.notBefore.After(now) {
		s.ready.push(e)
		return
	}
	s.timed.push(e)
}

func (s *ledgerState) mark() Mark {
	clear(s.finished)
	s.marks++
	return Mark{finish: s.finishes, n: s.marks}
}

func (s *ledgerState) insert(now time.Time, m Mark, items []states.Insert) int {
	if m.n == 0 || m.n != s.marks {
		return 0
	}
	n := 0
	for _, in := range items {
		if !states.KnownKind(in.Kind) {
			continue
		}
		id := in.Identity()
		if f, ok := s.finished[id]; ok && f.n > m.finish {
			// queue-job E1 on a key that finished after the pass's mark:
			// refused(finished since the pass's mark) (amendment 550).
			if states.JobInsertFinished(f.state) != nil {
				s.violations++
			}
			continue
		}
		if cur, ok := s.active[id]; ok {
			// queue-job E1 on an active delivery: refused(unique duplicate).
			if states.JobStep(cur.state, states.JobE1DeriveInsert, cur.state) == nil {
				s.violations++
			}
			continue
		}
		if !in.Priority.Valid() {
			in.Priority = states.Background
		}
		if states.JobStep(states.JobNone, states.JobE1DeriveInsert, states.JobAvailable) != nil {
			s.violations++
			continue
		}
		s.next++
		d := &delivery{seq: s.next, ins: in, state: states.JobAvailable, created: now, scheduled: now,
			notBefore: in.NotBefore}
		if !in.NotBefore.IsZero() && in.NotBefore.After(now) {
			d.scheduled = in.NotBefore
		}
		s.active[id] = d
		s.enqueue(now, d)
		n++
	}
	return n
}

func (s *ledgerState) take(now time.Time) Taken {
	for {
		t, ok := s.timed.peek()
		if !ok {
			break
		}
		if !s.live(t) {
			s.timed.pop()
			continue
		}
		if t.d.notBefore.After(now) {
			break
		}
		s.timed.pop()
		s.ready.push(t)
	}
	for {
		e, ok := s.ready.pop()
		if !ok {
			break
		}
		if !s.live(e) {
			continue
		}
		d := e.d
		if states.JobFetch(d.state, true) != nil {
			s.violations++
			continue
		}
		d.state = states.JobRunning
		d.ver++
		d.attempt++
		d.attempted = now
		d.notBefore = time.Time{}
		s.running[d.seq] = d
		return Taken{Found: true, Delivery: Delivery{Seq: d.seq, Kind: d.ins.Kind, Key: d.ins.Key,
			Group: d.ins.Group, Attempt: d.attempt, Created: d.created}}
	}
	if t, ok := s.timed.peek(); ok {
		// The head of timed is live and not yet due (the loop above): the take
		// passes over it, refused(not yet due) (amendment 490).
		if states.JobFetch(t.d.state, false) != nil {
			s.violations++
		}
		return Taken{Wake: t.d.notBefore, HasWake: true}
	}
	return Taken{}
}

func (s *ledgerState) settle(now time.Time, seq uint64, r states.Result, lastErr string, delay time.Duration) [2]bool {
	d, ok := s.running[seq]
	if !ok {
		return [2]bool{}
	}
	st := states.DecideSettle(r, d.attempt, delay)
	if states.JobStep(states.JobRunning, st.Event, st.Next) != nil {
		s.violations++
		return [2]bool{}
	}
	delete(s.running, seq)
	d.ver++
	if lastErr != "" {
		d.lastErr = lastErr
	}
	if st.Refund {
		d.attempt--
	}
	if st.Next.Terminal() {
		delete(s.active, d.ins.Identity())
		d.state = st.Next
		s.fold(now, d)
		return [2]bool{true, false}
	}
	d.state = st.Next
	d.notBefore = time.Time{}
	d.scheduled = now
	if st.Delay > 0 {
		d.notBefore = now.Add(st.Delay)
		d.scheduled = d.notBefore
	}
	s.enqueue(now, d)
	return [2]bool{true, true}
}

func (s *ledgerState) cancel(now time.Time, kind, key string) bool {
	d, ok := s.active[states.Insert{Kind: kind, Key: key}.Identity()]
	if !ok || d.state == states.JobRunning {
		return false
	}
	if states.JobStep(d.state, states.JobE7Cancel, states.JobCancelled) != nil {
		return false
	}
	delete(s.active, d.ins.Identity())
	d.ver++
	d.state = states.JobCancelled
	s.fold(now, d)
	return true
}

// fold turns a finished delivery into counters and, for cancelled and
// discarded ones, an error sample. It takes the next finish number and
// records the key with it until the next mark (amendment 550).
func (s *ledgerState) fold(now time.Time, d *delivery) {
	s.finishes++
	s.finished[d.ins.Identity()] = finish{n: s.finishes, state: d.state}
	k := bucketKey{minute: now.Unix() / 60, kind: d.ins.Kind, group: d.ins.Group, state: d.state}
	b := s.done[k]
	if b == nil {
		b = &bucket{}
		s.done[k] = b
	}
	b.count++
	b.latencySum += now.Sub(d.created)
	if !d.attempted.IsZero() {
		b.runtimeSum += now.Sub(d.attempted)
		b.runtimeN++
	}
	b.last = now
	// legacy processing/deliveries.go:123-137: the queue's latest activity is
	// the greatest of created, scheduled_at (which may be ahead), attempted and
	// finalized.
	for _, t := range []time.Time{d.created, d.scheduled, d.attempted, now} {
		if t.After(b.latest) {
			b.latest = t
		}
	}
	if d.state == states.JobCancelled || d.state == states.JobDiscarded {
		s.samples = append(s.samples, sampleOf(d, now))
		if len(s.samples) > states.MaxErrorSamples {
			s.samples = append([]states.ErrorSample(nil), s.samples[len(s.samples)-states.MaxErrorSamples:]...)
		}
	}
	if now.Sub(s.lastPrune) >= pruneEvery {
		s.prune(now)
	}
}

func sampleOf(d *delivery, finalized time.Time) states.ErrorSample {
	smp := states.ErrorSample{ID: int64(d.seq), Kind: d.ins.Kind, State: d.state, Attempt: d.attempt,
		MaxAttempts: states.MaxAttempts, LastError: d.lastErr, CreatedAt: d.created, ScheduledAt: d.scheduled}
	if !d.attempted.IsZero() {
		at := d.attempted
		smp.AttemptedAt = &at
	}
	if !finalized.IsZero() {
		at := finalized
		smp.FinalizedAt = &at
	}
	return smp
}

func retention(st states.JobState) time.Duration {
	if st == states.JobDiscarded {
		return states.RetentionDiscarded
	}
	return states.RetentionFinished
}

// prune drops the counters and samples older than the old retention. A
// bucket goes when its whole minute is past retention, so a counter is kept
// for its retention to within one minute (DESIGN 7.2).
func (s *ledgerState) prune(now time.Time) {
	s.lastPrune = now
	for k := range s.done {
		start := time.Unix(k.minute*60, 0)
		if now.Sub(start) > retention(k.state) {
			delete(s.done, k)
		}
	}
	kept := s.samples[:0]
	for _, smp := range s.samples {
		if smp.FinalizedAt == nil || now.Sub(*smp.FinalizedAt) <= retention(smp.State) {
			kept = append(kept, smp)
		}
	}
	s.samples = kept
}

func (s *ledgerState) snapshot(now time.Time) states.LedgerFacts {
	s.prune(now)
	var f states.LedgerFacts
	q := states.QueueFacts{Name: states.QueueMacro}
	type gk struct{ kind, group string }
	groups := map[gk]*states.GroupFacts{}
	group := func(kind, g string) *states.GroupFacts {
		x := groups[gk{kind, g}]
		if x == nil {
			x = &states.GroupFacts{Kind: kind, Group: g}
			groups[gk{kind, g}] = x
		}
		return x
	}
	later := func(p **time.Time, t time.Time) {
		if t.IsZero() {
			return
		}
		if *p == nil || t.After(**p) {
			at := t
			*p = &at
		}
	}
	var samples []states.ErrorSample
	for _, d := range s.active {
		g := group(d.ins.Kind, d.ins.Group)
		// legacy work/jobs/deliveries.go:28: MAX(COALESCE(finalized_at,
		// attempted_at)), so nil for a kind never attempted, and the start of
		// the attempt for a retryable one; the queue's is the greatest of
		// created, scheduled_at, attempted and finalized
		// (processing/deliveries.go:123-137).
		later(&g.LastActivity, d.attempted)
		later(&q.LatestActivity, d.created)
		later(&q.LatestActivity, d.scheduled)
		later(&q.LatestActivity, d.attempted)
		q.Total++
		if d.state == states.JobAvailable {
			f.Available++
		}
		if d.state == states.JobScheduled {
			f.Scheduled++
		}
		if d.state == states.JobRunning {
			f.Running++
			g.Running++
			q.Running++
		}
		if d.state == states.JobRetryable {
			f.Retryable++
			g.Retryable++
			q.Attention++
			samples = append(samples, sampleOf(d, time.Time{}))
		}
		if d.state != states.JobPending {
			q.Remaining++
			if q.OldestRemaining == nil || d.created.Before(*q.OldestRemaining) {
				at := d.created
				q.OldestRemaining = &at
			}
		}
	}
	var latSum, runSum time.Duration
	var latN, runN int64
	for k, b := range s.done {
		q.Total += b.count
		latSum += b.latencySum
		latN += b.count
		runSum += b.runtimeSum
		runN += b.runtimeN
		g := group(k.kind, k.group)
		later(&g.LastActivity, b.last)
		later(&q.LatestActivity, b.latest)
		if k.state == states.JobCompleted {
			f.Completed += b.count
			q.Processed += b.count
		}
		if k.state == states.JobCancelled {
			f.Cancelled += b.count
			q.Attention += b.count
		}
		if k.state == states.JobDiscarded {
			f.Discarded += b.count
			q.Attention += b.count
		}
	}
	if q.LatestActivity == nil {
		// TODO(port): the old server fell back to river_queue.updated_at for a
		// queue holding no delivery; the ledger's creation is the nearest fact.
		at := s.started
		q.LatestActivity = &at
	}
	if latN > 0 {
		d := latSum / time.Duration(latN)
		q.AverageLatency = &d
	}
	if runN > 0 {
		d := runSum / time.Duration(runN)
		q.AverageRuntime = &d
	}
	samples = append(samples, s.samples...)
	activity := func(e states.ErrorSample) time.Time {
		if e.AttemptedAt != nil {
			return *e.AttemptedAt
		}
		if e.FinalizedAt != nil {
			return *e.FinalizedAt
		}
		return e.CreatedAt
	}
	sort.Slice(samples, func(i, j int) bool {
		ai, aj := activity(samples[i]), activity(samples[j])
		if !ai.Equal(aj) {
			return ai.After(aj)
		}
		return samples[i].ID > samples[j].ID
	})
	if len(samples) > states.MaxErrorSamples {
		samples = samples[:states.MaxErrorSamples]
	}
	q.Samples = samples
	f.Queues = []states.QueueFacts{q}
	for _, g := range groups {
		f.Groups = append(f.Groups, *g)
	}
	sort.Slice(f.Groups, func(i, j int) bool {
		if f.Groups[i].Kind != f.Groups[j].Kind {
			return f.Groups[i].Kind < f.Groups[j].Kind
		}
		return f.Groups[i].Group < f.Groups[j].Group
	})
	return f
}
