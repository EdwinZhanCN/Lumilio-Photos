package ops_test

import (
	"errors"
	"io/fs"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/people/compose"
	"lumilio.dev/server/internal/people/ops"
	"lumilio.dev/server/internal/repofs"
)

var (
	near1 = []float32{1, 0, 0, 0}
	near2 = []float32{0.95, 0.1, 0, 0}
	near3 = []float32{0.9, 0.2, 0, 0}
	far   = []float32{0, 0, 0, 1}
)

// group gives user three photos of one person and one of a stranger.
func (w *world) group(user owner.UserID) (person, stranger []people.FaceID) {
	for i, e := range [][]float32{near1, near2, near3} {
		person = append(person, w.photo(user, "p"+string(rune('a'+i))+".jpg", 0.9, e)...)
	}
	return person, w.photo(user, "stranger.jpg", 0.9, far)
}

func (w *world) fenceLeft() *people.Fence {
	w.t.Helper()
	return view(w, fence.Get(owner.System()))
}

func TestRebuildRecognisesTheCallersFaces(t *testing.T) {
	w := newWorld(t)
	person, stranger := w.group(w.alice)
	w.group(w.bob)
	w.photo(w.alice, "blurred.jpg", 0.5, near1) // below MinScore: not a candidate

	got, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{})
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	// The two faces that joined the person founded in this run make it
	// reused too (legacy: clustering.go:121-124 counts every join).
	want := ops.Result{CandidateFaces: 4, ClusteredFaces: 3, NoiseFaces: 1, ClustersCreated: 1, ClustersReused: 1, ClustersTotal: 1}
	got.DurationMs = 0
	if got != want {
		t.Fatalf("result %+v, want %+v", got, want)
	}
	of := view(w, members.ClustersOf(owner.Everyone(), append(slices.Clone(person), stranger...)))
	c := of[person[0]]
	if c == 0 || of[person[1]] != c || of[person[2]] != c {
		t.Fatalf("the person's faces are not one person: %v", of)
	}
	if of[stranger[0]] != 0 {
		t.Fatalf("the stranger joined person %d", of[stranger[0]])
	}
	if n := w.count("people"); n != 1 {
		t.Fatalf("%d people, want only alice's (bob was not in scope)", n)
	}
	if f := w.fenceLeft(); f != nil {
		t.Fatalf("fence %v left after a rebuild that ended", f)
	}
	if s := w.svc.Rebuilds().State(); s != people.RebuildDone {
		t.Fatalf("state %s, want done", s)
	}
	if e := w.svc.Rebuilds().Ended(); len(e) != 1 {
		t.Fatalf("ended %v, want the rebuild", e)
	}
}

func TestRebuildForEveryoneTakesEachOwnerAsAScope(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	w.group(w.bob)
	got, err := w.svc.Rebuild(w.req, owner.Everyone(), id.ID{})
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if got.ClustersCreated != 2 || got.ClustersTotal != 2 || got.ClusteredFaces != 6 || got.NoiseFaces != 2 {
		t.Fatalf("result %+v, want one person per owner", got)
	}
}

// A second rebuild resets the automatic memberships and recognises the same
// person again; the counts are of the new run.
func TestRebuildTwiceRecognisesAgain(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatal(err)
	}
	got, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{})
	if err != nil {
		t.Fatalf("second rebuild: %v", err)
	}
	if got.CandidateFaces != 4 || got.ClusteredFaces != 3 || got.ClustersTotal != 1 {
		t.Fatalf("result %+v", got)
	}
}

// groups gives alice two people (along two axes), so a rebuild refreshes one
// in a transaction of its own and the other in Finish.
func (w *world) groups() {
	w.group(w.alice)
	for i, e := range [][]float32{{0, 1, 0, 0}, {0.1, 0.95, 0, 0}, {0.2, 0.9, 0, 0}} {
		w.photo(w.alice, "q"+string(rune('a'+i))+".jpg", 0.9, e)
	}
}

// A store failure in any active state fails the rebuild through the cell
// `<state> x error`, clears its fence keyed under Cleanup (DESIGN 6.6), and a
// next rebuild starts and succeeds. Each failing call is made in the state
// named (people-rebuild): SetFence and the reads of loading, the reset, the
// recognition's reads and Publish, and refreshing's Refresh and Finish.
func TestRebuildFailureClearsTheFence(t *testing.T) {
	boom := errors.New("boom")
	cases := []struct {
		step string
		in   people.RebuildState
	}{
		{"SetFence", people.RebuildLoading},
		{"Candidates", people.RebuildLoading},
		{"Assignments", people.RebuildLoading},
		{"ResetAutomatic", people.RebuildResetting},
		{"Unclustered", people.RebuildRecognizing},
		{"HighWater", people.RebuildRecognizing},
		{"Vectors", people.RebuildRecognizing},
		{"Publish", people.RebuildRecognizing},
		{"SweepEmpty", people.RebuildRecognizing},
		{"Refresh", people.RebuildRefreshing},
		{"Finish", people.RebuildRefreshing},
	}
	for _, c := range cases {
		t.Run(c.step, func(t *testing.T) {
			w := newWorld(t)
			w.groups()
			w.cat.fail[c.step] = boom
			if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); !errors.Is(err, boom) {
				t.Fatalf("rebuild: %v, want %v", err, boom)
			}
			if got := w.cat.at[c.step]; got != c.in {
				t.Fatalf("%s failed in state %s, want %s", c.step, got, c.in)
			}
			if s := w.svc.Rebuilds().State(); s != people.RebuildFailed {
				t.Fatalf("state %s, want failed", s)
			}
			if f := w.fenceLeft(); f != nil {
				t.Fatalf("fence %v left after a failed rebuild", f)
			}
			if !slices.Contains(w.cat.calls, "ClearFence") {
				t.Fatalf("no keyed clear: %v", w.cat.calls)
			}
			if e := w.svc.Ended(); len(e) != 1 || e[0] != w.cat.fences[0] {
				t.Fatalf("ended %v, want the failed rebuild %v", e, w.cat.fences)
			}
			delete(w.cat.fail, c.step)
			if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
				t.Fatalf("rebuild after a failed one: %v", err)
			}
		})
	}
}

// When the fence's own transaction fails, nothing is read or written: the
// rebuild fails at once, and its only other call is the keyed clear.
func TestRebuildFenceFailureStopsAtOnce(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	boom := errors.New("boom")
	w.cat.fail["SetFence"] = boom
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); !errors.Is(err, boom) {
		t.Fatalf("rebuild: %v, want %v", err, boom)
	}
	if want := []string{"SetFence", "ClearFence"}; !slices.Equal(w.cat.calls, want) {
		t.Fatalf("calls %v, want %v", w.cat.calls, want)
	}
	if n := w.count("members"); n != 0 {
		t.Fatalf("%d members written by a rebuild whose fence failed", n)
	}
}

// A keyed clear under Cleanup that fails is not submitted again: the rebuild
// answers both errors, the stale fence of the failed rebuild stays (it is in
// Ended, for an apply to remove), and the next rebuild replaces and clears it.
func TestRebuildFailedClearLeavesAStaleFence(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	boom, stuck := errors.New("boom"), errors.New("stuck")
	w.cat.fail["Candidates"], w.cat.fail["ClearFence"] = boom, stuck
	_, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{})
	if !errors.Is(err, boom) || !errors.Is(err, stuck) {
		t.Fatalf("rebuild: %v, want %v and %v", err, boom, stuck)
	}
	if n := slices.Index(w.cat.calls, "ClearFence"); n < 0 || slices.Contains(w.cat.calls[n+1:], "ClearFence") {
		t.Fatalf("calls %v, want one keyed clear", w.cat.calls)
	}
	failed := w.cat.fences[0]
	if f := w.fenceLeft(); f == nil || *f != failed {
		t.Fatalf("fence %v, want the failed rebuild's %v", f, failed)
	}
	if e := w.svc.Ended(); len(e) != 1 || e[0] != failed {
		t.Fatalf("ended %v, want %v", e, failed)
	}
	delete(w.cat.fail, "Candidates")
	delete(w.cat.fail, "ClearFence")
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatalf("rebuild after a failed one: %v", err)
	}
	if f := w.fenceLeft(); f != nil {
		t.Fatalf("fence %v left", f)
	}
}

// done x error: the reads of the result fail after the last transaction
// cleared the fence; the rebuild fails, and nothing is cleared again.
func TestRebuildResultFailureFails(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	boom := errors.New("boom")
	w.cat.fail["List"] = boom
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); !errors.Is(err, boom) {
		t.Fatalf("rebuild: %v, want %v", err, boom)
	}
	if got := w.cat.at["List"]; got != people.RebuildDone {
		t.Fatalf("the result was read in state %s, want done", got)
	}
	if s := w.svc.Rebuilds().State(); s != people.RebuildFailed {
		t.Fatalf("state %s, want failed", s)
	}
	if slices.Contains(w.cat.calls, "ClearFence") {
		t.Fatalf("calls %v: a done rebuild's fence was cleared again", w.cat.calls)
	}
	if f := w.fenceLeft(); f != nil {
		t.Fatalf("fence %v left", f)
	}
	if e := w.svc.Ended(); len(e) != 1 || e[0] != w.cat.fences[0] {
		t.Fatalf("ended %v, want %v", e, w.cat.fences)
	}
}

// The fence is set before anything is read (amendment 012) and cleared by the
// last transaction, Finish, after every other write; on success there is no
// separate clearing write. With two people one is refreshed on its own.
func TestRebuildSetsTheFenceFirstAndFinishClearsIt(t *testing.T) {
	w := newWorld(t)
	w.groups()
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatal(err)
	}
	if len(w.cat.calls) == 0 || w.cat.calls[0] != "SetFence" {
		t.Fatalf("calls %v, want SetFence first", w.cat.calls)
	}
	if slices.Contains(w.cat.calls, "ClearFence") {
		t.Fatalf("calls %v: a separate clear on success", w.cat.calls)
	}
	i := slices.Index(w.cat.calls, "Finish")
	if i < 0 || slices.Contains(w.cat.calls[i+1:], "Finish") {
		t.Fatalf("calls %v, want one Finish", w.cat.calls)
	}
	for _, later := range w.cat.calls[i+1:] {
		if later != "Assignments" && later != "List" {
			t.Fatalf("calls %v: %s after Finish", w.cat.calls, later)
		}
	}
	refreshes := 0
	for _, c := range w.cat.calls {
		if c == "Refresh" {
			refreshes++
		}
	}
	if n := slices.Index(w.cat.calls, "Refresh"); n < 0 || n > i || refreshes != 1 {
		t.Fatalf("calls %v, want the first person alone refreshed before Finish, the last by Finish", w.cat.calls)
	}
	if f := w.fenceLeft(); f != nil {
		t.Fatalf("fence %v left", f)
	}
}

// With no candidate face and no prior person the rebuild goes recognizing ->
// done (refresh-ok), and Finish is the keyed clear alone (amendment 497).
func TestRebuildOfNothingFinishesWithTheClearAlone(t *testing.T) {
	w := newWorld(t)
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatal(err)
	}
	if got := w.cat.at["Finish"]; got != people.RebuildRecognizing {
		t.Fatalf("Finish in state %s, want recognizing", got)
	}
	if slices.Contains(w.cat.calls, "Refresh") || w.fenceLeft() != nil {
		t.Fatalf("calls %v, fence %v", w.cat.calls, w.fenceLeft())
	}
}

// A user's correction between a face's plan and its publish (here, inside
// Publish before its transaction) clusters the face; the publish sees it and
// leaves it where the correction put it.
func TestRebuildLeavesAFaceCorrectedAfterItsPlan(t *testing.T) {
	w := newWorld(t)
	person, _ := w.group(w.alice)
	c := &correcting{testCatalog: w.cat, w: w}
	w.svc = ops.New(ops.Config{Catalog: c, Clock: w.req.clk, IDs: &id.Sequence{}})
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatal(err)
	}
	if c.face == 0 || !slices.Contains(person, c.face) {
		t.Fatalf("corrected face %d, want one of %v", c.face, person)
	}
	if of := view(w, members.ClustersOf(owner.Everyone(), []people.FaceID{c.face})); of[c.face] != c.to {
		t.Fatalf("face %d is in person %d, want %d where the correction put it", c.face, of[c.face], c.to)
	}
}

// correcting puts the first face it is asked to publish in a person of its
// own before the publish runs.
type correcting struct {
	*testCatalog
	w    *world
	face people.FaceID
	to   people.ClusterID
}

func (c *correcting) Publish(dl wait.Deadline, sc owner.Scope, user owner.UserID, space string, plan people.Plan, mode people.RecognitionMode) (compose.Published, error) {
	if c.face == 0 {
		c.face = plan.Face.ID
		c.to = must(c.w, clusters.Create(owner.System(), user, plan.Face.ID, 0.9))
		must(c.w, members.Assign(owner.System(), c.to, plan.Face.ID, 0.9))
	}
	return c.testCatalog.Publish(dl, sc, user, space, plan, mode)
}

// Ended is empty before a rebuild ended, then names every one that ended,
// done or failed, in order.
func TestServiceEnded(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	if e := w.svc.Ended(); e != nil {
		t.Fatalf("ended %v before any rebuild", e)
	}
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatal(err)
	}
	if e := w.svc.Ended(); len(e) != 1 || e[0] != w.cat.fences[0] {
		t.Fatalf("ended %v, want the done rebuild %v", e, w.cat.fences[0])
	}
	w.cat.fail["Candidates"] = errors.New("boom")
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err == nil {
		t.Fatal("the rebuild did not fail")
	}
	if e := w.svc.Ended(); !slices.Equal(e, w.cat.fences) || len(e) != 2 || e[0] == e[1] {
		t.Fatalf("ended %v, want the done and the failed rebuild %v", e, w.cat.fences)
	}
}

// Rebuild A fails and its keyed clear fails, leaving A's fence; rebuild B's
// own SetFence then fails (loading x error), so A's fence is still the one in
// the catalog. A face apply that sees A's fence finds it ended and clears it
// rather than being refused (people-rebuild failed x concurrent-apply, DESIGN
// 8.2: a withdrawn cleanup clear stops refusing applies at the next apply;
// DESIGN 6.6: a rebuild that has ended stays ended).
func TestEndedKeepsAFailedRebuildWhoseSuccessorNeverFenced(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	boom, stuck := errors.New("boom"), errors.New("stuck")
	w.cat.fail["Candidates"], w.cat.fail["ClearFence"] = boom, stuck
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); !errors.Is(err, boom) || !errors.Is(err, stuck) {
		t.Fatalf("rebuild A: %v, want %v and %v", err, boom, stuck)
	}
	a := w.cat.fences[0]
	delete(w.cat.fail, "Candidates")
	w.cat.fail["SetFence"] = boom
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); !errors.Is(err, boom) {
		t.Fatalf("rebuild B: %v, want %v", err, boom)
	}
	b := w.cat.fences[1]
	if f := w.fenceLeft(); f == nil || *f != a {
		t.Fatalf("fence %v, want A's %v", f, a)
	}
	ended := w.svc.Ended()
	if !slices.Equal(ended, []people.Fence{a, b}) {
		t.Fatalf("ended %v, want A and B [%v %v]", ended, a, b)
	}
	got, err := people.DecideApply(w.fenceLeft(), ended)
	if err != nil || !got.ClearStale {
		t.Fatalf("apply seeing A's fence: %+v, %v; want it to clear the stale fence", got, err)
	}
}

// A rebuild while one is active is refused and writes nothing.
func TestRebuildWhileActiveConflicts(t *testing.T) {
	w := newWorld(t)
	w.group(w.alice)
	// A second rebuild starts from inside the first one's resetting.
	block := &blocking{testCatalog: w.cat, req: w.req}
	w.svc = ops.New(ops.Config{Catalog: block, Clock: w.req.clk, IDs: &id.Sequence{}})
	block.svc = w.svc
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatalf("outer rebuild: %v", err)
	}
	if !errors.Is(block.inner, people.ErrConflict) {
		t.Fatalf("inner rebuild: %v, want ErrConflict", block.inner)
	}
	if block.innerCalls != 0 {
		t.Fatalf("the refused rebuild made %d catalog calls", block.innerCalls)
	}
}

// blocking starts a second rebuild from inside the first one's ResetAutomatic.
type blocking struct {
	*testCatalog
	svc        *ops.Service
	req        request
	inner      error
	innerCalls int
}

func (b *blocking) ResetAutomatic(dl wait.Deadline, sc owner.Scope, repo id.ID) error {
	if b.svc != nil && b.inner == nil {
		before := len(b.calls)
		_, b.inner = b.svc.Rebuild(b.req, sc, repo)
		b.innerCalls = len(b.calls) - before
		if b.inner == nil {
			b.inner = errors.New("no refusal")
		}
	}
	return b.testCatalog.ResetAutomatic(dl, sc, repo)
}

func TestSettleClearsAnyFence(t *testing.T) {
	w := newWorld(t)
	must(w, fence.Set(owner.System(), people.Fence{Rebuild: id.Nth(99)}))
	if err := w.svc.Settle(wait.Cleanup.Start(w.req.clk)); err != nil {
		t.Fatal(err)
	}
	if f := w.fenceLeft(); f != nil {
		t.Fatalf("fence %v left after Settle", f)
	}
}

// A correction answers the person as it now is, or nothing when it is gone
// (legacy: corrections answer null data).
func TestMoveTheLastFaceAnswersNoPerson(t *testing.T) {
	w := newWorld(t)
	person, _ := w.group(w.alice)
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatal(err)
	}
	sc := owner.Of(w.alice)
	c := view(w, members.ClustersOf(sc, person))[person[0]]
	for i, f := range person {
		got, err := w.svc.Remove(w.req, sc, c, f)
		if err != nil {
			t.Fatalf("remove face %d: %v", f, err)
		}
		if last := i == len(person)-1; last != (got == nil) {
			t.Fatalf("remove face %d of %d answered %+v", i+1, len(person), got)
		}
		if got != nil && got.ID != c {
			t.Fatalf("remove answered person %d, want %d", got.ID, c)
		}
	}
	if _, err := w.svc.Rename(w.req, sc, c, "Ann"); !errors.Is(err, people.ErrNotFound) {
		t.Fatalf("rename of a gone person: %v, want ErrNotFound", err)
	}
}

// A face with one neighbour is deferred by the core pass and joined, in the
// join pass, to the person its neighbour joined meanwhile (legacy:
// clustering.go:110-128, recognizeCore then recognizeJoin).
func TestRebuildJoinsADeferredFace(t *testing.T) {
	w := newWorld(t)
	person, _ := w.group(w.alice)
	// Within the recognition distance of the third face of the person only
	// (about 57 degrees from it, 64 and 70 from the others).
	edge := w.photo(w.alice, "edge.jpg", 0.95, []float32{0.342, 0.940, 0, 0})
	got, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{})
	if err != nil {
		t.Fatal(err)
	}
	of := view(w, members.ClustersOf(owner.Everyone(), append(slices.Clone(person), edge...)))
	if c := of[person[0]]; c == 0 || of[edge[0]] != c {
		t.Fatalf("people %v, want the deferred face %d in the person of %v", of, edge[0], person)
	}
	if got.ClusteredFaces != 4 || got.ClustersCreated != 1 {
		t.Fatalf("result %+v", got)
	}
}

// A crop whose artifact path does not parse is the path error, not
// fs.ErrNotExist, on the crop and the cover reads: legacy's notFoundFile
// passed it on, a 500 (people.go:665-668, 696-701); only a missing file is
// not found.
func TestCropPathThatDoesNotParseIsNotNotFound(t *testing.T) {
	w := newWorld(t)
	bad := people.Crop{Fence: "fence", Version: "1", Name: "../0-abc.webp"}
	var face []people.FaceID
	for i, e := range [][]float32{near1, near2, near3} {
		face = append(face, w.photoCropped(w.alice, "p"+string(rune('a'+i))+".jpg", 0.9, bad, e)...)
	}
	if _, err := w.svc.Rebuild(w.req, owner.Of(w.alice), id.ID{}); err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	cluster := view(w, members.ClustersOf(owner.Everyone(), face))[face[0]]
	if cluster == 0 {
		t.Fatal("the faces are not a person")
	}
	dl := wait.ReadSnapshot.Start(w.req.clk)
	sc := owner.Of(w.alice)
	_, err := ops.Reads{}.Crop(w.d.Reader(), dl, sc, cluster, face[0], id.ID{})
	if err == nil || errors.Is(err, fs.ErrNotExist) || !errors.Is(err, repofs.ErrPathInvalid) {
		t.Fatalf("crop: %v, want the path error and not fs.ErrNotExist", err)
	}
	_, err = ops.Reads{}.Cover(w.d.Reader(), dl, sc, cluster, id.ID{})
	if err == nil || errors.Is(err, fs.ErrNotExist) || !errors.Is(err, repofs.ErrPathInvalid) {
		t.Fatalf("cover: %v, want the path error and not fs.ErrNotExist", err)
	}
}
