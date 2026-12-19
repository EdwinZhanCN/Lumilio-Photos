package compose

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

// SetResult is a semantic set retrieval's members, nearest first, and how it
// ran.
type SetResult struct {
	IDs  []id.ID
	Meta search.SetMeta
}

// Set is the agent's semantic set retrieval (agent-svc's file, DESIGN 6.3
// "The search seams", amendment 551; legacy: RetrieveSet,
// search/setretrieve.go:158-260, through SearchAssetIDsSemanticForOwner):
// setHits's exact retrieval, the old flat-index answer, with the strictness's
// cut-off and limit in place of normal and search.MaxKNN, each Asset once at its
// nearest vector, at most limit of them. A query whose space does not compare is
// search.ErrSemanticUnavailable. The meta is the one the old flat index filled:
// calibrated, the floor and cut-off, the profile, complete when the vectors
// read did not reach limit, exact for the strict path.
func (Search) Set(f Filter, v Vector, query string, strictness search.Strictness, limit int) db.Read[SetResult] {
	return func(q db.Query) (SetResult, error) {
		if limit <= 0 {
			return SetResult{}, fmt.Errorf("maxResults must be positive")
		}
		sp, err := spaceFor(q, v)
		if err != nil {
			return SetResult{}, err
		}
		if sp == nil {
			return SetResult{}, search.ErrSemanticUnavailable
		}
		model := sp.Model
		if model == "" {
			model = v.Model
		}
		profile := search.SelectProfile(model, fmt.Sprintf("vec1-flat/embedding-space/%d", sp.ID), query)
		floor := profile.CosFloor(strictness)
		cutoff := search.SetCutoff(floor)
		meta := search.SetMeta{
			Calibrated: true, CosFloor: floor, Cutoff: cutoff,
			ProfileVersion: profile.ProfileVersion, ModelVersion: profile.ModelVersion,
			IndexVersion: profile.IndexVersion, LanguageVersion: profile.LanguageVersion,
		}
		who, types, none := knnFilter(f)
		if none {
			meta.Complete = true
			return SetResult{IDs: []id.ID{}, Meta: meta}, nil
		}
		hits, err := embeddings.Nearest(f.Scope, searchstore.NearestQuery{
			Space: sp.ID, Vector: v.Values, Lifecycle: lifecycleOf(f.Params), Owner: who, Types: types,
			Limit: limit, MaxDistance2: cutoff * cutoff,
		})(q)
		if err != nil {
			return SetResult{}, fmt.Errorf("semantic set retrieval: %w", err)
		}
		grouped := search.GroupHits(hits, nil, limit)
		out := SetResult{IDs: make([]id.ID, 0, len(grouped)), Meta: meta}
		for _, c := range grouped {
			out.IDs = append(out.IDs, c.Asset)
		}
		out.Meta.Scanned = len(grouped)
		out.Meta.Complete = len(hits) < limit
		out.Meta.Exact = strictness == search.StrictnessStrict
		return out, nil
	}
}
