package projection

import (
	"errors"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/kernel/id"
)

var base = time.Date(2026, 7, 28, 12, 0, 0, 0, time.UTC)

func m(n uint64) id.ID { return id.Nth(n) }

func cand(n uint64, at time.Duration, opts ...func(*Candidate)) Candidate {
	c := Candidate{Media: m(n), CapturedAt: base.Add(at), Kind: asset.KindPhoto}
	for _, o := range opts {
		o(&c)
	}
	return c
}

func at(p *Coordinate) func(*Candidate) { return func(c *Candidate) { c.Coordinate = p } }

func TestSegmentPolicyBoundaries(t *testing.T) {
	near := &Coordinate{Latitude: 40.7128, Longitude: -74.006}
	far := &Coordinate{Latitude: 40.7128, Longitude: -73.9} // about 9 km
	cases := []struct {
		name  string
		items []Candidate
		count int
	}{
		{"missing GPS stays below three hours", []Candidate{cand(1, 0), cand(2, 2*time.Hour)}, 1},
		{"missing GPS splits at three hours", []Candidate{cand(1, 0), cand(2, 3*time.Hour)}, 2},
		{"one missing GPS is missing GPS", []Candidate{cand(1, 0, at(near)), cand(2, 3*time.Hour)}, 2},
		{"nearby stays below six hours", []Candidate{cand(1, 0, at(near)), cand(2, 5*time.Hour, at(near))}, 1},
		{"nearby splits at six hours", []Candidate{cand(1, 0, at(near)), cand(2, 6*time.Hour, at(near))}, 2},
		{"far stays below 90 minutes", []Candidate{cand(1, 0, at(near)), cand(2, 89*time.Minute, at(far))}, 1},
		{"far splits at 90 minutes", []Candidate{cand(1, 0, at(near)), cand(2, 90*time.Minute, at(far))}, 2},
		{"too fast to be one trip splits", []Candidate{cand(1, 0, at(near)), cand(2, time.Minute, at(&Coordinate{Latitude: 41.7, Longitude: -74}))}, 2},
		{"simultaneous and far splits", []Candidate{cand(1, 0, at(near)), cand(2, 0, at(far))}, 2},
		{"simultaneous and near stays", []Candidate{cand(1, 0, at(near)), cand(2, 0, at(near))}, 1},
		{"hard gap splits", []Candidate{cand(1, 0, at(near)), cand(2, 12*time.Hour, at(near))}, 2},
		{"empty", nil, 0},
		{"one", []Candidate{cand(1, 0)}, 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			segs, err := SegmentCandidates(c.items, nil, V1)
			if err != nil {
				t.Fatal(err)
			}
			if len(segs) != c.count {
				t.Fatalf("segments = %d, want %d", len(segs), c.count)
			}
		})
	}
}

func TestSegmentDurationCapCutsTheWeakestEdge(t *testing.T) {
	// Photos every two hours for 40 hours with one gap of 2h30 in the middle:
	// below the 3 hour gap, so one run, over the 36 hour cap, cut at the widest.
	var items []Candidate
	at := time.Duration(0)
	for i := uint64(1); i <= 21; i++ {
		items = append(items, cand(i, at))
		at += 2 * time.Hour
		if i == 10 {
			at += 30 * time.Minute
		}
	}
	segs, err := SegmentCandidates(items, nil, V1)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 || len(segs[0].Media) != 10 {
		t.Fatalf("cap cut = %d segments, first of %d", len(segs), len(segs[0].Media))
	}
	for _, s := range segs {
		if s.End.Sub(s.Start) > V1.MaxEventDuration {
			t.Fatalf("segment %v..%v exceeds the cap", s.Start, s.End)
		}
	}
}

func TestSegmentConstraints(t *testing.T) {
	items := []Candidate{cand(3, 24*time.Hour), cand(1, 0), cand(2, time.Hour)}
	must := event.Constraint{Kind: event.ConstraintMustLink, Left: m(1), Right: m(3)}
	first, err := SegmentCandidates(items, []event.Constraint{must}, V1)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := SegmentCandidates(items, []event.Constraint{must}, V1)
	if !sameSegments(first, second) {
		t.Fatal("not deterministic")
	}
	if len(first) != 1 || !slices.Equal(first[0].Media, []id.ID{m(1), m(2), m(3)}) {
		t.Fatalf("must-link span not kept: %v", first)
	}
	// cannot-link inside the must-link span
	if _, err := SegmentCandidates(items, []event.Constraint{must, {Kind: event.ConstraintCannotLink, Left: m(2), Right: m(3)}}, V1); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("must and cannot = %v", err)
	}
	// cannot-link splits what the policy would keep
	segs, err := SegmentCandidates([]Candidate{cand(1, 0), cand(2, time.Minute)}, []event.Constraint{{Kind: event.ConstraintCannotLink, Left: m(1), Right: m(2)}}, V1)
	if err != nil || len(segs) != 2 {
		t.Fatalf("cannot-link = %v, %v", segs, err)
	}
	// a pair of a media item with itself, and a stale media item
	if _, err := SegmentCandidates(items, []event.Constraint{{Kind: event.ConstraintMustLink, Left: m(1), Right: m(1)}}, V1); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("self pair = %v", err)
	}
	if _, err := SegmentCandidates(items, []event.Constraint{{Kind: event.ConstraintExclude, Event: m(90), Left: m(99)}}, V1); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("stale media = %v", err)
	}
	// include in two events; include and exclude of one pair
	if _, err := SegmentCandidates(items, []event.Constraint{{Kind: event.ConstraintInclude, Event: m(90), Left: m(1)}, {Kind: event.ConstraintInclude, Event: m(91), Left: m(1)}}, V1); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("two includes = %v", err)
	}
	if _, err := SegmentCandidates(items, []event.Constraint{{Kind: event.ConstraintInclude, Event: m(90), Left: m(1)}, {Kind: event.ConstraintExclude, Event: m(90), Left: m(1)}}, V1); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("include and exclude = %v", err)
	}
	if _, err := SegmentCandidates([]Candidate{cand(1, 0), cand(1, time.Hour)}, nil, V1); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("duplicate media = %v", err)
	}
	// B13: a segment holding two different include labels cannot be built.
	if _, err := SegmentCandidates([]Candidate{cand(1, 0), cand(2, time.Minute)}, []event.Constraint{
		{Kind: event.ConstraintInclude, Event: m(90), Left: m(1)}, {Kind: event.ConstraintInclude, Event: m(91), Left: m(2)}}, V1); !errors.Is(err, event.ErrConstraintConflict) {
		t.Fatalf("two labels in one segment = %v", err)
	}
}

func TestSegmentStackLocksButCannotLinkWins(t *testing.T) {
	st := id.Nth(500)
	stacked := func(c *Candidate) { c.Stack = st }
	items := []Candidate{cand(1, 0, stacked), cand(2, 20*time.Hour), cand(3, 40*time.Hour, stacked)}
	segs, _ := SegmentCandidates(items, nil, V1)
	if len(segs) != 1 || len(segs[0].Media) != 3 {
		t.Fatalf("a stack is one segment: %v", segs)
	}
	// the stack's span is 40 hours: the cap cannot cut a locked edge.
	segs, err := SegmentCandidates(items, []event.Constraint{{Kind: event.ConstraintCannotLink, Left: m(1), Right: m(2)}}, V1)
	if err != nil || len(segs) != 2 || len(segs[0].Media) != 1 {
		t.Fatalf("cannot-link inside a stack = %v, %v", segs, err)
	}
}

func TestHardLabelCombinesNonContiguousSegments(t *testing.T) {
	items := []Candidate{cand(1, 0), cand(2, 24*time.Hour), cand(3, 48*time.Hour)}
	segs, err := SegmentCandidates(items, []event.Constraint{
		{Kind: event.ConstraintInclude, Event: m(90), Left: m(1)},
		{Kind: event.ConstraintInclude, Event: m(90), Left: m(3)},
	}, V1)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 2 || segs[0].Hard != m(90) || !slices.Equal(segs[0].Media, []id.ID{m(1), m(3)}) {
		t.Fatalf("hard-labelled segments = %v", segs)
	}
	// An excluded member leaves the labelled segment and stands alone.
	segs, err = SegmentCandidates([]Candidate{cand(1, 0), cand(2, time.Minute)}, []event.Constraint{
		{Kind: event.ConstraintInclude, Event: m(90), Left: m(1)},
		{Kind: event.ConstraintExclude, Event: m(90), Left: m(2)},
	}, V1)
	if err != nil || len(segs) != 2 || segs[0].Hard != m(90) || len(segs[0].Media) != 1 || segs[1].Media[0] != m(2) {
		t.Fatalf("exclude = %v, %v", segs, err)
	}
}

func TestSegmentCoverPrefersAVisualMember(t *testing.T) {
	audio := func(c *Candidate) { c.Kind = asset.KindAudio }
	segs, _ := SegmentCandidates([]Candidate{cand(1, 0, audio), cand(2, time.Minute), cand(3, 2*time.Minute, audio)}, nil, V1)
	if segs[0].Cover != m(2) {
		t.Fatalf("cover = %v", segs[0].Cover)
	}
	segs, _ = SegmentCandidates([]Candidate{cand(1, 0, audio), cand(2, time.Minute, audio)}, nil, V1)
	if segs[0].Cover != m(1) {
		t.Fatalf("cover of audio only = %v", segs[0].Cover)
	}
}

func TestSegmentTimezoneIsTheFirstMembers(t *testing.T) {
	tz := func(s string) func(*Candidate) { return func(c *Candidate) { c.Timezone = s } }
	segs, _ := SegmentCandidates([]Candidate{cand(2, time.Minute, tz("+09:00")), cand(1, 0, tz("+02:00"))}, nil, V1)
	if segs[0].Timezone != "+02:00" {
		t.Fatalf("timezone = %q", segs[0].Timezone)
	}
}

func TestCentroidHandlesAntimeridian(t *testing.T) {
	c := sphericalCentroid([]Candidate{
		{Coordinate: &Coordinate{Latitude: 0, Longitude: 179}},
		{Coordinate: &Coordinate{Latitude: 0, Longitude: -179}},
	})
	if c == nil || (c.Longitude > -179 && c.Longitude < 179) {
		t.Fatalf("antimeridian centroid = %v", c)
	}
}

func sequence(start uint64) func() id.ID {
	n := start
	return func() id.ID { n++; return id.Nth(n) }
}

func prior(n uint64, start time.Duration, media ...uint64) Prior {
	p := Prior{ID: id.Nth(n), Start: base.Add(start), End: base.Add(start + time.Hour), CreatedAt: base}
	for _, x := range media {
		p.Media = append(p.Media, m(x))
	}
	return p
}

func seg(start time.Duration, media ...uint64) Segment {
	s := Segment{Start: base.Add(start), End: base.Add(start + time.Hour)}
	for _, x := range media {
		s.Media = append(s.Media, m(x))
	}
	return s
}

func TestReconcile(t *testing.T) {
	t.Run("an unchanged event keeps its identity", func(t *testing.T) {
		r, err := Reconcile([]Prior{prior(900, 0, 1, 2)}, []Segment{seg(0, 1, 2)}, nil, V1, sequence(1000))
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Assignments) != 1 || r.Assignments[0].Event != m(900) || !r.Assignments[0].Reused || len(r.Redirects) != 0 {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("a split gives the cover override its old identity", func(t *testing.T) {
		old := prior(900, 0, 1, 2)
		old.CoverOverride = m(2)
		r, _ := Reconcile([]Prior{old}, []Segment{seg(0, 1), seg(time.Hour, 2)}, nil, V1, sequence(1000))
		if r.Assignments[1].Event != m(900) || r.Assignments[0].Event != m(1001) || r.Assignments[0].Reused {
			t.Fatalf("%+v", r.Assignments)
		}
	})
	t.Run("a split without a cover gives the larger half the old identity", func(t *testing.T) {
		r, _ := Reconcile([]Prior{prior(900, 0, 1, 2, 3)}, []Segment{seg(0, 1), seg(time.Hour, 2, 3)}, nil, V1, sequence(1000))
		if r.Assignments[1].Event != m(900) {
			t.Fatalf("%+v", r.Assignments)
		}
	})
	t.Run("a merge keeps one identity and redirects the other", func(t *testing.T) {
		r, _ := Reconcile([]Prior{prior(900, 0, 1), prior(901, 2, 2)}, []Segment{seg(0, 1, 2)}, nil, V1, sequence(1000))
		if len(r.Assignments) != 1 || r.Assignments[0].Event != m(900) {
			t.Fatalf("%+v", r.Assignments)
		}
		if !slices.Equal(r.Redirects, []event.Redirect{{Old: m(901), New: m(900)}}) {
			t.Fatalf("%+v", r.Redirects)
		}
	})
	t.Run("an event with no overlap is retired, not redirected", func(t *testing.T) {
		r, _ := Reconcile([]Prior{prior(900, 0, 1)}, []Segment{seg(0, 7)}, nil, V1, sequence(1000))
		if len(r.Redirects) != 0 || r.Assignments[0].Reused || r.Assignments[0].Event != m(1001) {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("an isolated pair below the threshold is not the same event", func(t *testing.T) {
		// 1 of 10 shared, ranges far apart: .7*(1/19)+0 < .4
		var media []uint64
		for i := uint64(1); i <= 10; i++ {
			media = append(media, i)
		}
		other := append([]uint64{1}, 11, 12, 13, 14, 15, 16, 17, 18, 19)
		r, _ := Reconcile([]Prior{prior(900, 0, media...)}, []Segment{seg(100*time.Hour, other...)}, nil, V1, sequence(1000))
		if r.Assignments[0].Reused {
			t.Fatalf("kept an identity below the threshold: %+v", r)
		}
		if len(r.Redirects) != 1 {
			t.Fatalf("the overlap is redirected: %+v", r.Redirects)
		}
	})
	t.Run("a hard label keeps its event whatever the score", func(t *testing.T) {
		s := seg(100*time.Hour, 5)
		s.Hard = m(900)
		r, err := Reconcile([]Prior{prior(900, 0, 1)}, []Segment{s}, nil, V1, sequence(1000))
		if err != nil || r.Assignments[0].Event != m(900) || !r.Assignments[0].Reused {
			t.Fatalf("%+v, %v", r, err)
		}
		s.Hard = m(777)
		if _, err := Reconcile([]Prior{prior(900, 0, 1)}, []Segment{s}, nil, V1, sequence(1000)); !errors.Is(err, event.ErrConstraintConflict) {
			t.Fatalf("a label of no event = %v", err)
		}
	})
	t.Run("an exclude forbids the old identity", func(t *testing.T) {
		ex := []event.Constraint{{Kind: event.ConstraintExclude, Event: m(900), Left: m(1)}}
		r, _ := Reconcile([]Prior{prior(900, 0, 1)}, []Segment{seg(0, 1)}, ex, V1, sequence(1000))
		if r.Assignments[0].Reused || len(r.Redirects) != 0 {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("a user state wins a contested segment", func(t *testing.T) {
		a, b := prior(900, 0, 1), prior(901, 0, 1)
		b.HasUserState = true
		r, _ := Reconcile([]Prior{a, b}, []Segment{seg(0, 1)}, nil, V1, sequence(1000))
		if r.Assignments[0].Event != m(901) {
			t.Fatalf("%+v", r.Assignments)
		}
	})
	t.Run("no identifier is an error", func(t *testing.T) {
		if _, err := Reconcile(nil, []Segment{seg(0, 1)}, nil, V1, func() id.ID { return id.ID{} }); !errors.Is(err, event.ErrInvalid) {
			t.Fatal(err)
		}
	})
}

func TestPlanKeepsPresentationOfRetainedEvents(t *testing.T) {
	title := "Trip"
	old := prior(900, 0, 1, 2)
	old.TitleOverride, old.Hidden, old.CoverOverride, old.HasUserState = &title, true, m(2), true
	in := Input{Candidates: []Candidate{cand(1, 0), cand(2, time.Minute)}, Prior: []Prior{old}}
	plan, err := PlanProjection(in, V1, sequence(1000))
	if err != nil {
		t.Fatal(err)
	}
	e := plan.Events[0]
	if e.ID != m(900) || e.TitleOverride == nil || *e.TitleOverride != "Trip" || !e.Hidden || e.CoverOverride != m(2) {
		t.Fatalf("%+v", e)
	}
	if plan.Preview != (Preview{Retained: 1, Events: 1, Members: 2}) {
		t.Fatalf("%+v", plan.Preview)
	}
	// The override is dropped when its media item left the event.
	in.Candidates = []Candidate{cand(1, 0), cand(2, 24*time.Hour)}
	plan, _ = PlanProjection(in, V1, sequence(1000))
	for _, e := range plan.Events {
		if e.ID == m(900) && !e.CoverOverride.IsZero() && !contains(e.Segment.Media, e.CoverOverride) {
			t.Fatalf("override of a non-member kept: %+v", e)
		}
	}
}

func TestEvidenceNamesTheRun(t *testing.T) {
	got := Evidence(m(7))
	want := `{"algorithm_version":"events-v1","derivation_run_id":"` + m(7).String() + `"}`
	if got != want {
		t.Fatalf("%s", got)
	}
}

func TestProjectionKeyRoundTrips(t *testing.T) {
	k := ProjectionKey{Owner: 4, Source: 9, Version: 3}
	if got, err := ParseProjectionKey(k.Encode()); err != nil || got != k {
		t.Fatalf("%v, %v", got, err)
	}
	if k.Encode() != `{"projectionKind":"event","scope":"4","sourceRevision":9,"projectionVersion":3}` {
		t.Fatalf("the old argument document: %s", k.Encode())
	}
	for _, bad := range []string{``, `{}`, `{"projectionKind":"ocr","scope":"4","sourceRevision":9,"projectionVersion":3}`,
		`{"projectionKind":"event","scope":"x","sourceRevision":9,"projectionVersion":3}`,
		`{"projectionKind":"event","scope":"4","sourceRevision":0,"projectionVersion":3}`} {
		if _, err := ParseProjectionKey(bad); !errors.Is(err, event.ErrInvalid) {
			t.Fatalf("%q = %v", bad, err)
		}
	}
}

// randomInput is a reproducible owner: n media items on a few days, some with
// coordinates, some stacked, some videos. It has no audio: INV-21 (audio changes
// nothing) is a property of the facts read, tested over a real catalog in
// compose, since Plan takes the facts as already eligible.
func randomInput(r *rand.Rand, n int) []Candidate {
	var out []Candidate
	at := time.Duration(0)
	for i := 1; i <= n; i++ {
		at += time.Duration(r.IntN(8*60)) * time.Minute
		c := cand(uint64(i), at)
		if r.IntN(2) == 0 {
			c.Coordinate = &Coordinate{Latitude: 40 + r.Float64()*0.05, Longitude: -74 + r.Float64()*0.05}
		}
		if r.IntN(5) == 0 {
			c.Stack = id.Nth(uint64(500 + r.IntN(3)))
		}
		if r.IntN(7) == 0 {
			c.Kind = asset.KindVideo
		}
		out = append(out, c)
	}
	return out
}

// INV-20: every candidate is in exactly one segment, in time order inside it.
func TestSegmentsPartitionTheCandidates(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 1))
	for round := 0; round < 200; round++ {
		in := randomInput(r, r.IntN(60))
		r.Shuffle(len(in), func(i, j int) { in[i], in[j] = in[j], in[i] })
		segs, err := SegmentCandidates(in, nil, V1)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[id.ID]bool{}
		for _, s := range segs {
			if len(s.Media) == 0 || s.End.Before(s.Start) || !contains(s.Media, s.Cover) {
				t.Fatalf("round %d: bad segment %+v", round, s)
			}
			for _, x := range s.Media {
				if seen[x] {
					t.Fatalf("round %d: %v is in two segments", round, x)
				}
				seen[x] = true
			}
		}
		if len(seen) != len(in) {
			t.Fatalf("round %d: %d of %d placed", round, len(seen), len(in))
		}
		// the order of the input does not matter
		again, _ := SegmentCandidates(slices.Clone(in[:len(in):len(in)]), nil, V1)
		slices.Reverse(in)
		rev, _ := SegmentCandidates(in, nil, V1)
		if !sameSegments(again, rev) {
			t.Fatalf("round %d: the segmentation depends on the input order", round)
		}
	}
}

func priorOf(p Plan, created time.Time) []Prior {
	var out []Prior
	for _, e := range p.Events {
		pr := Prior{ID: e.ID, Media: slices.Clone(e.Segment.Media), Start: e.Segment.Start, End: e.Segment.End, CreatedAt: created}
		out = append(out, pr)
	}
	return out
}

// INV-22: a rebuild of a rebuild is a fixed point: the same events, no new
// identity, no redirect.
func TestPlanIsAFixedPoint(t *testing.T) {
	r := rand.New(rand.NewPCG(2, 2))
	for round := 0; round < 100; round++ {
		in := Input{Candidates: randomInput(r, 1+r.IntN(50))}
		p1, err := PlanProjection(in, V1, sequence(10_000))
		if err != nil {
			t.Fatal(err)
		}
		in.Prior = priorOf(p1, base)
		p2, err := PlanProjection(in, V1, sequence(20_000))
		if err != nil {
			t.Fatal(err)
		}
		if len(p2.Redirects) != 0 || p2.Preview.Created != 0 || p2.Preview.Retained != len(p1.Events) {
			t.Fatalf("round %d: second plan %+v", round, p2.Preview)
		}
		for i := range p1.Events {
			if p1.Events[i].ID != p2.Events[i].ID || !slices.Equal(p1.Events[i].Segment.Media, p2.Events[i].Segment.Media) {
				t.Fatalf("round %d: event %d moved", round, i)
			}
		}
	}
}

// INV-24 and INV-20 of every plan: identities are distinct, every redirect
// names a retired old event and an assigned new one, and nothing that was
// assigned is also redirected.
func TestPlanIdentitiesAndRedirectsAreSound(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 3))
	for round := 0; round < 100; round++ {
		in := Input{Candidates: randomInput(r, 1+r.IntN(40))}
		p1, _ := PlanProjection(in, V1, sequence(10_000))
		// Perturb: drop some media, add others, so identities are contested.
		var next []Candidate
		for _, c := range in.Candidates {
			if r.IntN(4) != 0 {
				next = append(next, c)
			}
		}
		next = append(next, randomInput(r, 5)[:3]...)
		for i := range next[len(next)-3:] {
			next[len(next)-3+i].Media = id.Nth(uint64(300 + i))
		}
		in.Prior, in.Candidates = priorOf(p1, base), next
		p2, err := PlanProjection(in, V1, sequence(20_000))
		if err != nil {
			t.Fatal(err)
		}
		assigned := map[id.ID]bool{}
		for _, e := range p2.Events {
			if assigned[e.ID] {
				t.Fatalf("round %d: %v assigned twice", round, e.ID)
			}
			assigned[e.ID] = true
		}
		oldIDs := map[id.ID]bool{}
		for _, p := range in.Prior {
			oldIDs[p.ID] = true
		}
		for _, e := range p2.Events {
			if e.Retained != oldIDs[e.ID] {
				t.Fatalf("round %d: %v retained=%v but known=%v", round, e.ID, e.Retained, oldIDs[e.ID])
			}
		}
		for _, rd := range p2.Redirects {
			if !oldIDs[rd.Old] || assigned[rd.Old] || !assigned[rd.New] {
				t.Fatalf("round %d: redirect %v -> %v", round, rd.Old, rd.New)
			}
		}
	}
}

func sameSegments(a, b []Segment) bool {
	return slices.EqualFunc(a, b, func(x, y Segment) bool {
		coord := (x.Coordinate == nil) == (y.Coordinate == nil) && (x.Coordinate == nil || *x.Coordinate == *y.Coordinate)
		return slices.Equal(x.Media, y.Media) && x.Start.Equal(y.Start) && x.End.Equal(y.End) &&
			x.Timezone == y.Timezone && coord && x.Hard == y.Hard && x.Cover == y.Cover
	})
}
