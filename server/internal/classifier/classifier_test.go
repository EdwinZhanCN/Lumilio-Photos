package classifier

import (
	"errors"
	"math"
	"slices"
	"testing"

	"lumilio.dev/server/internal/search"
)

func norm(v []float32) float64 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	return math.Sqrt(s)
}

// The prototype of one vector and of several is unit length (CL:56-66,
// amendment 565 item 1).
func TestPrototypeIsUnitLength(t *testing.T) {
	for name, vs := range map[string][][]float32{
		"one":     {{3, 4, 0}},
		"several": {{3, 4, 0}, {0, 0, 2}, {1, -1, 5}},
	} {
		p, err := Prototype(vs)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if n := norm(p); math.Abs(n-1) > 1e-6 {
			t.Errorf("%s: |prototype| = %v, want 1", name, n)
		}
	}
	if _, err := Prototype(nil); err == nil {
		t.Error("a prototype of no vector was built")
	}
}

// A zero vector stays zero: it has no direction to normalize (CL:7-20).
func TestPrototypeOfZeroStaysZero(t *testing.T) {
	p, err := Prototype([][]float32{{0, 0, 0}, {0, 0, 0}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p, []float32{0, 0, 0}) {
		t.Errorf("prototype of zero vectors = %v", p)
	}
}

// Each prompt vector is canonicalized first: a vector longer than the
// canonical dimension keeps its 768 prefix (EC:18-26).
func TestPrototypeTakesTheCanonicalPrefix(t *testing.T) {
	long := make([]float32, search.CanonicalDim+10)
	long[0] = 1
	long[search.CanonicalDim+5] = 100 // beyond the prefix: dropped
	p, err := Prototype([][]float32{long})
	if err != nil {
		t.Fatal(err)
	}
	if len(p) != search.CanonicalDim || p[0] != 1 {
		t.Errorf("len %d, p[0] %v", len(p), p[0])
	}
}

// The contrastive score is the positive dot less the negative dot, and the
// plain positive dot with no negative (CL:83-90).
func TestContrastiveScore(t *testing.T) {
	asset := []float32{1, 0}
	pos := []float32{0.6, 0.8}
	neg := []float32{0.8, 0.6}
	if got := search.ContrastiveScore(asset, pos, neg); math.Abs(got-(0.6-0.8)) > 1e-6 {
		t.Errorf("with a negative: %v", got)
	}
	if got := search.ContrastiveScore(asset, pos, nil); math.Abs(got-0.6) > 1e-6 {
		t.Errorf("without a negative: %v", got)
	}
}

// The confidence is exactly 0.5 at the threshold and rises above it
// (CL:96-109).
func TestConfidenceAtTheThreshold(t *testing.T) {
	if got := search.ScoreToConfidence(0.03, 0.03); got != 0.5 {
		t.Errorf("at the threshold: %v", got)
	}
	if got := search.ScoreToConfidence(0.5, 0.03); got <= 0.5 || got > 1 {
		t.Errorf("above the threshold: %v", got)
	}
}

// A definition is current for a model when its stored model is that one and
// it has a positive prototype (CS:169-171), cell by cell.
func TestCurrent(t *testing.T) {
	for _, c := range []struct {
		model    string
		positive []float32
		want     bool
	}{
		{"m", []float32{1}, true},
		{"m", nil, false},
		{"other", []float32{1}, false},
		{"", nil, false},
	} {
		d := Definition{Model: c.model, Positive: c.positive}
		if got := d.Current("m"); got != c.want {
			t.Errorf("model %q positive %v: %v, want %v", c.model, c.positive, got, c.want)
		}
	}
}

func def(slug string, threshold float64, pos, neg []float32) Definition {
	return Definition{Slug: slug, TagName: slug + "-tag", Category: "smart_album", Threshold: threshold,
		Positive: pos, Negative: neg, Model: "m", Dimensions: len(pos)}
}

// A definition of another model or another length than the vector is
// skipped (CS:212-225).
func TestClassifySkipsOtherModelOrLength(t *testing.T) {
	d := def("a", 0, []float32{1, 0}, nil)
	if hits := Classify([]Definition{d}, []float32{1, 0}, "other", nil); len(hits) != 0 {
		t.Errorf("another model scored: %v", hits)
	}
	if hits := Classify([]Definition{d}, []float32{1, 0, 0}, "m", nil); len(hits) != 0 {
		t.Errorf("another length scored: %v", hits)
	}
	if hits := Classify([]Definition{d}, []float32{1, 0}, "m", nil); len(hits) != 1 {
		t.Errorf("the same model and length did not score: %v", hits)
	}
	if hits := Classify([]Definition{d}, nil, "m", nil); hits != nil {
		t.Errorf("an empty vector scored: %v", hits)
	}
}

// The negative side: the definition's own, else the background, else none
// (the plain positive dot; CS:229-233).
func TestClassifyNegativeSide(t *testing.T) {
	vec := []float32{1, 0}
	pos := []float32{0.6, 0.8}
	bg := []float32{0.8, 0.6}
	own := []float32{0, 1}
	score := func(d Definition, background []float32) float64 {
		hits := Classify([]Definition{d}, vec, "m", background)
		if len(hits) != 1 {
			t.Fatalf("hits %v", hits)
		}
		return hits[0].Score
	}
	if got := score(def("a", -1, pos, own), bg); math.Abs(got-0.6) > 1e-6 {
		t.Errorf("own negative: %v", got)
	}
	if got := score(def("a", -1, pos, nil), bg); math.Abs(got-(0.6-0.8)) > 1e-6 {
		t.Errorf("background: %v", got)
	}
	if got := score(def("a", -1, pos, nil), nil); math.Abs(got-0.6) > 1e-6 {
		t.Errorf("no background: %v", got)
	}
}

// A hit needs score >= threshold; its confidence is 0.5 at the threshold
// and its tag is the zero-shot tag of the definition (CS:234-243,
// enrichment_runner.go:450-453).
func TestClassifyThresholdAndTag(t *testing.T) {
	vec := []float32{1, 0}
	at := def("at", 0.5, []float32{0.5, 0}, nil)       // score 0.5
	below := def("below", 0.6, []float32{0.5, 0}, nil) // score 0.5 < 0.6
	hits := Classify([]Definition{at, below}, vec, "m", nil)
	if len(hits) != 1 || hits[0].Slug != "at" || hits[0].Confidence != 0.5 {
		t.Fatalf("hits %+v", hits)
	}
	tags := Tags(hits)
	want := search.AITag{Name: "at-tag", Confidence: 0.5, Source: "zeroshot", Category: "smart_album"}
	if len(tags) != 1 || tags[0] != want {
		t.Errorf("tags %+v", tags)
	}
}

// The vector is compared as given: a vector twice as long scores twice as
// much (amendment 565, decision 5).
func TestClassifyDoesNotNormalize(t *testing.T) {
	d := def("a", -10, []float32{1, 0}, nil)
	h1 := Classify([]Definition{d}, []float32{1, 0}, "m", nil)
	h2 := Classify([]Definition{d}, []float32{2, 0}, "m", nil)
	if len(h1) != 1 || len(h2) != 1 || h2[0].Score != 2*h1[0].Score {
		t.Errorf("scores %v %v", h1, h2)
	}
}

// The limit clamp (CS:270-272), cell by cell.
func TestPreviewLimit(t *testing.T) {
	for in, want := range map[int]int{-4: 100, 0: 100, 1: 1, 500: 500, 501: 100, 1000: 100} {
		if got := PreviewLimit(in); got != want {
			t.Errorf("PreviewLimit(%d) = %d, want %d", in, got, want)
		}
	}
}

// The cosine distance of vec1: 1 for a zero vector, 0 for the same
// direction, 2 for the opposite; another length is refused (DESIGN 6.2).
func TestCosDistance(t *testing.T) {
	for _, c := range []struct {
		a, b []float32
		want float64
	}{
		{[]float32{1, 0}, []float32{2, 0}, 0},
		{[]float32{1, 0}, []float32{-1, 0}, 2},
		{[]float32{1, 0}, []float32{0, 1}, 1},
		{[]float32{0, 0}, []float32{0, 1}, 1},
		{[]float32{1, 0}, []float32{0, 0}, 1},
	} {
		got, err := CosDistance(c.a, c.b)
		if err != nil || math.Abs(got-c.want) > 1e-6 {
			t.Errorf("CosDistance(%v, %v) = %v, %v; want %v", c.a, c.b, got, err, c.want)
		}
	}
	if _, err := CosDistance([]float32{1}, []float32{1, 0}); !errors.Is(err, ErrBadVectors) {
		t.Errorf("lengths that differ: %v", err)
	}
}

// The sums are float32, as the old function's on amd64: a value whose
// float64 sum differs from its float32 sum gives the float32 answer.
func TestCosDistanceSumsInFloat32(t *testing.T) {
	a := []float32{1e8, 1, -1e8}
	b := []float32{1, 1, 1}
	got, err := CosDistance(a, b)
	if err != nil {
		t.Fatal(err)
	}
	// float32: 1e8 + 1 rounds to 1e8, so dot is 0 and the distance exactly
	// 1; in float64 dot would be 1 and the distance just under 1.
	if got != 1 {
		t.Errorf("CosDistance = %v, want 1", got)
	}
}

// The preview ranks an Asset by its best frame, keeps scores at or over the
// threshold, orders by score then asset_id descending and cuts at limit
// (CS:298-314).
func TestRank(t *testing.T) {
	pos := []float32{1, 0}
	neg := []float32{0, 1}
	// score = dist(e, neg) - dist(e, pos)
	frames := []Frame{
		{Asset: "a", Vector: []float32{1, 0}}, // 1 - 0 = 1
		{Asset: "a", Vector: []float32{0, 1}}, // 0 - 1 = -1 (a's worse frame)
		{Asset: "b", Vector: []float32{1, 1}}, // 0
		{Asset: "c", Vector: []float32{1, 1}}, // 0
		{Asset: "d", Vector: []float32{0, 1}}, // -1
		{Asset: nilAsset, Vector: []float32{1, 0}},
	}
	got, err := Rank(frames, pos, neg, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, m := range got {
		order = append(order, m.Asset)
	}
	if want := []string{"a", "c", "b"}; !slices.Equal(order, want) {
		t.Errorf("order %v, want %v (%+v)", order, want, got)
	}
	if math.Abs(got[0].Score-1) > 1e-6 {
		t.Errorf("a's score %v, want its best frame's 1", got[0].Score)
	}
	// The limit counts the nil Asset (a, nil, c), which the old scan then
	// skipped.
	got, _ = Rank(frames, pos, neg, -5, 3)
	if len(got) != 2 || got[0].Asset != "a" || got[1].Asset != "c" {
		t.Errorf("limit 3: %+v", got)
	}
	if _, err := Rank([]Frame{{Asset: "x", Vector: []float32{1}}}, pos, neg, 0, 10); !errors.Is(err, ErrBadVectors) {
		t.Errorf("a vector of another length: %v", err)
	}
}
