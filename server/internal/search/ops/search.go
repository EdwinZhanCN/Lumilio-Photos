package ops

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	browseops "lumilio.dev/server/internal/browse/ops"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/native/raw"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
	"lumilio.dev/server/internal/statefs"
)

// The enhancement modes of a search (legacy: assets/service.go:227-229).
const (
	ModeAuto = "auto"
	ModeOff  = "off"
	ModeOnly = "only"
)

// TopResultsMax is the largest top results section, and the section of a
// request that names none or a larger one (legacy: normalizeSearchAssetsParams).
const TopResultsMax = 200

// semanticUnavailable is the reason of a degraded top results section
// (legacy: assets/search_fused.go:28).
const semanticUnavailable = "semantic_unavailable"

// resultsPage is the page of the results of a fused or visual search whose
// limit is not positive (legacy: pageMediaRefsBySort, pageMediaRefs).
const resultsPage = 50

// The request's own refusals (legacy: api/assetquery/search.go:12-29,
// assetbrowse/search.go:94, :182-227).
var (
	errEnhancementMode = errors.New("invalid enhancement mode")
	errStackMode       = errors.New("stack_mode is not supported for search")
	errExclusive       = errors.New("query and similar_to_asset_id are mutually exclusive")
	errAssetNotFound   = errors.New("asset not found")
	errAggregate       = errors.New("aggregate search failed")
	// ErrInvalidImage is an uploaded query image that cannot be made a
	// thumbnail (legacy: assets.ErrInvalidImageQuery, answered 400).
	ErrInvalidImage = errors.New("invalid image query")
)

func bad(err error) error { return problem.Refuse(problem.AboutBadRequest, err) }

// ValidateEnhancementMode accepts an empty, auto, off or only mode, in any
// case (legacy: assetquery.ValidateEnhancementMode).
func ValidateEnhancementMode(mode string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", ModeAuto, ModeOff, ModeOnly:
		return nil
	}
	return errEnhancementMode
}

// NormalizeEnhancementMode is the mode a search runs in: off, only, or auto
// for anything else (legacy: normalizeSearchEnhancementMode).
func NormalizeEnhancementMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case ModeOff:
		return ModeOff
	case ModeOnly:
		return ModeOnly
	}
	return ModeAuto
}

// NormalizeTopResults is the top results section's size: 200 for none, a
// negative one or more than 200.
func NormalizeTopResults(n int) int {
	if n <= 0 || n > TopResultsMax {
		return TopResultsMax
	}
	return n
}

// Caller is who searches: signed in or not, the user, and the administrator
// role (the visibility of a query Asset).
type Caller struct {
	Signed bool
	User   owner.UserID
	Admin  bool
}

// SearchRequest is POST /api/v1/assets/search as the route read it: the scope
// of the caller (the old ScopeToOwner), the body's fields as sent, and the
// page already normalized.
type SearchRequest struct {
	Scope           owner.Scope
	Caller          Caller
	Query           string
	SimilarTo       *string
	Filter          browse.Filter
	SortBy          string
	ViewerTimezone  string
	EnhancementMode string
	StackMode       string
	TopResultsLimit int
	Limit, Offset   int
}

// ImageRequest is POST /api/v1/assets/search/by-image as the route read it.
type ImageRequest struct {
	Scope           owner.Scope
	Image           []byte
	Filename        string
	Filter          browse.Filter
	ViewerTimezone  string
	TopResultsLimit int
	Limit, Offset   int
}

// Meta is how the top results section was made (legacy:
// SearchTopResultsMeta).
type Meta struct {
	Enabled     bool
	Degraded    bool
	Reason      string
	SourceTypes []string
}

// SearchResult is a sectioned search: the top results, how they were found,
// the page of the results and their totals. Every list is non-nil.
type SearchResult struct {
	Top                           []compose.Ref
	Meta                          Meta
	Results                       []compose.Ref
	TotalVisible, TotalMediaItems int64
}

func emptyResult() SearchResult {
	return SearchResult{Top: []compose.Ref{}, Meta: Meta{SourceTypes: []string{}}, Results: []compose.Ref{}}
}

// Search is POST /api/v1/assets/search after huma's checks, in the old order
// (legacy: assetbrowse/search.go:80-121, assets/browse.go:290-381): the sort,
// the stack mode and the enhancement mode refused, the query Asset parsed and
// checked visible, the filter planned, then the search.
//
// The route's deadline is wait.SearchRequest (amendment 543): it bounds the
// inference call, and each catalog read waits within ReadSnapshot of it.
func (s *Service) Search(dl wait.Deadline, req SearchRequest) (SearchResult, error) {
	if err := browse.ValidateSortBy(req.SortBy); err != nil {
		return SearchResult{}, bad(err)
	}
	if strings.TrimSpace(req.StackMode) != "" {
		return SearchResult{}, bad(errStackMode)
	}
	if err := ValidateEnhancementMode(req.EnhancementMode); err != nil {
		return SearchResult{}, bad(err)
	}
	var similar id.ID
	if req.SimilarTo != nil {
		if v := strings.TrimSpace(*req.SimilarTo); v != "" {
			parsed, err := id.Parse(v)
			if err != nil {
				return SearchResult{}, bad(err)
			}
			similar = parsed
		}
	}
	query := strings.TrimSpace(req.Query)
	if !similar.IsZero() && query != "" {
		return SearchResult{}, bad(errExclusive)
	}
	r := s.cfg.Reader
	if !similar.IsZero() {
		if err := s.visible(r, dl, req.Caller, similar); err != nil {
			return SearchResult{}, err
		}
	}
	f, err := s.resolve(r, dl, req.Scope, browse.Request{
		Query: query, SearchType: browse.SearchFilename, Filter: req.Filter, SortBy: req.SortBy,
		ViewerTimezone: req.ViewerTimezone, Limit: req.Limit, Offset: req.Offset,
	})
	if err != nil {
		return SearchResult{}, err
	}
	top := NormalizeTopResults(req.TopResultsLimit)
	if !similar.IsZero() {
		return s.visual(r, dl, compose.VisualQuery{Filter: f, Similar: similar, TopK: top})
	}
	return s.text(r, dl, f, query, NormalizeEnhancementMode(req.EnhancementMode), top)
}

// visible checks the caller may search by the Asset: one without an owner, or
// one the caller owns or administers; any other is as missing as an unknown
// one (legacy: visibleQueryAsset, assetbrowse/search.go:226-243).
func (s *Service) visible(r *catalog.Reader, dl wait.Deadline, who Caller, a id.ID) error {
	ownerID, err := s.cfg.Catalog.QueryAsset(r, dl, a)
	if err != nil {
		if errors.Is(err, assetstore.ErrNotFound) {
			return problem.Refuse(problem.AboutNotFound, err)
		}
		return err
	}
	if ownerID == 0 {
		return nil
	}
	if who.Signed && (who.Admin || who.User == ownerID) {
		return nil
	}
	return problem.Refuse(problem.AboutNotFound, errAssetNotFound)
}

// resolve plans the filter and resolves its scopes as the gallery's list does
// (browse/ops resolve; legacy: applyEventScope, applyPlaceScope,
// validateBrowseFilter): the Event's Assets in the scope that names its owner,
// the place's, the region's, intersected, the contradiction re-checked, the Repository
// parsed. A set the request names stays a set when it is empty (non-nil), as
// the old Source did (assets/service.go:1173-1186, place_scope.go:79-99): the
// aggregate channels then match nothing. Search results are flat by media item.
func (s *Service) resolve(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request) (compose.Filter, error) {
	p, err := browse.Plan(req)
	if err != nil {
		return compose.Filter{}, refuse(err)
	}
	var assets []id.ID
	es := effectiveScope(sc, p)
	if p.Event != nil && strings.TrimSpace(*p.Event) != "" {
		if es.IsEveryone() {
			return compose.Filter{}, problem.Refuse(problem.BrowseEventFilterNoOwner, browse.ErrEventNoOwner)
		}
		if assets, err = s.cfg.Catalog.EventAssets(r, dl, es, *p.Event); err != nil {
			return compose.Filter{}, fmt.Errorf("resolve event scope: %w", err)
		}
		if assets == nil {
			assets = []id.ID{}
		}
	}
	if p.PlaceKey != nil && strings.TrimSpace(*p.PlaceKey) != "" {
		repository, err := browseops.Repository(deref(p.Repository))
		if err != nil {
			return compose.Filter{}, problem.Refuse(problem.SearchRepositoryIDInvalid, err)
		}
		key, err := place.DecodeKey(*p.PlaceKey)
		if err != nil {
			return compose.Filter{}, err
		}
		placed, err := s.cfg.Catalog.PlaceAssets(r, dl, es, repository, key)
		if err != nil {
			return compose.Filter{}, fmt.Errorf("resolve place scope: %w", err)
		}
		if assets == nil {
			assets = append([]id.ID{}, placed...)
		} else {
			assets = intersect(assets, placed)
		}
	}
	if p.Region != nil && strings.TrimSpace(*p.Region) != "" {
		of, err := s.cfg.Catalog.RegionAssets(r, dl, es, *p.Region)
		if err != nil {
			return compose.Filter{}, fmt.Errorf("resolve region scope: %w", err)
		}
		if assets == nil {
			assets = append([]id.ID{}, of...)
		} else {
			assets = intersect(assets, of)
		}
	}
	p.StackMode = browse.StackExpanded
	if err := p.CheckCombination(); err != nil {
		return compose.Filter{}, refuse(err)
	}
	repository, err := browseops.Repository(deref(p.Repository))
	if err != nil {
		return compose.Filter{}, problem.Refuse(problem.SearchRepositoryIDInvalid, err)
	}
	p.Repository = repository
	return compose.Filter{Scope: sc, Params: p, Assets: assets}, nil
}

func refuse(err error) error {
	if errors.Is(err, browse.ErrInvalid) {
		return bad(err)
	}
	return err
}

// effectiveScope is the scope a query that names an owner reads its Event in
// (browse/ops effectiveScope; legacy: assetquery.ScopeToOwner).
func effectiveScope(sc owner.Scope, p browse.Params) owner.Scope {
	if _, one := sc.User(); one || p.Owner == nil || !sc.IsEveryone() {
		return sc
	}
	return owner.Of(owner.UserID(*p.Owner))
}

func intersect(a, b []id.ID) []id.ID {
	in := make(map[id.ID]struct{}, len(b))
	for _, v := range b {
		in[v] = struct{}{}
	}
	out := make([]id.ID, 0, len(a))
	for _, v := range a {
		if _, ok := in[v]; ok {
			out = append(out, v)
		}
	}
	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// text is a text search (legacy: SearchBrowseItems after the visual branch):
// with a query and the enhancement on, the fused set, its best matches when it
// fills the section, and, unless the mode is only, its members under the
// presentation sort; when no channel ran, only is an error and the others
// fall back to the filename list with a degraded section.
func (s *Service) text(r *catalog.Reader, dl wait.Deadline, f compose.Filter, query, mode string, top int) (SearchResult, error) {
	out := emptyResult()
	enhanced := query != "" && mode != ModeOff
	if enhanced {
		tq := compose.TextQuery{Filter: f, Query: query, Semantic: s.embedText(r, dl, query)}
		tq.OCR, tq.OCRRan = s.ocrMatches(r, dl, f, query, compose.FusedSetCap)
		fused, err := s.cfg.Catalog.Text(r, dl, tq)
		if err != nil {
			return SearchResult{}, err
		}
		for _, e := range fused.Failed {
			s.log.Warn("search channel left out", "error", e)
		}
		if fused.OK {
			out.Meta = Meta{Enabled: true, SourceTypes: nonNil(fused.Sources)}
			if fused.Degraded {
				out.Meta.Degraded, out.Meta.Reason = true, semanticUnavailable
			}
			// The top results are the best matches, at most the section. They
			// exist only when the set fills the section and the meaning of the
			// query was searched by: words alone mark no cut.
			if len(fused.Refs) >= top && !fused.Degraded {
				out.Top = append([]compose.Ref{}, fused.Best[:min(top, len(fused.Best))]...)
			}
			if mode != ModeOnly {
				out.Results = PageBySort(fused.Refs, f.Params.SortBy, f.Params.Limit, f.Params.Offset)
				out.TotalVisible, out.TotalMediaItems = int64(len(fused.Refs)), int64(len(fused.Refs))
			}
			return out, nil
		}
		if mode == ModeOnly {
			return SearchResult{}, errAggregate
		}
		out.Meta = Meta{Enabled: true, Degraded: true, Reason: semanticUnavailable, SourceTypes: []string{}}
	}
	if mode != ModeOnly {
		p := f.Params
		p.Query, p.SearchType, p.StackMode = query, browse.SearchFilename, browse.StackExpanded
		page, err := s.cfg.Catalog.Items(r, dl, f.Scope, p, f.Assets)
		if err != nil {
			return SearchResult{}, err
		}
		out.Results = refsOfItems(page.Items)
		out.TotalVisible, out.TotalMediaItems = page.TotalVisible, page.TotalMediaItems
	}
	if !enhanced {
		switch {
		case mode == ModeOff:
			out.Meta = Meta{Reason: "disabled", SourceTypes: []string{}}
		case query == "":
			out.Meta = Meta{Reason: "empty_query", SourceTypes: []string{}}
		}
	}
	return out, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// refsOfItems is the media items of a flat gallery page.
func refsOfItems(items []browsestore.Item) []compose.Ref {
	out := make([]compose.Ref, 0, len(items))
	for _, it := range items {
		if it.Media != nil {
			out = append(out, compose.Ref{Item: *it.Media})
		}
	}
	return out
}

// PageBySort orders a result set newest first by the presentation sort (the
// upload time for recently_added, else the capture time or the upload time),
// the larger primary Asset id first on a tie, and returns the page; a limit
// that is not positive is 50 (legacy: pageMediaRefsBySort over
// RankAssetIDsByTime and RankAssetIDsByUploadTime, reversed).
func PageBySort(refs []compose.Ref, sortBy string, limit, offset int) []compose.Ref {
	if limit <= 0 {
		limit = resultsPage
	}
	if offset < 0 || offset >= len(refs) {
		return []compose.Ref{}
	}
	ordered := slices.Clone(refs)
	recent := sortBy == browse.SortRecentlyAdded
	key := func(r compose.Ref) int64 {
		if !recent && r.Item.Primary.TakenTime != nil {
			return r.Item.Primary.TakenTime.UnixNano()
		}
		return r.Item.Primary.UploadTime.UnixNano()
	}
	slices.SortStableFunc(ordered, func(a, b compose.Ref) int {
		ka, kb := key(a), key(b)
		switch {
		case ka > kb:
			return -1
		case ka < kb:
			return 1
		}
		return strings.Compare(b.Item.Primary.ID.String(), a.Item.Primary.ID.String())
	})
	return search.Page(ordered, limit, offset)
}

// pageRefs is the page of a relevance-ordered set; a limit that is not
// positive is 50 (legacy: pageMediaRefs).
func pageRefs(refs []compose.Ref, limit, offset int) []compose.Ref {
	if limit <= 0 {
		limit = resultsPage
	}
	return search.Page(refs, limit, offset)
}

// visual is a search by visual similarity (legacy:
// searchVisualSimilarBrowseItems): the nearest media items, paged in
// relevance order, with no top results.
func (s *Service) visual(r *catalog.Reader, dl wait.Deadline, q compose.VisualQuery) (SearchResult, error) {
	refs, err := s.cfg.Catalog.Visual(r, dl, q)
	if err != nil {
		return SearchResult{}, err
	}
	out := emptyResult()
	out.Meta = Meta{Enabled: true, SourceTypes: []string{search.SourceEmbedding}}
	out.Results = pageRefs(refs, q.Params.Limit, q.Params.Offset)
	out.TotalVisible, out.TotalMediaItems = int64(len(refs)), int64(len(refs))
	return out, nil
}

// SearchByImage is POST /api/v1/assets/search/by-image after the route read
// the form (legacy: assetbrowse/search.go:150-207, search_visual.go:176-208):
// the filter planned, then the image reduced to a medium thumbnail and
// embedded in the default space's model, and the visual search. An inference
// node that does not offer the image embedding, or fails, is
// search.ErrSemanticUnavailable; an image that cannot be reduced is
// ErrInvalidImage.
func (s *Service) SearchByImage(dl wait.Deadline, req ImageRequest) (SearchResult, error) {
	r := s.cfg.Reader
	f, err := s.resolve(r, dl, req.Scope, browse.Request{
		SearchType: browse.SearchFilename, Filter: req.Filter, ViewerTimezone: req.ViewerTimezone,
		Limit: req.Limit, Offset: req.Offset,
	})
	if err != nil {
		return SearchResult{}, err
	}
	if !s.cfg.Lumen.Available(lumen.TaskSemanticImageEmbed) {
		return SearchResult{}, search.ErrSemanticUnavailable
	}
	thumb, err := s.thumbnail(req.Image, req.Filename)
	if err != nil {
		return SearchResult{}, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	img, err := lumen.NewEncodedImage(thumb, "image/webp")
	if err != nil {
		return SearchResult{}, fmt.Errorf("%w: %w", ErrInvalidImage, err)
	}
	space, err := s.cfg.Catalog.DefaultSpace(r, dl)
	if err != nil {
		return SearchResult{}, fmt.Errorf("read the semantic search space: %w", err)
	}
	emb, err := s.cfg.Lumen.EmbedImage(dl, img, spaceModel(space))
	if err != nil {
		return SearchResult{}, fmt.Errorf("%w: %w", search.ErrSemanticUnavailable, err)
	}
	if len(emb.Vector) == 0 {
		return SearchResult{}, fmt.Errorf("%w: semantic_image_embed returned empty embedding", search.ErrSemanticUnavailable)
	}
	v := &compose.Vector{Model: emb.Space, Values: search.CanonicalizeSemantic(emb.Vector)}
	return s.visual(r, dl, compose.VisualQuery{Filter: f, Vector: v, TopK: NormalizeTopResults(req.TopResultsLimit)})
}

func spaceModel(sp *search.Space) string {
	if sp == nil {
		return ""
	}
	return sp.Model
}

// thumbnail is the medium thumbnail of a query image; a RAW file's is made
// from its preview, as ingest's is (legacy: PrepareSemanticThumbnailBytes,
// which staged a RAW in a temporary file for LibRaw).
func (s *Service) thumbnail(image []byte, filename string) ([]byte, error) {
	if len(image) == 0 {
		return nil, errors.New("query image is empty")
	}
	if !raw.IsRAW(filename) {
		return vips.Medium(image)
	}
	ext := strings.ToLower(filepath.Ext(filename))
	var jpeg []byte
	err := hostfs.Scratch{}.With(scratchExt(ext), func(f hostfs.File) error {
		if err := statefs.WriteFileAtomic(f.Path(), image); err != nil {
			return fmt.Errorf("stage RAW query image: %w", err)
		}
		p, err := raw.MakePreview(raw.Libraw{}, f.Path(), filename, raw.DefaultOptions())
		if err != nil {
			return fmt.Errorf("process RAW: %w", err)
		}
		jpeg = p.JPEG
		return nil
	})
	if err != nil {
		return nil, err
	}
	return vips.Medium(jpeg)
}

// scratchExt is the extension the staged RAW file keeps: its own when the
// scratch directory takes it, else .raw (legacy: imagesource.go:115-118).
func scratchExt(ext string) string {
	if len(ext) < 2 || len(ext) > 9 {
		return ".raw"
	}
	for _, c := range ext[1:] {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return ".raw"
		}
	}
	return ext
}

// embedText embeds a text query in the default semantic space's model, nil
// when it cannot be (no inference node, a failed call, an empty answer): the
// semantic channel is then degraded (legacy: resolveSemanticQueryEmbedding,
// whose error the channels report as degraded).
func (s *Service) embedText(r *catalog.Reader, dl wait.Deadline, query string) *compose.Vector {
	space, err := s.cfg.Catalog.DefaultSpace(r, dl)
	if err != nil {
		s.log.Warn("read the semantic search space", "error", err)
		return nil
	}
	emb, err := s.cfg.Lumen.EmbedText(dl, query, spaceModel(space))
	if err != nil || len(emb.Vector) == 0 {
		return nil
	}
	return &compose.Vector{Model: emb.Space, Values: search.CanonicalizeSemantic(emb.Vector)}
}

// ocrMatches is the OCR channel: the index's matches of the query under the
// filter's own fields, each page of them post-filtered by the aggregate filter
// in a snapshot of its own, until limit of them pass, and whether the channel
// answered (legacy: BleveOCRRetriever.Retrieve, search/retrievers.go:281-341;
// an error leaves the channel out). The index is read outside any
// transaction; the fused read filters the kept matches again in its snapshot.
func (s *Service) ocrMatches(r *catalog.Reader, dl wait.Deadline, f compose.Filter, query string, limit int) ([]search.Candidate, bool) {
	admit := func(hits []id.ID) (map[id.ID]bool, error) {
		return s.cfg.Catalog.Admitted(r, dl, f, hits)
	}
	got, err := s.cfg.Index.Matches(query, indexFilters(f), limit, admit)
	if err != nil {
		s.log.Warn("OCR retrieval failed", "error", err)
		return nil, false
	}
	return got, true
}

// indexFilters are the index's filters of a request (legacy:
// buildAggregateSearchFilter, bleveocr BasicFilters): the owner the scope or
// the request names, the type or types, the lifecycle state. The Repository is
// not one: an index document holds one representative Repository of an Asset
// that may be in several, so the post-filter checks it (legacy:
// search/retrievers.go:281-289).
func indexFilters(f compose.Filter) Filters {
	var out Filters
	p := f.Params
	if u, one := f.Scope.User(); one {
		v := int32(u)
		out.Owner = &v
	} else if p.Owner != nil {
		v := int32(*p.Owner)
		out.Owner = &v
	}
	out.AssetType = p.AssetType
	out.AssetTypes = p.AssetTypes
	if p.Lifecycle != nil {
		out.Lifecycle = *p.Lifecycle
	}
	return out
}

// ---------------------------------------------------------------------------
// The gallery's semantic list

// List is the gallery's semantic list (browse/ops Semantic, amendment 465;
// legacy: queryAggregateBrowseItems, assets/browse.go:390-448): the aggregate
// search over the semantic, OCR and place channels for a pool of four times
// the Assets the page reaches (50 to 1000), its members as media items, flat
// or collapsed, paged in rank order. The request's scopes are resolved
// already: assets is nil for none, and a non-nil empty set matches nothing.
func (s *Service) List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, p browse.Params, assets []id.ID) (browsestore.ItemsPage, error) {
	query := strings.TrimSpace(p.Query)
	if query == "" {
		return browsestore.ItemsPage{}, search.ErrEmptyQuery
	}
	pool := search.NormalizeSearchLimit(search.NormalizeTopK(0, p.Limit, p.Offset))
	topK := search.NormalizeTopK(0, pool, 0)
	f := compose.Filter{Scope: sc, Params: p, Assets: assets}
	lq := compose.ListQuery{Filter: f, Query: query, Semantic: s.embedText(r, dl, query), TopK: topK, Pool: pool}
	lq.OCR, lq.OCRRan = s.ocrMatches(r, dl, f, query, topK)
	page, err := s.cfg.Catalog.List(r, dl, lq)
	if err != nil {
		return browsestore.ItemsPage{}, err
	}
	if page.Items == nil {
		page.Items = []browsestore.Item{}
	}
	return page, nil
}
