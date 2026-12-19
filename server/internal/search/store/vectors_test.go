package store_test

import (
	"errors"
	"math"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/store"
)

type nearestQuery = store.NearestQuery

func (w *world) put(a id.ID, model string, v []float32) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, embeddings.Put(tx, a, search.EmbeddingSemantic, model, v, true)
	}))
}

func (w *world) putFrames(a id.ID, model string, frames ...search.Frame) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, embeddings.PutFrames(tx, a, model, frames)
	}))
}

func TestEmbeddingsPutSemantic(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	long := make([]float32, 1000)
	for i := range long {
		long[i] = 1
	}
	w.put(a, "siglip2-base", long)
	// The vector is canonical: 768 components, unit length; one row; the space
	// is the semantic default.
	def := view(w, embeddings.Default(search.EmbeddingSemantic))
	if def == nil || def.Model != "siglip2-base" || def.Dimensions != search.CanonicalDim {
		t.Fatalf("default space %+v", def)
	}
	q := view(w, embeddings.Query(sys, a))
	if len(q.Vector) != search.CanonicalDim || math.Abs(search.Dot(q.Vector, q.Vector)-1) > 1e-5 || q.Space != def.ID || q.Model != "siglip2-base" {
		t.Errorf("query vector %d long, norm^2 %v, space %d", len(q.Vector), search.Dot(q.Vector, q.Vector), q.Space)
	}
	// Putting again replaces the Asset's vectors.
	w.put(a, "siglip2-base", long)
	if n := w.count(`SELECT count(*) FROM search_embeddings WHERE asset_id = ?1`, a.String()); n != 1 {
		t.Errorf("rows %d", n)
	}
	// A second model's space is made but the type's default stays the first;
	// the vector goes into the default (the old function did).
	w.put(a, "other-model", long[:10])
	def2 := view(w, embeddings.Default(search.EmbeddingSemantic))
	if def2.ID != def.ID || w.count(`SELECT count(*) FROM embedding_spaces`) != 2 {
		t.Errorf("default %+v, spaces %d", def2, w.count(`SELECT count(*) FROM embedding_spaces`))
	}
	if n := w.count(`SELECT count(*) FROM search_embeddings WHERE asset_id = ?1 AND space_id = ?2 AND model_id = 'other-model'`, a.String(), def.ID); n != 1 {
		t.Errorf("the vector is in the default space: %d", n)
	}
	// Input the old function refused.
	for name, call := range map[string]func(tx db.Tx) error{
		"no asset":  func(tx db.Tx) error { return embeddings.Put(tx, id.ID{}, search.EmbeddingSemantic, "m", vec(1), true) },
		"no model":  func(tx db.Tx) error { return embeddings.Put(tx, a, search.EmbeddingSemantic, " ", vec(1), true) },
		"no vector": func(tx db.Tx) error { return embeddings.Put(tx, a, search.EmbeddingSemantic, "m", nil, true) },
	} {
		refuses(w, name, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, call(tx) }), is(search.ErrIncomplete))
	}
}

func TestEmbeddingsPutOtherTypes(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	put := func(model string, v []float32, primary bool) {
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			return struct{}{}, embeddings.Put(tx, a, search.EmbeddingPHash, model, v, primary)
		}))
	}
	put("phash-v1", vec(1, 2, 3), true)
	put("phash-v1", vec(4, 5, 6, 7), true) // the same row, new vector and size
	if n := w.count(`SELECT count(*) FROM embeddings WHERE asset_id = ?1`, a.String()); n != 1 {
		t.Errorf("rows %d", n)
	}
	if n := w.count(`SELECT embedding_dimensions FROM embeddings WHERE asset_id = ?1`, a.String()); n != 4 {
		t.Errorf("dimensions %d", n)
	}
	// Other types do not become the search default and leave the search index alone.
	if def := view(w, embeddings.Default(search.EmbeddingPHash)); def != nil {
		t.Errorf("default %+v", def)
	}
	if view(w, embeddings.Count()) != 0 {
		t.Error("the search index changed")
	}
	// The schema keeps one primary row per Asset and type.
	refuses(w, "two primaries", db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, embeddings.Put(tx, a, search.EmbeddingPHash, "phash-v2", vec(1), true)
	}), func(err error) bool { return err != nil })
}

func TestEmbeddingsFramesAndScores(t *testing.T) {
	w := newWorld(t)
	v := w.insert(w.alice, "v.mp4", asset.Video).Asset
	w.putFrames(v, "m", search.Frame{TsMs: 2000, Vector: vec(1, 0)}, search.Frame{TsMs: 0, Vector: vec(0, 3)})
	if n := w.count(`SELECT count(*) FROM search_embeddings WHERE asset_id = ?1`, v.String()); n != 2 {
		t.Fatalf("frames %d", n)
	}
	// The query vector is the earliest frame, canonical.
	q := view(w, embeddings.Query(sys, v))
	if !same(q.Vector, []float32{0, 1}) {
		t.Errorf("query vector %v", q.Vector)
	}
	// Frames replace every vector of the Asset.
	w.putFrames(v, "m", search.Frame{TsMs: 500, Vector: vec(1, 0)})
	if n := w.count(`SELECT count(*) FROM search_embeddings WHERE asset_id = ?1`, v.String()); n != 1 {
		t.Errorf("frames after replace %d", n)
	}
	for name, frames := range map[string][]search.Frame{
		"none":      nil,
		"negative":  {{TsMs: -1, Vector: vec(1)}},
		"no vector": {{TsMs: 1}},
		"duplicate": {{TsMs: 1, Vector: vec(1)}, {TsMs: 1, Vector: vec(2)}},
	} {
		refuses(w, name, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			return struct{}{}, embeddings.PutFrames(tx, v, "m", frames)
		}), is(search.ErrIncomplete))
	}
	// The aesthetic score is one row an Asset; the schema keeps it in 1..10.
	a := w.photo(w.alice, "a.jpg").Asset
	score := func(s float32, version string) error {
		_, err := do(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			return struct{}{}, embeddings.PutScore(tx, a, s, version)
		}))
		return err
	}
	if err := score(7.5, "v1"); err != nil {
		t.Fatal(err)
	}
	if err := score(8.5, "v2"); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM asset_quality_scores WHERE asset_id = ?1 AND score = 8.5 AND model_version = 'v2'`, a.String()); n != 1 {
		t.Error("the score was not replaced")
	}
	before := w.snapshot()
	if err := score(11, "v1"); err == nil {
		t.Error("a score of 11")
	}
	if err := score(5, " "); !errors.Is(err, search.ErrIncomplete) {
		t.Errorf("no version: %v", err)
	}
	if w.snapshot() != before {
		t.Error("a refused score changed the catalog")
	}
}

func TestEmbeddingsResolveSpace(t *testing.T) {
	w := newWorld(t)
	// No space yet: the query's own becomes the default.
	sp := must(w, embeddings.ResolveSpace(search.EmbeddingSemantic, "m1", 768))
	if sp.Model != "m1" || sp.Dimensions != 768 || sp.ID == 0 {
		t.Fatalf("space %+v", sp)
	}
	if again := must(w, embeddings.ResolveSpace(search.EmbeddingSemantic, "m1", 768)); again != sp {
		t.Errorf("again %+v", again)
	}
	// Another model or size is refused as unavailable; its space is not a default.
	before := w.snapshot()
	for _, c := range []struct {
		model string
		dims  int
	}{{"m2", 768}, {"m1", 512}} {
		_, err := do(w, embeddings.ResolveSpace(search.EmbeddingSemantic, c.model, c.dims))
		if !errors.Is(err, search.ErrSemanticUnavailable) || errors.Is(err, search.ErrInvalid) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	_ = before // the spaces made by the refused calls roll back with them
	if n := w.count(`SELECT count(*) FROM embedding_spaces`); n != 1 {
		t.Errorf("spaces %d", n)
	}
	refuses(w, "no dimensions", embeddings.ResolveSpace(search.EmbeddingSemantic, "m", 0), is(search.ErrIncomplete))
}

func TestEmbeddingsReset(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	b := w.photo(w.alice, "b.jpg").Asset
	w.put(a, "m1", vec(1, 0))
	w.put(b, "m1", vec(0, 1))
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) { return struct{}{}, embeddings.Reset(tx) }))
	if view(w, embeddings.Count()) != 0 || view(w, embeddings.Default(search.EmbeddingSemantic)) != nil {
		t.Error("the reset left vectors or a default")
	}
	// The count followed the row-by-row deletes (E11 of semantic-vector-index).
	if row := view(w, vindex.Row()); row.RowCount != 0 || row.Pending {
		t.Errorf("index row %+v", row)
	}
	// The next model becomes the default.
	w.put(a, "m2", vec(1, 0))
	if def := view(w, embeddings.Default(search.EmbeddingSemantic)); def == nil || def.Model != "m2" {
		t.Errorf("default %+v", def)
	}
}

func TestEmbeddingsQuery(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	if _, err := readOf(w, embeddings.Query(sys, a)); !errors.Is(err, search.ErrEmbeddingMissing) || errors.Is(err, search.ErrInvalid) {
		t.Errorf("no vector: %v", err)
	}
	w.put(a, "m", vec(3, 4))
	if _, err := readOf(w, embeddings.Query(owner.Of(w.bob), a)); !errors.Is(err, search.ErrEmbeddingMissing) {
		t.Errorf("another owner: %v", err)
	}
	if q, err := readOf(w, embeddings.Query(owner.Of(w.alice), a)); err != nil || !same(q.Vector, []float32{0.6, 0.8}) {
		t.Errorf("owner: %+v, %v", q, err)
	}
}

// The exact nearest-vector read: nearest first, the best vector of an Asset,
// the filters of the base query and the scope's.
func TestEmbeddingsNearest(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	b := w.photo(w.alice, "b.jpg").Asset
	c := w.photo(w.bob, "c.jpg").Asset
	d := w.photo(w.alice, "d.jpg")
	v := w.insert(w.alice, "v.mp4", asset.Video).Asset
	// Unit vectors at angles from the query (1, 0): a at 0, b at 60, c at 90 degrees.
	w.put(a, "m", vec(1, 0))
	w.put(b, "m", vec(0.5, 0.8660254))
	w.put(c, "m", vec(0, 1))
	w.put(d.Asset, "m", vec(-1, 0))
	w.putFrames(v, "m", search.Frame{TsMs: 3000, Vector: vec(1, 0)}, search.Frame{TsMs: 1000, Vector: vec(1, 0)}, search.Frame{TsMs: 0, Vector: vec(0, -1)})
	space := view(w, embeddings.Default(search.EmbeddingSemantic)).ID
	run := func(sc owner.Scope, q nearestQuery) []search.Hit {
		t.Helper()
		q.Space, q.Vector = space, vec(1, 0)
		if q.Limit == 0 {
			q.Limit = 100
		}
		return view(w, embeddings.Nearest(sc, q))
	}
	assets := func(hits []search.Hit) []id.ID {
		var out []id.ID
		for _, h := range hits {
			out = append(out, h.Asset)
		}
		return out
	}

	hits := run(sys, nearestQuery{})
	if len(hits) != 7 {
		t.Fatalf("hits %+v", hits)
	}
	for i := 1; i < len(hits); i++ {
		if search.HitLess(hits[i], hits[i-1]) {
			t.Errorf("not nearest first at %d: %+v", i, hits)
		}
	}
	grouped := search.GroupHits(hits, nil, 10)
	if len(grouped) != 5 || grouped[len(grouped)-1].Asset != d.Asset {
		t.Fatalf("grouped %+v", grouped)
	}
	if grouped[0].RawScore != 0 || grouped[1].RawScore != 0 {
		t.Errorf("the photo a and the video v are at the query: %+v", grouped[:2])
	}
	for _, g := range grouped {
		if g.Asset == v && (g.BestTsMs == nil || *g.BestTsMs != 1000) {
			t.Errorf("the video's best frame: %v", g.BestTsMs)
		}
		if g.Asset == b && math.Abs(g.RawScore-1) > 1e-6 {
			t.Errorf("b's distance %v, want 1 (60 degrees)", g.RawScore)
		}
	}
	// Limit keeps the nearest vectors.
	if got := run(sys, nearestQuery{Limit: 2}); len(got) != 2 || got[0].Distance != 0 || got[1].Distance != 0 {
		t.Errorf("limit 2: %+v", got)
	}
	// Scope: alice sees hers only, bob his.
	for sc, want := range map[owner.Scope]int{owner.Of(w.alice): 6, owner.Of(w.bob): 1, {}: 0} {
		if got := run(sc, nearestQuery{}); len(got) != want {
			t.Errorf("scope %v: %d hits, want %d", sc, len(got), want)
		}
	}
	// The filter's owner narrows further; types and assets restrict.
	if got := run(sys, nearestQuery{Owner: w.bob}); len(got) != 1 || got[0].Asset != c {
		t.Errorf("owner filter: %+v", got)
	}
	if got := run(sys, nearestQuery{Types: []string{"VIDEO"}}); len(got) != 3 {
		t.Errorf("video type: %+v", got)
	}
	if got := run(sys, nearestQuery{Types: []string{"PHOTO", "VIDEO"}}); len(got) != 7 {
		t.Errorf("both types: %+v", got)
	}
	if got := run(sys, nearestQuery{Assets: []id.ID{a, c}}); !same(assets(got), []id.ID{a, c}) {
		t.Errorf("assets: %+v", got)
	}
	if got := run(sys, nearestQuery{Assets: []id.ID{}}); len(got) != 0 {
		t.Errorf("empty asset list admits none: %+v", got)
	}
	// The cutoff keeps the vectors at or under a squared distance (cosine 0.5 is 1).
	if got := run(sys, nearestQuery{MaxDistance2: 1}); len(got) != 4 {
		t.Errorf("cutoff: %+v", got)
	}
	// Another lifecycle state shows the trashed Asset only.
	w.trash(d)
	if got := run(sys, nearestQuery{}); len(got) != 6 {
		t.Errorf("active after a trash: %d", len(got))
	}
	if got := run(sys, nearestQuery{Lifecycle: "trashed"}); len(got) != 1 || got[0].Asset != d.Asset {
		t.Errorf("trashed: %+v", got)
	}
	// Another space has no vector; a vector of another length cannot be compared.
	if got := view(w, embeddings.Nearest(sys, nearestQuery{Space: space + 99, Vector: vec(1, 0), Limit: 5})); len(got) != 0 {
		t.Errorf("another space: %+v", got)
	}
	if _, err := readOf(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: vec(1, 0, 0), Limit: 5})); err == nil {
		t.Error("a query of three components against two")
	}
	if got := view(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: vec(1, 0)})); len(got) != 0 {
		t.Errorf("limit 0: %+v", got)
	}
}

// Many more vectors than the limit: the best are kept, as a full sort would.
func TestEmbeddingsNearestKeepsTheBest(t *testing.T) {
	w := newWorld(t)
	var all []float64
	for i := 0; i < 60; i++ {
		a := w.photo(w.alice, "p"+string(rune('a'+i%26))+string(rune('a'+i/26))+".jpg").Asset
		x := float32(i%10) / 10
		w.put(a, "m", vec(x, 1))
		all = append(all, float64(i%10)/10)
	}
	space := view(w, embeddings.Default(search.EmbeddingSemantic)).ID
	q := vec(search.CanonicalizeSemantic(vec(0, 1))[0], search.CanonicalizeSemantic(vec(0, 1))[1])
	full := view(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: q, Limit: 1000}))
	part := view(w, embeddings.Nearest(sys, nearestQuery{Space: space, Vector: q, Limit: 7}))
	if len(full) != 60 || len(part) != 7 || !sameHits(part, full[:7]) {
		t.Errorf("the best 7 of 60: %d, %d", len(part), len(full))
	}
	_ = all
}

// E1 and E2 of semantic-vector-index: the row counts the vectors, from every
// state, and marks the index pending where the policy says.
func TestVectorIndexFollowsEmbeddings(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	b := w.photo(w.alice, "b.jpg").Asset
	state := func() search.VectorState { return view(w, vindex.State()) }
	if state() != search.VectorFlatClean {
		t.Fatalf("initial state %v", state())
	}
	// flat_clean x E1: below the threshold stays clean; reaching it is pending.
	w.put(a, "m", vec(1, 0))
	if row := view(w, vindex.Row()); row.RowCount != 1 || row.Pending {
		t.Fatalf("one vector: %+v", row)
	}
	w.exec(`UPDATE semantic_vector_index_state SET row_count = 4998 WHERE id = 1`)
	w.put(b, "m", vec(0, 1)) // 4999
	if state() != search.VectorFlatClean {
		t.Errorf("4999 rows: %v", state())
	}
	w.put(b, "m", vec(0, 1)) // delete + insert: 4998 then 4999
	if state() != search.VectorFlatClean {
		t.Errorf("a replacement: %v", state())
	}
	w.put(a, "m", vec(1, 0)) // still 4999
	w.exec(`UPDATE semantic_vector_index_state SET row_count = 4999 WHERE id = 1`)
	cIn := w.photo(w.alice, "c.jpg")
	c := cIn.Asset
	w.put(c, "m", vec(1, 1)) // 5000
	if row := view(w, vindex.Row()); row.RowCount != 5000 || !row.Pending || state() != search.VectorFlatPending {
		t.Fatalf("5000 rows: %+v", row)
	}
	// flat_pending x E1 and x E2: stays pending, the count follows (never below 0).
	w.purge(cIn)
	if row := view(w, vindex.Row()); row.RowCount != 4999 || !row.Pending {
		t.Errorf("after a delete: %+v", row)
	}
}
