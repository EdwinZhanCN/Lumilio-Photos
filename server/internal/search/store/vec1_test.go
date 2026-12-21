package store_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
)

// indexedWorld is 600 canonical vectors of alice's and one of bob's, and the
// space they are in.
func indexedWorld(t *testing.T) (*world, []id.ID, id.ID, int64) {
	t.Helper()
	w := newWorld(t)
	r := rand.New(rand.NewPCG(3, 4))
	assets := w.randomVectors(r, 600)
	bob := w.photo(w.bob, "bob.jpg").Asset
	w.put(bob, "m768", view(w, embeddings.Query(sys, assets[7])).Vector)
	return w, assets, bob, view(w, embeddings.Query(sys, assets[0])).Space
}

// A KNN read of a flat index is the exact read: the same vectors at the same
// distances, nearest first, under the same filters.
func TestNearestThroughTheIndexIsExactWhenFlat(t *testing.T) {
	w, assets, bob, space := indexedWorld(t)
	q := view(w, embeddings.Query(sys, assets[7])).Vector
	knn := view(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: q, Limit: 10}))
	exact := view(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: q, Limit: 10, MaxDistance2: 1e9}))
	if len(knn) != 10 || len(exact) != 10 {
		t.Fatalf("knn %d, exact %d", len(knn), len(exact))
	}
	for i := range knn {
		if knn[i].Asset != exact[i].Asset || math.Abs(knn[i].Distance-exact[i].Distance) > 1e-9 {
			t.Fatalf("at %d: knn %+v, exact %+v", i, knn[i], exact[i])
		}
	}
	if knn[0].Distance != 0 || knn[1].Distance != 0 {
		t.Errorf("alice's photo 7 and bob's copy of it come first: %+v", knn[:2])
	}
	// The scope, the owner and the type filters apply before the k nearest
	// are picked.
	alice := view(w, embeddings.Nearest(owner.Of(w.alice), nearestQuery{Space: space, Vector: q, Limit: 10}))
	if len(alice) != 10 || alice[0].Asset != assets[7] || alice[1].Distance == 0 {
		t.Errorf("alice's scope: %+v", alice[:2])
	}
	if got := view(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: q, Limit: 10, Owner: w.bob})); len(got) != 1 || got[0].Asset != bob {
		t.Errorf("bob's filter: %+v", got)
	}
	if got := view(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: q, Limit: 10, Types: []string{"VIDEO"}})); len(got) != 0 {
		t.Errorf("no video: %+v", got)
	}
	// A trashed Asset leaves the active index and is in the trashed one.
	w.exec(`UPDATE assets SET lifecycle_state = 'trashed' WHERE asset_id = ?1`, assets[7].String())
	if got := view(w, embeddings.Nearest(owner.Of(w.alice), nearestQuery{Space: space, Vector: q, Limit: 3})); got[0].Asset == assets[7] {
		t.Errorf("a trashed photo in the active index: %+v", got)
	}
	if got := view(w, embeddings.Nearest(owner.Of(w.alice), nearestQuery{Space: space, Vector: q, Limit: 3, Lifecycle: "trashed"})); len(got) != 1 || got[0].Asset != assets[7] {
		t.Errorf("the trashed index: %+v", got)
	}
}

// E4 installs the model it was given and the index answers from it; a model
// trained on another population is not installed (E9).
func TestVectorIndexInstallsATrainedModel(t *testing.T) {
	w, assets, _, space := indexedWorld(t)
	tr := view(w, vindex.Train(2))
	if tr.Outcome != search.TrainOK || len(tr.Model) == 0 || tr.Rows != 601 {
		t.Fatalf("training %+v", tr.Outcome)
	}
	w.setVector("flat", 6000, 0, true)
	stale := tr
	stale.Rows = 601
	if m := must(w, vindex.Maintain(stale)); m.Event != search.VectorE9TrainingSnapshotChanged || view(w, vindex.Row()).Mode != "flat" {
		t.Fatalf("a model of another population: %+v", m)
	}
	tr.Rows = 6000
	if m := must(w, vindex.Maintain(tr)); m.Event != search.VectorE4MaintainFlatToAnn {
		t.Fatalf("step %+v", m)
	}
	if row := view(w, vindex.Row()); row != (search.VectorRow{Mode: "ann", RowCount: 6000, Trained: 6000}) {
		t.Fatalf("row %+v", row)
	}
	if n := w.count(`SELECT count(*) FROM semantic_vector_index_state WHERE config = ?1`, tr.Config); n != 1 {
		t.Error("the row holds the training config")
	}
	q := view(w, embeddings.Query(sys, assets[42])).Vector
	got := view(w, embeddings.Nearest(owner.Of(w.alice), nearestQuery{Space: space, Vector: q, Limit: 5}))
	if len(got) == 0 || got[0].Asset != assets[42] || got[0].Distance != 0 {
		t.Errorf("the ANN index finds the photo itself first: %+v", got)
	}
}

// E3 refills an index that does not hold the vectors it should.
func TestVectorIndexReconcileRefills(t *testing.T) {
	w, _, _, _ := indexedWorld(t)
	w.exec(`DELETE FROM search_embeddings_vec WHERE rowid IN (SELECT id FROM search_embeddings LIMIT 5)`)
	r := must(w, vindex.Reconcile(failed))
	if !r.Repair {
		t.Errorf("reconcile %+v", r)
	}
	if n := w.count(`SELECT count(*) FROM search_embeddings_vec`); n != 601 {
		t.Errorf("index holds %d vectors", n)
	}
	if view(w, vindex.Row()).Pending {
		t.Error("the step after the refill clears the mark under the threshold")
	}
}
