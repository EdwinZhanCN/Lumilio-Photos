package compose_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/event/projection"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// The storage steps of a whole delivery on real transactions, in the handler's
// order: the facts in one snapshot (compose.Facts), the admission
// (projection.Admit, the handler's own function), the plan, and the commit
// (Pipeline.CommitPublication). This is not the handler: ops.Projection, with
// its mapping of outcomes, is run over a real catalog in internal/event/ops,
// which compose cannot import (rule direction).

// delivery is one delivery's work: facts, plan, publish and commit, at the
// pipeline row's (source, version). stale is the commit's answer or the
// source mismatch.
type delivery struct {
	w   *world
	ids *id.Sequence
	// beforeCommit runs between the facts read and the commit: a fact moving
	// while the projection is computed.
	beforeCommit func()
}

func newDelivery(w *world) *delivery {
	ids := &id.Sequence{}
	for i := 0; i < 5000; i++ {
		ids.New() // event identities are drawn apart from the fixtures'
	}
	return &delivery{w: w, ids: ids}
}

func (p *delivery) photo(name string, offset time.Duration) id.ID {
	p.w.t.Helper()
	in := p.w.add(p.w.alice, name, asset.Photo, day.Add(offset))
	p.changed()
	return in.MediaItem
}

func (p *delivery) changed() {
	p.w.t.Helper()
	if _, err := catalogtest.Write(p.w.t, p.w.d, store.MarkFactsChanged(owner.Of(p.w.alice), p.w.alice, "test")); err != nil {
		p.w.t.Fatal(err)
	}
}

func (p *delivery) row() event.Pipeline {
	p.w.t.Helper()
	row, err := catalogtest.Read(p.w.t, p.w.d, store.Pipeline{}.Get(owner.Of(p.w.alice), p.w.alice))
	if err != nil || row == nil {
		p.w.t.Fatalf("pipeline row: %v, %v", row, err)
	}
	return *row
}

// run delivers the row as it is now; it is the handler without its outcome type.
func (p *delivery) run() (event.CommitOutcome, error) { return p.runKey(p.row()) }

func (p *delivery) runKey(row event.Pipeline) (event.CommitOutcome, error) {
	t, d, u := p.w.t, p.w.d, p.w.alice
	scope := owner.Of(u)
	in, err := catalogtest.Read(t, d, compose.Facts(scope, u))
	if err != nil {
		return 0, err
	}
	adm, err := projection.Admit(in.Pipeline, in.Owner, projection.ProjectionKey{Owner: u, Source: row.Source, Version: row.Version})
	if err != nil {
		return 0, err
	}
	switch adm {
	case projection.AlreadyApplied:
		return event.CommitDuplicate, nil
	case projection.Superseded:
		return event.CommitStale, nil
	case projection.Compute:
	}
	plan, err := projection.PlanProjection(in, projection.V1, p.ids.New)
	if err != nil {
		return 0, err
	}
	pub := compose.Publication(plan, p.ids.New())
	if p.beforeCommit != nil {
		f := p.beforeCommit
		p.beforeCommit = nil
		f()
	}
	return catalogtest.Write(t, d, store.Pipeline{}.CommitPublication(scope, u, row.Source, row.Version, pub))
}

func (p *delivery) mustRun() {
	p.w.t.Helper()
	if out, err := p.run(); err != nil || out != event.CommitApplied {
		p.w.t.Fatalf("delivery = %v, %v", out, err)
	}
}

func (p *delivery) events() []event.Event {
	p.w.t.Helper()
	var out []event.Event
	for _, ev := range p.w.active(p.w.alice) {
		e, err := catalogtest.Read(p.w.t, p.w.d, store.Events{}.Get(owner.Of(p.w.alice), p.w.alice, ev))
		if err != nil || e == nil {
			p.w.t.Fatalf("event %v: %v", ev, err)
		}
		out = append(out, *e)
	}
	return out
}

func (p *delivery) members(ev id.ID) []id.ID {
	p.w.t.Helper()
	ms, err := catalogtest.Read(p.w.t, p.w.d, store.Events{}.Members(owner.Of(p.w.alice), p.w.alice, ev))
	if err != nil {
		p.w.t.Fatal(err)
	}
	var out []id.ID
	for _, m := range ms {
		out = append(out, m.Media)
	}
	return out
}

func sameEvents(a, b []event.Event) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || !a[i].UpdatedAt.Equal(b[i].UpdatedAt) || a[i].Status != b[i].Status {
			return false
		}
	}
	return true
}

func TestProjectionPublishesAndApplies(t *testing.T) {
	p := newDelivery(newWorld(t))
	w := p.w
	a := p.photo("a.jpg", 0)
	b := p.photo("b.jpg", time.Minute)
	c := p.photo("c.jpg", 48*time.Hour)
	if row := p.row(); event.PipelineOf(&row) != event.PipePending {
		t.Fatalf("pending before: %v", event.PipelineOf(&row))
	}
	p.mustRun()
	evs := p.events()
	if len(evs) != 2 {
		t.Fatalf("events = %d", len(evs))
	}
	if got := p.members(evs[0].ID); len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("first event's members = %v", got)
	}
	if got := p.members(evs[1].ID); len(got) != 1 || got[0] != c {
		t.Fatalf("second event's members = %v", got)
	}
	if evs[0].GeneratedCover != a || evs[1].GeneratedCover != c || evs[0].Algorithm != event.AlgorithmVersion {
		t.Fatalf("covers/algorithm: %+v", evs)
	}
	row := p.row()
	st, _ := catalogtest.Read(t, w.d, store.OwnerState{}.Get(owner.Of(w.alice), w.alice))
	if event.PipelineOf(&row) != event.PipeApplied || st.PublishedRevision != st.SourceRevision {
		t.Fatalf("pipeline %v, owner state %+v", event.PipelineOf(&row), st)
	}
	// The same delivery again is a duplicate: nothing is written.
	before := p.events()
	if out, err := p.runKey(row); err != nil || out != event.CommitDuplicate {
		t.Fatalf("duplicate = %v, %v", out, err)
	}
	if !sameEvents(before, p.events()) {
		t.Fatal("a duplicate delivery wrote")
	}
}

// INV-22: a rebuild after an edit keeps the edit, and a rebuild of a rebuild
// changes nothing.
func TestProjectionKeepsEditsAndIsAFixedPoint(t *testing.T) {
	p := newDelivery(newWorld(t))
	w := p.w
	a := p.photo("a.jpg", 0)
	p.photo("b.jpg", time.Minute)
	p.mustRun()
	ev := p.events()[0]
	title := "Beach"
	if _, err := catalogtest.Write(t, w.d, store.Events{}.PatchUserState(owner.Of(w.alice), w.alice, ev.ID, store.UserState{Title: &title, Cover: a, Hidden: true})); err != nil {
		t.Fatal(err)
	}
	// the edit moved the source revision, so a projection is pending again
	p.mustRun()
	evs := p.events()
	if len(evs) != 1 || evs[0].ID != ev.ID || evs[0].TitleOverride == nil || *evs[0].TitleOverride != "Beach" || !evs[0].Hidden || evs[0].CoverOverride != a {
		t.Fatalf("the edit was reverted: %+v", evs)
	}
	// and a fact that changes nothing the topology depends on is a fixed point
	p.changed()
	p.mustRun()
	if got := p.events(); len(got) != 1 || got[0].ID != ev.ID || got[0].TitleOverride == nil {
		t.Fatalf("not a fixed point: %+v", got)
	}
}

func TestProjectionSplitAndMergeKeepIdentitiesAndRedirect(t *testing.T) {
	p := newDelivery(newWorld(t))
	w := p.w
	p.photo("a.jpg", 0)
	p.photo("b.jpg", time.Hour)
	p.mustRun()
	one := p.events()
	if len(one) != 1 {
		t.Fatalf("one event: %d", len(one))
	}
	// A photo 13 hours before and one 14 hours after: past the 12 hour gap, so
	// three events, and the middle one keeps the old identity.
	p.photo("early.jpg", -13*time.Hour)
	p.photo("late.jpg", 14*time.Hour)
	p.mustRun()
	evs := p.events()
	if len(evs) != 3 || evs[1].ID != one[0].ID {
		t.Fatalf("identity not kept: %+v", evs)
	}
	// Photos every two hours between them join the three into one: one identity
	// survives and the other two are redirected to it, once each.
	for _, h := range []int{-11, -9, -7, -5, -3, -1, 3, 5, 7, 9, 11, 13} {
		p.photo(fmt.Sprintf("fill%d.jpg", h), time.Duration(h)*time.Hour)
	}
	p.mustRun()
	merged := p.events()
	if len(merged) != 1 {
		t.Fatalf("one event again: %d", len(merged))
	}
	rows := w.redirects(w.alice)
	if len(rows) != 2 {
		t.Fatalf("redirects = %v, want the two absorbed events", rows)
	}
	for o, n := range rows {
		if n != merged[0].ID || o == n {
			t.Fatalf("redirect %v -> %v, survivor %v", o, n, merged[0].ID)
		}
	}
	// INV-20: every media item is in exactly one event.
	if got := len(p.members(merged[0].ID)); got != 16 {
		t.Fatalf("members = %d, want 16", got)
	}
}

// A redirected event is never re-pointed by a later projection (amendment 436):
// the rows stay as they were written.
func TestProjectionNeverRepointsARedirect(t *testing.T) {
	p := newDelivery(newWorld(t))
	w := p.w
	p.photo("a.jpg", 0)
	p.photo("b.jpg", -13*time.Hour)
	p.mustRun()
	if len(p.events()) != 2 {
		t.Fatal("two events")
	}
	for _, h := range []int{-11, -9, -7, -5, -3, -1} {
		p.photo(fmt.Sprintf("bridge%d.jpg", h), time.Duration(h)*time.Hour)
	}
	p.mustRun()
	first := w.redirects(w.alice)
	if len(first) != 1 {
		t.Fatalf("one absorbed event: %v", first)
	}
	// A far later photo does not touch the rows of the first merge.
	p.photo("later.jpg", 100*time.Hour)
	p.mustRun()
	after := w.redirects(w.alice)
	for o, n := range first {
		if after[o] != n {
			t.Fatalf("redirect of %v moved from %v to %v", o, n, after[o])
		}
	}
}

func TestProjectionRefusals(t *testing.T) {
	t.Run("facts that moved on since the delivery was derived are stale", func(t *testing.T) {
		p := newDelivery(newWorld(t))
		p.photo("a.jpg", 0)
		old := p.row()
		p.photo("b.jpg", time.Minute)
		if out, err := p.runKey(old); err != nil || out != event.CommitStale {
			t.Fatalf("outcome = %v, %v", out, err)
		}
		if len(p.events()) != 0 {
			t.Fatal("a stale delivery published")
		}
		if got := p.row(); event.PipelineOf(&got) != event.PipePending {
			t.Fatal("a stale delivery moved the row")
		}
	})
	t.Run("a fact that moves between the read and the commit is stale (INV-22)", func(t *testing.T) {
		p := newDelivery(newWorld(t))
		p.photo("a.jpg", 0)
		p.beforeCommit = p.changed
		if out, err := p.run(); err != nil || out != event.CommitStale {
			t.Fatalf("outcome = %v, %v", out, err)
		}
		if len(p.events()) != 0 {
			t.Fatal("published at an older revision")
		}
		p.mustRun() // the next delivery computes at the new revision
		if len(p.events()) != 1 {
			t.Fatal("not published")
		}
	})
	t.Run("a paused owner is stale at the commit", func(t *testing.T) {
		p := newDelivery(newWorld(t))
		w := p.w
		p.photo("a.jpg", 0)
		if _, err := catalogtest.Write(t, w.d, store.OwnerState{}.SetPaused(owner.Of(w.alice), w.alice, true)); err != nil {
			t.Fatal(err)
		}
		if out, err := p.run(); err != nil || out != event.CommitStale || len(p.events()) != 0 {
			t.Fatalf("outcome = %v, %v", out, err)
		}
		if row := p.row(); event.PipelineOf(&row) != event.PipePending {
			t.Fatal("the pause moved the row")
		}
	})
	// B13: a correction the projection cannot honour leaves the row pending,
	// with no terminal error; the delivery fails and is tried again.
	t.Run("corrections that cannot all hold fail the delivery and the row stays pending", func(t *testing.T) {
		p := newDelivery(newWorld(t))
		w := p.w
		scope := owner.Of(w.alice)
		p.photo("a.jpg", 0)
		p.photo("b.jpg", 48*time.Hour)
		p.mustRun()
		evs := p.events()
		// merge two events, then split between them: the merge's must_link and
		// the split's cannot_link of the same pair.
		if _, err := catalogtest.Write(t, w.d, store.Events{}.Merge(scope, w.alice, []id.ID{evs[0].ID, evs[1].ID}, evs[0].ID)); err != nil {
			t.Fatal(err)
		}
		ms := p.members(evs[0].ID)
		if _, err := catalogtest.Write(t, w.d, store.Events{}.Split(scope, w.alice, evs[0].ID, ms[1])); err != nil {
			t.Fatal(err)
		}
		if _, err := p.run(); err == nil || !errors.Is(err, event.ErrConstraintConflict) {
			t.Fatalf("delivery = %v", err)
		}
		row := p.row()
		if event.PipelineOf(&row) != event.PipePending || row.TerminalError != "" {
			t.Fatalf("row = %+v", row)
		}
	})
}

func TestPublicationOfAPlan(t *testing.T) {
	title := "T"
	plan := projection.Plan{
		Events: []projection.Planned{{ID: id.Nth(1), Segment: projection.Segment{Media: []id.ID{id.Nth(5), id.Nth(6)}, Start: day, End: day.Add(time.Hour), Timezone: "+01:00", Cover: id.Nth(5)},
			TitleOverride: &title, Hidden: true, CoverOverride: id.Nth(6)}},
		Redirects: []event.Redirect{{Old: id.Nth(2), New: id.Nth(1)}},
	}
	pub := compose.Publication(plan, id.Nth(9))
	if pub.DerivationRun != id.Nth(9) || pub.Evidence != projection.Evidence(id.Nth(9)) || len(pub.Events) != 1 || len(pub.Redirects) != 1 {
		t.Fatalf("%+v", pub)
	}
	e := pub.Events[0]
	if e.ID != id.Nth(1) || e.Timezone != "+01:00" || e.GeneratedCover != id.Nth(5) || e.CoverOverride != id.Nth(6) || !e.Hidden || *e.TitleOverride != "T" || len(e.Members) != 2 {
		t.Fatalf("%+v", e)
	}
}

// INV-21: event.Eligible is the one predicate; audio changes no output. Over
// random catalogs of photos and videos, with a first publish so the facts hold
// a prior, the facts read the handler uses (compose.Facts) and the plan made
// from them are the same before and after audio assets are added, at the same
// instants and places as the photos and videos.
func TestAudioChangesNoProjectionOutput(t *testing.T) {
	for round := uint64(0); round < 10; round++ {
		r := rand.New(rand.NewPCG(round, 21))
		w := newWorld(t)
		scope, u := owner.Of(w.alice), w.alice
		for i, n := 0, 4+r.IntN(20); i < n; i++ {
			typ := asset.Photo
			if r.IntN(4) == 0 {
				typ = asset.Video
			}
			a := w.add(u, fmt.Sprintf("m%d", i), typ, day.Add(time.Duration(r.IntN(100*60))*time.Minute))
			if r.IntN(2) == 0 {
				w.locate(a, 40+r.Float64()*0.05, -74+r.Float64()*0.05)
			}
		}
		plan := func() (projection.Input, projection.Plan) {
			t.Helper()
			in, err := catalogtest.Read(t, w.d, compose.Facts(scope, u))
			if err != nil {
				t.Fatal(err)
			}
			ids := &id.Sequence{}
			for i := 0; i < 5000; i++ {
				ids.New()
			}
			p, err := projection.PlanProjection(in, projection.V1, ids.New)
			if err != nil {
				t.Fatal(err)
			}
			return in, p
		}
		in0, p0 := plan()
		if len(in0.Candidates) == 0 {
			t.Fatalf("round %d: no candidates", round)
		}
		if _, err := catalogtest.Write(t, w.d, store.Events{}.Publish(scope, u, compose.Publication(p0, id.Nth(9000)))); err != nil {
			t.Fatal(err)
		}
		before, planBefore := plan()
		for i, n := 0, 1+r.IntN(8); i < n; i++ {
			a := w.add(u, fmt.Sprintf("song%d", i), asset.Audio, day.Add(time.Duration(r.IntN(100*60))*time.Minute))
			if r.IntN(2) == 0 {
				w.locate(a, 40+r.Float64()*0.05, -74+r.Float64()*0.05)
			}
		}
		after, planAfter := plan()
		if !same(before, after) {
			t.Fatalf("round %d: the facts changed when audio was added", round)
		}
		if !same(planBefore, planAfter) {
			t.Fatalf("round %d: the plan changed when audio was added", round)
		}
	}
}

// same compares two values by their JSON, which holds every exported field.
func same(a, b any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(x) == string(y)
}
