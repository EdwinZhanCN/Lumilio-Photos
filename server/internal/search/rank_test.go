package search

import (
	"math"
	"sort"
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
)

func i32(v int32) *int32 { return &v }

func TestFuseWeightedRRF(t *testing.T) {
	a, b, c := id.Nth(1), id.Nth(2), id.Nth(3)
	w := map[string]float64{SourceEmbedding: 1, SourceOCR: 2}
	cands := []Candidate{
		{Asset: a, Source: SourceEmbedding, Rank: 1, RawScore: 0.5, BestTsMs: i32(900)},
		{Asset: b, Source: SourceEmbedding, Rank: 2},
		{Asset: b, Source: SourceOCR, Rank: 1, RawScore: 7},
		{Asset: c, Source: SourcePlace, Rank: 1}, // no weight: counts 1
		{Asset: id.ID{}, Source: SourceOCR, Rank: 1},
		{Asset: a, Source: SourceOCR, Rank: 0},
	}
	got := FuseWeightedRRF(cands, w, RRFK)
	if len(got) != 3 {
		t.Fatalf("got %d assets: %+v", len(got), got)
	}
	want := map[id.ID]float64{a: 1.0 / 61, b: 1.0/62 + 2.0/61, c: 1.0 / 61}
	for _, f := range got {
		if math.Abs(f.Score-want[f.Asset]) > 1e-12 {
			t.Errorf("%v: score %v, want %v", f.Asset, f.Score, want[f.Asset])
		}
	}
	if got[0].Asset != b {
		t.Errorf("best: %v, want b", got[0].Asset)
	}
	// a and c tie on score and best rank: the larger id text first.
	first, second := a, c
	if c.String() > a.String() {
		first, second = c, a
	}
	if got[1].Asset != first || got[2].Asset != second {
		t.Errorf("tie order: %v %v", got[1].Asset, got[2].Asset)
	}
	for _, f := range got {
		if f.Asset == a && (f.BestTsMs == nil || *f.BestTsMs != 900) {
			t.Errorf("a lost its frame: %+v", f)
		}
	}
}

func TestFuseKeepsTheBetterRankOfASource(t *testing.T) {
	a := id.Nth(1)
	cands := []Candidate{
		{Asset: a, Source: SourceOCR, Rank: 5, RawScore: 1},
		{Asset: a, Source: SourceOCR, Rank: 2, RawScore: 2},
		{Asset: a, Source: SourceOCR, Rank: 9, RawScore: 3},
	}
	got := FuseWeightedRRF(cands, nil, RRFK)
	if len(got) != 1 || got[0].Contributions[SourceOCR].Rank != 2 || math.Abs(got[0].Score-1.0/62) > 1e-12 || got[0].BestRank != 2 {
		t.Errorf("got %+v", got)
	}
}

func TestFuseEmbeddingFrameWins(t *testing.T) {
	a := id.Nth(1)
	got := FuseWeightedRRF([]Candidate{
		{Asset: a, Source: SourceOCR, Rank: 1, BestTsMs: i32(10)},
		{Asset: a, Source: SourceEmbedding, Rank: 3, BestTsMs: i32(20)},
	}, nil, RRFK)
	if *got[0].BestTsMs != 20 {
		t.Errorf("frame %d, want the embedding's", *got[0].BestTsMs)
	}
}

// Property: the fused order is by score, then best rank, then id text
// descending, whatever the input order; every asset appears once.
func TestFuseOrderInvariant(t *testing.T) {
	rng := newRNG(7)
	sources := []string{SourceEmbedding, SourceOCR, SourcePlace}
	for round := 0; round < 200; round++ {
		var cands []Candidate
		for i := 0; i < 1+rng.Intn(40); i++ {
			cands = append(cands, Candidate{Asset: id.Nth(uint64(1 + rng.Intn(12))), Source: sources[rng.Intn(3)], Rank: 1 + rng.Intn(10)})
		}
		w := map[string]float64{SourceEmbedding: 1 + rng.Float64(), SourceOCR: rng.Float64()}
		got := FuseWeightedRRF(cands, w, RRFK)
		seen := map[id.ID]bool{}
		for i, f := range got {
			if seen[f.Asset] {
				t.Fatalf("asset %v twice", f.Asset)
			}
			seen[f.Asset] = true
			if i == 0 {
				continue
			}
			p := got[i-1]
			ok := p.Score > f.Score || (p.Score == f.Score && (p.BestRank < f.BestRank || (p.BestRank == f.BestRank && p.Asset.String() > f.Asset.String())))
			if !ok {
				t.Fatalf("round %d: %+v before %+v", round, p, f)
			}
		}
		shuffled := append([]Candidate(nil), cands...)
		rng.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		again := FuseWeightedRRF(shuffled, w, RRFK)
		if len(again) != len(got) {
			t.Fatalf("size changed by the input order")
		}
	}
}

func TestPage(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}
	for _, c := range []struct {
		limit, offset int
		want          []int
	}{
		{2, 0, []int{1, 2}}, {2, 4, []int{5}}, {2, 5, []int{}}, {0, 0, []int{}}, {-1, 0, []int{}}, {3, -2, []int{1, 2, 3}}, {math.MaxInt, 1, []int{2, 3, 4, 5}},
	} {
		if got := Page(items, c.limit, c.offset); !same(got, c.want) {
			t.Errorf("Page(%d,%d) = %v, want %v", c.limit, c.offset, got, c.want)
		}
	}
	if got := Page([]int(nil), 5, 0); len(got) != 0 {
		t.Errorf("empty: %v", got)
	}
}

func TestNormalizeSearchPage(t *testing.T) {
	for in, want := range map[int]int{-1: 20, 0: 20, 1: 1, 100: 100, 1000: 1000, 1001: 1000} {
		if got := NormalizeSearchLimit(in); got != want {
			t.Errorf("limit %d: %d, want %d", in, got, want)
		}
	}
	if NormalizeOffset(-3) != 0 || NormalizeOffset(7) != 7 {
		t.Error("offset")
	}
	for _, c := range []struct{ topK, limit, offset, want int }{
		{0, 20, 0, 80}, {0, 5, 0, 50}, {0, 100, 100, 800}, {0, 1000, 500, 1000}, {30, 20, 0, 30}, {5000, 20, 0, 1000},
	} {
		if got := NormalizeTopK(c.topK, c.limit, c.offset); got != c.want {
			t.Errorf("%+v: %d", c, got)
		}
	}
	if !HasTextQuery(" a ") || HasTextQuery("  \t") {
		t.Error("HasTextQuery")
	}
}

func TestCanonicalizeSemantic(t *testing.T) {
	long := make([]float32, 1152)
	for i := range long {
		long[i] = 1
	}
	got := CanonicalizeSemantic(long)
	if len(got) != CanonicalDim {
		t.Fatalf("len %d", len(got))
	}
	var n float64
	for _, v := range got {
		n += float64(v) * float64(v)
	}
	if math.Abs(n-1) > 1e-5 {
		t.Errorf("norm^2 %v", n)
	}
	if long[0] != 1 {
		t.Error("the input changed")
	}
	zero := CanonicalizeSemantic([]float32{0, 0})
	if zero[0] != 0 || len(zero) != 2 {
		t.Errorf("zero: %v", zero)
	}
	short := CanonicalizeSemantic([]float32{3, 4})
	if math.Abs(float64(short[0])-0.6) > 1e-6 || math.Abs(float64(short[1])-0.8) > 1e-6 {
		t.Errorf("short: %v", short)
	}
}

// Property: L2Squared is the squared Euclidean distance (within float32
// rounding), symmetric, zero on equal vectors, and summed in the scalar order.
func TestL2Squared(t *testing.T) {
	rng := newRNG(3)
	for _, n := range []int{0, 1, 3, 7, 8, 9, 15, 16, 17, 100, 768} {
		for round := 0; round < 20; round++ {
			a, b := make([]float32, n), make([]float32, n)
			for i := range a {
				a[i], b[i] = rng.Float32()*2-1, rng.Float32()*2-1
			}
			var want float64
			for i := range a {
				d := float64(a[i]) - float64(b[i])
				want += d * d
			}
			got := L2Squared(a, b)
			if math.Abs(got-want) > 1e-4*(1+want) {
				t.Fatalf("n=%d: %v, want %v", n, got, want)
			}
			if L2Squared(a, b) != L2Squared(b, a) {
				t.Fatalf("n=%d: not symmetric", n)
			}
			if L2Squared(a, a) != 0 {
				t.Fatalf("n=%d: self distance %v", n, L2Squared(a, a))
			}
		}
	}
	// The scalar order is pinned exactly (vec1.c:998-1001): each float32 square
	// is added to a float64 running sum in index order. Here the float32 sum
	// of the same terms (1 + 2^-24 + 2^-24) rounds to 1, the float64 sum keeps
	// both 2^-24.
	small := float32(math.Ldexp(1, -12)) // its square is 2^-24
	a := []float32{1, small, small}
	if got, want := L2Squared(a, make([]float32, 3)), 1+math.Ldexp(1, -23); got != want {
		t.Errorf("scalar float64 running sum: %v, want %v", got, want)
	}
	if got := L2Squared([]float32{1, 2, 3}, []float32{1, 2}); got != 0 {
		t.Errorf("shorter length wins: %v", got)
	}
}

// For unit vectors the cosine follows from the squared distance: cos = 1 - d/2
// (d the squared distance), and CosineFromL2 takes the distance itself.
func TestCosineFromL2(t *testing.T) {
	rng := newRNG(5)
	for round := 0; round < 100; round++ {
		a, b := make([]float32, 32), make([]float32, 32)
		for i := range a {
			a[i], b[i] = rng.Float32()-0.5, rng.Float32()-0.5
		}
		a, b = Normalize(a), Normalize(b)
		d2 := L2Squared(a, b)
		if cos := CosineFromL2(math.Sqrt(d2)); math.Abs(cos-Dot(a, b)) > 1e-5 {
			t.Fatalf("cos %v, dot %v", cos, Dot(a, b))
		}
	}
	if CosineFromL2(0) != 1 || CosineFromL2(math.Sqrt(2)) > 1e-12 {
		t.Error("anchors")
	}
	cands := []Candidate{{RawScore: 0.1}, {RawScore: 1.3}, {RawScore: 0.9}}
	got := FilterByCosineFloor(cands, ImageQueryCosineFloor)
	if len(got) != 2 || got[0].RawScore != 0.1 || got[1].RawScore != 0.9 {
		t.Errorf("floor: %+v", got)
	}
}

func TestNormalizeMeanPoolEnsemble(t *testing.T) {
	if n := Normalize([]float32{3, 4}); math.Abs(float64(n[0])-0.6) > 1e-6 {
		t.Errorf("normalize: %v", n)
	}
	zero := []float32{0, 0}
	if n := Normalize(zero); n[0] != 0 || &n[0] == &zero[0] {
		t.Errorf("zero: %v", n)
	}
	m, err := MeanPool([][]float32{{1, 2}, {3, 4}})
	if err != nil || m[0] != 2 || m[1] != 3 {
		t.Errorf("mean: %v, %v", m, err)
	}
	for _, bad := range [][][]float32{nil, {{}}, {{1}, {1, 2}}} {
		if _, err := MeanPool(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
	p, err := EnsemblePrototype([][]float32{{10, 0}, {0, 3}})
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(Dot(p, p)-1) > 1e-6 {
		t.Errorf("prototype is not a unit vector: %v", p)
	}
	if _, err := EnsemblePrototype(nil); err == nil {
		t.Error("empty ensemble")
	}
}

func TestContrastiveScoreAndConfidence(t *testing.T) {
	asset, pos, neg := []float32{1, 0}, []float32{1, 0}, []float32{0.5, 0}
	if got := ContrastiveScore(asset, pos, neg); got != 0.5 {
		t.Errorf("score %v", got)
	}
	if got := ContrastiveScore(asset, pos, nil); got != 1 {
		t.Errorf("no negative: %v", got)
	}
	if c := ScoreToConfidence(0.3, 0.3); math.Abs(c-0.5) > 1e-12 {
		t.Errorf("at the threshold: %v", c)
	}
	last := -1.0
	for s := -2.0; s <= 2; s += 0.1 {
		c := ScoreToConfidence(s, 0)
		if c < 0 || c > 1 || c < last {
			t.Fatalf("confidence %v at %v after %v", c, s, last)
		}
		last = c
	}
	if ScoreToConfidence(math.NaN(), 0) != 0 {
		t.Error("NaN")
	}
}

func TestHitLessAndGroupHits(t *testing.T) {
	a, b, c := id.Nth(1), id.Nth(2), id.Nth(3)
	hits := []Hit{
		{Asset: a, Distance: 0.5},
		{Asset: a, FrameTs: i32(3000), Distance: 0.2},
		{Asset: a, FrameTs: i32(1000), Distance: 0.2},
		{Asset: b, Distance: 0.2},
		{Asset: c, FrameTs: i32(5), Distance: 0.9},
	}
	got := GroupHits(hits, nil, 10)
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	// a's nearest is its earlier frame; a and b tie at 0.2, the larger id text first.
	first, second := a, b
	if b.String() > a.String() {
		first, second = b, a
	}
	if got[0].Asset != first || got[1].Asset != second || got[2].Asset != c {
		t.Errorf("order %v %v %v", got[0].Asset, got[1].Asset, got[2].Asset)
	}
	for i, cand := range got {
		if cand.Rank != i+1 || cand.Source != SourceEmbedding {
			t.Errorf("candidate %d: %+v", i, cand)
		}
		if math.Abs(cand.RawScore-math.Sqrt(map[id.ID]float64{a: 0.2, b: 0.2, c: 0.9}[cand.Asset])) > 1e-12 {
			t.Errorf("raw score %v", cand.RawScore)
		}
		if cand.Asset == a && (cand.BestTsMs == nil || *cand.BestTsMs != 1000) {
			t.Errorf("a's frame: %v", cand.BestTsMs)
		}
		if cand.Asset == b && cand.BestTsMs != nil {
			t.Errorf("b has no frame: %v", *cand.BestTsMs)
		}
	}
	// A frame sorts before the photo row at equal distance.
	if !HitLess(Hit{Asset: a, FrameTs: i32(9), Distance: 1}, Hit{Asset: a, Distance: 1}) || HitLess(Hit{Asset: a, Distance: 1}, Hit{Asset: a, FrameTs: i32(9), Distance: 1}) {
		t.Error("frame before photo row")
	}
	if allowed := GroupHits(hits, func(x id.ID) bool { return x == c }, 10); len(allowed) != 1 || allowed[0].Asset != c {
		t.Errorf("allow: %+v", allowed)
	}
	if limited := GroupHits(hits, nil, 2); len(limited) != 2 {
		t.Errorf("limit: %+v", limited)
	}
	if none := GroupHits(hits, nil, 0); len(none) != 0 {
		t.Errorf("limit 0: %+v", none)
	}
}

// Property: GroupHits ranks by the best distance per Asset, whatever the order
// of the hits.
func TestGroupHitsOrderIndependent(t *testing.T) {
	rng := newRNG(11)
	for round := 0; round < 100; round++ {
		var hits []Hit
		for i := 0; i < 1+rng.Intn(30); i++ {
			h := Hit{Asset: id.Nth(uint64(1 + rng.Intn(8))), Distance: float64(rng.Intn(5)) / 4}
			if rng.Intn(2) == 0 {
				h.FrameTs = i32(int32(rng.Intn(4) * 1000))
			}
			hits = append(hits, h)
		}
		want := GroupHits(hits, nil, 100)
		rng.Shuffle(len(hits), func(i, j int) { hits[i], hits[j] = hits[j], hits[i] })
		got := GroupHits(hits, nil, 100)
		if !sameCands(got, want) {
			t.Fatalf("round %d: order of hits changed the result\n%+v\n%+v", round, got, want)
		}
		if !sort.SliceIsSorted(got, func(i, j int) bool { return got[i].RawScore < got[j].RawScore }) {
			t.Fatalf("not sorted by score: %+v", got)
		}
	}
}

func TestExpandedKNN(t *testing.T) {
	for in, want := range map[int]int{-1: 1, 0: 1, 1: 8, 50: 400, MaxCandidateSet: MaxKNN, MaxCandidateSet + 1: MaxKNN} {
		if got := ExpandedKNN(in); got != want {
			t.Errorf("ExpandedKNN(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestSelectProfile(t *testing.T) {
	p := SelectProfile("siglip2-base", "idx", "cat")
	if p.ProfileVersion != "siglip2-set-v1" || p.LanguageVersion != "en-v1" || p.NormalFloor != 0.090 || p.StrictFloor != 0.105 || p.LooseFloor != 0.080 {
		t.Errorf("english: %+v", p)
	}
	z := SelectProfile("SigLIP2-so400m", "idx", "猫")
	if z.LanguageVersion != "zh-hans-v1" || z.LooseFloor != 0.065 || z.NormalFloor != 0.075 || z.StrictFloor != 0.090 {
		t.Errorf("chinese: %+v", z)
	}
	g := SelectProfile("other", "idx", "猫")
	if g.ProfileVersion != "generic-cosine-v1" || g.NormalFloor != 0.090 || g.LanguageVersion != "zh-hans-v1" {
		t.Errorf("generic: %+v", g)
	}
	for s, want := range map[Strictness]float64{StrictnessLoose: 0.080, StrictnessNormal: 0.090, StrictnessStrict: 0.105, "": 0.090} {
		if got := p.CosFloor(s); got != want {
			t.Errorf("floor %q: %v, want %v", s, got, want)
		}
	}
	if ParseStrictness("strict") != StrictnessStrict || ParseStrictness("x") != StrictnessNormal || ParseStrictness("") != StrictnessNormal {
		t.Error("ParseStrictness")
	}
}

// The cutoff is the distance of unit vectors at the cosine floor, and a
// candidate at it is within.
func TestSetCutoff(t *testing.T) {
	for _, floor := range []float64{0.065, 0.09, 0.105, 0.5, 1} {
		cut := SetCutoff(floor)
		if math.Abs(CosineFromL2(cut)-floor) > 1e-9 {
			t.Errorf("floor %v: cutoff %v is at cosine %v", floor, cut, CosineFromL2(cut))
		}
	}
	if SetCutoff(2) != 0 {
		t.Error("a floor above 1 admits only the query itself")
	}
	cands := []Candidate{{RawScore: 0.5}, {RawScore: 1.0}, {RawScore: 1.2}}
	if got := WithinCutoff(cands, 1.0); len(got) != 2 {
		t.Errorf("within: %+v", got)
	}
}

func TestFuseSet(t *testing.T) {
	a, b := id.Nth(1), id.Nth(2)
	got := FuseSet([]Candidate{
		{Asset: a, Source: SourceEmbedding, Rank: 2, BestTsMs: i32(4)},
		{Asset: b, Source: SourceEmbedding, Rank: 1},
		{Asset: a, Source: SourceOCR, Rank: 1},
	}, map[string]float64{SourceEmbedding: 1, SourceOCR: 1})
	if len(got) != 2 || got[0].Asset != a || got[0].BestTsMs == nil || *got[0].BestTsMs != 4 {
		t.Errorf("got %+v", got)
	}
}

// ---------------------------------------------------------------------------

func TestTokenize(t *testing.T) {
	for in, want := range map[string]string{
		"听说你还在找白样 hello": "听说 说你 你还 还在 在找 找白 白样 hello",
		"hello world":    "hello world",
		"猫":              "猫",
		"  ":             "",
		"a猫猫b":           "a 猫猫 b",
		"かな カナ":          "かな カナ",
	} {
		if got := TokenizeForSearch(in); got != want {
			t.Errorf("TokenizeForSearch(%q) = %q, want %q", in, got, want)
		}
	}
	if TokenizeQuery("  Foo Bar ") != "Foo Bar" || TokenizeQuery(" ") != "" || TokenizeQuery("东京塔") != "东京 京塔" {
		t.Error("TokenizeQuery")
	}
}

func TestFTSMatchQuery(t *testing.T) {
	for in, want := range map[string]string{
		"":            "",
		"   ":         "",
		"tokyo tower": `"tokyo" AND "tower"`,
		`say "hi"`:    `"say" AND """hi"""`,
		"东京塔":         `"东京" AND "京塔"`,
		"  one  ":     `"one"`,
	} {
		if got := FTSMatchQuery(in); got != want {
			t.Errorf("FTSMatchQuery(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSplitText(t *testing.T) {
	for _, c := range []struct{ in, en, zh string }{
		{"Hello World", "Hello World", ""},
		{"你好世界 hello", "hello", "你好世界"},
		{"猫 dog", "dog", ""},
		{"abc123 456", "abc123 456", "abc123 456"},
		{"价格123元", "123", "价格 123"},
		{"", "", ""},
		{"--  --", "", ""},
	} {
		en, zh := SplitText(c.in)
		if en != c.en || zh != c.zh {
			t.Errorf("SplitText(%q) = %q, %q; want %q, %q", c.in, en, zh, c.en, c.zh)
		}
	}
}

func TestBuildDocument(t *testing.T) {
	d := BuildDocument(OCRSource{Asset: id.Nth(1), Owner: 3, Repository: "r", AssetType: "PHOTO", LifecycleState: "active", Revision: 4, TextItems: []string{"Open 24", "营业时间"}})
	if !d.HasSearchableText() || d.Owner != 3 || d.Revision != 4 || !strings.Contains(d.TextEN, "Open") || !strings.Contains(d.TextZH, "营业时间") || !strings.Contains(d.TextZH, "24") {
		t.Errorf("document %+v", d)
	}
	if BuildDocument(OCRSource{TextItems: []string{"猫", "-"}}).HasSearchableText() {
		t.Error("a lone Han character and punctuation are not searchable")
	}
}

func TestBoxAndItems(t *testing.T) {
	b := NewBox([][2]float32{{0.4, 0.6}, {10.5, 0}, {10, 5.4}, {0, 5}})
	want := []BoxPoint{{0, 1}, {11, 0}, {10, 5}, {0, 5}}
	if !same(b.Points, want) {
		t.Errorf("points %v", b.Points)
	}
	sq := NewBox([][2]float32{{0, 0}, {4, 0}, {4, 3}, {0, 3}})
	if sq.Area() != 12 || (Box{Points: sq.Points[:2]}).Area() != 0 {
		t.Errorf("area %v", sq.Area())
	}
	raw, err := sq.JSON()
	if err != nil || string(raw) != `[{"x":0,"y":0},{"x":4,"y":0},{"x":4,"y":3},{"x":0,"y":3}]` {
		t.Errorf("json %s, %v", raw, err)
	}
	items, err := ItemsOf([]Region{{Text: "héllo", Confidence: 0.5, Polygon: [][2]float32{{0, 0}, {4, 0}, {4, 3}, {0, 3}}}, {Text: "x"}})
	if err != nil || len(items) != 2 || items[0].Length != 6 || items[0].Area != 12 || items[0].Confidence != 0.5 || items[1].Area != 0 || string(items[1].Box) != `[]` {
		t.Errorf("items %+v, %v", items, err)
	}
}

func TestAITags(t *testing.T) {
	for in, want := range map[string]string{"": "", " ": "", "system": "system", " user ": "user", "ai": "ai", "bioclip_classify": "bioclip_classify", "zeroshot": "zeroshot", "weird": "ai"} {
		if got := NormalizeTagSource(in); got != want {
			t.Errorf("NormalizeTagSource(%q) = %q, want %q", in, got, want)
		}
	}
	if got := NormalizeTagSources([]string{"bioclip_classify", "ai", "user", "", "user", "x"}); !same(got, []string{"bioclip_classify", "ai", "user"}) {
		t.Errorf("sources %v", got)
	}
	got := DedupeAITags([]AITag{
		{Name: " Cat ", Confidence: 0.2, Source: "ai", Category: " animal "},
		{Name: "", Confidence: 1, Source: "ai"},
		{Name: "dog", Confidence: 1, Source: ""},
		{Name: "cat", Confidence: 0.9, Source: "zeroshot"},
		{Name: "CAT", Confidence: 0.1, Source: "ai"},
		{Name: "bird", Confidence: 0.4, Source: "ai"},
	})
	if len(got) != 2 || got[0].Name != "cat" || got[0].Confidence != 0.9 || got[1].Name != "bird" {
		t.Errorf("tags %+v", got)
	}
	if got[0].Source != "zeroshot" {
		t.Errorf("the more confident one wins whole: %+v", got[0])
	}
}

func sameCands(a, b []Candidate) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i], b[i]
		if x.Asset != y.Asset || x.Source != y.Source || x.Rank != y.Rank || x.RawScore != y.RawScore || (x.BestTsMs == nil) != (y.BestTsMs == nil) || (x.BestTsMs != nil && *x.BestTsMs != *y.BestTsMs) {
			return false
		}
	}
	return true
}
