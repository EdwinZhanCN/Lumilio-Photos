package pipeline

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/table"
	"lumilio.dev/server/internal/kernel/table/tabletest"
	"lumilio.dev/server/internal/receipt"
)

var t0 = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// The state table is compared with its machine file cell by cell (DESIGN 5.3).
func TestTableConformsToMachineFile(t *testing.T) { tabletest.Conform(t, StageTable) }

func row(stage Stage, desired, applied int64, terminal string) *Row {
	return &Row{Asset: id.Nth(1), Stage: stage, Fence: id.Nth(2), Version: Version, Desired: desired, Applied: applied,
		Priority: Background, Terminal: terminal, UpdatedAt: t0}
}

func failure(r *Row, count int, retry time.Time) *Failure {
	return &Failure{Fence: r.Fence, Version: r.Version, Desired: r.Desired, Count: count, RetryAfter: retry, Code: CodeRetryPending}
}

// The derivation, case by case, with the failure row of another generation
// never counting.
func TestStageOf(t *testing.T) {
	r := row(Analyze, 2, 1, "")
	other := &Failure{Fence: r.Fence, Version: r.Version, Desired: 1, Count: 3, RetryAfter: t0.Add(time.Hour)}
	otherFence := &Failure{Fence: id.Nth(9), Version: r.Version, Desired: 2, Count: 3, RetryAfter: t0.Add(time.Hour)}
	otherVersion := &Failure{Fence: r.Fence, Version: "asset-v0", Desired: 2, Count: 3, RetryAfter: t0.Add(time.Hour)}
	cases := []struct {
		name string
		f    Facts
		want StageState
	}{
		{"no row", Facts{Now: t0}, StageAbsent},
		{"no row, a failure left", Facts{Failure: other, Now: t0}, StageAbsent},
		{"new request", Facts{Row: row(Analyze, 1, 0, ""), Now: t0}, StagePending},
		{"applied", Facts{Row: row(Analyze, 3, 3, ""), Now: t0}, StageApplied},
		{"terminal", Facts{Row: row(Analyze, 3, 2, CodeUnsupportedMedia), Now: t0}, StageTerminal},
		{"cooling down", Facts{Row: r, Failure: failure(r, 1, t0.Add(time.Second)), Now: t0}, StageBackingOff},
		{"cooldown ended at the instant", Facts{Row: r, Failure: failure(r, 1, t0), Now: t0}, StagePending},
		{"cooldown elapsed", Facts{Row: r, Failure: failure(r, 4, t0.Add(-time.Second)), Now: t0}, StagePending},
		{"failure of an older generation", Facts{Row: r, Failure: other, Now: t0}, StagePending},
		{"failure of another source", Facts{Row: r, Failure: otherFence, Now: t0}, StagePending},
		{"failure of another version", Facts{Row: r, Failure: otherVersion, Now: t0}, StagePending},
		{"terminal beats the cooldown", Facts{Row: row(Analyze, 2, 1, CodeRetryExhausted), Failure: failure(row(Analyze, 2, 1, ""), 5, t0.Add(time.Hour)), Now: t0}, StageTerminal},
	}
	for _, c := range cases {
		if got := StageOf(c.f); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	if n := (Facts{Row: r, Failure: other}).Failures(); n != 0 {
		t.Errorf("an older generation's failures count %d", n)
	}
	if n := (Facts{Row: r, Failure: failure(r, 3, t0)}).Failures(); n != 3 {
		t.Errorf("the current failures are %d, want 3", n)
	}
}

// Property: the derivation is a partition of the facts: the state is the one
// the old queries give (applied: applied >= desired; pending: desired > applied,
// no terminal error, no current failure with a retry time in the future).
func TestStageOfIsThePartitionOfTheOldQueries(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		desired := 1 + rng.Int64N(4)
		applied := rng.Int64N(desired + 1)
		terminal := ""
		if applied < desired && rng.IntN(3) == 0 {
			terminal = CodeUnsupportedMedia
		}
		r := row(Stages[rng.IntN(len(Stages))], desired, applied, terminal)
		var f *Failure
		if rng.IntN(2) == 0 {
			f = failure(r, 1+rng.IntN(4), t0.Add(time.Duration(rng.IntN(3)-1)*time.Second))
			if rng.IntN(3) == 0 {
				f.Desired = 1 + rng.Int64N(4)
			}
		}
		facts := Facts{Row: r, Failure: f, Now: t0}
		cooling := f != nil && f.Desired == r.Desired && f.RetryAfter.After(t0)
		wantApplied := applied >= desired
		wantTerminal := !wantApplied && terminal != ""
		wantPending := !wantApplied && terminal == "" && !cooling
		wantBacking := !wantApplied && terminal == "" && cooling
		got := StageOf(facts)
		switch {
		case wantApplied && got != StageApplied, wantTerminal && got != StageTerminal,
			wantPending && got != StagePending, wantBacking && got != StageBackingOff:
			t.Fatalf("%+v %+v: %s", *r, f, got)
		}
	}
}

func TestFailureDelay(t *testing.T) {
	want := []time.Duration{15 * time.Second, 15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 4 * time.Minute}
	for i, w := range want {
		if got := FailureDelay(i); got != w {
			t.Errorf("FailureDelay(%d) = %v, want %v", i, got, w)
		}
	}
	if got := FailureDelay(-3); got != 15*time.Second {
		t.Errorf("FailureDelay(-3) = %v", got)
	}
}

// Every decision lands in a state its cell names, over every state and input;
// no pair is exempt, and a refusal is the table's.
func TestDecisionsStayInTheirCells(t *testing.T) {
	bools := []bool{false, true}
	check := func(name string, d Decision, err error, from StageState) {
		t.Helper()
		outs, refusal := StageTable.Step(from, d.Event)
		if err != nil {
			t.Errorf("%s from %s: %v", name, from, err)
			return
		}
		if d.Outcome != Applied {
			if refusal == nil || d.To != from {
				t.Errorf("%s from %s: %s outcome where the cell does not refuse (%v)", name, from, d.Outcome, refusal)
			}
			return
		}
		for _, o := range outs {
			if o.Kind == table.To && o.State == d.To {
				return
			}
		}
		t.Errorf("%s from %s: decided %s, not named by the cell %v", name, from, d.To, outs)
	}
	for _, from := range stageStates {
		d, err := DecideRequest(from)
		check("request", d, err, from)
		if d.To != StagePending {
			t.Errorf("a request from %s leaves %s", from, d.To)
		}
		for _, m := range bools {
			d, err = DecideSuccess(from, m)
			check("success", d, err, from)
			for _, ev := range []StageEvent{StageE4FailureUnsupported, StageE5FailureExhausted} {
				d, err = DecideTerminal(from, ev, m)
				check("terminal", d, err, from)
			}
			for _, cur := range bools {
				for _, un := range bools {
					for stored := 0; stored < FailureLimit; stored++ {
						for _, prev := range []int{stored, (stored + 1) % FailureLimit} {
							d, err = DecideFailure(from, FailureInput{Current: cur && m, Stored: stored, Previous: prev, Unsupported: un})
							check("failure", d, err, from)
						}
					}
				}
			}
		}
		for name, f := range map[string]func(StageState) (StageState, error){
			"cooldown": DecideCooldown, "purged": DecidePurged, "inactive": DecideInactive, "restart": DecideRestart, "blocked": DecideBlocked,
		} {
			to, err := f(from)
			if err != nil {
				if !Refused(err) {
					t.Errorf("%s from %s: %v", name, from, err)
				}
				continue
			}
			if name == "purged" && to != StageAbsent {
				t.Errorf("a purge leaves %s", to)
			}
			if name == "cooldown" && from == StageBackingOff && to != StagePending {
				t.Errorf("a cooldown ends in %s", to)
			}
			if !slices.Contains(stageStates, to) {
				t.Errorf("%s from %s: %s", name, from, to)
			}
		}
	}
}

func TestSuccessOutcomes(t *testing.T) {
	cases := []struct {
		from    StageState
		matches bool
		want    Outcome
		to      StageState
	}{
		{StageAbsent, true, Stale, StageAbsent},
		{StagePending, false, Stale, StagePending},
		{StagePending, true, Applied, StageApplied},
		{StageBackingOff, true, Applied, StageApplied},
		{StageBackingOff, false, Stale, StageBackingOff},
		{StageApplied, true, Duplicate, StageApplied},
		{StageApplied, false, Stale, StageApplied},
		{StageTerminal, true, Applied, StageApplied},
		{StageTerminal, false, Stale, StageTerminal},
	}
	for _, c := range cases {
		d, err := DecideSuccess(c.from, c.matches)
		if err != nil {
			t.Errorf("%s matches=%v: %v", c.from, c.matches, err)
		}
		if d.Outcome != c.want || d.To != c.to {
			t.Errorf("%s matches=%v: %s to %s, want %s to %s", c.from, c.matches, d.Outcome, d.To, c.want, c.to)
		}
		// A Duplicate or Stale answer is a refusal of the cell: applied x E2
		// refuses for both, a duplicate of its own generation and a stale
		// success of another, tested first (amendment 499).
		if _, refusal := StageTable.Step(c.from, StageE2StageSuccess); c.want != Applied && refusal == nil {
			t.Errorf("%s x E2 does not refuse, outcome %s", c.from, c.want)
		}
	}
}

// Applied and terminal x E4, E5 name only refused(stale): an acknowledged
// terminal error on an applied row of the outcome's own generation is stale,
// not a duplicate (amendment 499), and a refusal of its cell.
func TestTerminalOutcomes(t *testing.T) {
	for _, ev := range []StageEvent{StageE4FailureUnsupported, StageE5FailureExhausted} {
		for _, c := range []struct {
			from    StageState
			matches bool
			want    Outcome
			to      StageState
		}{
			{StageAbsent, true, Stale, StageAbsent},
			{StagePending, true, Applied, StageTerminal},
			{StagePending, false, Stale, StagePending},
			{StageBackingOff, true, Applied, StageTerminal},
			{StageApplied, true, Stale, StageApplied},
			{StageApplied, false, Stale, StageApplied},
			{StageTerminal, true, Stale, StageTerminal},
		} {
			d, err := DecideTerminal(c.from, ev, c.matches)
			if err != nil {
				t.Errorf("%s x %s matches=%v: %v", c.from, ev, c.matches, err)
			}
			if d.Outcome != c.want || d.To != c.to || d.Event != ev {
				t.Errorf("%s x %s matches=%v: %s to %s, want %s to %s", c.from, ev, c.matches, d.Outcome, d.To, c.want, c.to)
			}
			if _, refusal := StageTable.Step(c.from, ev); c.want != Applied && refusal == nil {
				t.Errorf("%s x %s does not refuse, outcome %s", c.from, ev, c.want)
			}
		}
	}
}

func TestFailureOutcomes(t *testing.T) {
	ok := func(from StageState, in FailureInput) Decision {
		t.Helper()
		d, err := DecideFailure(from, in)
		if err != nil {
			t.Fatalf("%s %+v: %v", from, in, err)
		}
		return d
	}
	if d := ok(StagePending, FailureInput{Current: true, Stored: 0, Previous: 0}); d.To != StageBackingOff || d.Event != StageE3FailureRetriable {
		t.Errorf("first failure: %+v", d)
	}
	if d := ok(StageBackingOff, FailureInput{Current: true, Stored: 3, Previous: 3}); d.To != StageBackingOff || d.Event != StageE3FailureRetriable {
		t.Errorf("fourth failure: %+v", d)
	}
	if d := ok(StagePending, FailureInput{Current: true, Stored: 4, Previous: 4}); d.To != StageTerminal || d.Event != StageE5FailureExhausted {
		t.Errorf("fifth failure: %+v", d)
	}
	if d := ok(StagePending, FailureInput{Current: true, Stored: 0, Previous: 0, Unsupported: true}); d.To != StageTerminal || d.Event != StageE4FailureUnsupported {
		t.Errorf("unsupported: %+v", d)
	}
	for _, c := range []struct {
		name string
		from StageState
		in   FailureInput
		want Outcome
	}{
		{"not current", StagePending, FailureInput{Stored: 0, Previous: 0}, Stale},
		{"applied", StageApplied, FailureInput{Stored: 0, Previous: 0}, Stale},
		{"terminal", StageTerminal, FailureInput{Stored: 0, Previous: 0}, Stale},
		{"no row", StageAbsent, FailureInput{Stored: 0, Previous: 0}, Stale},
		{"replayed", StageBackingOff, FailureInput{Current: true, Stored: 2, Previous: 1}, Duplicate},
		{"a count ahead", StagePending, FailureInput{Current: true, Stored: 0, Previous: 2}, Duplicate},
		{"stale beats duplicate", StagePending, FailureInput{Stored: 2, Previous: 1}, Stale},
	} {
		d, err := DecideFailure(c.from, c.in)
		if err != nil || d.Outcome != c.want || d.To != c.from {
			t.Errorf("%s: %+v, %v", c.name, d, err)
		}
	}
	for _, bad := range []int{-1, FailureLimit, FailureLimit + 3} {
		if _, err := DecideFailure(StagePending, FailureInput{Current: true, Previous: bad}); !errors.Is(err, ErrInvalid) {
			t.Errorf("count %d: %v", bad, err)
		}
	}
	if _, err := TerminalEvent("nope"); !errors.Is(err, ErrInvalid) {
		t.Errorf("terminal code: %v", err)
	}
	if _, err := DecideTerminal(StagePending, StageE3FailureRetriable, true); !errors.Is(err, ErrInvalid) {
		t.Errorf("terminal event: %v", err)
	}
}

// INV-68: failed work does not repeat forever. A stage that fails every time it
// runs is terminal after exactly FailureLimit failures, whatever the order of
// the stage's own events, with no attempt count from a delivery: each
// failure reads only the stored count. A request starts the budget again.
func TestFailedWorkEndsAfterTheBudget(t *testing.T) {
	for _, unsupportedAt := range []int{-1, 0, 2} {
		state, stored, recorded := StagePending, 0, 0
		for state != StageTerminal {
			if recorded > FailureLimit {
				t.Fatal("the stage never ends")
			}
			d, err := DecideFailure(state, FailureInput{Current: true, Stored: stored, Previous: stored, Unsupported: recorded == unsupportedAt})
			if err != nil {
				t.Fatal(err)
			}
			state, stored, recorded = d.To, stored+1, recorded+1
		}
		want := FailureLimit
		if unsupportedAt >= 0 {
			want = unsupportedAt + 1
		}
		if recorded != want {
			t.Errorf("unsupported at %d: ended after %d failures, want %d", unsupportedAt, recorded, want)
		}
	}
	d, err := DecideRequest(StageTerminal)
	if err != nil || d.To != StagePending {
		t.Errorf("a request reopens a terminal stage: %+v %v", d, err)
	}
}

func TestGate(t *testing.T) {
	for _, c := range []struct {
		name string
		f    GateFacts
		want Gate
	}{
		{"pending", GateFacts{StagePending, true, true, true}, Run},
		{"backing off", GateFacts{StageBackingOff, true, true, true}, Wait},
		{"asset moved on", GateFacts{StagePending, true, false, true}, Skip},
		{"other generation", GateFacts{StagePending, false, true, true}, Skip},
		{"applied", GateFacts{StageApplied, true, true, true}, Skip},
		{"terminal", GateFacts{StageTerminal, true, true, true}, Skip},
		{"no row", GateFacts{StageAbsent, false, true, true}, Skip},
		{"no row, asset gone", GateFacts{StageAbsent, false, false, false}, Skip},
		{"prerequisite", GateFacts{StagePending, true, true, false}, Skip},
		{"prerequisite while backing off", GateFacts{StageBackingOff, true, true, false}, Skip},
	} {
		got, err := DecideGate(c.f)
		if err != nil || got != c.want {
			t.Errorf("%s: %v, %v", c.name, got, err)
		}
	}
}

func TestStagesOfAnAsset(t *testing.T) {
	for typ, want := range map[asset.Type][]Stage{
		asset.Photo: {Analyze, Derivatives, Enrich},
		asset.Video: {Analyze, Derivatives, Enrich, Transcode},
		asset.Audio: {Analyze, Derivatives, Enrich, Transcode},
	} {
		if got := ForAsset(typ); !slices.Equal(got, want) {
			t.Errorf("%s: %v", typ, got)
		}
	}
	for _, c := range []struct {
		stage Stage
		typ   asset.Type
		want  []Stage
	}{
		{Enrich, asset.Photo, []Stage{Derivatives}},
		{Enrich, asset.Video, []Stage{Derivatives, Transcode}},
		{Enrich, asset.Audio, []Stage{Transcode}},
		{Analyze, asset.Video, nil},
		{Derivatives, asset.Photo, nil},
		{Transcode, asset.Audio, nil},
	} {
		if got := Prerequisites(c.stage, c.typ); !slices.Equal(got, c.want) {
			t.Errorf("%s of %s: %v", c.stage, c.typ, got)
		}
	}
}

func TestReady(t *testing.T) {
	fence := id.Nth(2)
	mk := func(stage Stage, desired, applied int64, terminal string, f id.ID, version string) Row {
		return Row{Asset: id.Nth(1), Stage: stage, Fence: f, Version: version, Desired: desired, Applied: applied, Terminal: terminal}
	}
	for _, c := range []struct {
		name  string
		stage Stage
		typ   asset.Type
		rows  []Row
		want  bool
	}{
		{"photo, derivatives applied", Enrich, asset.Photo, []Row{mk(Derivatives, 1, 1, "", fence, Version)}, true},
		{"photo, derivatives pending", Enrich, asset.Photo, []Row{mk(Derivatives, 2, 1, "", fence, Version)}, false},
		{"photo, derivatives terminal", Enrich, asset.Photo, []Row{mk(Derivatives, 2, 1, CodeRetryExhausted, fence, Version)}, false},
		{"photo, no prerequisite row", Enrich, asset.Photo, nil, true},
		{"photo, an older source does not block", Enrich, asset.Photo, []Row{mk(Derivatives, 2, 1, "", id.Nth(7), Version)}, true},
		{"photo, an older version does not block", Enrich, asset.Photo, []Row{mk(Derivatives, 2, 1, "", fence, "asset-v0")}, true},
		{"photo, transcode is not its prerequisite", Enrich, asset.Photo, []Row{mk(Transcode, 2, 1, "", fence, Version)}, true},
		{"video, transcode pending", Enrich, asset.Video, []Row{mk(Derivatives, 1, 1, "", fence, Version), mk(Transcode, 2, 1, "", fence, Version)}, false},
		{"video, both applied", Enrich, asset.Video, []Row{mk(Derivatives, 1, 1, "", fence, Version), mk(Transcode, 1, 1, "", fence, Version)}, true},
		{"audio, transcode terminal", Enrich, asset.Audio, []Row{mk(Transcode, 2, 1, CodeUnsupportedMedia, fence, Version)}, false},
		{"analyze never waits", Analyze, asset.Photo, []Row{mk(Derivatives, 2, 1, "", fence, Version)}, true},
	} {
		if got := Ready(c.stage, c.typ, fence, Version, c.rows); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestPlanActivation(t *testing.T) {
	content := id.Nth(5)
	cur := Existing{Fence: content, Version: Version}
	for _, c := range []struct {
		name     string
		typ      asset.Type
		existing map[Stage]Existing
		want     []Stage
	}{
		{"new photo", asset.Photo, nil, []Stage{Analyze, Derivatives, Enrich}},
		{"new video", asset.Video, nil, []Stage{Analyze, Derivatives, Enrich, Transcode}},
		{"all there", asset.Photo, map[Stage]Existing{Analyze: cur, Derivatives: cur, Enrich: cur}, nil},
		{"one missing", asset.Video, map[Stage]Existing{Analyze: cur, Derivatives: cur, Enrich: cur}, []Stage{Transcode}},
		{"other content resets all", asset.Photo, map[Stage]Existing{Analyze: {Fence: id.Nth(6), Version: Version}, Derivatives: cur}, []Stage{Analyze, Derivatives, Enrich}},
		{"other version resets all", asset.Photo, map[Stage]Existing{Analyze: cur, Derivatives: {Fence: content, Version: "asset-v0"}, Enrich: cur}, []Stage{Analyze, Derivatives, Enrich}},
		{"a row of a stage the type has not", asset.Photo, map[Stage]Existing{Analyze: cur, Derivatives: cur, Enrich: cur, Transcode: {Fence: id.Nth(6), Version: Version}}, nil},
	} {
		if got := PlanActivation(c.typ, content, c.existing); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDedup(t *testing.T) {
	got, err := Dedup([]Stage{Enrich, Analyze, Enrich, Analyze, Derivatives})
	if err != nil || !slices.Equal(got, []Stage{Enrich, Analyze, Derivatives}) {
		t.Errorf("%v %v", got, err)
	}
	for _, bad := range [][]Stage{nil, {}, {Analyze, "ingest"}, {"repository_scan"}, {""}} {
		if _, err := Dedup(bad); !errors.Is(err, ErrInvalid) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

// INV-71: the first analysis of every Asset is taken before every other
// stage. Property: any order of due rows, sorted by Before, puts all of them
// first, and Before is a strict order.
func TestFirstAnalysisReadsFirst(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for range 300 {
		n := 2 + rng.IntN(30)
		rows := make([]Row, n)
		for i := range rows {
			rows[i] = Row{Asset: id.Nth(uint64(1 + rng.IntN(8))), Stage: Stages[rng.IntN(len(Stages))], Applied: rng.Int64N(2),
				UpdatedAt: t0.Add(time.Duration(rng.IntN(5)) * time.Second)}
		}
		slices.SortFunc(rows, func(a, b Row) int {
			switch {
			case Before(a, b):
				return -1
			case Before(b, a):
				return 1
			}
			return 0
		})
		seenOther := false
		for _, r := range rows {
			first := r.Stage == Analyze && r.Applied == 0
			if first && seenOther {
				t.Fatalf("a first analysis came after another stage: %+v", rows)
			}
			seenOther = seenOther || !first
		}
		for _, a := range rows {
			if Before(a, a) {
				t.Fatalf("Before is not irreflexive on %+v", a)
			}
			for _, b := range rows {
				if Before(a, b) && Before(b, a) {
					t.Fatalf("Before is not asymmetric on %+v %+v", a, b)
				}
			}
		}
	}
	if Priority(Analyze, 0) != 0 || Priority(Analyze, 1) != 1 || Priority(Enrich, 0) != 1 || Priority(Derivatives, 0) != 1 {
		t.Error("only the first analysis is rank 0")
	}
}

func TestDueOf(t *testing.T) {
	r := row(Enrich, 1, 0, "")
	ok := Facts{Row: r, Now: t0}
	if !DueOf(ok, asset.Photo, true, true, r.Fence, nil) {
		t.Error("a pending enrich with no prerequisite row is due")
	}
	if DueOf(ok, asset.Photo, false, true, r.Fence, nil) {
		t.Error("an inactive Asset is not due")
	}
	if DueOf(ok, asset.Photo, true, false, r.Fence, nil) {
		t.Error("an active Asset without a present file is not due (K3)")
	}
	if !DueOf(ok, asset.Photo, true, true, r.Fence, nil) {
		t.Error("an active Asset with a present file is due")
	}
	if DueOf(ok, asset.Photo, true, true, id.Nth(9), nil) {
		t.Error("an Asset holding other content is not due")
	}
	if DueOf(Facts{Row: r, Failure: failure(r, 1, t0.Add(time.Second)), Now: t0}, asset.Photo, true, true, r.Fence, nil) {
		t.Error("a stage cooling down is not due")
	}
	if DueOf(ok, asset.Photo, true, true, r.Fence, []Row{*row(Derivatives, 2, 1, "")}) {
		t.Error("an enrich behind its derivatives is not due")
	}
	if DueOf(Facts{Row: row(Analyze, 1, 1, ""), Now: t0}, asset.Photo, true, true, r.Fence, nil) {
		t.Error("an applied stage is not due")
	}
	if DueOf(Facts{Now: t0}, asset.Photo, true, true, r.Fence, nil) {
		t.Error("no row is not due")
	}
}

func TestStatusOf(t *testing.T) {
	for _, c := range []struct {
		states []StageState
		want   asset.Status
	}{
		{nil, asset.StatusCompleted},
		{[]StageState{StageApplied, StageApplied}, asset.StatusCompleted},
		{[]StageState{StageApplied, StagePending}, asset.StatusProcessing},
		{[]StageState{StageBackingOff}, asset.StatusProcessing},
		{[]StageState{StageApplied, StageTerminal}, asset.StatusFailed},
		{[]StageState{StagePending, StageTerminal}, asset.StatusFailed},
	} {
		if got := StatusOf(c.states); got != c.want {
			t.Errorf("%v: %s", c.states, got)
		}
	}
	if StatusAfterRequest != asset.StatusProcessing {
		t.Error("a request leaves the Asset processing")
	}
}

func TestThumbnailSizes(t *testing.T) {
	for _, c := range []struct {
		s    ThumbnailSize
		edge int
		name string
		mime string
	}{
		{Small, 400, "small.webp", "image/webp"}, {Medium, 800, "medium.webp", "image/webp"},
		{Large, 1920, "large.webp", "image/webp"}, {Waveform, 0, "waveform.png", "image/png"},
	} {
		if !c.s.Valid() || c.s.MaxEdge() != c.edge || c.s.FileName() != c.name || c.s.MimeType() != c.mime {
			t.Errorf("%s", c.s)
		}
	}
	if ThumbnailSize("huge").Valid() {
		t.Error("huge is not a size")
	}
}

func TestDecideReceipt(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	link := func(asset id.ID, stage Stage, desired, applied int64, terminal string, at int) Link {
		return Link{Asset: asset, Stage: stage, Desired: desired, Applied: applied, Terminal: terminal, UpdatedAt: t0.Add(time.Duration(at) * time.Second)}
	}
	for _, c := range []struct {
		name  string
		kind  receipt.Kind
		links []Link
		open  bool
		want  Settlement
	}{
		{"all applied", receipt.KindReprocess, []Link{link(a, Analyze, 2, 2, "", 0), link(a, Enrich, 1, 1, "", 0)}, false, Settlement{Event: receipt.OnE11LinkedStagesApplied}},
		{"one outstanding", receipt.KindRetry, []Link{link(a, Analyze, 2, 2, "", 0), link(a, Enrich, 2, 1, "", 0)}, false, Settlement{}},
		{"another Asset outstanding", receipt.KindReprocess, []Link{link(a, Analyze, 2, 2, "", 0), link(b, Analyze, 2, 1, "", 0)}, false, Settlement{}},
		{"another Asset applied", receipt.KindReprocess, []Link{link(a, Analyze, 2, 2, "", 0), link(b, Analyze, 2, 2, "", 0)}, false, Settlement{Event: receipt.OnE11LinkedStagesApplied}},
		{"terminal", receipt.KindReprocess, []Link{link(a, Analyze, 2, 1, CodeUnsupportedMedia, 0)}, false, Settlement{Event: receipt.OnE10LinkedStageTerminal, Code: CodeUnsupportedMedia}},
		{"the last terminal code", receipt.KindRetry, []Link{link(a, Analyze, 2, 1, CodeUnsupportedMedia, 1), link(a, Enrich, 2, 1, CodeRetryExhausted, 5)}, false, Settlement{Event: receipt.OnE10LinkedStageTerminal, Code: CodeRetryExhausted}},
		{"a tie takes the first stage name", receipt.KindRetry, []Link{link(a, Enrich, 2, 1, CodeRetryExhausted, 5), link(a, Analyze, 2, 1, CodeUnsupportedMedia, 5)}, false, Settlement{Event: receipt.OnE10LinkedStageTerminal, Code: CodeUnsupportedMedia}},
		{"another Asset's terminal does not fail it", receipt.KindReprocess, []Link{link(a, Analyze, 2, 2, "", 0), link(b, Analyze, 2, 1, CodeUnsupportedMedia, 0)}, false, Settlement{}},
		{"no link to this Asset", receipt.KindReprocess, []Link{link(b, Analyze, 2, 2, "", 0)}, false, Settlement{}},
		{"no links", receipt.KindReprocess, nil, false, Settlement{}},
		{"reindex with a page to do", receipt.KindReindex, []Link{link(a, Enrich, 1, 1, "", 0)}, true, Settlement{}},
		{"reindex with a page to do, terminal", receipt.KindReindex, []Link{link(a, Enrich, 1, 0, CodeRetryExhausted, 0)}, true, Settlement{Event: receipt.OnE10LinkedStageTerminal, Code: CodeRetryExhausted}},
		{"reindex done", receipt.KindReindex, []Link{link(a, Enrich, 1, 1, "", 0)}, false, Settlement{Event: receipt.OnE11LinkedStagesApplied}},
		{"an ingest receipt waits for no stage", receipt.KindIngest, []Link{link(a, Enrich, 1, 1, "", 0)}, false, Settlement{}},
		{"a backup receipt waits for no stage", receipt.KindBackup, []Link{link(a, Enrich, 1, 0, CodeRetryExhausted, 0)}, false, Settlement{}},
	} {
		got := DecideReceipt(a, c.kind, c.links, c.open)
		if got != c.want || got.Settles() != (c.want.Event != "") {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
		if got.Settles() {
			if _, err := receipt.Settle(receipt.Pending, c.kind, got.Event); err != nil {
				t.Errorf("%s: the receipt refuses %s: %v", c.name, got.Event, err)
			}
		}
	}
}
