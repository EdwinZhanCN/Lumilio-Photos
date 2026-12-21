package search

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"

	"lumilio.dev/server/internal/kernel/id"
)

// Sources of a candidate (legacy: search/types.go).
const (
	SourceEmbedding = "embedding"
	SourceOCR       = "ocr"
	SourcePlace     = "place"
)

// LifecycleActive is the lifecycle state browse and search show by default;
// missing and trashed Assets are listed only when asked for.
const LifecycleActive = "active"

// Candidate is one Asset a retriever found, with its rank in that retriever.
type Candidate struct {
	Asset    id.ID
	Source   string
	Rank     int
	RawScore float64
	// BestTsMs is the nearest matching frame of a video Asset (the frame
	// timestamp of the max-pooled row); nil for photos and other sources.
	BestTsMs *int32
}

// Contribution is what one source added to an Asset's fused score.
type Contribution struct {
	Rank     int
	Weight   float64
	RRFScore float64
	RawScore float64
}

// Fused is an Asset after fusion: its score, what each source contributed and
// the best frame of any.
type Fused struct {
	Asset         id.ID
	Score         float64
	Contributions map[string]Contribution
	BestRank      int
	BestTsMs      *int32
}

// FuseWeightedRRF fuses the rankings of several sources into one, best first
// (legacy: search/service.go fuseWeightedRRF). A source's contribution to an
// Asset is weight/(k+rank), a source with no positive weight counts 1, a
// candidate with no Asset or no positive rank is ignored, and an Asset a
// source ranks twice keeps the better rank. Ties on the score are broken by
// the best rank, then by the larger id text.
func FuseWeightedRRF(candidates []Candidate, weights map[string]float64, k float64) []Fused {
	by := map[id.ID]*Fused{}
	for _, c := range candidates {
		if c.Asset.IsZero() || c.Rank <= 0 {
			continue
		}
		w := weights[c.Source]
		if w <= 0 {
			w = 1
		}
		rrf := w / (k + float64(c.Rank))
		item, ok := by[c.Asset]
		if !ok {
			item = &Fused{Asset: c.Asset, Contributions: map[string]Contribution{}, BestRank: c.Rank, BestTsMs: c.BestTsMs}
			by[c.Asset] = item
		}
		if existing, exists := item.Contributions[c.Source]; exists {
			if existing.Rank <= c.Rank {
				continue
			}
			item.Score -= existing.RRFScore
		}
		item.Score += rrf
		item.Contributions[c.Source] = Contribution{Rank: c.Rank, Weight: w, RRFScore: rrf, RawScore: c.RawScore}
		if c.Rank < item.BestRank {
			item.BestRank = c.Rank
		}
		// The embedding channel's timestamp is preferred when it has one.
		if c.Source == SourceEmbedding && c.BestTsMs != nil {
			item.BestTsMs = c.BestTsMs
		} else if item.BestTsMs == nil && c.BestTsMs != nil {
			item.BestTsMs = c.BestTsMs
		}
	}
	out := make([]Fused, 0, len(by))
	for _, item := range by {
		out = append(out, *item)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score == out[j].Score {
			if out[i].BestRank == out[j].BestRank {
				return out[i].Asset.String() > out[j].Asset.String()
			}
			return out[i].BestRank < out[j].BestRank
		}
		return out[i].Score > out[j].Score
	})
	return out
}

// Page is the window of a ranked list: empty for a limit that is not positive
// or an offset past the end.
func Page[T any](items []T, limit, offset int) []T {
	if len(items) == 0 || limit <= 0 {
		return []T{}
	}
	if offset < 0 {
		offset = 0
	}
	if offset >= len(items) {
		return []T{}
	}
	end := offset + limit
	if end < offset || end > len(items) {
		end = len(items)
	}
	return append([]T(nil), items[offset:end]...)
}

// NormalizeSearchLimit is the page of an aggregate search: not positive is the
// default, above the candidate pool's maximum is that maximum.
func NormalizeSearchLimit(limit int) int {
	if limit <= 0 {
		return SearchPageDefault
	}
	if limit > CandidatePoolMax {
		return CandidatePoolMax
	}
	return limit
}

// NormalizeOffset is a negative offset made 0.
func NormalizeOffset(offset int) int {
	if offset < 0 {
		return 0
	}
	return offset
}

// NormalizeTopK is how many candidates each retriever is asked for: the
// caller's, capped, else four times the Assets the page reaches, between 50
// and 1000.
func NormalizeTopK(topK, limit, offset int) int {
	if topK > 0 {
		return min(topK, CandidatePoolMax)
	}
	needed := (limit + offset) * CandidateMultiplier
	needed = max(needed, CandidatePoolMin)
	return min(needed, CandidatePoolMax)
}

// HasTextQuery says the request has a query to run (legacy: hasTextQuery).
func HasTextQuery(query string) bool { return strings.TrimSpace(query) != "" }

// ---------------------------------------------------------------------------
// Vector arithmetic. The stored semantic vectors are compared in SQLite, by
// Vec1 (search/store); the arithmetic here is that of the query vectors and
// of the comparisons made in Go, with vec1's formulas.

// CanonicalDim is the stored and queried dimension of a semantic vector
// (legacy: indexing/embedding_canonical.go).
const CanonicalDim = 768

// CanonicalizeSemantic maps a raw model embedding into the canonical space:
// the leading CanonicalDim components, L2-normalized. A zero vector is a copy.
// The input is never changed.
func CanonicalizeSemantic(vec []float32) []float32 {
	if len(vec) > CanonicalDim {
		vec = vec[:CanonicalDim]
	}
	out := make([]float32, len(vec))
	copy(out, vec)
	var sum float64
	for _, v := range out {
		sum += float64(v) * float64(v)
	}
	if sum == 0 {
		return out
	}
	norm := float32(math.Sqrt(sum))
	for i := range out {
		out[i] /= norm
	}
	return out
}

// L2Squared is vec1_l2_distance: the squared Euclidean distance, summed as
// the old function did on amd64, where the legacy build never compiled the
// AVX2 path (vec1.c:95-97,975-985 under __AVX2__; CFLAGS -O3 -DNDEBUG only):
// the float32 difference squared in float32, added to a double running sum in
// order (vec1.c:998-1001), so the scores and so the order of results are the
// old server's. The vectors are of one length; extra components of the longer
// one are ignored.
//
// TODO(port): an arm64 recording would have used the NEON 4-lane float32 sum
// (vec1.c:987-996); the inputs evidence amd64 only (migration/inputs/baseline.md:15,18).
func L2Squared(a, b []float32) float64 {
	n := min(len(a), len(b))
	var s float64
	for i := range n {
		d := a[i] - b[i]
		// The explicit conversion forbids fusing the product into the sum.
		s += float64(d * d)
	}
	return s
}

// Normalize is a unit-length copy of v; a zero vector is returned as a copy.
func Normalize(v []float32) []float32 {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	out := make([]float32, len(v))
	if norm == 0 {
		copy(out, v)
		return out
	}
	for i, x := range v {
		out[i] = float32(float64(x) / norm)
	}
	return out
}

// MeanPool averages equal-length vectors into one.
func MeanPool(vectors [][]float32) ([]float32, error) {
	if len(vectors) == 0 {
		return nil, fmt.Errorf("%w: meanpool: no vectors", ErrInvalid)
	}
	dim := len(vectors[0])
	if dim == 0 {
		return nil, fmt.Errorf("%w: meanpool: empty vector", ErrInvalid)
	}
	acc := make([]float64, dim)
	for _, v := range vectors {
		if len(v) != dim {
			return nil, fmt.Errorf("%w: meanpool: dimension mismatch (%d != %d)", ErrInvalid, len(v), dim)
		}
		for i, x := range v {
			acc[i] += float64(x)
		}
	}
	out := make([]float32, dim)
	for i, x := range acc {
		out[i] = float32(x / float64(len(vectors)))
	}
	return out, nil
}

// EnsemblePrototype is the prompt-ensemble prototype: each vector normalized,
// mean-pooled, the mean normalized. A unit vector, so its dot with a unit
// image vector is their cosine.
func EnsemblePrototype(vectors [][]float32) ([]float32, error) {
	normalized := make([][]float32, 0, len(vectors))
	for _, v := range vectors {
		normalized = append(normalized, Normalize(v))
	}
	mean, err := MeanPool(normalized)
	if err != nil {
		return nil, err
	}
	return Normalize(mean), nil
}

// Dot is the dot product, over the shorter length.
func Dot(a, b []float32) float64 {
	n := min(len(a), len(b))
	var sum float64
	for i := range n {
		sum += float64(a[i]) * float64(b[i])
	}
	return sum
}

// ContrastiveScore is the zero-shot binary decision: cos(asset, positive) -
// cos(asset, negative); an empty negative is the plain positive cosine.
func ContrastiveScore(asset, positive, negative []float32) float64 {
	score := Dot(asset, positive)
	if len(negative) > 0 {
		score -= Dot(asset, negative)
	}
	return score
}

// ConfidenceGain shapes how sharply the contrastive margin maps to [0, 1].
const ConfidenceGain = 12.0

// ScoreToConfidence maps a margin to a confidence by a logistic centred on the
// threshold (exactly 0.5 at it).
func ScoreToConfidence(score, threshold float64) float64 {
	c := 1.0 / (1.0 + math.Exp(-ConfidenceGain*(score-threshold)))
	if math.IsNaN(c) || c < 0 {
		return 0
	}
	if c > 1 {
		return 1
	}
	return c
}

// ImageQueryCosineFloor drops the unrelated tail of an image-to-image search
// (legacy: search/visual.go; tuned only with a fixture and a test, not a
// setting).
const ImageQueryCosineFloor = 0.25

// CosineFromL2 is the cosine of two unit vectors at L2 distance l2:
// 1 - l2^2/2.
func CosineFromL2(l2 float64) float64 { return 1 - (l2*l2)/2 }

// FilterByCosineFloor keeps the candidates whose L2 score reaches the floor as
// a cosine, in order.
func FilterByCosineFloor(candidates []Candidate, floor float64) []Candidate {
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		if CosineFromL2(c.RawScore) >= floor {
			out = append(out, c)
		}
	}
	return out
}

// Hit is one stored vector scored against a query: the Asset, the frame of a
// video (nil for a photo) and the squared distance.
type Hit struct {
	Asset    id.ID
	FrameTs  *int32
	Distance float64
}

// HitLess orders hits as the old statement did: nearest first, the photo row
// before frames, earlier frames first (`ORDER BY distance, frame_ts_ms IS NULL,
// frame_ts_ms`; a NULL frame sorts after a number there, so a photo row
// follows a frame at equal distance), then by asset id text descending.
func HitLess(a, b Hit) bool {
	if a.Distance != b.Distance {
		return a.Distance < b.Distance
	}
	if (a.FrameTs == nil) != (b.FrameTs == nil) {
		return a.FrameTs != nil
	}
	if a.FrameTs != nil && *a.FrameTs != *b.FrameTs {
		return *a.FrameTs < *b.FrameTs
	}
	return a.Asset.String() > b.Asset.String()
}

// GroupHits is the old ranked CTE: for each Asset the nearest vector (its
// squared distance and the frame it is at, the earliest frame on a tie), the
// Assets nearest first and ties by the larger id text, at most limit of them
// and only the Assets allow admits (nil admits every one). The score is
// the square root of the squared distance, the L2 distance the fusion
// reports (legacy: squareRootCandidateDistances).
func GroupHits(hits []Hit, allow func(id.ID) bool, limit int) []Candidate {
	best := map[id.ID]Hit{}
	for _, h := range hits {
		if allow != nil && !allow(h.Asset) {
			continue
		}
		if cur, ok := best[h.Asset]; !ok || HitLess(h, cur) {
			best[h.Asset] = h
		}
	}
	list := make([]Hit, 0, len(best))
	for _, h := range best {
		list = append(list, h)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Distance != list[j].Distance {
			return list[i].Distance < list[j].Distance
		}
		return list[i].Asset.String() > list[j].Asset.String()
	})
	if limit >= 0 && len(list) > limit {
		list = list[:limit]
	}
	out := make([]Candidate, len(list))
	for i, h := range list {
		out[i] = Candidate{Asset: h.Asset, Source: SourceEmbedding, Rank: i + 1, RawScore: math.Sqrt(h.Distance), BestTsMs: h.FrameTs}
	}
	return out
}

// MaxKNN is the work bound of one nearest-vector request and KNNExpansion how
// many vectors one requested Asset may take (a video has many frames).
const (
	MaxKNN       = 65_536
	KNNExpansion = 8
	// MaxCandidateSet is the Assets the pool of one request may name.
	MaxCandidateSet = MaxKNN / KNNExpansion
)

// ExpandedKNN is the vectors a request for topK Assets reads (legacy:
// expandedEmbeddingKNNLimit).
func ExpandedKNN(topK int) int {
	if topK <= 0 {
		return 1
	}
	if topK > MaxCandidateSet {
		return MaxKNN
	}
	return topK * KNNExpansion
}

// ---------------------------------------------------------------------------
// Set retrieval

// Strictness selects the relevance bar of a set retrieval.
type Strictness string

const (
	StrictnessLoose  Strictness = "loose"
	StrictnessNormal Strictness = "normal"
	StrictnessStrict Strictness = "strict"
)

// ParseStrictness reads a strictness; anything else is normal.
func ParseStrictness(raw string) Strictness {
	switch Strictness(raw) {
	case StrictnessLoose, StrictnessNormal, StrictnessStrict:
		return Strictness(raw)
	}
	return StrictnessNormal
}

// Profile versions the semantic membership policy: the cosine floor of each
// strictness for a model and a query language.
type Profile struct {
	ProfileVersion  string
	ModelVersion    string
	IndexVersion    string
	LanguageVersion string
	LooseFloor      float64
	NormalFloor     float64
	StrictFloor     float64
}

// CosFloor is the profile's floor for a strictness.
func (p Profile) CosFloor(s Strictness) float64 {
	switch s {
	case StrictnessLoose:
		return p.LooseFloor
	case StrictnessStrict:
		return p.StrictFloor
	case StrictnessNormal:
	}
	return p.NormalFloor
}

// QueryLanguage is the language version of a query: Chinese when it holds a
// Han character.
func QueryLanguage(query string) string {
	for _, r := range query {
		if unicode.Is(unicode.Han, r) {
			return "zh-hans-v1"
		}
	}
	return "en-v1"
}

// SelectProfile is deterministic and explicit: a relaxed threshold needs a new
// profile version (legacy: SelectEmbeddingSpaceProfile).
func SelectProfile(modelVersion, indexVersion, query string) Profile {
	language := QueryLanguage(query)
	p := Profile{
		ProfileVersion: "generic-cosine-v1", ModelVersion: modelVersion, IndexVersion: indexVersion,
		LanguageVersion: language, LooseFloor: 0.080, NormalFloor: 0.090, StrictFloor: 0.105,
	}
	if strings.Contains(strings.ToLower(modelVersion), "siglip2") {
		p.ProfileVersion = "siglip2-set-v1"
		if language == "zh-hans-v1" {
			// SigLIP 2's observed Chinese-query cosine scale is slightly lower.
			p.LooseFloor, p.NormalFloor, p.StrictFloor = 0.065, 0.075, 0.090
		}
	}
	return p
}

// SetCutoff is the largest L2 distance a unit vector may have to be at or
// above a cosine floor: sqrt(2(1-floor)).
func SetCutoff(cosFloor float64) float64 { return math.Sqrt(math.Max(0, 2*(1-cosFloor))) }

// WithinCutoff keeps the candidates whose L2 score is at most the cutoff, in
// order.
func WithinCutoff(candidates []Candidate, cutoff float64) []Candidate {
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		if c.RawScore <= cutoff {
			out = append(out, c)
		}
	}
	return out
}

// SetMeta reports how a set retrieval ran.
type SetMeta struct {
	Calibrated bool
	CosFloor   float64
	Cutoff     float64
	Scanned    int
	// Complete says the set is provably whole.
	Complete bool
	// Exact marks the strict full scan.
	Exact           bool
	ProfileVersion  string
	ModelVersion    string
	IndexVersion    string
	LanguageVersion string
}

// Scored is one member of a fused set with its confidence.
type Scored struct {
	Asset    id.ID
	Score    float64
	BestTsMs *int32
}

// FuseSet fuses the channels of a set into the whole set, in confidence
// order; no top-K is applied (legacy: setretrieve.go FuseSet).
func FuseSet(candidates []Candidate, weights map[string]float64) []Scored {
	fused := FuseWeightedRRF(candidates, weights, RRFK)
	out := make([]Scored, len(fused))
	for i, f := range fused {
		out[i] = Scored{Asset: f.Asset, Score: f.Score, BestTsMs: f.BestTsMs}
	}
	return out
}
