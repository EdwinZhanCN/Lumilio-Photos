package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/kernel/cell"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/search"
)

// Classify is the zero-shot classification of an enrichment's semantic
// vector of model: the tags of the scored definitions it matches (CS:196-246;
// DESIGN 12). The vector is compared as the enrichment gives it.
//
// TODO(port): amendment 565, decision 5. The old server compared the raw
// vector with canonical prototypes (768-prefix, unit length), so with a model
// whose raw vector is longer than 768 no definition is ever scored, and a
// vector that is not unit length scales the score by its norm. Reproduced;
// the owner may decide to canonicalize here.
func (s *Service) Classify(dl wait.Deadline, vector []float32, model string) ([]search.AITag, error) {
	if len(vector) == 0 {
		return nil, nil
	}
	defs, background, err := s.scored(dl)
	if err != nil {
		return nil, err
	}
	if len(background) != len(vector) {
		background = nil
	}
	return classifier.Tags(classifier.Classify(defs, vector, model, background)), nil
}

// scored is the scored definitions, from the cell while they have not
// expired, else read on the generation's reader and kept until now +
// DefinitionsTTL, now read before the read (CS:347-366, amendment 565
// decision 3); and the background prototype of the generation's last pass.
func (s *Service) scored(dl wait.Deadline) ([]classifier.Definition, []float32, error) {
	now := s.cfg.Clock.Now()
	c := cell.Do(s.memo, func(m *memo) memo { return *m })
	if c.loaded && now.Before(c.expires) {
		return c.defs, c.background, nil
	}
	defs, err := s.cfg.Catalog.Scored(dl)
	if err != nil {
		return nil, nil, fmt.Errorf("load classifier definitions: %w", err)
	}
	expires := now.Add(DefinitionsTTL)
	background := cell.Do(s.memo, func(m *memo) []float32 {
		m.defs, m.loaded, m.expires = defs, true, expires
		return m.background
	})
	return defs, background, nil
}

// PreviewRequest is an ad-hoc classifier to evaluate over the library.
type PreviewRequest struct {
	Positive  []string
	Negative  []string
	Threshold float64
	Limit     int
}

// errNoPositive is a preview with no positive prompt (CS:267-269); the route
// refuses it before (huma's minItems).
var errNoPositive = errors.New("at least one positive prompt is required")

// Preview embeds the request's prompts and ranks the active Assets sc sees
// (INV-07; the route's administrator sees every owner's, as the old query
// read them, CS:259-337) by the contrastive margin, in the old order: the
// text-embed task unavailable is search.ErrSemanticUnavailable; the limit
// clamped; the positive, then the negative or background, prototype (an
// embed failure, an empty vector or two models is a plain error); the
// semantic default space; its vectors scored. The preview writes nothing and
// neither reads nor writes the cell (amendment 565 decision 4). dl is the
// route's SearchRequest deadline, handed to every embed and read.
func (s *Service) Preview(dl wait.Deadline, sc owner.Scope, req PreviewRequest) ([]classifier.Match, error) {
	if !s.cfg.Lumen.Available(lumen.TaskSemanticTextEmbed) {
		return nil, fmt.Errorf("%w: semantic text embedding unavailable", search.ErrSemanticUnavailable)
	}
	if len(req.Positive) == 0 {
		return nil, errNoPositive
	}
	limit := classifier.PreviewLimit(req.Limit)
	positive, model, err := s.prototype(dl, req.Positive)
	if err != nil {
		return nil, err
	}
	negativePrompts := req.Negative
	if len(negativePrompts) == 0 {
		negativePrompts = classifier.BackgroundPrompts
	}
	negative, _, err := s.prototype(dl, negativePrompts)
	if err != nil {
		return nil, err
	}
	// TODO(port): amendment 565, decision 4. The old preview resolved the
	// space in a writer transaction that created the prompts' space and made
	// it the semantic default when there was none; this one only reads the
	// default. With none there is no vector to score (vectors are stored only
	// in the default, and a reset deletes them before it clears it), so the
	// answer is the same empty list, but the prompts' space is no longer made
	// the default for the next upload's vectors.
	space, err := s.cfg.Catalog.DefaultSpace(dl)
	if err != nil {
		return nil, err
	}
	if space == nil {
		return []classifier.Match{}, nil
	}
	if space.Model != model || space.Dimensions != int64(len(positive)) {
		return nil, fmt.Errorf("%w: default semantic search space is %s/%d, query embedding is %s/%d",
			search.ErrSemanticUnavailable, space.Model, space.Dimensions, model, len(positive))
	}
	frames, err := s.cfg.Catalog.Frames(dl, sc, space.ID)
	if err != nil {
		return nil, err
	}
	matches, err := classifier.Rank(frames, positive, negative, req.Threshold, limit)
	if err != nil {
		return nil, fmt.Errorf("preview query: %w", err)
	}
	return matches, nil
}
