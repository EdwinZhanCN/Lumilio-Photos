package ops

import (
	"errors"
	"strings"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
)

// The seams of the agent (agent-svc's file in search-svc's ops package,
// DESIGN 6.3 "The search seams" and "The pin's asset set in the gallery and
// the search", amendment 551). None adds a statement.

var errPinSimilar = errors.New("similar_to_asset_id is not supported for pin search")

// SemanticSet is the old SearchAssetIDsSemanticForOwner
// (assets/service.go:1641-1653): the query embedded as the text search does,
// no embedding search.ErrSemanticUnavailable, then the exact set retrieval in
// the scope's owner's Assets at the strictness, at most limit of them.
func (s *Service) SemanticSet(dl wait.Deadline, sc owner.Scope, query string, strictness search.Strictness, limit int) ([]id.ID, search.SetMeta, error) {
	r := s.cfg.Reader
	v := s.embedText(r, dl, query)
	if v == nil {
		return nil, search.SetMeta{}, search.ErrSemanticUnavailable
	}
	got, err := view(r, dl, compose.Search{}.Set(compose.Filter{Scope: sc}, *v, query, strictness, limit))
	if err != nil {
		return nil, got.Meta, err
	}
	return got.IDs, got.Meta, nil
}

// TextSet is the old SearchAssetIDsOCRForOwner (assets/service.go:1655-1668):
// the index's matches of the query with the scope's owner as its one filter,
// each page admitted in that scope, at most limit of them.
func (s *Service) TextSet(dl wait.Deadline, sc owner.Scope, query string, limit int) ([]id.ID, error) {
	f := compose.Filter{Scope: sc}
	admit := func(hits []id.ID) (map[id.ID]bool, error) {
		return s.cfg.Catalog.Admitted(s.cfg.Reader, dl, f, hits)
	}
	var filters Filters
	if u, one := sc.User(); one {
		v := int32(u)
		filters.Owner = &v
	}
	got, err := s.cfg.Index.Matches(query, filters, limit, admit)
	if err != nil {
		return nil, err
	}
	out := make([]id.ID, 0, len(got))
	for _, c := range got {
		out = append(out, c.Asset)
	}
	return out, nil
}

// SearchIn is Search over an agent pin's Assets (legacy: the pin search
// route, api/agent/pins.go:316-336): the sort, a stack mode (any refused), the
// enhancement mode (empty is auto), a non-blank similar_to_asset_id refused,
// then resolve with search type filename unchanged; the resolved set is then
// source narrowed by the Event, place or region the request names (source's order,
// non-nil), and the text search's remaining steps run unchanged.
func (s *Service) SearchIn(dl wait.Deadline, req SearchRequest, source []id.ID) (SearchResult, error) {
	if err := browse.ValidateSortBy(req.SortBy); err != nil {
		return SearchResult{}, bad(err)
	}
	if strings.TrimSpace(req.StackMode) != "" {
		return SearchResult{}, bad(errStackMode)
	}
	if err := ValidateEnhancementMode(req.EnhancementMode); err != nil {
		return SearchResult{}, bad(err)
	}
	mode := req.EnhancementMode
	if mode == "" {
		mode = ModeAuto
	}
	if req.SimilarTo != nil && strings.TrimSpace(*req.SimilarTo) != "" {
		return SearchResult{}, bad(errPinSimilar)
	}
	query := strings.TrimSpace(req.Query)
	r := s.cfg.Reader
	f, err := s.resolve(r, dl, req.Scope, browse.Request{
		Query: query, SearchType: browse.SearchFilename, Filter: req.Filter, SortBy: req.SortBy,
		ViewerTimezone: req.ViewerTimezone, Limit: req.Limit, Offset: req.Offset,
	})
	if err != nil {
		return SearchResult{}, err
	}
	f.Assets = sourceWithin(source, f.Assets)
	return s.text(r, dl, f, query, NormalizeEnhancementMode(mode), NormalizeTopResults(req.TopResultsLimit))
}

// sourceWithin is source narrowed by a named set: source itself (non-nil)
// when nothing was named, else the members of source that named holds, in
// source's order.
func sourceWithin(source, named []id.ID) []id.ID {
	if named == nil {
		if source == nil {
			return []id.ID{}
		}
		return source
	}
	return intersect(source, named)
}
