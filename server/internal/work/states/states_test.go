package states

import (
	"math/rand/v2"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// E1 on a key whose delivery finished since the pass's mark: the three
// terminal cells refuse it with that reason (and still insert otherwise); no
// other state has that refusal (DESIGN 7.2, amendment 550).
func TestJobInsertFinishedOnlyFromTerminalStates(t *testing.T) {
	for _, s := range allJobStates {
		err := JobInsertFinished(s)
		if s.Terminal() != (err == nil) {
			t.Errorf("JobInsertFinished(%s) = %v, terminal %v", s, err, s.Terminal())
		}
		if s.Terminal() {
			if JobStep(s, JobE1DeriveInsert, JobAvailable) != nil {
				t.Errorf("(%s, E1): -> available is gone", s)
			}
		}
	}
}

func TestTablesConformToMachineFiles(t *testing.T) {
	tabletest.Conform(t, JobTable)
	tabletest.Conform(t, ClaimTable)
	tabletest.Conform(t, SchedTable)
	tabletest.Conform(t, GenTable)
}

// The cells of queue-job that carry a decision, one by one (the rest are read
// against the machine file by Conform).
func TestJobCells(t *testing.T) {
	to := func(s ...JobState) []JobState { return s }
	cases := []struct {
		from JobState
		ev   JobEvent
		want []JobState
		ref  bool
	}{
		{JobNone, JobE1DeriveInsert, to(JobAvailable), false},
		{JobAvailable, JobE1DeriveInsert, nil, true},
		{JobScheduled, JobE1DeriveInsert, nil, true},
		{JobRunning, JobE1DeriveInsert, nil, true},
		{JobRetryable, JobE1DeriveInsert, nil, true},
		{JobCompleted, JobE1DeriveInsert, to(JobAvailable), true}, // amendment 550: or refused(finished since the pass's mark)
		{JobDiscarded, JobE1DeriveInsert, to(JobAvailable), true}, // amendment 550: or refused(finished since the pass's mark)
		{JobCancelled, JobE1DeriveInsert, to(JobAvailable), true}, // amendment 550: or refused(finished since the pass's mark)
		{JobRunning, JobE3WorkOk, to(JobCompleted), false},
		{JobRunning, JobE4WorkErrorAttemptsLeft, to(JobRetryable, JobAvailable), false},
		{JobRunning, JobE5WorkErrorLastAttempt, to(JobDiscarded), false},
		{JobRunning, JobE6Snooze, to(JobAvailable, JobScheduled), false},
		{JobAvailable, JobE7Cancel, to(JobCancelled), false},
		{JobScheduled, JobE7Cancel, to(JobCancelled), false},
		{JobRetryable, JobE7Cancel, to(JobCancelled), false},
		{JobRunning, JobE7Cancel, to(JobCancelled), false},
		{JobAvailable, JobE2Fetch, to(JobRunning), true},
		{JobScheduled, JobE2Fetch, to(JobRunning), true},
		{JobRetryable, JobE2Fetch, to(JobRunning), true},
		{JobRunning, JobE2Fetch, nil, true},
		{JobRunning, JobE8Timeout, to(JobAvailable, JobRetryable, JobDiscarded), false},
		{JobRunning, JobE12StaleDelivery, to(JobCompleted), false},
		{JobAvailable, JobE12StaleDelivery, nil, true},
		{JobCompleted, JobE3WorkOk, nil, true},
		{JobPending, JobE7Cancel, to(JobPending), false},
	}
	for _, c := range cases {
		out, ref := JobTable.Step(c.from, c.ev)
		if (ref != nil) != c.ref {
			t.Errorf("(%s, %s): refusal %v, want %v", c.from, c.ev, ref, c.ref)
		}
		got := map[JobState]bool{}
		for _, o := range out {
			if o.Kind != table.To {
				t.Errorf("(%s, %s): outcome of kind %d", c.from, c.ev, o.Kind)
			}
			got[o.State] = true
		}
		if len(got) != len(c.want) {
			t.Errorf("(%s, %s): outcomes %v, want %v", c.from, c.ev, out, c.want)
		}
		for _, w := range c.want {
			if !got[w] {
				t.Errorf("(%s, %s): missing -> %s", c.from, c.ev, w)
			}
		}
	}
	// A restart empties the ledger: E9 and E10 lead every state to (none), E11 is retired.
	for _, s := range allJobStates {
		for _, ev := range []JobEvent{JobE9StartupRequeue, JobE10QueueDbReplaced} {
			if err := JobStep(s, ev, JobNone); err != nil {
				t.Errorf("(%s, %s): %v", s, ev, err)
			}
		}
		if JobStep(s, JobE11StuckRescue, JobNone) == nil {
			t.Errorf("(%s, E11) must be refused", s)
		}
	}
	if err := JobStep(JobAvailable, JobE2Fetch, JobRunning); err != nil {
		t.Errorf("available x fetch -> running: %v", err)
	}
	if err := JobStep(JobRunning, JobE3WorkOk, JobDiscarded); err == nil {
		t.Error("running x work_ok -> discarded must not be a move")
	}
}

// E2 through the table: a due delivery is taken, one not yet due is refused
// (available, scheduled, retryable), and a state with no refusal of E2 cannot
// be passed over (amendment 490).
func TestJobFetch(t *testing.T) {
	for _, st := range []JobState{JobAvailable, JobScheduled, JobRetryable} {
		if err := JobFetch(st, true); err != nil {
			t.Errorf("%s due: %v", st, err)
		}
		if err := JobFetch(st, false); err != nil {
			t.Errorf("%s not yet due: %v", st, err)
		}
	}
	if JobFetch(JobRunning, true) == nil {
		t.Error("running x fetch -> running must not be a move")
	}
	if JobFetch(JobRunning, false) == nil {
		t.Error("running refuses E2 as already running, not as not yet due")
	}
	if JobFetch(JobPending, false) == nil {
		t.Error("pending x fetch has no refusal: passing it over is not a cell")
	}
	for _, st := range []JobState{JobNone, JobCompleted, JobDiscarded, JobCancelled} {
		if JobFetch(st, false) == nil || JobFetch(st, true) == nil {
			t.Errorf("%s: no delivery to take or to pass over", st)
		}
	}
}

func TestActiveAndTerminal(t *testing.T) {
	for _, s := range allJobStates {
		if s.Active() && s.Terminal() {
			t.Errorf("%s is both active and terminal", s)
		}
	}
	for _, s := range []JobState{JobAvailable, JobScheduled, JobRunning, JobRetryable, JobPending} {
		if !s.Active() {
			t.Errorf("%s must be active for uniqueness", s)
		}
	}
	for _, s := range []JobState{JobCompleted, JobDiscarded, JobCancelled, JobNone} {
		if s.Active() {
			t.Errorf("%s must not be active", s)
		}
	}
}

// Every settle DecideSettle can return is a cell of `running`, for every
// result and every attempt; the attempt bound decides retry or discard.
func TestDecideSettleIsACell(t *testing.T) {
	results := []Result{ResultOK, ResultError, ResultTimeout, ResultSnooze, ResultCancel, ResultStale, Result(99)}
	for _, r := range results {
		for attempt := 1; attempt <= MaxAttempts; attempt++ {
			for _, d := range []time.Duration{0, time.Second, SchedulerInterval - 1, SchedulerInterval, time.Hour} {
				s := DecideSettle(r, attempt, d)
				if err := JobStep(JobRunning, s.Event, s.Next); err != nil {
					t.Errorf("result %d attempt %d delay %v: %v", r, attempt, d, err)
				}
				if s.Refund != (r == ResultSnooze) {
					t.Errorf("result %d: refund %v", r, s.Refund)
				}
				if s.Next.Terminal() && s.Delay != 0 {
					t.Errorf("result %d: terminal with a delay %v", r, s.Delay)
				}
			}
		}
	}
	if s := DecideSettle(ResultSnooze, 1, SchedulerInterval); s.Next != JobAvailable {
		t.Errorf("BusySnooze (5 s) lands in available (amendment 001): %+v", s)
	}
	if s := DecideSettle(ResultSnooze, 1, SchedulerInterval+1); s.Next != JobScheduled {
		t.Errorf("a longer snooze is scheduled: %+v", s)
	}
	if s := DecideSettle(ResultError, MaxAttempts-1, 0); s.Next == JobDiscarded {
		t.Error("an error before the last attempt must not discard")
	}
	if s := DecideSettle(ResultError, MaxAttempts, 0); s.Next != JobDiscarded || s.Event != JobE5WorkErrorLastAttempt {
		t.Errorf("last attempt: %+v", s)
	}
	if s := DecideSettle(ResultTimeout, MaxAttempts, 0); s != (Settle{Event: JobE8Timeout, Next: JobDiscarded}) {
		t.Errorf("timeout on the last attempt: %+v", s)
	}
	// A timeout takes the error's choice; only the event differs (amendment 490).
	if s := DecideSettle(ResultTimeout, 1, 0); s != (Settle{Event: JobE8Timeout, Next: JobAvailable, Delay: time.Second}) {
		t.Errorf("first-attempt timeout retries within the scheduler interval: %+v", s)
	}
	if s := DecideSettle(ResultTimeout, 2, 0); s != (Settle{Event: JobE8Timeout, Next: JobRetryable, Delay: 16 * time.Second}) {
		t.Errorf("second-attempt timeout: %+v", s)
	}
	if s := DecideSettle(ResultSnooze, 3, 5*time.Second); s.Next != JobAvailable {
		t.Errorf("a snooze of at most the scheduler interval is available (BusySnooze): %+v", s)
	}
	if s := DecideSettle(ResultSnooze, 3, 5*time.Second+1); s.Next != JobScheduled {
		t.Errorf("a longer snooze is scheduled: %+v", s)
	}
	if s := DecideSettle(ResultError, 1, 0); s.Next != JobAvailable || s.Delay != time.Second {
		t.Errorf("first retry is sooner than the scheduler interval: %+v", s)
	}
	if s := DecideSettle(ResultError, 2, 0); s.Next != JobRetryable || s.Delay != 16*time.Second {
		t.Errorf("second retry: %+v", s)
	}
}

func TestRetryDelayGrowsMonotonically(t *testing.T) {
	prev := time.Duration(0)
	for a := 1; a <= MaxAttempts; a++ {
		d := RetryDelay(a)
		if d <= prev {
			t.Errorf("attempt %d: %v not above %v", a, d, prev)
		}
		prev = d
	}
	if RetryDelay(0) != RetryDelay(1) {
		t.Error("attempt below one is read as one")
	}
}

var t0 = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func TestDecideTakeCases(t *testing.T) {
	c := func(seq uint64, s JobState, p Class, rank int, nb time.Duration) Candidate {
		var at time.Time
		if nb != 0 {
			at = t0.Add(nb)
		}
		return Candidate{Seq: seq, State: s, Priority: p, Rank: rank, NotBefore: at}
	}
	// priority first, then rank, then insertion order
	got := DecideTake(t0, []Candidate{
		c(1, JobAvailable, Background, 0, 0), c(2, JobAvailable, Interactive, 5, 0), c(3, JobAvailable, Interactive, 1, 0), c(4, JobAvailable, Interactive, 1, 0),
	})
	if !got.Found || got.Seq != 3 || got.Violations != 0 {
		t.Fatalf("take = %+v, want 3", got)
	}
	// not yet due: no delivery, the earliest instant
	got = DecideTake(t0, []Candidate{
		c(1, JobAvailable, Background, 0, 10*time.Second), c(2, JobScheduled, Interactive, 0, 3*time.Second), c(3, JobRetryable, Interactive, 0, 7*time.Second),
	})
	if got.Found || !got.HasWake || !got.Wake.Equal(t0.Add(3*time.Second)) || got.Violations != 0 {
		t.Fatalf("take = %+v, want wake at +3s", got)
	}
	// nothing active: no wake
	got = DecideTake(t0, []Candidate{c(1, JobRunning, Background, 0, 0), c(2, JobCompleted, Background, 0, 0)})
	if got.Found || got.HasWake {
		t.Fatalf("take = %+v, want nothing", got)
	}
	// the instant itself is due
	got = DecideTake(t0, []Candidate{c(9, JobRetryable, Background, 0, 0)})
	if !got.Found {
		t.Fatalf("a retryable with no instant is due: %+v", got)
	}
	got = DecideTake(t0.Add(3*time.Second), []Candidate{c(1, JobScheduled, Background, 0, 3*time.Second)})
	if !got.Found || got.Seq != 1 {
		t.Fatalf("a scheduled delivery is taken at its instant: %+v", got)
	}
	// a delivery in `pending` is never taken
	got = DecideTake(t0, []Candidate{c(1, JobPending, Interactive, 0, 0)})
	if got.Found {
		t.Fatalf("pending taken: %+v", got)
	}
}

// Property: the delivery taken is due, and no other due delivery precedes it
// in (Priority, Rank, Seq); when none is due the wake is the earliest instant
// and lies in the future (INV-71).
func TestDecideTakeProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	allStates := []JobState{JobAvailable, JobScheduled, JobRunning, JobRetryable, JobCompleted, JobDiscarded, JobCancelled, JobPending}
	for iter := 0; iter < 2000; iter++ {
		n := rng.IntN(12)
		cands := make([]Candidate, n)
		for i := range cands {
			c := Candidate{Seq: uint64(i + 1), State: allStates[rng.IntN(len(allStates))],
				Priority: Class(1 + rng.IntN(3)), Rank: rng.IntN(3)}
			if rng.IntN(2) == 0 {
				c.NotBefore = t0.Add(time.Duration(rng.IntN(20)-10) * time.Second)
			}
			cands[i] = c
		}
		got := DecideTake(t0, cands)
		if got.Violations != 0 {
			t.Fatalf("iter %d: %d candidates whose E2 is not a cell", iter, got.Violations)
		}
		if got.Found {
			var chosen Candidate
			for _, c := range cands {
				if c.Seq == got.Seq {
					chosen = c
				}
			}
			if !chosen.Due(t0) {
				t.Fatalf("iter %d: took %+v which is not due", iter, chosen)
			}
			for _, c := range cands {
				if c.Due(t0) && before(c, chosen) {
					t.Fatalf("iter %d: %+v precedes the taken %+v", iter, c, chosen)
				}
			}
			continue
		}
		var want time.Time
		has := false
		for _, c := range cands {
			if c.Due(t0) {
				t.Fatalf("iter %d: nothing taken but %+v is due", iter, c)
			}
			if c.State == JobAvailable || c.State == JobScheduled || c.State == JobRetryable {
				if !has || c.NotBefore.Before(want) {
					want, has = c.NotBefore, true
				}
			}
		}
		if got.HasWake != has || (has && !got.Wake.Equal(want)) {
			t.Fatalf("iter %d: wake %+v, want %v/%v", iter, got, want, has)
		}
		if has && !got.Wake.After(t0) {
			t.Fatalf("iter %d: wake %v is not in the future", iter, got.Wake)
		}
	}
}

func TestDecideWake(t *testing.T) {
	if w := DecideWake(WakeFacts{}); w.Retry || w.HasUntil {
		t.Errorf("idle pass: %+v", w)
	}
	if w := DecideWake(WakeFacts{Failed: true}); !w.Retry || w.HasUntil {
		t.Errorf("failed pass: %+v", w)
	}
	at := t0.Add(time.Second)
	if w := DecideWake(WakeFacts{Earliest: at}); w.Retry || !w.HasUntil || !w.Until.Equal(at) {
		t.Errorf("due instant: %+v", w)
	}
	if w := DecideWake(WakeFacts{Failed: true, Earliest: at}); !w.Retry || !w.HasUntil || !w.Until.Equal(at) {
		t.Errorf("failed pass with a due instant known: %+v", w)
	}
}

func TestPlanMerge(t *testing.T) {
	a := Plan{Due: []Insert{{Kind: "a"}}, Next: t0.Add(5 * time.Second)}
	b := Plan{Due: []Insert{{Kind: "b"}}, Next: t0.Add(2 * time.Second)}
	m := a.Merge(b).Merge(Plan{})
	if len(m.Due) != 2 || !m.Next.Equal(t0.Add(2*time.Second)) {
		t.Errorf("merge = %+v", m)
	}
	if len(a.Due) != 1 {
		t.Error("merge changed its receiver")
	}
}

func TestSchedStepWalksTheLoop(t *testing.T) {
	s := SchedNotStarted
	steps := []struct {
		ev   SchedEvent
		want SchedState
		ok   bool
	}{
		{SchedE1Start, SchedDeriving, true},
		{SchedE2Wake, SchedDeriving, true}, // signal stays buffered
		{SchedE7PassDone, SchedWaiting, true},
		{SchedE1Start, SchedWaiting, false},
		{SchedE3Timer, SchedDeriving, true},
		{SchedE4PassError, SchedWaiting, true},
		{SchedE2Wake, SchedDeriving, true},
		{SchedE5CtxDone, SchedStopped, true},
		{SchedE2Wake, SchedStopped, false},
	}
	for i, st := range steps {
		next, err := SchedStep(s, st.ev)
		if (err == nil) != st.ok || next != st.want {
			t.Fatalf("step %d (%s, %s): -> %s, %v", i, s, st.ev, next, err)
		}
		s = next
	}
}

func TestGenStep(t *testing.T) {
	type c struct {
		from GenState
		ev   GenEvent
		lock bool
		want GenState
		ok   bool
	}
	for _, x := range []c{
		{GenUnowned, GenE3ClaimLock, true, GenOwned, true},
		{GenUnowned, GenE5FilesystemWithoutLocks, false, GenOpenUnproven, true},
		{GenUnowned, GenE4LockHeldElsewhere, false, GenUnowned, false},
		{GenOwned, GenE8StartDispatch, true, GenRunning, true},
		{GenRunning, GenE9Shutdown, true, GenDraining, true},
		{GenDraining, GenE10DrainFailed, true, GenClosed, true},
		{GenDraining, GenE14DrainDone, true, GenClosed, true},
		{GenRunning, GenE14DrainDone, true, GenRunning, false},
		{GenClosed, GenE12NextGeneration, true, GenOwned, true},
		{GenClosed, GenE12NextGeneration, false, GenOpenUnproven, true},
		{GenRunning, GenE13Crash, true, GenUnowned, true},
		{GenRunning, GenE12NextGeneration, true, GenRunning, false},
	} {
		got, err := GenStep(x.from, x.ev, x.lock)
		if got != x.want || (err == nil) != x.ok {
			t.Errorf("(%s, %s, lock=%v) = %s, %v", x.from, x.ev, x.lock, got, err)
		}
	}
	// A clean shutdown and a restore restart: running -E9-> draining -E14->
	// closed -E12-> owned (amendment 489).
	st := GenRunning
	for _, x := range []struct {
		ev   GenEvent
		want GenState
	}{{GenE9Shutdown, GenDraining}, {GenE14DrainDone, GenClosed}, {GenE12NextGeneration, GenOwned}} {
		got, err := GenStep(st, x.ev, true)
		if err != nil || got != x.want {
			t.Fatalf("(%s, %s) = %s, %v; want %s", st, x.ev, got, err, x.want)
		}
		st = got
	}
}

func res(cpu, disk int64) Resources { return Resources{CPU: cpu, DiskIO: disk} }

func TestNextAdmissibleCases(t *testing.T) {
	capacity := res(2, 1)
	// FIFO per blocked resource: the head needs the disk, held by someone; a later
	// request for the disk is blocked behind it, a request for cpu alone backfills.
	inUse := res(0, 1)
	w := []Waiter{
		{ClassBackground, res(1, 1)},
		{ClassBackground, res(0, 1)},
		{ClassBackground, res(1, 0)},
	}
	if got := NextAdmissible(inUse, capacity, w); got != 2 {
		t.Errorf("backfill: %d, want 2", got)
	}
	// a higher class bypasses a blocked lower-class head, even for the blocked resource
	w = []Waiter{{ClassMaintenance, res(0, 2)}, {ClassInteractive, res(0, 1)}}
	if got := NextAdmissible(res(0, 0), res(0, 1), w[1:]); got != 0 {
		t.Errorf("single: %d", got)
	}
	w = []Waiter{{ClassBackground, res(2, 0)}, {ClassInteractive, res(1, 0)}}
	if got := NextAdmissible(res(1, 0), capacity, w); got != 1 {
		t.Errorf("bypass: %d, want 1", got)
	}
	// the same class does not bypass
	w = []Waiter{{ClassBackground, res(2, 0)}, {ClassBackground, res(1, 0)}}
	if got := NextAdmissible(res(1, 0), capacity, w); got != -1 {
		t.Errorf("same class behind a blocked head: %d, want -1", got)
	}
	// ties go to the highest class, then the earliest
	w = []Waiter{{ClassBackground, res(1, 0)}, {ClassInteractive, res(1, 0)}, {ClassInteractive, res(1, 0)}}
	if got := NextAdmissible(res(0, 0), capacity, w); got != 1 {
		t.Errorf("ties: %d, want 1", got)
	}
	if got := NextAdmissible(res(0, 0), capacity, nil); got != -1 {
		t.Errorf("empty: %d", got)
	}
}

// Property: what the scan admits fits, and repeating the scan until it admits
// nobody never exceeds the capacity.
func TestNextAdmissibleNeverOverCommits(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	capacity := Resources{CPU: 3, DiskIO: 2, ImageCodec: 1, VideoCodec: 1, Inference: 1, MemoryBytes: 8}
	for iter := 0; iter < 2000; iter++ {
		n := rng.IntN(10)
		ws := make([]Waiter, n)
		for i := range ws {
			ws[i] = Waiter{ExecClass(1 + rng.IntN(3)), Resources{
				CPU: int64(rng.IntN(3)), DiskIO: int64(rng.IntN(2)), ImageCodec: int64(rng.IntN(2)),
				VideoCodec: int64(rng.IntN(2)), Inference: int64(rng.IntN(2)), MemoryBytes: int64(rng.IntN(5)),
			}}
		}
		inUse := Resources{CPU: int64(rng.IntN(3)), DiskIO: int64(rng.IntN(2))}
		for {
			i := NextAdmissible(inUse, capacity, ws)
			if i < 0 {
				break
			}
			next := inUse.Add(ws[i].Resources)
			if !next.Fits(capacity) {
				t.Fatalf("iter %d: admitted %+v over %+v in capacity %+v", iter, ws[i], inUse, capacity)
			}
			inUse = next
			ws = append(ws[:i], ws[i+1:]...)
		}
		// nobody left that is admissible: the scan is complete, every waiter that still fits is blocked behind another
		_ = ws
	}
}

func TestBudget(t *testing.T) {
	ok := Budget{Capacity: Resources{CPU: 4, DiskIO: 2, ImageCodec: 2, VideoCodec: 1, Inference: 1, MemoryBytes: 1 << 30}, Tools: ToolSession{Threads: 2}}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	if got := ok.Workers(); got != 16 {
		t.Errorf("workers = %d, want 2*(4+2+1+1)=16", got)
	}
	if got := ok.WaitBound(); got != 256 {
		t.Errorf("wait bound = %d", got)
	}
	big := ok
	big.MacroWorkers = 32
	if got := big.WaitBound(); got != 256 {
		t.Errorf("wait bound = %d", got)
	}
	big.MaxWaiting = 7
	if got := big.WaitBound(); got != 7 {
		t.Errorf("wait bound = %d", got)
	}
	if got := (Budget{Capacity: Resources{CPU: 100}}).Workers(); got != 32 {
		t.Errorf("workers capped at 32: %d", got)
	}
	if got := (Budget{Capacity: Resources{CPU: 0, Inference: 0}}).Workers(); got != 2 {
		t.Errorf("workers floor 2: %d", got)
	}
	for name, mut := range map[string]func(*Budget){
		"negative": func(b *Budget) { b.Capacity.DiskIO = -1 },
		"no compute": func(b *Budget) {
			b.Capacity.CPU, b.Capacity.ImageCodec, b.Capacity.VideoCodec, b.Capacity.Inference = 0, 0, 0, 0
		},
		"small mem":   func(b *Budget) { b.Capacity.MemoryBytes = 1 << 20 },
		"threads>cpu": func(b *Budget) { b.Tools.Threads = 9 },
	} {
		b := ok
		mut(&b)
		if b.Validate() == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestDemandCatalog(t *testing.T) {
	c := NewDemandCatalog(ToolSession{Threads: 3})
	if r, err := c.Demand(StepTranscodeCompute, MediaVideo); err != nil || r.CPU != 3 || r.VideoCodec != 1 || r.MemoryBytes != 256<<20 {
		t.Errorf("transcode: %+v %v", r, err)
	}
	hw := NewDemandCatalog(ToolSession{Threads: 3, HardwareAccel: "nvenc"})
	if r, _ := hw.Demand(StepTranscodeCompute, MediaVideo); r.CPU != 1 {
		t.Errorf("hardware video transcode reserves one cpu: %+v", r)
	}
	if r, _ := hw.Demand(StepTranscodeCompute, MediaAudio); r.CPU != 3 {
		t.Errorf("audio transcode stays software: %+v", r)
	}
	if _, err := c.Demand(StepDerivativesComputeThumb, MediaVideo); err == nil {
		t.Error("a thumbnail of a video is not a demand key")
	}
	if _, err := c.Demand(Step(999), MediaUnknown); err == nil {
		t.Error("an unknown step is refused")
	}
	if r := c.DemandForProjection("ocr"); r.DiskIO != 1 || r.MemoryBytes != 128<<20 {
		t.Errorf("ocr projection: %+v", r)
	}
	if r := c.DemandForProjection("anything else"); r.DiskIO != 0 || r.CPU != 1 {
		t.Errorf("default projection: %+v", r)
	}
	if NewDemandCatalog(ToolSession{}).session.Threads != 1 {
		t.Error("a catalog needs at least one thread")
	}
	// every declared step has a demand for some media type
	for s := StepIngestLoad; s <= StepBackupCatalog; s++ {
		found := false
		for _, m := range []MediaType{MediaUnknown, MediaPhoto, MediaVideo, MediaAudio} {
			if r, err := c.Demand(s, m); err == nil {
				found = true
				if r.MemoryBytes <= 0 || !r.Valid() {
					t.Errorf("step %d media %d: %+v", s, m, r)
				}
			}
		}
		if !found {
			t.Errorf("step %d has no demand key", s)
		}
	}
}

func TestClassFromQoS(t *testing.T) {
	for in, want := range map[Class]ExecClass{Interactive: ClassInteractive, Background: ClassBackground, Maintenance: ClassMaintenance} {
		if got, err := ClassFromQoS(in); err != nil || got != want {
			t.Errorf("%v -> %v, %v", in, got, err)
		}
	}
	if _, err := ClassFromQoS(0); err == nil {
		t.Error("class 0 is refused")
	}
	if ExecClass(9).String() != "background" || Class(9).String() != "unknown" || Class(9).Valid() {
		t.Error("unknown class names")
	}
}

func TestToolSessionArgs(t *testing.T) {
	if got := (ToolSession{}).FFmpegThreadsArg(); got[1] != "1" {
		t.Errorf("%v", got)
	}
	if got := (ToolSession{Threads: 4, SoftwarePreset: "slow"}); got.FFmpegThreadsArg()[1] != "4" || got.FFmpegPresetArg()[1] != "slow" {
		t.Error("session args")
	}
	if (ToolSession{}).FFmpegPresetArg()[1] != "veryfast" {
		t.Error("default preset")
	}
}

func TestHistogram(t *testing.T) {
	var h Histogram
	if (h.Snapshot() != Distribution{}) {
		t.Error("empty histogram")
	}
	for i := 1; i <= 100; i++ {
		h.Record(time.Duration(i) * time.Millisecond)
	}
	h.Record(3 * time.Hour)
	d := h.Snapshot()
	if d.Count != 101 || d.Overflow != 1 || d.Max != 3*time.Hour {
		t.Errorf("distribution = %+v", d)
	}
	if d.P50 > d.P95 || d.P95 > d.P99 || d.P99 > d.Max {
		t.Errorf("quantiles out of order: %+v", d)
	}
	if d.P50 < 45*time.Millisecond || d.P50 > 60*time.Millisecond {
		t.Errorf("p50 = %v", d.P50)
	}
	var z Histogram
	z.Record(0)
	z.Record(-time.Second)
	z.Record(time.Nanosecond)
	if z.Snapshot().Count != 3 {
		t.Error("zero and negative waits are counted")
	}
	// bucket bounds: every value lies at or below the upper bound of its bucket
	for v := int64(0); v < 5000; v++ {
		if bucketUpper(bucketOf(v)) < v {
			t.Fatalf("value %d above the upper bound %d of bucket %d", v, bucketUpper(bucketOf(v)), bucketOf(v))
		}
	}
}

func TestClaimStep(t *testing.T) {
	if err := ClaimStep(ClaimNone, ClaimE1AcquireFitsNoWaiters, ClaimAdmitted); err != nil {
		t.Error(err)
	}
	if err := ClaimStep(ClaimWaiting, ClaimE6AdmitScan, ClaimAdmitted); err != nil {
		t.Error(err)
	}
	if err := ClaimStep(ClaimAdmitted, ClaimE8CtxDoneWhileWaiting, ClaimReleased); err != nil {
		t.Error(err)
	}
	if ClaimStep(ClaimReleased, ClaimE7Release, ClaimReleased) == nil {
		t.Error("a second release is refused (a no-op for the caller)")
	}
	if ClaimStep(ClaimNone, ClaimE1AcquireFitsNoWaiters, ClaimRejected) == nil {
		t.Error("no such move")
	}
}

func TestKnownKinds(t *testing.T) {
	if len(Kinds) != 8 {
		t.Fatalf("kinds = %d", len(Kinds))
	}
	for _, k := range Kinds {
		if !KnownKind(k) {
			t.Errorf("%s unknown", k)
		}
	}
	if KnownKind("nope") {
		t.Error("nope is known")
	}
	if (Insert{Kind: "a", Key: "b"}).Identity() == (Insert{Kind: "ab"}).Identity() {
		t.Error("identity must separate kind and key")
	}
}

func TestKnownRoutes(t *testing.T) {
	n := 0
	for _, k := range Kinds {
		if k == "rebuild_projection_batch" {
			if KnownRoute(k, "") {
				t.Error("bare projection kind is a route")
			}
			for _, g := range ProjectionGroups {
				if !KnownRoute(k, g) {
					t.Errorf("%s/%s unknown", k, g)
				}
				n++
			}
			continue
		}
		if !KnownRoute(k, "") {
			t.Errorf("%s unknown", k)
		}
		if KnownRoute(k, "ocr") {
			t.Errorf("%s with a group is a route", k)
		}
		n++
	}
	if n != 13 || len(ProjectionGroups) != 6 {
		t.Errorf("routes = %d, groups = %d", n, len(ProjectionGroups))
	}
	if KnownRoute("rebuild_projection_batch", "nope") || KnownRoute("nope", "") {
		t.Error("unknown route accepted")
	}
}
