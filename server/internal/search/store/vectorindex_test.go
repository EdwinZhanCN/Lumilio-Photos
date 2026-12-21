package store_test

import (
	"fmt"
	"math/rand/v2"
	"sync"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/search"
)

var failed = search.Training{Outcome: search.TrainFailed}

// training is a training attempt of the outcome for a population of rows: a
// real model (annModel) for TrainOK.
func training(t *testing.T, outcome search.Train, rows int64) search.Training {
	t.Helper()
	if outcome != search.TrainOK {
		return search.Training{Outcome: outcome}
	}
	m := annModel(t)
	m.Rows = rows
	return m
}

var (
	modelOnce sync.Once
	model     search.Training
)

// annModel is a Vec1 model trained once on randomVectors in a catalog of its
// own.
func annModel(t *testing.T) search.Training {
	t.Helper()
	modelOnce.Do(func() {
		w := newWorld(t)
		w.randomVectors(rand.New(rand.NewPCG(1, 2)), 600)
		model = view(w, vindex.Train(2))
	})
	if model.Outcome != search.TrainOK {
		t.Fatalf("no model: %+v", model)
	}
	return model
}

// randomVectors puts n photos of alice with a canonical random vector each.
func (w *world) randomVectors(r *rand.Rand, n int) []id.ID {
	w.t.Helper()
	out := make([]id.ID, n)
	for i := range out {
		v := make([]float32, search.CanonicalDim)
		for j := range v {
			v[j] = float32(r.NormFloat64())
		}
		out[i] = w.photo(w.alice, fmt.Sprintf("r%d.jpg", i)).Asset
		w.put(out[i], "m768", v)
	}
	return out
}

// setVector puts the one row of the index in a state no function reaches.
func (w *world) setVector(mode string, count, trained int64, pending bool) {
	w.t.Helper()
	p := int64(0)
	if pending {
		p = 1
	}
	cfg := search.FlatConfig
	if mode == "ann" {
		cfg = `{"index":"ann","distance":"l2"}`
	}
	w.exec(`UPDATE semantic_vector_index_state SET mode = ?1, row_count = ?2, trained_row_count = ?3, rebuild_pending = ?4, config = ?5 WHERE id = 1`, mode, count, trained, p, cfg)
}

func TestVectorIndexSeedRow(t *testing.T) {
	w := newWorld(t)
	row := view(w, vindex.Row())
	if row != (search.VectorRow{Mode: "flat"}) || view(w, vindex.State()) != search.VectorFlatClean {
		t.Errorf("seed %+v", row)
	}
	if n := w.count(`SELECT count(*) FROM semantic_vector_index_state WHERE config = ?1`, search.FlatConfig); n != 1 {
		t.Error("the seed config")
	}
}

// E2 from the ann states: a delete below the threshold, or out of the
// training band, marks the index pending (the follower trigger).
func TestVectorIndexFollowsDeletes(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg")
	w.put(a.Asset, "m", vec(1, 0))

	// flat_clean x E2: only ann sets pending on a delete.
	w.setVector("flat", 9000, 0, false)
	w.exec(`DELETE FROM search_embeddings`)
	if view(w, vindex.State()) != search.VectorFlatClean || view(w, vindex.Row()).RowCount != 8999 {
		t.Errorf("flat_clean x E2: %+v", view(w, vindex.Row()))
	}
	// ann_clean x E2: a count under 5000 is pending; one in the band is clean.
	w.put(a.Asset, "m", vec(1, 0))
	w.setVector("ann", 9000, 9000, false)
	w.exec(`DELETE FROM search_embeddings`)
	if view(w, vindex.State()) != search.VectorAnnClean || view(w, vindex.Row()).RowCount != 8999 {
		t.Errorf("ann_clean x E2 in the band: %+v", view(w, vindex.Row()))
	}
	w.put(a.Asset, "m", vec(1, 0))
	w.setVector("ann", 9000, 9000, false)
	w.exec(`UPDATE semantic_vector_index_state SET row_count = 4500, trained_row_count = 9000 WHERE id = 1`)
	w.exec(`DELETE FROM search_embeddings`)
	if view(w, vindex.State()) != search.VectorAnnPending {
		t.Errorf("ann_clean x E2 below the threshold: %+v", view(w, vindex.Row()))
	}
	// ann_clean x E2: the population halved against the training.
	w.put(a.Asset, "m", vec(1, 0))
	w.setVector("ann", 20000, 40000, false)
	w.exec(`UPDATE semantic_vector_index_state SET row_count = 20000 WHERE id = 1`)
	w.exec(`DELETE FROM search_embeddings`)
	if view(w, vindex.State()) != search.VectorAnnPending {
		t.Errorf("ann_clean x E2 halved: %+v", view(w, vindex.Row()))
	}
	// ann_pending x E2 stays pending; the count never goes below zero.
	w.setVector("ann", 0, 9000, true)
	w.put(a.Asset, "m", vec(1, 0))
	w.exec(`UPDATE semantic_vector_index_state SET row_count = 0 WHERE id = 1`)
	w.exec(`DELETE FROM search_embeddings`)
	if row := view(w, vindex.Row()); row.RowCount != 0 || !row.Pending {
		t.Errorf("ann_pending x E2: %+v", row)
	}
}

// E1 from the ann states: the population doubling against the training marks
// the index pending.
func TestVectorIndexFollowsInserts(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	w.setVector("ann", 17999, 9000, false)
	w.put(a, "m", vec(1, 0))
	if row := view(w, vindex.Row()); row.RowCount != 18000 || !row.Pending || view(w, vindex.State()) != search.VectorAnnPending {
		t.Errorf("ann_clean x E1 doubled: %+v", row)
	}
	w.exec(`DELETE FROM search_embeddings`)
	w.setVector("ann", 9000, 9000, false)
	w.put(a, "m", vec(1, 0))
	if view(w, vindex.State()) != search.VectorAnnClean {
		t.Errorf("ann_clean x E1 in the band: %+v", view(w, vindex.Row()))
	}
	w.exec(`DELETE FROM search_embeddings`)
	// ann_pending x E1 stays pending; flat_pending x E1 too.
	for _, mode := range []string{"ann", "flat"} {
		w.setVector(mode, 100, 9000, true)
		w.put(a, "m", vec(1, 0))
		if !view(w, vindex.Row()).Pending {
			t.Errorf("%s pending x E1 cleared", mode)
		}
		w.exec(`DELETE FROM search_embeddings`)
	}
}

// E4 to E9: every cell the policy step reaches through the store, and the
// rows each leaves.
func TestVectorIndexMaintainEveryCell(t *testing.T) {
	cases := []struct {
		name    string
		mode    string
		count   int64
		trained int64
		pending bool
		train   search.Train
		want    search.VectorRow
		touched bool
	}{
		{"flat_clean: nothing due", "flat", 10, 0, false, search.TrainFailed, search.VectorRow{Mode: "flat", RowCount: 10}, false},
		{"ann_clean: nothing due", "ann", 9000, 9000, false, search.TrainFailed, search.VectorRow{Mode: "ann", RowCount: 9000, Trained: 9000}, false},
		{"E7 flat_pending", "flat", 100, 0, true, search.TrainFailed, search.VectorRow{Mode: "flat", RowCount: 100}, true},
		{"E6 ann_pending", "ann", 100, 9000, true, search.TrainFailed, search.VectorRow{Mode: "flat", RowCount: 100}, true},
		{"E4 flat_pending trains", "flat", 6000, 0, true, search.TrainOK, search.VectorRow{Mode: "ann", RowCount: 6000, Trained: 6000}, true},
		{"E8 flat_pending", "flat", 6000, 0, true, search.TrainFailed, search.VectorRow{Mode: "flat", RowCount: 6000}, true},
		{"E9 flat_pending", "flat", 6000, 0, true, search.TrainChanged, search.VectorRow{Mode: "flat", RowCount: 6000, Pending: true}, true},
		{"E5 ann_pending retrains", "ann", 20000, 9000, true, search.TrainOK, search.VectorRow{Mode: "ann", RowCount: 20000, Trained: 20000}, true},
		{"E8 ann_pending", "ann", 20000, 9000, true, search.TrainFailed, search.VectorRow{Mode: "flat", RowCount: 20000}, true},
		{"E9 ann_pending", "ann", 20000, 9000, true, search.TrainChanged, search.VectorRow{Mode: "ann", RowCount: 20000, Trained: 9000, Pending: true}, true},
		{"E7 ann_pending in band", "ann", 9500, 9000, true, search.TrainFailed, search.VectorRow{Mode: "ann", RowCount: 9500, Trained: 9000}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			w := newWorld(t)
			w.setVector(c.mode, c.count, c.trained, c.pending)
			before := w.snapshot()
			m := must(w, vindex.Maintain(training(t, c.train, c.count)))
			if got := view(w, vindex.Row()); got != c.want {
				t.Errorf("row %+v, want %+v", got, c.want)
			}
			if m.Write != c.touched {
				t.Errorf("step %+v", m)
			}
			if !c.touched && w.snapshot() != before {
				t.Error("a step with nothing due changed the catalog")
			}
			if c.touched && c.want.Mode == "flat" {
				if n := w.count(`SELECT count(*) FROM semantic_vector_index_state WHERE config = ?1`, search.FlatConfig); n != 1 {
					t.Error("a flat row holds the flat config")
				}
			}
		})
	}
	w := newWorld(t)
	w.setVector("flat", 6000, 0, true)
	refuses(w, "unknown training", vindex.Maintain(search.Training{Outcome: search.Train(99)}), is(search.ErrTarget))
	refuses(w, "a training without a model", vindex.Maintain(search.Training{Outcome: search.TrainOK, Rows: 6000}), is(search.ErrTarget))
}

// E3: the startup reconcile counts the vectors, repairs a row that does not
// match and runs the policy once; E10's callers (Maintain after a write) have
// no cell to raise it from.
func TestVectorIndexReconcile(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	b := w.photo(w.alice, "b.jpg").Asset
	w.put(a, "m", vec(1, 0))
	w.put(b, "m", vec(0, 1))

	// In step: nothing is written (flat_clean x E3 -> flat_clean).
	r := unchanged(w, "in step", vindex.Reconcile(failed))
	if r.Repair {
		t.Errorf("repair %+v", r)
	}
	// A row count that does not match is repaired; the policy then clears the
	// pending mark it set (under the threshold).
	w.exec(`UPDATE semantic_vector_index_state SET row_count = 7 WHERE id = 1`)
	r = must(w, vindex.Reconcile(failed))
	if !r.Repair || view(w, vindex.Row()) != (search.VectorRow{Mode: "flat", RowCount: 2}) {
		t.Errorf("repair %+v, row %+v", r, view(w, vindex.Row()))
	}
	// flat_pending x E3 below the threshold: cleared.
	w.exec(`UPDATE semantic_vector_index_state SET rebuild_pending = 1 WHERE id = 1`)
	must(w, vindex.Reconcile(failed))
	if view(w, vindex.State()) != search.VectorFlatClean {
		t.Errorf("flat_pending x E3: %v", view(w, vindex.State()))
	}
	// A large population whose training fails is the exact flat rebuild.
	w.exec(`UPDATE semantic_vector_index_state SET row_count = 6000 WHERE id = 1`)
	r = must(w, vindex.Reconcile(failed))
	if !r.Repair || view(w, vindex.Row()) != (search.VectorRow{Mode: "flat", RowCount: 2}) {
		t.Errorf("large population: %+v, row %+v", r, view(w, vindex.Row()))
	}
	// ann_pending x E3 below the threshold is rebuilt flat.
	w.setVector("ann", 2, 9000, true)
	must(w, vindex.Reconcile(failed))
	if view(w, vindex.Row()) != (search.VectorRow{Mode: "flat", RowCount: 2}) {
		t.Errorf("ann_pending x E3: %+v", view(w, vindex.Row()))
	}
	// ann_clean x E3 with a count far off: the repair (E3), then the flat
	// rebuild (E6) as the policy step after it (amendment 441).
	w.setVector("ann", 9000, 9000, false)
	r = must(w, vindex.Reconcile(failed))
	if !r.Repair || r.To != search.VectorAnnPending || r.After.Event != search.VectorE6MaintainToFlat ||
		view(w, vindex.Row()) != (search.VectorRow{Mode: "flat", RowCount: 2}) {
		t.Errorf("ann_clean x E3: %+v, row %+v", r, view(w, vindex.Row()))
	}
}
