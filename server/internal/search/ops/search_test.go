package ops

import (
	"slices"
	"testing"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
)

// opened is a service whose OCR index holds the sources, rebuilt at open.
func opened(t *testing.T, f *fakeCatalog, sources ...search.OCRSource) *Service {
	t.Helper()
	f.sources = sources
	s := service(t, f, nil, false)
	if err := s.OpenStores(dl()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.CloseStores(dl()) })
	return s
}

func ocrAssets(cs []search.Candidate) []id.ID {
	out := make([]id.ID, len(cs))
	for i, c := range cs {
		out[i] = c.Asset
	}
	return out
}

// The Repository is not an index filter: a document holds one representative
// Repository of an Asset that may be in several, and the relational
// post-filter checks it (legacy: search/retrievers.go:281-289).
func TestOCRLeavesTheRepositoryToThePostFilter(t *testing.T) {
	f := &fakeCatalog{}
	doc := source(1, 1, "harbour sunset")
	doc.Repository = id.Nth(501).String()
	s := opened(t, f, doc)
	other := id.Nth(502).String()
	if _, err := s.Search(dl(), SearchRequest{
		Scope: owner.Everyone(), Query: "harbour", Filter: browse.Filter{RepositoryID: &other}, Limit: 10,
	}); err != nil {
		t.Fatal(err)
	}
	if f.text == nil || !f.text.OCRRan || !slices.Equal(ocrAssets(f.text.OCR), []id.ID{id.Nth(1)}) {
		t.Fatalf("OCR candidates %+v", f.text)
	}
	if len(f.admitted) == 0 {
		t.Error("the OCR matches were not post-filtered")
	}
}

// The OCR channel post-filters each page of index hits and keeps paging until
// limit pass (legacy: retrievers.go:290-340): a filter that only the last
// hits pass needs more raw hits than the limit, and more than one page.
func TestOCRPagesUntilTheLimitPass(t *testing.T) {
	f := &fakeCatalog{admit: map[id.ID]bool{}}
	var docs []search.OCRSource
	for n := uint64(1); n <= ocrPage+44; n++ {
		docs = append(docs, source(n, 1, "harbour"))
	}
	wanted := []id.ID{}
	for n := uint64(ocrPage + 35); n <= ocrPage+44; n++ {
		f.admit[id.Nth(n)] = true
		wanted = append(wanted, id.Nth(n))
	}
	s := opened(t, f, docs...)

	// The semantic list: a pool of 200 candidates per channel.
	if _, err := s.List(nil, dl(), owner.Everyone(), browse.Params{Query: "harbour", Limit: 1}, nil); err != nil {
		t.Fatal(err)
	}
	if f.list == nil || !f.list.OCRRan {
		t.Fatalf("list query %+v", f.list)
	}
	got := ocrAssets(f.list.OCR)
	slices.SortFunc(got, func(a, b id.ID) int { return compareIDs(a, b) })
	slices.SortFunc(wanted, func(a, b id.ID) int { return compareIDs(a, b) })
	if !slices.Equal(got, wanted) {
		t.Errorf("list OCR candidates %v, want %v", got, wanted)
	}
	if len(f.admitted) < 2 {
		t.Errorf("%d post-filter reads, want one per page", len(f.admitted))
	}

	// At most limit pass, ranked from 1 in index order.
	cands, ran := s.ocrMatches(nil, dl(), compose.Filter{Scope: owner.Everyone()}, "harbour", 3)
	if !ran || len(cands) != 3 {
		t.Fatalf("limited matches %v %v", cands, ran)
	}
	for i, c := range cands {
		if !f.admit[c.Asset] || c.Rank != i+1 || c.Source != search.SourceOCR {
			t.Errorf("candidate %d = %+v", i, c)
		}
	}
}

func compareIDs(a, b id.ID) int {
	switch {
	case a.String() < b.String():
		return -1
	case a.String() > b.String():
		return 1
	}
	return 0
}

// A set the request names stays a set when it is empty: an Event with no
// Assets, a place with none, and an Event disjoint from the place give the
// fused, visual and list reads a non-nil empty set (legacy:
// assets/service.go:1173-1186, place_scope.go:79-99), not no filter.
func TestEmptyEventOrPlaceSetIsASet(t *testing.T) {
	key := place.EncodeKey("Paris", "", "France")
	ev := "e"
	cases := []struct {
		name           string
		events, placed []id.ID
		filter         browse.Filter
		want           []id.ID
	}{
		{"no set", nil, nil, browse.Filter{}, nil},
		{"unknown Event", nil, nil, browse.Filter{EventID: &ev}, []id.ID{}},
		{"empty place", nil, []id.ID{}, browse.Filter{PlaceKey: &key}, []id.ID{}},
		{"empty Event with a place", []id.ID{}, []id.ID{id.Nth(1)}, browse.Filter{EventID: &ev, PlaceKey: &key}, []id.ID{}},
		{"Event disjoint from the place", []id.ID{id.Nth(2)}, []id.ID{id.Nth(1)}, browse.Filter{EventID: &ev, PlaceKey: &key}, []id.ID{}},
		{"region beside the place", nil, []id.ID{id.Nth(1), id.Nth(3)}, browse.Filter{PlaceKey: &key, RegionID: &ev}, []id.ID{id.Nth(3)}},
		{"Event within the place", []id.ID{id.Nth(2), id.Nth(1)}, []id.ID{id.Nth(1)}, browse.Filter{EventID: &ev, PlaceKey: &key}, []id.ID{id.Nth(1)}},
	}
	for _, c := range cases {
		f := &fakeCatalog{events: c.events, placed: c.placed, region: []id.ID{id.Nth(3), id.Nth(4)}}
		s := service(t, f, nil, false)
		if _, err := s.Search(dl(), SearchRequest{Scope: owner.Of(2), Query: "harbour", Filter: c.filter, Limit: 10}); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if f.text == nil || (f.text.Assets == nil) != (c.want == nil) || !slices.Equal(f.text.Assets, c.want) {
			t.Errorf("%s: text set %#v, want %#v", c.name, f.text.Assets, c.want)
		}
		sim := id.Nth(9).String()
		if _, err := s.Search(dl(), SearchRequest{Scope: owner.Of(2), SimilarTo: &sim, Filter: c.filter, Limit: 10}); err != nil {
			t.Fatalf("%s: similar: %v", c.name, err)
		}
		if f.visual == nil || (f.visual.Assets == nil) != (c.want == nil) {
			t.Errorf("%s: visual set %#v, want %#v", c.name, f.visual.Assets, c.want)
		}
	}
	// The list hands on the set browse resolved, an empty one included.
	f := &fakeCatalog{}
	s := service(t, f, nil, false)
	if _, err := s.List(nil, dl(), owner.Of(2), browse.Params{Query: "harbour", Limit: 5}, []id.ID{}); err != nil {
		t.Fatal(err)
	}
	if f.list == nil || f.list.Assets == nil {
		t.Errorf("list set %#v, want an empty set", f.list)
	}
}

// The top results are the best matches, at most the section: none when the set
// does not fill it, and none when the meaning of the query was not searched by.
func TestTopResultsAreTheBestMatches(t *testing.T) {
	refs := make([]compose.Ref, 4)
	for i := range refs {
		refs[i].Item.ID = id.Nth(uint64(i + 1))
	}
	for name, c := range map[string]struct {
		fused   compose.Fused
		section int
		want    int
	}{
		"the best":             {compose.Fused{OK: true, Refs: refs, Best: refs[:2]}, 3, 2},
		"at most the section":  {compose.Fused{OK: true, Refs: refs, Best: refs[:3]}, 2, 2},
		"none stand out":       {compose.Fused{OK: true, Refs: refs}, 3, 0},
		"a set too small":      {compose.Fused{OK: true, Refs: refs, Best: refs[:2]}, 5, 0},
		"no semantic analysis": {compose.Fused{OK: true, Degraded: true, Refs: refs, Best: refs[:2]}, 3, 0},
	} {
		f := &fakeCatalog{fused: c.fused}
		got, err := opened(t, f).Search(dl(), SearchRequest{Scope: owner.Everyone(), Query: "harbour", TopResultsLimit: c.section, Limit: 10})
		if err != nil || len(got.Top) != c.want || got.Top == nil || len(got.Results) != 4 {
			t.Errorf("%s: %d top of %d results, %v; want %d", name, len(got.Top), len(got.Results), err, c.want)
		}
	}
}
