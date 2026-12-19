package ops

import (
	"errors"
	"math"
	"slices"
	"testing"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
)

func scoredDef(id int64, model string, positive []float32, threshold float64) classifier.Definition {
	return classifier.Definition{ID: id, Slug: "d", TagName: "tag", Category: "smart_album", Threshold: threshold,
		Positive: positive, Model: model, Dimensions: len(positive)}
}

// A definition of another model or another length than the vector is
// skipped; an empty vector reads nothing.
func TestClassifySkipsMismatches(t *testing.T) {
	f := newFixture(t, true)
	f.cat.scored = []classifier.Definition{scoredDef(1, "m", []float32{1, 0}, -1)}
	dl := wait.Shutdown.Start(f.clk)
	for name, c := range map[string]struct {
		vec   []float32
		model string
	}{
		"model":  {[]float32{1, 0}, "other"},
		"length": {[]float32{1, 0, 0}, "m"},
	} {
		if got, err := f.svc.Classify(dl, c.vec, c.model); err != nil || len(got) != 0 {
			t.Errorf("%s mismatch: %v %v", name, got, err)
		}
	}
	if got, err := f.svc.Classify(dl, nil, "m"); err != nil || got != nil || f.cat.count("Scored") != 1 {
		t.Errorf("empty vector: %v %v %v", got, err, f.cat.calls)
	}
}

// With no background and no negative prototype a definition scores the plain
// positive dot: the confidence is ScoreToConfidence of it.
func TestClassifyPlainPositiveDot(t *testing.T) {
	f := newFixture(t, true)
	f.cat.scored = []classifier.Definition{scoredDef(1, "m", []float32{0.6, 0.8}, 0.03)}
	got, err := f.svc.Classify(wait.Shutdown.Start(f.clk), []float32{1, 0}, "m")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	want := search.AITag{Name: "tag", Confidence: float32(search.ScoreToConfidence(0.6, 0.03)), Source: "zeroshot", Category: "smart_album"}
	if math.Abs(float64(got[0].Confidence-want.Confidence)) > 1e-6 || got[0].Name != want.Name || got[0].Source != want.Source || got[0].Category != want.Category {
		t.Errorf("tag %+v, want %+v", got[0], want)
	}
}

// The scored list is read once and kept 60 s from the instant before the
// read: within them a second Classify reads nothing, at 60 s it reads again.
func TestClassifyCachesTheList(t *testing.T) {
	f := newFixture(t, true)
	f.cat.scored = []classifier.Definition{scoredDef(1, "m", []float32{1, 0}, 0)}
	classify := func() {
		t.Helper()
		if _, err := f.svc.Classify(wait.Shutdown.Start(f.clk), []float32{1, 0}, "m"); err != nil {
			t.Fatal(err)
		}
	}
	classify()
	f.clk.Advance(DefinitionsTTL - 1)
	classify()
	if n := f.cat.count("Scored"); n != 1 {
		t.Fatalf("read %d times within the TTL", n)
	}
	f.clk.Advance(1)
	classify()
	if n := f.cat.count("Scored"); n != 2 {
		t.Errorf("read %d times after the TTL", n)
	}
	// An empty list is kept as well.
	f.cat.scored = nil
	f.clk.Advance(DefinitionsTTL)
	classify()
	classify()
	if n := f.cat.count("Scored"); n != 3 {
		t.Errorf("an empty list was read %d times", n)
	}
}

// The vector is not normalized: twice the vector is twice the score.
func TestClassifyDoesNotNormalize(t *testing.T) {
	f := newFixture(t, true)
	// Score of [1,0] is 0.5, below 0.75; of [2,0] it is 1, above.
	f.cat.scored = []classifier.Definition{scoredDef(1, "m", []float32{0.5, 0}, 0.75)}
	dl := wait.Shutdown.Start(f.clk)
	if got, _ := f.svc.Classify(dl, []float32{1, 0}, "m"); len(got) != 0 {
		t.Errorf("unit vector: %v", got)
	}
	if got, _ := f.svc.Classify(dl, []float32{2, 0}, "m"); len(got) != 1 {
		t.Errorf("twice the vector: %v", got)
	}
}

// The preview: with no default space it answers no matches, reads no vector
// and asks for no write.
func TestPreviewWithoutADefaultSpace(t *testing.T) {
	f := newFixture(t, true)
	got, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), PreviewRequest{Positive: []string{"a cat"}})
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("%v %v", got, err)
	}
	if want := []string{"DefaultSpace"}; !slices.Equal(f.cat.calls, want) {
		t.Errorf("calls %v, want %v", f.cat.calls, want)
	}
}

// A default space of another model or another size is
// search.ErrSemanticUnavailable; the same model and size scores the space's
// vectors, read in the caller's scope.
func TestPreviewDefaultSpace(t *testing.T) {
	for name, c := range map[string]struct {
		space *search.Space
		ok    bool
	}{
		"other model": {&search.Space{ID: 7, Model: "other", Dimensions: 2}, false},
		"other size":  {&search.Space{ID: 7, Model: "m", Dimensions: 3}, false},
		"same":        {&search.Space{ID: 7, Model: "m", Dimensions: 2}, true},
	} {
		f := newFixture(t, true)
		f.cat.space = c.space
		f.cat.frames = []classifier.Frame{{Asset: "x", Vector: []float32{1, 0}}}
		got, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), PreviewRequest{Positive: []string{"a cat"}})
		switch {
		case c.ok && (err != nil || len(got) != 1 || got[0].Asset != "x" || got[0].Score != 0):
			t.Errorf("%s: %v %v", name, got, err)
		case !c.ok && !errors.Is(err, search.ErrSemanticUnavailable):
			t.Errorf("%s: %v, want ErrSemanticUnavailable", name, err)
		case !c.ok && f.cat.count("Frames") != 0:
			t.Errorf("%s: read the vectors", name)
		case c.ok && f.cat.scope != owner.Everyone():
			t.Errorf("%s: vectors read in scope %v, want the caller's", name, f.cat.scope)
		}
	}
}

// The text-embed task unavailable is search.ErrSemanticUnavailable, before
// any prompt is embedded.
func TestPreviewWithoutTheTask(t *testing.T) {
	f := newFixture(t, true)
	f.lum.availableAt = -1
	_, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), PreviewRequest{Positive: []string{"a cat"}})
	if !errors.Is(err, search.ErrSemanticUnavailable) || len(f.lum.embeds) != 0 || len(f.cat.calls) != 0 {
		t.Errorf("%v embeds %v calls %v", err, f.lum.embeds, f.cat.calls)
	}
}

// The prompts are embedded with no space selector, the positive ones first;
// with no negative prompts the background prompts are the negative side. An
// embed failure is a plain error, not ErrSemanticUnavailable.
func TestPreviewEmbedsThePrompts(t *testing.T) {
	f := newFixture(t, true)
	if _, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), PreviewRequest{Positive: []string{"a cat", "a dog"}}); err != nil {
		t.Fatal(err)
	}
	var texts []string
	for _, e := range f.lum.embeds {
		texts = append(texts, e.text)
		if e.space != "" {
			t.Errorf("%q embedded with selector %q", e.text, e.space)
		}
	}
	if want := append([]string{"a cat", "a dog"}, classifier.BackgroundPrompts...); !slices.Equal(texts, want) {
		t.Errorf("embedded %v, want %v", texts, want)
	}
	f.lum.embeds = nil
	if _, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), PreviewRequest{Positive: []string{"a cat"}, Negative: []string{"a house"}}); err != nil {
		t.Fatal(err)
	}
	if len(f.lum.embeds) != 2 || f.lum.embeds[1].text != "a house" {
		t.Errorf("embeds %+v", f.lum.embeds)
	}
	f.lum.fail = map[string]bool{"a house": true}
	_, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), PreviewRequest{Positive: []string{"a cat"}, Negative: []string{"a house"}})
	if !errors.Is(err, errEmbed) || errors.Is(err, search.ErrSemanticUnavailable) {
		t.Errorf("negative embed failure: %v", err)
	}
}

// The limit is clamped and the threshold applied: three Assets, limit -4 is
// 100, limit 1 is one, a threshold above every score is none.
func TestPreviewLimitAndThreshold(t *testing.T) {
	f := newFixture(t, true)
	f.cat.space = &search.Space{ID: 1, Model: "m", Dimensions: 2}
	f.cat.frames = []classifier.Frame{{Asset: "a", Vector: []float32{1, 0}}, {Asset: "b", Vector: []float32{1, 0}}, {Asset: "c", Vector: []float32{1, 0}}}
	for _, c := range []struct {
		req  PreviewRequest
		want []string
	}{
		{PreviewRequest{Positive: []string{"p"}, Limit: -4}, []string{"c", "b", "a"}},
		{PreviewRequest{Positive: []string{"p"}, Limit: 1}, []string{"c"}},
		{PreviewRequest{Positive: []string{"p"}, Limit: 1000}, []string{"c", "b", "a"}},
		{PreviewRequest{Positive: []string{"p"}, Threshold: 0.1}, nil},
		{PreviewRequest{Positive: []string{"p"}, Threshold: -0.5}, []string{"c", "b", "a"}},
	} {
		got, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), c.req)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, m := range got {
			ids = append(ids, m.Asset)
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%+v: %v, want %v", c.req, ids, c.want)
		}
	}
}

// The preview neither reads nor writes the cell: a preview leaves the
// scored list unread.
func TestPreviewLeavesTheCell(t *testing.T) {
	f := newFixture(t, true)
	if _, err := f.svc.Preview(wait.SearchRequest.Start(f.clk), owner.Everyone(), PreviewRequest{Positive: []string{"p"}}); err != nil {
		t.Fatal(err)
	}
	if f.cat.count("Scored") != 0 || f.cat.count("Enabled") != 0 {
		t.Errorf("calls %v", f.cat.calls)
	}
}
