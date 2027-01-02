package compose

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
)

// semantic stores a canonical semantic vector for the Asset.
func (w *world) semantic(a id.ID, v []float32) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, embeddings.Put(tx, a, search.EmbeddingSemantic, "siglip2-base", v, true)
	}))
}

func axis(x, y float32) []float32 {
	v := make([]float32, search.CanonicalDim)
	v[0], v[1] = x, y
	return search.CanonicalizeSemantic(v)
}

func itemIDs(refs []Ref) []id.ID {
	out := make([]id.ID, len(refs))
	for i, r := range refs {
		out[i] = r.Item.ID
	}
	return out
}

// A named set that holds nothing is a set: the aggregate channels
// match nothing (legacy: filter_sql.go:30-36 tests AssetIDs != nil), while no
// set (nil) lets the same candidates through.
func TestEmptyAssetSetMatchesNothing(t *testing.T) {
	w := newWorld(t)
	a := w.insert(w.alice, "a.jpg", asset.Photo)
	w.analyze(a)
	w.semantic(a.Asset, axis(1, 0))
	ocr := []search.Candidate{{Asset: a.Asset, Source: search.SourceOCR, Rank: 1, RawScore: 1}}
	sc := owner.Of(w.alice)
	for _, c := range []struct {
		name string
		set  []id.ID
		want []id.ID
	}{
		{"no set", nil, []id.ID{a.MediaItem}},
		{"empty set", []id.ID{}, []id.ID{}},
	} {
		f := Filter{Scope: sc, Params: browse.Params{StackMode: browse.StackExpanded, Limit: 10}, Assets: c.set}
		if got := view(w, Search{}.Admitted(f, []id.ID{a.Asset})); got[a.Asset] != (len(c.want) > 0) {
			t.Errorf("%s: admitted %v", c.name, got)
		}
		fused := view(w, Search{}.Text(TextQuery{Filter: f, Query: "harbour", OCR: ocr, OCRRan: true}))
		if !fused.OK || !slices.Equal(itemIDs(fused.Refs), c.want) {
			t.Errorf("%s: text = %v ok %v", c.name, itemIDs(fused.Refs), fused.OK)
		}
		page := view(w, Search{}.List(ListQuery{Filter: f, Query: "harbour", OCR: ocr, OCRRan: true, TopK: 10, Pool: 10}))
		var got []id.ID
		for _, it := range page.Items {
			got = append(got, it.Media.ID)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: list = %v", c.name, got)
		}
		refs := view(w, Search{}.Visual(VisualQuery{Filter: f, Vector: &Vector{Model: "siglip2-base", Values: axis(1, 0)}, TopK: 10}))
		if !slices.Equal(itemIDs(refs), c.want) {
			t.Errorf("%s: visual = %v", c.name, itemIDs(refs))
		}
	}
}

// The best matches are the members a word found or that reach the strict bar;
// the rest of the set is in Refs alone.
func TestBestMatchesAreCutFromTheRest(t *testing.T) {
	w := newWorld(t)
	near := func(cos float64) []float32 { return axis(float32(cos), float32(math.Sqrt(1-cos*cos))) }
	add := func(name string, v []float32) id.ID {
		in := w.insert(w.alice, name, asset.Photo)
		w.analyze(in)
		if v != nil {
			w.semantic(in.Asset, v)
		}
		return in.MediaItem
	}
	strong, rest, named := add("a.jpg", near(0.2)), add("b.jpg", near(0.097)), add("harbour.jpg", nil)
	add("c.jpg", near(0.05))
	f := Filter{Scope: owner.Of(w.alice), Params: browse.Params{StackMode: browse.StackExpanded, Limit: 10}}
	got := view(w, Search{}.Text(TextQuery{Filter: f, Query: "harbour", Semantic: &Vector{Model: "siglip2-base", Values: axis(1, 0)}}))
	if !got.OK || got.Degraded || !slices.Equal(itemIDs(got.Refs), []id.ID{strong, rest, named}) || !slices.Equal(itemIDs(got.Best), []id.ID{strong, named}) {
		t.Errorf("refs %v, best %v, want %v and %v", itemIDs(got.Refs), itemIDs(got.Best), []id.ID{strong, rest, named}, []id.ID{strong, named})
	}
}

// The KNN read pushes the owner and the type into its own filter (legacy:
// buildVec1FilterConditions): another owner's or another type's vectors that
// outnumber ExpandedKNN(topK) and lie nearer the query do not crowd out the
// one the request asks for. Bob's photos lie on the query; Alice's one video
// lies farther.
func TestKNNPreFilterOwnerAndType(t *testing.T) {
	w := newWorld(t)
	near := axis(1, 0)
	for i := 0; i < search.ExpandedKNN(1)+2; i++ {
		b := w.insert(w.bob, fmt.Sprintf("bob-%d.jpg", i), asset.Photo)
		w.analyze(b)
		w.semantic(b.Asset, near)
	}
	mine := w.insert(w.alice, "clip.mp4", asset.Video)
	w.analyze(mine)
	w.semantic(mine.Asset, axis(1, 0.2))
	alice := int64(w.alice)
	video := "VIDEO"
	q := &Vector{Model: "siglip2-base", Values: near}
	for _, c := range []struct {
		name string
		p    browse.Params
		set  []id.ID
	}{
		{"owner the request names", browse.Params{Owner: &alice}, nil},
		{"type", browse.Params{AssetType: &video}, nil},
		{"types", browse.Params{AssetTypes: []string{"VIDEO", "AUDIO"}}, nil},
		{"named set", browse.Params{}, []id.ID{mine.Asset}},
	} {
		c.p.StackMode, c.p.Limit = browse.StackExpanded, 10
		f := Filter{Scope: owner.Everyone(), Params: c.p, Assets: c.set}
		refs := view(w, Search{}.Visual(VisualQuery{Filter: f, Vector: q, TopK: 1}))
		if !slices.Equal(itemIDs(refs), []id.ID{mine.MediaItem}) {
			t.Errorf("%s: visual = %v, want %v", c.name, itemIDs(refs), mine.MediaItem)
		}
		page := view(w, Search{}.List(ListQuery{Filter: f, Query: "zzz", Semantic: q, TopK: 1, Pool: 10}))
		if len(page.Items) != 1 || page.Items[0].Media == nil || page.Items[0].Media.ID != mine.MediaItem {
			t.Errorf("%s: list = %+v", c.name, page.Items)
		}
	}
}

// knnFilter derives the owner and the type as assetConds does; a type that is
// not one of the types admits nothing.
func TestKNNFilterCells(t *testing.T) {
	photo, video := "PHOTO", "VIDEO"
	seven := int64(7)
	cases := []struct {
		name  string
		sc    owner.Scope
		p     browse.Params
		who   owner.UserID
		types []string
		none  bool
	}{
		{"nothing", owner.Everyone(), browse.Params{}, 0, nil, false},
		{"scope's user wins", owner.Of(3), browse.Params{Owner: &seven}, 3, nil, false},
		{"owner named", owner.Everyone(), browse.Params{Owner: &seven}, 7, nil, false},
		{"type", owner.Everyone(), browse.Params{AssetType: &photo}, 0, []string{"PHOTO"}, false},
		{"types", owner.Everyone(), browse.Params{AssetTypes: []string{"PHOTO", "VIDEO"}}, 0, []string{"PHOTO", "VIDEO"}, false},
		{"type in types", owner.Everyone(), browse.Params{AssetType: &video, AssetTypes: []string{"PHOTO", "VIDEO"}}, 0, []string{"VIDEO"}, false},
		{"type not in types", owner.Everyone(), browse.Params{AssetType: &video, AssetTypes: []string{"PHOTO"}}, 0, nil, true},
	}
	for _, c := range cases {
		who, types, none := knnFilter(Filter{Scope: c.sc, Params: c.p})
		if who != c.who || !slices.Equal(types, c.types) || none != c.none {
			t.Errorf("%s: %v %v %v", c.name, who, types, none)
		}
	}
}
