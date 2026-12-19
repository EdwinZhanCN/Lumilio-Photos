package scan

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
)

// The state table is compared with its machine file cell by cell (DESIGN 5.3).
func TestTableConformsToMachineFile(t *testing.T) {
	tabletest.Conform(t, ScanTable)
}

func named(outs []table.Outcome[ScanState], s ScanState) bool {
	for _, o := range outs {
		if o.Kind == table.To && o.State == s {
			return true
		}
	}
	return false
}

// Invariant: Take accepts exactly the states a cell names, and a cell with no
// outcome only refuses.
func TestTakeNeverLeavesTheCell(t *testing.T) {
	for _, from := range ScanTable.States() {
		for _, ev := range ScanTable.Events() {
			outs, refusal := ScanTable.Step(from, ev)
			for _, to := range ScanTable.States() {
				err := Take(ScanTable, from, ev, to)
				switch {
				case named(outs, to):
					if err != nil {
						t.Errorf("%v x %v -> %v: %v", from, ev, to, err)
					}
				case err == nil:
					t.Errorf("%v x %v -> %v accepted but the cell does not name it", from, ev, to)
				case refusal != nil && len(outs) == 0 && !Refused(err):
					t.Errorf("%v x %v -> %v: a refusing cell gave %v", from, ev, to, err)
				case refusal == nil && !errors.Is(err, ErrTarget):
					t.Errorf("%v x %v -> %v: want ErrTarget, got %v", from, ev, to, err)
				}
			}
			// A guard's refusal needs a cell that may refuse.
			_, err := decide(ScanTable, from, ev, from, errors.New("guard"))
			switch {
			case refusal != nil && (err == nil || !Refused(err)):
				t.Errorf("%v x %v: a guard refusal in a refusing cell gave %v", from, ev, err)
			case refusal == nil && !errors.Is(err, ErrTarget):
				t.Errorf("%v x %v: a guard refusal in a cell that cannot refuse gave %v", from, ev, err)
			}
		}
	}
}

func TestCleanScope(t *testing.T) {
	ok := map[string]string{
		"": "", "/": "", "a": "a", "/a/b/": "a/b", "photos/2024": "photos/2024",
		// Only the exact reserved names are the application's (legacy classes.go).
		".lumilioroot-old/2024": ".lumilioroot-old/2024", ".lumiliorepository/x": ".lumiliorepository/x",
		".lumilio-tmp": ".lumilio-tmp", ".lumilioX": ".lumilioX", "a/.lumilio": "a/.lumilio",
		// Portable names that look close to a refused one.
		"COM0": "COM0", "LPT": "LPT", "CONSOLE": "CONSOLE", "a.b": "a.b", ".hidden": ".hidden", "inbox": "inbox",
		"é/日本": "é/日本",
	}
	for in, want := range ok {
		if got, err := CleanScope(in); err != nil || got != want {
			t.Errorf("CleanScope(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	// Every rule of a media path (legacy layout.ParseMedia, scanner.go:228-233),
	// one case each: a scope a watcher hint can carry from a Linux directory
	// name that is not portable is among them (amendment 503).
	for _, in := range []string{"a/../b", "a//b", ".lumilio", ".lumilio/x", "a\\b", "a/./b", "..", ".",
		".lumiliorepo", ".lumiliorepo.lock", ".lumilioroot", ".lumilioroot.lock/x", ".lumilio-tmp-1/x",
		"a/b ", "a /b", "a/b.", "x.", "a<b", "a>b", "C:", "c:/x", "a:b", "a\"b", "a|b", "a?b", "a*b",
		"a\x01b", "a\x1fb", "a\x00b", "\xff", "CON", "con.txt", "a/PRN", "AUX.x", "nul", "COM1", "lpt9.log", "a/Com3/b"} {
		if _, err := CleanScope(in); !errors.Is(err, ErrInvalid) {
			t.Errorf("CleanScope(%q) = %v; want ErrInvalid", in, err)
		}
	}
}

// request is stepped from the row it meets, (none) or queued, cell by cell: an
// invalid request is the refusal of either cell (amendment 503), a Repository
// that is gone the refusal of (none) only, and every other request the cell's
// `-> queued`, with the scope cleaned.
func TestDecideRequest(t *testing.T) {
	valid := Request{Trigger: TriggerWatcher, Scope: "/a/b/"}
	invalid := []Request{
		{Trigger: "bogus"},
		{Trigger: "", Scope: "a"},
		{Trigger: TriggerWatcher, Scope: "a/b "},
		{Trigger: TriggerManual, Scope: ".lumilio/cache"},
		{Trigger: TriggerSettle, Scope: "a/../b"},
	}
	for _, from := range []ScanState{ScanNone, ScanQueued} {
		for _, exists := range []bool{true, false} {
			to, r, err := DecideRequest(from, valid, exists)
			if from == ScanNone && !exists {
				if !errors.Is(err, ErrRepositoryGone) || !Refused(err) || to != ScanNone {
					t.Errorf("request of no Repository = %v, %v", to, err)
				}
				continue
			}
			if err != nil || to != ScanQueued || r.Scope != "a/b" || r.Trigger != TriggerWatcher {
				t.Errorf("%v x request (exists %v) = %v, %+v, %v", from, exists, to, r, err)
			}
			for _, bad := range invalid {
				to, _, err := DecideRequest(from, bad, exists)
				if !errors.Is(err, ErrInvalid) || !Refused(err) || errors.Is(err, ErrRepositoryGone) || to != from {
					t.Errorf("%v x invalid %+v (exists %v) = %v, %v; want the cell's refusal", from, bad, exists, to, err)
				}
			}
		}
	}
	// The invalid request is refused before the Repository is looked at.
	if _, _, err := DecideRequest(ScanNone, Request{Trigger: "bogus"}, false); errors.Is(err, ErrRepositoryGone) || !errors.Is(err, ErrInvalid) {
		t.Errorf("invalid request of no Repository: %v", err)
	}
	// A running or ended row is not a source of this decision: its cell takes
	// the request and leaves it as it is, and refuses nothing.
	for _, from := range []ScanState{ScanWalking, ScanSweeping, ScanCompleted, ScanOffline, ScanFailed, ScanCancelled} {
		if _, _, err := DecideRequest(from, valid, true); !errors.Is(err, ErrTarget) {
			t.Errorf("request decided from %v: %v; want ErrTarget", from, err)
		}
		if _, _, err := DecideRequest(from, Request{Trigger: "bogus"}, true); !errors.Is(err, ErrTarget) {
			t.Errorf("invalid request decided from %v: %v; want ErrTarget", from, err)
		}
	}
	// Nothing but a request makes a scan: every other event of (none) refuses
	// or leaves it absent.
	for _, ev := range ScanTable.Events() {
		outs, refusal := ScanTable.Step(ScanNone, ev)
		for _, o := range outs {
			if o.Kind == table.To && o.State != ScanNone && ev != ScanOnRequest {
				t.Errorf("(none) x %v makes a scan: %v", ev, o.State)
			}
		}
		if len(outs) == 0 && refusal == nil {
			t.Errorf("(none) x %v has no outcome", ev)
		}
	}
}

func TestRequestStart(t *testing.T) {
	now := time.Unix(1000, 0)
	if (Request{}).Start(now) != nil || (Request{NotBefore: now}).Start(now) != nil || (Request{NotBefore: now.Add(-time.Second)}).Start(now) != nil {
		t.Error("a start that is not after now is now")
	}
	if s := (Request{NotBefore: now.Add(time.Second)}).Start(now); s == nil || !s.Equal(now.Add(time.Second)) {
		t.Errorf("Start = %v", s)
	}
}

// Invariant: the common ancestor contains both scopes, is the deepest such,
// is symmetric, and "" absorbs.
func TestCommonAncestorProperties(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 8))
	names := []string{"a", "b", "c"}
	gen := func() string {
		n := rng.IntN(4)
		var parts []string
		for i := 0; i < n; i++ {
			parts = append(parts, names[rng.IntN(len(names))])
		}
		return strings.Join(parts, "/")
	}
	for i := 0; i < 2000; i++ {
		a, b := gen(), gen()
		c := CommonAncestor(a, b)
		if c != CommonAncestor(b, a) {
			t.Fatalf("not symmetric: %q %q", a, b)
		}
		if !Within(c, a) || !Within(c, b) {
			t.Fatalf("CommonAncestor(%q,%q) = %q does not contain both", a, b, c)
		}
		if CommonAncestor(a, a) != a {
			t.Fatalf("CommonAncestor(%q,%q) != itself", a, a)
		}
		if CommonAncestor(c, a) != c {
			t.Fatalf("not idempotent: %q %q", c, a)
		}
		// Deepest: no child of c contains both.
		for _, n := range names {
			child := Join(c, n)
			if Within(child, a) && Within(child, b) && c != "" || (c == "" && Within(n, a) && Within(n, b)) {
				t.Fatalf("CommonAncestor(%q,%q) = %q is not the deepest", a, b, c)
			}
		}
	}
}

func TestCoalesced(t *testing.T) {
	now := time.Unix(1000, 0)
	later := now.Add(time.Minute)
	earlier := now.Add(10 * time.Second)
	cases := []struct {
		name        string
		queued      Scan
		req         Request
		scope       string
		notBefore   *time.Time
		wantNowOnly bool
	}{
		{"widens", Scan{Scope: "a/b"}, Request{Scope: "a/c"}, "a", nil, false},
		{"whole beats subtree", Scan{Scope: "a"}, Request{Scope: ""}, "", nil, false},
		{"now beats delayed", Scan{Scope: "a", NotBefore: &later}, Request{Scope: "a"}, "a", nil, false},
		{"earlier delayed wins", Scan{Scope: "a", NotBefore: &later}, Request{Scope: "a", NotBefore: earlier}, "a", &earlier, false},
		{"later delayed loses", Scan{Scope: "a", NotBefore: &earlier}, Request{Scope: "a", NotBefore: later}, "a", &earlier, false},
		{"queued now stays now", Scan{Scope: "a"}, Request{Scope: "a", NotBefore: later}, "a", nil, false},
	}
	for _, c := range cases {
		scope, nb := Coalesced(c.queued, c.req, now)
		if scope != c.scope {
			t.Errorf("%s: scope %q, want %q", c.name, scope, c.scope)
		}
		if (nb == nil) != (c.notBefore == nil) || (nb != nil && !nb.Equal(*c.notBefore)) {
			t.Errorf("%s: not_before %v, want %v", c.name, nb, c.notBefore)
		}
	}
}

func TestDecisions(t *testing.T) {
	now := time.Unix(1000, 0)
	future := now.Add(time.Hour)
	if to, err := DecideStart(Scan{State: ScanQueued}, now); err != nil || to != ScanWalking {
		t.Errorf("due start = %v, %v", to, err)
	}
	if to, err := DecideStart(Scan{State: ScanQueued, NotBefore: &future}, now); err != nil || to != ScanQueued {
		t.Errorf("not-due start = %v, %v", to, err)
	}
	if _, err := DecideStart(Scan{State: ScanWalking}, now); !Refused(err) {
		t.Errorf("start of a walking scan: %v", err)
	}
	for _, c := range []struct{ from, to ScanState }{
		{ScanQueued, ScanCancelled}, {ScanWalking, ScanWalking}, {ScanSweeping, ScanSweeping},
		{ScanCompleted, ScanCompleted}, {ScanOffline, ScanOffline}, {ScanFailed, ScanFailed}, {ScanCancelled, ScanCancelled},
	} {
		if to, err := DecideCancel(Scan{State: c.from}); err != nil || to != c.to {
			t.Errorf("cancel of %v = %v, %v; want %v", c.from, to, err, c.to)
		}
	}
	// A finish is stepped from every state, cell by cell: the stay-as-is turn
	// error included, and no pair exempt. The state it wants is the outcome's.
	for _, from := range ScanTable.States() {
		for _, c := range []struct {
			o    Outcome
			ev   ScanEvent
			want ScanState
		}{
			{Done, ScanOnWalkDone, ScanCompleted}, {WentOffline, ScanOnOfflineDetected, ScanOffline},
			{Cancelled, ScanOnCancelHonoured, ScanCancelled}, {Failed, ScanOnTurnError, ScanFailed},
			{Errored, ScanOnTurnError, from},
		} {
			outs, refusal := ScanTable.Step(from, c.ev)
			to, err := DecideFinish(Scan{State: from}, c.o)
			switch {
			case named(outs, c.want):
				if err != nil || to != c.want {
					t.Errorf("finish %v of %v = %v, %v; the cell names %v", c.o, from, to, err, c.want)
				}
			case refusal != nil:
				if !Refused(err) {
					t.Errorf("finish %v of %v: %v; the cell refuses", c.o, from, err)
				}
			default:
				if !errors.Is(err, ErrTarget) {
					t.Errorf("finish %v of %v: %v; the cell does not name %v", c.o, from, err, c.want)
				}
			}
		}
	}
	// The stay-as-is outcomes of turn-error (repository-scan.md:79-81).
	for _, from := range []ScanState{ScanQueued, ScanWalking, ScanSweeping} {
		if to, err := DecideFinish(Scan{State: from}, Errored); err != nil || to != from {
			t.Errorf("a turn error leaves %v as it is: %v, %v", from, to, err)
		}
	}
	if _, err := DecideFinish(Scan{State: ScanQueued}, Failed); !errors.Is(err, ErrTarget) {
		t.Errorf("a queued scan does not fail: %v", err)
	}
	if _, err := DecideFinish(Scan{State: ScanWalking}, Outcome(99)); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown outcome: %v", err)
	}
	if to, err := DecideProgress(Scan{State: ScanSweeping}, false); err != nil || to != ScanWalking {
		t.Errorf("progress of sweeping = %v, %v", to, err)
	}
	if to, err := DecideProgress(Scan{State: ScanWalking}, true); err != nil || to != ScanSweeping {
		t.Errorf("sweep of walking = %v, %v", to, err)
	}
	if _, err := DecideProgress(Scan{State: ScanQueued}, false); !Refused(err) {
		t.Errorf("progress of a queued scan: %v", err)
	}
	if ErrorCodeOf(WentOffline, "") != CodeOffline || ErrorCodeOf(Failed, "") != CodeFailed || ErrorCodeOf(Failed, "x") != "x" || ErrorCodeOf(Done, "x") != "" {
		t.Error("ErrorCodeOf")
	}
}

func TestCounters(t *testing.T) {
	a := Counters{Seen: 1, Errors: 2}
	b := Counters{Seen: 3, Moved: 4}
	if got := a.Add(b); got != (Counters{Seen: 4, Errors: 2, Moved: 4}) {
		t.Errorf("Add = %+v", got)
	}
	if !(Counters{}).Empty() || a.Empty() || !a.Valid() || (Counters{Seen: -1}).Valid() {
		t.Error("Empty/Valid")
	}
}

func TestFollowUp(t *testing.T) {
	if FollowUp(nil, time.Time{}) != nil {
		t.Error("nothing deferred")
	}
	at := time.Unix(5, 0)
	f := FollowUp([]string{"a/b/c", "a/b/d", "a/e"}, at)
	if f == nil || f.Scope != "a" || !f.NotBefore.Equal(at) {
		t.Errorf("FollowUp = %+v", f)
	}
	if f := FollowUp([]string{"a/b", ""}, at); f.Scope != "" {
		t.Errorf("the whole Repository absorbs: %+v", f)
	}
}

// A scan that has no row is stepped from (none), cell by cell: every event a
// turn or a command brings to it is refused by the table, and the refusal is
// what each answers (not found), with no pair exempt.
func TestDecideAbsentStepsTheNoneCell(t *testing.T) {
	for _, ev := range ScanTable.Events() {
		outs, refusal := ScanTable.Step(ScanNone, ev)
		err := DecideAbsent(ev)
		switch {
		case refusal != nil:
			if !Refused(err) || !errors.Is(err, ErrNotFound) {
				t.Errorf("(none) x %v: %v; the cell refuses", ev, err)
			}
		default:
			if !errors.Is(err, ErrTarget) || errors.Is(err, ErrNotFound) {
				t.Errorf("(none) x %v: %v; the cell takes it (%v)", ev, err, outs)
			}
		}
	}
	for _, c := range []struct {
		name string
		err  error
		ev   ScanEvent
	}{
		{"start", DecideAbsentStart(), ScanOnStartDue},
		{"cancel", DecideAbsentCancel(), ScanOnCancelRequest},
		{"progress", DecideAbsentProgress(false), ScanOnProgress},
		{"sweep", DecideAbsentProgress(true), ScanOnSweep},
		{"done", DecideAbsentFinish(Done), ScanOnWalkDone},
		{"offline", DecideAbsentFinish(WentOffline), ScanOnOfflineDetected},
		{"cancelled", DecideAbsentFinish(Cancelled), ScanOnCancelHonoured},
		{"failed", DecideAbsentFinish(Failed), ScanOnTurnError},
		{"errored", DecideAbsentFinish(Errored), ScanOnTurnError},
	} {
		want := DecideAbsent(c.ev)
		if c.err == nil || c.err.Error() != want.Error() || !Refused(c.err) || !errors.Is(c.err, ErrNotFound) {
			t.Errorf("%s: %v, want the (none) x %v cell's: %v", c.name, c.err, c.ev, want)
		}
	}
	if err := DecideAbsentFinish(Outcome(99)); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown outcome: %v", err)
	}
}

// DecideRelocate is `relocate` stepped from every state: a running scan ends
// cancelled, every other state keeps its own (amendment 477).
func TestDecideRelocate(t *testing.T) {
	for _, c := range []struct{ from, to ScanState }{
		{ScanNone, ScanNone}, {ScanQueued, ScanQueued}, {ScanWalking, ScanCancelled}, {ScanSweeping, ScanCancelled},
		{ScanCompleted, ScanCompleted}, {ScanOffline, ScanOffline}, {ScanFailed, ScanFailed}, {ScanCancelled, ScanCancelled},
	} {
		if to, err := DecideRelocate(Scan{State: c.from}); err != nil || to != c.to {
			t.Errorf("relocate of %v = %v, %v; want %v", c.from, to, err, c.to)
		}
	}
}

// DecideEnd takes the end of a turn one cell at a time (amendment 503): with
// pending counters, progress first, then the outcome's event from the state
// the progress left; without, the outcome's event alone. Stepped from every
// state and every outcome, no pair exempt.
func TestDecideEndTakesTheFlushAsItsOwnStep(t *testing.T) {
	pending := Counters{Seen: 3}
	outcomes := []Outcome{Done, WentOffline, Cancelled, Failed, Errored}
	for _, from := range ScanTable.States() {
		for _, o := range outcomes {
			for _, flush := range []bool{false, true} {
				p := Counters{}
				if flush {
					p = pending
				}
				steps, err := DecideEnd(Scan{State: from}, o, p)
				// What the cells say, step by step.
				var want []Step
				var werr error
				at := from
				if flush && o != Errored {
					to, e := DecideProgress(Scan{State: at}, false)
					if e != nil {
						werr = e
					} else {
						want = append(want, Step{From: at, Event: ScanOnProgress, To: to})
						at = to
					}
				}
				if werr == nil {
					to, e := DecideFinish(Scan{State: at}, o)
					if e != nil {
						werr = e
					} else {
						want = append(want, Step{From: at, Event: finishEvent(o), To: to})
					}
				}
				if (err == nil) != (werr == nil) || (err != nil && err.Error() != werr.Error()) {
					t.Errorf("end %v of %v (flush %v): %v; want %v", o, from, flush, err, werr)
					continue
				}
				if err != nil {
					if steps != nil {
						t.Errorf("end %v of %v (flush %v) refused but planned %v", o, from, flush, steps)
					}
					continue
				}
				if len(steps) != len(want) {
					t.Errorf("end %v of %v (flush %v) = %v; want %v", o, from, flush, steps, want)
					continue
				}
				for i := range want {
					if steps[i] != want[i] {
						t.Errorf("end %v of %v (flush %v) step %d = %v; want %v", o, from, flush, i, steps[i], want[i])
					}
				}
			}
		}
	}
	// The cases amendment 503 names: a sweeping scan's flush leaves walking, and
	// the finish is read from walking, not from sweeping.
	for _, c := range []struct {
		o   Outcome
		ev  ScanEvent
		end ScanState
	}{{Done, ScanOnWalkDone, ScanCompleted}, {WentOffline, ScanOnOfflineDetected, ScanOffline}} {
		for _, from := range []ScanState{ScanWalking, ScanSweeping} {
			steps, err := DecideEnd(Scan{State: from}, c.o, pending)
			want := []Step{{From: from, Event: ScanOnProgress, To: ScanWalking}, {From: ScanWalking, Event: c.ev, To: c.end}}
			if err != nil || len(steps) != 2 || steps[0] != want[0] || steps[1] != want[1] {
				t.Errorf("end %v of %v with pending = %v, %v; want %v", c.o, from, steps, err, want)
			}
			steps, err = DecideEnd(Scan{State: from}, c.o, Counters{})
			if err != nil || len(steps) != 1 || steps[0] != (Step{From: from, Event: c.ev, To: c.end}) {
				t.Errorf("end %v of %v without pending = %v, %v", c.o, from, steps, err)
			}
		}
	}
	// A turn error writes nothing, its pending counters included.
	if steps, err := DecideEnd(Scan{State: ScanSweeping}, Errored, pending); err != nil || len(steps) != 1 ||
		steps[0] != (Step{From: ScanSweeping, Event: ScanOnTurnError, To: ScanSweeping}) {
		t.Errorf("errored end = %v, %v", steps, err)
	}
	if _, err := DecideEnd(Scan{State: ScanWalking}, Outcome(99), pending); !errors.Is(err, ErrInvalid) {
		t.Errorf("unknown outcome: %v", err)
	}
	if _, err := DecideEnd(Scan{State: ScanWalking}, Done, Counters{Seen: -1}); !errors.Is(err, ErrInvalid) {
		t.Errorf("negative pending: %v", err)
	}
	// A flush of a scan that is not running is the progress cell's refusal.
	if _, err := DecideEnd(Scan{State: ScanCancelled}, Done, pending); !Refused(err) {
		t.Errorf("end of a cancelled scan with pending: %v", err)
	}
}
