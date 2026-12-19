package ops

import (
	"strings"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// ListIn is List over a set another unit hands in: an agent pin's Assets in
// snapshot order (agent-svc's file, DESIGN 6.3 "The pin's asset set in the
// gallery and the search", amendment 551; legacy: AssetSetSource of kind pin,
// api/agent/pins.go:413-433). resolve runs unchanged; then the resolved set is
// source itself when the request named neither an Event nor a place, else the
// members of source the resolved set holds, in source's order, non-nil (the
// old applyEventScope and applyPlaceScope over a set source,
// assets/service.go:1170-1186, place_scope.go:79-97); then List's remaining
// steps.
func (s *Service) ListIn(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request, source []id.ID) (ListResult, error) {
	res, err := s.resolve(r, dl, sc, req)
	if err != nil {
		return ListResult{}, err
	}
	res.assets = within(source, res.assets)
	if res.params.SearchType == browse.SearchSemantic && strings.TrimSpace(res.params.Query) != "" {
		if x := s.semanticList(); x != nil {
			page, err := x.List(r, dl, sc, res.params, res.assets)
			if err != nil {
				return ListResult{}, err
			}
			return ListResult{Page: page, StackMode: res.params.StackMode}, nil
		}
		return ListResult{Page: store.ItemsPage{Items: []store.Item{}}, StackMode: res.params.StackMode}, nil
	}
	page, err := s.cfg.Catalog.Items(r, dl, sc, res.params, res.assets)
	if err != nil {
		return ListResult{}, err
	}
	return ListResult{Page: page, StackMode: res.params.StackMode}, nil
}

// within is source narrowed by a named set: source itself (non-nil) when
// nothing was named, else the members of source that named holds, in
// source's order, non-nil.
func within(source, named []id.ID) []id.ID {
	if named == nil {
		if source == nil {
			return []id.ID{}
		}
		return source
	}
	return intersect(source, named)
}
