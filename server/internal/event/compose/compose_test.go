package compose_test

import (
	"errors"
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
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/work/states"
)

func TestCandidates(t *testing.T) {
	w := newWorld(t)
	late := w.add(w.alice, "late.jpg", asset.Photo, day.Add(2*time.Hour))
	early := w.add(w.alice, "early.jpg", asset.Photo, day)
	noTime := w.add(w.alice, "none.jpg", asset.Photo, time.Time{})
	song := w.add(w.alice, "song.mp3", asset.Audio, day)
	clip := w.add(w.alice, "clip.mp4", asset.Video, day.Add(time.Hour))
	w.locate(early, 35.68, 139.69)

	got, err := catalogtest.Read(t, w.d, compose.Candidates(owner.Of(w.alice), w.alice))
	if err != nil {
		t.Fatal(err)
	}
	var order []id.ID
	byID := map[id.ID]projection.Candidate{}
	for _, c := range got {
		order = append(order, c.Media)
		byID[c.Media] = c
	}
	if _, ok := byID[song.MediaItem]; ok {
		t.Fatal("audio is never a candidate (INV-21)")
	}
	// Capture order; the untimed one stands at its upload time, which is later.
	want := []id.ID{early.MediaItem, clip.MediaItem, late.MediaItem, noTime.MediaItem}
	if len(order) != len(want) {
		t.Fatalf("candidates = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("candidates = %v, want %v", order, want)
		}
	}
	e := byID[early.MediaItem]
	if !e.CapturedAt.Equal(day) || e.Coordinate == nil || e.Coordinate.Latitude != 35.68 || e.Coordinate.Longitude != 139.69 || e.Kind != asset.KindPhoto {
		t.Fatalf("early = %+v", e)
	}
	if c := byID[clip.MediaItem]; c.Kind != asset.KindVideo || c.Coordinate != nil || !c.Stack.IsZero() {
		t.Fatalf("clip = %+v", c)
	}
	if n := byID[noTime.MediaItem]; n.CapturedAt.IsZero() || n.Timezone != "" {
		t.Fatalf("untimed = %+v", n)
	}
}

func TestOffset(t *testing.T) {
	for in, want := range map[int64]string{0: "+00:00", 540: "+09:00", -90: "-01:30", 345: "+05:45", -840: "-14:00", 59: "+00:59"} {
		if got := compose.Offset(in); got != want {
			t.Errorf("Offset(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestPriorConstraintsAndSource(t *testing.T) {
	w := newWorld(t)
	scope := owner.Of(w.alice)
	a := w.add(w.alice, "a.jpg", asset.Photo, day).MediaItem
	b := w.add(w.alice, "b.jpg", asset.Photo, day.Add(time.Minute)).MediaItem
	c := w.add(w.alice, "c.jpg", asset.Photo, day.Add(48*time.Hour)).MediaItem
	w.add(w.alice, "song.mp3", asset.Audio, day)
	read := func() (projection.Input, uint64) {
		t.Helper()
		var in projection.Input
		var err error
		if in.Prior, err = catalogtest.Read(t, w.d, compose.Prior(scope, w.alice)); err != nil {
			t.Fatal(err)
		}
		if in.Constraints, err = catalogtest.Read(t, w.d, compose.Constraints(scope, w.alice)); err != nil {
			t.Fatal(err)
		}
		src, err := catalogtest.Read(t, w.d, compose.Source(scope, w.alice))
		if err != nil {
			t.Fatal(err)
		}
		return in, src
	}
	if in, src := read(); src != 0 || len(in.Prior) != 0 || len(in.Constraints) != 0 {
		t.Fatalf("a new owner: %+v, %d", in, src)
	}
	ev1, ev2 := id.Nth(800), id.Nth(801)
	title := "Trip"
	if _, err := catalogtest.Write(t, w.d, store.Events{}.Publish(scope, w.alice, store.Publication{Events: []store.PublishedEvent{
		{ID: ev1, Start: day, End: day.Add(time.Minute), Members: []id.ID{a, b}, GeneratedCover: a},
		{ID: ev2, Start: day.Add(48 * time.Hour), End: day.Add(48 * time.Hour), Members: []id.ID{c}, GeneratedCover: c},
	}})); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, store.Events{}.PatchUserState(scope, w.alice, ev1, store.UserState{Title: &title, Cover: b, Hidden: true})); err != nil {
		t.Fatal(err)
	}
	// A merge writes an include per moved member and a must_link per pair.
	if _, err := catalogtest.Write(t, w.d, store.Events{}.Merge(scope, w.alice, []id.ID{ev1, ev2}, ev1)); err != nil {
		t.Fatal(err)
	}
	in, src := read()
	if src < 2 {
		t.Fatalf("the edits moved the source revision: %d", src)
	}
	if len(in.Prior) != 1 {
		t.Fatalf("one active event after the merge: %+v", in.Prior)
	}
	p := in.Prior[0]
	if p.ID != ev1 || len(p.Media) != 3 || p.TitleOverride == nil || *p.TitleOverride != "Trip" || !p.Hidden || p.CoverOverride != b || !p.HasUserState {
		t.Fatalf("prior = %+v", p)
	}
	if !p.Start.Equal(day) || !p.End.Equal(day.Add(48*time.Hour)) || p.CreatedAt.IsZero() {
		t.Fatalf("prior range = %v..%v created %v", p.Start, p.End, p.CreatedAt)
	}
	kinds := map[event.ConstraintKind]int{}
	for _, k := range in.Constraints {
		kinds[k.Kind]++
		switch k.Kind {
		case event.ConstraintInclude:
			if k.Event != ev1 || k.Left.IsZero() || !k.Right.IsZero() {
				t.Fatalf("include = %+v", k)
			}
		case event.ConstraintMustLink:
			if !k.Event.IsZero() || k.Left.IsZero() || k.Right.IsZero() {
				t.Fatalf("must_link = %+v", k)
			}
		case event.ConstraintExclude, event.ConstraintCannotLink:
		}
	}
	if kinds[event.ConstraintInclude] == 0 || kinds[event.ConstraintMustLink] == 0 {
		t.Fatalf("constraints = %v", kinds)
	}
}

func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	w.add(w.alice, "a.jpg", asset.Photo, day)
	w.add(w.bob, "b1.jpg", asset.Photo, day)
	w.add(w.bob, "b2.jpg", asset.Photo, day.Add(time.Hour))
	n := func(sc owner.Scope, u owner.UserID) (int, error) {
		got, err := catalogtest.Read(t, w.d, compose.Candidates(sc, u))
		return len(got), err
	}
	if got, err := n(owner.Of(w.alice), w.alice); err != nil || got != 1 {
		t.Fatalf("alice sees %d, %v", got, err)
	}
	if got, err := n(owner.Of(w.bob), w.bob); err != nil || got != 2 {
		t.Fatalf("bob sees %d, %v", got, err)
	}
	// A scope that does not see the owner reads nothing, in every read.
	for name, sc := range map[string]owner.Scope{"bob's scope": owner.Of(w.bob), "no scope": {}} {
		if _, err := n(sc, w.alice); !errors.Is(err, store.ErrAccessDenied) {
			t.Fatalf("%s reading alice = %v", name, err)
		}
		if _, err := catalogtest.Read(t, w.d, compose.Prior(sc, w.alice)); !errors.Is(err, store.ErrAccessDenied) {
			t.Fatalf("%s reading alice's events = %v", name, err)
		}
		if _, err := catalogtest.Read(t, w.d, compose.Constraints(sc, w.alice)); !errors.Is(err, store.ErrAccessDenied) {
			t.Fatalf("%s reading alice's corrections = %v", name, err)
		}
		if _, err := catalogtest.Read(t, w.d, compose.Source(sc, w.alice)); !errors.Is(err, store.ErrAccessDenied) {
			t.Fatalf("%s reading alice's revision = %v", name, err)
		}
		if _, err := catalogtest.Read(t, w.d, compose.Facts(sc, w.alice)); !errors.Is(err, store.ErrAccessDenied) {
			t.Fatalf("%s reading alice's facts = %v", name, err)
		}
		if _, err := catalogtest.Read(t, w.d, compose.Stacks(sc, w.alice)); !errors.Is(err, store.ErrAccessDenied) {
			t.Fatalf("%s reading alice's stacks = %v", name, err)
		}
	}
	if got, err := n(owner.System(), w.alice); err != nil || got != 1 {
		t.Fatalf("the system scope: %d, %v", got, err)
	}
	if _, err := n(owner.Of(w.alice), 0); err == nil {
		t.Fatal("no owner")
	}
}

func TestDue(t *testing.T) {
	w := newWorld(t)
	due := func() states.Plan {
		t.Helper()
		p, err := catalogtest.Read(t, w.d, compose.Due())
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := due(); len(p.Due) != 0 || !p.Next.IsZero() {
		t.Fatalf("nothing is pending yet: %+v", p)
	}
	for _, u := range []owner.UserID{w.alice, w.bob} {
		if _, err := catalogtest.Write(t, w.d, store.MarkFactsChanged(owner.Of(u), u, "test")); err != nil {
			t.Fatal(err)
		}
	}
	p := due()
	if len(p.Due) != 2 {
		t.Fatalf("both owners are due: %+v", p)
	}
	d := p.Due[0]
	key, err := projection.ParseProjectionKey(d.Key)
	if err != nil || key.Source != 1 || key.Version != 1 {
		t.Fatalf("key %q = %+v, %v", d.Key, key, err)
	}
	if d.Kind != "rebuild_projection_batch" || d.Group != "event" || d.Priority != states.Background {
		t.Fatalf("delivery = %+v", d)
	}
	// E92: a paused owner is skipped, not delivered and failed.
	if _, err := catalogtest.Write(t, w.d, store.OwnerState{}.SetPaused(owner.Of(w.alice), w.alice, true)); err != nil {
		t.Fatal(err)
	}
	p = due()
	if len(p.Due) != 1 {
		t.Fatalf("a paused owner is skipped: %+v", p)
	}
	if k, _ := projection.ParseProjectionKey(p.Due[0].Key); k.Owner != w.bob {
		t.Fatalf("delivered %+v", k)
	}
	// Unpaused, it is due again.
	if _, err := catalogtest.Write(t, w.d, store.OwnerState{}.SetPaused(owner.Of(w.alice), w.alice, false)); err != nil {
		t.Fatal(err)
	}
	if got := len(due().Due); got != 2 {
		t.Fatalf("due after unpause = %d", got)
	}
	// A forced request is interactive; an applied row is not due.
	if _, err := catalogtest.Write(t, w.d, store.RebuildRuns{}.Request(owner.Of(w.bob), w.bob)); err != nil {
		t.Fatal(err)
	}
	var bob states.Insert
	for _, d := range due().Due {
		if k, _ := projection.ParseProjectionKey(d.Key); k.Owner == w.bob {
			bob = d
		}
	}
	if bob.Priority != states.Interactive {
		t.Fatalf("a rebuild request is interactive: %+v", bob)
	}
	k, _ := projection.ParseProjectionKey(bob.Key)
	if out, err := catalogtest.Write(t, w.d, store.Pipeline{}.Commit(owner.Of(w.bob), w.bob, k.Source, k.Version)); err != nil || out != event.CommitApplied {
		t.Fatalf("commit = %v, %v", out, err)
	}
	if p := due(); len(p.Due) != 1 {
		t.Fatalf("an applied row is not due: %+v", p)
	}
}

// TestStacksAndFacts reads a real stack made by the stack store: the members
// map to their stack, the candidates carry it, Facts holds the owner's two
// rows, and bob's stacks are not alice's.
func TestStacksAndFacts(t *testing.T) {
	w := newWorld(t)
	a := w.add(w.alice, "a.jpg", asset.Photo, day)
	b := w.add(w.alice, "b.jpg", asset.Photo, day.Add(48*time.Hour))
	c := w.add(w.alice, "c.jpg", asset.Photo, day.Add(96*time.Hour))
	bobs := w.add(w.bob, "bob.jpg", asset.Photo, day)
	scope := owner.Of(w.alice)

	info, err := catalogtest.Write(t, w.d, stackstore.Stacks{}.CreateManual(scope, []id.ID{a.Asset, b.Asset}))
	if err != nil {
		t.Fatalf("create stack: %v", err)
	}
	got, err := catalogtest.Read(t, w.d, compose.Stacks(scope, w.alice))
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[a.MediaItem] != info.ID || got[b.MediaItem] != info.ID {
		t.Fatalf("stacks = %v, want a and b in %v", got, info.ID)
	}
	if other, err := catalogtest.Read(t, w.d, compose.Stacks(owner.Of(w.bob), w.bob)); err != nil || len(other) != 0 || other[bobs.MediaItem] != (id.ID{}) {
		t.Fatalf("bob's stacks = %v, %v", other, err)
	}

	in, err := catalogtest.Read(t, w.d, compose.Facts(scope, w.alice))
	if err != nil {
		t.Fatal(err)
	}
	stackOf := map[id.ID]id.ID{}
	for _, cd := range in.Candidates {
		stackOf[cd.Media] = cd.Stack
	}
	if len(in.Candidates) != 3 || stackOf[a.MediaItem] != info.ID || stackOf[b.MediaItem] != info.ID || !stackOf[c.MediaItem].IsZero() {
		t.Fatalf("candidates = %+v", in.Candidates)
	}
	// The stack's creation invalidated the owner's events in its own
	// transaction (INV-22): both rows are in the snapshot and agree.
	if in.Owner == nil || in.Pipeline == nil || in.Source != in.Owner.SourceRevision || in.Pipeline.Source != in.Owner.SourceRevision || in.Source == 0 {
		t.Fatalf("owner %+v, pipeline %+v, source %d", in.Owner, in.Pipeline, in.Source)
	}
	// A stack keeps its members in one event across a gap that would split them.
	plan, err := projection.PlanProjection(in, projection.V1, (&id.Sequence{}).New)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Events) != 2 {
		t.Fatalf("events = %d, want the stack's two members together and the third apart", len(plan.Events))
	}
	// An owner with no rows reads none.
	empty, err := catalogtest.Read(t, w.d, compose.Facts(owner.Of(w.bob), w.bob))
	if err != nil || empty.Owner != nil || empty.Pipeline != nil || empty.Source != 0 {
		t.Fatalf("bob's facts = %+v, %v", empty, err)
	}
}

// TestDueReadsWhatTheHandlerCompares: a pending row whose owner revision is not
// the row's source is not due (the handler would find it superseded, and
// nothing would change that: DESIGN 7.3, amendment 440).
func TestDueReadsWhatTheHandlerCompares(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	if _, err := catalogtest.Write(t, w.d, store.MarkFactsChanged(sc, w.alice, "test")); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogtest.Write(t, w.d, store.Pipeline{}.Request(sc, w.alice, event.PipeOnFactChanged, 9)); err != nil {
		t.Fatal(err)
	}
	if p, err := catalogtest.Read(t, w.d, compose.Due()); err != nil || len(p.Due) != 0 {
		t.Fatalf("a row ahead of its owner's revision is not due: %+v, %v", p, err)
	}
	// The revision catches up: due at the row's source.
	for i := 0; i < 8; i++ {
		if _, err := catalogtest.Write(t, w.d, store.MarkFactsChanged(sc, w.alice, "test")); err != nil {
			t.Fatal(err)
		}
	}
	p, err := catalogtest.Read(t, w.d, compose.Due())
	if err != nil || len(p.Due) != 1 {
		t.Fatalf("due = %+v, %v", p, err)
	}
	if k, _ := projection.ParseProjectionKey(p.Due[0].Key); k.Source != 9 {
		t.Fatalf("key = %+v", k)
	}
}
