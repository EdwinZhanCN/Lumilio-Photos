package work

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/work/states"
)

var epoch = time.Date(2026, 3, 4, 10, 0, 0, 0, time.UTC)

func ins(kind, key string) states.Insert {
	return states.Insert{Kind: kind, Key: key, Priority: states.Background}
}

// candidates is every active delivery as the pure take decision reads it.
func (s *ledgerState) candidates() []states.Candidate {
	var out []states.Candidate
	for _, d := range s.active {
		out = append(out, states.Candidate{Seq: d.seq, State: d.state, Priority: d.ins.Priority, Rank: d.ins.Rank, NotBefore: d.notBefore})
	}
	return out
}

func TestInsertIsUniqueWhileActive(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	if n := l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a"), ins("analyze_asset", "a"), ins("analyze_asset", "b"), ins("nope", "x")}); n != 2 {
		t.Fatalf("inserted %d, want 2 (a once, b, no unknown kind)", n)
	}
	if n := l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a")}); n != 0 {
		t.Fatalf("an available duplicate inserted %d", n)
	}
	tk := l.Take()
	if !tk.Found || tk.Delivery.Attempt != 1 {
		t.Fatalf("take = %+v", tk)
	}
	// running: still a duplicate
	if n := l.Insert(l.Mark(), []states.Insert{{Kind: tk.Delivery.Kind, Key: tk.Delivery.Key, Priority: states.Background}}); n != 0 {
		t.Fatalf("a running duplicate inserted %d", n)
	}
	// the same kind with other arguments is another delivery
	if n := l.Insert(l.Mark(), []states.Insert{ins("enrich_asset", "a")}); n != 1 {
		t.Fatalf("other kind, same key: %d", n)
	}
	// a retryable one is a duplicate, a completed one is not
	l.Settle(tk.Delivery.Seq, states.ResultError, "boom", 0)
	if n := l.Insert(l.Mark(), []states.Insert{{Kind: tk.Delivery.Kind, Key: tk.Delivery.Key}}); n != 0 {
		t.Fatalf("a retrying duplicate inserted %d", n)
	}
	// finish b, then it may be derived again
	for {
		x := l.Take()
		if !x.Found {
			break
		}
		l.Settle(x.Delivery.Seq, states.ResultOK, "", 0)
	}
	if n := l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "b")}); n != 1 {
		t.Fatalf("a completed delivery is not active: %d", n)
	}
	if v := l.Violations(); v != 0 {
		t.Fatalf("table violations: %d", v)
	}
}

func TestTakeOrderAndDueInstants(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	l.Insert(l.Mark(), []states.Insert{
		{Kind: "enrich_asset", Key: "1", Priority: states.Maintenance},
		{Kind: "analyze_asset", Key: "2", Priority: states.Background, Rank: 1},
		{Kind: "analyze_asset", Key: "3", Priority: states.Background, Rank: 0},
		{Kind: "ingest_asset", Key: "4", Priority: states.Interactive},
		{Kind: "backup_catalog", Key: "5", Priority: states.Background, NotBefore: epoch.Add(30 * time.Second)},
	})
	var order []string
	for {
		x := l.Take()
		if !x.Found {
			if !x.HasWake || !x.Wake.Equal(epoch.Add(30*time.Second)) {
				t.Fatalf("wake = %+v", x)
			}
			break
		}
		order = append(order, x.Delivery.Key)
	}
	if fmt.Sprint(order) != "[4 3 2 1]" {
		t.Fatalf("order = %v, want interactive, then rank, then maintenance last", order)
	}
	fk.Advance(30 * time.Second)
	x := l.Take()
	if !x.Found || x.Delivery.Key != "5" {
		t.Fatalf("at its instant: %+v", x)
	}
}

// The heaps agree with the pure decision, whatever happens to the ledger.
func TestTakeAgreesWithDecideTake(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	kinds := states.Kinds
	var running []uint64
	for iter := 0; iter < 3000; iter++ {
		switch rng.IntN(5) {
		case 0, 1:
			in := states.Insert{Kind: kinds[rng.IntN(len(kinds))], Key: fmt.Sprint(rng.IntN(40)),
				Priority: states.Class(1 + rng.IntN(3)), Rank: rng.IntN(3)}
			if rng.IntN(3) == 0 {
				in.NotBefore = fk.Now().Add(time.Duration(rng.IntN(20)-5) * time.Second)
			}
			l.Insert(l.Mark(), []states.Insert{in})
		case 2:
			fk.Advance(time.Duration(rng.IntN(8)) * time.Second)
		case 3:
			now := fk.Now()
			want := states.DecideTake(now, candidatesOf(l))
			if want.Violations != 0 {
				t.Fatalf("iter %d: decision skipped %d candidates", iter, want.Violations)
			}
			got := l.Take()
			if got.Found != want.Found || (got.Found && got.Delivery.Seq != want.Seq) || (!got.Found && (got.HasWake != want.HasWake || !got.Wake.Equal(want.Wake))) {
				t.Fatalf("iter %d: ledger %+v, decision %+v", iter, got, want)
			}
			if got.Found {
				running = append(running, got.Delivery.Seq)
			}
		default:
			if len(running) == 0 {
				continue
			}
			i := rng.IntN(len(running))
			seq := running[i]
			running = append(running[:i], running[i+1:]...)
			rs := []states.Result{states.ResultOK, states.ResultError, states.ResultTimeout, states.ResultSnooze, states.ResultCancel, states.ResultStale}
			if !l.Settle(seq, rs[rng.IntN(len(rs))], "e", time.Duration(rng.IntN(12))*time.Second) {
				t.Fatalf("iter %d: running delivery %d not settled", iter, seq)
			}
		}
	}
	if v := l.Violations(); v != 0 {
		t.Fatalf("table violations: %d", v)
	}
	if l.Settle(1<<40, states.ResultOK, "", 0) {
		t.Fatal("settling a delivery that is not running")
	}
}

func TestSettleOutcomes(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a")})

	// errors: seven retries, the eighth attempt discards
	for attempt := 1; attempt <= states.MaxAttempts; attempt++ {
		x := l.Take()
		if !x.Found {
			// the retry delay has not passed
			fk.Advance(states.RetryDelay(attempt - 1))
			x = l.Take()
		}
		if !x.Found || x.Delivery.Attempt != attempt {
			t.Fatalf("attempt %d: %+v", attempt, x)
		}
		l.Settle(x.Delivery.Seq, states.ResultError, fmt.Sprintf("boom %d", attempt), 0)
		f := l.Snapshot()
		if attempt < states.MaxAttempts && (f.Retryable+f.Available != 1 || f.Discarded != 0) {
			t.Fatalf("attempt %d: %+v", attempt, f)
		}
	}
	f := l.Snapshot()
	if f.Discarded != 1 || f.Retryable != 0 || f.Available != 0 {
		t.Fatalf("after the last attempt: %+v", f)
	}
	q := f.Queues[0]
	if q.Attention != 1 || len(q.Samples) != 1 || q.Samples[0].LastError != "boom 8" || q.Samples[0].State != states.JobDiscarded ||
		q.Samples[0].Attempt != 8 || q.Samples[0].MaxAttempts != 8 {
		t.Fatalf("queue = %+v", q)
	}

	// snooze: no attempt spent
	l.Insert(l.Mark(), []states.Insert{ins("scan_repository_batch", "r")})
	x := l.Take()
	l.Settle(x.Delivery.Seq, states.ResultSnooze, "", 25*time.Millisecond)
	fk.Advance(25 * time.Millisecond)
	y := l.Take()
	if !y.Found || y.Delivery.Seq != x.Delivery.Seq || y.Delivery.Attempt != 1 {
		t.Fatalf("a snooze is the same delivery with no attempt spent: %+v then %+v", x, y)
	}
	// a long snooze is scheduled, and shown so until it is taken
	l.Settle(y.Delivery.Seq, states.ResultSnooze, "", time.Minute)
	if f := l.Snapshot(); f.Scheduled != 1 || f.Available != 0 {
		t.Fatalf("a long snooze: %+v", f)
	}
	if z := l.Take(); z.Found || !z.HasWake || !z.Wake.Equal(fk.Now().Add(time.Minute)) {
		t.Fatalf("scheduled is not taken early: %+v", z)
	}
	fk.Advance(time.Minute)
	z := l.Take()
	if !z.Found || z.Delivery.Attempt != 1 {
		t.Fatalf("scheduled when due: %+v", z)
	}
	// completed, stale and cancelled finish it
	l.Settle(z.Delivery.Seq, states.ResultStale, "", 0)
	l.Insert(l.Mark(), []states.Insert{ins("backup_catalog", "b")})
	w := l.Take()
	l.Settle(w.Delivery.Seq, states.ResultCancel, "no", 0)
	f = l.Snapshot()
	if f.Completed != 1 || f.Cancelled != 1 || f.Discarded != 1 {
		t.Fatalf("totals: %+v", f)
	}
	if f.Queues[0].Total != 3 || f.Queues[0].Processed != 1 || f.Queues[0].Remaining != 0 || f.Queues[0].Attention != 2 {
		t.Fatalf("queue totals: %+v", f.Queues[0])
	}
	if l.Violations() != 0 {
		t.Fatal("table violations")
	}
}

func TestTimeoutRetriesAndDiscards(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	l.Insert(l.Mark(), []states.Insert{ins("transcode_media", "m")})
	x := l.Take()
	// First attempt: the retry is 1 s ahead, within the scheduler interval,
	// so the delivery is counted available (queue-job E8; amendment 490).
	l.Settle(x.Delivery.Seq, states.ResultTimeout, "deadline", 0)
	if f := l.Snapshot(); f.Available != 1 || f.Retryable != 0 {
		t.Fatalf("a first-attempt timeout lands in available: %+v", f)
	}
	if y := l.Take(); y.Found || !y.HasWake || !y.Wake.Equal(epoch.Add(time.Second)) {
		t.Fatalf("not taken before its retry instant: %+v", y)
	}
	fk.Advance(time.Second - time.Nanosecond)
	if y := l.Take(); y.Found {
		t.Fatalf("taken before its retry instant: %+v", y)
	}
	fk.Advance(time.Nanosecond)
	y := l.Take()
	if !y.Found || y.Delivery.Seq != x.Delivery.Seq || y.Delivery.Attempt != 2 {
		t.Fatalf("taken at its retry instant: %+v", y)
	}
	// Second attempt: 16 s ahead, beyond the interval: retryable, and the take
	// passes over it (retryable x E2 refused(not yet due)) until then.
	l.Settle(y.Delivery.Seq, states.ResultTimeout, "deadline", 0)
	if f := l.Snapshot(); f.Retryable != 1 || f.Available != 0 {
		t.Fatalf("a second-attempt timeout lands in retryable: %+v", f)
	}
	at := fk.Now().Add(16 * time.Second)
	if z := l.Take(); z.Found || !z.HasWake || !z.Wake.Equal(at) {
		t.Fatalf("a retryable delivery not yet due: %+v", z)
	}
	// The remaining attempts, then the last one discards.
	for attempt := 3; attempt <= states.MaxAttempts; attempt++ {
		fk.Advance(states.RetryDelay(attempt - 1))
		z := l.Take()
		if !z.Found || z.Delivery.Attempt != attempt {
			t.Fatalf("attempt %d: %+v", attempt, z)
		}
		l.Settle(z.Delivery.Seq, states.ResultTimeout, "deadline", 0)
	}
	if f := l.Snapshot(); f.Discarded != 1 || f.Retryable != 0 || f.Available != 0 {
		t.Fatalf("a timeout on the last attempt discards: %+v", f)
	}
	if v := l.Violations(); v != 0 {
		t.Fatalf("table violations: %d", v)
	}
}

func TestCancelOnlyWhatNoWorkerHolds(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a"), ins("analyze_asset", "b")})
	x := l.Take()
	if l.cancel(x.Delivery.Kind, x.Delivery.Key) {
		t.Fatal("a running delivery is not cancelled from outside")
	}
	other := "a"
	if x.Delivery.Key == "a" {
		other = "b"
	}
	if !l.cancel("analyze_asset", other) || l.cancel("analyze_asset", other) {
		t.Fatal("cancel of an available delivery once")
	}
	if l.Take().Found {
		t.Fatal("a cancelled delivery is taken")
	}
	if f := l.Snapshot(); f.Cancelled != 1 || f.Running != 1 {
		t.Fatalf("%+v", f)
	}
	if n := l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", other)}); n != 1 {
		t.Fatal("a cancelled delivery is not active")
	}
}

func TestRetentionDropsOldCounters(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	finish := func(kind, key string, r states.Result) {
		l.Insert(l.Mark(), []states.Insert{ins(kind, key)})
		x := l.Take()
		if !x.Found {
			t.Fatal("nothing to take")
		}
		l.Settle(x.Delivery.Seq, r, "e", 0)
	}
	finish("analyze_asset", "ok", states.ResultOK)
	finish("backup_catalog", "cx", states.ResultCancel)
	// a discarded one needs eight attempts
	l.Insert(l.Mark(), []states.Insert{ins("enrich_asset", "d")})
	for i := 0; i < states.MaxAttempts; i++ {
		x := l.Take()
		for !x.Found {
			fk.Advance(time.Second)
			x = l.Take()
		}
		l.Settle(x.Delivery.Seq, states.ResultError, "e", 0)
	}
	if f := l.Snapshot(); f.Completed != 1 || f.Cancelled != 1 || f.Discarded != 1 {
		t.Fatalf("%+v", f)
	}
	fk.Advance(states.RetentionFinished + 2*time.Hour)
	f := l.Snapshot()
	if f.Completed != 0 || f.Cancelled != 0 || f.Discarded != 1 {
		t.Fatalf("after 24h: %+v", f)
	}
	if len(f.Queues[0].Samples) != 1 || f.Queues[0].Samples[0].State != states.JobDiscarded {
		t.Fatalf("samples: %+v", f.Queues[0].Samples)
	}
	fk.Advance(states.RetentionDiscarded)
	f = l.Snapshot()
	if f.Discarded != 0 || len(f.Queues[0].Samples) != 0 || f.Queues[0].Total != 0 {
		t.Fatalf("after 7d: %+v", f)
	}
}

// A counter lives its retention to within a minute: at retention-1min it is
// there, at retention+1min it is gone (DESIGN 7.2: 24 h completed and
// cancelled, 7 d discarded).
func TestRetentionIsExactToTheMinute(t *testing.T) {
	for _, c := range []struct {
		name string
		r    states.Result
		ret  time.Duration
		get  func(states.LedgerFacts) int64
	}{
		{"completed", states.ResultOK, states.RetentionFinished, func(f states.LedgerFacts) int64 { return f.Completed }},
		{"cancelled", states.ResultCancel, states.RetentionFinished, func(f states.LedgerFacts) int64 { return f.Cancelled }},
		{"discarded", states.ResultTimeout, states.RetentionDiscarded, func(f states.LedgerFacts) int64 { return f.Discarded }},
	} {
		t.Run(c.name, func(t *testing.T) {
			fk := clock.NewFake(epoch.Add(37 * time.Second)) // not on a minute boundary
			l := NewLedger(fk)
			l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a")})
			for i := 0; ; i++ {
				x := l.Take()
				for !x.Found {
					fk.Advance(time.Second)
					x = l.Take()
				}
				l.Settle(x.Delivery.Seq, c.r, "e", 0)
				if c.r != states.ResultTimeout || i == states.MaxAttempts-1 {
					break
				}
			}
			end := fk.Now()
			if c.get(l.Snapshot()) != 1 {
				t.Fatalf("%+v", l.Snapshot())
			}
			fk.Advance(c.ret - time.Minute - fk.Now().Sub(end))
			if c.get(l.Snapshot()) != 1 {
				t.Fatalf("retention-1min: %+v", l.Snapshot())
			}
			fk.Advance(2 * time.Minute)
			if c.get(l.Snapshot()) != 0 {
				t.Fatalf("retention+1min: %+v", l.Snapshot())
			}
		})
	}
}

// legacy work/jobs/deliveries.go:28 and processing/deliveries.go:123-137: a
// kind never attempted has no last activity; a retryable delivery's group
// activity is the start of its attempt, the queue's its retry instant.
func TestActivityFollowsTheLegacyQueries(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a"), {Kind: "enrich_asset", Key: "e", Priority: states.Background, Rank: 9}})
	f := l.Snapshot()
	for _, g := range f.Groups {
		if g.LastActivity != nil {
			t.Fatalf("never attempted: %+v", g)
		}
	}
	fk.Advance(time.Minute)
	x := l.Take() // analyze_asset
	fk.Advance(time.Second)
	l.Settle(x.Delivery.Seq, states.ResultError, "e", 0) // attempt 1: a 1 s backoff, available
	// the failure of attempt 2 backs off 16 s: retryable
	for l.Snapshot().Retryable == 0 {
		y := l.Take()
		if !y.Found {
			fk.Advance(time.Second)
			continue
		}
		if y.Delivery.Kind == "enrich_asset" {
			l.Settle(y.Delivery.Seq, states.ResultOK, "", 0)
			continue
		}
		fk.Advance(time.Second)
		l.Settle(y.Delivery.Seq, states.ResultError, "e", 0)
	}
	f = l.Snapshot()
	var attempted, retry time.Time
	for _, g := range f.Groups {
		if g.Kind == "analyze_asset" {
			if g.LastActivity == nil {
				t.Fatal("attempted kind has activity")
			}
			attempted = *g.LastActivity
		}
	}
	retry = cell.Do(l.c, func(s *ledgerState) time.Time {
		return s.active[states.Insert{Kind: "analyze_asset", Key: "a"}.Identity()].scheduled
	})
	if !retry.After(fk.Now()) {
		t.Fatalf("the retry is ahead: %v now %v", retry, fk.Now())
	}
	if !attempted.Before(fk.Now()) || attempted.Equal(retry) {
		t.Fatalf("group activity is the attempt start: %v", attempted)
	}
	if q := f.Queues[0]; q.LatestActivity == nil || !q.LatestActivity.Equal(retry) {
		t.Fatalf("queue latest activity = %v, want the retry instant %v", q.LatestActivity, retry)
	}
}

func TestSnapshotFacts(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	f := l.Snapshot()
	if len(f.Queues) != 1 || f.Queues[0].Name != states.QueueMacro || f.Queues[0].Total != 0 || f.Queues[0].LatestActivity == nil || !f.Queues[0].LatestActivity.Equal(epoch) || f.Queues[0].AverageLatency != nil {
		t.Fatalf("empty ledger: %+v", f)
	}
	l.Insert(l.Mark(), []states.Insert{
		{Kind: "rebuild_projection_batch", Key: "ocr:1", Group: "ocr", Priority: states.Background},
		{Kind: "rebuild_projection_batch", Key: "loc:1", Group: "location_resolution", Priority: states.Background},
		ins("analyze_asset", "a"),
	})
	fk.Advance(2 * time.Second)
	x := l.Take() // rebuild ocr (seq 1)
	fk.Advance(3 * time.Second)
	l.Settle(x.Delivery.Seq, states.ResultOK, "", 0)
	y := l.Take()
	l.Settle(y.Delivery.Seq, states.ResultError, "retry me", 0)
	z := l.Take()
	f = l.Snapshot()
	q := f.Queues[0]
	if f.Running != 1 || f.Completed != 1 || q.Total != 3 || q.Running != 1 || q.Processed != 1 || q.Remaining != 2 {
		t.Fatalf("facts: %+v", f)
	}
	if q.AverageLatency == nil || *q.AverageLatency != 5*time.Second || q.AverageRuntime == nil || *q.AverageRuntime != 3*time.Second {
		t.Fatalf("averages: %v %v", q.AverageLatency, q.AverageRuntime)
	}
	if q.OldestRemaining == nil || !q.OldestRemaining.Equal(epoch) {
		t.Fatalf("oldest remaining: %v", q.OldestRemaining)
	}
	if q.LatestActivity == nil || !q.LatestActivity.Equal(epoch.Add(6*time.Second)) { // the retry's scheduled_at is ahead
		t.Fatalf("latest activity: %v", q.LatestActivity)
	}
	if len(f.Groups) != 3 {
		t.Fatalf("groups: %+v", f.Groups)
	}
	_ = z
}

func candidatesOf(l *Ledger) []states.Candidate {
	return cell.Do(l.c, func(s *ledgerState) []states.Candidate { return s.candidates() })
}

// More makes the delivery available at the later of d and Continuation after
// the record; Snooze keeps no floor (DESIGN 7.4, amendment 445).
func TestMoreFloor(t *testing.T) {
	for _, c := range []struct {
		name string
		d    time.Duration
		at   time.Duration
	}{
		{"zero", 0, 25 * time.Millisecond},
		{"below the floor", 10 * time.Millisecond, 25 * time.Millisecond},
		{"above the floor", time.Second, time.Second},
	} {
		t.Run(c.name, func(t *testing.T) {
			fk := clock.NewFake(epoch)
			l := NewLedger(fk)
			l.Insert(l.Mark(), []states.Insert{ins("scan_repository_batch", "r")})
			x := l.Take()
			fk.Advance(7 * time.Millisecond) // the handler ran; the record is here
			if !l.settle(x.Delivery.Seq, states.ResultSnooze, "", c.d, true) {
				t.Fatal("not settled")
			}
			fk.Advance(c.at - time.Nanosecond)
			if y := l.Take(); y.Found {
				t.Fatalf("available before the floor: %+v", y)
			}
			fk.Advance(time.Nanosecond)
			if y := l.Take(); !y.Found || y.Delivery.Seq != x.Delivery.Seq || y.Delivery.Attempt != 1 {
				t.Fatalf("not available at record + %v: %+v", c.at, y)
			}
		})
	}
}

func TestSnoozeZeroHasNoFloor(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	l.Insert(l.Mark(), []states.Insert{ins("scan_repository_batch", "r")})
	x := l.Take()
	l.Settle(x.Delivery.Seq, states.ResultSnooze, "", 0)
	if y := l.Take(); !y.Found || y.Delivery.Seq != x.Delivery.Seq {
		t.Fatalf("Snooze(0) is available at once: %+v", y)
	}
}

// finishKey ends the one delivery of key in a terminal state through the
// ledger's own moves: completed by a settle, discarded by the last of
// MaxAttempts errors, cancelled by Cancel of a queued delivery.
func finishKey(t *testing.T, fk *clock.Fake, l *Ledger, key string, end states.JobState) {
	t.Helper()
	switch end {
	case states.JobCompleted:
		x := l.Take()
		if !x.Found || x.Delivery.Key != key {
			t.Fatalf("take = %+v", x)
		}
		l.Settle(x.Delivery.Seq, states.ResultOK, "", 0)
	case states.JobDiscarded:
		for attempt := 1; attempt <= states.MaxAttempts; attempt++ {
			x := l.Take()
			if !x.Found {
				fk.Advance(x.Wake.Sub(fk.Now()))
				x = l.Take()
			}
			if !x.Found || x.Delivery.Key != key {
				t.Fatalf("attempt %d: take = %+v", attempt, x)
			}
			l.Settle(x.Delivery.Seq, states.ResultError, "boom", 0)
		}
	case states.JobCancelled:
		if !l.cancel("analyze_asset", key) {
			t.Fatalf("cancel %s", key)
		}
	case states.JobNone, states.JobAvailable, states.JobScheduled, states.JobRunning, states.JobRetryable, states.JobPending:
		t.Fatalf("%s is not a terminal state", end)
	}
	f := l.Snapshot()
	if got := map[states.JobState]int64{states.JobCompleted: f.Completed, states.JobDiscarded: f.Discarded, states.JobCancelled: f.Cancelled}[end]; got != 1 {
		t.Fatalf("%s did not end %s: %+v", key, end, f)
	}
}

// A key whose delivery finished after the pass's mark is not inserted with
// that mark, in each of the three terminal states; other keys are; a new mark
// inserts it (queue-job E1 on completed, discarded, cancelled; amendment 550).
func TestInsertRefusesAKeyFinishedSinceTheMark(t *testing.T) {
	for _, end := range []states.JobState{states.JobCompleted, states.JobDiscarded, states.JobCancelled} {
		t.Run(string(end), func(t *testing.T) {
			fk := clock.NewFake(epoch)
			l := NewLedger(fk)
			l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a")})
			m := l.Mark() // the pass begins: it reads a as due
			finishKey(t, fk, l, "a", end)
			if n := l.Insert(m, []states.Insert{ins("analyze_asset", "a"), ins("analyze_asset", "c"), ins("enrich_asset", "a")}); n != 2 {
				t.Fatalf("inserted %d, want 2: c and the other kind, not a", n)
			}
			if f := l.Snapshot(); f.Available != 2 {
				t.Fatalf("a second delivery of a: %+v", f)
			}
			// The same mark refuses it again: the record lasts until the next mark.
			if n := l.Insert(m, []states.Insert{ins("analyze_asset", "a")}); n != 0 {
				t.Fatalf("again with the same mark: %d", n)
			}
			// A pass begun after the finish inserts it.
			if n := l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a")}); n != 1 {
				t.Fatalf("after a new mark: %d", n)
			}
			if v := l.Violations(); v != 0 {
				t.Fatalf("table violations: %d", v)
			}
		})
	}
}

// A key that finished before the mark is inserted with it: the pass's reads
// saw its commit (amendment 550).
func TestInsertAcceptsAKeyFinishedBeforeTheMark(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	l.Insert(l.Mark(), []states.Insert{ins("analyze_asset", "a")})
	finishKey(t, fk, l, "a", states.JobCompleted)
	m := l.Mark()
	if n := l.Insert(m, []states.Insert{ins("analyze_asset", "a")}); n != 1 {
		t.Fatalf("inserted %d, want 1", n)
	}
}

// The zero Mark and a mark that is not the latest insert nothing; the latest
// inserts, as often as it is used; Mark forgets the record (amendment 550).
func TestMarkZeroOldAndLatest(t *testing.T) {
	fk := clock.NewFake(epoch)
	l := NewLedger(fk)
	items := []states.Insert{ins("analyze_asset", "a"), ins("analyze_asset", "b")}
	if n := l.Insert(Mark{}, items); n != 0 {
		t.Fatalf("the zero mark on a fresh ledger inserted %d", n)
	}
	old := l.Mark()
	latest := l.Mark()
	if n := l.Insert(old, items); n != 0 {
		t.Fatalf("an old mark inserted %d", n)
	}
	if n := l.Insert(Mark{}, items); n != 0 {
		t.Fatalf("the zero mark inserted %d", n)
	}
	if n := l.Insert(latest, items[:1]); n != 1 {
		t.Fatalf("the latest mark inserted %d", n)
	}
	if n := l.Insert(latest, items); n != 1 {
		t.Fatalf("the latest mark again inserted %d, want b only", n)
	}
	if f := l.Snapshot(); f.Available != 2 {
		t.Fatalf("%+v", f)
	}
	// The record holds only the keys finished since the latest mark.
	finishKey(t, fk, l, "a", states.JobCompleted)
	recorded := func() int { return cell.Do(l.c, func(s *ledgerState) int { return len(s.finished) }) }
	if recorded() != 1 {
		t.Fatalf("recorded %d finishes, want 1", recorded())
	}
	l.Mark()
	if recorded() != 0 {
		t.Fatalf("a mark kept %d finishes", recorded())
	}
	if v := l.Violations(); v != 0 {
		t.Fatalf("table violations: %d", v)
	}
}
