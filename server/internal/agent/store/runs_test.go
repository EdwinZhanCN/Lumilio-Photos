package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

func TestBeginBindsOneRunAndRefusesASecond(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	if run.Status != agent.RunRunning || run.Activation != agent.ActivationActive {
		t.Fatalf("run: %+v", run)
	}
	th := w.thread(w.alice, "t1")
	if th.Status != agent.ThreadActiveRunning || th.ActiveRun != run.ID {
		t.Fatalf("thread: %+v", th)
	}
	if _, err := do(w, runs.Begin(sc, "t1")); !errors.Is(err, agent.ErrActiveRun) {
		t.Fatalf("second begin: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_runs`); n != 1 {
		t.Fatalf("a refused begin left %d runs", n)
	}
	if _, err := do(w, runs.Begin(sc, "nope")); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("begin on no thread: %v", err)
	}
	if _, err := look(w, runs.Get(owner.Of(w.bob), "t1", run.ID)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob read alice's run: %v", err)
	}
}

func finish(w *world, user owner.UserID, thread string, run id.ID, status agent.RunState, cause agent.FinishCause) store_Finished {
	w.t.Helper()
	return must(w, runs.Finish(owner.Of(user), thread, run, status, cause))
}

func TestFinishCompletedClearsTheThreadAndReleasesRefs(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "Sunset!", "two", ps, false))
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("blob")))
	w.tick(time.Hour)
	done := finish(w, w.alice, "t1", run.ID, agent.RunCompleted, agent.FinishStream)
	if !done.Settled || done.Status != agent.RunCompleted {
		t.Fatalf("finish: %+v", done)
	}
	th := w.thread(w.alice, "t1")
	if th.Status != agent.ThreadCompleted || !th.ActiveRun.IsZero() {
		t.Fatalf("thread: %+v", th)
	}
	if r := w.run(w.alice, "t1", run.ID); r.Status != agent.RunCompleted || r.Activation != agent.ActivationTerminal || r.FinishedAt.IsZero() {
		t.Fatalf("run: %+v", r)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_checkpoints`); n != 0 {
		t.Fatalf("checkpoint kept: %d", n)
	}
	// The ref is released: its expiry is RefTTL after the finish.
	got := view(w, refs.List(sc, "t1", w.now))
	if len(got) != 1 || got[0].ID != "r1_sunset" {
		t.Fatalf("refs: %+v", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_refs WHERE expires_at = ?1`, db_Time(agent.RefExpiry(w.now))); n != 1 {
		t.Fatalf("released ref has the wrong expiry")
	}
	// A second finish of a final run is refused and writes nothing.
	again := finish(w, w.alice, "t1", run.ID, agent.RunFailed, agent.FinishStream)
	if again.Settled || again.Status != agent.RunCompleted {
		t.Fatalf("second finish: %+v", again)
	}
	// The thread may take a new run: a completed thread is reusable.
	if r2 := must(w, runs.Begin(sc, "t1")); r2.ID == run.ID {
		t.Fatal("same run id")
	}
}

func TestFinishInterruptedKeepsEverythingAndNeedsACheckpoint(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	// Without a checkpoint an interrupted run is finished failed.
	run := w.chat(w.alice, "t1")
	done := finish(w, w.alice, "t1", run.ID, agent.RunAwaitingConfirmation, agent.FinishStream)
	if done.Status != agent.RunFailed || w.thread(w.alice, "t1").Status != agent.ThreadFailed {
		t.Fatalf("no checkpoint: %+v", done)
	}
	// With one the run and the thread wait, bound to each other.
	run = must(w, runs.Begin(sc, "t1"))
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("blob")))
	ps := w.photos(w.alice, 1)
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "one", ps, false))
	done = finish(w, w.alice, "t1", run.ID, agent.RunAwaitingConfirmation, agent.FinishStream)
	if done.Status != agent.RunAwaitingConfirmation {
		t.Fatalf("finish: %+v", done)
	}
	th := w.thread(w.alice, "t1")
	if th.Status != agent.ThreadAwaitingConfirmation || th.ActiveRun != run.ID {
		t.Fatalf("thread: %+v", th)
	}
	if w.count(`SELECT COUNT(*) FROM agent_checkpoints`) != 1 || w.count(`SELECT COUNT(*) FROM agent_refs`) != 1 {
		t.Fatal("an interrupt cleared the checkpoint or the refs")
	}
	if _, err := do(w, threads.Ensure(sc, "t1", "review", nil, nil)); !errors.Is(err, agent.ErrThreadBusy) {
		t.Fatalf("ensure while awaiting: %v", err)
	}
	if _, err := do(w, runs.Begin(sc, "t1")); !errors.Is(err, agent.ErrActiveRun) {
		t.Fatalf("begin while awaiting: %v", err)
	}
	// A finish of the awaiting run as anything but a cancel is refused.
	if again := finish(w, w.alice, "t1", run.ID, agent.RunCompleted, agent.FinishStream); again.Settled {
		t.Fatalf("an awaiting run finished completed by the stream: %+v", again)
	}
}

func TestCancelOfAnAwaitingRunClearsWhatTheThreadHeld(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("blob")))
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "two", ps, false))
	eff := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, ps, raw(map[string]any{"liked": true}), raw(map[string]any{})))
	finish(w, w.alice, "t1", run.ID, agent.RunAwaitingConfirmation, agent.FinishStream)

	req := must(w, runs.RequestCancel(sc, "t1", run.ID))
	if !req.Matched || req.Status != agent.RunAwaitingConfirmation {
		t.Fatalf("request: %+v", req)
	}
	if r := w.run(w.alice, "t1", run.ID); r.CancelRequested.IsZero() {
		t.Fatal("the request time was not recorded")
	}
	done := finish(w, w.alice, "t1", run.ID, agent.RunCancelled, agent.FinishNoHandle)
	if !done.Settled || done.Status != agent.RunCancelled {
		t.Fatalf("finish: %+v", done)
	}
	if th := w.thread(w.alice, "t1"); th.Status != agent.ThreadCancelled || !th.ActiveRun.IsZero() {
		t.Fatalf("thread: %+v", th)
	}
	if w.count(`SELECT COUNT(*) FROM agent_checkpoints`) != 0 || w.count(`SELECT COUNT(*) FROM agent_refs`) != 0 {
		t.Fatal("a cancel kept the checkpoint or the refs")
	}
	if e := view(w, effects.Get(sc, "t1", eff)); e.Status != agent.EffectCancelled {
		t.Fatalf("effect: %v", e.Status)
	}
}

func TestCancelAfterACommittedEffectFinishesCompleted(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	eff := must(w, effects.Prepare(sc, "t1", run.ID, agent.ToolBulkLike, ps, raw(map[string]any{"liked": true}), raw(map[string]any{})))
	must(w, effects.Commit(sc, "t1", run.ID, eff))
	must(w, runs.RequestCancel(sc, "t1", run.ID))
	done := finish(w, w.alice, "t1", run.ID, agent.RunCancelled, agent.FinishCancelAck)
	if done.Status != agent.RunCompleted || done.Plan.CancelEffects {
		t.Fatalf("finish: %+v", done)
	}
	if th := w.thread(w.alice, "t1"); th.Status != agent.ThreadCompleted {
		t.Fatalf("thread: %v", th.Status)
	}
	if e := view(w, effects.Get(sc, "t1", eff)); e.Status != agent.EffectCommitted {
		t.Fatalf("the committed effect became %v", e.Status)
	}
}

func TestRequestCancelOfARunningAndAFinalRun(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	req := must(w, runs.RequestCancel(sc, "t1", run.ID))
	if !req.Matched || req.Status != agent.RunCancelRequested {
		t.Fatalf("request: %+v", req)
	}
	again := must(w, runs.RequestCancel(sc, "t1", run.ID))
	if again.Status != agent.RunCancelRequested || !again.Matched {
		t.Fatalf("repeat: %+v", again)
	}
	finish(w, w.alice, "t1", run.ID, agent.RunCancelled, agent.FinishCancelAck)
	fin := must(w, runs.RequestCancel(sc, "t1", run.ID))
	if fin.Matched || fin.Status != agent.RunCancelled {
		t.Fatalf("final run: %+v", fin)
	}
	// No such run of the scope's thread: the (none) row refuses with not found.
	for _, c := range []struct {
		user   owner.UserID
		thread string
		run    id.ID
	}{{w.alice, "t1", id.Nth(77)}, {w.alice, "t2", run.ID}, {w.bob, "t1", run.ID}} {
		if _, err := do(w, runs.RequestCancel(owner.Of(c.user), c.thread, c.run)); !errors.Is(err, agent.ErrNotFound) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestResumeConsumesTheAwaitingRunAndActivatesTheNext(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	old := w.chat(w.alice, "t1")
	if _, err := do(w, runs.PrepareResume(sc, "t1")); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("prepare before awaiting: %v", err)
	}
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("blob")))
	finish(w, w.alice, "t1", old.ID, agent.RunAwaitingConfirmation, agent.FinishStream)

	p := must(w, runs.PrepareResume(sc, "t1"))
	if p.Run.Status != agent.RunRunning || p.Run.Activation != agent.ActivationPreparedResume || p.Thread.ActiveRun != old.ID {
		t.Fatalf("prepared: %+v", p)
	}
	// A prepared run is outside the one-live-run index and changes no thread.
	if th := w.thread(w.alice, "t1"); th.Status != agent.ThreadAwaitingConfirmation || th.ActiveRun != old.ID {
		t.Fatalf("prepare touched the thread: %+v", th)
	}
	must(w, runs.Activate(sc, "t1", old.ID, p.Run.ID))
	th := w.thread(w.alice, "t1")
	if th.Status != agent.ThreadActiveRunning || th.ActiveRun != p.Run.ID {
		t.Fatalf("thread: %+v", th)
	}
	if r := w.run(w.alice, "t1", old.ID); r.Status != agent.RunCompleted || r.Activation != agent.ActivationTerminal {
		t.Fatalf("old run: %+v", r)
	}
	if r := w.run(w.alice, "t1", p.Run.ID); r.Activation != agent.ActivationActive || r.Status != agent.RunRunning {
		t.Fatalf("new run: %+v", r)
	}
	// A second activate finds the old run consumed: nothing changes.
	if _, err := do(w, runs.Activate(sc, "t1", old.ID, p.Run.ID)); err == nil {
		t.Fatal("a second activate was accepted")
	}
}

func TestFinishOfAPreparedRunLeavesTheThreadAndItsRecords(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	old := w.chat(w.alice, "t1")
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("blob")))
	ps := w.photos(w.alice, 1)
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "one", ps, false))
	finish(w, w.alice, "t1", old.ID, agent.RunAwaitingConfirmation, agent.FinishStream)
	p := must(w, runs.PrepareResume(sc, "t1"))
	// Resume setup failed: only the prepared record is finished (amendment 055).
	done := finish(w, w.alice, "t1", p.Run.ID, agent.RunFailed, agent.FinishStream)
	if !done.Settled || done.Plan.ThreadChanged {
		t.Fatalf("finish: %+v", done)
	}
	if r := w.run(w.alice, "t1", p.Run.ID); r.Status != agent.RunFailed || r.Activation != agent.ActivationTerminal {
		t.Fatalf("prepared run: %+v", r)
	}
	if th := w.thread(w.alice, "t1"); th.Status != agent.ThreadAwaitingConfirmation || th.ActiveRun != old.ID {
		t.Fatalf("thread: %+v", th)
	}
	if w.count(`SELECT COUNT(*) FROM agent_checkpoints`) != 1 || w.count(`SELECT COUNT(*) FROM agent_refs`) != 1 {
		t.Fatal("the checkpoint or the refs of the still-retryable run were cleared")
	}
}

func TestRecoverySettlesWhatADeadProcessLeft(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	system := owner.System()
	// alice t1: running, with a ref; alice t2: cancel requested after a
	// committed effect; bob t1: cancel requested; alice t3: awaiting
	// (durable); alice t4: running after a committed effect.
	r1 := w.chat(w.alice, "t1")
	r2 := w.chat(w.alice, "t2")
	ps := w.photos(w.alice, 2)
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "one", ps, false))
	r5 := w.chat(w.alice, "t4")
	eff5 := must(w, effects.Prepare(sc, "t4", r5.ID, agent.ToolBulkLike, ps, raw(map[string]any{"liked": true}), raw(map[string]any{})))
	must(w, effects.Commit(sc, "t4", r5.ID, eff5))
	eff := must(w, effects.Prepare(sc, "t2", r2.ID, agent.ToolBulkLike, ps, raw(map[string]any{"liked": true}), raw(map[string]any{})))
	must(w, effects.Commit(sc, "t2", r2.ID, eff))
	must(w, runs.RequestCancel(sc, "t2", r2.ID))
	r3 := w.chat(w.bob, "t1")
	must(w, runs.RequestCancel(owner.Of(w.bob), "t1", r3.ID))
	r4 := w.chat(w.alice, "t3")
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t3"), []byte("blob")))
	finish(w, w.alice, "t3", r4.ID, agent.RunAwaitingConfirmation, agent.FinishStream)

	if _, err := look(w, runs.Left(sc)); !errors.Is(err, store_ErrScope) {
		t.Fatalf("a user scope listed every run: %v", err)
	}
	left := view(w, runs.Left(system))
	if len(left) != 4 {
		t.Fatalf("left: %+v", left)
	}
	for _, u := range left {
		must(w, runs.Recover(system, u))
	}
	// No orphan is failed: a running run is cancelled, or completed after a
	// committed effect (amendment 552).
	want := map[id.ID]agent.RunState{r1.ID: agent.RunCancelled, r2.ID: agent.RunCompleted, r3.ID: agent.RunCancelled, r5.ID: agent.RunCompleted}
	for rid, st := range want {
		var user owner.UserID
		var thread string
		for _, u := range left {
			if u.Run == rid {
				user, thread = u.User, u.Thread
			}
		}
		if got := w.run(user, thread, rid).Status; got != st {
			t.Errorf("run %v is %v, want %v", rid, got, st)
		}
	}
	if th := w.thread(w.alice, "t1"); th.Status != agent.ThreadCancelled || !th.ActiveRun.IsZero() {
		t.Errorf("t1: %+v", th)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_refs WHERE thread_id = 't1'`); n != 0 {
		t.Errorf("the cancelled orphan kept %d refs", n)
	}
	if th := w.thread(w.alice, "t4"); th.Status != agent.ThreadCompleted || !th.ActiveRun.IsZero() {
		t.Errorf("t4: %+v", th)
	}
	if th := w.thread(w.alice, "t2"); th.Status != agent.ThreadCompleted {
		t.Errorf("t2: %+v", th)
	}
	if th := w.thread(w.alice, "t3"); th.Status != agent.ThreadAwaitingConfirmation || th.ActiveRun != r4.ID {
		t.Errorf("t3: %+v", th)
	}
	if rest := view(w, runs.Left(system)); len(rest) != 0 {
		t.Fatalf("still left: %+v", rest)
	}
	// A second recovery of a settled run does nothing.
	if again := must(w, runs.Recover(system, left[0])); again.Settled {
		t.Fatalf("settled twice: %+v", again)
	}
}

// A cancelled finish steps each of the thread's effects through L: only a
// pending one is written, cancelled at the finish's time; a final one is the
// cell's refusal and keeps its status and its updated_at. Another thread's
// pending effect is not the scope's.
func TestCancelledFinishStepsEachEffect(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	other := w.chat(w.alice, "t2")
	ps := w.photos(w.alice, 4)
	prep := func(thread string, r id.ID, p id.ID) id.ID {
		return must(w, effects.Prepare(sc, thread, r, agent.ToolBulkLike, []id.ID{p}, raw(map[string]any{"liked": true}), raw(map[string]any{})))
	}
	pending, rejected, committed, elsewhere := prep("t1", run.ID, ps[0]), prep("t1", run.ID, ps[1]), prep("t1", run.ID, ps[2]), prep("t2", other.ID, ps[3])
	must(w, effects.Reject(sc, "t1", rejected))
	// A committed effect of an earlier run of the thread, which this run's
	// cancel does not see as its own commit.
	w.exec(`UPDATE agent_pending_effects SET status = 'committed', committed_at = updated_at WHERE effect_id = ?1`, committed.String())
	before := map[id.ID]store_Effect{}
	for _, e := range []id.ID{rejected, committed} {
		before[e] = view(w, effects.Get(sc, "t1", e))
	}
	w.tick(time.Minute)
	must(w, runs.RequestCancel(sc, "t1", run.ID))
	done := finish(w, w.alice, "t1", run.ID, agent.RunCancelled, agent.FinishCancelAck)
	if done.Status != agent.RunCancelled || !done.Plan.CancelEffects {
		t.Fatalf("finish: %+v", done)
	}
	if e := view(w, effects.Get(sc, "t1", pending)); e.Status != agent.EffectCancelled || !e.UpdatedAt.Equal(db_Time(w.now).Time) {
		t.Fatalf("pending: %v at %v", e.Status, e.UpdatedAt)
	}
	for id, b := range before {
		if e := view(w, effects.Get(sc, "t1", id)); e.Status != b.Status || !e.UpdatedAt.Equal(b.UpdatedAt) {
			t.Fatalf("a %v effect was written: %v at %v", b.Status, e.Status, e.UpdatedAt)
		}
	}
	if e := view(w, effects.Get(sc, "t2", elsewhere)); e.Status != agent.EffectPending {
		t.Fatalf("another thread's effect: %v", e.Status)
	}
}

// A finish steps each of the thread's refs: a completed or failed one releases
// every row for RefTTL (R), a cancelled one deletes every row (D); another
// thread's rows are not touched.
func TestFinishStepsEachRef(t *testing.T) {
	for _, c := range []struct {
		status agent.RunState
		kept   int64
	}{{agent.RunCompleted, 3}, {agent.RunFailed, 3}, {agent.RunCancelled, 0}} {
		t.Run(string(c.status), func(t *testing.T) {
			w := newWorld(t)
			sc := owner.Of(w.alice)
			run := w.chat(w.alice, "t1")
			w.chat(w.alice, "t2")
			ps := w.photos(w.alice, 4)
			for i := range 3 {
				must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "one", ps[i:i+1], false))
				w.tick(time.Minute)
			}
			must(w, refs.Create(sc, "t2", 0, agent.Plan{Op: "filter_assets"}, "", "one", ps[3:], false))
			w.tick(time.Hour)
			cause := agent.FinishStream
			if c.status == agent.RunCancelled {
				must(w, runs.RequestCancel(sc, "t1", run.ID))
				cause = agent.FinishCancelAck
			}
			done := finish(w, w.alice, "t1", run.ID, c.status, cause)
			if !done.Settled || done.Status != c.status {
				t.Fatalf("finish: %+v", done)
			}
			if n := w.count(`SELECT COUNT(*) FROM agent_refs WHERE thread_id = 't1'`); n != c.kept {
				t.Fatalf("kept %d rows", n)
			}
			if n := w.count(`SELECT COUNT(*) FROM agent_refs WHERE thread_id = 't1' AND expires_at = ?1 AND last_accessed_at = ?2`,
				db_Time(agent.RefExpiry(w.now)), db_Time(w.now)); n != c.kept {
				t.Fatalf("%d of %d rows released", n, c.kept)
			}
			if n := w.count(`SELECT COUNT(*) FROM agent_refs WHERE thread_id = 't2' AND last_accessed_at < ?1`, db_Time(w.now)); n != 1 {
				t.Fatalf("another thread's ref was touched")
			}
		})
	}
}

// The resume's old run is stepped through agent-run-activation finish-terminal:
// an awaiting run whose activation is already terminal is that cell's
// refusal (the consume's fence, sql.ErrNoRows) and nothing is written.
func TestActivateStepsTheOldRunsActivation(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	old := w.chat(w.alice, "t1")
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("blob")))
	finish(w, w.alice, "t1", old.ID, agent.RunAwaitingConfirmation, agent.FinishStream)
	p := must(w, runs.PrepareResume(sc, "t1"))
	w.exec(`UPDATE agent_runs SET activation_state = 'terminal' WHERE run_id = ?1`, old.ID.String())
	_, err := do(w, runs.Activate(sc, "t1", old.ID, p.Run.ID))
	var r *table.Refusal
	if !errors.Is(err, agent.ErrNotFound) || !errors.As(err, &r) || r.Machine != "agent-run-activation" || r.Event != "finish-terminal" {
		t.Fatalf("activate over a terminal old run: %v", err)
	}
	if got := w.run(w.alice, "t1", old.ID); got.Status != agent.RunAwaitingConfirmation {
		t.Fatalf("old run: %+v", got)
	}
	if got := w.run(w.alice, "t1", p.Run.ID); got.Activation != agent.ActivationPreparedResume {
		t.Fatalf("prepared run: %+v", got)
	}
}

// Amendment 519: a cancel's write (agent-run D) that left the prepared run
// cancel_requested before its finish makes the activation miss its fence; the
// miss is the prepared_resume x activate cell's refusal, "prepared agent run
// changed concurrently", and the transaction writes nothing.
func TestActivateOfACancelRequestedPreparedRunIsTheCellsRefusal(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	old := w.chat(w.alice, "t1")
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("blob")))
	finish(w, w.alice, "t1", old.ID, agent.RunAwaitingConfirmation, agent.FinishStream)
	p := must(w, runs.PrepareResume(sc, "t1"))
	if req := must(w, runs.RequestCancel(sc, "t1", p.Run.ID)); !req.Matched || req.Status != agent.RunCancelRequested {
		t.Fatalf("request: %+v", req)
	}
	_, err := do(w, runs.Activate(sc, "t1", old.ID, p.Run.ID))
	var r *table.Refusal
	if !errors.Is(err, agent.ErrResumeLost) || errors.Is(err, agent.ErrNotFound) || !errors.As(err, &r) ||
		r.Machine != "agent-run-activation" || r.State != "prepared_resume" || r.Event != "activate" {
		t.Fatalf("activate of a cancel_requested prepared run: %v", err)
	}
	if got := w.run(w.alice, "t1", old.ID); got.Status != agent.RunAwaitingConfirmation || got.Activation != agent.ActivationActive {
		t.Fatalf("the awaiting run was consumed: %+v", got)
	}
	if got := w.run(w.alice, "t1", p.Run.ID); got.Status != agent.RunCancelRequested || got.Activation != agent.ActivationPreparedResume {
		t.Fatalf("prepared run: %+v", got)
	}
	if th := w.thread(w.alice, "t1"); th.Status != agent.ThreadAwaitingConfirmation || th.ActiveRun != old.ID {
		t.Fatalf("thread: %+v", th)
	}
}
