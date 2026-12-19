package compose_test

import (
	"errors"
	"slices"
	"testing"

	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/compose"
	peoplestore "lumilio.dev/server/internal/people/store"
)

// A core face in no person founds one: the person is created, the face
// assigned and the person refreshed in the one commit of Publish.
func TestPublishFoundsAPerson(t *testing.T) {
	w := newWorld(t)
	_, a := w.photo(w.alice, "a.jpg", 0.9, near1)
	w.photo(w.alice, "b.jpg", 0.9, near2)
	w.photo(w.alice, "c.jpg", 0.9, near3)
	plan := w.plan(w.alice, a)

	got := must(w, compose.Publish(owner.Of(w.alice), w.alice, space, plan, people.RecognizeCore))
	if len(got.Created) != 1 || len(got.Joined) != 0 || got.Deferred {
		t.Fatalf("published %+v, want one person founded", got)
	}
	c := got.Created[0]
	if of := w.clusterOf(a); of[a] != c {
		t.Fatalf("face %d is in person %d, want the founded %d", a, of[a], c)
	}
	p := view(w, clusters.Get(owner.Of(w.alice), c, id.ID{}))
	if p.Owner != w.alice || p.CoverFace != a || p.MemberCount != 1 {
		t.Fatalf("person %+v, want alice's with face %d", p, a)
	}
}

// A core face whose nearest neighbour is in a person joins it, and the
// person is refreshed in the same transaction: the better face becomes its
// representative.
func TestPublishJoinsAndRefreshes(t *testing.T) {
	w := newWorld(t)
	_, a := w.photo(w.alice, "a.jpg", 0.95, near1)
	_, b := w.photo(w.alice, "b.jpg", 0.8, near2)
	w.photo(w.alice, "c.jpg", 0.8, near3)
	p := w.person(w.alice, b)
	if w.representative(p) != b {
		t.Fatal("the person's representative is not its one face")
	}
	plan := w.plan(w.alice, a)

	got := must(w, compose.Publish(owner.Of(w.alice), w.alice, space, plan, people.RecognizeCore))
	if len(got.Created) != 0 || !slices.Equal(got.Joined, []people.ClusterID{p}) || got.Deferred {
		t.Fatalf("published %+v, want a join of %d", got, p)
	}
	if of := w.clusterOf(a); of[a] != p {
		t.Fatalf("face %d is in person %d, want %d", a, of[a], p)
	}
	if r := w.representative(p); r != a {
		t.Fatalf("representative %d, want the joined face %d (refreshed)", r, a)
	}
}

// A face with too few neighbours is deferred in RecognizeCore and writes
// nothing; RecognizeJoin then joins it to its nearest neighbour's person.
func TestPublishDefersThenJoins(t *testing.T) {
	w := newWorld(t)
	_, a := w.photo(w.alice, "a.jpg", 0.9, near1)
	_, b := w.photo(w.alice, "b.jpg", 0.9, near2)
	p := w.person(w.alice, b)
	plan := w.plan(w.alice, a)

	got := must(w, compose.Publish(owner.Of(w.alice), w.alice, space, plan, people.RecognizeCore))
	if !got.Deferred || len(got.Created)+len(got.Joined) != 0 {
		t.Fatalf("core pass %+v, want deferred", got)
	}
	got = must(w, compose.Publish(owner.Of(w.alice), w.alice, space, plan, people.RecognizeJoin))
	if got.Deferred || !slices.Equal(got.Joined, []people.ClusterID{p}) {
		t.Fatalf("join pass %+v, want a join of %d", got, p)
	}
}

// A face gone since the plan (a re-detection deleted it) is not published:
// nothing is written.
func TestPublishFaceGoneWritesNothing(t *testing.T) {
	w := newWorld(t)
	in, a := w.photo(w.alice, "a.jpg", 0.9, near1)
	w.photo(w.alice, "b.jpg", 0.9, near2)
	w.photo(w.alice, "c.jpg", 0.9, near3)
	plan := w.plan(w.alice, a)
	must(w, faces.Replace(owner.System(), in.Asset, peoplestore.FaceResult{Model: "m", Space: space, Repository: w.repo[w.alice]}))
	before := []int64{w.rows("face_clusters"), w.rows("face_cluster_members")}

	got := must(w, compose.Publish(owner.Of(w.alice), w.alice, space, plan, people.RecognizeCore))
	if len(got.Created)+len(got.Joined) != 0 || got.Deferred {
		t.Fatalf("published %+v for a face that is gone", got)
	}
	if after := []int64{w.rows("face_clusters"), w.rows("face_cluster_members")}; !slices.Equal(after, before) {
		t.Fatalf("people and members %v, want %v", after, before)
	}
}

// A face whose Asset was trashed since the plan is still published, as the old
// GetFaceItemByID read it in any state (amendment 564 item 1).
func TestPublishFaceOfATrashedAsset(t *testing.T) {
	w := newWorld(t)
	in, a := w.photo(w.alice, "a.jpg", 0.9, near1)
	w.photo(w.alice, "b.jpg", 0.9, near2)
	w.photo(w.alice, "c.jpg", 0.9, near3)
	plan := w.plan(w.alice, a)
	w.trash(in)

	got := must(w, compose.Publish(owner.Of(w.alice), w.alice, space, plan, people.RecognizeCore))
	if len(got.Created) != 1 {
		t.Fatalf("published %+v, want the face of the trashed Asset to found a person", got)
	}
	if of := w.clusterOf(a); of[a] != got.Created[0] {
		t.Fatalf("face %d is in person %d, want %d", a, of[a], got.Created[0])
	}
}

// A refusal of Members.Assign (the person founded is another owner's than the
// face) rolls the whole transaction back: no person row is left.
func TestPublishRefusalLeavesNoPerson(t *testing.T) {
	w := newWorld(t)
	_, a := w.photo(w.alice, "a.jpg", 0.9, near1)
	w.photo(w.alice, "b.jpg", 0.9, near2)
	w.photo(w.alice, "c.jpg", 0.9, near3)
	plan := w.plan(w.alice, a)

	_, err := catalogtest.Write(t, w.d, compose.Publish(owner.Everyone(), w.bob, space, plan, people.RecognizeCore))
	if !errors.Is(err, people.ErrCrossOwner) {
		t.Fatalf("publish: %v, want ErrCrossOwner", err)
	}
	if n := w.rows("face_clusters"); n != 0 {
		t.Fatalf("%d person rows left by a refused publish", n)
	}
	if n := w.rows("face_cluster_members"); n != 0 {
		t.Fatalf("%d members left by a refused publish", n)
	}
}

// Finish refreshes the last person and clears the fence only while it names
// its own rebuild; with no person it only clears.
func TestFinish(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	_, a := w.photo(w.alice, "a.jpg", 0.95, near1)
	_, b := w.photo(w.alice, "b.jpg", 0.8, near2)
	p := w.person(w.alice, b)
	must(w, members.Assign(owner.System(), p, a, 0.9)) // not refreshed: b is still its representative
	mine, other := people.Fence{Rebuild: id.Nth(1)}, people.Fence{Rebuild: id.Nth(2)}

	must(w, fence.Set(owner.System(), other))
	if cleared := must(w, compose.Finish(sc, mine, nil)); cleared {
		t.Fatal("Finish cleared another rebuild's fence")
	}
	if f := view(w, fence.Get(owner.System())); f == nil || *f != other {
		t.Fatalf("fence %v, want the other rebuild's kept", f)
	}
	if r := w.representative(p); r != b {
		t.Fatalf("Finish with no person refreshed person %d (representative %d)", p, r)
	}

	must(w, fence.Set(owner.System(), mine))
	if cleared := must(w, compose.Finish(sc, mine, []people.ClusterID{p})); !cleared {
		t.Fatal("Finish did not clear its own fence")
	}
	if f := view(w, fence.Get(owner.System())); f != nil {
		t.Fatalf("fence %v left", f)
	}
	if r := w.representative(p); r != a {
		t.Fatalf("representative %d, want %d (refreshed by Finish)", r, a)
	}

	must(w, fence.Set(owner.System(), mine))
	if cleared := must(w, compose.Finish(sc, mine, nil)); !cleared {
		t.Fatal("Finish with no person did not clear its fence")
	}
}

// In RecognizeAll a face inserted after the plan is a candidate too: here it
// joins the person the planned face founded in the same decision, its
// placeholder resolved to the real id.
func TestPublishResolvesAPersonFoundedInTheSameDecision(t *testing.T) {
	w := newWorld(t)
	_, a := w.photo(w.alice, "a.jpg", 0.95, near1)
	w.photo(w.alice, "b.jpg", 0.9, near2)
	w.photo(w.alice, "c.jpg", 0.9, near3)
	plan := w.plan(w.alice, a)
	_, d := w.photo(w.alice, "d.jpg", 0.9, near2)

	got := must(w, compose.Publish(owner.Of(w.alice), w.alice, space, plan, people.RecognizeAll))
	if len(got.Created) != 1 || !slices.Equal(got.Joined, got.Created) {
		t.Fatalf("published %+v, want one person founded and joined", got)
	}
	of := w.clusterOf(a, d)
	if of[a] != got.Created[0] || of[d] != got.Created[0] {
		t.Fatalf("people %v, want both faces in %d", of, got.Created[0])
	}
}
