package cloud

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/kernel/table"
)

var allRunStates = ImportRunTable.States()

func TestDecideStartOrder(t *testing.T) {
	ok := StartFacts{BindingFound: true, BindingEnabled: true, Seen: true, Credential: CredConnected}
	if to, err := DecideStart(ok); err != nil || to != RunQueued {
		t.Fatalf("start = %v, %v", to, err)
	}
	cases := []struct {
		name string
		edit func(*StartFacts)
		want error
	}{
		{"no binding", func(f *StartFacts) { f.BindingFound = false }, ErrNoBinding},
		{"disabled", func(f *StartFacts) { f.BindingEnabled = false }, ErrBindingDisabled},
		{"owner", func(f *StartFacts) { f.Seen = false }, ErrAccessDenied},
		{"credential gone", func(f *StartFacts) { f.Credential = CredAbsent }, ErrNotFound},
		{"not connected", func(f *StartFacts) { f.Credential = CredError }, ErrNotConnected},
		{"pending", func(f *StartFacts) { f.Credential = CredPendingChallenge }, ErrNotConnected},
		{"queued", func(f *StartFacts) { f.Active = RunQueued }, ErrImportRunning},
		{"running", func(f *StartFacts) { f.Active = RunRunning }, ErrImportRunning},
		{"cancelling", func(f *StartFacts) { f.Active = RunCancelling }, ErrImportRunning},
	}
	for _, c := range cases {
		f := ok
		c.edit(&f)
		if to, err := DecideStart(f); !errors.Is(err, c.want) || to != RunAbsent {
			t.Errorf("%s: %v, %v", c.name, to, err)
		}
	}
	// The old order: a missing binding is reported before anything else.
	if _, err := DecideStart(StartFacts{}); !errors.Is(err, ErrNoBinding) {
		t.Errorf("empty facts: %v", err)
	}
	// Every fault at once reports the first of the old order, and an
	// active run is reported only when everything before it holds.
	all := StartFacts{BindingFound: true, BindingEnabled: false, Seen: false, Credential: CredError, Active: RunRunning}
	for _, step := range []struct {
		want error
		fix  func(*StartFacts)
	}{
		{ErrBindingDisabled, func(f *StartFacts) { f.BindingEnabled = true }},
		{ErrAccessDenied, func(f *StartFacts) { f.Seen = true }},
		{ErrNotConnected, func(f *StartFacts) { f.Credential = CredConnected }},
		{ErrImportRunning, nil},
	} {
		to, err := DecideStart(all)
		if !errors.Is(err, step.want) || to != RunAbsent {
			t.Fatalf("facts %+v: %v, %v, want %v", all, to, err, step.want)
		}
		if step.fix != nil {
			step.fix(&all)
		}
	}
	all.Active = ""
	if to, err := DecideStart(all); err != nil || to != RunQueued {
		t.Errorf("with every fault fixed: %v, %v", to, err)
	}
	// The single-flight is Absent x start's refusal, the insert's fence; the
	// active run's own row is not stepped (amendment 526).
	for _, active := range ActiveRunStates {
		f := ok
		f.Active = active
		_, err := DecideStart(f)
		var r *table.Refusal
		if !errors.As(err, &r) || r.State != string(RunAbsent) || r.Event != string(RunOnStart) {
			t.Errorf("single-flight on %s is not Absent x start's refusal: %v", active, err)
		}
	}
	// A state that holds no Repository is not an active run.
	for _, ended := range []ImportRunState{RunCancelled, RunCompleted, RunFailed, RunInterrupted, RunAbsent} {
		f := ok
		f.Active = ended
		if _, err := DecideStart(f); !errors.Is(err, ErrInvalid) {
			t.Errorf("active %s: %v", ended, err)
		}
	}
	// A run that has ended does not hold the Repository.
	for _, ended := range []ImportRunState{RunCancelled, RunCompleted, RunFailed, RunInterrupted} {
		if ended.Active() {
			t.Errorf("%s holds the Repository", ended)
		}
	}
}

func TestDecideMarkStarted(t *testing.T) {
	for _, from := range allRunStates {
		to, err := DecideMarkStarted(from)
		if from == RunQueued {
			if err != nil || to != RunRunning {
				t.Errorf("mark-started from queued: %v, %v", to, err)
			}
		} else if !refused(err) || to != from {
			t.Errorf("mark-started from %s: %v, %v", from, to, err)
		}
	}
}

// Rows of cloud-import-run.md, columns finish-ok, finish-error, ctx-cancel:
// the state written ("" refused, "=" ignored).
func TestDecideFinish(t *testing.T) {
	want := map[ImportRunState][3]string{
		RunAbsent:      {"", "", "="},
		RunQueued:      {"", "", "="},
		RunRunning:     {"completed", "failed", "interrupted"},
		RunCancelling:  {"", "", ""},
		RunCancelled:   {"", "", ""},
		RunCompleted:   {"", "", "="},
		RunFailed:      {"", "", "="},
		RunInterrupted: {"", "", "="},
	}
	for from, row := range want {
		for i, f := range []Finish{FinishOK, FinishError, FinishCancelled} {
			to, changed, err := DecideFinish(from, f)
			switch row[i] {
			case "":
				if !refused(err) || changed || to != from {
					t.Errorf("%s x %v: %v, %v, %v", from, f.Event(), to, changed, err)
				}
			case "=":
				if err != nil || changed || to != from {
					t.Errorf("%s x %v: %v, %v, %v", from, f.Event(), to, changed, err)
				}
			default:
				if err != nil || !changed || string(to) != row[i] {
					t.Errorf("%s x %v: %v, %v, %v", from, f.Event(), to, changed, err)
				}
			}
		}
	}
	if _, _, err := DecideFinish(RunRunning, 0); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown finish: %v", err)
	}
}

func TestDecideCancel(t *testing.T) {
	type w struct{ begin, finalize string } // "" refused, "=" unchanged
	want := map[ImportRunState]w{
		RunAbsent:      {"", ""},
		RunQueued:      {"cancelling", "cancelled"},
		RunRunning:     {"cancelling", "cancelled"},
		RunCancelling:  {"=", "cancelled"},
		RunCancelled:   {"=", "="},
		RunCompleted:   {"", ""},
		RunFailed:      {"", ""},
		RunInterrupted: {"", ""},
	}
	for from, c := range want {
		for i, f := range []func(ImportRunState, bool) (ImportRunState, bool, error){DecideBeginCancel, DecideFinalizeCancel} {
			exp := []string{c.begin, c.finalize}[i]
			to, changed, err := f(from, true)
			switch exp {
			case "":
				if !errors.Is(err, ErrNotCancellable) || errors.Is(err, ErrAccessDenied) || changed || to != from {
					t.Errorf("%s cancel %d: %v, %v, %v", from, i, to, changed, err)
				}
			case "=":
				if err != nil || changed || to != from {
					t.Errorf("%s cancel %d: %v, %v, %v", from, i, to, changed, err)
				}
			default:
				if err != nil || !changed || string(to) != exp {
					t.Errorf("%s cancel %d: %v, %v, %v", from, i, to, changed, err)
				}
			}
		}
	}
}

func TestDecideResume(t *testing.T) {
	for _, from := range allRunStates {
		err := DecideResume(from, true)
		if from == RunInterrupted || from == RunFailed || from == RunCancelled {
			if err != nil {
				t.Errorf("resume %s: %v", from, err)
			}
		} else if from == RunAbsent {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("resume absent: %v", err)
			}
		} else if !errors.Is(err, ErrNotResumable) || errors.Is(err, ErrAccessDenied) || !refused(err) {
			t.Errorf("resume %s: %v", from, err)
		}
	}
}

// Invariant (DESIGN 8.2 step 6, A8): recovery leaves no run active, and
// leaves every run that was not active as it was.
func TestRecoveryLeavesNothingActive(t *testing.T) {
	for _, from := range allRunStates {
		to, err := DecideRecovery(from)
		if err != nil {
			t.Fatalf("recovery from %s: %v", from, err)
		}
		if to.Active() {
			t.Errorf("recovery from %s leaves %s active", from, to)
		}
		if !from.Active() && to != from {
			t.Errorf("recovery moved %s to %s", from, to)
		}
	}
	for from, want := range map[ImportRunState]ImportRunState{RunQueued: RunInterrupted, RunRunning: RunInterrupted, RunCancelling: RunCancelled} {
		if to, _ := DecideRecovery(from); to != want {
			t.Errorf("recovery %s = %s, want %s", from, to, want)
		}
	}
}

// Invariant: a terminal run is final for finish, cancel and mark-started; only
// resume reads it, and resume changes no row (it adds one).
func TestTerminalRunsAreFinal(t *testing.T) {
	for _, from := range []ImportRunState{RunCompleted, RunFailed, RunInterrupted, RunCancelled} {
		for _, ev := range ImportRunTable.Events() {
			if ev == RunOnRepositoryDelete {
				continue // the cascade removes the row: Absent
			}
			outs, _ := ImportRunTable.Step(from, ev)
			for _, o := range outs {
				if o.State != from && o.Kind == 1 {
					t.Errorf("%s x %s leads to %s", from, ev, o.State)
				}
			}
		}
	}
}

// Cell by cell (amendment 526): every existing row of cancel and resume
// refuses a caller who does not own the run, first, with the cell's refusal
// wrapped in ErrAccessDenied and neither ErrNotCancellable nor
// ErrNotResumable; Absent has no owner and answers as it does for the owner.
func TestOwnerRefusalIsFirstInCancelAndResume(t *testing.T) {
	decides := map[string]func(from ImportRunState, owns bool) (ImportRunState, error){
		"begin-cancel": func(from ImportRunState, owns bool) (ImportRunState, error) {
			to, _, err := DecideBeginCancel(from, owns)
			return to, err
		},
		"finalize-cancel": func(from ImportRunState, owns bool) (ImportRunState, error) {
			to, _, err := DecideFinalizeCancel(from, owns)
			return to, err
		},
		"resume": func(from ImportRunState, owns bool) (ImportRunState, error) { return from, DecideResume(from, owns) },
	}
	for name, decide := range decides {
		for _, from := range allRunStates {
			to, err := decide(from, false)
			ownTo, ownErr := decide(from, true)
			if from == RunAbsent {
				if to != ownTo || (err == nil) != (ownErr == nil) || errors.Is(err, ErrAccessDenied) {
					t.Errorf("%s %s for another user: %v, %v; for the owner: %v, %v", name, from, to, err, ownTo, ownErr)
				}
				continue
			}
			if to != from || !errors.Is(err, ErrAccessDenied) || !refused(err) ||
				errors.Is(err, ErrNotCancellable) || errors.Is(err, ErrNotResumable) {
				t.Errorf("%s %s for another user: %v, %v", name, from, to, err)
			}
			if errors.Is(ownErr, ErrAccessDenied) {
				t.Errorf("%s %s refuses the owner: %v", name, from, ownErr)
			}
		}
	}
	// The goroutine's own events name no owner refusal.
	for _, ev := range []ImportRunEvent{RunOnMarkStarted, RunOnStartupRecovery, RunOnStart} {
		if err := ownerRefusal(ImportRunTable, RunAbsent, RunQueued, ev, false, runOwnerRefusal); !errors.Is(err, ErrTarget) || errors.Is(err, ErrAccessDenied) {
			t.Errorf("queued x %s: %v", ev, err)
		}
	}
}
