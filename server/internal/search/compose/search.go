package compose

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

// Search is the reads of the search routes and of the gallery's semantic
// list. Each is one snapshot over the asset, browse, place and search tables
// (amendment 542), as the old reader's statements were one reader's.
type Search struct{}

var (
	browseRows = browsestore.Browse{}
	assetRows  = assetstore.Assets{}
)

// SourceFilename is the filename channel of the fused search set (legacy:
// assets/search_fused.go:19).
const SourceFilename = "filename"

// FusedSetCap bounds each channel's contribution to the fused set (legacy:
// assets/search_fused.go:24).
const FusedSetCap = 10000

// fusedWeights are the channels' weights in the fused set (legacy:
// assets/search_fused.go:32-37).
var fusedWeights = map[string]float64{
	search.SourceEmbedding: 1.0,
	search.SourcePlace:     0.8,
	search.SourceOCR:       0.7,
	SourceFilename:         0.6,
}

// listWeights are the aggregate retrievers' weights of the semantic list
// (legacy: assets/service.go:348-372).
var listWeights = map[string]float64{
	search.SourceEmbedding: 1.0,
	search.SourcePlace:     0.8,
	search.SourceOCR:       0.7,
}

// Filter is what a read filters by: the scope of the caller, the planned and
// resolved browse parameters, and the Assets of the Event, the place or the
// region the request names (legacy: QueryAssetsParams.Source). Assets is nil
// when the request names none; a non-nil empty set holds nothing and lets
// nothing through (legacy: filter_sql.go:30-36 tests AssetIDs != nil).
type Filter struct {
	Scope  owner.Scope
	Params browse.Params
	Assets []id.ID
}

// Vector is an embedded query: the model that embedded it and its canonical
// vector.
type Vector struct {
	Model  string
	Values []float32
}

// Ref is a media item of a result with the frame time of its best video
// match, if any (legacy: mediaRef and bestTsByItem).
type Ref struct {
	Item   browsestore.MediaItem
	BestTs *int32
}

// ---------------------------------------------------------------------------
// The visibility of a query Asset

// QueryAsset is the owner of an Asset in any lifecycle state, 0 for none, or
// assetstore.ErrNotFound (legacy: GetAssetAny in visibleQueryAsset,
// assetbrowse/search.go:226-243).
func (Search) QueryAsset(a id.ID) db.Read[owner.UserID] {
	return func(q db.Query) (owner.UserID, error) {
		row, err := assetRows.ByID(q, a)
		if err != nil {
			return 0, err
		}
		return row.Owner, nil
	}
}

// ---------------------------------------------------------------------------
// Eligibility: the browse filters' verdict on candidate Assets

// eligibility says which candidate Assets the request's filters let through,
// and the media item each stands for. A channel's candidate is eligible when
// the Asset itself passes the old aggregate filter (assetFilter: the Asset's
// own columns, the named set, the owner); the media item of an
// eligible Asset is shown when its primary Asset is in the lifecycle state
// asked for (legacy: buildAggregateSearchFilter, search/filter_sql.go; then
// resolveMediaRefsInOrder and browseItemsForMediaRefs, which hydrated the
// primary in the lifecycle state only). The media-item filters (composition,
// stack, folder) are not the aggregate filter's: only the filename channel,
// a gallery read, applies them.
type eligibility struct {
	matched map[id.ID]bool
	itemOf  map[id.ID]id.ID
	items   map[id.ID]browsestore.MediaItem
}

func (e eligibility) asset(a id.ID) bool { return e.matched[a] && e.member(a) }

// member says the Asset's media item is shown, whatever the filter says of
// the Asset.
func (e eligibility) member(a id.ID) bool {
	it, ok := e.itemOf[a]
	if !ok {
		return false
	}
	_, ok = e.items[it]
	return ok
}

// eligible judges candidates; listed are Assets already filtered by the
// gallery's own read (the filename channel's primaries), shown without the
// Asset filter.
func eligible(q db.Query, f Filter, candidates, listed []id.ID) (eligibility, error) {
	e := eligibility{matched: map[id.ID]bool{}, itemOf: map[id.ID]id.ID{}, items: map[id.ID]browsestore.MediaItem{}}
	cands := dedupe(candidates)
	matched, err := assetFilter(q, f, cands)
	if err != nil {
		return eligibility{}, err
	}
	e.matched = matched
	list := make([]id.ID, 0, len(matched)+len(listed))
	for _, a := range cands {
		if matched[a] {
			list = append(list, a)
		}
	}
	list = dedupe(append(list, listed...))
	if len(list) == 0 {
		return e, nil
	}
	refs, err := mediaOf(q, list)
	if err != nil {
		return eligibility{}, err
	}
	primaries := make([]id.ID, 0, len(refs))
	seen := map[id.ID]bool{}
	for a, r := range refs {
		e.itemOf[a] = r.item
		if !seen[r.item] {
			seen[r.item] = true
			primaries = append(primaries, r.primary)
		}
	}
	if len(primaries) == 0 {
		return e, nil
	}
	slices.SortFunc(primaries, func(a, b id.ID) int { return strings.Compare(a.String(), b.String()) })
	p := browse.Params{
		SearchType: browse.SearchFilename, SortBy: browse.SortDateCaptured, StackMode: browse.StackExpanded,
		Lifecycle: f.Params.Lifecycle, Limit: len(primaries),
	}
	page, err := browseRows.Items(owner.Everyone(), p, primaries)(q)
	if err != nil {
		return eligibility{}, fmt.Errorf("hydrate search media items: %w", err)
	}
	for _, it := range page.Items {
		if it.Media != nil && seen[it.Media.ID] {
			e.items[it.Media.ID] = *it.Media
		}
	}
	return e, nil
}

func dedupe(in []id.ID) []id.ID {
	seen := make(map[id.ID]bool, len(in))
	out := make([]id.ID, 0, len(in))
	for _, a := range in {
		if a.IsZero() || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}

// assetConds is the old aggregate filter's conditions on the Asset a, each
// argument numbered by arg (legacy: buildAssetFilterConditions,
// search/filter_sql.go:24-181).
func assetConds(f Filter, arg func(any) string) []string {
	p := f.Params
	life := lifecycleOf(p)
	var conds []string
	conds = append(conds, "a.lifecycle_state = "+arg(life))
	if f.Assets != nil {
		set := "[]"
		if ids := db.IDsParam(f.Assets); ids != nil {
			set = *ids
		}
		conds = append(conds, "a.asset_id IN (SELECT value FROM json_each("+arg(set)+"))")
	}
	if p.AssetType != nil {
		conds = append(conds, "a.type = "+arg(*p.AssetType))
	}
	if ts := db.StringsParam(p.AssetTypes); ts != nil {
		conds = append(conds, "a.type IN (SELECT value FROM json_each("+arg(*ts)+"))")
	}
	if u, one := f.Scope.User(); one {
		conds = append(conds, "a.owner_id = "+arg(int64(u)))
	} else if p.Owner != nil {
		conds = append(conds, "a.owner_id = "+arg(*p.Owner))
	}
	if p.Repository != nil {
		occurrences := "active_asset_occurrences"
		if life != search.LifecycleActive {
			occurrences = "repository_entries"
		}
		conds = append(conds, "EXISTS (SELECT 1 FROM "+occurrences+" ro WHERE ro.asset_id = a.asset_id AND ro.repository_id = "+arg(*p.Repository)+")")
	}
	if p.Person != nil {
		conds = append(conds, "EXISTS (SELECT 1 FROM face_cluster_members fcm JOIN face_items fi ON fi.id = fcm.face_id WHERE fcm.cluster_id = "+arg(*p.Person)+" AND fi.asset_id = a.asset_id)")
	}
	if p.Album != nil {
		conds = append(conds, "EXISTS (SELECT 1 FROM album_assets aa WHERE aa.asset_id = a.asset_id AND aa.album_id = "+arg(*p.Album)+")")
	}
	if p.TagName != nil {
		c := "EXISTS (SELECT 1 FROM asset_tags at JOIN tags t ON t.tag_id = at.tag_id WHERE at.asset_id = a.asset_id AND t.tag_name = " + arg(*p.TagName)
		if p.TagSource != nil {
			c += " AND at.source = " + arg(*p.TagSource)
		}
		conds = append(conds, c+")")
	}
	if names := db.StringsParam(p.TagNames); names != nil {
		n := arg(*names)
		conds = append(conds, "(SELECT COUNT(DISTINCT t.tag_name) FROM asset_tags at JOIN tags t ON t.tag_id = at.tag_id WHERE at.asset_id = a.asset_id AND t.tag_name IN (SELECT value FROM json_each("+n+"))) = json_array_length("+n+")")
	}
	if p.FilenameValue != nil {
		v := arg(*p.FilenameValue)
		op := ""
		if p.FilenameOperator != nil {
			op = *p.FilenameOperator
		}
		switch op {
		case "matches":
			conds = append(conds, "a.original_filename LIKE "+v)
		case "starts_with":
			conds = append(conds, "a.original_filename LIKE "+v+" || '%'")
		case "ends_with":
			conds = append(conds, "a.original_filename LIKE '%' || "+v)
		default:
			conds = append(conds, "a.original_filename LIKE '%' || "+v+" || '%'")
		}
	}
	if p.DateFrom != nil {
		conds = append(conds, "COALESCE(a.taken_time, a.upload_time) >= "+arg(p.DateFrom.UTC().UnixMicro()))
	}
	if p.DateTo != nil {
		conds = append(conds, "COALESCE(a.taken_time, a.upload_time) <= "+arg(p.DateTo.UTC().UnixMicro()))
	}
	if p.Rating != nil {
		if *p.Rating == 0 {
			conds = append(conds, "(a.rating IS NULL OR a.rating = 0)")
		} else {
			conds = append(conds, "a.rating = "+arg(*p.Rating))
		}
	}
	if p.Liked != nil {
		if *p.Liked {
			conds = append(conds, "a.liked = true")
		} else {
			conds = append(conds, "(a.liked IS NULL OR a.liked = false)")
		}
	}
	if p.CameraModel != nil {
		conds = append(conds, "json_extract(a.specific_metadata, char(36) || '.camera_model') = "+arg(*p.CameraModel))
	}
	if p.LensModel != nil {
		conds = append(conds, "json_extract(a.specific_metadata, char(36) || '.lens_model') = "+arg(*p.LensModel))
	}
	if p.North != nil && p.South != nil && p.East != nil && p.West != nil {
		n, so, e, w := arg(*p.North), arg(*p.South), arg(*p.East), arg(*p.West)
		conds = append(conds, "a.gps_latitude IS NOT NULL AND a.gps_longitude IS NOT NULL"+
			" AND a.gps_latitude BETWEEN min("+so+", "+n+") AND max("+so+", "+n+")"+
			" AND (CASE WHEN "+w+" <= "+e+" THEN a.gps_longitude BETWEEN "+w+" AND "+e+
			" ELSE a.gps_longitude >= "+w+" OR a.gps_longitude <= "+e+" END)")
	}
	return conds
}

// assetFilter is the candidates the old aggregate filter lets through (legacy:
// buildAggregateSearchFilter, buildAssetFilterConditions,
// search/filter_sql.go:24-181): the lifecycle state, the set of the Event, place or region,
// the type or types, the owner (the scope's user, else the one the request
// names), the Repository, the person, the album, the tag or tags, the
// filename, the dates, the rating, the like, the camera and lens, the box.
// The statement is built from the request, as the old conditions were
// appended.
func assetFilter(q db.Query, f Filter, candidates []id.ID) (map[id.ID]bool, error) {
	out := make(map[id.ID]bool, len(candidates))
	if len(candidates) == 0 || !f.Scope.Valid() {
		return out, nil
	}
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("?%d", len(args))
	}
	conds := []string{"a.asset_id IN (SELECT value FROM json_each(" + arg(*db.IDsParam(candidates)) + "))"}
	conds = append(conds, assetConds(f, arg)...)
	rows := q.Rows("SELECT a.asset_id FROM assets a WHERE "+strings.Join(conds, " AND "), args...)
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, fmt.Errorf("filter search candidates: %w", err)
		}
		v, err := id.Parse(raw)
		if err != nil {
			return nil, fmt.Errorf("filter search candidates: asset %q: %w", raw, err)
		}
		out[v] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("filter search candidates: %w", err)
	}
	return out, nil
}

// Admitted is the candidates the old aggregate filter lets through, in one
// snapshot: the OCR channel's post-filter of one page of index hits (legacy:
// BleveOCRRetriever.filterCandidates, search/retrievers.go:343-385).
func (Search) Admitted(f Filter, candidates []id.ID) db.Read[map[id.ID]bool] {
	return func(q db.Query) (map[id.ID]bool, error) {
		return assetFilter(q, f, dedupe(candidates))
	}
}

// knnFilter is the KNN read's own pre-filter, derived as assetConds derives
// the owner and the type: the scope's user, else the owner the request names;
// the type and the types, intersected. none is true when the type is not one
// of the types: no vector can pass (legacy: buildVec1FilterConditions,
// search/retrievers.go:139-158).
func knnFilter(f Filter) (who owner.UserID, types []string, none bool) {
	p := f.Params
	if u, one := f.Scope.User(); one {
		who = u
	} else if p.Owner != nil {
		who = owner.UserID(*p.Owner)
	}
	switch {
	case p.AssetType != nil && len(p.AssetTypes) > 0:
		if !slices.Contains(p.AssetTypes, *p.AssetType) {
			return who, nil, true
		}
		types = []string{*p.AssetType}
	case p.AssetType != nil:
		types = []string{*p.AssetType}
	case len(p.AssetTypes) > 0:
		types = slices.Clone(p.AssetTypes)
	}
	return who, types, false
}

type mediaRef struct{ item, primary id.ID }

// mediaOf is the media item and its primary Asset of each Asset that has one
// with a primary (legacy: GetMediaItemsByAssetIDs).
func mediaOf(q db.Query, assets []id.ID) (map[id.ID]mediaRef, error) {
	out := make(map[id.ID]mediaRef, len(assets))
	if len(assets) == 0 {
		return out, nil
	}
	// sqlc:unsupported json_each the Asset list is a json_each table
	rows := q.Rows(`SELECT mia.asset_id, mia.media_item_id, mi.primary_asset_id FROM media_item_assets mia
		JOIN media_items mi ON mi.media_item_id = mia.media_item_id
		WHERE mi.primary_asset_id IS NOT NULL AND mia.asset_id IN (SELECT value FROM json_each(?1))`, db.IDsParam(assets))
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var a, m, pr string
		if err := rows.Scan(&a, &m, &pr); err != nil {
			return nil, fmt.Errorf("resolve media items: %w", err)
		}
		av, err := id.Parse(a)
		if err != nil {
			return nil, fmt.Errorf("resolve media items: asset %q: %w", a, err)
		}
		mv, err := id.Parse(m)
		if err != nil {
			return nil, fmt.Errorf("resolve media items: media item %q: %w", m, err)
		}
		pv, err := id.Parse(pr)
		if err != nil {
			return nil, fmt.Errorf("resolve media items: primary %q: %w", pr, err)
		}
		out[av] = mediaRef{item: mv, primary: pv}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("resolve media items: %w", err)
	}
	return out, nil
}

// refsOf is the media items of ranked Assets in rank order (the channels
// have filtered them), each at its first
// contribution, with the first frame time an Asset of it carries (legacy:
// resolveMediaRefsInOrder, resolveSearchMediaRefs). The media item exclude, if
// not zero, is left out.
func refsOf(order []id.ID, best map[id.ID]*int32, e eligibility, exclude id.ID) []Ref {
	refs := make([]Ref, 0, len(order))
	at := map[id.ID]int{}
	for _, a := range order {
		if !e.member(a) {
			continue
		}
		it := e.itemOf[a]
		if it == exclude && !exclude.IsZero() {
			continue
		}
		if i, ok := at[it]; ok {
			if refs[i].BestTs == nil && best[a] != nil {
				refs[i].BestTs = best[a]
			}
			continue
		}
		at[it] = len(refs)
		refs = append(refs, Ref{Item: e.items[it], BestTs: best[a]})
	}
	return refs
}

func lifecycleOf(p browse.Params) string {
	if p.Lifecycle != nil && *p.Lifecycle != "" {
		return *p.Lifecycle
	}
	return search.LifecycleActive
}

// ---------------------------------------------------------------------------
// The channels

// spaceFor is the default semantic space a query vector is compared in. None
// is nil: nothing was indexed. TODO(port): the old reader resolved the space
// through a write that created and promoted one for the query's model
// (ResolveDefaultSearchSpace); a read creates nothing, and with no default space
// there is nothing to compare with. A default space of the query's dimensions
// is used whatever its model.
func spaceFor(q db.Query, v Vector) (*search.Space, error) {
	sp, err := embeddings.Default(search.EmbeddingSemantic)(q)
	if err != nil || sp == nil {
		return nil, err
	}
	if sp.ID <= 0 || sp.Dimensions != int64(len(v.Values)) {
		return nil, fmt.Errorf("%w: query vector dimension mismatch", search.ErrSemanticUnavailable)
	}
	return sp, nil
}

type placeHit struct {
	asset id.ID
	score float64
}

// placeMatches is the place channel unbounded: the Assets the aggregate filter
// lets through of the location clusters the query matches, best bm25 first,
// then the larger id (legacy: retrievePlace, search/retrievers.go:216-256, with
// the filter's conditions appended). The matched clusters are a MATERIALIZED
// CTE: SQLite would otherwise flatten it into the grouped outer query, where
// bm25 is refused ("unable to use function bm25 in the requested context").
func placeMatches(q db.Query, f Filter, query string) ([]placeHit, error) {
	match := search.FTSMatchQuery(query)
	if match == "" || !f.Scope.Valid() {
		return nil, nil
	}
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("?%d", len(args))
	}
	matchArg := arg(match)
	conds := assetConds(f, arg)
	text := `WITH matched AS MATERIALIZED (
		SELECT lc.cluster_id, -bm25(location_search_fts) AS score
		FROM location_search_fts JOIN location_clusters lc ON lc.rowid = location_search_fts.rowid
		WHERE location_search_fts MATCH ` + matchArg + `
	)
	SELECT a.asset_id, MAX(ml.score) AS raw_score
	FROM matched ml
	JOIN location_cluster_assets lca ON lca.cluster_id = ml.cluster_id
	JOIN assets a ON a.asset_id = lca.asset_id
	WHERE ` + strings.Join(conds, " AND ") + `
	GROUP BY a.asset_id
	ORDER BY raw_score DESC, a.asset_id DESC`
	rows := q.Rows(text, args...)
	defer func() { _ = rows.Close() }()
	var out []placeHit
	for rows.Next() {
		var s string
		var h placeHit
		if err := rows.Scan(&s, &h.score); err != nil {
			return nil, fmt.Errorf("place retrieve: %w", err)
		}
		v, err := id.Parse(s)
		if err != nil {
			return nil, fmt.Errorf("place retrieve: asset %q: %w", s, err)
		}
		h.asset = v
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("place retrieve: %w", err)
	}
	return out, nil
}

// ranked keeps the eligible candidates in order, at most limit of them,
// ranked again from 1, as the old post-filtered channels ranked them.
func ranked(in []search.Candidate, source string, allow func(id.ID) bool, limit int) []search.Candidate {
	out := make([]search.Candidate, 0, min(len(in), limit))
	for _, c := range in {
		if len(out) >= limit {
			break
		}
		if !allow(c.Asset) {
			continue
		}
		c.Source, c.Rank = source, len(out)+1
		out = append(out, c)
	}
	return out
}

func placeCandidates(hits []placeHit) []search.Candidate {
	out := make([]search.Candidate, len(hits))
	for i, h := range hits {
		out[i] = search.Candidate{Asset: h.asset, Source: search.SourcePlace, Rank: i + 1, RawScore: h.score}
	}
	return out
}

func hitAssets(hits []search.Hit) []id.ID {
	out := make([]id.ID, len(hits))
	for i, h := range hits {
		out[i] = h.Asset
	}
	return out
}

func candidateAssets(cs []search.Candidate) []id.ID {
	out := make([]id.ID, len(cs))
	for i, c := range cs {
		out[i] = c.Asset
	}
	return out
}

// ---------------------------------------------------------------------------
// The text search: the fused set

// TextQuery is a text search with top results enhancement (legacy:
// searchAssetsFusedSet, assets/search_fused.go:89-157). Semantic is the query
// embedded, nil when it could not be (the channel is degraded); OCR is the OCR
// index's matches in its order, and OCRRan says the index answered.
type TextQuery struct {
	Filter
	Query    string
	Semantic *Vector
	OCR      []search.Candidate
	OCRRan   bool
}

// Fused is the fused set as media items in confidence order, the channels that
// ran in their order, whether the semantic channel could not run, and OK false
// when no channel ran.
type Fused struct {
	Refs []Ref
	// Best is the cut between the best matches and the rest, best first: the
	// items with a member that a channel matched by words (a file name, text in
	// the picture, a place) or that reaches the semantic channel's strict bar.
	Best     []Ref
	Sources  []string
	Degraded bool
	OK       bool
	// Failed is the errors of the channels left out of the set, for the log:
	// the old pipeline answered without a failing channel (search_fused.go).
	Failed []error
}

// Text reads the fused set of a text query.
func (Search) Text(tq TextQuery) db.Read[Fused] {
	return func(q db.Query) (Fused, error) {
		out := Fused{Sources: []string{}}
		life := lifecycleOf(tq.Params)
		var hits []search.Hit
		var strict float64
		semRan := false
		if tq.Semantic == nil {
			out.Degraded = true
		} else {
			h, bar, ran, failed, err := setHits(q, tq.Filter, *tq.Semantic, tq.Query, life)
			switch {
			case err != nil:
				return Fused{}, err
			case failed != nil:
				// TODO(port): the old channel reported any retrieval error as
				// degraded (search_fused.go:103-109), a failing statement
				// included.
				out.Degraded, out.Failed = true, append(out.Failed, failed)
			case !ran:
				out.Degraded = true
			default:
				hits, strict, semRan = h, bar, true
			}
		}
		// The place and filename channels' errors leave them out of the set, as
		// the old pipeline did; the snapshot's own failure is the request's.
		places, placeErr := placeMatches(q, tq.Filter, tq.Query)
		p := tq.Params
		p.Query, p.SearchType, p.StackMode = tq.Query, browse.SearchFilename, browse.StackExpanded
		p.SortBy, p.Limit, p.Offset = browse.SortDateCaptured, FusedSetCap, 0
		named, nameErr := browseRows.Items(tq.Scope, p, tq.Assets)(q)
		union := hitAssets(hits)
		union = append(union, candidateAssets(tq.OCR)...)
		for _, h := range places {
			union = append(union, h.asset)
		}
		var filename []search.Candidate
		if nameErr == nil {
			for _, it := range named.Items {
				if it.Media == nil {
					continue
				}
				filename = append(filename, search.Candidate{Asset: it.Media.Primary.ID, Source: SourceFilename, Rank: len(filename) + 1})
			}
		}
		e, err := eligible(q, tq.Filter, union, candidateAssets(filename))
		if err != nil {
			return Fused{}, err
		}
		var all []search.Candidate
		ran := 0
		if semRan {
			ran++
			out.Sources = append(out.Sources, search.SourceEmbedding)
			all = append(all, search.GroupHits(hits, e.asset, FusedSetCap)...)
		}
		if tq.OCRRan {
			ran++
			out.Sources = append(out.Sources, search.SourceOCR)
			all = append(all, ranked(tq.OCR, search.SourceOCR, e.asset, FusedSetCap)...)
		}
		if placeErr != nil {
			out.Failed = append(out.Failed, fmt.Errorf("place channel: %w", placeErr))
		}
		if nameErr != nil {
			out.Failed = append(out.Failed, fmt.Errorf("filename channel: %w", nameErr))
		}
		if placeErr == nil {
			ran++
			out.Sources = append(out.Sources, search.SourcePlace)
			all = append(all, ranked(placeCandidates(places), search.SourcePlace, e.asset, FusedSetCap)...)
		}
		if nameErr == nil {
			ran++
			out.Sources = append(out.Sources, SourceFilename)
			all = append(all, filename...)
		}
		if ran == 0 {
			return out, nil
		}
		fused := search.FuseSet(all, fusedWeights)
		matched := make(map[id.ID]bool, len(all))
		for _, c := range all {
			if c.Source != search.SourceEmbedding || c.RawScore <= strict {
				matched[c.Asset] = true
			}
		}
		order := make([]id.ID, len(fused))
		var top []id.ID
		best := make(map[id.ID]*int32, len(fused))
		for i, m := range fused {
			order[i] = m.Asset
			if m.BestTsMs != nil {
				best[m.Asset] = m.BestTsMs
			}
			if matched[m.Asset] {
				top = append(top, m.Asset)
			}
		}
		out.Refs, out.Best, out.OK = refsOf(order, best, e, id.ID{}), refsOf(top, best, e, id.ID{}), true
		return out, nil
	}
}

// setHits is the semantic channel's set retrieval: every vector within the
// calibrated cutoff of the query at normal strictness, exactly (legacy:
// RetrieveSet, search/setretrieve.go:158-260, whose flat-index answer is the
// exact one). strict is the cutoff of the strict bar. ran is false when the
// channel could not run because the query's space does not compare with it;
// failed is the retrieval's own error, which leaves the channel out; err is the
// snapshot's.
func setHits(q db.Query, f Filter, v Vector, query, life string) (hits []search.Hit, strict float64, ran bool, failed, err error) {
	sp, err := spaceFor(q, v)
	if errors.Is(err, search.ErrSemanticUnavailable) {
		return nil, strict, false, nil, nil
	}
	if err != nil {
		return nil, strict, false, nil, err
	}
	if sp == nil {
		return nil, strict, true, nil, nil
	}
	model := sp.Model
	if model == "" {
		model = v.Model
	}
	profile := search.SelectProfile(model, "", query)
	cutoff := search.SetCutoff(profile.CosFloor(search.StrictnessNormal))
	strict = search.SetCutoff(profile.CosFloor(search.StrictnessStrict))
	who, types, none := knnFilter(f)
	if none {
		return nil, strict, true, nil, nil
	}
	hits, failed = embeddings.Nearest(f.Scope, searchstore.NearestQuery{
		Space: sp.ID, Vector: v.Values, Lifecycle: life, Owner: who, Types: types,
		Limit: search.MaxKNN, MaxDistance2: cutoff * cutoff,
	})(q)
	if failed != nil {
		return nil, strict, false, fmt.Errorf("semantic set retrieval: %w", failed), nil
	}
	return hits, strict, true, nil, nil
}

// ---------------------------------------------------------------------------
// The visual search

// VisualQuery is a search by visual similarity (legacy:
// searchVisualSimilarBrowseItems, assets/search_visual.go:25-109): either an
// embedded image, or the stored vector of the Asset Similar.
type VisualQuery struct {
	Filter
	Vector  *Vector
	Similar id.ID
	TopK    int
}

// knnLimit is how many of the nearest vectors are read for topK Assets: of a
// named set the nearest few of the whole library may hold none.
func knnLimit(f Filter, topK int) int {
	if f.Assets != nil {
		return search.MaxKNN
	}
	return search.ExpandedKNN(topK)
}

// Visual reads the media items nearest the query, nearest first, at most TopK
// Assets of them above search.ImageQueryCosineFloor. The query Asset's own media
// item is left out. A query Asset with no vector is search.ErrEmbeddingMissing;
// a vector that cannot be compared is search.ErrSemanticUnavailable.
func (Search) Visual(vq VisualQuery) db.Read[[]Ref] {
	return func(q db.Query) ([]Ref, error) {
		var v Vector
		var exclude id.ID
		switch {
		case !vq.Similar.IsZero():
			// The query Asset's visibility was checked by the caller; its vector
			// is read whoever owns it, as GetSearchQueryEmbedding did.
			qv, err := embeddings.Query(owner.Everyone(), vq.Similar)(q)
			if err != nil {
				return nil, err
			}
			v = Vector{Model: qv.Model, Values: qv.Vector}
			items, err := mediaOf(q, []id.ID{vq.Similar})
			if err != nil {
				return nil, fmt.Errorf("resolve query media item: %w", err)
			}
			exclude = items[vq.Similar].item
		case vq.Vector != nil && len(vq.Vector.Values) > 0:
			v = *vq.Vector
		default:
			return nil, fmt.Errorf("%w: visual search query is empty", search.ErrInvalid)
		}
		sp, err := spaceFor(q, v)
		if err != nil || sp == nil {
			return []Ref{}, err
		}
		who, types, none := knnFilter(vq.Filter)
		if none {
			return []Ref{}, nil
		}
		hits, err := embeddings.Nearest(vq.Scope, searchstore.NearestQuery{
			Space: sp.ID, Vector: v.Values, Lifecycle: lifecycleOf(vq.Params), Owner: who, Types: types,
			Limit: knnLimit(vq.Filter, vq.TopK),
		})(q)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", search.ErrSemanticUnavailable, err)
		}
		e, err := eligible(q, vq.Filter, hitAssets(hits), nil)
		if err != nil {
			return nil, err
		}
		cands := search.FilterByCosineFloor(search.GroupHits(hits, e.asset, vq.TopK), search.ImageQueryCosineFloor)
		order := candidateAssets(cands)
		best := map[id.ID]*int32{}
		for _, c := range cands {
			if c.BestTsMs != nil {
				best[c.Asset] = c.BestTsMs
			}
		}
		return refsOf(order, best, e, exclude), nil
	}
}

// ---------------------------------------------------------------------------
// The gallery's semantic list

// ListQuery is the semantic list of the gallery (legacy:
// queryAggregateBrowseItems, assets/browse.go:111-176): the aggregate search
// over the semantic, OCR and place channels at TopK candidates each, fused, its
// first Pool Assets as media items, presented in the request's stack mode and
// paged in order.
type ListQuery struct {
	Filter
	Query    string
	Semantic *Vector
	OCR      []search.Candidate
	OCRRan   bool
	TopK     int
	Pool     int
}

// ErrAggregate is a semantic list no channel answered (legacy:
// search/service.go "aggregate search failed").
var ErrAggregate = errors.New("aggregate search failed")

// List reads a page of the semantic list.
func (Search) List(lq ListQuery) db.Read[browsestore.ItemsPage] {
	return func(q db.Query) (browsestore.ItemsPage, error) {
		life := lifecycleOf(lq.Params)
		var hits []search.Hit
		semRan := false
		if lq.Semantic != nil {
			sp, err := spaceFor(q, *lq.Semantic)
			switch {
			case errors.Is(err, search.ErrSemanticUnavailable):
			case err != nil:
				return browsestore.ItemsPage{}, err
			case sp == nil:
				semRan = true
			default:
				who, types, none := knnFilter(lq.Filter)
				if none {
					semRan = true
					break
				}
				if h, err := embeddings.Nearest(lq.Scope, searchstore.NearestQuery{
					Space: sp.ID, Vector: lq.Semantic.Values, Lifecycle: life, Owner: who, Types: types,
					Limit: knnLimit(lq.Filter, lq.TopK),
				})(q); err == nil {
					hits, semRan = h, true
				}
			}
		}
		places, placeErr := placeMatches(q, lq.Filter, lq.Query)
		union := hitAssets(hits)
		union = append(union, candidateAssets(lq.OCR)...)
		for _, h := range places {
			union = append(union, h.asset)
		}
		e, err := eligible(q, lq.Filter, union, nil)
		if err != nil {
			return browsestore.ItemsPage{}, err
		}
		var all []search.Candidate
		ran := 0
		if semRan {
			ran++
			all = append(all, search.GroupHits(hits, e.asset, lq.TopK)...)
		}
		if lq.OCRRan {
			ran++
			all = append(all, ranked(lq.OCR, search.SourceOCR, e.asset, lq.TopK)...)
		}
		if placeErr == nil {
			ran++
			all = append(all, ranked(placeCandidates(places), search.SourcePlace, e.asset, lq.TopK)...)
		}
		if ran == 0 {
			return browsestore.ItemsPage{}, ErrAggregate
		}
		fused := search.Page(search.FuseWeightedRRF(all, listWeights, search.RRFK), lq.Pool, 0)
		order := make([]id.ID, len(fused))
		for i, m := range fused {
			order[i] = m.Asset
		}
		refs := refsOf(order, nil, e, id.ID{})
		page := browsestore.ItemsPage{Items: []browsestore.Item{}, TotalMediaItems: int64(len(refs))}
		if len(refs) == 0 {
			return page, nil
		}
		for _, r := range refs {
			page.TotalFiles += r.Item.ComponentCount
		}
		var rows []browsestore.Item
		if lq.Params.StackMode == browse.StackExpanded {
			rows = make([]browsestore.Item, len(refs))
			for i := range refs {
				rows[i] = browsestore.Item{Media: &refs[i].Item}
			}
		} else if rows, err = collapse(q, lq.Filter, refs, order); err != nil {
			return browsestore.ItemsPage{}, err
		}
		page.TotalVisible = int64(len(rows))
		page.Items = search.Page(rows, lq.Params.Limit, lq.Params.Offset)
		return page, nil
	}
}

// collapse groups ranked media items into gallery rows: a media item outside a
// stack is its own row, a stack one row at the place of its first member in
// rank order (legacy: collapseRefsToBrowseItems). The rows, their covers and
// member lists are the gallery's collapsed rows over the same Assets.
func collapse(q db.Query, f Filter, refs []Ref, assets []id.ID) ([]browsestore.Item, error) {
	rank := make(map[id.ID]int, len(refs))
	for i, r := range refs {
		rank[r.Item.ID] = i
	}
	p := f.Params
	p.Query, p.SearchType = "", browse.SearchFilename
	p.Limit, p.Offset = len(refs), 0
	page, err := browseRows.Items(f.Scope, p, assets)(q)
	if err != nil {
		return nil, fmt.Errorf("collapse the semantic list: %w", err)
	}
	type row struct {
		item browsestore.Item
		at   int
	}
	rows := make([]row, 0, len(page.Items))
	for _, it := range page.Items {
		at := len(refs)
		switch {
		case it.Media != nil:
			if i, ok := rank[it.Media.ID]; ok {
				at = i
			}
		case it.Stack != nil:
			for _, m := range append(append([]browsestore.StackMember{}, it.Stack.Matched...), it.Stack.Members...) {
				if i, ok := rank[m.MediaItem]; ok && i < at {
					at = i
				}
			}
		}
		if at == len(refs) {
			continue
		}
		rows = append(rows, row{item: it, at: at})
	}
	slices.SortStableFunc(rows, func(a, b row) int { return a.at - b.at })
	out := make([]browsestore.Item, len(rows))
	for i, r := range rows {
		out[i] = r.item
	}
	return out, nil
}
