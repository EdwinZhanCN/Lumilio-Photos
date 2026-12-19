package store_test

import (
	"errors"
	"testing"

	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// event-projection-pipeline and event-rebuild-pause fact-changed: the row is
// created, then only the revisions move; the pause flag is not touched.
func TestMarkFactsChanged(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	if got := must(w, store.MarkFactsChanged(sc, w.alice, "first")); got != 1 {
		t.Fatalf("first source revision %d", got)
	}
	st := view(w, state.Get(sc, w.alice))
	if st == nil || st.SourceRevision != 1 || st.Revision != 0 || st.PublishedRevision != 0 || !st.Pending() {
		t.Fatalf("state %+v", st)
	}
	p := view(w, pipe.Get(sc, w.alice))
	if p == nil || p.Source != 1 || p.Version != 1 || p.Applied != 0 || p.Priority != event.PriorityBackground || !p.Due() {
		t.Fatalf("pipeline %+v", p)
	}
	must(w, state.SetPaused(sc, w.alice, true))
	if got := must(w, store.MarkFactsChanged(sc, w.alice, "second")); got != 2 {
		t.Fatalf("second source revision %d", got)
	}
	st = view(w, state.Get(sc, w.alice))
	if !st.Paused || st.Revision != 1 || st.SourceRevision != 2 {
		t.Errorf("a paused owner's facts still move the revisions: %+v", st)
	}
	p = view(w, pipe.Get(sc, w.alice))
	if p.Source != 2 || p.Version != 2 {
		t.Errorf("pipeline %+v", p)
	}
	if n := w.count(`SELECT count(*) FROM event_dirty_ranges WHERE owner_id = ?1`, int64(w.alice)); n != 2 {
		t.Errorf("%d ledger rows", n)
	}
	if _, err := do(w, store.MarkFactsChanged(sc, w.alice, "")); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("no reason: %v", err)
	}
	if view(w, pipe.Get(owner.Of(w.bob), w.bob)) != nil {
		t.Error("the other owner has a pipeline row")
	}
}

// The follower of assets: a purge invalidates the owner's events in the
// statement that deletes the Asset, once per owner per transaction.
func TestAssetPurgeInvalidates(t *testing.T) {
	w := newWorld(t)
	a1, a2, a3 := w.ins(w.alice, "a.jpg", 1, "PHOTO"), w.ins(w.alice, "b.jpg", 2, "PHOTO"), w.ins(w.alice, "c.jpg", 3, "PHOTO")
	b1 := w.ins(w.bob, "bob.jpg", 1, "PHOTO")
	w.publish(w.alice, w.pub(a1.MediaItem, a2.MediaItem, a3.MediaItem))
	sc := owner.Of(w.alice)
	before := view(w, state.Get(sc, w.alice))
	w.tick()
	w.purgeAll(a1, a2)
	after := view(w, state.Get(sc, w.alice))
	if after.SourceRevision != before.SourceRevision+1 || after.Revision != before.Revision+1 {
		t.Errorf("two assets purged in one transaction: %+v -> %+v", before, after)
	}
	if n := w.count(`SELECT count(*) FROM event_dirty_ranges WHERE owner_id = ?1 AND reason = 'asset_purged'`, int64(w.alice)); n != 1 {
		t.Errorf("%d ledger rows for one transaction", n)
	}
	p := view(w, pipe.Get(sc, w.alice))
	if p == nil || p.Source != after.SourceRevision || !p.Due() {
		t.Errorf("pipeline %+v", p)
	}
	// The membership of the purged media went with it, the event stays active.
	if ms := w.members(w.alice, view(w, events.Get(sc, w.alice, mustEvent(t, w))).ID); len(ms) != 1 || ms[0] != a3.MediaItem {
		t.Errorf("members after purge %v", ms)
	}
	w.tick()
	w.purgeAll(a3)
	if again := view(w, state.Get(sc, w.alice)); again.SourceRevision != after.SourceRevision+1 {
		t.Errorf("a second transaction bumps again: %+v", again)
	}
	// The other owner's row was never touched, and has none.
	if view(w, state.Get(owner.Of(w.bob), w.bob)) != nil {
		t.Error("another owner's purge-free events state exists")
	}
	w.purgeAll(b1)
	if bobs := view(w, state.Get(owner.Of(w.bob), w.bob)); bobs == nil || bobs.SourceRevision != 1 {
		t.Errorf("bob's state %+v", bobs)
	}
}

func mustEvent(t *testing.T, w *world) id.ID {
	t.Helper()
	var s string
	if err := w.write(func(tx db.Tx) error {
		return tx.Row(`SELECT event_id FROM events WHERE owner_id = ?1`, int64(w.alice)).Scan(&s)
	}); err != nil {
		t.Fatal(err)
	}
	v, _ := id.Parse(s)
	return v
}

func TestPipelineRequestCommit(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a := w.media(w.alice, "a.jpg", 1)
	// A request raised by the owner: forced, interactive, restarts the projection.
	must(w, store.MarkFactsChanged(sc, w.alice, "x"))
	req := must(w, runs.Request(sc, w.alice))
	p := view(w, pipe.Get(sc, w.alice))
	if p.Version != 2 || p.Priority != event.PriorityInteractive || p.Applied != 0 || req.RequestedRevision != 1 {
		t.Fatalf("after request %+v %+v", p, req)
	}
	if pend := view(w, pipe.Pending(sc)); len(pend) != 1 || pend[0].Owner != w.alice || pend[0].Source != 1 || pend[0].Version != 2 {
		t.Fatalf("pending %+v", pend)
	}
	pub := store.Publication{Events: []store.PublishedEvent{w.pub(a)}}
	// A commit at an older version is stale and writes nothing.
	if out := must(w, pipe.CommitPublication(sc, w.alice, 1, 1, pub)); out != event.CommitStale {
		t.Errorf("stale version: %s", out)
	}
	if n := w.count(`SELECT count(*) FROM events`); n != 0 {
		t.Errorf("a stale commit published %d events", n)
	}
	// The matching commit publishes and applies in one transaction.
	if out := must(w, pipe.CommitPublication(sc, w.alice, 1, 2, pub)); out != event.CommitApplied {
		t.Fatalf("matching commit: %s", out)
	}
	p = view(w, pipe.Get(sc, w.alice))
	if p.Applied != 1 || p.Due() || p.Cursor != "" || p.TerminalError != "" {
		t.Errorf("after commit %+v", p)
	}
	if st := view(w, state.Get(sc, w.alice)); st.PublishedRevision != 1 || st.Pending() {
		t.Errorf("state %+v", st)
	}
	if run := view(w, runs.Get(sc, w.alice, req.Run)); run.State != event.RunSucceeded {
		t.Errorf("run %+v", run)
	}
	if out := must(w, pipe.CommitPublication(sc, w.alice, 1, 2, pub)); out != event.CommitDuplicate {
		t.Errorf("a second commit: %s", out)
	}
	if len(view(w, pipe.Pending(sc))) != 0 {
		t.Error("an applied row is not pending")
	}
	// A commit whose publish is refused (paused) is stale and applies nothing.
	must(w, store.MarkFactsChanged(sc, w.alice, "again"))
	must(w, state.SetPaused(sc, w.alice, true))
	p = view(w, pipe.Get(sc, w.alice))
	if out := must(w, pipe.CommitPublication(sc, w.alice, p.Source, p.Version, pub)); out != event.CommitStale {
		t.Errorf("a paused commit: %s", out)
	}
	if view(w, pipe.Get(sc, w.alice)).Applied != 1 {
		t.Error("a refused publish applied the row")
	}
}

func TestPipelineTerminalFailureAndRetry(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	if ok := must(w, pipe.TerminalFailure(sc, w.alice, 1, 1, "boom")); ok {
		t.Error("an absent row refuses a terminal failure")
	}
	must(w, store.MarkFactsChanged(sc, w.alice, "x"))
	if ok := must(w, pipe.TerminalFailure(sc, w.alice, 1, 9, "boom")); ok {
		t.Error("a row that moved on refuses")
	}
	if ok := must(w, pipe.TerminalFailure(sc, w.alice, 1, 1, "boom")); !ok {
		t.Fatal("a pending row records a failure")
	}
	p := view(w, pipe.Get(sc, w.alice))
	if p.TerminalError != "boom" || p.Due() {
		t.Errorf("row %+v", p)
	}
	if len(view(w, pipe.Pending(sc))) != 0 {
		t.Error("a terminal-failed row is not derived")
	}
	// A request of a pending row has no terminal error to retry.
	if _, err := do(w, pipe.Request(sc, w.alice, event.PipeOnSchedulerPass, 1)); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("scheduler-pass is no request: %v", err)
	}
	// Retry only touches the terminal rows of the scope: bob's pending row stays.
	must(w, store.MarkFactsChanged(owner.Of(w.bob), w.bob, "y"))
	if n := must(w, pipe.RetryFailed(owner.Of(w.bob), 10)); n != 0 {
		t.Errorf("bob retried %d", n)
	}
	if n := must(w, pipe.RetryFailed(owner.System(), 10)); n != 1 {
		t.Fatalf("retry %d", n)
	}
	p = view(w, pipe.Get(sc, w.alice))
	if p.TerminalError != "" || !p.Due() || p.Version != 2 || p.Source != 1 {
		t.Errorf("after retry %+v", p)
	}
	if _, err := do(w, pipe.Request(sc, w.alice, event.PipeOnRetryFailed, 1)); !refusal(err) {
		t.Errorf("a retry of a pending row: %v", err)
	}
}

// A delivery of an earlier revision misses a row that moved on: the row stays
// pending and nothing is written (amendment 495; catalog_handlers.go:435-438).
func TestPipelineTerminalFailureMovedRow(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	must(w, store.MarkFactsChanged(sc, w.alice, "x"))
	must(w, store.MarkFactsChanged(sc, w.alice, "y"))
	before := view(w, pipe.Get(sc, w.alice))
	if before == nil || before.Source != 2 || event.PipelineOf(before) != event.PipePending {
		t.Fatalf("row %+v", before)
	}
	for _, c := range []struct{ source, version uint64 }{{1, before.Version}, {before.Source, before.Version - 1}} {
		if ok := must(w, pipe.TerminalFailure(sc, w.alice, c.source, c.version, "x")); ok {
			t.Errorf("(%d, %d) on a row at (%d, %d) recorded a failure", c.source, c.version, before.Source, before.Version)
		}
	}
	if n := w.count(`SELECT count(*) FROM event_projection_pipeline_state WHERE owner_id = ?1 AND terminal_error IS NULL`, int64(w.alice)); n != 1 {
		t.Errorf("terminal_error written on a moved row (%d rows NULL)", n)
	}
	if after := view(w, pipe.Get(sc, w.alice)); *after != *before {
		t.Errorf("row changed: %+v -> %+v", before, after)
	}
	// At the row's own revision and version the failure is recorded.
	if ok := must(w, pipe.TerminalFailure(sc, w.alice, before.Source, before.Version, "x")); !ok {
		t.Error("a pending row at the delivery's revision records a failure")
	}
}

func TestPauseAndResume(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	// Unpause of no row: the row is created enabled and no run is queued.
	if run := must(w, state.SetPaused(sc, w.alice, false)); !run.IsZero() {
		t.Errorf("run %v", run)
	}
	if st := view(w, state.Get(sc, w.alice)); st == nil || st.Paused || st.SourceRevision != 0 {
		t.Fatalf("state %+v", st)
	}
	must(w, state.SetPaused(sc, w.alice, true))
	must(w, state.SetPaused(sc, w.alice, true))
	must(w, store.MarkFactsChanged(sc, w.alice, "x"))
	// Unpause with pending work queues one run and requests the projection.
	run := must(w, state.SetPaused(sc, w.alice, false))
	if run.IsZero() {
		t.Fatal("no run was queued")
	}
	r := view(w, runs.Get(sc, w.alice, run))
	if r.State != event.RunQueued || r.RequestedRevision != 1 {
		t.Errorf("run %+v", r)
	}
	if p := view(w, pipe.Get(sc, w.alice)); p.Version != 2 || p.Priority != event.PriorityBackground {
		t.Errorf("pipeline %+v", p)
	}
	// With a run already queued no run is queued, but the projection is still
	// requested (commands.go:250-261): the version moves on.
	must(w, state.SetPaused(sc, w.alice, true))
	if again := must(w, state.SetPaused(sc, w.alice, false)); !again.IsZero() {
		t.Errorf("a second unpause queued %v", again)
	}
	if p := view(w, pipe.Get(sc, w.alice)); p.Version != 3 || p.TerminalError != "" {
		t.Errorf("pipeline after a second unpause %+v", p)
	}
	// A rebuild request while paused is accepted and leaves the flag.
	must(w, state.SetPaused(sc, w.alice, true))
	req := must(w, runs.Request(sc, w.alice))
	if req.Run != run || req.Created {
		t.Errorf("request %+v", req)
	}
	if !view(w, state.Get(sc, w.alice)).Paused {
		t.Error("a request cleared the pause flag")
	}
}

func TestInitializeBackfill(t *testing.T) {
	w := newWorld(t)
	w.media(w.alice, "a.jpg", 1)
	w.media(w.alice, "b.jpg", 30)
	got := must(w, state.InitializeBackfill(owner.System()))
	if len(got) != 1 || got[0] != w.alice {
		t.Fatalf("queued %v", got)
	}
	if st := view(w, state.Get(owner.Of(w.alice), w.alice)); st == nil || st.SourceRevision != 1 || st.Paused {
		t.Errorf("alice %+v", st)
	}
	if st := view(w, state.Get(owner.Of(w.bob), w.bob)); st == nil || st.SourceRevision != 1 {
		t.Errorf("bob (no media) still gets a row: %+v", st)
	}
	if p := view(w, pipe.Get(owner.Of(w.bob), w.bob)); p != nil {
		t.Errorf("bob has no candidate media and no projection request: %+v", p)
	}
	if p := view(w, pipe.Get(owner.Of(w.alice), w.alice)); p == nil || p.Source != 1 {
		t.Errorf("alice pipeline %+v", p)
	}
	if n := w.count(`SELECT count(*) FROM event_dirty_ranges WHERE reason = 'initial_backfill'`); n != 1 {
		t.Errorf("%d backfill ranges", n)
	}
	// A row that exists is not touched, the flag included.
	must(w, state.SetPaused(owner.Of(w.alice), w.alice, true))
	if got := must(w, state.InitializeBackfill(owner.System())); len(got) != 0 {
		t.Errorf("second pass queued %v", got)
	}
	if !view(w, state.Get(owner.Of(w.alice), w.alice)).Paused {
		t.Error("the backfill reset the flag")
	}
	// The scope bounds the owners.
	w2 := newWorld(t)
	got = must(w2, state.InitializeBackfill(owner.Of(w2.bob)))
	if len(got) != 0 || view(w2, state.Get(owner.Of(w2.alice), w2.alice)) != nil {
		t.Errorf("bob's scope reached alice: %v", got)
	}
}

func TestRecoverRuns(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	req := must(w, runs.Request(sc, w.alice))
	// Nothing writes `running`; a dead process's run is made so here.
	w.must(func(tx db.Tx) error {
		_, err := tx.Exec(`UPDATE event_rebuild_runs SET state = 'running' WHERE run_id = ?1`, req.Run.String())
		return err
	})
	if n := must(w, runs.Recover(owner.Of(w.bob))); n != 0 {
		t.Errorf("bob's scope settled %d", n)
	}
	if n := must(w, runs.Recover(owner.System())); n != 1 {
		t.Fatalf("settled %d", n)
	}
	if r := view(w, runs.Get(sc, w.alice, req.Run)); r.State != event.RunQueued {
		t.Errorf("run %+v", r)
	}
	if n := must(w, runs.Recover(owner.System())); n != 0 {
		t.Errorf("second pass settled %d", n)
	}
}

func TestRebuildStatus(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	if s := view(w, state.Status(sc, w.alice)); s.Initialized || s.AlgorithmVersion != event.AlgorithmVersion || s.Pending {
		t.Errorf("never initialized: %+v", s)
	}
	req := must(w, runs.Request(sc, w.alice))
	s := view(w, state.Status(sc, w.alice))
	if !s.Initialized || !s.Pending || s.QueuedRun != req.Run || s.SourceRevision != 1 || s.PendingRanges != 0 {
		t.Errorf("status %+v", s)
	}
	a := w.media(w.alice, "a.jpg", 1)
	w.publish(w.alice, w.pub(a))
	s = view(w, state.Status(sc, w.alice))
	if s.Pending || s.LastSuccessRun != req.Run || !s.QueuedRun.IsZero() {
		t.Errorf("after publish %+v", s)
	}
}

func TestRetryFailedIsBounded(t *testing.T) {
	w := newWorld(t)
	carol, err := catalogtest.Write(t, w.d, authstore.Users{}.Register(authstore.Registration{Username: "carol", PasswordHash: "h", UserHandle: []byte("handle-carol")}))
	if err != nil {
		t.Fatal(err)
	}
	users := []owner.UserID{w.alice, w.bob, carol.User.ID}
	fail := func(us ...owner.UserID) {
		for _, u := range us {
			must(w, store.MarkFactsChanged(owner.Of(u), u, "x"))
			if !must(w, pipe.TerminalFailure(owner.Of(u), u, 1, 1, "boom")) {
				t.Fatalf("owner %d did not fail", u)
			}
		}
	}
	fail(users...)
	failed := func(u owner.UserID) bool { return view(w, pipe.Get(owner.Of(u), u)).TerminalError != "" }

	if _, err := do(w, pipe.RetryFailed(owner.Everyone(), 0)); err == nil {
		t.Fatal("limit 0 is an error")
	}
	if _, err := do(w, pipe.RetryFailed(owner.Everyone(), -1)); err == nil {
		t.Fatal("a negative limit is an error")
	}
	for _, u := range users {
		if !failed(u) {
			t.Fatalf("owner %d changed by a refused call", u)
		}
	}

	// The scope is applied before the limit: with both lower owners still
	// failed, a limit of 1 scoped to the third must find the third, not
	// take the lowest row and then filter it away.
	if n := must(w, pipe.RetryFailed(owner.Of(users[2]), 1)); n != 1 {
		t.Fatalf("scoped retry requested %d, want 1", n)
	}
	if !failed(users[0]) || !failed(users[1]) || failed(users[2]) {
		t.Errorf("scoped retry: failed = %v %v %v, want true true false", failed(users[0]), failed(users[1]), failed(users[2]))
	}
	// Unscoped, the limit bounds the call and the lowest owner goes first.
	if n := must(w, pipe.RetryFailed(owner.Everyone(), 1)); n != 1 {
		t.Fatalf("requested limit 1, got %d", n)
	}
	if failed(users[0]) || !failed(users[1]) || failed(users[2]) {
		t.Errorf("lowest owner first: failed = %v %v %v, want false true false", failed(users[0]), failed(users[1]), failed(users[2]))
	}
	if n := must(w, pipe.RetryFailed(owner.Everyone(), 2)); n != 1 || failed(users[1]) {
		t.Errorf("last failed owner: n = %d, still failed = %v", n, failed(users[1]))
	}
}
