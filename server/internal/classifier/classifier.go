// Package classifier is the model of the classifier unit: the zero-shot
// classifier definitions (smart-album recipes whose prompts are embedded into
// prototype vectors), the scoring of an image vector against them for the
// enrichment's zero-shot tags, and the scoring and ranking of the admin's
// preview (DESIGN 12 "The zero-shot tags", amendment 565). Everything here is a
// pure function of its arguments (legacy: server/internal/search/classify.go,
// CL; server/internal/search/indexing/classifier.go, CS).
//
// The vector arithmetic the old classify.go held (normalize, mean-pool,
// ensemble, dot, contrastive score, confidence) and the canonical form of a
// semantic vector (indexing/embedding_canonical.go) are already package
// search's, the same functions with the old formulas; this package composes
// them and adds the preview's cosine distance (DESIGN 6.2).
package classifier

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"lumilio.dev/server/internal/search"
)

// BackgroundPrompts build the generic "background" prototype, the "not this
// class" side of the zero-shot decision: a definition with no negative
// prompts, and a preview with none, is scored against it (CS:23-32).
var BackgroundPrompts = []string{
	"a photo",
	"an image",
	"a picture",
	"a random photograph",
}

// Definition is one row of classifier_definitions: a smart-album recipe and
// its stored prototypes (CS:34-49). Positive and Negative are nil while not
// built; Model and Dimensions are those of the stored positive prototype ("" and
// 0 while not built).
type Definition struct {
	ID              int64
	Slug            string
	DisplayName     string
	TagName         string
	Category        string
	PositivePrompts []string
	NegativePrompts []string
	Threshold       float64
	Enabled         bool
	Positive        []float32
	Negative        []float32
	Model           string
	Dimensions      int
}

// Current reports whether the definition's prototype need not be built again
// for the text model the background prototype was built with: its stored
// model is that one and it has a positive prototype (CS:169-171).
func (d Definition) Current(model string) bool {
	return d.Model == model && len(d.Positive) > 0
}

// Prototype is the prototype of one prompt list from the raw vectors of its
// prompts, in prompt order: each vector canonicalized (the 768 prefix, unit
// length; search.CanonicalizeSemantic is the old CanonicalizeSemanticVector),
// then ensembled (normalize, mean, normalize; CS:133-141, CL:56-66). No vector
// is an error.
func Prototype(vectors [][]float32) ([]float32, error) {
	canonical := make([][]float32, 0, len(vectors))
	for _, v := range vectors {
		canonical = append(canonical, search.CanonicalizeSemantic(v))
	}
	return search.EnsemblePrototype(canonical)
}

// ErrPromptModel is two prompts of one list embedded by different models
// (CS:127-130).
var ErrPromptModel = errors.New("prompt model mismatch")

// Hit is one definition that matched an image vector (CS:51-58).
type Hit struct {
	Slug       string
	TagName    string
	Category   string
	Score      float64
	Confidence float64
}

// Classify scores an image vector of model against the definitions in order
// (CS:196-246). The vector is compared as it is given, with no truncation or
// normalization (amendment 565, decision 5). A definition whose model is not
// the vector's, or whose dimensions are not the vector's length, is skipped.
// The negative side is the definition's negative prototype, else background
// (the caller passes it only when its length is the vector's, CS:250-257),
// else nothing: the plain positive dot. A hit needs score >= threshold; its
// confidence is ScoreToConfidence. An empty vector has no hit.
func Classify(defs []Definition, vector []float32, model string, background []float32) []Hit {
	if len(vector) == 0 {
		return nil
	}
	hits := make([]Hit, 0, len(defs))
	for _, d := range defs {
		if d.Model != model || d.Dimensions != len(vector) {
			continue
		}
		negative := d.Negative
		if len(negative) == 0 {
			negative = background
		}
		score := search.ContrastiveScore(vector, d.Positive, negative)
		if score < d.Threshold {
			continue
		}
		hits = append(hits, Hit{
			Slug: d.Slug, TagName: d.TagName, Category: d.Category,
			Score: score, Confidence: search.ScoreToConfidence(score, d.Threshold),
		})
	}
	return hits
}

// Tags are the zero-shot tags of the hits, in order: the tag name, the
// confidence as a float32, the source "zeroshot" and the definition's
// category (legacy: server/internal/ingest/queue/enrichment_runner.go:450-453).
func Tags(hits []Hit) []search.AITag {
	out := make([]search.AITag, 0, len(hits))
	for _, h := range hits {
		out = append(out, search.AITag{Name: h.TagName, Confidence: float32(h.Confidence), Source: search.TagSourceZeroshot, Category: h.Category})
	}
	return out
}

// The preview's limit (CS:270-272): one that is not in 1..MaxPreviewLimit is
// DefaultPreviewLimit.
const (
	DefaultPreviewLimit = 100
	MaxPreviewLimit     = 500
)

// PreviewLimit is the limit a preview runs with.
func PreviewLimit(limit int) int {
	if limit <= 0 || limit > MaxPreviewLimit {
		return DefaultPreviewLimit
	}
	return limit
}

// ErrBadVectors is a stored vector whose length is not the prototype's: the
// old vec1_cos_distance refused the pair, which failed the preview's query
// (legacy: server/internal/catalog/vec1ext/vec1.c:1127-1129).
var ErrBadVectors = errors.New("vec1_cos_distance: bad arguments")

// CosDistance is vec1_cos_distance: 1 - dot/sqrt(|a|²|b|²), and 1 when either
// vector is zero (DESIGN 6.2, amendment 415). It sums as the old function did
// on amd64, where the legacy build never compiled the AVX2 path (as
// search.L2Squared, whose comment cites the build): the three sums are float32
// running sums of float32 products in order, their product of squares is a
// float32, and the root and the quotient are double (vec1.c:1063-1072). Two
// lengths that differ are ErrBadVectors.
//
// TODO(port): an arm64 recording would have used the NEON 4-lane float32 sums
// (vec1.c:1045-1060); the inputs evidence amd64 only, as for search.L2Squared.
func CosDistance(a, b []float32) (float64, error) {
	if len(a) != len(b) {
		return 0, fmt.Errorf("%w: %d and %d components", ErrBadVectors, len(a), len(b))
	}
	var dot, as, bs float32
	for i := range a {
		// The explicit conversions forbid fusing a product into its sum.
		dot += float32(a[i] * b[i])
		as += float32(a[i] * a[i])
		bs += float32(b[i] * b[i])
	}
	if as == 0 || bs == 0 {
		return 1, nil
	}
	return 1 - float64(dot)/math.Sqrt(float64(float32(as*bs))), nil
}

// PreviewScore is the preview's contrastive margin of one stored vector:
// cos_distance(e, negative) - cos_distance(e, positive) (CS:289-301).
func PreviewScore(e, positive, negative []float32) (float64, error) {
	dn, err := CosDistance(e, negative)
	if err != nil {
		return 0, err
	}
	dp, err := CosDistance(e, positive)
	if err != nil {
		return 0, err
	}
	return dn - dp, nil
}

// Frame is one stored search vector of an active Asset in the default space:
// a photo has one, a video one per frame. Asset is the asset_id text.
type Frame struct {
	Asset  string
	Vector []float32
}

// Match is one Asset a preview ranked (CS:60-64).
type Match struct {
	Asset string
	Score float64
}

// nilAsset is the text of the nil UUID, which the old scan skipped (CS:327-329).
const nilAsset = "00000000-0000-0000-0000-000000000000"

// Rank is the preview's query over the frames (CS:298-314): an Asset is
// scored by its best frame (MAX of PreviewScore), kept when the score is at
// least threshold, ordered by score then asset_id, both descending, and cut to
// limit. A frame that cannot be compared fails the whole ranking, as the
// query's error did.
func Rank(frames []Frame, positive, negative []float32, threshold float64, limit int) ([]Match, error) {
	best := map[string]float64{}
	for _, f := range frames {
		s, err := PreviewScore(f.Vector, positive, negative)
		if err != nil {
			return nil, err
		}
		if prev, ok := best[f.Asset]; !ok || s > prev {
			best[f.Asset] = s
		}
	}
	out := make([]Match, 0, len(best))
	for asset, score := range best {
		if score >= threshold {
			out = append(out, Match{Asset: asset, Score: score})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Asset > out[j].Asset
	})
	if limit >= 0 && len(out) > limit {
		out = out[:limit]
	}
	kept := out[:0]
	for _, m := range out {
		if m.Asset != nilAsset {
			kept = append(kept, m)
		}
	}
	return kept, nil
}
