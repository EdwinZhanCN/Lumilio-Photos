package event

import (
	"errors"
	"math/rand/v2"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

var t0 = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// INV-21: the one predicate; audio is never eligible.
func TestEligible(t *testing.T) {
	for k, want := range map[asset.MediaKind]bool{
		asset.KindPhoto: true, asset.KindVideo: true, asset.KindLivePhoto: true, asset.KindAudio: false, "": false, "other": false,
	} {
		if got := Eligible(k); got != want {
			t.Errorf("Eligible(%q) = %v", k, got)
		}
	}
}

// Invariant (INV-24): a membership is accepted on an active event only.
func TestDecideMembership(t *testing.T) {
	if err := DecideMembership(StatusActive); err != nil {
		t.Errorf("active: %v", err)
	}
	if err := DecideMembership(StatusAbsent); !errors.Is(err, ErrNotFound) {
		t.Errorf("absent: %v", err)
	}
	for _, s := range []StatusState{StatusRedirected, StatusRetired} {
		err := DecideMembership(s)
		if !errors.Is(err, ErrInactiveTarget) || !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v", s, err)
		}
	}
	if err := DecideMembership("bogus"); !errors.Is(err, ErrInvalid) {
		t.Errorf("bogus: %v", err)
	}
}

// Invariant (INV-24): a cover is a member of an active event; an event that
// is not active has none.
func TestDecideCover(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	members := map[id.ID]bool{a: true}
	for _, s := range []StatusState{StatusActive, StatusRedirected, StatusRetired} {
		if err := DecideCover(s, id.ID{}, members); err != nil {
			t.Errorf("%s no cover: %v", s, err)
		}
	}
	if err := DecideCover(StatusActive, a, members); err != nil {
		t.Errorf("member cover: %v", err)
	}
	if err := DecideCover(StatusActive, b, members); !errors.Is(err, ErrCoverNotMember) {
		t.Errorf("non-member cover: %v", err)
	}
	for _, s := range []StatusState{StatusRedirected, StatusRetired} {
		if err := DecideCover(s, a, members); !errors.Is(err, ErrNotEmpty) {
			t.Errorf("%s cover: %v", s, err)
		}
	}
}

func TestDecideLeaveActive(t *testing.T) {
	for _, c := range []struct {
		members int
		cover   bool
		ok      bool
	}{{0, false, true}, {1, false, false}, {0, true, false}, {3, true, false}} {
		if err := DecideLeaveActive(c.members, c.cover); (err == nil) != c.ok {
			t.Errorf("members %d cover %v: %v", c.members, c.cover, err)
		}
	}
}

func end(n uint64, owner_ owner.UserID, s StatusState) RedirectEnd {
	return RedirectEnd{Event: id.Nth(n), Owner: owner_, Status: s}
}

// Invariant (INV-24): a redirect is direct, acyclic and of one owner. A chain
// is refused whichever end would make it.
func TestDecideRedirect(t *testing.T) {
	old, to := end(1, 7, StatusRedirected), end(2, 7, StatusActive)
	if err := DecideRedirect(old, to); err != nil {
		t.Fatalf("a plain redirect: %v", err)
	}
	bad := map[string][2]RedirectEnd{
		"same event":            {old, {Event: old.Event, Owner: 7, Status: StatusActive}},
		"zero":                  {{}, to},
		"other owner":           {old, end(2, 8, StatusActive)},
		"source not redirected": {end(1, 7, StatusActive), to},
		"source retired":        {end(1, 7, StatusRetired), to},
		"target redirected":     {old, end(2, 7, StatusRedirected)},
		"target retired":        {old, end(2, 7, StatusRetired)},
		"absent source":         {end(1, 7, StatusAbsent), to},
		"absent target":         {old, end(2, 7, StatusAbsent)},
	}
	chain := to
	chain.Redirected = true
	bad["chain"] = [2]RedirectEnd{old, chain}
	for name, p := range bad {
		if err := DecideRedirect(p[0], p[1]); !errors.Is(err, ErrRedirect) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Property (INV-24): over any set of redirect rows built only by accepted
// DecideRedirect calls, a row is never re-pointed, its target is active and
// not itself a redirect source when the row is written, and no row is a cycle.
func TestRedirectsStayDirect(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for round := 0; round < 200; round++ {
		const n = 8
		status := make([]StatusState, n)
		for i := range status {
			status[i] = StatusActive
		}
		redirect := map[int]int{} // old -> new
		written := map[int]int{}
		for step := 0; step < 30; step++ {
			a, b := rng.IntN(n), rng.IntN(n)
			// The store makes `a` redirected, then writes the row.
			if status[a] != StatusActive {
				continue
			}
			status[a] = StatusRedirected
			ends := func(i int) RedirectEnd {
				e := RedirectEnd{Event: id.Nth(uint64(i + 1)), Owner: 1, Status: status[i]}
				_, e.Redirected = redirect[i]
				return e
			}
			if err := DecideRedirect(ends(a), ends(b)); err != nil {
				status[a] = StatusActive // the store rolled the transaction back
				continue
			}
			if _, was := redirect[b]; was || status[b] != StatusActive {
				t.Fatalf("round %d: row %d -> %d accepted onto a non-direct target", round, a, b)
			}
			redirect[a] = b
			written[a] = b
		}
		for o, to := range redirect {
			if written[o] != to {
				t.Fatalf("round %d: row %d re-pointed", round, o)
			}
			if o == to {
				t.Fatalf("round %d: row %d is a cycle", round, o)
			}
		}
	}
}

func TestPauseDecisions(t *testing.T) {
	if got := PauseOf(false, false); got != PauseUninitialized {
		t.Errorf("PauseOf(false) = %s", got)
	}
	if PauseOf(true, true) != PausePaused || PauseOf(true, false) != PauseEnabled {
		t.Error("PauseOf with a row")
	}
	for _, from := range []PauseState{PauseUninitialized, PauseEnabled, PausePaused} {
		if to, err := DecideSetPaused(from, true); err != nil || to != PausePaused {
			t.Errorf("pause from %s: %s %v", from, to, err)
		}
		if to, err := DecideSetPaused(from, false); err != nil || to != PauseEnabled {
			t.Errorf("unpause from %s: %s %v", from, to, err)
		}
		if to, err := DecideFactChanged(from); err != nil || (from == PauseUninitialized && to != PauseEnabled) || (from != PauseUninitialized && to != from) {
			t.Errorf("fact-changed from %s: %s %v", from, to, err)
		}
	}
	if to, err := DecideFactChanged(PausePaused); err != nil || to != PausePaused {
		t.Errorf("fact-changed keeps the flag: %s %v", to, err)
	}
	if to, err := DecideInit(PausePaused, PauseOnInitByRequest); err != nil || to != PausePaused {
		t.Errorf("init keeps the flag: %s %v", to, err)
	}
	if to, err := DecidePublishAttempt(PauseUninitialized); err != nil || to != PauseEnabled {
		t.Errorf("publish creates the row: %s %v", to, err)
	}
	if _, err := DecidePublishAttempt(PausePaused); !errors.Is(err, ErrPaused) || !Refused(err) {
		t.Errorf("paused publish: %v", err)
	}
	if _, err := DecideInit(PauseEnabled, PauseOnPause); !errors.Is(err, ErrInvalid) {
		t.Errorf("init with a pause event: %v", err)
	}
	// Restart (InitializeBackfill) inserts a missing row and leaves one that
	// exists as it is, the flag included.
	for from, want := range map[PauseState]PauseState{
		PauseUninitialized: PauseEnabled, PauseEnabled: PauseEnabled, PausePaused: PausePaused,
	} {
		if to, err := DecidePauseRestart(from); err != nil || to != want {
			t.Errorf("restart from %s: %s %v, want %s", from, to, err, want)
		}
	}
}

// INV-22: a publish prepared at an older revision is refused.
func TestDecidePublishRevision(t *testing.T) {
	if got, err := DecidePublishRevision(5, 0); err != nil || got != 5 {
		t.Errorf("current: %d %v", got, err)
	}
	if got, err := DecidePublishRevision(5, 5); err != nil || got != 5 {
		t.Errorf("match: %d %v", got, err)
	}
	for _, exp := range []uint64{1, 4, 6} {
		if _, err := DecidePublishRevision(5, exp); !errors.Is(err, ErrStaleRevision) {
			t.Errorf("expected %d: %v", exp, err)
		}
	}
}

func TestResumeNeedsRun(t *testing.T) {
	if !ResumeNeedsRun(OwnerState{SourceRevision: 2, PublishedRevision: 1}, 0) {
		t.Error("pending and no run")
	}
	if ResumeNeedsRun(OwnerState{SourceRevision: 2, PublishedRevision: 1}, 1) {
		t.Error("an active run is reused")
	}
	if ResumeNeedsRun(OwnerState{SourceRevision: 2, PublishedRevision: 2}, 0) {
		t.Error("nothing pending")
	}
}

func row(source, version, applied uint64, term string) *Pipeline {
	return &Pipeline{Source: source, Version: version, Applied: applied, Priority: PriorityBackground, TerminalError: term, UpdatedAt: t0}
}

func TestPipelineOf(t *testing.T) {
	for _, c := range []struct {
		p    *Pipeline
		want PipelineState
	}{
		{nil, PipeAbsent}, {row(2, 1, 0, ""), PipePending}, {row(2, 1, 2, ""), PipeApplied},
		{row(2, 1, 1, "boom"), PipeTerminalFailed}, {row(2, 1, 2, "stale error"), PipeApplied},
	} {
		if got := PipelineOf(c.p); got != c.want {
			t.Errorf("%+v: %s, want %s", c.p, got, c.want)
		}
	}
}

// The upsert of a projection request, cell by cell with the arithmetic of
// work/pipeline/catalog.go:160.
func TestRequest(t *testing.T) {
	now := t0.Add(time.Hour)
	// Absent: a first row at version 1, applied 0, the request's priority.
	got, st, err := Request(nil, PipeOnFactChanged, 3, now)
	if err != nil || st != PipePending || got.Source != 3 || got.Version != 1 || got.Applied != 0 || got.Priority != PriorityBackground {
		t.Errorf("absent: %+v %s %v", got, st, err)
	}
	// Pending: the larger source, the next version, the more urgent priority.
	prev := row(5, 4, 1, "")
	prev.Priority = PriorityMaintenance
	prev.Cursor = "c"
	got, st, err = Request(prev, PipeOnFactChanged, 3, now)
	if err != nil || st != PipePending || got.Source != 5 || got.Version != 5 || got.Priority != PriorityBackground || got.Cursor != "c" || got.Applied != 1 {
		t.Errorf("pending: %+v %s %v", got, st, err)
	}
	// A forced request restarts the projection at interactive priority.
	got, st, err = Request(row(5, 4, 5, ""), PipeOnRebuildRequested, 5, now)
	if err != nil || st != PipePending || got.Applied != 0 || got.Cursor != "" || got.Priority != PriorityInteractive {
		t.Errorf("rebuild: %+v %s %v", got, st, err)
	}
	// Applied: the priority is the request's, not the older one's.
	appl := row(5, 4, 5, "")
	appl.Priority = PriorityInteractive
	got, _, err = Request(appl, PipeOnFactChanged, 6, now)
	if err != nil || got.Priority != PriorityBackground || got.Source != 6 {
		t.Errorf("applied then changed: %+v %v", got, err)
	}
	// G7: an unforced resume at an old revision stays applied and still
	// rewrites the row.
	got, st, err = Request(row(5, 4, 5, ""), PipeOnResumeUnpaused, 3, now)
	if err != nil || st != PipeApplied || got.Source != 5 || got.Version != 5 {
		t.Errorf("G7: %+v %s %v", got, st, err)
	}
	// Fact-changed from applied at a revision that is not newer is not in the
	// table's cell (applied x fact-changed -> pending): it goes through take.
	if _, _, err := Request(row(5, 4, 5, ""), PipeOnFactChanged, 3, now); err == nil {
		t.Error("fact-changed from applied at an old revision was accepted")
	}
	// A terminal failure is cleared by a retry or by a new fact.
	for _, ev := range []PipelineEvent{PipeOnRetryFailed, PipeOnFactChanged, PipeOnRebuildRequested, PipeOnResumeUnpaused} {
		got, st, err = Request(row(5, 4, 1, "boom"), ev, 5, now)
		if err != nil || st != PipePending || got.TerminalError != "" {
			t.Errorf("%s of a terminal-failed row: %+v %s %v", ev, got, st, err)
		}
	}
	// Invalid requests write nothing.
	if _, _, err := Request(nil, PipeOnFactChanged, 0, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("source 0: %v", err)
	}
	if _, _, err := Request(nil, PipeOnSchedulerPass, 1, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("not a request: %v", err)
	}
}

// Invariant: after any request, the row is never applied beyond its source
// (the CHECK of the column), the version only grows, and the source only grows.
func TestRequestProperty(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	evs := []PipelineEvent{PipeOnFactChanged, PipeOnRebuildRequested, PipeOnResumeUnpaused, PipeOnRetryFailed}
	for round := 0; round < 100; round++ {
		var p *Pipeline
		for step := 0; step < 40; step++ {
			ev := evs[rng.IntN(len(evs))]
			src := uint64(1 + rng.IntN(10))
			if ev == PipeOnRetryFailed && PipelineOf(p) != PipeTerminalFailed {
				continue // the cell refuses: no row has a terminal error
			}
			if ev == PipeOnFactChanged && PipelineOf(p) == PipeApplied {
				src = p.Source + 1 // a fact moves the revision on (INV-22)
			}
			next, _, err := Request(p, ev, src, t0)
			if err != nil {
				t.Fatalf("%s from %s: %v", ev, PipelineOf(p), err)
			}
			if next.Applied > next.Source {
				t.Fatalf("applied %d beyond source %d", next.Applied, next.Source)
			}
			if p != nil && (next.Version != p.Version+1 || next.Source < p.Source) {
				t.Fatalf("version or source went back: %+v -> %+v", p, next)
			}
			p = &next
			// Sometimes the projection commits or fails.
			switch rng.IntN(4) {
			case 0:
				if out, _, err := DecideCommit(p, p.Source, p.Version); err == nil && out == CommitApplied {
					p.Applied, p.Cursor, p.TerminalError = p.Source, "", ""
				}
			case 1:
				if _, write, err := DecideTerminalFailure(p, p.Source, p.Version, "x"); err == nil && write {
					p.TerminalError = "x"
				}
			}
		}
	}
}

func TestDecideCommit(t *testing.T) {
	for _, c := range []struct {
		name     string
		p        *Pipeline
		src, ver uint64
		out      CommitOutcome
		state    PipelineState
	}{
		{"absent", nil, 1, 1, CommitStale, PipeAbsent},
		{"pending match", row(3, 2, 1, ""), 3, 2, CommitApplied, PipeApplied},
		{"pending newer source", row(4, 2, 1, ""), 3, 2, CommitStale, PipePending},
		{"pending newer version", row(3, 3, 1, ""), 3, 2, CommitStale, PipePending},
		{"applied match", row(3, 2, 3, ""), 3, 2, CommitDuplicate, PipeApplied},
		{"applied mismatch", row(3, 2, 3, ""), 2, 2, CommitStale, PipeApplied},
		{"terminal match", row(3, 2, 1, "boom"), 3, 2, CommitApplied, PipeApplied},
		{"terminal mismatch", row(3, 2, 1, "boom"), 3, 1, CommitStale, PipeTerminalFailed},
	} {
		out, st, err := DecideCommit(c.p, c.src, c.ver)
		if err != nil || out != c.out || st != c.state {
			t.Errorf("%s: %s %s %v, want %s %s", c.name, out, st, err, c.out, c.state)
		}
	}
}

func TestDecideTerminalFailure(t *testing.T) {
	for _, c := range []struct {
		name  string
		p     *Pipeline
		src   uint64
		ver   uint64
		want  PipelineState
		write bool
		ok    bool
	}{
		{"absent", nil, 1, 1, PipeAbsent, false, false},
		{"pending", row(3, 2, 1, ""), 3, 2, PipeTerminalFailed, true, true},
		{"pending, source moved", row(4, 2, 1, ""), 3, 2, PipePending, false, true},
		{"pending, version moved", row(3, 3, 1, ""), 3, 2, PipePending, false, true},
		{"failed again", row(3, 2, 1, "old"), 3, 2, PipeTerminalFailed, true, true},
		{"failed, source moved", row(4, 2, 1, "old"), 3, 2, PipeTerminalFailed, false, true},
		{"failed, version moved", row(3, 3, 1, "old"), 3, 2, PipeTerminalFailed, false, true},
		{"applied", row(3, 2, 3, ""), 3, 2, PipeApplied, false, false},
		{"applied, moved", row(4, 2, 4, ""), 3, 2, PipeApplied, false, false},
	} {
		got, write, err := DecideTerminalFailure(c.p, c.src, c.ver, "boom")
		if (err == nil) != c.ok || got != c.want || write != c.write {
			t.Errorf("%s: %s write=%v %v, want %s write=%v ok=%v", c.name, got, write, err, c.want, c.write, c.ok)
		}
		if err != nil {
			if !Refused(err) {
				t.Errorf("%s: %v is not the cell's refusal", c.name, err)
			}
			continue
		}
		outs, _ := PipelineTable.Step(PipelineOf(c.p), PipeOnTerminalFailure)
		found := false
		for _, o := range outs {
			found = found || (o.Kind == table.To && o.State == got)
		}
		if !found {
			t.Errorf("%s: %s is not among the cell's outcomes", c.name, got)
		}
	}
	if _, write, err := DecideTerminalFailure(row(3, 2, 1, ""), 3, 2, ""); !errors.Is(err, ErrInvalid) || write {
		t.Errorf("no message: %v %v", write, err)
	}
}

func TestDue(t *testing.T) {
	if !row(2, 1, 0, "").Due() || row(2, 1, 2, "").Due() || row(2, 1, 0, "x").Due() {
		t.Error("only a pending row is due")
	}
}

func TestRebuildRuns(t *testing.T) {
	for _, ev := range []RebuildRunEvent{RunOnRequestRebuild, RunOnResumeUnpaused} {
		if st, ins, err := DecideRequestRebuild(ev, RunAbsent); err != nil || !ins || st != RunQueued {
			t.Errorf("%s with none: %s %v %v", ev, st, ins, err)
		}
		for _, active := range []RebuildRunState{RunQueued, RunRunning} {
			if st, ins, err := DecideRequestRebuild(ev, active); err != nil || ins || st != active {
				t.Errorf("%s with %s: %s %v %v", ev, active, st, ins, err)
			}
		}
	}
	if _, _, err := DecideRequestRebuild(RunOnRestart, RunAbsent); !errors.Is(err, ErrInvalid) {
		t.Errorf("not a request: %v", err)
	}
	for _, from := range []RebuildRunState{RunQueued, RunRunning} {
		if to, err := DecidePublishSuccess(from, 3, 3); err != nil || to != RunSucceeded {
			t.Errorf("%s: %s %v", from, to, err)
		}
		if _, err := DecidePublishSuccess(from, 4, 3); !errors.Is(err, ErrStaleRevision) {
			t.Errorf("%s beyond: %v", from, err)
		}
	}
	for _, from := range []RebuildRunState{RunAbsent, RunSucceeded, RunFailed, RunStale} {
		if _, err := DecidePublishSuccess(from, 1, 3); !Refused(err) {
			t.Errorf("%s: %v", from, err)
		}
	}
	for from, want := range map[RebuildRunState]RebuildRunState{
		RunAbsent: RunAbsent, RunQueued: RunQueued, RunRunning: RunQueued, RunSucceeded: RunSucceeded, RunFailed: RunFailed, RunStale: RunStale,
	} {
		if to, err := DecideRestart(from); err != nil || to != want {
			t.Errorf("restart %s: %s %v", from, to, err)
		}
	}
	if s, ok := RunOf("queued"); !ok || s != RunQueued {
		t.Error("RunOf")
	}
	if _, ok := RunOf("Absent"); ok {
		t.Error("Absent is not a stored run state")
	}
}

func TestCanonicalPair(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	if l, r := CanonicalPair(b, a); l != a || r != b {
		t.Errorf("%v %v", l, r)
	}
	if l, r := CanonicalPair(a, b); l != a || r != b {
		t.Errorf("%v %v", l, r)
	}
}

func TestStatusOf(t *testing.T) {
	for _, s := range []string{"active", "redirected", "retired"} {
		if got, ok := StatusOf(s); !ok || string(got) != s || !IsStatus(got) {
			t.Errorf("%s", s)
		}
	}
	if _, ok := StatusOf("Absent"); ok {
		t.Error("Absent is not a stored status")
	}
}
