package store_test

import (
	"errors"
	"math/rand/v2"
	"testing"

	"lumilio.dev/server/internal/cloud"
	"lumilio.dev/server/internal/cloud/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// Admission (sync_service.go:556-562) comes after the credential checks and
// before single-flight (:565-571).
func TestStartAdmissionBetweenConnectedAndSingleFlight(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	c := w.credential(w.alice, "a")
	w.bind(w.alice, w.r1, c, nil)
	errAdmit := errors.New("repository not admitted")
	asked := 0
	admit := func(q db.Query) error { asked++; return errAdmit }
	start := func() error {
		_, err := do(w, runs.Start(sc, store.StartRequest{Repository: w.r1, Credential: c.ID, Admit: admit}))
		return err
	}

	// Admission failing alone is its error and writes nothing.
	if err := start(); !errors.Is(err, errAdmit) || asked != 1 {
		t.Fatalf("admission alone: %v (asked %d)", err, asked)
	}
	// Admission failing with an active run: admission is reported, not the run.
	w.runIn(w.alice, w.r1, c, cloud.RunRunning)
	asked = 0
	if err := start(); !errors.Is(err, errAdmit) || errors.Is(err, cloud.ErrImportRunning) || asked != 1 {
		t.Errorf("admission and a running import: %v (asked %d)", err, asked)
	}
	// Admission passing with an active run: the run is reported.
	pass := func(db.Query) error { asked++; return nil }
	asked = 0
	if _, err := do(w, runs.Start(sc, store.StartRequest{Repository: w.r1, Credential: c.ID, Admit: pass})); !errors.Is(err, cloud.ErrImportRunning) || asked != 1 {
		t.Errorf("a running import: %v (asked %d)", err, asked)
	}
	// A credential that is not connected, and another owner, are reported before admission is asked.
	asked = 0
	if _, err := do(w, runs.Start(owner.Of(w.bob), store.StartRequest{Repository: w.r1, Credential: c.ID, Admit: admit})); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("another owner: %v", err)
	}
	must(w, creds.Verify(sc, c.ID, true, nil))
	if err := start(); !errors.Is(err, cloud.ErrNotConnected) || asked != 0 {
		t.Errorf("not connected and not admitted: %v (asked %d)", err, asked)
	}
}

func TestStartRefusalsInTheOldOrder(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	c := w.credential(w.alice, "a")

	// No binding at all.
	if _, err := do(w, runs.Start(sc, store.StartRequest{Repository: w.r1})); !errors.Is(err, cloud.ErrNoBinding) {
		t.Errorf("no binding: %v", err)
	}
	if _, err := do(w, runs.Start(sc, store.StartRequest{Repository: w.r1, Credential: c.ID})); !errors.Is(err, cloud.ErrNoBinding) {
		t.Errorf("no binding for the credential: %v", err)
	}
	if _, err := do(w, runs.Start(sc, store.StartRequest{})); !errors.Is(err, cloud.ErrInvalid) {
		t.Errorf("no repository: %v", err)
	}
	w.bind(w.alice, w.r1, c, nil)

	// Another owner.
	if _, err := do(w, runs.Start(owner.Of(w.bob), store.StartRequest{Repository: w.r1, Credential: c.ID})); !errors.Is(err, cloud.ErrAccessDenied) {
		t.Errorf("other owner: %v", err)
	}
	// A credential that is not connected, in each state.
	for _, st := range []cloud.CredentialState{cloud.CredPendingChallenge, cloud.CredDisabled, cloud.CredError} {
		nc := w.credentialIn(w.alice, "x-"+string(st), cloud.CredConnected)
		w.bind(w.alice, w.r2, nc, nil)
		switch st {
		case cloud.CredPendingChallenge:
			must(w, creds.ReconnectPassword(sc, nc.ID, store.AuthResult{Status: cloud.CredPendingChallenge}))
		case cloud.CredDisabled:
			must(w, creds.Disconnect(sc, nc.ID))
		case cloud.CredError:
			must(w, creds.Verify(sc, nc.ID, true, nil))
		case cloud.CredConnected, cloud.CredRemoved, cloud.CredAbsent:
		}
		if _, err := do(w, runs.Start(sc, store.StartRequest{Repository: w.r2, Credential: nc.ID})); !errors.Is(err, cloud.ErrNotConnected) {
			t.Errorf("credential %s: %v", st, err)
		}
		must(w, creds.Remove(sc, nc.ID)) // disables its binding: nothing left on r2
	}
	// A removed credential's binding is disabled: no binding to start from.
	if _, err := do(w, runs.Start(sc, store.StartRequest{Repository: w.r2})); !errors.Is(err, cloud.ErrNoBinding) {
		t.Errorf("only disabled bindings: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM cloud_import_runs`); n != 0 {
		t.Errorf("refused starts wrote %d runs", n)
	}
}

func TestStartInsertsQueuedRunAndPointsTheBinding(t *testing.T) {
	w := newWorld(t)
	c := w.credential(w.alice, "a")
	w.bind(w.alice, w.r1, c, nil)
	w.tick()
	run := must(w, runs.Start(owner.Of(w.alice), store.StartRequest{Repository: w.r1, Run: id.Nth(77)}))
	if run.ID != id.Nth(77) || run.Status != cloud.RunQueued || run.Repository != w.r1 || run.Credential != c.ID || run.Owner != w.alice ||
		run.Provider != "icloud" || !run.ResumeOf.IsZero() || !run.StartedAt.IsZero() || !run.FinishedAt.IsZero() || run.TotalSeen != 0 || run.CreatedAt.IsZero() {
		t.Fatalf("run = %+v", run)
	}
	b := view(w, binds.Get(owner.System(), w.r1, c.ID))
	if b == nil || b.LastRun != run.ID || !b.UpdatedAt.Equal(run.CreatedAt) {
		t.Errorf("binding = %+v", b)
	}
	// An administrator's start through the newest binding belongs to the binding's owner.
	w2 := newWorld(t)
	c2 := w2.credential(w2.bob, "b")
	w2.bind(w2.bob, w2.r1, c2, nil)
	r2 := must(w2, runs.Start(owner.Everyone(), store.StartRequest{Repository: w2.r1}))
	if r2.Owner != w2.bob || r2.Credential != c2.ID {
		t.Errorf("administrator's run = %+v", r2)
	}
	must(w2, runs.MarkStarted(owner.System(), r2.ID))
	if r3 := must(w2, runs.Finish(owner.System(), r2.ID, cloud.FinishCancelled, "")).Run; r3.Status != cloud.RunInterrupted {
		t.Fatal("setup")
	}
	if fresh := must(w2, runs.Start(owner.Everyone(), store.StartRequest{Repository: w2.r1})); fresh.ID.IsZero() || fresh.ID == r2.ID {
		t.Errorf("a zero Run id was not replaced: %v", fresh.ID)
	}
}

// Single-flight (sync_service.go:565-571): one run of a Repository is active
// at a time, in each of its three active states; another Repository is free.
func TestSingleFlightPerRepository(t *testing.T) {
	for _, st := range cloud.ActiveRunStates {
		w := newWorld(t)
		c := w.credential(w.alice, "a")
		run := w.runIn(w.alice, w.r1, c, st)
		w.bind(w.alice, w.r2, c, nil)
		// The refusal is Absent x start's, the insert's fence; the active
		// run's row is not stepped (amendment 526).
		_, err := do(w, runs.Start(owner.Of(w.alice), store.StartRequest{Repository: w.r1, Credential: c.ID}))
		var r *table.Refusal
		if !errors.Is(err, cloud.ErrImportRunning) || !errors.As(err, &r) || r.State != string(cloud.RunAbsent) || r.Event != string(cloud.RunOnStart) {
			t.Errorf("start while %s: %v", st, err)
		}
		if got := view(w, runs.Active(owner.System(), w.r1)); got == nil || *got != st {
			t.Errorf("active = %v", got)
		}
		if got := view(w, runs.Active(owner.System(), w.r2)); got != nil {
			t.Errorf("another Repository is held: %v", *got)
		}
		must(w, runs.Start(owner.Of(w.alice), store.StartRequest{Repository: w.r2, Credential: c.ID}))
		// Once the run has ended the Repository is free again.
		if st == cloud.RunCancelling {
			must(w, runs.FinalizeCancel(owner.Of(w.alice), run.ID))
		} else {
			if st == cloud.RunQueued {
				must(w, runs.MarkStarted(owner.System(), run.ID))
			}
			must(w, runs.Finish(owner.System(), run.ID, cloud.FinishCancelled, ""))
		}
		again := must(w, runs.Start(owner.Of(w.alice), store.StartRequest{Repository: w.r1, Credential: c.ID}))
		if again.ID == run.ID || again.Status != cloud.RunQueued {
			t.Errorf("start after %s: %+v", st, again)
		}
	}
}

func TestRunLifecycle(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	c := w.credential(w.alice, "a")
	w.bind(w.alice, w.r1, c, nil)
	run := w.start(w.alice, w.r1, c)
	w.tick()
	started := must(w, runs.MarkStarted(owner.System(), run.ID))
	if started.Status != cloud.RunRunning || !started.StartedAt.Equal(w.now) || !started.FinishedAt.IsZero() {
		t.Fatalf("started = %+v", started)
	}
	if _, err := do(w, runs.MarkStarted(owner.System(), run.ID)); !refusal(err) {
		t.Errorf("a second mark-started: %v", err)
	}
	must(w, runs.AddCounts(owner.System(), run.ID, store.Counts{TotalSeen: 3, Downloaded: 2, Imported: 1, Skipped: 1}))
	must(w, runs.AddCounts(owner.System(), run.ID, store.Counts{TotalSeen: 2, Failed: 1}))
	must(w, runs.AddCounts(owner.System(), run.ID, store.Counts{}))
	w.tick()
	done := must(w, runs.Finish(owner.System(), run.ID, cloud.FinishOK, ""))
	r := done.Run
	if !done.Changed || r.Status != cloud.RunCompleted || r.TotalSeen != 5 || r.DownloadedCount != 2 || r.ImportedCount != 1 || r.SkippedCount != 1 || r.FailedCount != 1 ||
		r.Error != "" || !r.FinishedAt.Equal(w.now) || !r.StartedAt.Equal(started.StartedAt) {
		t.Fatalf("completed = %+v", r)
	}
	// A completed run is final: no second finish, no cancel, no restart.
	for name, err := range map[string]error{
		"finish ok":    func() error { _, e := do(w, runs.Finish(owner.System(), run.ID, cloud.FinishOK, "")); return e }(),
		"finish error": func() error { _, e := do(w, runs.Finish(owner.System(), run.ID, cloud.FinishError, "x")); return e }(),
		"mark":         func() error { _, e := do(w, runs.MarkStarted(owner.System(), run.ID)); return e }(),
		"cancel":       func() error { _, e := do(w, runs.BeginCancel(sc, run.ID)); return e }(),
		"finalize":     func() error { _, e := do(w, runs.FinalizeCancel(sc, run.ID)); return e }(),
		"resume":       func() error { _, e := do(w, runs.Resume(sc, run.ID, id.ID{}, nil)); return e }(),
	} {
		if err == nil {
			t.Errorf("%s on a completed run was taken", name)
		}
	}
	// ctx-cancel on an ended run is ignored: no error, nothing written.
	late := must(w, runs.Finish(owner.System(), run.ID, cloud.FinishCancelled, ""))
	if late.Changed || late.Run.Status != cloud.RunCompleted {
		t.Errorf("late ctx-cancel = %+v", late)
	}
	if err := errors.Join(
		func() error {
			_, e := do(w, runs.AddCounts(owner.System(), id.Nth(9), store.Counts{Failed: 1}))
			return e
		}(),
	); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("counts of a missing run: %v", err)
	}
	if _, err := do(w, runs.AddCounts(owner.System(), run.ID, store.Counts{Failed: -1})); !errors.Is(err, cloud.ErrInvalid) {
		t.Errorf("a negative delta: %v", err)
	}
}

func TestFinishStatesAndErrorText(t *testing.T) {
	w := newWorld(t)
	c := w.credential(w.alice, "a")
	failed := w.runIn(w.alice, w.r1, c, cloud.RunRunning)
	r := must(w, runs.Finish(owner.System(), failed.ID, cloud.FinishError, "provider said no")).Run
	if r.Status != cloud.RunFailed || r.Error != "provider said no" {
		t.Errorf("failed = %+v", r)
	}
	intr := w.runIn(w.alice, w.r1, c, cloud.RunRunning)
	if r := must(w, runs.Finish(owner.System(), intr.ID, cloud.FinishCancelled, "")).Run; r.Status != cloud.RunInterrupted || r.Error != "" || r.FinishedAt.IsZero() {
		t.Errorf("interrupted = %+v", r)
	}
	// A ctx-cancel before the run was marked started leaves it queued and writes
	// nothing (queued x ctx-cancel, amendment 494); the goroutine marks it
	// started and finishes it interrupted from running, two steps.
	q := w.runIn(w.alice, w.r1, c, cloud.RunQueued)
	w.tick()
	if f := must(w, runs.Finish(owner.System(), q.ID, cloud.FinishCancelled, "")); f.Changed || f.Run.Status != cloud.RunQueued ||
		!w.run(q.ID).UpdatedAt.Equal(q.UpdatedAt) || !w.run(q.ID).FinishedAt.IsZero() {
		t.Errorf("queued ctx-cancel = %+v", f)
	}
	must(w, runs.MarkStarted(owner.System(), q.ID))
	if r := must(w, runs.Finish(owner.System(), q.ID, cloud.FinishCancelled, "")).Run; r.Status != cloud.RunInterrupted || r.StartedAt.IsZero() {
		t.Errorf("started then ctx-cancel = %+v", r)
	}
	// ...but never completes without having started.
	q2 := w.runIn(w.alice, w.repos[2], c, cloud.RunQueued)
	if _, err := do(w, runs.Finish(owner.System(), q2.ID, cloud.FinishOK, "")); !refusal(err) {
		t.Errorf("queued finish-ok: %v", err)
	}
	// A cancelling run is not overwritten by its goroutine's finish.
	cx := w.runIn(w.alice, w.repos[3], c, cloud.RunCancelling)
	for _, f := range []cloud.Finish{cloud.FinishOK, cloud.FinishError, cloud.FinishCancelled} {
		if _, err := do(w, runs.Finish(owner.System(), cx.ID, f, "e")); !refusal(err) {
			t.Errorf("cancelling finish %v: %v", f.Event(), err)
		}
	}
	if got := w.run(cx.ID); got.Status != cloud.RunCancelling {
		t.Errorf("cancelling run became %s", got.Status)
	}
	if _, err := do(w, runs.Finish(owner.System(), id.Nth(9), cloud.FinishOK, "")); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("finish of a missing run: %v", err)
	}
}

func TestCancel(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	c := w.credential(w.alice, "a")
	run := w.runIn(w.alice, w.r1, c, cloud.RunRunning)
	w.tick()
	first := must(w, runs.BeginCancel(sc, run.ID))
	if first.Status != cloud.RunCancelling || first.Error != "" || !first.UpdatedAt.Equal(w.now) {
		t.Fatalf("begin = %+v", first)
	}
	// A repeated cancel resumes the drain (questions.md E76): the run stays cancelling, nothing is written.
	w.tick()
	if again := must(w, runs.BeginCancel(sc, run.ID)); again.Status != cloud.RunCancelling || !again.UpdatedAt.Equal(first.UpdatedAt) {
		t.Errorf("repeat = %+v", again)
	}
	fin := must(w, runs.FinalizeCancel(sc, run.ID))
	if fin.Status != cloud.RunCancelled || !fin.FinishedAt.Equal(w.now) {
		t.Errorf("finalize = %+v", fin)
	}
	// Idempotent on a cancelled run, whatever the phase.
	if got := must(w, runs.FinalizeCancel(sc, run.ID)); got.Status != cloud.RunCancelled || !got.UpdatedAt.Equal(fin.UpdatedAt) {
		t.Errorf("finalize again = %+v", got)
	}
	if got := must(w, runs.BeginCancel(sc, run.ID)); got.Status != cloud.RunCancelled || !got.UpdatedAt.Equal(fin.UpdatedAt) {
		t.Errorf("begin on cancelled = %+v", got)
	}
	// A run no goroutine holds is finalized straight from queued and running (questions.md E75).
	for _, st := range []cloud.ImportRunState{cloud.RunQueued, cloud.RunRunning} {
		r := w.runIn(w.alice, w.r1, c, st)
		if got := must(w, runs.FinalizeCancel(sc, r.ID)); got.Status != cloud.RunCancelled {
			t.Errorf("finalize from %s = %+v", st, got)
		}
	}
	// Ended runs are not cancellable; neither is a missing one.
	for _, st := range []cloud.ImportRunState{cloud.RunCompleted, cloud.RunFailed, cloud.RunInterrupted} {
		r := w.runIn(w.alice, w.r1, c, st)
		for name, f := range map[string]func() error{
			"begin":    func() error { _, e := do(w, runs.BeginCancel(sc, r.ID)); return e },
			"finalize": func() error { _, e := do(w, runs.FinalizeCancel(sc, r.ID)); return e },
		} {
			if err := f(); !errors.Is(err, cloud.ErrNotCancellable) || !refusal(err) {
				t.Errorf("%s of a %s run: %v", name, st, err)
			}
		}
		if got := w.run(r.ID); got.Status != st {
			t.Errorf("%s run became %s", st, got.Status)
		}
	}
	if _, err := do(w, runs.BeginCancel(sc, id.Nth(9))); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("cancel of a missing run: %v", err)
	}
}

func TestResume(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	c := w.credential(w.alice, "a")
	for _, st := range []cloud.ImportRunState{cloud.RunInterrupted, cloud.RunFailed, cloud.RunCancelled} {
		prev := w.runIn(w.alice, w.r1, c, st)
		w.tick()
		next := must(w, runs.Resume(sc, prev.ID, id.ID{}, nil))
		if next.Status != cloud.RunQueued || next.ResumeOf != prev.ID || next.Repository != w.r1 || next.Credential != c.ID || next.ID == prev.ID {
			t.Errorf("resume of %s = %+v", st, next)
		}
		if got := w.run(prev.ID); got.Status != st || !got.UpdatedAt.Equal(prev.UpdatedAt) {
			t.Errorf("the resumed run changed: %+v", got)
		}
		if b := view(w, binds.Get(owner.System(), w.r1, c.ID)); b == nil || b.LastRun != next.ID {
			t.Errorf("binding last run = %+v", b)
		}
		// While the new run is active, a second resume is refused by single-flight.
		if _, err := do(w, runs.Resume(sc, prev.ID, id.ID{}, nil)); !errors.Is(err, cloud.ErrImportRunning) {
			t.Errorf("second resume of %s: %v", st, err)
		}
		must(w, runs.MarkStarted(owner.System(), next.ID))
		must(w, runs.Finish(owner.System(), next.ID, cloud.FinishCancelled, ""))
	}
	for _, st := range []cloud.ImportRunState{cloud.RunQueued, cloud.RunRunning, cloud.RunCancelling, cloud.RunCompleted} {
		w2 := newWorld(t)
		c2 := w2.credential(w2.alice, "a")
		prev := w2.runIn(w2.alice, w2.r1, c2, st)
		if _, err := do(w2, runs.Resume(owner.Of(w2.alice), prev.ID, id.ID{}, nil)); !errors.Is(err, cloud.ErrNotResumable) || !refusal(err) {
			t.Errorf("resume of %s: %v", st, err)
		}
		if n := w2.count(`SELECT COUNT(*) FROM cloud_import_runs`); n != 1 {
			t.Errorf("a refused resume of %s left %d runs", st, n)
		}
	}
	if _, err := do(w, runs.Resume(sc, id.Nth(9), id.ID{}, nil)); !errors.Is(err, cloud.ErrNotFound) {
		t.Errorf("resume of a missing run: %v", err)
	}
	// A resume through a credential that has since been disconnected is refused like any start.
	prev := w.runIn(w.alice, w.r2, c, cloud.RunFailed)
	must(w, creds.Disconnect(sc, c.ID))
	if _, err := do(w, runs.Resume(sc, prev.ID, id.ID{}, nil)); !errors.Is(err, cloud.ErrNotConnected) {
		t.Errorf("resume with a disconnected credential: %v", err)
	}
}

// Invariant (DESIGN 8.2 step 6, A8): recovery leaves no run active, settles
// cancelling as cancelled and queued and running as interrupted, and does not
// touch a run that had ended. A second recovery finds nothing.
func TestRecoverRuns(t *testing.T) {
	w := newWorld(t)
	c := w.credential(w.alice, "a")
	active := map[cloud.ImportRunState]cloud.ImportRun{}
	for i, st := range []cloud.ImportRunState{cloud.RunQueued, cloud.RunRunning, cloud.RunCancelling} {
		active[st] = w.runIn(w.alice, w.repos[i], c, st)
	}
	ended := map[cloud.ImportRunState]cloud.ImportRun{}
	for _, st := range []cloud.ImportRunState{cloud.RunCompleted, cloud.RunFailed, cloud.RunInterrupted, cloud.RunCancelled} {
		ended[st] = w.runIn(w.alice, w.repos[3], c, st)
	}
	// An error text of a failed run survives recovery; a running run keeps none.
	w.tick()
	got := must(w, runs.Recover(owner.System()))
	if got.Cancelled != 1 || got.Interrupted != 2 {
		t.Errorf("recovered = %+v", got)
	}
	want := map[cloud.ImportRunState]cloud.ImportRunState{cloud.RunQueued: cloud.RunInterrupted, cloud.RunRunning: cloud.RunInterrupted, cloud.RunCancelling: cloud.RunCancelled}
	for from, to := range want {
		r := w.run(active[from].ID)
		if r.Status != to || !r.FinishedAt.Equal(w.now) || r.Error != "" {
			t.Errorf("%s recovered to %+v, want %s", from, r, to)
		}
	}
	for st, before := range ended {
		if r := w.run(before.ID); r.Status != st || !r.UpdatedAt.Equal(before.UpdatedAt) || r.Error != before.Error {
			t.Errorf("ended %s run was touched: %+v", st, r)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM cloud_import_runs WHERE status IN ('queued', 'running', 'cancelling')`); n != 0 {
		t.Errorf("%d runs are still active", n)
	}
	if again := must(w, runs.Recover(owner.System())); again != (store.Recovered{}) {
		t.Errorf("a second recovery settled %+v", again)
	}
	// Every Repository can start an import again.
	for i := 0; i < 3; i++ {
		must(w, runs.Start(owner.Of(w.alice), store.StartRequest{Repository: w.repos[i], Credential: c.ID}))
	}
}

// Rows of cloud-import-run.md through the store: for every state a run is in,
// the state each operation leaves ("!" refused and unwritten, "=" ignored).
func TestRunCellsThroughTheStore(t *testing.T) {
	states := []cloud.ImportRunState{cloud.RunQueued, cloud.RunRunning, cloud.RunCancelling, cloud.RunCancelled, cloud.RunCompleted, cloud.RunFailed, cloud.RunInterrupted}
	type op struct {
		name string
		run  func(w *world, r cloud.ImportRun) error
		want map[cloud.ImportRunState]string
	}
	sc := func(w *world) owner.Scope { return owner.Of(w.alice) }
	ops := []op{
		{"mark-started", func(w *world, r cloud.ImportRun) error {
			_, e := do(w, runs.MarkStarted(owner.System(), r.ID))
			return e
		},
			map[cloud.ImportRunState]string{"queued": "running", "running": "!", "cancelling": "!", "cancelled": "!", "completed": "!", "failed": "!", "interrupted": "!"}},
		{"finish-ok", func(w *world, r cloud.ImportRun) error {
			_, e := do(w, runs.Finish(owner.System(), r.ID, cloud.FinishOK, ""))
			return e
		},
			map[cloud.ImportRunState]string{"queued": "!", "running": "completed", "cancelling": "!", "cancelled": "!", "completed": "!", "failed": "!", "interrupted": "!"}},
		{"finish-error", func(w *world, r cloud.ImportRun) error {
			_, e := do(w, runs.Finish(owner.System(), r.ID, cloud.FinishError, "e"))
			return e
		},
			map[cloud.ImportRunState]string{"queued": "!", "running": "failed", "cancelling": "!", "cancelled": "!", "completed": "!", "failed": "!", "interrupted": "!"}},
		{"ctx-cancel", func(w *world, r cloud.ImportRun) error {
			_, e := do(w, runs.Finish(owner.System(), r.ID, cloud.FinishCancelled, ""))
			return e
		},
			map[cloud.ImportRunState]string{"queued": "=", "running": "interrupted", "cancelling": "!", "cancelled": "!", "completed": "=", "failed": "=", "interrupted": "="}},
		{"cancel (begin)", func(w *world, r cloud.ImportRun) error { _, e := do(w, runs.BeginCancel(sc(w), r.ID)); return e },
			map[cloud.ImportRunState]string{"queued": "cancelling", "running": "cancelling", "cancelling": "=", "cancelled": "=", "completed": "!", "failed": "!", "interrupted": "!"}},
		{"cancel (finalize)", func(w *world, r cloud.ImportRun) error { _, e := do(w, runs.FinalizeCancel(sc(w), r.ID)); return e },
			map[cloud.ImportRunState]string{"queued": "cancelled", "running": "cancelled", "cancelling": "cancelled", "cancelled": "=", "completed": "!", "failed": "!", "interrupted": "!"}},
		{"startup-recovery", func(w *world, r cloud.ImportRun) error { _, e := do(w, runs.Recover(owner.System())); return e },
			map[cloud.ImportRunState]string{"queued": "interrupted", "running": "interrupted", "cancelling": "cancelled", "cancelled": "=", "completed": "=", "failed": "=", "interrupted": "="}},
	}
	for _, o := range ops {
		for _, from := range states {
			w := newWorld(t)
			c := w.credential(w.alice, "a")
			r := w.runIn(w.alice, w.r1, c, from)
			w.tick()
			err := o.run(w, r)
			after := w.run(r.ID)
			switch want := o.want[from]; want {
			case "!":
				if !refusal(err) || after.Status != from || !after.UpdatedAt.Equal(r.UpdatedAt) {
					t.Errorf("%s from %s: want a refusal, got %v (status %s)", o.name, from, err, after.Status)
				}
			case "=":
				if err != nil || after.Status != from || !after.UpdatedAt.Equal(r.UpdatedAt) {
					t.Errorf("%s from %s: want no change, got %v (status %s)", o.name, from, err, after.Status)
				}
			default:
				if err != nil || string(after.Status) != want {
					t.Errorf("%s from %s: got %v, status %s, want %s", o.name, from, err, after.Status, want)
				}
			}
		}
	}
}

// The cancel and resume cells of every existing run refuse first a caller who
// does not own it (amendment 526): the cell's refusal, ErrAccessDenied and not
// ErrNotCancellable or ErrNotResumable, nothing written and no run added. An
// administrator's scope is let through to the cell.
func TestCancelAndResumeRefuseAnotherOwnerFirst(t *testing.T) {
	states := []cloud.ImportRunState{cloud.RunQueued, cloud.RunRunning, cloud.RunCancelling, cloud.RunCancelled, cloud.RunCompleted, cloud.RunFailed, cloud.RunInterrupted}
	ops := map[string]func(w *world, sc owner.Scope, r cloud.ImportRun) error{
		"cancel (begin)": func(w *world, sc owner.Scope, r cloud.ImportRun) error {
			_, e := do(w, runs.BeginCancel(sc, r.ID))
			return e
		},
		"cancel (finalize)": func(w *world, sc owner.Scope, r cloud.ImportRun) error {
			_, e := do(w, runs.FinalizeCancel(sc, r.ID))
			return e
		},
		"resume": func(w *world, sc owner.Scope, r cloud.ImportRun) error {
			_, e := do(w, runs.Resume(sc, r.ID, id.ID{}, nil))
			return e
		},
	}
	for name, op := range ops {
		for _, from := range states {
			w := newWorld(t)
			c := w.credential(w.alice, "a")
			r := w.runIn(w.alice, w.r1, c, from)
			w.tick()
			err := op(w, owner.Of(w.bob), r)
			after := w.run(r.ID)
			if !errors.Is(err, cloud.ErrAccessDenied) || !refusal(err) || errors.Is(err, cloud.ErrNotCancellable) || errors.Is(err, cloud.ErrNotResumable) ||
				after.Status != from || !after.UpdatedAt.Equal(r.UpdatedAt) {
				t.Errorf("%s from %s by another user: %v (status %s)", name, from, err, after.Status)
			}
			if n := len(allRuns(w)); n != 1 {
				t.Errorf("%s from %s by another user: %d runs", name, from, n)
			}
			if err := op(w, owner.Everyone(), r); errors.Is(err, cloud.ErrAccessDenied) {
				t.Errorf("%s from %s by an administrator: %v", name, from, err)
			}
		}
	}
}

// Invariants (DESIGN 5.3): over any sequence of operations, every change of a
// run's status is an outcome of the cell for the event raised, a refused
// operation writes nothing, and a Repository never has two active runs.
func TestRunStatusFollowsTheTable(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5))
	type step struct {
		ev  cloud.ImportRunEvent
		run func(w *world, c cloud.Credential, last id.ID) error
	}
	sc := func(w *world) owner.Scope { return owner.Of(w.alice) }
	steps := []step{
		{cloud.RunOnStart, func(w *world, c cloud.Credential, _ id.ID) error {
			_, e := do(w, runs.Start(sc(w), store.StartRequest{Repository: w.r1, Credential: c.ID}))
			return e
		}},
		{cloud.RunOnMarkStarted, func(w *world, _ cloud.Credential, l id.ID) error {
			_, e := do(w, runs.MarkStarted(owner.System(), l))
			return e
		}},
		{cloud.RunOnFinishOk, func(w *world, _ cloud.Credential, l id.ID) error {
			_, e := do(w, runs.Finish(owner.System(), l, cloud.FinishOK, ""))
			return e
		}},
		{cloud.RunOnFinishError, func(w *world, _ cloud.Credential, l id.ID) error {
			_, e := do(w, runs.Finish(owner.System(), l, cloud.FinishError, "x"))
			return e
		}},
		{cloud.RunOnCtxCancel, func(w *world, _ cloud.Credential, l id.ID) error {
			_, e := do(w, runs.Finish(owner.System(), l, cloud.FinishCancelled, ""))
			return e
		}},
		{cloud.RunOnCancel, func(w *world, _ cloud.Credential, l id.ID) error { _, e := do(w, runs.BeginCancel(sc(w), l)); return e }},
		{cloud.RunOnCancel, func(w *world, _ cloud.Credential, l id.ID) error {
			_, e := do(w, runs.FinalizeCancel(sc(w), l))
			return e
		}},
		{cloud.RunOnResume, func(w *world, _ cloud.Credential, l id.ID) error {
			_, e := do(w, runs.Resume(sc(w), l, id.ID{}, nil))
			return e
		}},
		{cloud.RunOnStartupRecovery, func(w *world, _ cloud.Credential, _ id.ID) error {
			_, e := do(w, runs.Recover(owner.System()))
			return e
		}},
	}
	for seed := 0; seed < 8; seed++ {
		w := newWorld(t)
		c := w.credential(w.alice, "a")
		w.bind(w.alice, w.r1, c, nil)
		var last id.ID
		for i := 0; i < 60; i++ {
			s := steps[rng.IntN(len(steps))]
			if last.IsZero() && s.ev != cloud.RunOnStart {
				continue
			}
			snap := map[id.ID]cloud.ImportRun{}
			for _, r := range allRuns(w) {
				snap[r.ID] = r
			}
			w.tick()
			err := s.run(w, c, last)
			after := allRuns(w)
			active := 0
			for _, r := range after {
				if r.Status.Active() {
					active++
				}
				before, existed := snap[r.ID]
				if !existed {
					if s.ev != cloud.RunOnStart && s.ev != cloud.RunOnResume {
						t.Fatalf("seed %d step %d (%s) created a run", seed, i, s.ev)
					}
					if r.Status != cloud.RunQueued {
						t.Fatalf("a new run is %s", r.Status)
					}
					last = r.ID
					continue
				}
				if r.Status == before.Status {
					if err != nil && !r.UpdatedAt.Equal(before.UpdatedAt) && s.ev != cloud.RunOnStartupRecovery {
						t.Fatalf("seed %d step %d (%s): refused with %v but run %s was written", seed, i, s.ev, err, r.ID)
					}
					continue
				}
				outs, _ := cloud.ImportRunTable.Step(before.Status, s.ev)
				ok := false
				for _, o := range outs {
					ok = ok || (o.Kind == table.To && o.State == r.Status)
				}
				if !ok {
					t.Fatalf("seed %d step %d: %s x %s led to %s, which is not an outcome of the cell", seed, i, before.Status, s.ev, r.Status)
				}
			}
			if active > 1 {
				t.Fatalf("seed %d step %d: %d runs of one Repository are active", seed, i, active)
			}
		}
	}
}

func allRuns(w *world) []cloud.ImportRun {
	w.t.Helper()
	var out []cloud.ImportRun
	for _, rid := range view(w, db.Read[[]id.ID](func(q db.Query) ([]id.ID, error) {
		rows := q.Rows(`SELECT run_id FROM cloud_import_runs ORDER BY created_at, run_id`)
		defer func() { _ = rows.Close() }()
		var ids []id.ID
		for rows.Next() {
			var s string
			if err := rows.Scan(&s); err != nil {
				return nil, err
			}
			i, err := id.Parse(s)
			if err != nil {
				return nil, err
			}
			ids = append(ids, i)
		}
		return ids, rows.Err()
	})) {
		out = append(out, w.run(rid))
	}
	return out
}
