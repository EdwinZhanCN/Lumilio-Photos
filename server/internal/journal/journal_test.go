package journal_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/journal"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
)

var (
	errBoom     = errors.New("boom")
	errAdvance  = errors.New("advance write failed")
	errComplete = errors.New("complete write failed")
	errFailW    = errors.New("fail write failed")
	errSave     = errors.New("save write failed")
	errPlan     = errors.New("plan failed")
	errUFW      = errors.New("undo-failed write failed")
)

// A crash point kills the fake process: from then on every write, Do and Undo
// is refused without touching the world, so only what was written before the
// crash survives. The test then discards every in-memory value and recovers.
var errDead = errors.New("process is dead")

// state is the operation's state: the identity of what each step will act on,
// recorded by its Plan.
type state struct{ Ident map[string]bool }

func (s *state) clone() *state {
	c := &state{Ident: map[string]bool{}}
	if s != nil {
		for k, v := range s.Ident {
			c.Ident[k] = v
		}
	}
	return c
}

// world is the disk and catalog of a fake operation plus its journal row.
type world struct {
	clk      *clock.Fake
	effects  map[string]bool // what is on disk or in the catalog
	phase    string
	status   string // running, undo_pending, completed, failed
	rowState *state
	writes   []string // Advance phases
	saves    int
	ufw      []string // UndoFailed phases
	ufwBy    []string // UndoFailed actors, parallel to ufw
	bys      []string // "complete:run", "fail:recover", ...
	undos    []string // Undo calls, in order

	failAdvance  string // phase whose Advance fails
	failSaveN    int    // 1-based Save call that fails; 0 never
	failComplete bool
	failFail     bool
	failUFW      bool

	dead    bool
	crashAt string // "save:N" before the Nth Save, "do:name", "advance:name"
}

func newWorld() *world {
	return &world{clk: clock.NewFake(time.Unix(1_700_000_000, 0)), effects: map[string]bool{}, phase: "prepared", status: "running", rowState: &state{}}
}

// crash reports whether the process dies at this point.
func (w *world) crash(at string) bool {
	if w.crashAt == at {
		w.dead = true
	}
	return w.dead
}

func (w *world) Initial() string { return "prepared" }
func (w *world) Load(wait.Deadline) (journal.Row[state], error) {
	st := journal.Running
	switch w.status {
	case "undo_pending":
		st = journal.UndoPending
	case "completed", "failed":
		st = journal.Settled
	}
	return journal.Row[state]{Phase: w.phase, State: w.rowState.clone(), Status: st}, nil
}
func (w *world) Save(dl wait.Deadline, s *state) error {
	if err := dl.Err(); err != nil {
		return err
	}
	if w.crash(fmt.Sprintf("save:%d", w.saves+1)) {
		return errDead
	}
	w.saves++
	if w.failSaveN == w.saves {
		return errSave
	}
	w.rowState = s.clone()
	return nil
}
func (w *world) Advance(dl wait.Deadline, p string, s *state) error {
	if err := dl.Err(); err != nil {
		return err
	}
	if w.crash("advance:" + p) {
		return errDead
	}
	if w.failAdvance == p {
		return errAdvance
	}
	w.phase = p
	w.rowState = s.clone()
	w.writes = append(w.writes, p)
	return nil
}
func (w *world) Complete(dl wait.Deadline, _ *state, by journal.By) error {
	if w.dead {
		return errDead
	}
	if err := dl.Err(); err != nil {
		return err
	}
	if w.failComplete {
		return errComplete
	}
	w.status = "completed"
	w.bys = append(w.bys, "complete:"+byName(by))
	return nil
}
func (w *world) Fail(dl wait.Deadline, _ *state, by journal.By, _ error) error {
	if w.dead {
		return errDead
	}
	if err := dl.Err(); err != nil {
		return err
	}
	if w.failFail {
		return errFailW
	}
	w.status = "failed"
	w.bys = append(w.bys, "fail:"+byName(by))
	return nil
}
func (w *world) UndoFailed(dl wait.Deadline, phase string, s *state, by journal.By, _ error) error {
	if w.dead {
		return errDead
	}
	if err := dl.Err(); err != nil {
		return err
	}
	if w.failUFW {
		return errUFW
	}
	w.status = "undo_pending"
	w.phase = phase
	w.rowState = s.clone()
	w.ufw = append(w.ufw, phase)
	w.ufwBy = append(w.ufwBy, byName(by))
	return nil
}
func (w *world) Cleanup() wait.Deadline { return wait.Cleanup.Start(w.clk) }
func (w *world) dl() wait.Deadline      { return wait.WriteBackground.Start(w.clk) }

func byName(b journal.By) string {
	if b == journal.ByRecover {
		return "recover"
	}
	return "run"
}

// step makes a step whose Do makes an effect; with an Undo it also has a Plan
// recording the identity, and its Undo acts only on a recorded identity.
func (w *world) step(name string, undo bool) journal.Step[state] {
	st := journal.Step[state]{
		Name: name,
		Do: func(wait.Deadline, *state) error {
			if w.crash("do:" + name) {
				return errDead
			}
			w.effects[name] = true
			return nil
		},
	}
	if undo {
		st.Plan = func(_ wait.Deadline, s *state) error {
			if s.Ident == nil {
				s.Ident = map[string]bool{}
			}
			s.Ident[name] = true
			return nil
		}
		st.Undo = func(dl wait.Deadline, s *state) error {
			if err := dl.Err(); err != nil {
				return err
			}
			if w.dead {
				return errDead
			}
			w.undos = append(w.undos, name)
			if s.Ident[name] {
				delete(w.effects, name)
			}
			return nil
		}
	}
	return st
}

func (w *world) list() []journal.Step[state] {
	return []journal.Step[state]{
		w.step("filesystem_applied", true),
		w.step("catalog_committed", true),
		w.step("finalized", false),
	}
}

func TestRunCompletes(t *testing.T) {
	w := newWorld()
	if err := journal.Run(w.dl(), journal.Store[state](w), w.list()); err != nil {
		t.Fatal(err)
	}
	if w.status != "completed" || len(w.effects) != 3 {
		t.Fatalf("status %s effects %v", w.status, w.effects)
	}
	want := []string{"filesystem_applied", "catalog_committed", "finalized"}
	for i, p := range want {
		if w.writes[i] != p {
			t.Fatalf("writes %v", w.writes)
		}
	}
}

func TestRunFailureTable(t *testing.T) {
	cases := []struct {
		name     string
		failAt   int
		wantRow  string
		wantFx   int
		wantErr  error
		undoFail bool
	}{
		{"first step fails", 0, "failed", 0, errBoom, false},
		{"second step fails", 1, "failed", 0, errBoom, false},
		{"after roll-forward point", 2, "running", 3 - 1, journal.ErrRollsForward, false},
		{"undo fails", 1, "undo_pending", 1, journal.ErrUndoFailed, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld()
			steps := w.list()
			do := steps[c.failAt].Do
			steps[c.failAt].Do = func(dl wait.Deadline, s *state) error { _ = do; return errBoom }
			if c.failAt == 2 {
				// step 2 has no Undo; a failure of a later step would be needed
				steps = append(steps, journal.Step[state]{Name: "tail", Do: func(wait.Deadline, *state) error { return errBoom }})
				steps[2].Do = do
				c.wantFx = 3
			}
			if c.undoFail {
				steps[0].Undo = func(wait.Deadline, *state) error { return errors.New("stuck") }
				c.wantFx = 1
			}
			err := journal.Run(w.dl(), journal.Store[state](w), steps)
			if !errors.Is(err, c.wantErr) {
				t.Fatalf("err %v", err)
			}
			if w.status != c.wantRow {
				t.Fatalf("row %s", w.status)
			}
			if len(w.effects) != c.wantFx {
				t.Fatalf("effects %v want %d", w.effects, c.wantFx)
			}
		})
	}
}

func TestRunExpiredDeadlineUndoesWithCleanup(t *testing.T) {
	w := newWorld()
	dl := w.dl()
	steps := w.list()
	steps[1].Do = func(wait.Deadline, *state) error { w.clk.Advance(time.Hour); return nil }
	err := journal.Run(dl, journal.Store[state](w), steps)
	if !errors.Is(err, wait.ErrTimeout) || w.status != "failed" || len(w.effects) != 0 {
		t.Fatalf("err %v status %s effects %v", err, w.status, w.effects)
	}
}

// A step with no Undo whose Do returned nil is done, whatever happens to its
// phase write afterwards: the row stays running and nothing is undone.
func TestNoUndoStepDoneThenAdvanceFails(t *testing.T) {
	w := newWorld()
	w.failAdvance = "finalized"
	err := journal.Run(w.dl(), journal.Store[state](w), w.list())
	if !errors.Is(err, journal.ErrRollsForward) || !errors.Is(err, errAdvance) {
		t.Fatalf("err %v", err)
	}
	if w.status != "running" || len(w.effects) != 3 || len(w.undos) != 0 {
		t.Fatalf("status %s effects %v undos %v", w.status, w.effects, w.undos)
	}
}

func TestNoUndoStepDoneThenDeadlinePasses(t *testing.T) {
	w := newWorld()
	dl := w.dl()
	steps := w.list()
	steps[2].Do = func(wait.Deadline, *state) error {
		w.effects["finalized"] = true
		w.clk.Advance(time.Hour)
		return nil
	}
	err := journal.Run(dl, journal.Store[state](w), steps)
	if !errors.Is(err, journal.ErrRollsForward) || !errors.Is(err, wait.ErrTimeout) {
		t.Fatalf("err %v", err)
	}
	if w.status != "running" || len(w.effects) != 3 || len(w.undos) != 0 {
		t.Fatalf("status %s effects %v undos %v", w.status, w.effects, w.undos)
	}
}

func TestCompleteFailureLeavesRunning(t *testing.T) {
	w := newWorld()
	w.failComplete = true
	err := journal.Run(w.dl(), journal.Store[state](w), w.list())
	if !errors.Is(err, errComplete) || w.status != "running" || len(w.effects) != 3 || len(w.undos) != 0 {
		t.Fatalf("err %v status %s effects %v undos %v", err, w.status, w.effects, w.undos)
	}
}

func TestFailWriteFailureLeavesRunning(t *testing.T) {
	w := newWorld()
	w.failFail = true
	steps := w.list()
	steps[1].Do = func(wait.Deadline, *state) error { return errBoom }
	err := journal.Run(w.dl(), journal.Store[state](w), steps)
	if !errors.Is(err, errFailW) || !errors.Is(err, errBoom) || w.status != "running" {
		t.Fatalf("err %v status %s", err, w.status)
	}
	if len(w.effects) != 0 {
		t.Fatalf("effects %v", w.effects)
	}
}

func TestBadStepLists(t *testing.T) {
	w := newWorld()
	st := journal.Store[state](w)
	for name, steps := range map[string][]journal.Step[state]{
		"empty name":   {{Do: func(wait.Deadline, *state) error { return nil }}},
		"nil do":       {{Name: "a"}},
		"duplicate":    {w.step("a", true), w.step("a", true)},
		"initial name": {w.step("prepared", true)},
	} {
		if err := journal.Run(w.dl(), st, steps); !errors.Is(err, journal.ErrBadSteps) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// observe is the decision table of the fake machine: the catalog effect
// decides.
func observe(w *world) func(journal.Row[state]) journal.Evidence {
	return func(journal.Row[state]) journal.Evidence {
		if w.effects["catalog_committed"] {
			return journal.Evidence{Verdict: journal.RollForward, Reason: "catalog row present"}
		}
		return journal.Evidence{Verdict: journal.RollBack, Reason: "catalog row absent"}
	}
}

// Every crash point of the list: both sides of every Save (the Nth Save is
// the plan of steps 0 and 1), and both sides of the Do (before it, and between
// it and its Advance). The process dies there, its memory is discarded, and
// Recover decides from the world alone.
func TestCrashPoints(t *testing.T) {
	points := []string{
		"save:1", "do:filesystem_applied", "advance:filesystem_applied",
		"save:2", "do:catalog_committed", "advance:catalog_committed",
		"do:finalized", "advance:finalized",
	}
	for _, at := range points {
		t.Run(at, func(t *testing.T) {
			w := newWorld()
			w.crashAt = at
			_ = journal.Run(w.dl(), journal.Store[state](w), w.list())
			if !w.dead {
				t.Fatal("did not crash")
			}
			w.dead = false
			if w.status != "running" {
				t.Fatalf("status %s after crash", w.status)
			}
			w.crashAt = ""
			// what the crash point alone says: the catalog step's Advance
			// had been written, or the Do after it had begun
			committed := at == "advance:catalog_committed" || at == "do:finalized" || at == "advance:finalized"
			if err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), observe(w)); err != nil {
				t.Fatal(err)
			}
			if committed {
				if w.status != "completed" || len(w.effects) != 3 || len(w.undos) != 0 {
					t.Fatalf("status %s effects %v undos %v", w.status, w.effects, w.undos)
				}
				if w.bys[len(w.bys)-1] != "complete:recover" {
					t.Fatalf("bys %v", w.bys)
				}
			} else {
				if w.status != "failed" || len(w.effects) != 0 {
					t.Fatalf("status %s effects %v", w.status, w.effects)
				}
				if w.bys[len(w.bys)-1] != "fail:recover" {
					t.Fatalf("bys %v", w.bys)
				}
			}
			// recovering again changes nothing
			before := len(w.writes) + len(w.bys) + w.saves
			if err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), observe(w)); err != nil || len(w.writes)+len(w.bys)+w.saves != before {
				t.Fatalf("second recover: %v", err)
			}
		})
	}
}

// The plan saved before the effect is what lets Recover undo an effect whose
// Advance never happened: a crash between the Do and the Advance.
func TestSavedPlanUndoneAfterCrashBeforeAdvance(t *testing.T) {
	w := newWorld()
	w.crashAt = "advance:filesystem_applied"
	_ = journal.Run(w.dl(), journal.Store[state](w), w.list())
	if !w.dead {
		t.Fatal("did not crash")
	}
	w.dead = false
	if !w.effects["filesystem_applied"] || w.phase != "prepared" || !w.rowState.Ident["filesystem_applied"] {
		t.Fatalf("effects %v phase %s state %v", w.effects, w.phase, w.rowState)
	}
	w.crashAt = ""
	err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), func(journal.Row[state]) journal.Evidence {
		return journal.Evidence{Verdict: journal.RollBack, Reason: "x"}
	})
	if err != nil || w.status != "failed" || len(w.effects) != 0 || len(w.undos) != 1 {
		t.Fatalf("err %v status %s effects %v undos %v", err, w.status, w.effects, w.undos)
	}
}

func TestSaveRunsBeforeDoAndOnlyForPlannedSteps(t *testing.T) {
	w := newWorld()
	if err := journal.Run(w.dl(), journal.Store[state](w), w.list()); err != nil {
		t.Fatal(err)
	}
	if w.saves != 2 { // two steps have a Plan; "finalized" has none
		t.Fatalf("saves %d", w.saves)
	}
	if w.bys[0] != "complete:run" || len(w.bys) != 1 {
		t.Fatalf("bys %v", w.bys)
	}
}

func TestPlanAndSaveFailuresUnwind(t *testing.T) {
	t.Run("plan fails", func(t *testing.T) {
		w := newWorld()
		steps := w.list()
		steps[1].Plan = func(wait.Deadline, *state) error { return errPlan }
		err := journal.Run(w.dl(), journal.Store[state](w), steps)
		if !errors.Is(err, errPlan) || w.status != "failed" || len(w.effects) != 0 || w.bys[0] != "fail:run" {
			t.Fatalf("err %v status %s effects %v", err, w.status, w.effects)
		}
		if len(w.undos) != 2 || w.undos[0] != "catalog_committed" {
			t.Fatalf("undos %v", w.undos)
		}
	})
	t.Run("save fails", func(t *testing.T) {
		w := newWorld()
		w.failSaveN = 2
		err := journal.Run(w.dl(), journal.Store[state](w), w.list())
		if !errors.Is(err, errSave) || w.status != "failed" || len(w.effects) != 0 || w.effects["catalog_committed"] {
			t.Fatalf("err %v status %s effects %v", err, w.status, w.effects)
		}
	})
	t.Run("roll-forward recovery runs plan and save", func(t *testing.T) {
		w := newWorld()
		w.phase = "prepared"
		err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), func(journal.Row[state]) journal.Evidence {
			return journal.Evidence{Verdict: journal.RollForward}
		})
		if err != nil || w.status != "completed" || w.saves != 2 || len(w.effects) != 3 || w.bys[0] != "complete:recover" {
			t.Fatalf("err %v status %s saves %d effects %v bys %v", err, w.status, w.saves, w.effects, w.bys)
		}
	})
	t.Run("roll-forward failure undoes nothing", func(t *testing.T) {
		w := newWorld()
		w.failSaveN = 1
		err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), func(journal.Row[state]) journal.Evidence {
			return journal.Evidence{Verdict: journal.RollForward}
		})
		if !errors.Is(err, errSave) || w.status != "running" || len(w.undos) != 0 || len(w.bys) != 0 {
			t.Fatalf("err %v status %s undos %v", err, w.status, w.undos)
		}
	})
}

func TestPlanWithoutUndoIsBad(t *testing.T) {
	w := newWorld()
	st := w.step("a", false)
	st.Plan = func(wait.Deadline, *state) error { return nil }
	if err := journal.Run(w.dl(), journal.Store[state](w), []journal.Step[state]{st}); !errors.Is(err, journal.ErrBadSteps) {
		t.Fatal(err)
	}
	if len(w.writes)+w.saves+len(w.bys) != 0 {
		t.Fatal("wrote")
	}
}

func TestRunNotInitial(t *testing.T) {
	for name, set := range map[string]func(*world){
		"later phase":  func(w *world) { w.phase = "filesystem_applied" },
		"completed":    func(w *world) { w.status = "completed" },
		"failed":       func(w *world) { w.status = "failed" },
		"undo pending": func(w *world) { w.status = "undo_pending" },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			set(w)
			err := journal.Run(w.dl(), journal.Store[state](w), w.list())
			if !errors.Is(err, journal.ErrNotInitial) {
				t.Fatal(err)
			}
			if len(w.writes)+w.saves+len(w.bys)+len(w.ufw)+len(w.effects)+len(w.undos) != 0 {
				t.Fatal("wrote")
			}
		})
	}
}

// A failed Undo writes UndoFailed with the step's name, never Fail; Recover
// of that row with RollBack undoes from that step down and reaches Fail.
func TestUndoFailedThenRecoverRollBack(t *testing.T) {
	w := newWorld()
	steps := w.list()
	steps[1].Do = func(wait.Deadline, *state) error { return errBoom }
	stuck := true
	good := steps[0].Undo
	steps[0].Undo = func(dl wait.Deadline, s *state) error {
		if stuck {
			return errBoom
		}
		return good(dl, s)
	}
	err := journal.Run(w.dl(), journal.Store[state](w), steps)
	if !errors.Is(err, journal.ErrUndoFailed) || w.status != "undo_pending" || w.phase != "filesystem_applied" || len(w.ufw) != 1 || len(w.bys) != 0 {
		t.Fatalf("err %v status %s phase %s ufw %v bys %v", err, w.status, w.phase, w.ufw, w.bys)
	}
	if len(w.ufwBy) != 1 || w.ufwBy[0] != "run" {
		t.Fatalf("Run wrote UndoFailed by %v, want run", w.ufwBy)
	}
	stuck = false
	var seen journal.Row[state]
	err = journal.Recover(w.dl(), journal.Store[state](w), steps, func(r journal.Row[state]) journal.Evidence {
		seen = r
		return journal.Evidence{Verdict: journal.RollBack, Reason: "x"}
	})
	if err != nil || w.status != "failed" || len(w.effects) != 0 || w.bys[0] != "fail:recover" {
		t.Fatalf("err %v status %s effects %v bys %v", err, w.status, w.effects, w.bys)
	}
	if seen.Status != journal.UndoPending || seen.Phase != "filesystem_applied" {
		t.Fatalf("observe saw %+v", seen)
	}
}

// Rolling back an undo-pending row starts at the step its phase names: the
// steps after it are undone already.
func TestUndoPendingRollBackStartsAtNamedStep(t *testing.T) {
	w := newWorld()
	w.status = "undo_pending"
	w.phase = "filesystem_applied"
	w.rowState = &state{Ident: map[string]bool{"filesystem_applied": true, "catalog_committed": true}}
	w.effects["filesystem_applied"] = true
	w.effects["catalog_committed"] = true
	err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), func(journal.Row[state]) journal.Evidence {
		return journal.Evidence{Verdict: journal.RollBack}
	})
	if err != nil || w.status != "failed" || len(w.undos) != 1 || w.undos[0] != "filesystem_applied" || !w.effects["catalog_committed"] {
		t.Fatalf("err %v status %s undos %v", err, w.status, w.undos)
	}
}

func TestUndoPendingOtherVerdictsWriteNothing(t *testing.T) {
	for _, v := range []journal.Verdict{journal.CannotDecide, journal.Finished, journal.RollForward, journal.Verdict(99)} {
		t.Run(fmt.Sprint(v), func(t *testing.T) {
			w := newWorld()
			w.status = "undo_pending"
			w.phase = "catalog_committed"
			w.effects["catalog_committed"] = true
			err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), func(journal.Row[state]) journal.Evidence {
				return journal.Evidence{Verdict: v, Reason: "x"}
			})
			if !errors.Is(err, journal.ErrCannotDecide) || w.status != "undo_pending" || len(w.undos)+len(w.bys)+len(w.writes)+w.saves+len(w.ufw) != 0 || len(w.effects) != 1 {
				t.Fatalf("err %v status %s", err, w.status)
			}
		})
	}
}

func TestUndoPendingUnknownPhaseSkipsObserve(t *testing.T) {
	for _, phase := range []string{"mystery", "prepared"} {
		w := newWorld()
		w.status = "undo_pending"
		w.phase = phase
		err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), func(journal.Row[state]) journal.Evidence {
			t.Fatal("observe called")
			return journal.Evidence{}
		})
		if !errors.Is(err, journal.ErrCannotDecide) {
			t.Fatal(err)
		}
	}
}

func TestUndoPendingRollsForwardPointRefuses(t *testing.T) {
	w := newWorld()
	steps := w.list()
	steps[0].Plan, steps[0].Undo = nil, nil
	w.status = "undo_pending"
	w.phase = "catalog_committed"
	err := journal.Recover(w.dl(), journal.Store[state](w), steps, func(journal.Row[state]) journal.Evidence {
		return journal.Evidence{Verdict: journal.RollBack}
	})
	if !errors.Is(err, journal.ErrRollsForward) || w.status != "undo_pending" || len(w.bys) != 0 {
		t.Fatalf("err %v status %s", err, w.status)
	}
}

// A failing UndoFailed write leaves the row as it was; the error still
// carries ErrUndoFailed.
func TestUndoFailedWriteFailureLeavesRow(t *testing.T) {
	w := newWorld()
	w.failUFW = true
	steps := w.list()
	steps[0].Undo = func(wait.Deadline, *state) error { return errBoom }
	steps[1].Do = func(wait.Deadline, *state) error { return errBoom }
	err := journal.Run(w.dl(), journal.Store[state](w), steps)
	if !errors.Is(err, journal.ErrUndoFailed) || !errors.Is(err, errUFW) || w.status != "running" || len(w.bys) != 0 {
		t.Fatalf("err %v status %s", err, w.status)
	}
}

func TestRecoverVerdicts(t *testing.T) {
	cases := []struct {
		name    string
		v       journal.Verdict
		phase   string
		wantErr error
		status  string
	}{
		{"cannot decide", journal.CannotDecide, "filesystem_applied", journal.ErrCannotDecide, "running"},
		{"finished", journal.Finished, "catalog_committed", nil, "completed"},
		{"roll back past roll-forward point", journal.RollBack, "finalized", journal.ErrRollsForward, "running"},
		{"phase not in list", journal.RollForward, "mystery", journal.ErrCannotDecide, "running"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld()
			w.phase = c.phase
			err := journal.Recover(w.dl(), journal.Store[state](w), w.list(), func(journal.Row[state]) journal.Evidence {
				return journal.Evidence{Verdict: c.v, Reason: "x"}
			})
			if !errors.Is(err, c.wantErr) || w.status != c.status {
				t.Fatalf("err %v status %s", err, w.status)
			}
		})
	}
}

// An undo failure in Recover writes UndoFailed with ByRecover, for a Running
// row rolled back and for an UndoPending row alike.
func TestRecoverUndoFailureWritesUndoFailedByRecover(t *testing.T) {
	for _, status := range []string{"running", "undo_pending"} {
		t.Run(status, func(t *testing.T) {
			w := newWorld()
			w.status = status
			steps := w.list()
			steps[0].Undo = func(wait.Deadline, *state) error { return errBoom }
			w.phase = "filesystem_applied"
			err := journal.Recover(w.dl(), journal.Store[state](w), steps, func(journal.Row[state]) journal.Evidence {
				return journal.Evidence{Verdict: journal.RollBack}
			})
			if !errors.Is(err, journal.ErrUndoFailed) || len(w.ufwBy) != 1 || w.ufwBy[0] != "recover" {
				t.Fatalf("err %v ufwBy %v", err, w.ufwBy)
			}
		})
	}
}

func TestRecoverUndoFailureWritesUndoFailed(t *testing.T) {
	w := newWorld()
	steps := w.list()
	steps[0].Undo = func(wait.Deadline, *state) error { return errBoom }
	w.phase = "filesystem_applied"
	err := journal.Recover(w.dl(), journal.Store[state](w), steps, func(journal.Row[state]) journal.Evidence {
		return journal.Evidence{Verdict: journal.RollBack}
	})
	if !errors.Is(err, journal.ErrUndoFailed) || w.status != "undo_pending" || w.phase != "filesystem_applied" || len(w.bys) != 0 {
		t.Fatalf("err %v status %s", err, w.status)
	}
}

// Property, checked over every combination of up to four steps: for any
// Undo layout, failing step (its Do or its phase write), failing Undo, and
// failing Complete or Fail write, Run ends in one of three states, and the
// effects agree with the row exactly.
//
//	completed: every effect.
//	failed:    none.
//	running:   a done step has no Undo (effects of the done steps stay), or a
//	           closing write failed.
//	undo_pending: an Undo failed at bad (undo runs from the failing step back,
//	           so exactly the effects of steps 0..bad remain); UndoFailed was
//	           written with that step's name, and no Fail.
func TestRunInvariant(t *testing.T) {
	const (
		none = iota
		doFails
		advanceFails
		planFails
		saveFails
	)
	for n := 1; n <= 4; n++ {
		for kind := none; kind <= saveFails; kind++ {
			for fp := 0; fp < n; fp++ {
				if kind == none && fp > 0 {
					continue
				}
				for noUndo := 0; noUndo < 1<<n; noUndo++ {
					for bad := 0; bad <= n; bad++ { // n: no failing Undo
						for closing := 0; closing < 2; closing++ { // Complete or Fail write fails
							w := newWorld()
							var steps []journal.Step[state]
							for i := 0; i < n; i++ {
								steps = append(steps, w.step(fmt.Sprintf("s%d", i), noUndo&(1<<i) == 0))
							}
							if kind >= planFails && steps[fp].Plan == nil {
								continue // a step with no Undo has no Plan
							}
							switch kind {
							case planFails:
								steps[fp].Plan = func(wait.Deadline, *state) error { return errPlan }
							case saveFails:
								n := 0
								for j := 0; j <= fp; j++ {
									if steps[j].Plan != nil {
										n++
									}
								}
								w.failSaveN = n
							case doFails:
								steps[fp].Do = func(wait.Deadline, *state) error { return errBoom }
							case advanceFails:
								w.failAdvance = steps[fp].Name
							}
							if bad < n && steps[bad].Undo != nil {
								steps[bad].Undo = func(wait.Deadline, *state) error { return errBoom }
							}
							w.failComplete = closing == 1
							w.failFail = closing == 1
							err := journal.Run(w.dl(), journal.Store[state](w), steps)

							desc := fmt.Sprintf("n=%d kind=%d fp=%d noUndo=%b bad=%d closing=%d: err %v status %s effects %v undos %v",
								n, kind, fp, noUndo, bad, closing, err, w.status, w.effects, w.undos)
							want := func(upto int) { // exactly the effects of steps 0..upto
								if len(w.effects) != upto+1 {
									t.Fatalf("%s", desc)
								}
								for i := 0; i <= upto; i++ {
									if !w.effects[fmt.Sprintf("s%d", i)] {
										t.Fatalf("%s", desc)
									}
								}
							}
							if kind == none {
								if closing == 1 {
									if !errors.Is(err, errComplete) || w.status != "running" {
										t.Fatalf("%s", desc)
									}
								} else if err != nil || w.status != "completed" {
									t.Fatalf("%s", desc)
								}
								want(n - 1)
								continue
							}
							last := fp - 1 // last step whose effect is done
							if kind == advanceFails {
								last = fp
							}
							firstNoUndo := -1
							for j := 0; j <= last; j++ {
								if steps[j].Undo == nil {
									firstNoUndo = j
									break
								}
							}
							// the first Undo that runs and fails, going from fp down
							undoFail := -1
							for j := min(fp, n-1); j >= 0; j-- {
								if steps[j].Undo != nil && j == bad {
									undoFail = j
								}
							}
							switch {
							case firstNoUndo >= 0:
								if !errors.Is(err, journal.ErrRollsForward) || w.status != "running" || len(w.undos) != 0 || len(w.ufw) != 0 {
									t.Fatalf("%s", desc)
								}
								want(last)
							case undoFail >= 0:
								if !errors.Is(err, journal.ErrUndoFailed) || w.status != "undo_pending" ||
									w.phase != steps[undoFail].Name || len(w.ufw) != 1 || len(w.bys) != 0 {
									t.Fatalf("%s", desc)
								}
								want(min(undoFail, last))
							case closing == 1:
								if !errors.Is(err, errFailW) || w.status != "running" || len(w.effects) != 0 {
									t.Fatalf("%s", desc)
								}
							default:
								if !errors.Is(err, errBoom) && !errors.Is(err, errAdvance) && !errors.Is(err, errPlan) && !errors.Is(err, errSave) ||
									w.status != "failed" || len(w.effects) != 0 || len(w.bys) != 1 || w.bys[0] != "fail:run" {
									t.Fatalf("%s", desc)
								}
							}
							for i := 1; i < len(w.undos); i++ { // Undos run from the failing step back to step 0
								if w.undos[i-1] <= w.undos[i] {
									t.Fatalf("undo order: %s", desc)
								}
							}
						}
					}
				}
			}
		}
	}
}

// An Undo that fails because the Cleanup budget ran out still gets its
// UndoFailed write on a fresh Cleanup deadline (DESIGN 6.8, I-1).
func TestUndoFailedWrittenOnFreshCleanupDeadline(t *testing.T) {
	expire := func(w *world) func(wait.Deadline, *state) error {
		return func(dl wait.Deadline, _ *state) error {
			w.clk.Advance(time.Hour)
			return dl.Err()
		}
	}
	t.Run("run", func(t *testing.T) {
		w := newWorld()
		steps := w.list()
		steps[1].Do = func(wait.Deadline, *state) error { return errBoom }
		steps[0].Undo = expire(w)
		err := journal.Run(w.dl(), journal.Store[state](w), steps)
		if !errors.Is(err, journal.ErrUndoFailed) || w.status != "undo_pending" || len(w.ufw) != 1 || len(w.bys) != 0 {
			t.Fatalf("err %v status %s ufw %v bys %v", err, w.status, w.ufw, w.bys)
		}
	})
	t.Run("recover", func(t *testing.T) {
		w := newWorld()
		steps := w.list()
		steps[0].Undo = expire(w)
		w.phase = "filesystem_applied"
		err := journal.Recover(w.dl(), journal.Store[state](w), steps, func(journal.Row[state]) journal.Evidence {
			return journal.Evidence{Verdict: journal.RollBack}
		})
		if !errors.Is(err, journal.ErrUndoFailed) || w.status != "undo_pending" || len(w.ufw) != 1 || len(w.bys) != 0 {
			t.Fatalf("err %v status %s ufw %v bys %v", err, w.status, w.ufw, w.bys)
		}
	})
	t.Run("undo_pending", func(t *testing.T) {
		w := newWorld()
		steps := w.list()
		steps[0].Undo = expire(w)
		w.status, w.phase = "undo_pending", "filesystem_applied"
		err := journal.Recover(w.dl(), journal.Store[state](w), steps, func(journal.Row[state]) journal.Evidence {
			return journal.Evidence{Verdict: journal.RollBack}
		})
		if !errors.Is(err, journal.ErrUndoFailed) || w.status != "undo_pending" || len(w.ufw) != 1 || len(w.bys) != 0 {
			t.Fatalf("err %v status %s ufw %v bys %v", err, w.status, w.ufw, w.bys)
		}
	})
}
