package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"lumilio.dev/server/internal/agent"
	agentcompose "lumilio.dev/server/internal/agent/compose"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/search"
)

// The tools of the agent's library (legacy: server/internal/agent/tools). Each
// read is one db.Read of agent/compose (DESIGN 6.3, "The agent's reads and
// writes"); the arithmetic after it is the old tool's.

// ---- filter_assets ----

// filterOf is the old buildFilterParams (asset_filter.go): the input checked,
// at most the ref cap plus one.
func filterOf(in *AssetFilterInput) (agentcompose.AssetFilter, *agent.ToolError) {
	f := agentcompose.AssetFilter{Limit: agent.MaxSnapshotSize + 1}
	if in.DateFrom != "" {
		t, err := time.Parse("2006-01-02", in.DateFrom)
		if err != nil {
			return f, agent.InvalidArgument(fmt.Sprintf("date_from %q is not YYYY-MM-DD", in.DateFrom))
		}
		f.DateFrom = &t
	}
	if in.DateTo != "" {
		t, err := time.Parse("2006-01-02", in.DateTo)
		if err != nil {
			return f, agent.InvalidArgument(fmt.Sprintf("date_to %q is not YYYY-MM-DD", in.DateTo))
		}
		t = t.Add(24*time.Hour - time.Nanosecond)
		f.DateTo = &t
	}
	if in.Type != "" {
		t := strings.ToUpper(strings.TrimSpace(in.Type))
		switch t {
		case "PHOTO", "VIDEO", "AUDIO":
			f.AssetType = &t
		default:
			return f, agent.InvalidArgument(fmt.Sprintf("type %q is not one of PHOTO, VIDEO, AUDIO", in.Type))
		}
	}
	if in.Filename != "" {
		v := in.Filename
		f.FilenameContains = &v
	}
	if in.Composition != "" {
		c := strings.ToLower(strings.TrimSpace(in.Composition))
		switch c {
		case "contains_raw", "jpeg_raw", "raw_unpaired", "no_raw", "live_photo":
			f.Composition = c
		default:
			return f, agent.InvalidArgument(fmt.Sprintf("composition %q is not one of contains_raw, jpeg_raw, raw_unpaired, no_raw, live_photo", in.Composition))
		}
	}
	membership := strings.ToLower(strings.TrimSpace(in.StackMembership))
	switch membership {
	case "":
	case "stacked", "unstacked":
		f.StackMembership = membership
	default:
		return f, agent.InvalidArgument(fmt.Sprintf("stack_membership %q is not one of stacked, unstacked", in.StackMembership))
	}
	if len(in.StackKinds) > 0 {
		if membership == "unstacked" {
			return f, agent.InvalidArgument("stack_membership=unstacked excludes stack_kinds")
		}
		for _, raw := range in.StackKinds {
			k := strings.ToLower(strings.TrimSpace(raw))
			switch k {
			case "":
			case "burst", "manual":
				f.StackKinds = append(f.StackKinds, k)
			default:
				return f, agent.InvalidArgument(fmt.Sprintf("stack kind %q is not one of burst, manual", raw))
			}
		}
	}
	if in.Rating != nil {
		if *in.Rating < 0 || *in.Rating > 5 {
			return f, agent.InvalidArgument(fmt.Sprintf("rating %d is out of range 0-5", *in.Rating))
		}
		r := int32(*in.Rating)
		f.Rating = &r
	}
	f.Liked = in.Liked
	f.Place, f.CameraModel, f.LensModel = nonEmpty(in.Place), nonEmpty(in.Camera), nonEmpty(in.Lens)
	if in.AlbumID != nil {
		if *in.AlbumID <= 0 {
			return f, agent.InvalidArgument(fmt.Sprintf("album_id %d is not positive", *in.AlbumID))
		}
		a := int32(*in.AlbumID)
		f.AlbumID = &a
	}
	if len(in.TagNames) > 0 {
		f.TagNames = in.TagNames
	}
	return f, nil
}

// filterPlanParams are the conditions of a filter as its summary names them
// (legacy: asset_filter.go filterPlanParams).
func filterPlanParams(in *AssetFilterInput) map[string]string {
	p := map[string]string{}
	set := func(k, v string) {
		if v != "" {
			p[k] = v
		}
	}
	set("date_from", in.DateFrom)
	set("date_to", in.DateTo)
	set("type", in.Type)
	set("filename", in.Filename)
	set("composition", in.Composition)
	set("stack_membership", in.StackMembership)
	set("stack_kinds", strings.Join(in.StackKinds, ","))
	if in.Rating != nil {
		p["rating"] = strconv.Itoa(*in.Rating)
	}
	if in.Liked != nil {
		p["liked"] = strconv.FormatBool(*in.Liked)
	}
	set("place", in.Place)
	set("camera", in.Camera)
	set("lens", in.Lens)
	if in.AlbumID != nil {
		p["album_id"] = strconv.Itoa(*in.AlbumID)
	}
	set("tag_names", strings.Join(in.TagNames, ","))
	if in.MinQualityPercentile != nil {
		p["min_quality_percentile"] = strconv.FormatFloat(*in.MinQualityPercentile, 'f', -1, 64)
	}
	return p
}

func filterSummary(in *AssetFilterInput, count int, truncated bool) string {
	params := filterPlanParams(in)
	keys := make([]string, 0, len(params))
	for k := range params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	conds := make([]string, 0, len(keys))
	for _, k := range keys {
		conds = append(conds, k+"="+params[k])
	}
	clause := strings.Join(conds, ", ")
	if clause == "" {
		clause = "no conditions"
	}
	s := fmt.Sprintf("filter(%s) → %d media items", clause, count)
	if count == 0 {
		s += " (empty set)"
	}
	if truncated {
		s += fmt.Sprintf(" (truncated at %d)", agent.MaxSnapshotSize)
	}
	return s
}

func filterHint(in *AssetFilterInput) string {
	switch {
	case in.Place != "":
		return in.Place
	case in.Camera != "":
		return in.Camera
	case in.Lens != "":
		return in.Lens
	case in.AlbumID != nil:
		return fmt.Sprintf("album%d", *in.AlbumID)
	case in.Filename != "":
		return in.Filename
	case in.Composition != "":
		return in.Composition
	case len(in.StackKinds) > 0:
		return in.StackKinds[0]
	case len(in.DateFrom) >= 4:
		return in.DateFrom[:4]
	case in.Type != "":
		return strings.ToLower(in.Type)
	case in.Liked != nil && *in.Liked:
		return "liked"
	case len(in.TagNames) > 0:
		return in.TagNames[0]
	case in.MinQualityPercentile != nil:
		return "quality"
	}
	return "filter"
}

func filterAssets(d *runDeps, _ context.Context, in *AssetFilterInput) (*RefToolOutput, error) {
	x := d.begin("filter_assets")
	x.running("Filtering assets...", in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	f, te := filterOf(in)
	if te != nil {
		return fail(te)
	}
	event := strings.TrimSpace(in.EventID)
	if event != "" {
		if _, err := id.Parse(in.EventID); err != nil {
			return fail(agent.InvalidArgument("event_id is not a UUID"))
		}
		f.Event = in.EventID
	}
	ids, err := read(d, agentcompose.Filter(d.scope(), f))
	if err != nil {
		return fail(agent.InternalError("asset filter query"))
	}
	truncated := len(ids) > agent.MaxSnapshotSize
	if truncated && event != "" {
		return fail(&agent.ToolError{Code: agent.CodeEventRefTooLarge,
			Message: fmt.Sprintf("Event contains more than %d displayable assets", agent.MaxSnapshotSize),
			Hint:    "open the Event in the library or narrow it with ordinary filters"})
	}
	if truncated {
		ids = ids[:agent.MaxSnapshotSize]
	}
	note := ""
	if in.MinQualityPercentile != nil {
		var te *agent.ToolError
		ids, note, te = d.minQuality(ids, *in.MinQualityPercentile)
		if te != nil {
			return fail(te)
		}
	}
	summary := filterSummary(in, len(ids), truncated) + note
	r, te := d.createRef(agent.Plan{Op: "filter_assets", Payload: typed(in)}, filterHint(in), summary, ids, truncated)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: r.ID, Count: r.Count()})
	return receiptOutput(r, summary), nil
}

// minQuality is the old applyMinQualityPercentile (asset_filter.go).
func (d *runDeps) minQuality(ids []id.ID, percentile float64) ([]id.ID, string, *agent.ToolError) {
	if percentile < 1 || percentile > 99 {
		return nil, "", agent.InvalidArgument(fmt.Sprintf("min_quality_percentile %v is out of range 1-99", percentile))
	}
	if len(ids) == 0 {
		return ids, "", nil
	}
	rows, err := read(d, agentcompose.AestheticScores(d.scope(), ids))
	if err != nil {
		return nil, "", agent.InternalError("quality score query")
	}
	score := make(map[id.ID]float32, len(rows))
	for _, r := range rows {
		score[r.Asset] = float32(r.Score)
	}
	kept, cut, scored := keepQuality(ids, score, percentile)
	if scored == 0 {
		return kept, " (no aesthetic scores in matched set — quality filter dropped all)", nil
	}
	return kept, fmt.Sprintf(" (min_quality_percentile=%.0f → cut≥%.2f over %d scored, kept %d)", percentile, cut, scored, len(kept)), nil
}

// keepQuality is keepAtOrAboveQualityPercentile (quality_filter.go): the
// members scored at or above the percentile of the scored members, in order;
// unscored members are dropped.
func keepQuality(ordered []id.ID, score map[id.ID]float32, percentile float64) ([]id.ID, float32, int) {
	if len(ordered) == 0 || len(score) == 0 {
		return nil, 0, 0
	}
	vals := make([]float64, 0, len(score))
	for _, a := range ordered {
		if s, ok := score[a]; ok {
			vals = append(vals, float64(s))
		}
	}
	if len(vals) == 0 {
		return nil, 0, 0
	}
	sort.Float64s(vals)
	cut := float32(agent.InterpolatedPercentile(vals, percentile/100))
	kept := make([]id.ID, 0, len(vals))
	for _, a := range ordered {
		if s, ok := score[a]; ok && s >= cut {
			kept = append(kept, a)
		}
	}
	return kept, cut, len(vals)
}

// ---- producers: searches and people ----

func searchSemantic(d *runDeps, _ context.Context, in *SearchSemanticInput) (*RefToolOutput, error) {
	x := d.begin("search_semantic")
	x.running("Searching...", in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return fail(agent.InvalidArgument("query must not be empty"))
	}
	if d.s.cfg.Search == nil {
		return fail(agent.FeatureUnavailable("search backend is not configured"))
	}
	strictness := search.ParseStrictness(in.Strictness)
	ids, meta, err := d.s.cfg.Search.SemanticSet(d.dl, d.scope(), query, strictness, agent.MaxSnapshotSize)
	if err != nil {
		return fail(agent.FeatureUnavailable("semantic search is currently unavailable"))
	}
	summary := semanticSummary(query, strictness, len(ids), meta)
	plan := agent.Plan{Op: "search_semantic", EmbeddingIndexVersion: meta.IndexVersion, Payload: typed(map[string]any{
		"query": query, "strictness": strictness, "profile_version": meta.ProfileVersion, "model_version": meta.ModelVersion,
		"index_version": meta.IndexVersion, "language_version": meta.LanguageVersion})}
	r, te := d.createRef(plan, query, summary, ids, !meta.Complete)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: r.ID, Count: r.Count()})
	return receiptOutput(r, summary), nil
}

// semanticSummary spells out the set's completeness (producers.go).
func semanticSummary(query string, strictness search.Strictness, n int, meta search.SetMeta) string {
	var b strings.Builder
	fmt.Fprintf(&b, "search_semantic(%q, %s) → %d assets within relevance cutoff", query, strictness, n)
	switch {
	case n == 0:
		b.WriteString(" (empty set — nothing in the library matches)")
	case !meta.Calibrated:
		b.WriteString(" (library too small to calibrate; returned all candidates)")
	case meta.Exact && meta.Complete:
		b.WriteString(" (exact scan, complete)")
	case meta.Exact:
		fmt.Fprintf(&b, " (exact scan, truncated at %d)", agent.MaxSnapshotSize)
	case meta.Complete:
		fmt.Fprintf(&b, " (complete; scanned %d candidates)", meta.Scanned)
	default:
		fmt.Fprintf(&b, " (hit snapshot cap %d — set may be incomplete; retry with strictness=strict if completeness matters)", agent.MaxSnapshotSize)
	}
	return b.String()
}

func searchText(d *runDeps, _ context.Context, in *SearchTextInput) (*RefToolOutput, error) {
	x := d.begin("search_text")
	x.running("Searching...", in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	query := strings.TrimSpace(in.Query)
	if query == "" {
		return fail(agent.InvalidArgument("query must not be empty"))
	}
	if d.s.cfg.Search == nil {
		return fail(agent.FeatureUnavailable("search backend is not configured"))
	}
	ids, err := d.s.cfg.Search.TextSet(d.dl, d.scope(), query, agent.MaxSnapshotSize+1)
	if err != nil {
		return fail(agent.FeatureUnavailable("text search is currently unavailable"))
	}
	truncated := len(ids) > agent.MaxSnapshotSize
	if truncated {
		ids = ids[:agent.MaxSnapshotSize]
	}
	summary := fmt.Sprintf("search_text(%q) → %d assets, relevance order", query, len(ids))
	if len(ids) == 0 {
		summary += " (empty set)"
	}
	if truncated {
		summary += fmt.Sprintf(" (truncated at %d)", agent.MaxSnapshotSize)
	}
	r, te := d.createRef(agent.Plan{Op: "search_text", Payload: typed(map[string]any{"query": query})}, query, summary, ids, truncated)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: r.ID, Count: r.Count()})
	return receiptOutput(r, summary), nil
}

func searchPeople(d *runDeps, _ context.Context, in *SearchPeopleInput) (*RefToolOutput, error) {
	x := d.begin("search_people")
	x.running("Finding photos of these people...", in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	if len(in.PersonIDs) == 0 {
		return fail(agent.InvalidArgument("person_ids must not be empty; resolve names with lookup_people first"))
	}
	people := make([]int32, len(in.PersonIDs))
	names := make([]string, len(in.PersonIDs))
	for i, p := range in.PersonIDs {
		people[i], names[i] = int32(p), strconv.Itoa(p)
	}
	ids, err := read(d, agentcompose.PersonAssets(d.scope(), people, agent.MaxSnapshotSize+1))
	if err != nil {
		return fail(agent.InternalError("people search query"))
	}
	truncated := len(ids) > agent.MaxSnapshotSize
	if truncated {
		ids = ids[:agent.MaxSnapshotSize]
	}
	summary := fmt.Sprintf("search_people(%s) → %d assets", strings.Join(names, ", "), len(ids))
	if len(ids) == 0 {
		summary += " (empty set)"
	}
	if truncated {
		summary += fmt.Sprintf(" (truncated at %d)", agent.MaxSnapshotSize)
	}
	r, te := d.createRef(agent.Plan{Op: "search_people", Payload: typed(map[string]any{"person_ids": people})}, "people", summary, ids, truncated)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: r.ID, Count: r.Count()})
	return receiptOutput(r, summary), nil
}

// ---- lookups ----

const maxLookupResults = 20

// LookupPerson is one person the lookup found.
type LookupPerson struct {
	PersonID   int    `json:"person_id"`
	Name       string `json:"name"`
	AssetCount int    `json:"asset_count"`
}

// LookupPeopleOutput is what lookup_people answers.
type LookupPeopleOutput struct {
	People []LookupPerson   `json:"people,omitempty"`
	Error  *agent.ToolError `json:"error,omitempty"`
}

func lookupPeople(d *runDeps, _ context.Context, in *LookupPeopleInput) (*LookupPeopleOutput, error) {
	x := d.begin("lookup_people")
	x.running("Looking up people...", in)
	rows, err := read(d, agentcompose.LookupPeople(d.scope(), nonEmpty(in.NameQuery), maxLookupResults))
	if err != nil {
		te := agent.InternalError("people lookup")
		x.fail(te)
		d.readFailed("lookup_people", err)
		return &LookupPeopleOutput{Error: te}, nil
	}
	out := make([]LookupPerson, 0, len(rows))
	for _, r := range rows {
		name := ""
		if r.Name != nil {
			name = agent.SanitizeUserText(*r.Name, agent.MaxFacetValueLen)
		}
		if name == "" {
			continue
		}
		out = append(out, LookupPerson{PersonID: int(r.Person), Name: name, AssetCount: int(r.AssetCount)})
	}
	x.success(fmt.Sprintf("Found %d people", len(out)), nil)
	return &LookupPeopleOutput{People: out}, nil
}

// LookupAlbum is one album the lookup found.
type LookupAlbum struct {
	AlbumID    int    `json:"album_id"`
	Title      string `json:"title"`
	AssetCount int    `json:"asset_count"`
}

// LookupAlbumsOutput is what lookup_albums answers.
type LookupAlbumsOutput struct {
	Albums []LookupAlbum    `json:"albums,omitempty"`
	Error  *agent.ToolError `json:"error,omitempty"`
}

func lookupAlbums(d *runDeps, _ context.Context, in *LookupAlbumsInput) (*LookupAlbumsOutput, error) {
	x := d.begin("lookup_albums")
	x.running("Looking up albums...", in)
	rows, err := read(d, agentcompose.LookupAlbums(d.scope(), nonEmpty(in.TitleQuery), maxLookupResults))
	if err != nil {
		te := agent.InternalError("album lookup")
		x.fail(te)
		d.readFailed("lookup_albums", err)
		return &LookupAlbumsOutput{Error: te}, nil
	}
	out := make([]LookupAlbum, 0, len(rows))
	for _, r := range rows {
		title := agent.SanitizeUserText(r.Title, agent.MaxFacetValueLen)
		if title == "" {
			continue
		}
		out = append(out, LookupAlbum{AlbumID: int(r.Album), Title: title, AssetCount: int(r.AssetCount)})
	}
	x.success(fmt.Sprintf("Found %d albums", len(out)), nil)
	return &LookupAlbumsOutput{Albums: out}, nil
}

// LookupEvent is one Event the lookup found.
type LookupEvent struct {
	EventID    string `json:"event_id"`
	Title      string `json:"title,omitempty"`
	StartAt    int64  `json:"start_at"`
	EndAt      int64  `json:"end_at"`
	MediaCount int    `json:"media_count"`
}

// LookupEventsOutput is what lookup_events answers.
type LookupEventsOutput struct {
	Events []LookupEvent    `json:"events,omitempty"`
	Error  *agent.ToolError `json:"error,omitempty"`
}

func lookupEvents(d *runDeps, _ context.Context, in *LookupEventsInput) (*LookupEventsOutput, error) {
	x := d.begin("lookup_events")
	x.running("Looking up Events...", in)
	rows, err := read(d, agentcompose.LookupEvents(d.scope(), nonEmpty(in.TitleQuery), maxLookupResults))
	if err != nil {
		te := agent.InternalError("Event lookup")
		x.fail(te)
		d.readFailed("lookup_events", err)
		return &LookupEventsOutput{Error: te}, nil
	}
	out := make([]LookupEvent, 0, len(rows))
	for _, r := range rows {
		title := ""
		if r.TitleOverride != nil {
			title = agent.SanitizeUserText(*r.TitleOverride, agent.MaxFacetValueLen)
		}
		out = append(out, LookupEvent{EventID: r.Event, Title: title, StartAt: r.StartAt, EndAt: r.EndAt, MediaCount: int(r.MediaCount)})
	}
	x.success(fmt.Sprintf("Found %d Events", len(out)), nil)
	return &LookupEventsOutput{Events: out}, nil
}

// ---- refs: show, combine, rank, top, sample, dedupe ----

// ShowOutput is what show and show_music answer.
type ShowOutput struct {
	Message string           `json:"message,omitempty"`
	Error   *agent.ToolError `json:"error,omitempty"`
}

func show(d *runDeps, _ context.Context, in *ShowInput) (*ShowOutput, error) {
	widget := in.Widget
	if widget == "" {
		widget = agent.WidgetCoverCard
	}
	return showWidget(d, "show", in.RefID, in.Title, widget), nil
}

func showWidget(d *runDeps, tool, refID, title, widget string) *ShowOutput {
	x := d.begin(tool)
	r, te := d.resolve(refID)
	if te == nil && r.Count() == 0 {
		te = agent.EmptySet(r.ID)
	}
	if te != nil {
		x.fail(te)
		return &ShowOutput{Error: te}
	}
	params := map[string]any{}
	if title != "" {
		params["title"] = title
	}
	x.widget(fmt.Sprintf("Displaying %d assets", r.Count()), &DataPayload{RefID: r.ID, Count: r.Count(), Widget: widget, Params: params})
	return &ShowOutput{Message: fmt.Sprintf("Displayed %d assets to the user.", r.Count())}
}

func combine(d *runDeps, _ context.Context, in *CombineInput) (*RefToolOutput, error) {
	x := d.begin("combine")
	x.running(fmt.Sprintf("Combining refs (%s)...", in.Op), in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	if in.Op != "union" && in.Op != "intersect" && in.Op != "diff" {
		return fail(agent.InvalidArgument(fmt.Sprintf("op %q is not one of union, intersect, diff", in.Op)))
	}
	if len(in.Refs) < 2 {
		return fail(agent.InvalidArgument("combine needs at least two refs"))
	}
	operands := make([]agent.Ref, 0, len(in.Refs))
	for _, rid := range in.Refs {
		r, te := d.resolve(rid)
		if te != nil {
			return fail(te)
		}
		operands = append(operands, r)
	}
	out := combineSnapshots(in.Op, operands)
	truncated := len(out) > agent.MaxSnapshotSize
	if truncated {
		out = out[:agent.MaxSnapshotSize]
	}
	summary := combineSummary(in.Op, in.Refs, operands, len(out))
	r, te := d.createRef(agent.Plan{Op: "combine", Payload: typed(map[string]any{"op": in.Op}), Parents: in.Refs}, in.Op, summary, out, truncated)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: r.ID, Count: r.Count()})
	return receiptOutput(r, summary), nil
}

func combineSummary(op string, refIDs []string, operands []agent.Ref, n int) string {
	labels := make([]string, len(operands))
	for i := range operands {
		labels[i] = fmt.Sprintf("%s[%d]", refIDs[i], operands[i].Count())
	}
	s := fmt.Sprintf("%s(%s) → %d assets", op, strings.Join(labels, ", "), n)
	base := operands[0].Count()
	switch op {
	case "intersect":
		s += fmt.Sprintf(" (in all; %d of base %s dropped)", base-n, refIDs[0])
	case "diff":
		s += fmt.Sprintf(" (%d of base %s excluded)", base-n, refIDs[0])
	}
	if n == 0 {
		s += " (empty set)"
	}
	return s
}

// combineSnapshots is the set algebra of combine.go: union in operand order,
// intersect and diff in the first operand's order.
func combineSnapshots(op string, operands []agent.Ref) []id.ID {
	base, rest := operands[0], operands[1:]
	out := make([]id.ID, 0, base.Count())
	switch op {
	case "union":
		seen := make(map[id.ID]bool, base.Count())
		for _, o := range operands {
			for _, a := range o.AssetIDs {
				if !seen[a] {
					seen[a] = true
					out = append(out, a)
				}
			}
		}
	case "intersect":
		sets := make([]map[id.ID]bool, len(rest))
		for i, o := range rest {
			sets[i] = idSet(o.AssetIDs)
		}
	next:
		for _, a := range base.AssetIDs {
			for _, m := range sets {
				if !m[a] {
					continue next
				}
			}
			out = append(out, a)
		}
	default:
		excluded := map[id.ID]bool{}
		for _, o := range rest {
			for _, a := range o.AssetIDs {
				excluded[a] = true
			}
		}
		for _, a := range base.AssetIDs {
			if !excluded[a] {
				out = append(out, a)
			}
		}
	}
	return out
}

func idSet(ids []id.ID) map[id.ID]bool {
	m := make(map[id.ID]bool, len(ids))
	for _, a := range ids {
		m[a] = true
	}
	return m
}

func rank(d *runDeps, _ context.Context, in *RankInput) (*RefToolOutput, error) {
	x := d.begin("rank")
	x.running(fmt.Sprintf("Ranking by %s...", in.By), in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	r, te := d.resolve(in.RefID)
	if te != nil {
		return fail(te)
	}
	if r.Count() == 0 {
		return fail(agent.EmptySet(r.ID))
	}
	desc := true
	if in.Desc != nil {
		desc = *in.Desc
	}
	var ranked []id.ID
	switch in.By {
	case "time", "quality":
		q := agentcompose.RankByTime(d.scope(), r.AssetIDs)
		if in.By == "quality" {
			q = agentcompose.RankByQuality(d.scope(), r.AssetIDs)
		}
		rows, err := read(d, q)
		if err != nil {
			return fail(agent.InternalError("rank query"))
		}
		ranked = append([]id.ID(nil), rows...)
	case "relevance":
		if !strings.HasPrefix(r.Plan.Op, "search_") {
			return fail(agent.InvalidArgument("relevance ranking only applies to refs produced by search_semantic, search_text or search_people; " +
				"use by=time or by=quality for this ref"))
		}
		ranked = append([]id.ID(nil), r.AssetIDs...)
		desc = true
	default:
		return fail(agent.InvalidArgument(fmt.Sprintf("by %q is not one of time, quality, relevance", in.By)))
	}
	if desc && in.By != "relevance" {
		reverse(ranked)
	}
	summary := fmt.Sprintf("rank(%s, by=%s, desc=%t) → %d assets", r.ID, in.By, desc, len(ranked))
	out, te := d.createRef(agent.Plan{Op: "rank", Payload: typed(map[string]any{"by": in.By, "desc": desc}), Parents: []string{r.ID}},
		in.By, summary, ranked, r.Truncated)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: out.ID, Count: out.Count()})
	return receiptOutput(out, summary), nil
}

func reverse(ids []id.ID) {
	for i, j := 0, len(ids)-1; i < j; i, j = i+1, j-1 {
		ids[i], ids[j] = ids[j], ids[i]
	}
}

func top(d *runDeps, _ context.Context, in *TopInput) (*RefToolOutput, error) {
	x := d.begin("top")
	x.running(fmt.Sprintf("Taking top %d...", in.N), in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	r, te := d.resolve(in.RefID)
	if te != nil {
		return fail(te)
	}
	if in.N <= 0 {
		return fail(agent.InvalidArgument("n must be positive"))
	}
	kept := append([]id.ID(nil), r.AssetIDs[:min(in.N, r.Count())]...)
	summary := fmt.Sprintf("top(%s, %d) → %d assets", r.ID, in.N, len(kept))
	if len(kept) == 0 {
		summary += " (empty set)"
	}
	out, te := d.createRef(agent.Plan{Op: "top", Payload: typed(map[string]any{"n": in.N}), Parents: []string{r.ID}},
		fmt.Sprintf("top%d", in.N), summary, kept, false)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: out.ID, Count: out.Count()})
	return receiptOutput(out, summary), nil
}

// SampleOutput is sample's receipt and the time distribution of its draw.
type SampleOutput struct {
	Receipt      *agent.ToolReceipt `json:"receipt,omitempty"`
	Distribution []SampleBucket     `json:"distribution,omitempty"`
	Error        *agent.ToolError   `json:"error,omitempty"`
}

// SampleBucket is one equal-width time bin of the sampled set.
type SampleBucket struct {
	Bucket string `json:"bucket"`
	Count  int    `json:"count"`
}

func sample(d *runDeps, _ context.Context, in *SampleInput) (*SampleOutput, error) {
	x := d.begin("sample")
	x.running("Sampling...", in)
	fail := func(te *agent.ToolError) (*SampleOutput, error) {
		x.fail(te)
		return &SampleOutput{Error: te}, nil
	}
	r, te := d.resolve(in.RefID)
	if te != nil {
		return fail(te)
	}
	if in.N <= 0 {
		return fail(agent.InvalidArgument("n must be positive"))
	}
	if r.Count() == 0 {
		return fail(agent.EmptySet(r.ID))
	}
	strategy := in.Strategy
	if strategy == "" {
		strategy = "random"
	}
	var sampled []id.ID
	switch strategy {
	case "random":
		sampled = sampleRandom(r.AssetIDs, in.N, d.s.perm)
	case "spread_over_time":
		rows, err := read(d, agentcompose.RankByTime(d.scope(), r.AssetIDs))
		if err != nil {
			return fail(agent.InternalError("sample query"))
		}
		sampled = sampleSpread(rows, in.N)
	default:
		return fail(agent.InvalidArgument(fmt.Sprintf("strategy %q is not one of random, spread_over_time", in.Strategy)))
	}
	summary := fmt.Sprintf("sample(%s, %d, %s) → %d assets", r.ID, in.N, strategy, len(sampled))
	out, te := d.createRef(agent.Plan{Op: "sample", Payload: typed(map[string]any{"n": in.N, "strategy": strategy}), Parents: []string{r.ID}},
		"sample", summary, sampled, false)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: out.ID, Count: out.Count()})
	var dist []SampleBucket
	if len(sampled) > 0 {
		// The distribution is a hint: a failed read leaves it out.
		if times, err := read(d, agentcompose.CapturedTimes(d.scope(), sampled)); err == nil {
			valid := make([]time.Time, 0, len(times))
			for _, t := range times {
				if !t.IsZero() {
					valid = append(valid, t.UTC())
				}
			}
			dist = bucketTimes(valid, min(len(sampled), maxSampleBuckets))
		}
	}
	return &SampleOutput{Receipt: &agent.ToolReceipt{RefID: out.ID, Count: out.Count(), Summary: summary}, Distribution: dist}, nil
}

const maxSampleBuckets = 6

// bucketTimes splits times into nbins equal-width bins labelled by each bin's
// start (days under ~90 days, months otherwise; transformers.go).
func bucketTimes(times []time.Time, nbins int) []SampleBucket {
	if len(times) == 0 {
		return nil
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
	lo, hi := times[0], times[len(times)-1]
	span := hi.Sub(lo)
	if span <= 0 || nbins <= 1 {
		return []SampleBucket{{Bucket: lo.Format("2006-01-02"), Count: len(times)}}
	}
	nbins = min(nbins, maxSampleBuckets)
	layout := "2006-01-02"
	if span > 90*24*time.Hour {
		layout = "2006-01"
	}
	width := span / time.Duration(nbins)
	out := make([]SampleBucket, nbins)
	for i := range out {
		out[i].Bucket = lo.Add(time.Duration(i) * width).Format(layout)
	}
	for _, t := range times {
		out[min(int(t.Sub(lo)/width), nbins-1)].Count++
	}
	return out
}

// sampleRandom picks n members uniformly, keeping their relative order; perm
// is a random permutation of [0, n).
func sampleRandom(ids []id.ID, n int, perm func(int) []int) []id.ID {
	if n >= len(ids) {
		return append([]id.ID(nil), ids...)
	}
	keep := map[int]bool{}
	for _, i := range perm(len(ids))[:n] {
		keep[i] = true
	}
	out := make([]id.ID, 0, n)
	for i, a := range ids {
		if keep[i] {
			out = append(out, a)
		}
	}
	return out
}

// sampleSpread picks n members evenly spaced across an ordered slice.
func sampleSpread(ids []id.ID, n int) []id.ID {
	if n >= len(ids) {
		return append([]id.ID(nil), ids...)
	}
	out := make([]id.ID, 0, n)
	step := float64(len(ids)) / float64(n)
	for i := range n {
		out = append(out, ids[int(float64(i)*step)])
	}
	return out
}

func dedupe(d *runDeps, _ context.Context, in *DedupeInput) (*RefToolOutput, error) {
	x := d.begin("dedupe")
	x.running("Removing near-duplicates...", in)
	fail := func(te *agent.ToolError) (*RefToolOutput, error) {
		x.fail(te)
		return &RefToolOutput{Error: te}, nil
	}
	r, te := d.resolve(in.RefID)
	if te != nil {
		return fail(te)
	}
	if r.Count() == 0 {
		return fail(agent.EmptySet(r.ID))
	}
	keep := in.KeepPerCluster
	if keep <= 0 {
		keep = 1
	}
	if keep > 10 {
		return fail(agent.InvalidArgument("keep_per_cluster must be between 1 and 10"))
	}
	rows, err := read(d, agentcompose.PHashEmbeddings(d.scope(), r.AssetIDs))
	if err != nil {
		return fail(agent.InternalError("dedupe query"))
	}
	hashOf := make(map[id.ID]uint64, len(rows))
	for _, row := range rows {
		if row.Vector == nil {
			continue
		}
		if h, ok := phashOf(row.Vector); ok {
			hashOf[row.Asset] = h
		}
	}
	kept, clusters, removed := dedupeByPHash(r.AssetIDs, hashOf, keep)
	summary := fmt.Sprintf("dedupe(%s, keep_per_cluster=%d) → %d assets (collapsed %d near-duplicate cluster(s), removed %d of %d)",
		r.ID, keep, len(kept), clusters, removed, r.Count())
	out, te := d.createRef(agent.Plan{Op: "dedupe", Payload: typed(map[string]any{"keep_per_cluster": keep}), Parents: []string{r.ID}},
		"dedupe", summary, kept, r.Truncated)
	if te != nil {
		return fail(te)
	}
	x.success(summary, &DataPayload{RefID: out.ID, Count: out.Count()})
	return receiptOutput(out, summary), nil
}

// ---- observers: describe, peek, inspect, read_ocr ----

// DescribeOutput is what describe answers.
type DescribeOutput struct {
	RefID  string           `json:"ref_id,omitempty"`
	Facets *Facets          `json:"facets,omitempty"`
	Error  *agent.ToolError `json:"error,omitempty"`
}

func describe(d *runDeps, _ context.Context, in *DescribeInput) (*DescribeOutput, error) {
	x := d.begin("describe")
	r, te := d.resolve(in.RefID)
	if te != nil {
		x.fail(te)
		return &DescribeOutput{Error: te}, nil
	}
	f, err := facetsOf(r.Count(), func() (agentcompose.FacetRead, error) {
		return read(d, agentcompose.Facets(d.scope(), r.AssetIDs))
	})
	if err != nil {
		te = agent.InternalError("facet aggregation")
		x.fail(te)
		d.readFailed("describe", err)
		return &DescribeOutput{Error: te}, nil
	}
	x.success(fmt.Sprintf("Described %s (%d assets)", r.ID, r.Count()), &DataPayload{RefID: r.ID, Count: r.Count()})
	return &DescribeOutput{RefID: r.ID, Facets: &f}, nil
}

const (
	maxPeekRows        = 10
	maxPeekPeople      = 3
	maxInspectRefCount = 3
)

// PeekOutput is what peek answers.
type PeekOutput struct {
	RefID string           `json:"ref_id,omitempty"`
	Lines []string         `json:"lines,omitempty"`
	Error *agent.ToolError `json:"error,omitempty"`
}

func peek(d *runDeps, _ context.Context, in *PeekInput) (*PeekOutput, error) {
	x := d.begin("peek")
	fail := func(te *agent.ToolError) (*PeekOutput, error) {
		x.fail(te)
		return &PeekOutput{Error: te}, nil
	}
	r, te := d.resolve(in.RefID)
	if te != nil {
		return fail(te)
	}
	n := in.N
	if n <= 0 {
		n = 5
	}
	page := r.Slice(0, min(n, maxPeekRows))
	if len(page) == 0 {
		return fail(agent.EmptySet(r.ID))
	}
	rows, err := read(d, agentcompose.PeekAssets(d.scope(), page))
	if err != nil {
		return fail(agent.InternalError("peek query"))
	}
	byID := make(map[id.ID]string, len(rows))
	for _, row := range rows {
		byID[row.Asset] = peekLine(row)
	}
	lines := make([]string, 0, len(page))
	for _, a := range page {
		if line, ok := byID[a]; ok {
			lines = append(lines, line)
		}
	}
	x.success(fmt.Sprintf("Peeked %d of %d assets", len(lines), r.Count()), &DataPayload{RefID: r.ID, Count: r.Count()})
	return &PeekOutput{RefID: r.ID, Lines: lines}, nil
}

// peekLine is one peek row (peek.go).
func peekLine(row agentcompose.Peek) string {
	var parts []string
	if !row.CapturedAt.IsZero() {
		parts = append(parts, row.CapturedAt.UTC().Format("2006-01-02"))
	}
	if row.Filename != "" {
		parts = append(parts, agent.SanitizeUserText(row.Filename, agent.MaxPeekFieldLen))
	}
	parts = append(parts, strings.ToLower(row.Type))
	if row.Rating != nil && *row.Rating > 0 {
		parts = append(parts, fmt.Sprintf("%d★", *row.Rating))
	}
	if row.Liked {
		parts = append(parts, "liked")
	}
	if row.Place != "" {
		parts = append(parts, "@"+agent.SanitizeUserText(row.Place, agent.MaxFacetValueLen))
	}
	var names []string
	_ = json.Unmarshal([]byte(row.People), &names) // the old sqliteStringSlice: undecodable is none
	if people := peekPeople(names); people != "" {
		parts = append(parts, people)
	}
	return strings.Join(parts, " · ")
}

func peekPeople(names []string) string {
	if len(names) == 0 {
		return ""
	}
	cleaned := make([]string, 0, maxPeekPeople)
	for _, n := range names {
		if n = agent.SanitizeUserText(n, agent.MaxFacetValueLen); n == "" {
			continue
		}
		cleaned = append(cleaned, n)
		if len(cleaned) == maxPeekPeople {
			break
		}
	}
	if len(cleaned) == 0 {
		return ""
	}
	out := "with " + strings.Join(cleaned, ", ")
	if len(names) > len(cleaned) {
		out += " +"
	}
	return out
}

// InspectOutput is what inspect answers.
type InspectOutput struct {
	RefID string           `json:"ref_id,omitempty"`
	Lines []string         `json:"lines,omitempty"`
	Error *agent.ToolError `json:"error,omitempty"`
}

func inspect(d *runDeps, _ context.Context, in *InspectInput) (*InspectOutput, error) {
	x := d.begin("inspect")
	fail := func(te *agent.ToolError) (*InspectOutput, error) {
		x.fail(te)
		return &InspectOutput{Error: te}, nil
	}
	r, te := d.resolve(in.RefID)
	if te != nil {
		return fail(te)
	}
	if r.Count() == 0 {
		return fail(agent.EmptySet(r.ID))
	}
	if r.Count() > maxInspectRefCount {
		return fail(agent.InvalidArgument(fmt.Sprintf("inspect supports at most %d assets; this ref has %d — use describe instead", maxInspectRefCount, r.Count())))
	}
	rows, err := read(d, agentcompose.InspectAssets(d.scope(), r.AssetIDs))
	if err != nil {
		return fail(agent.InternalError("inspect query"))
	}
	byID := make(map[id.ID]string, len(rows))
	for _, row := range rows {
		byID[row.Asset] = inspectLine(row.Type, []byte(row.Metadata))
	}
	lines := make([]string, 0, len(r.AssetIDs))
	for _, a := range r.AssetIDs {
		if line, ok := byID[a]; ok && line != "" {
			lines = append(lines, line)
		}
	}
	x.success(fmt.Sprintf("Inspected %d assets", len(lines)), &DataPayload{RefID: r.ID, Count: r.Count()})
	return &InspectOutput{RefID: r.ID, Lines: lines}, nil
}

// photoExif is the part of the stored photo metadata inspect shows, with the
// old assetmeta.PhotoSpecificMetadata's field types.
type photoExif struct {
	CameraModel  string  `json:"camera_model,omitempty"`
	LensModel    string  `json:"lens_model,omitempty"`
	ExposureTime string  `json:"exposure_time,omitempty"`
	FNumber      float32 `json:"f_number,omitempty"`
	FocalLength  float32 `json:"focal_length,omitempty"`
	IsoSpeed     int     `json:"iso_speed,omitempty"`
}

// inspectLine is formatInspectLine (inspect.go).
func inspectLine(assetType string, metadata []byte) string {
	if len(metadata) == 0 {
		return strings.ToLower(assetType)
	}
	parts := []string{strings.ToLower(assetType)}
	if strings.ToUpper(assetType) == "PHOTO" {
		var m photoExif
		if json.Unmarshal(metadata, &m) == nil {
			if m.CameraModel != "" {
				parts = append(parts, "camera="+agent.SanitizeUserText(m.CameraModel, agent.MaxPeekFieldLen))
			}
			if m.LensModel != "" {
				parts = append(parts, "lens="+agent.SanitizeUserText(m.LensModel, agent.MaxPeekFieldLen))
			}
			if m.FocalLength > 0 {
				parts = append(parts, fmt.Sprintf("focal=%.0fmm", m.FocalLength))
			}
			if m.FNumber > 0 {
				parts = append(parts, fmt.Sprintf("f/%g", m.FNumber))
			}
			if m.ExposureTime != "" {
				parts = append(parts, "shutter="+agent.SanitizeUserText(m.ExposureTime, agent.MaxPeekFieldLen))
			}
			if m.IsoSpeed > 0 {
				parts = append(parts, fmt.Sprintf("ISO %d", m.IsoSpeed))
			}
		}
	} else {
		var raw map[string]any
		if json.Unmarshal(metadata, &raw) == nil {
			if v, ok := raw["camera_model"].(string); ok && v != "" {
				parts = append(parts, "camera="+agent.SanitizeUserText(v, agent.MaxPeekFieldLen))
			}
		}
	}
	return strings.Join(parts, " · ")
}

// ReadOCROutput is what read_ocr answers.
type ReadOCROutput struct {
	RefID     string              `json:"ref_id,omitempty"`
	Documents []agent.OCRDocument `json:"documents,omitempty"`
	Error     *agent.ToolError    `json:"error,omitempty"`
}

func readOCR(d *runDeps, _ context.Context, in *ReadOCRInput) (*ReadOCROutput, error) {
	x := d.begin("read_ocr")
	r, te := d.resolve(in.RefID)
	if te == nil {
		te = agent.CheckOCRRef(r.ID, r.Count())
	}
	if te != nil {
		x.fail(te)
		return &ReadOCROutput{Error: te}, nil
	}
	rows, err := read(d, agentcompose.ReadOCRDocuments(d.scope(), r.AssetIDs))
	if err != nil {
		te = agent.InternalError("read OCR query")
		x.fail(te)
		d.readFailed("read_ocr", err)
		return &ReadOCROutput{Error: te}, nil
	}
	docs := agent.OCRProjection(r.AssetIDs, rows)
	available := 0
	for _, doc := range docs {
		if doc.Status == agent.OCRAvailable {
			available++
		}
	}
	x.success(fmt.Sprintf("Read stored OCR for %d of %d assets", available, len(docs)), &DataPayload{RefID: r.ID, Count: r.Count()})
	return &ReadOCROutput{RefID: r.ID, Documents: docs}, nil
}

// ---- music ----

// searchMusicRows is the old SearchMusic (core/music.go:70-102): the limits,
// the block, its first 2000 rows, the scope's order, then the selection.
func searchMusicRows(d *runDeps, in MusicSearch, scope []id.ID) ([]agentcompose.MusicTrack, bool, error) {
	if in.MinRating < 0 || in.MinRating > 5 || in.DurationBudgetSeconds < 0 || in.Limit < 0 || in.Limit > agent.MaxMusicSelection {
		return nil, false, fmt.Errorf("%w: invalid music limits", agent.ErrInvalid)
	}
	rows, err := read(d, agentcompose.SearchMusic(d.scope(), agentcompose.MusicFilter{Query: in.Query, Artist: in.Artist,
		ExcludeArtist: in.ExcludeArtist, Genre: in.Genre, LikedOnly: in.LikedOnly, MinRating: in.MinRating,
		MissingCover: in.MissingCover, MissingLyrics: in.MissingLyrics}, scope))
	if err != nil {
		return nil, false, err
	}
	truncated := len(rows) > 2000
	if truncated {
		rows = rows[:2000]
	}
	if scope != nil {
		byID := make(map[id.ID]agentcompose.MusicTrack, len(rows))
		for _, t := range rows {
			byID[t.ID] = t
		}
		rows = nil
		for _, a := range scope {
			if t, ok := byID[a]; ok {
				rows = append(rows, t)
			}
		}
	}
	selected, limited := selectMusic(rows, in)
	return selected, truncated || limited, nil
}

// selectMusic is the old selectMusic: artists round-robin when asked, then
// the limit (30 by default) and the duration budget.
func selectMusic(rows []agentcompose.MusicTrack, in MusicSearch) ([]agentcompose.MusicTrack, bool) {
	if in.DiverseArtists {
		groups := map[string][]agentcompose.MusicTrack{}
		var artists []string
		for _, t := range rows {
			k := strings.ToLower(strings.TrimSpace(t.ArtistName))
			if _, ok := groups[k]; !ok {
				artists = append(artists, k)
			}
			groups[k] = append(groups[k], t)
		}
		ordered := make([]agentcompose.MusicTrack, 0, len(rows))
		for len(ordered) < len(rows) {
			for _, a := range artists {
				if len(groups[a]) > 0 {
					ordered = append(ordered, groups[a][0])
					groups[a] = groups[a][1:]
				}
			}
		}
		rows = ordered
	}
	limit := in.Limit
	if limit == 0 {
		limit = 30
	}
	out := make([]agentcompose.MusicTrack, 0, min(limit, len(rows)))
	total := 0.0
	for _, t := range rows {
		if len(out) >= limit {
			break
		}
		if in.DurationBudgetSeconds > 0 {
			if t.Duration == nil || *t.Duration <= 0 || total+*t.Duration > in.DurationBudgetSeconds {
				continue
			}
			total += *t.Duration
		}
		out = append(out, t)
	}
	return out, len(out) < len(rows)
}

func searchMusic(d *runDeps, _ context.Context, in *MusicSearch) (*RefToolOutput, error) {
	var scope []id.ID
	if in.RefID != "" {
		r, te := d.resolve(in.RefID)
		if te != nil {
			d.refused("search_music", te)
			return &RefToolOutput{Error: te}, nil
		}
		scope = append([]id.ID{}, r.AssetIDs...)
	}
	rows, truncated, err := searchMusicRows(d, *in, scope)
	if err != nil {
		d.readFailed("search_music", err)
		return &RefToolOutput{Error: agent.InvalidArgument("music search failed; check limits and selection")}, nil
	}
	ids := make([]id.ID, len(rows))
	duration, unknown := 0.0, 0
	for i, t := range rows {
		ids[i] = t.ID
		if t.Duration != nil {
			duration += *t.Duration
		} else {
			unknown++
		}
	}
	summary := fmt.Sprintf("%d tracks; known duration %.0f seconds; %d unknown durations; bounded selection=%t", len(ids), duration, unknown, truncated)
	plan := agent.Plan{Op: "search_music", Payload: typed(in)}
	if in.RefID != "" {
		plan.Parents = []string{in.RefID}
	}
	r, te := d.createRef(plan, "Music", summary, ids, truncated)
	if te != nil {
		d.refused("search_music", te)
		return &RefToolOutput{Error: te}, nil
	}
	d.begin("search_music").success(summary, &DataPayload{RefID: r.ID, Count: r.Count()})
	return receiptOutput(r, summary), nil
}

func showMusic(d *runDeps, _ context.Context, in *ShowInput) (*ShowOutput, error) {
	r, te := d.resolve(in.RefID)
	if te != nil {
		d.refused("show_music", te)
		return &ShowOutput{Error: te}, nil
	}
	if _, err := read(d, agentcompose.MusicTracks(d.scope(), r.AssetIDs)); err != nil {
		d.readFailed("show_music", err)
		return &ShowOutput{Error: agent.InvalidArgument("selection must contain at most 100 live music tracks")}, nil
	}
	return showWidget(d, "show_music", r.ID, in.Title, "music_tracks"), nil
}

func lookupMusicPlaylists(d *runDeps, _ context.Context, in *LookupAlbumsInput) (*map[string]any, error) {
	rows, err := read(d, agentcompose.LookupMusicPlaylists(d.scope(), in.TitleQuery))
	if err != nil {
		out := map[string]any{"error": agent.InternalError("playlist lookup")}
		d.readFailed("lookup_music_playlists", err)
		return &out, nil
	}
	results := make([]map[string]any, 0, len(rows))
	for _, p := range rows {
		results = append(results, map[string]any{"playlist_id": p.Playlist.String(),
			"title": agent.SanitizeUserText(p.Title, agent.MaxFacetValueLen), "revision": p.Revision})
	}
	out := map[string]any{"playlists": results}
	return &out, nil
}
