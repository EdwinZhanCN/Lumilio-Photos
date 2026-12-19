package agent

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
)

func rng(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15)) }

func refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// Invariant (agent-run, agent-thread-status): for every combination of a run
// state, its activation, the thread's state and binding, the status asked for,
// the cause, and the two facts the transaction reads, DecideFinish either
// refuses or gives a plan that every table accepts, whose steps follow
// amendment 055: nothing of the thread changes unless the thread is bound to
// the run, and only a final status clears the checkpoint.
func TestFinishPlansFollowTheTables(t *testing.T) {
	runs := RunTable.States()
	acts := ActivationTable.States()
	threads := ThreadTable.States()
	statuses := []RunState{RunCompleted, RunAwaitingConfirmation, RunFailed, RunCancelled}
	causes := []FinishCause{FinishStream, FinishCancelAck, FinishNoHandle, FinishRestart}
	n := 0
	for _, run := range runs {
		for _, act := range acts {
			for _, th := range threads {
				for _, bound := range []bool{false, true} {
					for _, want := range statuses {
						for _, cause := range causes {
							for _, committed := range []bool{false, true} {
								for _, cp := range []bool{false, true} {
									f := FinishFacts{Run: run, Activation: act, Thread: th, Bound: bound, Requested: want, Cause: cause, Committed: committed, HasCheckpoint: cp}
									if _, recoverable := RecoveryStatus(run); cause == FinishRestart && !recoverable {
										continue // the store settles only the runs RecoveryStatus names
									}
									p, err := DecideFinish(f)
									if err != nil {
										continue
									}
									n++
									checkPlan(t, f, p)
								}
							}
						}
					}
				}
			}
		}
	}
	if n == 0 {
		t.Fatal("no combination was accepted")
	}
}

func checkPlan(t *testing.T, f FinishFacts, p FinishPlan) {
	t.Helper()
	outs, _ := RunTable.Step(f.Run, runEventFor(t, f, p.Run))
	ok := false
	for _, o := range outs {
		ok = ok || (o.Kind == table.To && o.State == p.Run)
	}
	if !ok {
		t.Fatalf("%+v: run %v is not an outcome of its cell", f, p.Run)
	}
	if p.ThreadChanged != f.Bound {
		t.Fatalf("%+v: thread changed %v with bound %v", f, p.ThreadChanged, f.Bound)
	}
	if !f.Bound && (p.DeleteCheckpoint || p.CancelEffects || p.ReleaseRefs || p.DeleteRefs) {
		t.Fatalf("%+v: a finish of a run the thread does not name cleared the thread's records: %+v", f, p)
	}
	if p.DeleteCheckpoint != (f.Bound && p.Run.Terminal()) {
		t.Fatalf("%+v: checkpoint delete %v for %v", f, p.DeleteCheckpoint, p.Run)
	}
	if p.CancelEffects != (f.Bound && p.Run == RunCancelled) || p.DeleteRefs != p.CancelEffects {
		t.Fatalf("%+v: effects and refs of a cancel: %+v", f, p)
	}
	if p.ReleaseRefs != (f.Bound && (p.Run == RunCompleted || p.Run == RunFailed)) {
		t.Fatalf("%+v: release %v for %v", f, p.ReleaseRefs, p.Run)
	}
	if p.Run == RunCompleted && f.Requested == RunCancelled && !f.Committed {
		t.Fatalf("%+v: a cancel became completed without a committed effect", f)
	}
	if f.Requested == RunCancelled && f.Committed && p.Run != RunCompleted {
		t.Fatalf("%+v: a cancel after a committed effect is %v", f, p.Run)
	}
	if f.Requested == RunAwaitingConfirmation && !f.HasCheckpoint && p.Run == RunAwaitingConfirmation {
		t.Fatalf("%+v: awaiting with no checkpoint", f)
	}
	if p.Run.Terminal() != (p.Activation == ActivationTerminal) && p.Activation != f.Activation {
		t.Fatalf("%+v: activation %v for %v", f, p.Activation, p.Run)
	}
	if p.Run.Terminal() && p.Activation != ActivationTerminal {
		t.Fatalf("%+v: a final run is %v", f, p.Activation)
	}
	if f.Bound && (p.Checkpoint == CheckpointPresent) != (p.Run == RunAwaitingConfirmation) {
		t.Fatalf("%+v: checkpoint %v after %v", f, p.Checkpoint, p.Run)
	}
	if !f.Bound && p.Checkpoint != "" {
		t.Fatalf("%+v: a finish of a run the thread does not name stepped its checkpoint", f)
	}
}

func runEventFor(t *testing.T, f FinishFacts, to RunState) RunEvent {
	t.Helper()
	ev, err := finishEvent(f, to)
	if err != nil {
		t.Fatalf("%+v: no column for %v: %v", f, to, err)
	}
	return ev
}

// Cell by cell, the decisions of the cells that carry a rule of their own.
func TestFinishCells(t *testing.T) {
	bound := func(f FinishFacts) FinishFacts { f.Bound, f.Thread = true, ThreadActiveRunning; return f }
	base := FinishFacts{Run: RunRunning, Activation: ActivationActive, Cause: FinishStream, HasCheckpoint: true}
	cases := []struct {
		name  string
		f     FinishFacts
		run   RunState
		err   bool
		steps FinishPlan
	}{
		{"completed", bound(withReq(base, RunCompleted)), RunCompleted, false, FinishPlan{Run: RunCompleted, Activation: ActivationTerminal, Thread: ThreadCompleted, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, ReleaseRefs: true}},
		{"failed", bound(withReq(base, RunFailed)), RunFailed, false, FinishPlan{Run: RunFailed, Activation: ActivationTerminal, Thread: ThreadFailed, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, ReleaseRefs: true}},
		{"awaiting", bound(withReq(base, RunAwaitingConfirmation)), RunAwaitingConfirmation, false, FinishPlan{Run: RunAwaitingConfirmation, Activation: ActivationActive, Thread: ThreadAwaitingConfirmation, ThreadChanged: true, Checkpoint: CheckpointPresent}},
		{"awaiting without a checkpoint", bound(withReq(withCP(base, false), RunAwaitingConfirmation)), RunFailed, false, FinishPlan{Run: RunFailed, Activation: ActivationTerminal, Thread: ThreadFailed, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, ReleaseRefs: true}},
		{"cancel after commit", bound(withCause(withCommitted(withReq(withRun(base, RunCancelRequested), RunCancelled)), FinishCancelAck)), RunCompleted, false, FinishPlan{Run: RunCompleted, Activation: ActivationTerminal, Thread: ThreadCompleted, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, ReleaseRefs: true}},
		{"cancel", bound(withCause(withReq(withRun(base, RunCancelRequested), RunCancelled), FinishCancelAck)), RunCancelled, false, FinishPlan{Run: RunCancelled, Activation: ActivationTerminal, Thread: ThreadCancelled, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, CancelEffects: true, DeleteRefs: true}},
		{"cancel of an awaiting run", bound(withCause(withReq(withThread(withRun(base, RunAwaitingConfirmation), ThreadAwaitingConfirmation), RunCancelled), FinishNoHandle)), RunCancelled, false, FinishPlan{Run: RunCancelled, Activation: ActivationTerminal, Thread: ThreadCancelled, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, CancelEffects: true, DeleteRefs: true}},
		{"prepared run fails", withReq(withAct(base, ActivationPreparedResume), RunFailed), RunFailed, false, FinishPlan{Run: RunFailed, Activation: ActivationTerminal}},
		{"final run", withReq(withRun(base, RunCompleted), RunFailed), "", true, FinishPlan{}},
		{"awaiting finished completed", withReq(withRun(base, RunAwaitingConfirmation), RunCompleted), "", true, FinishPlan{}},
		{"awaiting interrupted again", withReq(withRun(base, RunAwaitingConfirmation), RunAwaitingConfirmation), "", true, FinishPlan{}},
		{"no-handle finish of a running run", bound(withCause(withReq(base, RunCancelled), FinishNoHandle)), "", true, FinishPlan{}},
		{"restart of a running run", withCause(withReq(base, RunCancelled), FinishRestart), RunCancelled, false, FinishPlan{Run: RunCancelled, Activation: ActivationTerminal}},
		{"restart of a bound running run", bound(withCause(withReq(base, RunCancelled), FinishRestart)), RunCancelled, false, FinishPlan{Run: RunCancelled, Activation: ActivationTerminal, Thread: ThreadCancelled, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, CancelEffects: true, DeleteRefs: true}},
		{"restart of a bound running run after commit", bound(withCommitted(withCause(withReq(base, RunCancelled), FinishRestart))), RunCompleted, false, FinishPlan{Run: RunCompleted, Activation: ActivationTerminal, Thread: ThreadCompleted, ThreadChanged: true, Checkpoint: CheckpointAbsent, DeleteCheckpoint: true, ReleaseRefs: true}},
	}
	for _, c := range cases {
		p, err := DecideFinish(c.f)
		if c.err {
			if !refused(err) {
				t.Errorf("%s: %v, want a refusal", c.name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if p != c.steps {
			t.Errorf("%s: plan %+v, want %+v", c.name, p, c.steps)
		}
	}
	if _, err := DecideFinish(FinishFacts{Run: RunRunning, Activation: ActivationActive, Requested: RunCompleted, Cause: FinishRestart}); err == nil {
		t.Error("restart finished a run completed")
	}
	// No orphan is failed (amendment 552).
	for _, s := range []RunState{RunRunning, RunCancelRequested} {
		if p, err := DecideFinish(FinishFacts{Run: s, Activation: ActivationActive, Requested: RunFailed, Cause: FinishRestart}); err == nil {
			t.Errorf("restart failed a %v run: %+v", s, p)
		}
	}
	// A run id that names no row is the (none) cell's refusal (amendment 515).
	for _, cause := range []FinishCause{FinishStream, FinishCancelAck, FinishNoHandle} {
		req := RunFailed
		if cause != FinishStream {
			req = RunCancelled
		}
		if _, err := DecideFinish(FinishFacts{Run: RunNone, Activation: ActivationNone, Thread: ThreadNone, Requested: req, Cause: cause}); !refused(err) || !errors.Is(err, ErrNotFound) {
			t.Errorf("finish of no run by %v: %v", cause, err)
		}
	}
	// A run that ends awaiting without a checkpoint is event C (amendment 517).
	f := bound(withReq(withCP(base, false), RunAwaitingConfirmation))
	if ev, err := finishEvent(f, RunFailed); err != nil || ev != RunOnCFinishFailed {
		t.Errorf("awaiting without a checkpoint is %v %v", ev, err)
	}
}

func withReq(f FinishFacts, s RunState) FinishFacts        { f.Requested = s; return f }
func withRun(f FinishFacts, s RunState) FinishFacts        { f.Run = s; return f }
func withAct(f FinishFacts, s ActivationState) FinishFacts { f.Activation = s; return f }
func withCause(f FinishFacts, c FinishCause) FinishFacts   { f.Cause = c; return f }
func withCP(f FinishFacts, v bool) FinishFacts             { f.HasCheckpoint = v; return f }
func withCommitted(f FinishFacts) FinishFacts              { f.Committed = true; return f }
func withThread(f FinishFacts, s ThreadState) FinishFacts  { f.Thread = s; return f }

func TestRecoveryStatus(t *testing.T) {
	for _, s := range RunTable.States() {
		to, ok := RecoveryStatus(s)
		switch s {
		case RunRunning, RunCancelRequested:
			if !ok || to != RunCancelled {
				t.Errorf("%v: %v %v", s, to, ok)
			}
		case RunNone, RunAwaitingConfirmation, RunCancelled, RunCompleted, RunFailed:
			if ok || to != s {
				t.Errorf("%v: %v %v", s, to, ok)
			}
		}
		if ok {
			// The recovery status is what the restart cell of the run allows.
			if _, err := DecideFinish(FinishFacts{Run: s, Activation: ActivationActive, Requested: to, Cause: FinishRestart, HasCheckpoint: true}); err != nil {
				t.Errorf("%v: recovery %v: %v", s, to, err)
			}
		}
	}
}

func TestEnsureThreadAndModes(t *testing.T) {
	for _, st := range ThreadTable.States() {
		if st == ThreadNone {
			continue
		}
		for _, cur := range ModeTable.States() {
			if cur == ModeNone {
				continue
			}
			for _, want := range append(ModeTable.States(), "", "dance") {
				th, got, err := DecideEnsureThread(st, cur, string(want))
				_, perr := ParseMode(string(want))
				switch {
				case perr != nil:
					if !errors.Is(err, ErrInvalid) || !refused(err) || th != st || got != cur {
						t.Errorf("%v %v %q: %v %v %v", st, cur, want, th, got, err)
					}
				case st == ThreadActiveRunning || st == ThreadAwaitingConfirmation:
					if !errors.Is(err, ErrThreadBusy) || !refused(err) || got != cur || th != st {
						t.Errorf("%v %v %q: %v %v %v", st, cur, want, th, got, err)
					}
				default:
					if err != nil || got != want || th != st {
						t.Errorf("%v %v %q: %v %v %v", st, cur, want, th, got, err)
					}
				}
			}
		}
	}
	// A thread with no row is stepped from (none) in both machines (amendment
	// 515): every valid mode is taken, and the thread is active and idle.
	for _, want := range ModeTable.States() {
		th, m, err := DecideEnsureThread(ThreadNone, ModeNone, string(want))
		if want == ModeNone {
			if !errors.Is(err, ErrInvalid) || !refused(err) {
				t.Errorf("new thread with mode %q: %v", want, err)
			}
			continue
		}
		if err != nil || m != want || th != ThreadActiveIdle {
			t.Errorf("new thread %q: %v %v %v", want, th, m, err)
		}
	}
	if _, _, err := DecideEnsureThread(ThreadNone, ModeNone, ""); !errors.Is(err, ErrInvalid) || !refused(err) {
		t.Errorf("empty mode: %v", err)
	}
}

func TestBindResumeAndCancelDecisions(t *testing.T) {
	for _, st := range ThreadTable.States() {
		to, err := DecideBindRun(st)
		switch st {
		case ThreadNone:
			if !errors.Is(err, ErrNotFound) || !refused(err) || to != st {
				t.Errorf("bind in %v: %v %v", st, to, err)
			}
		case ThreadActiveRunning, ThreadAwaitingConfirmation:
			if !errors.Is(err, ErrActiveRun) || !refused(err) || to != st {
				t.Errorf("bind in %v: %v %v", st, to, err)
			}
		case ThreadActiveIdle, ThreadCompleted, ThreadCancelled, ThreadFailed:
			if err != nil || to != ThreadActiveRunning {
				t.Errorf("bind in %v: %v %v", st, to, err)
			}
		}
	}
	good := ResumeFacts{Old: RunAwaitingConfirmation, OldActivation: ActivationActive, New: RunRunning, NewActivation: ActivationPreparedResume,
		Thread: ThreadAwaitingConfirmation, ThreadOnOld: true}
	plan, err := DecideResume(good)
	if err != nil {
		t.Fatalf("resume: %v", err)
	}
	if plan != (ResumePlan{Old: RunCompleted, OldActivation: ActivationTerminal, NewActivation: ActivationActive}) {
		t.Fatalf("resume plan: %+v", plan)
	}
	// Each refusal is a cell's, by machine, state and event, under the
	// sentinel the old code answered with.
	type cell struct{ machine, state, event string }
	for name, c := range map[string]struct {
		mut  func(*ResumeFacts)
		want error
		cell cell
	}{
		"old not awaiting": {func(f *ResumeFacts) { f.Old = RunRunning }, ErrNotFound,
			cell{"agent-run", "running", "G resume-consume"}},
		// The old run's activation is stepped through finish-terminal: a
		// consumed run's terminal row refuses (sql.ErrNoRows).
		"old consumed": {func(f *ResumeFacts) { f.OldActivation = ActivationTerminal }, ErrNotFound,
			cell{"agent-run-activation", "terminal", "finish-terminal"}},
		"old no row": {func(f *ResumeFacts) { f.OldActivation = ActivationNone }, ErrNotFound,
			cell{"agent-run-activation", "(none)", "finish-terminal"}},
		"new active": {func(f *ResumeFacts) { f.NewActivation = ActivationActive }, ErrResumeLost,
			cell{"agent-run-activation", "active", "activate"}},
		// Amendment 519: a prepared run a cancel left cancel_requested is the
		// prepared_resume x activate cell's own refusal.
		"new cancel requested": {func(f *ResumeFacts) { f.New = RunCancelRequested }, ErrResumeLost,
			cell{"agent-run-activation", "prepared_resume", "activate"}},
		"thread elsewhere": {func(f *ResumeFacts) { f.ThreadOnOld = false }, ErrNotFound,
			cell{"agent-thread-status", "awaiting_confirmation", "R resume-accepted"}},
		"thread not waiting": {func(f *ResumeFacts) { f.Thread = ThreadActiveRunning }, ErrNotFound,
			cell{"agent-thread-status", "active / running", "R resume-accepted"}},
	} {
		f := good
		c.mut(&f)
		got, err := DecideResume(f)
		var r *table.Refusal
		if !errors.Is(err, c.want) || !errors.As(err, &r) || (cell{r.Machine, r.State, r.Event}) != c.cell || got != (ResumePlan{}) {
			t.Errorf("%s: %v %+v, want %v from %+v", name, err, got, c.want, c.cell)
		}
	}
	// The miss answers with the old error text (agent_service.go:277-282).
	if ErrResumeLost.Error() != "agent: prepared agent run changed concurrently" {
		t.Errorf("resume lost: %q", ErrResumeLost)
	}
	for _, s := range RunTable.States() {
		to, err := DecideRequestCancel(s)
		switch s {
		case RunRunning, RunCancelRequested:
			if to != RunCancelRequested || err != nil {
				t.Errorf("cancel in %v: %v %v", s, to, err)
			}
		case RunAwaitingConfirmation:
			// The cancel's write for an awaiting run: the status is kept and
			// the request time written (amendment 516).
			if to != s || err != nil {
				t.Errorf("cancel in %v: %v %v", s, to, err)
			}
		case RunNone:
			if to != s || !refused(err) || !errors.Is(err, ErrNotFound) {
				t.Errorf("cancel in %v: %v %v", s, to, err)
			}
		case RunCancelled, RunCompleted, RunFailed:
			if to != s || !refused(err) || errors.Is(err, ErrNotFound) {
				t.Errorf("cancel in %v: %v %v", s, to, err)
			}
		}
	}
	// The resume's opening read (amendment 517): each refusal is a cell's.
	for _, c := range []struct {
		name   string
		status ThreadState
		bound  bool
		policy int64
		mode   ModeState
		ok     bool
	}{
		{"resumable", ThreadAwaitingConfirmation, true, PolicyVersion, ModeCurate, true},
		{"other policy", ThreadAwaitingConfirmation, true, PolicyVersion + 1, ModeFree, false},
		{"names no run", ThreadAwaitingConfirmation, false, PolicyVersion, ModeFree, false},
		{"idle thread", ThreadActiveIdle, false, PolicyVersion, ModeFree, false},
		{"running thread", ThreadActiveRunning, true, PolicyVersion, ModeFree, false},
		{"final thread", ThreadCompleted, false, PolicyVersion, ModeFree, false},
		{"no thread", ThreadNone, false, 0, ModeNone, false},
	} {
		m, err := DecideResumable(c.status, c.bound, c.policy, c.mode)
		if c.ok {
			if err != nil || m != c.mode {
				t.Errorf("%s: %v %v", c.name, m, err)
			}
			continue
		}
		if !errors.Is(err, ErrNotFound) || !refused(err) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if !refused(DecideCheckpointRead(false)) || DecideCheckpointRead(true) != nil {
		t.Error("checkpoint read")
	}
	// I interrupt-save: absent and present both become present.
	for _, present := range []bool{false, true} {
		if to, err := DecideCheckpointSave(present); err != nil || to != CheckpointPresent {
			t.Errorf("checkpoint save over present=%v: %v %v", present, to, err)
		}
	}
}

// The inserts of a run are stepped from (none) (amendment 515); the ordinary
// insert refuses while the thread has another active live run.
func TestCreateRunFromNone(t *testing.T) {
	if run, act, err := DecideCreateRun(false, false); err != nil || run != RunRunning || act != ActivationActive {
		t.Errorf("ordinary run: %v %v %v", run, act, err)
	}
	if run, act, err := DecideCreateRun(true, false); err != nil || run != RunRunning || act != ActivationPreparedResume {
		t.Errorf("prepared run: %v %v %v", run, act, err)
	}
	if run, act, err := DecideCreateRun(true, true); err != nil || run != RunRunning || act != ActivationPreparedResume {
		t.Errorf("prepared run beside a live one: %v %v %v", run, act, err)
	}
	if run, act, err := DecideCreateRun(false, true); !errors.Is(err, ErrActiveRun) || !refused(err) || run != RunNone || act != ActivationNone {
		t.Errorf("second active run: %v %v %v", run, act, err)
	}
	if !RunNone.Live() && RunNone.Terminal() {
		t.Error("(none) is neither live nor final")
	}
	if RunNone.Live() || RunNone.Terminal() {
		t.Error("(none) is neither live nor final")
	}
}

func TestStatesOfRows(t *testing.T) {
	for _, s := range []ThreadState{ThreadActiveIdle, ThreadActiveRunning, ThreadAwaitingConfirmation, ThreadCompleted, ThreadCancelled, ThreadFailed} {
		bound := s == ThreadActiveRunning || s == ThreadAwaitingConfirmation
		got, err := ThreadOf(ThreadStatus(s), bound)
		if err != nil || got != s {
			t.Errorf("%v: %v %v", s, got, err)
		}
	}
	if _, err := ThreadOf("paused", false); err == nil {
		t.Error("unknown thread status")
	}
	if _, err := RunOf("paused"); err == nil {
		t.Error("unknown run status")
	}
	if _, err := ActivationOf("paused"); err == nil {
		t.Error("unknown activation")
	}
	// The (none) row of a table is a missing row, never a stored value.
	if _, err := RunOf(string(RunNone)); !errors.Is(err, ErrInvalid) {
		t.Errorf("stored run (none): %v", err)
	}
	if _, err := ActivationOf(string(ActivationNone)); !errors.Is(err, ErrInvalid) {
		t.Errorf("stored activation (none): %v", err)
	}
	if _, err := EffectOf(string(EffectNone)); !errors.Is(err, ErrInvalid) {
		t.Errorf("stored effect (none): %v", err)
	}
	if _, err := ThreadOf(string(ThreadNone), false); err == nil {
		t.Error("stored thread (none)")
	}
}

func TestModeToolSets(t *testing.T) {
	if got := ModeToolNames(ModeFree); got != nil {
		t.Errorf("free mode restricts tools: %v", got)
	}
	for _, tool := range []string{"tag_assets", "create_album", "bulk_like_assets", "anything"} {
		if !ModeHasTool(ModeFree, tool) {
			t.Errorf("free mode hides %s", tool)
		}
	}
	if ModeHasTool(ModeReview, "tag_assets") || !ModeHasTool(ModeOrganize, "tag_assets") || ModeHasTool(ModeAnalyze, "create_album") {
		t.Error("quick-action sets")
	}
	if len(ModeToolNames(ModeOrganize)) != 16 || len(ModeToolNames(ModeCurate)) != 18 || len(ModeToolNames(ModeReview)) != 10 || len(ModeToolNames(ModeAnalyze)) != 14 {
		t.Error("tool counts")
	}
	if ModeInstruction(ModeFree) != "" || !strings.HasPrefix(ModeInstruction(ModeReview), "\nYou are in REVIEW MODE.") {
		t.Error("instructions")
	}
	// Every effect tool is in a set that can show the confirmation, and none in review.
	for _, tool := range []string{ToolTagAssets, ToolCreateAlbum, ToolAddToAlbum, ToolSaveMusic} {
		if ModeHasTool(ModeReview, tool) {
			t.Errorf("review mode offers %s", tool)
		}
	}
	for _, w := range []string{WidgetCoverCard, WidgetNumberCard, WidgetSparkCard, WidgetMosaicCard} {
		if !IsKnownWidget(w) {
			t.Errorf("%s", w)
		}
	}
	if IsKnownWidget("") || IsKnownWidget("x") {
		t.Error("unknown widget")
	}
}

// Invariant (INV-63): an effect is bounded by its tool's policy, and every
// confirmed tool has one; the idempotency key moves with every input.
func TestEffectPoliciesBoundTheMembership(t *testing.T) {
	want := map[string]int{ToolBulkLike: 1000, ToolTagAssets: 1000, ToolCreateAlbum: 5000, ToolAddToAlbum: 5000, ToolSaveMusic: 100}
	for tool, most := range want {
		p, ok := PolicyOf(tool)
		if !ok || p.MaxCardinality != most || !p.Confirmation || !p.Reversible || p.PolicyVersion != PolicyVersion || p.Class == "" {
			t.Errorf("%s: %+v", tool, p)
		}
		for _, n := range []int{0, 1, most, most + 1, most * 10} {
			_, err := DecidePrepare(tool, n)
			if (n >= 1 && n <= most) != (err == nil) || (err != nil && !errors.Is(err, ErrCardinality)) {
				t.Errorf("%s with %d: %v", tool, n, err)
			}
		}
	}
	if _, ok := PolicyOf("delete_assets"); ok {
		t.Error("an unknown tool has a policy")
	}
	if _, err := DecidePrepare("delete_assets", 1); !errors.Is(err, ErrEffectPolicy) {
		t.Errorf("unknown tool: %v", err)
	}
	if p, _ := PolicyOf(ToolAddToAlbum); p.Authorization != "owner_snapshot_and_target_recheck" {
		t.Errorf("add_to_album authorization %q", p.Authorization)
	}
}

func TestIdempotencyKeyMovesWithEveryInput(t *testing.T) {
	run, a, b := id.Nth(1), id.Nth(10), id.Nth(11)
	key := func(user int64, thread string, run id.ID, tool string, payload, target string, m ...id.ID) string {
		return IdempotencyKey(user, thread, run, tool, []byte(payload), []byte(target), m)
	}
	base := key(1, "t", run, ToolBulkLike, `{"liked":true}`, `{}`, a, b)
	if base != key(1, "t", run, ToolBulkLike, `{"liked":true}`, `{}`, a, b) || len(base) != 64 {
		t.Fatalf("key is not stable: %q", base)
	}
	for name, other := range map[string]string{
		"user":       key(2, "t", run, ToolBulkLike, `{"liked":true}`, `{}`, a, b),
		"thread":     key(1, "u", run, ToolBulkLike, `{"liked":true}`, `{}`, a, b),
		"run":        key(1, "t", id.Nth(2), ToolBulkLike, `{"liked":true}`, `{}`, a, b),
		"tool":       key(1, "t", run, ToolTagAssets, `{"liked":true}`, `{}`, a, b),
		"payload":    key(1, "t", run, ToolBulkLike, `{"liked":false}`, `{}`, a, b),
		"target":     key(1, "t", run, ToolBulkLike, `{"liked":true}`, `{"a":1}`, a, b),
		"membership": key(1, "t", run, ToolBulkLike, `{"liked":true}`, `{}`, a),
		"order":      key(1, "t", run, ToolBulkLike, `{"liked":true}`, `{}`, b, a),
	} {
		if other == base {
			t.Errorf("the key ignores the %s", name)
		}
	}
}

func TestEffectDecisions(t *testing.T) {
	for _, s := range EffectTable.States() {
		step, err := DecideCommit(s, s == EffectCommitted, ToolBulkLike, PolicyVersion)
		switch s {
		case EffectPending:
			if err != nil || step != CommitApply {
				t.Errorf("commit of %v: %v %v", s, step, err)
			}
		case EffectCommitted:
			if err != nil || step != CommitReplay {
				t.Errorf("commit of %v: %v %v", s, step, err)
			}
		case EffectRejected, EffectCancelled, EffectFailed:
			if !refused(err) {
				t.Errorf("commit of %v: %v", s, err)
			}
		case EffectNone:
			if !refused(err) || !errors.Is(err, ErrNotFound) {
				t.Errorf("commit of %v: %v", s, err)
			}
		}
		to, err := DecideReject(s)
		if s == EffectPending {
			if err != nil || to != EffectRejected {
				t.Errorf("reject %v: %v %v", s, to, err)
			}
		} else if !refused(err) || (s == EffectNone) != errors.Is(err, ErrNotFound) {
			t.Errorf("reject of %v: %v", s, err)
		}
		if got, err := DecideCancelEffects(s); s == EffectPending && (err != nil || got != EffectCancelled) ||
			s == EffectNone && (err != nil || got != EffectNone) ||
			s != EffectPending && s != EffectNone && (!refused(err) || got != s) {
			t.Errorf("cancel of %v: %v %v", s, got, err)
		}
		if s.Final() != (s != EffectPending && s != EffectNone) {
			t.Errorf("final %v", s)
		}
		dup, err := DecidePrepareEffect(s)
		if s == EffectNone && (err != nil || dup != EffectPending) || s != EffectNone && (err != nil || dup != s) {
			t.Errorf("prepare over %v: %v %v", s, dup, err)
		}
	}
	if _, err := DecideCommit(EffectCommitted, false, ToolBulkLike, PolicyVersion); err == nil {
		t.Error("a committed effect with no receipt was applied again")
	}
	if _, err := DecideCommit(EffectPending, false, ToolBulkLike, PolicyVersion+1); !errors.Is(err, ErrEffectPolicy) {
		t.Errorf("other policy version: %v", err)
	}
	if _, err := DecideCommit(EffectPending, false, "nope", PolicyVersion); !errors.Is(err, ErrEffectPolicy) {
		t.Errorf("unknown tool: %v", err)
	}
}

func TestDecodeActionAndReceipts(t *testing.T) {
	e := id.Nth(7)
	pl := id.Nth(8)
	a, err := DecodeAction(ToolBulkLike, []byte(`{"liked":false}`), []byte(`{}`))
	if err != nil || a.Liked {
		t.Fatalf("like: %+v %v", a, err)
	}
	if r := CommittedReceipt(e, a, 4); r.Message != "Unliked 4 assets" || r.Status != "committed" || r.Count != 4 || r.EffectID != e.String() {
		t.Errorf("receipt: %+v", r)
	}
	a, err = DecodeAction(ToolTagAssets, []byte(`{"mode":"remove","tags":["a"]}`), []byte(`{}`))
	if err != nil || !a.Remove || len(a.Tags) != 1 {
		t.Fatalf("tags: %+v %v", a, err)
	}
	a, _ = DecodeAction(ToolTagAssets, []byte(`{"mode":"add","tags":["a"]}`), []byte(`{}`))
	if a.Remove {
		t.Error("add decoded as remove")
	}
	for _, bad := range []string{`{"tags":[]}`, `{"mode":"add"}`, `not json`} {
		if _, err := DecodeAction(ToolTagAssets, []byte(bad), []byte(`{}`)); err == nil {
			t.Errorf("tags %q accepted", bad)
		}
	}
	many := `{"tags":[` + strings.TrimSuffix(strings.Repeat(`"x",`, MaxTagsPerEffect+1), ",") + `]}`
	if _, err := DecodeAction(ToolTagAssets, []byte(many), []byte(`{}`)); !errors.Is(err, ErrCardinality) {
		t.Errorf("33 tags: %v", err)
	}
	a, err = DecodeAction(ToolSaveMusic, []byte(`{"title":"T","skip_existing":true}`), []byte(`{"playlist_id":"`+pl.String()+`","revision":3}`))
	if err != nil || a.Target != pl || a.Revision != 3 || !a.SkipExisting || a.Title != "T" {
		t.Fatalf("music: %+v %v", a, err)
	}
	if a, _ = DecodeAction(ToolSaveMusic, []byte(`{"title":"T"}`), []byte(`{}`)); !a.Target.IsZero() {
		t.Error("a new playlist has a target")
	}
	if _, err := DecodeAction(ToolSaveMusic, []byte(`{}`), []byte(`{"playlist_id":"nope"}`)); err == nil {
		t.Error("bad playlist id accepted")
	}
	a, _ = DecodeAction(ToolAddToAlbum, []byte(`{}`), []byte(`{"album_id":12}`))
	if r := CommittedReceipt(e, a, 2); r.AlbumID != 12 || r.Message != "Added 2 photos to album" {
		t.Errorf("album receipt: %+v", r)
	}
	a, _ = DecodeAction(ToolCreateAlbum, []byte(`{"title":"Trip"}`), []byte(`{}`))
	if r := CommittedReceipt(e, a, 2); r.Message != `Created album "Trip" with 2 photos` {
		t.Errorf("create receipt: %+v", r)
	}
	if _, err := DecodeAction("nope", nil, nil); !errors.Is(err, ErrEffectPolicy) {
		t.Errorf("unknown tool: %v", err)
	}
	if r := RejectedReceipt(e); r.Status != "rejected" || r.EffectID != e.String() {
		t.Errorf("rejected: %+v", r)
	}
	r, err := ReceiptOf(e, ToolBulkLike, "pending", nil)
	if err != nil || r.Status != "pending" || r.ToolName != ToolBulkLike || r.EffectID != e.String() {
		t.Errorf("bare: %+v %v", r, err)
	}
	r, err = ReceiptOf(e, ToolBulkLike, "committed", []byte(`{"status":"committed","count":2,"message":"m"}`))
	if err != nil || r.EffectID != e.String() || r.ToolName != ToolBulkLike || r.Count != 2 {
		t.Errorf("stored: %+v %v", r, err)
	}
	if _, err := ReceiptOf(e, "", "", []byte(`{`)); err == nil {
		t.Error("bad receipt decoded")
	}
	if got := MembershipText([]id.ID{e, pl}); got != `["`+e.String()+`","`+pl.String()+`"]` {
		t.Errorf("membership: %s", got)
	}
}

// Invariant (INV-7): text that comes from user content leaves SanitizeUserText
// with no control, zero-width or doubled-space rune, no edge space, and within
// the cap plus its ellipsis.
func TestSanitizeUserTextProperty(t *testing.T) {
	r := rng(1)
	alphabet := []rune("ab \t\n\u200b\u0000\u202eé世 \u00a0\ufeff.!<>")
	for i := 0; i < 3000; i++ {
		n := r.IntN(60)
		var b strings.Builder
		for j := 0; j < n; j++ {
			b.WriteRune(alphabet[r.IntN(len(alphabet))])
		}
		limit := r.IntN(30)
		out := SanitizeUserText(b.String(), limit)
		full := SanitizeUserText(b.String(), 0)
		if again := SanitizeUserText(full, 0); again != full {
			t.Fatalf("%q is not a fixed point: %q", full, again)
		}
		want := full
		if runes := []rune(full); limit > 0 && len(runes) > limit {
			want = string(runes[:limit]) + "…"
		}
		if out != want {
			t.Fatalf("%q with limit %d = %q, want %q", b.String(), limit, out, want)
		}
		for _, c := range full {
			if c < 0x20 || c == 0x7f || (c >= 0x80 && c < 0xa0) || c == '\u200b' || c == '\u2060' || c == '\ufeff' || c == '\u200c' || c == '\u200d' {
				t.Fatalf("%q -> %q keeps %U", b.String(), out, c)
			}
		}
		if strings.Contains(full, "  ") || strings.HasPrefix(full, " ") || strings.HasSuffix(full, " ") {
			t.Fatalf("%q -> %q has stray spaces", b.String(), full)
		}
		if limit > 0 && utf8.RuneCountInString(out) > limit+1 {
			t.Fatalf("%q -> %q is longer than %d", b.String(), out, limit)
		}
	}
	for in, want := range map[string]string{
		"  a \t b\n": "a b", "a\u200bb": "ab", "": "", "abcdef": "abc…", "é世界x": "é世界…",
	} {
		limit := 0
		if want != in && strings.HasSuffix(want, "…") {
			limit = utf8.RuneCountInString(want) - 1
		}
		if got := SanitizeUserText(in, limit); got != want {
			t.Errorf("%q (%d) = %q, want %q", in, limit, got, want)
		}
	}
}

func TestRefIDsAndHints(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "Beach Day!!": "beach_day", "  --x--  ": "x", "a.b.c": "a_b_c", "ABCDEFGHIJKLMNOPQRSTUVWXYZ": "abcdefghijkl", "été": "t",
		"a___b": "a_b", "12 34": "12_34",
	} {
		if got := SanitizeHint(in); got != want {
			t.Errorf("SanitizeHint(%q) = %q, want %q", in, got, want)
		}
	}
	if RefID(3, "") != "r3" || RefID(12, "Sunset") != "r12_sunset" {
		t.Error("RefID")
	}
	r := rng(2)
	for i := 0; i < 2000; i++ {
		n := r.IntN(40)
		b := make([]rune, n)
		for j := range b {
			b[j] = rune(r.IntN(0x2fff) + 1)
		}
		h := SanitizeHint(string(b))
		if len(h) > 12 || strings.HasPrefix(h, "_") || strings.HasSuffix(h, "_") || strings.Contains(h, "__") {
			t.Fatalf("hint %q", h)
		}
		for _, c := range h {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' {
				t.Fatalf("hint %q has %q", h, c)
			}
		}
	}
}

func TestPlanNormalizeAndRefs(t *testing.T) {
	p, err := Plan{Op: "filter_assets"}.Normalize(7)
	if err != nil || p.SchemaVersion != 1 || p.ToolVersion != PlanToolVersion || p.AuthorizationScope.UserID != 7 || p.CreationPolicyVersion != PolicyVersion || string(p.Payload) != "{}" {
		t.Fatalf("normalize: %+v %v", p, err)
	}
	if again, err := p.Normalize(7); err != nil || again.Op != p.Op {
		t.Fatalf("idempotent: %v", err)
	}
	for name, mut := range map[string]func(*Plan){
		"schema": func(p *Plan) { p.SchemaVersion = 2 },
		"tool":   func(p *Plan) { p.ToolVersion = "agent-tools/v2" },
		"owner":  func(p *Plan) { p.AuthorizationScope.UserID = 8 },
		"policy": func(p *Plan) { p.CreationPolicyVersion = 2 },
	} {
		q := p
		mut(&q)
		if _, err := q.Normalize(7); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	ref := &Ref{AssetIDs: []id.ID{id.Nth(1), id.Nth(2), id.Nth(3)}}
	for _, c := range []struct{ off, lim, n int }{{0, 2, 2}, {2, 5, 1}, {3, 1, 0}, {-1, 2, 0}, {0, 0, 0}, {1, 1, 1}} {
		if got := ref.Slice(c.off, c.lim); len(got) != c.n {
			t.Errorf("Slice(%d, %d) = %d", c.off, c.lim, len(got))
		}
	}
	if ref.Count() != 3 {
		t.Error("Count")
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	later, earlier := now.Add(time.Hour), now.Add(-time.Hour)
	for _, c := range []struct {
		exp    time.Time
		thread ThreadState
		want   bool
	}{
		{later, ThreadCompleted, true}, {earlier, ThreadCompleted, false}, {now, ThreadFailed, false},
		{earlier, ThreadActiveIdle, true}, {earlier, ThreadActiveRunning, true}, {earlier, ThreadAwaitingConfirmation, true}, {earlier, ThreadCancelled, false},
	} {
		if got := RefVisible(c.exp, now, c.thread); got != c.want {
			t.Errorf("visible(%v, %v) = %v", c.exp.Sub(now), c.thread, got)
		}
	}
	for _, c := range []struct {
		found, hot bool
		exp        time.Time
		want       RefState
	}{{false, false, later, RefAbsent}, {true, true, later, RefHot}, {true, false, later, RefCold}, {true, true, earlier, RefExpired}} {
		if got := RefOf(c.found, c.exp, now, ThreadCompleted, c.hot); got != c.want {
			t.Errorf("RefOf(%+v) = %v", c, got)
		}
	}
	for _, s := range RefTable.States() {
		_, err := DecideRefRead(s)
		if (s == RefHot || s == RefCold) != (err == nil) || (err != nil && !errors.Is(err, ErrNotFound)) {
			t.Errorf("read in %v: %v", s, err)
		}
	}
	// P purge-expired deletes only an invisible row; T trim deletes any row;
	// C create is stepped from absent (amendment 518).
	for _, s := range RefTable.States() {
		to, err := DecideRefPurge(s)
		want := s
		if s == RefExpired {
			want = RefAbsent
		}
		if err != nil || to != want {
			t.Errorf("purge of %v: %v %v", s, to, err)
		}
		to, err = DecideRefTrim(s)
		if s == RefAbsent {
			if !refused(err) || to != s {
				t.Errorf("trim of %v: %v %v", s, to, err)
			}
		} else if err != nil || to != RefAbsent {
			t.Errorf("trim of %v: %v %v", s, to, err)
		}
	}
	// A create writes a new row (absent) or, on a same-id collision of a
	// seeded sequence, upserts the visible row its id names (hot or cold ->
	// hot); P has deleted every expired row first, so an expired one is not
	// made hot (amendment 553).
	for _, s := range RefTable.States() {
		to, err := DecideRefCreate(s)
		switch s {
		case RefAbsent, RefHot, RefCold:
			if err != nil || to != RefHot {
				t.Errorf("create over %v: %v %v", s, to, err)
			}
		case RefExpired:
			if err != nil || to != RefExpired {
				t.Errorf("create over %v: %v %v", s, to, err)
			}
		}
	}
	// The finish's steps of each row (agent-ref R and D): a release keeps a
	// visible row as it was and makes an expired one cold, a delete-scope
	// deletes any row, and an absent row is R's refusal.
	for _, s := range RefTable.States() {
		to, err := DecideRefRelease(s)
		switch s {
		case RefAbsent:
			if !refused(err) || to != s {
				t.Errorf("release of %v: %v %v", s, to, err)
			}
		case RefExpired:
			if err != nil || to != RefCold {
				t.Errorf("release of %v: %v %v", s, to, err)
			}
		case RefHot, RefCold:
			if err != nil || to != s {
				t.Errorf("release of %v: %v %v", s, to, err)
			}
		}
		if to, err := DecideRefDeleteScope(s); err != nil || to != RefAbsent {
			t.Errorf("delete-scope of %v: %v %v", s, to, err)
		}
	}
	// E19: a hot ref that expires is expired, so a list does not serve it.
	if outs, _ := RefTable.Step(RefHot, RefOnXExpiry); len(outs) != 1 || outs[0].State != RefExpired {
		t.Errorf("hot x X: %+v", outs)
	}
	if RefExpiry(now) != now.Add(2*time.Hour) {
		t.Error("expiry")
	}
	if e := RefNotFound("r1"); e.Code != CodeRefNotFound || !strings.Contains(e.Error(), "r1") || e.Hint == "" {
		t.Error("RefNotFound")
	}
	if e := LimitExceeded(5, 3); !strings.Contains(e.Message, "5") || !strings.Contains(e.Message, "3") {
		t.Error("LimitExceeded")
	}
	for _, e := range []*ToolError{EmptySet("r"), InvalidArgument("x"), FeatureUnavailable("x"), ResourceExhausted("x"), InternalError("op")} {
		if e.Code == "" || e.Message == "" {
			t.Errorf("%+v", e)
		}
	}
}

func TestPinDecisions(t *testing.T) {
	user := int64(5)
	ok := Plan{SchemaVersion: 1, ToolVersion: PlanToolVersion, Op: "search_text", AuthorizationScope: PlanAuthScope{UserID: user}, CreationPolicyVersion: 1}
	for _, op := range []string{"filter_assets", "search_semantic", "search_text", "search_people"} {
		p := ok
		p.Op = op
		if !IsReplayable(p, user) {
			t.Errorf("%s is not replayable", op)
		}
	}
	for name, mut := range map[string]func(*Plan){
		"op":      func(p *Plan) { p.Op = "combine" },
		"parents": func(p *Plan) { p.Parents = []string{"r1"} },
		"schema":  func(p *Plan) { p.SchemaVersion = 2 },
		"tool":    func(p *Plan) { p.ToolVersion = "x" },
		"owner":   func(p *Plan) { p.AuthorizationScope.UserID = 6 },
		"policy":  func(p *Plan) { p.CreationPolicyVersion = 2 },
	} {
		p := ok
		mut(&p)
		if IsReplayable(p, user) {
			t.Errorf("%s: replayable", name)
		}
	}
	for _, c := range []struct {
		req  string
		plan Plan
		want string
	}{{"live", ok, "live"}, {"live", Plan{}, "frozen"}, {"frozen", ok, "frozen"}, {"", ok, "frozen"}, {"LIVE", ok, "frozen"}} {
		got, err := PinMode(c.req, c.plan, user)
		if err != nil || got != c.want {
			t.Errorf("PinMode(%q) = %q, %v", c.req, got, err)
		}
	}
	if l := (Layout{X: 1, Y: 2}).WithDefaults(); l != (Layout{X: 1, Y: 2, W: 4, H: 4}) {
		t.Errorf("layout %+v", l)
	}
	if l := (Layout{W: 2, H: -1}).WithDefaults(); l.W != 2 || l.H != 4 {
		t.Errorf("layout %+v", l)
	}
	for _, mode := range []string{"frozen", "live"} {
		if s, err := PinOf(true, mode); err != nil || string(s) != mode {
			t.Errorf("PinOf %s: %v %v", mode, s, err)
		}
	}
	if s, _ := PinOf(false, ""); s != PinAbsent {
		t.Error("absent")
	}
	if _, err := PinOf(true, "x"); err == nil {
		t.Error("bad mode")
	}
	planJSON := func(p Plan) []byte {
		b := []byte(`{"schema_version":1,"tool_version":"agent-tools/v1","op":"` + p.Op + `","authorization_scope":{"user_id":5},"creation_policy_version":1}`)
		return b
	}
	h, err := DecideHydration(PinLive, planJSON(ok), user)
	if err != nil || !h.Replay {
		t.Errorf("live replayable: %+v %v", h, err)
	}
	h, _ = DecideHydration(PinLive, []byte(`{"schema_version":2}`), user)
	if h.Replay || h.Fallback != FallbackUnsupportedPlanVersion {
		t.Errorf("live old plan: %+v", h)
	}
	h, _ = DecideHydration(PinLive, []byte(`nope`), user)
	if h.Replay || h.Fallback != FallbackInvalidPlan {
		t.Errorf("live bad plan: %+v", h)
	}
	if h, err = DecideHydration(PinFrozen, planJSON(ok), user); err != nil || h.Replay {
		t.Errorf("frozen: %+v %v", h, err)
	}
	if _, err = DecideHydration(PinAbsent, nil, user); !errors.Is(err, ErrNotFound) {
		t.Errorf("absent: %v", err)
	}
	if HydrationSource(PinLive, true) != SourceLiveReplay || HydrationSource(PinLive, false) != SourceFrozenFallback || HydrationSource(PinFrozen, false) != SourceFrozenSnapshot {
		t.Error("sources")
	}
	if CheckSnapshot(make([]id.ID, MaxSnapshotSize)) != nil || CheckSnapshot(make([]id.ID, MaxSnapshotSize+1)) == nil {
		t.Error("snapshot bound")
	}
}

// Invariant (pins.replayFilter): the percentile cut is a value of the scores'
// range, the kept set is a subsequence of the input in order, all at or above
// the cut, and a higher percentile never keeps more.
func TestQualityKeptProperty(t *testing.T) {
	r := rng(3)
	for i := 0; i < 500; i++ {
		n := 1 + r.IntN(30)
		ids := make([]id.ID, n)
		score := map[id.ID]float64{}
		for j := range ids {
			ids[j] = id.Nth(uint64(j + 1))
			if r.IntN(4) > 0 {
				score[ids[j]] = float64(r.IntN(100)) / 10
			}
		}
		prev := n + 1
		for _, p := range []float64{1, 25, 50, 75, 99} {
			kept, err := QualityKept(ids, score, p)
			if err != nil {
				t.Fatal(err)
			}
			if len(kept) > prev {
				t.Fatalf("p%v keeps %d after %d", p, len(kept), prev)
			}
			prev = len(kept)
			pos := -1
			for _, k := range kept {
				at := -1
				for j, a := range ids {
					if a == k {
						at = j
					}
				}
				if at <= pos {
					t.Fatalf("kept is not in input order")
				}
				pos = at
				if _, ok := score[k]; !ok {
					t.Fatalf("an unscored id was kept")
				}
			}
			if len(score) > 0 && len(kept) == 0 && p == 1 {
				t.Fatalf("p1 kept nothing of %d scored", len(score))
			}
		}
	}
	for _, bad := range []float64{0, 0.5, 100, 150, -3} {
		if _, err := QualityKept(nil, map[id.ID]float64{id.Nth(1): 1}, bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("percentile %v: %v", bad, err)
		}
	}
	if kept, err := QualityKept([]id.ID{id.Nth(1)}, nil, 50); err != nil || kept != nil {
		t.Errorf("no scores: %v %v", kept, err)
	}
	sorted := []float64{1, 2, 3, 4}
	for f, want := range map[float64]float64{0: 1, 1: 4, 0.5: 2.5, 1.0 / 3: 2, -1: 1, 2: 4} {
		if got := InterpolatedPercentile(sorted, f); got < want-1e-9 || got > want+1e-9 {
			t.Errorf("percentile %v = %v, want %v", f, got, want)
		}
	}
	if InterpolatedPercentile([]float64{7}, 0.9) != 7 {
		t.Error("single value")
	}
}

// Invariant (INV-64): what the agent reads of stored OCR is bounded and
// sanitized whatever the stored text is: at most 2 Assets, no line over 500
// runes, 6000 runes in all, none of a row's other fields, and a document that
// ran out of room says so.
func TestOCRProjectionProperty(t *testing.T) {
	if e := CheckOCRRef("r3", 0); e.Code != CodeEmptySet || e.Message != `ref "r3" is an empty set` || CheckOCRRef("r3", 3).Code != CodeInvalidArgument || CheckOCRRef("r3", 1) != nil || CheckOCRRef("r3", 2) != nil {
		t.Error("the ref bound is empty, then up to two Assets")
	}
	r := rng(4)
	alphabet := []rune("abc \n\t\u200b\u0007é世")
	text := func(n int) string {
		b := make([]rune, n)
		for i := range b {
			b[i] = alphabet[r.IntN(len(alphabet))]
		}
		return string(b)
	}
	for i := 0; i < 400; i++ {
		ids := []id.ID{id.Nth(1), id.Nth(2)}
		var rows []OCRRow
		for _, a := range ids {
			typ := []string{"PHOTO", "photo", "VIDEO"}[r.IntN(3)]
			has := r.IntN(5) > 0
			regions := 1 + r.IntN(12)
			for k := 0; k < regions; k++ {
				rows = append(rows, OCRRow{Asset: a, Filename: text(r.IntN(200)), Type: typ, RegionCount: int64(regions), HasResult: has, Text: text(r.IntN(1500))})
			}
		}
		docs := OCRProjection(ids, rows)
		if len(docs) != len(ids) {
			t.Fatalf("documents %d", len(docs))
		}
		total := 0
		for pos, d := range docs {
			if d.Position != pos+1 || d.Lines == nil {
				t.Fatalf("document %+v", d)
			}
			if utf8.RuneCountInString(d.Filename) > MaxPeekFieldLen+1 {
				t.Fatalf("filename of %d runes", utf8.RuneCountInString(d.Filename))
			}
			if d.Status != OCRAvailable && len(d.Lines) > 0 {
				t.Fatalf("lines of a document that is %s", d.Status)
			}
			for _, l := range d.Lines {
				n := utf8.RuneCountInString(l)
				if n > MaxOCRLineRunes || n == 0 || l != SanitizeUserText(l, 0) {
					t.Fatalf("line of %d runes: %q", n, l)
				}
				total += n
			}
		}
		if total > MaxOCRTotalRunes {
			t.Fatalf("%d runes in all", total)
		}
	}
	// Cells: status by type and result, order, a missing Asset, the line cut,
	// and the truncation that ends a document.
	a, b, c := id.Nth(1), id.Nth(2), id.Nth(3)
	long := strings.Repeat("x", 800)
	docs := OCRProjection([]id.ID{b, a, c}, []OCRRow{
		{Asset: a, Filename: " a\n.jpg ", Type: "photo", RegionCount: 2, HasResult: true, Text: "  hello \t world "},
		{Asset: a, Type: "photo", HasResult: true, Text: "   "},
		{Asset: a, Type: "photo", HasResult: true, Text: long},
		{Asset: b, Filename: "b.mp4", Type: "VIDEO", HasResult: true, Text: "ignored"},
	})
	if docs[0].Status != OCRUnsupportedType || len(docs[0].Lines) != 0 || docs[0].Filename != "b.mp4" {
		t.Errorf("video: %+v", docs[0])
	}
	if docs[1].Status != OCRAvailable || docs[1].Filename != "a .jpg" || docs[1].RegionCount != 2 || len(docs[1].Lines) != 2 ||
		docs[1].Lines[0] != "hello world" || utf8.RuneCountInString(docs[1].Lines[1]) != MaxOCRLineRunes || !strings.HasSuffix(docs[1].Lines[1], "…") || docs[1].Truncated {
		t.Errorf("photo: %+v", docs[1])
	}
	if docs[2].Status != OCRNotAvailable || docs[2].Position != 3 || len(docs[2].Lines) != 0 {
		t.Errorf("missing: %+v", docs[2])
	}
	var many []OCRRow
	for i := 0; i < 20; i++ {
		many = append(many, OCRRow{Asset: a, Type: "PHOTO", HasResult: true, Text: strings.Repeat("y", 400)})
	}
	d := OCRProjection([]id.ID{a}, many)[0]
	if len(d.Lines) != 15 || !d.Truncated {
		t.Errorf("budget: %d lines, truncated %v", len(d.Lines), d.Truncated)
	}
	if got := OCRProjection([]id.ID{a}, []OCRRow{{Asset: a, Type: "PHOTO", HasResult: false}})[0]; got.Status != OCRNotAvailable {
		t.Errorf("no result: %+v", got)
	}
}
