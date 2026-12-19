package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/proof"
	"lumilio.dev/server/internal/scan"
	"lumilio.dev/server/internal/scan/store"
)

func req(trigger scan.Trigger, scope string) scan.Request {
	return scan.Request{Trigger: trigger, Scope: scope}
}

func TestRequestQueuesAndCoalesces(t *testing.T) {
	w := newWorld(t)
	first := must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerWatcher, Scope: "a/b", RequestedBy: "me"}))
	if first.Coalesced || first.Scan.State != scan.ScanQueued || first.Scan.Scope != "a/b" || first.Scan.RequestedBy != "me" || first.Scan.NotBefore != nil {
		t.Fatalf("first = %+v", first)
	}
	later := w.now.Add(time.Hour)
	second := must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerManual, Scope: "a/c", NotBefore: later}))
	if !second.Coalesced || second.Scan.ID != first.Scan.ID || second.Scan.Scope != "a" || second.Scan.NotBefore != nil {
		t.Fatalf("second = %+v", second)
	}
	// The trigger of the queued scan stays.
	if second.Scan.Trigger != scan.TriggerWatcher {
		t.Errorf("trigger = %v", second.Scan.Trigger)
	}
	whole := must(w, scans.Request(w.r1, req(scan.TriggerPeriodic, "")))
	if !whole.Coalesced || whole.Scan.Scope != "" {
		t.Fatalf("whole = %+v", whole)
	}
	if n := w.count("repository_scans", "repository_id = ?1", w.r1.String()); n != 1 {
		t.Errorf("%d scans of r1, want 1", n)
	}
	// Another Repository has its own.
	other := must(w, scans.Request(w.r2, req(scan.TriggerManual, "")))
	if other.Coalesced || other.Scan.ID == first.Scan.ID {
		t.Fatalf("other = %+v", other)
	}
}

func TestRequestKeepsTheEarlierDelayedStart(t *testing.T) {
	w := newWorld(t)
	soon, later := w.now.Add(time.Minute), w.now.Add(time.Hour)
	first := must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerSettle, NotBefore: later}))
	if first.Scan.NotBefore == nil || !first.Scan.NotBefore.Equal(later) {
		t.Fatalf("not_before = %v", first.Scan.NotBefore)
	}
	second := must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerSettle, NotBefore: soon}))
	if second.Scan.NotBefore == nil || !second.Scan.NotBefore.Equal(soon) {
		t.Fatalf("not_before = %v", second.Scan.NotBefore)
	}
	third := must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerSettle, NotBefore: later}))
	if !third.Scan.NotBefore.Equal(soon) {
		t.Fatalf("a later start moved it: %v", third.Scan.NotBefore)
	}
	fourth := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	if fourth.Scan.NotBefore != nil {
		t.Fatalf("now did not win: %v", fourth.Scan.NotBefore)
	}
}

func TestRequestRefusals(t *testing.T) {
	w := newWorld(t)
	// (none) x request: each refusal writes nothing.
	if _, err := do(w, scans.Request(w.r1, req("nope", ""))); !errors.Is(err, scan.ErrInvalid) || !scan.Refused(err) {
		t.Errorf("trigger: %v", err)
	}
	if _, err := do(w, scans.Request(w.r1, req(scan.TriggerManual, "a/../b"))); !errors.Is(err, scan.ErrInvalid) || !scan.Refused(err) {
		t.Errorf("scope: %v", err)
	}
	if _, err := do(w, scans.Request(id.Nth(999999), req(scan.TriggerManual, ""))); !errors.Is(err, scan.ErrRepositoryGone) || !scan.Refused(err) {
		t.Errorf("gone: %v", err)
	}
	// An invalid request is refused before the Repository is looked at.
	if _, err := do(w, scans.Request(id.Nth(999999), req("nope", ""))); !errors.Is(err, scan.ErrInvalid) || errors.Is(err, scan.ErrRepositoryGone) {
		t.Errorf("invalid request of no Repository: %v", err)
	}
	if n := w.count("repository_scans", "1 = 1"); n != 0 {
		t.Errorf("a refused request wrote %d rows", n)
	}
}

// queued x request refuses an invalid request with nothing written
// (amendment 503): the queued scan keeps its scope, start and updated_at. A
// scope a watcher hint can carry from a Linux directory name that is not
// portable is refused like any other that is not a media path.
func TestRequestRefusesAnInvalidRequestOfAQueuedScan(t *testing.T) {
	w := newWorld(t)
	later := w.now.Add(time.Hour)
	q := must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerSettle, Scope: "a/b", NotBefore: later}))
	w.tick(time.Minute)
	for _, bad := range []scan.Request{
		req("nope", "a"), req(scan.TriggerWatcher, "a/c "), req(scan.TriggerWatcher, "a/c."), req(scan.TriggerWatcher, "a/b:c"),
		req(scan.TriggerWatcher, "a/CON"), req(scan.TriggerWatcher, "a/b\x01"), req(scan.TriggerManual, ".lumilio/cache"),
		req(scan.TriggerManual, "a//b"),
	} {
		_, err := do(w, scans.Request(w.r1, bad))
		if !errors.Is(err, scan.ErrInvalid) || !scan.Refused(err) {
			t.Errorf("%+v: %v; want the queued cell's refusal", bad, err)
		}
		got := view(w, scans.Get(w.r1, q.Scan.ID))
		if got.Scope != "a/b" || got.NotBefore == nil || !got.NotBefore.Equal(later) || !got.UpdatedAt.Equal(q.Scan.UpdatedAt) || got.State != scan.ScanQueued {
			t.Fatalf("%+v wrote the queued scan: %+v", bad, got)
		}
	}
	if n := w.count("repository_scans", "1 = 1"); n != 1 {
		t.Errorf("refused requests left %d rows", n)
	}
	// A valid one still joins it.
	if j := must(w, scans.Request(w.r1, req(scan.TriggerWatcher, "a/c"))); !j.Coalesced || j.Scan.Scope != "a" || j.Scan.NotBefore != nil {
		t.Errorf("join = %+v", j)
	}
}

// A sweeping scan that ends with pending counters writes them (the progress
// step, which leaves walking) and then ends from walking, in one transaction
// (amendment 503); a refused end writes neither.
func TestFinishFlushesPendingAsItsOwnStep(t *testing.T) {
	for _, c := range []struct {
		o    scan.Outcome
		want scan.ScanState
	}{{scan.Done, scan.ScanCompleted}, {scan.WentOffline, scan.ScanOffline}, {scan.Cancelled, scan.ScanCancelled}, {scan.Failed, scan.ScanFailed}} {
		w := newWorld(t)
		q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
		must(w, scans.Begin(w.r1))
		cur := "a"
		must(w, scans.Advance(store.Progress{Scan: q.Scan.ID, Sweeping: true, Cursor: &cur, Counters: scan.Counters{Missing: 1}}))
		got := must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: c.o, Pending: scan.Counters{Seen: 5, Deferred: 2}}))
		if got.State != c.want || got.Counters.Seen != 5 || got.Counters.Deferred != 2 || got.Counters.Missing != 1 ||
			got.ResumeAfter == nil || *got.ResumeAfter != "a" || got.FinishedAt == nil {
			t.Errorf("%v: %+v", c.o, got)
		}
		// Ended: a second end with pending is refused by the progress cell and
		// writes nothing.
		before := view(w, scans.Get(w.r1, q.Scan.ID))
		w.tick(time.Minute)
		if _, err := do(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: c.o, Pending: scan.Counters{Seen: 1}})); !scan.Refused(err) {
			t.Errorf("%v: end of an ended scan: %v", c.o, err)
		}
		if after := view(w, scans.Get(w.r1, q.Scan.ID)); after.Counters != before.Counters || !after.UpdatedAt.Equal(before.UpdatedAt) {
			t.Errorf("%v: a refused end wrote %+v", c.o, after)
		}
	}
}

func TestBeginStartsADueScanAndWaitsForADelayedOne(t *testing.T) {
	w := newWorld(t)
	if b := must(w, scans.Begin(w.r1)); b.Scan != nil || b.Started || b.Wait != nil {
		t.Fatalf("nothing to run: %+v", b)
	}
	later := w.now.Add(time.Hour)
	q := must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerSettle, NotBefore: later}))
	b := must(w, scans.Begin(w.r1))
	if b.Started || b.Scan == nil || b.Scan.State != scan.ScanQueued || b.Wait == nil || !b.Wait.Equal(later) {
		t.Fatalf("not due: %+v", b)
	}
	if got := view(w, scans.Get(w.r1, q.Scan.ID)); got.State != scan.ScanQueued || got.StartedAt != nil || !got.UpdatedAt.Equal(q.Scan.UpdatedAt) {
		t.Fatalf("a wait wrote: %+v", got)
	}
	w.tick(2 * time.Hour)
	b = must(w, scans.Begin(w.r1))
	if !b.Started || b.Scan.State != scan.ScanWalking || b.Scan.StartedAt == nil {
		t.Fatalf("due: %+v", b)
	}
	// A running scan is the turn's, and a queued one beside it waits.
	must(w, scans.Request(w.r1, req(scan.TriggerManual, "x")))
	again := must(w, scans.Begin(w.r1))
	if again.Started || again.Scan == nil || again.Scan.ID != q.Scan.ID || again.Scan.State != scan.ScanWalking {
		t.Fatalf("running: %+v", again)
	}
	if n := w.count("repository_scans", "repository_id = ?1 AND status = 'queued'", w.r1.String()); n != 1 {
		t.Errorf("queued scans = %d", n)
	}
}

func TestAdvanceAndFinish(t *testing.T) {
	w := newWorld(t)
	q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	if _, err := do(w, scans.Advance(store.Progress{Scan: q.Scan.ID})); !scan.Refused(err) {
		t.Fatalf("progress of a queued scan: %v", err)
	}
	must(w, scans.Begin(w.r1))
	cur := "a/b"
	got := must(w, scans.Advance(store.Progress{Scan: q.Scan.ID, Cursor: &cur, Counters: scan.Counters{Seen: 3, NewEntries: 2, Errors: 1}}))
	if got.State != scan.ScanWalking || got.ResumeAfter == nil || *got.ResumeAfter != "a/b" || got.Counters.Seen != 3 || got.Counters.NewEntries != 2 {
		t.Fatalf("advance: %+v", got)
	}
	got = must(w, scans.Advance(store.Progress{Scan: q.Scan.ID, Sweeping: true, Counters: scan.Counters{Missing: 1}}))
	if got.State != scan.ScanSweeping || got.ResumeAfter == nil || *got.ResumeAfter != "a/b" || got.Counters.Missing != 1 {
		t.Fatalf("sweep keeps the cursor: %+v", got)
	}
	got = must(w, scans.Advance(store.Progress{Scan: q.Scan.ID, Counters: scan.Counters{Seen: 1}}))
	if got.State != scan.ScanWalking || got.Counters.Seen != 4 {
		t.Fatalf("progress after a sweep: %+v", got)
	}
	if _, err := do(w, scans.Advance(store.Progress{Scan: q.Scan.ID, Counters: scan.Counters{Seen: -1}})); !errors.Is(err, scan.ErrInvalid) {
		t.Fatalf("negative counters: %v", err)
	}

	follow := &scan.SettleFollowUp{Scope: "a", NotBefore: w.now.Add(time.Minute)}
	done := must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: scan.Done, Pending: scan.Counters{Deferred: 2}, FollowUp: follow}))
	if done.State != scan.ScanCompleted || done.FinishedAt == nil || done.Counters.Deferred != 2 || done.ErrorCode != "" {
		t.Fatalf("finish: %+v", done)
	}
	next := view(w, scans.Current(w.r1))
	if next.Queued == nil || next.Queued.Trigger != scan.TriggerSettle || next.Queued.Scope != "a" || next.Queued.NotBefore == nil {
		t.Fatalf("follow-up: %+v", next.Queued)
	}
	if _, err := do(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: scan.Done})); !scan.Refused(err) {
		t.Fatalf("finish of a completed scan: %v", err)
	}
	if _, err := do(w, scans.Advance(store.Progress{Scan: q.Scan.ID})); !scan.Refused(err) {
		t.Fatalf("progress of a completed scan: %v", err)
	}
}

func TestFinishOutcomes(t *testing.T) {
	cases := []struct {
		o     scan.Outcome
		cause string
		state scan.ScanState
		code  string
	}{
		{scan.WentOffline, "", scan.ScanOffline, "repository_offline"},
		{scan.Cancelled, "", scan.ScanCancelled, ""},
		{scan.Failed, "", scan.ScanFailed, "repository_scan_failed"},
		{scan.Failed, "disk_full", scan.ScanFailed, "disk_full"},
	}
	for _, c := range cases {
		w := newWorld(t)
		q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
		must(w, scans.Begin(w.r1))
		got := must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: c.o, Cause: c.cause}))
		if got.State != c.state || got.ErrorCode != c.code {
			t.Errorf("%v: %+v", c.o, got)
		}
		st := view(w, scans.StateOf(w.r1))
		if st.Pending || (c.state == scan.ScanFailed) != (st.TerminalError != "") {
			t.Errorf("%v: monitoring %+v", c.o, st)
		}
		if c.state == scan.ScanFailed && st.TerminalError != c.code {
			t.Errorf("terminal error %q", st.TerminalError)
		}
	}
}

func TestCancel(t *testing.T) {
	w := newWorld(t)
	q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	if _, err := do(w, scans.Cancel(w.r2, q.Scan.ID)); !errors.Is(err, scan.ErrNotFound) {
		t.Fatalf("cancel under another Repository: %v", err)
	}
	got := must(w, scans.Cancel(w.r1, q.Scan.ID))
	if got.State != scan.ScanCancelled || !got.CancelRequested || got.FinishedAt == nil {
		t.Fatalf("queued cancel: %+v", got)
	}
	// A cancelled scan's cancel rewrites the flag and updated_at only.
	w.tick(time.Minute)
	again := must(w, scans.Cancel(w.r1, q.Scan.ID))
	if again.State != scan.ScanCancelled || !again.CancelRequested || !again.UpdatedAt.After(got.UpdatedAt) ||
		again.FinishedAt == nil || !again.FinishedAt.Equal(*got.FinishedAt) {
		t.Fatalf("again: %+v after %+v", again, got)
	}
	// A running scan keeps its status and has the flag set.
	r := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	must(w, scans.Begin(w.r1))
	run := must(w, scans.Cancel(w.r1, r.Scan.ID))
	if run.State != scan.ScanWalking || !run.CancelRequested || run.FinishedAt != nil {
		t.Fatalf("running cancel: %+v", run)
	}
	if _, err := do(w, scans.Cancel(w.r1, id.Nth(777777))); !errors.Is(err, scan.ErrNotFound) {
		t.Fatalf("no scan: %v", err)
	}
}

// cancel-request leaves an ended scan's status and writes the flag and
// updated_at, because the UPDATE has no status guard (repository-scan.md:82-85).
func TestCancelOfAnEndedScanSetsTheFlag(t *testing.T) {
	for _, o := range []struct {
		name    string
		outcome scan.Outcome
		state   scan.ScanState
	}{
		{"completed", scan.Done, scan.ScanCompleted},
		{"offline", scan.WentOffline, scan.ScanOffline},
		{"failed", scan.Failed, scan.ScanFailed},
	} {
		t.Run(o.name, func(t *testing.T) {
			w := newWorld(t)
			q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
			must(w, scans.Begin(w.r1))
			ended := must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: o.outcome}))
			if ended.State != o.state || ended.CancelRequested {
				t.Fatalf("ended: %+v", ended)
			}
			w.tick(time.Minute)
			got := must(w, scans.Cancel(w.r1, q.Scan.ID))
			if got.State != o.state || !got.CancelRequested || !got.UpdatedAt.After(ended.UpdatedAt) ||
				got.FinishedAt == nil || !got.FinishedAt.Equal(*ended.FinishedAt) || got.ErrorCode != ended.ErrorCode {
				t.Fatalf("cancelled: %+v after %+v", got, ended)
			}
		})
	}
}

// (none) x request inserts a row with the cell's status; a Repository whose
// scans have all ended, or one is running, gets a new row beside them and the
// old ones are not changed.
func TestRequestInsertsBesideEndedAndRunningScans(t *testing.T) {
	w := newWorld(t)
	first := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	if first.Coalesced || first.Scan.State != scan.ScanQueued {
		t.Fatalf("(none) x request: %+v", first)
	}
	ends := []scan.Outcome{scan.Done, scan.WentOffline, scan.Failed, scan.Cancelled}
	var ended []scan.Scan
	prev := first
	for i, o := range ends {
		if i > 0 {
			prev = must(w, scans.Request(w.r1, req(scan.TriggerPeriodic, "")))
			if prev.Coalesced || prev.Scan.State != scan.ScanQueued {
				t.Fatalf("request after an ended scan: %+v", prev)
			}
		}
		must(w, scans.Begin(w.r1))
		ended = append(ended, must(w, scans.Finish(store.Ending{Scan: prev.Scan.ID, Outcome: o})))
		w.tick(time.Second)
	}
	for i, e := range ended {
		if got := view(w, scans.Get(w.r1, e.ID)); got.State != e.State || !got.UpdatedAt.Equal(e.UpdatedAt) {
			t.Errorf("ended scan %d changed: %+v", i, got)
		}
	}
	last := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	if last.Coalesced || last.Scan.State != scan.ScanQueued || last.Scan.ID == ended[len(ended)-1].ID {
		t.Fatalf("request after all ended: %+v", last)
	}
	must(w, scans.Begin(w.r1))
	beside := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	if beside.Coalesced || beside.Scan.State != scan.ScanQueued || beside.Scan.ID == last.Scan.ID {
		t.Fatalf("request beside a running scan: %+v", beside)
	}
	if n := w.count("repository_scans", "repository_id = ?1", w.r1.String()); n != 6 {
		t.Errorf("scans = %d, want 6", n)
	}
}

// A turn error that leaves the scan as it is goes through the table and writes
// nothing (repository-scan.md:79-81).
func TestFinishWithATurnErrorThatLeavesTheScan(t *testing.T) {
	w := newWorld(t)
	q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	stay := func(want scan.ScanState) {
		t.Helper()
		before := view(w, scans.Get(w.r1, q.Scan.ID))
		w.tick(time.Minute)
		got := must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: scan.Errored, Pending: scan.Counters{Seen: 9}}))
		after := view(w, scans.Get(w.r1, q.Scan.ID))
		if got.State != want || after.State != want || !after.UpdatedAt.Equal(before.UpdatedAt) || after.FinishedAt != nil ||
			after.Counters != before.Counters || after.ErrorCode != "" {
			t.Fatalf("a turn error at %v wrote: %+v after %+v", want, after, before)
		}
	}
	stay(scan.ScanQueued)
	must(w, scans.Begin(w.r1))
	stay(scan.ScanWalking)
	must(w, scans.Advance(store.Progress{Scan: q.Scan.ID, Sweeping: true}))
	stay(scan.ScanSweeping)
	must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: scan.Done}))
	if _, err := do(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: scan.Errored})); !scan.Refused(err) {
		t.Errorf("a turn error of an ended scan: %v", err)
	}
}

func TestReads(t *testing.T) {
	w := newWorld(t)
	if _, err := look(w, scans.Latest(w.r1)); !errors.Is(err, scan.ErrNotFound) {
		t.Fatalf("latest of none: %v", err)
	}
	if got := view(w, scans.List(w.r1, 10, 0)); got == nil || len(got) != 0 {
		t.Fatalf("list of none = %#v", got)
	}
	var ids []id.ID
	for i := 0; i < 3; i++ {
		q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
		ids = append(ids, q.Scan.ID)
		must(w, scans.Begin(w.r1))
		must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: scan.Done}))
		w.tick(time.Second)
	}
	list := view(w, scans.List(w.r1, 2, 0))
	if len(list) != 2 || list[0].ID != ids[2] || list[1].ID != ids[1] {
		t.Fatalf("list = %+v", list)
	}
	if rest := view(w, scans.List(w.r1, 2, 2)); len(rest) != 1 || rest[0].ID != ids[0] {
		t.Fatalf("page 2 = %+v", rest)
	}
	// The limit and the offset are bound to their own placeholders: a swap
	// would answer two rows here.
	if one := view(w, scans.List(w.r1, 1, 2)); len(one) != 1 || one[0].ID != ids[0] {
		t.Fatalf("limit 1 offset 2 = %+v", one)
	}
	if one := view(w, scans.List(w.r1, 1, 1)); len(one) != 1 || one[0].ID != ids[1] {
		t.Fatalf("limit 1 offset 1 = %+v", one)
	}
	if latest := view(w, scans.Latest(w.r1)); latest.ID != ids[2] {
		t.Fatalf("latest = %+v", latest)
	}
	if _, err := look(w, scans.Get(w.r2, ids[0])); !errors.Is(err, scan.ErrNotFound) {
		t.Fatalf("get under another Repository: %v", err)
	}
	st := view(w, scans.StateOf(w.r1))
	if st.Pending || st.CompletedAt == nil {
		t.Fatalf("state = %+v", st)
	}
	if _, err := look(w, scans.StateOf(id.Nth(999999))); !errors.Is(err, scan.ErrNotFound) {
		t.Fatalf("state of no Repository: %v", err)
	}
}

func TestDerivableAndNextDeferred(t *testing.T) {
	w := newWorld(t)
	later := w.now.Add(time.Hour)
	must(w, scans.Request(w.r1, scan.Request{Trigger: scan.TriggerSettle, NotBefore: later}))
	must(w, scans.Request(w.r2, req(scan.TriggerManual, "")))
	got := view(w, scans.Derivable(w.now))
	if len(got) != 1 || got[0] != w.r2 {
		t.Fatalf("derivable = %v", got)
	}
	next := view(w, scans.NextDeferred(w.now))
	if !next.OK || !next.At.Equal(later) {
		t.Fatalf("next = %+v", next)
	}
	// A running scan is derived whatever the clock.
	w.tick(2 * time.Hour)
	must(w, scans.Begin(w.r1))
	if got := view(w, scans.Derivable(w.now)); len(got) != 2 {
		t.Fatalf("derivable after start = %v", got)
	}
	if next := view(w, scans.NextDeferred(w.now)); next.OK {
		t.Fatalf("nothing is deferred: %+v", next)
	}
}

// repository-deleted: a Repository's removal takes its scans by the cascade the
// schema declares (the follower of repositories; the removal itself is
// storage/compose's, built later).
func TestRepositoryRemovalTakesItsScansByCascade(t *testing.T) {
	w := newWorld(t)
	got := view(w, db.Read[string](func(q db.Query) (string, error) {
		var out string
		err := q.Row(`SELECT on_delete FROM pragma_foreign_key_list('repository_scans') WHERE "table" = 'repositories'`).Scan(&out)
		return out, err
	}))
	if got != "CASCADE" {
		t.Errorf("repository_scans.repository_id on delete = %q", got)
	}
}

func TestCreditHashGoesToTheLatestStartedScan(t *testing.T) {
	w := newWorld(t)
	if ok := must(w, scans.CreditHash(w.r1, store.HashCredit{Bytes: 10})); ok {
		t.Fatal("credited a Repository with no started scan")
	}
	q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
	if ok := must(w, scans.CreditHash(w.r1, store.HashCredit{Bytes: 10})); ok {
		t.Fatal("credited a queued scan")
	}
	must(w, scans.Begin(w.r1))
	must(w, scans.CreditHash(w.r1, store.HashCredit{Bytes: 10, Moved: 2}))
	must(w, scans.CreditHash(w.r1, store.HashCredit{Bytes: 5}))
	got := view(w, scans.Get(w.r1, q.Scan.ID))
	if got.Counters.Hashed != 2 || got.Counters.BytesHashed != 15 || got.Counters.Moved != 2 || got.State != scan.ScanWalking {
		t.Fatalf("credit: %+v", got)
	}
	if _, err := do(w, scans.CreditHash(w.r1, store.HashCredit{Bytes: -1})); !errors.Is(err, scan.ErrInvalid) {
		t.Fatalf("negative: %v", err)
	}
}

// A scan with no row is stepped from (none): each path that meets one answers
// what the cell of its event says (a refusal, not found), and the answer is the
// table's own, not a shortcut of the store.
func TestPathsOfAnAbsentScanStepTheNoneCell(t *testing.T) {
	w := newWorld(t)
	missing := id.Nth(777777)
	dir := scan.Row{Path: "d", PathKey: "d", Kind: asset.Directory}
	cell := func(name string, err error, want error) {
		t.Helper()
		if err == nil || !scan.Refused(err) || !errors.Is(err, scan.ErrNotFound) || err.Error() != want.Error() {
			t.Errorf("%s: %v; the (none) cell answers %v", name, err, want)
		}
	}
	_, err := do(w, scans.Cancel(w.r1, missing))
	cell("cancel", err, scan.DecideAbsentCancel())
	_, err = do(w, scans.Advance(store.Progress{Scan: missing}))
	cell("progress", err, scan.DecideAbsent(scan.ScanOnProgress))
	_, err = do(w, scans.Advance(store.Progress{Scan: missing, Sweeping: true}))
	cell("sweep", err, scan.DecideAbsent(scan.ScanOnSweep))
	for o, ev := range map[scan.Outcome]scan.ScanEvent{
		scan.Done: scan.ScanOnWalkDone, scan.WentOffline: scan.ScanOnOfflineDetected, scan.Cancelled: scan.ScanOnCancelHonoured,
		scan.Failed: scan.ScanOnTurnError, scan.Errored: scan.ScanOnTurnError,
	} {
		_, err = do(w, scans.Finish(store.Ending{Scan: missing, Outcome: o}))
		cell(string(ev), err, scan.DecideAbsent(ev))
	}
	_, err = do(w, commits.ApplyDirectory(store.DirectoryCommit{Scan: missing}))
	cell("apply directory", err, scan.DecideAbsent(scan.ScanOnProgress))
	_, err = do(w, commits.Sweep(store.SweepCommit{Scan: missing, Directory: dir, Absent: proof.MintAbsence(w.r1, "d", true)}))
	cell("commit sweep", err, scan.DecideAbsent(scan.ScanOnSweep))
	// A Repository with no scan: the turn starts nothing, as (none) x start-due
	// refuses, and writes nothing.
	if err := scan.DecideAbsentStart(); !scan.Refused(err) {
		t.Fatalf("(none) x start-due: %v", err)
	}
	if b := must(w, scans.Begin(w.r1)); b.Scan != nil || b.Started || b.Wait != nil {
		t.Errorf("begin with no scan: %+v", b)
	}
	if n := w.count("repository_scans", "1 = 1"); n != 0 {
		t.Errorf("a refused path wrote %d scans", n)
	}
	// A running scan with nothing queued is the turn's, through start-due x
	// walking (refused), and starts nothing.
	run := w.running(w.r1)
	if b := must(w, scans.Begin(w.r1)); b.Started || b.Scan == nil || b.Scan.ID != run.ID {
		t.Errorf("begin beside a running scan: %+v", b)
	}
}

// relocate ends a running scan cancelled, with the flag and finished_at =
// updated_at = now, the counters and cursor kept, and answers it
// (legacy: repo_relocate_observation.go:40-46; amendment 477).
func TestRelocateEndsARunningScan(t *testing.T) {
	for _, sweeping := range []bool{false, true} {
		w := newWorld(t)
		q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "")))
		must(w, scans.Begin(w.r1))
		cur := "a/b"
		must(w, scans.Advance(store.Progress{Scan: q.Scan.ID, Cursor: &cur, Sweeping: sweeping, Counters: scan.Counters{Seen: 3, NewEntries: 2, Errors: 1}}))
		before := get(w, q.Scan.ID)
		w.tick(time.Minute)
		got := must(w, scans.Relocate(w.r1))
		if got == nil || got.ID != q.Scan.ID || got.State != scan.ScanCancelled || !got.CancelRequested ||
			got.FinishedAt == nil || !got.FinishedAt.Equal(w.now) || !got.UpdatedAt.Equal(w.now) {
			t.Fatalf("sweeping=%v relocated: %+v", sweeping, got)
		}
		if got.Counters != before.Counters || got.ResumeAfter == nil || *got.ResumeAfter != cur || got.ErrorCode != before.ErrorCode ||
			!got.CreatedAt.Equal(before.CreatedAt) {
			t.Fatalf("counters, cursor or error code changed: %+v after %+v", got, before)
		}
		if again := must(w, scans.Relocate(w.r1)); again != nil {
			t.Fatalf("second relocate answered %+v", again)
		}
	}
}

// Every other row keeps its cell: unchanged, and the answer is nil.
func TestRelocateLeavesOtherScansAlone(t *testing.T) {
	for _, o := range []struct {
		name    string
		outcome scan.Outcome
	}{
		{"queued", 0}, {"completed", scan.Done}, {"offline", scan.WentOffline}, {"failed", scan.Failed}, {"cancelled", scan.Cancelled},
	} {
		t.Run(o.name, func(t *testing.T) {
			w := newWorld(t)
			q := must(w, scans.Request(w.r1, req(scan.TriggerManual, "x")))
			if o.outcome != 0 {
				must(w, scans.Begin(w.r1))
				must(w, scans.Finish(store.Ending{Scan: q.Scan.ID, Outcome: o.outcome}))
			}
			before := get(w, q.Scan.ID)
			w.tick(time.Minute)
			if got := must(w, scans.Relocate(w.r1)); got != nil {
				t.Fatalf("answered %+v", got)
			}
			if after := get(w, q.Scan.ID); !sameScan(after, before) {
				t.Fatalf("row changed: %+v -> %+v", before, after)
			}
		})
	}
}

func TestRelocateOfARepositoryWithNoScan(t *testing.T) {
	w := newWorld(t)
	got, err := do(w, scans.Relocate(w.r1))
	if err != nil || got != nil {
		t.Fatalf("no row: %+v, %v", got, err)
	}
}

func get(w *world, sid id.ID) scan.Scan {
	w.t.Helper()
	s, err := catalogtest.Read(w.t, w.d, scans.Get(w.r1, sid))
	if err != nil {
		w.t.Fatalf("get: %v", err)
	}
	return s
}

// sameScan compares every field of two scans, following the pointers.
func sameScan(a, b scan.Scan) bool {
	return a.ID == b.ID && a.Repository == b.Repository && a.Trigger == b.Trigger &&
		a.Scope == b.Scope && a.State == b.State && samePtr(a.ResumeAfter, b.ResumeAfter, func(x, y string) bool { return x == y }) &&
		samePtr(a.NotBefore, b.NotBefore, time.Time.Equal) && a.RequestedBy == b.RequestedBy &&
		a.Counters == b.Counters && a.ErrorCode == b.ErrorCode && a.CancelRequested == b.CancelRequested &&
		a.CreatedAt.Equal(b.CreatedAt) && samePtr(a.StartedAt, b.StartedAt, time.Time.Equal) &&
		samePtr(a.FinishedAt, b.FinishedAt, time.Time.Equal) && a.UpdatedAt.Equal(b.UpdatedAt)
}

func samePtr[T any](a, b *T, eq func(T, T) bool) bool {
	if a == nil || b == nil {
		return a == b
	}
	return eq(*a, *b)
}
