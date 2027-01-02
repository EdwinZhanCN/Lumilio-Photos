// Package http is the HTTP edge of the browse unit: the eleven operations of the
// gallery (list, timeline, featured, liked, rated, types, filter options, tag
// summaries, folders, a folder's summary and map points) and the five of the
// library statistics, registered through huma as the old server registered
// them (DESIGN 9.1, amendment 483; legacy:
// server/internal/api/assetbrowse/browse.go, server/internal/api/assets/stats.go).
// huma has already checked the parameters, the gates of gates.tsv and the
// bodies it checks (the list's and the timeline's are skip-validate-body.tsv's:
// decoded, not checked); a handler maps what it is given to the operations of
// internal/browse/ops and the answers to the contract's DTOs. Every operation
// is Read (DESIGN 9.3).
package http

import (
	"encoding/json"
	nethttp "net/http"
	"reflect"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/ops"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
)

// Reads is what the Read operations ask. Its production value is
// *ops.Service, which holds no writer and satisfies the field rule (DESIGN 9.3:
// browse hands its service as the read value and declares no ops.Reads).
type Reads interface {
	List(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request) (ops.ListResult, error)
	Timeline(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, req browse.Request) (browse.Timeline, error)
	Featured(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, in ops.FeaturedInput, now time.Time) (ops.Featured, error)
	Rated(r *catalog.Reader, dl wait.Deadline, who asset.Caller, sc owner.Scope, rating int64, limit, offset int) ([]assetstore.Asset, error)
	Liked(r *catalog.Reader, dl wait.Deadline, who asset.Caller, sc owner.Scope, limit, offset int) ([]assetstore.Asset, error)
	MapPoints(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.MapQuery) (store.MapPage, error)
	TagSummaries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.TagQuery) ([]store.TagSummary, error)
	Folders(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, parent string) (string, []store.Folder, error)
	FolderSummary(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository, path string) (store.Folder, error)
	FilterOptions(r *catalog.Reader, dl wait.Deadline, sc owner.Scope) (store.FilterOptions, error)

	FocalLengths(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]store.FocalLength, error)
	CameraLenses(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, limit int64) ([]store.CameraLens, error)
	TimeDistribution(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string, monthly bool) ([]store.TimeBucket, error)
	DailyActivity(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, in browse.HeatmapInput, repository string, now time.Time) ([]store.DayActivity, error)
	AvailableYears(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, repository *string) ([]browse.YearCount, error)
}

var _ Reads = (*ops.Service)(nil)

func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func documented(status int, description string) httpapi.Problem {
	return httpapi.Problem{Status: status, Description: description}
}

var (
	assetsTags = []string{"assets"}
	statsTags  = []string{"stats"}

	// The browse operations' documented refusals (legacy: assetbrowse/browse.go:46-49).
	invalid  = documented(nethttp.StatusBadRequest, "Invalid request parameters")
	internal = documented(nethttp.StatusInternalServerError, "Internal server error")
	// The account-only collections' (legacy: assetbrowse/browse.go:341-345).
	accountProblems = []httpapi.Problem{
		documented(nethttp.StatusBadRequest, "Bad request"),
		documented(nethttp.StatusUnauthorized, "Authentication required"),
		internal,
	}
	// The statistics' (legacy: api/assets/stats.go:65-68).
	statsProblems = []httpapi.Problem{
		documented(nethttp.StatusBadRequest, nethttp.StatusText(nethttp.StatusBadRequest)),
		documented(nethttp.StatusInternalServerError, nethttp.StatusText(nethttp.StatusInternalServerError)),
	}
)

// Register adds the sixteen operations to api in the old registration order
// (legacy: assetbrowse/browse.go:94-176 registerQueries, :295-404
// registerCollections, :454-559 registerMetadata; api/assets/stats.go:61-218
// registerStats). Their gate is gates.tsv's: Initialized, then OptionalAuth.
func Register(api *httpapi.API, reads Reads) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/list",
		Summary:     "Query assets (unified endpoint)",
		Description: "Unified endpoint for listing, filtering, and searching assets. Replaces separate /filter and /search endpoints. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Assets queried successfully",
		Problems: []httpapi.Problem{
			invalid,
			documented(nethttp.StatusServiceUnavailable, "Image Semantic Analysis unavailable"),
			internal,
		},
	}, read(reads, list))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/assets/timeline",
		Summary:     "Query asset timeline buckets",
		Description: "Returns monthly asset counts and browse-list offsets for the active filter, sort order, stack mode, and viewer timezone.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Timeline buckets retrieved successfully",
		Problems:    []httpapi.Problem{invalid, internal},
	}, read(reads, timeline))

	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/featured",
		Summary:     "Get featured photos",
		Description: "Select a small set of featured photos using deterministic weighted sampling (A-ES) with diversity constraints.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Featured photos selected successfully",
		Problems:    []httpapi.Problem{invalid, internal},
	}, read(reads, featured))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/map-points",
		Summary:     "Get photo map points",
		Description: "Return the located active photos, newest first, one page at a time, optionally inside a viewport.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Map points retrieved successfully",
		Problems:    []httpapi.Problem{invalid, internal},
	}, read(reads, mapPoints))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/rating/{rating}",
		Summary:     "Get assets by rating",
		Description: "Get assets with a specific rating (0-5)",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Assets retrieved successfully",
		Problems:    accountProblems,
	}, read(reads, rated))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/liked",
		Summary:     "Get liked assets",
		Description: "Get all assets that have been liked/favorited",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Liked assets retrieved successfully",
		Problems:    accountProblems,
	}, read(reads, liked))

	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/types",
		Summary:     "Get supported asset types",
		Description: "Retrieve a list of all supported asset types in the system.",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Asset types retrieved successfully",
	}, read(reads, types))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/filter-options",
		Summary:     "Get filter options",
		Description: "Get available camera models and lenses for filter dropdowns",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Filter options retrieved successfully",
		Problems:    []httpapi.Problem{internal},
	}, read(reads, filterOptions))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/tag-summaries",
		Summary:     "List tag summaries",
		Description: "List manual and AI/system tags with usage counts and covers, for the Tags collection view",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Tag summaries retrieved successfully",
		Problems:    []httpapi.Problem{invalid, internal},
	}, read(reads, tagSummaries))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/folders",
		Summary:     "List folder summaries",
		Description: "List immediate child folders of a repository-relative path, with recursive asset counts and covers, for the Folders collection view",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Folder summaries retrieved successfully",
		Problems:    []httpapi.Problem{invalid, internal},
	}, read(reads, folders))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/assets/folders/summary",
		Summary:     "Get one folder summary",
		Description: "Get recursive asset counts, date range, and cover for one repository-relative folder path, for the Folder detail header",
		Tags:        assetsTags,
		Access:      httpapi.Read,
		Success:     "Folder summary retrieved successfully",
		Problems:    []httpapi.Problem{invalid, internal},
	}, read(reads, folderSummary))

	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/stats/focal-length",
		Summary:     "Get focal length distribution",
		Description: "Get distribution of commonly used focal lengths",
		Tags:        statsTags,
		Access:      httpapi.Read,
		Problems:    statsProblems,
	}, read(reads, focalLength))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/stats/camera-lens",
		Summary:     "Get camera lens combination stats",
		Description: "Get top N camera+lens combinations",
		Tags:        statsTags,
		Access:      httpapi.Read,
		Problems:    statsProblems,
	}, read(reads, cameraLens))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/stats/time-distribution",
		Summary:     "Get time distribution",
		Description: "Get shooting time distribution by hour or month",
		Tags:        statsTags,
		Access:      httpapi.Read,
		Problems:    statsProblems,
	}, read(reads, timeDistribution))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/stats/daily-activity",
		Summary:     "Get daily activity heatmap",
		Description: "Get daily shooting activity heatmap data for a calendar year or custom date range.",
		Tags:        statsTags,
		Access:      httpapi.Read,
		Problems:    statsProblems,
	}, read(reads, dailyActivity))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodGet,
		Path:        "/api/v1/stats/available-years",
		Summary:     "Get available years",
		Description: "Get list of years that have photo data",
		Tags:        statsTags,
		Access:      httpapi.Read,
		Problems:    statsProblems,
	}, read(reads, availableYears))
}

// ---- inputs and outputs (legacy: assetbrowse/browse.go:59-92, :178-293,
// :406-443; api/assets/stats.go:15-59, assets.go:948-951).

// RepositoryFilter optionally scopes a read to one repository (legacy:
// assetbrowse/browse.go:59-62, api/assets/assets.go:948-951 RepositoryScope).
type RepositoryFilter struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
}

type queryInput struct {
	Body dto.AssetQueryRequestDTO
}

type queryOutput struct {
	Body dto.QueryAssetsResponseDTO
}

type timelineInput struct {
	Body AssetTimelineRequestDTO
}

type timelineOutput struct {
	Body AssetTimelineResponseDTO
}

type featuredInput struct {
	Count          int    `query:"count" default:"8" minimum:"1" maximum:"24" doc:"Number of featured photos to return"`
	CandidateLimit int    `query:"candidate_limit" default:"240" minimum:"16" maximum:"1000" doc:"Max candidate photos considered before selection"`
	Days           int    `query:"days" default:"3650" minimum:"0" maximum:"36500" doc:"Only consider photos from the last N days (0 disables date cutoff)"`
	Seed           string `query:"seed" doc:"Deterministic seed (default: current UTC date YYYY-MM-DD)"`
	RepositoryFilter
}

type featuredOutput struct {
	Body FeaturedAssetsResponseDTO
}

// OptionalFloat is a query parameter that may be absent; an empty value is
// absent too (legacy: assetbrowse/browse.go:249-279).
type OptionalFloat struct {
	Value float64
	IsSet bool
}

// Schema documents the parameter as a number.
func (OptionalFloat) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeNumber, Format: "double"}
}

// Receiver is the value huma parses the parameter into.
func (o *OptionalFloat) Receiver() reflect.Value {
	return reflect.ValueOf(o).Elem().Field(0)
}

// OnParamSet records whether the request carried the parameter.
func (o *OptionalFloat) OnParamSet(isSet bool, _ any) {
	o.IsSet = isSet
}

func (o OptionalFloat) pointer() *float64 {
	if !o.IsSet {
		return nil
	}
	value := o.Value
	return &value
}

type mapPointsInput struct {
	Limit  int `query:"limit" default:"1000" minimum:"1" maximum:"5000" doc:"Page size (1-5000)"`
	Offset int `query:"offset" default:"0" minimum:"0" maximum:"10000000" doc:"Page offset"`
	RepositoryFilter
	South OptionalFloat `query:"south" doc:"Viewport south latitude (-90 to 90); the four bounds are given together or not at all"`
	North OptionalFloat `query:"north" doc:"Viewport north latitude (-90 to 90)"`
	West  OptionalFloat `query:"west" doc:"Viewport west longitude (-180 to 180)"`
	East  OptionalFloat `query:"east" doc:"Viewport east longitude (-180 to 180); west greater than east crosses the antimeridian"`
}

type mapPointsOutput struct {
	Body AssetMapPointListResponseDTO
}

// PageInput is the page of the rated and liked collections (legacy:
// assetbrowse/browse.go:306-323).
type PageInput struct {
	Limit  int `query:"limit" default:"20" doc:"Number of assets to return; not above zero is 20"`
	Offset int `query:"offset" default:"0" doc:"Number of assets to skip; negative is 0"`
}

type ratingInput struct {
	Rating int `path:"rating" minimum:"0" maximum:"5" doc:"Rating (0-5)"`
	PageInput
}

type assetListOutput struct {
	Body AssetListResponseDTO
}

type typesOutput struct {
	Body AssetTypesResponseDTO
}

type optionsOutput struct {
	Body OptionsResponseDTO
}

type tagSummariesInput struct {
	RepositoryFilter
	Source string `query:"source" doc:"Optional tag source filter (e.g. manual, zeroshot)"`
	Query  string `query:"q" doc:"Search query (substring match on tag name)"`
	Limit  int    `query:"limit" default:"50" minimum:"1" maximum:"500" doc:"Max results"`
	Offset int    `query:"offset" default:"0" minimum:"0" maximum:"10000000" doc:"Result offset"`
}

type tagSummariesOutput struct {
	Body TagSummaryListResponseDTO
}

type foldersInput struct {
	RepositoryFilter
	Path string `query:"path" doc:"Repository-relative parent folder path (empty for root)"`
}

type foldersOutput struct {
	Body FolderListResponseDTO
}

type folderSummaryInput struct {
	RepositoryID string `query:"repository_id" required:"true" format:"uuid" doc:"Repository UUID"`
	Path         string `query:"path" doc:"Repository-relative folder path (empty for root)"`
}

type folderSummaryOutput struct {
	Body FolderSummaryDTO
}

type focalLengthOutput struct {
	Body FocalLengthDistributionResponse
}

type cameraLensInput struct {
	Limit int32 `query:"limit" default:"20" minimum:"1" doc:"Number of results to return"`
	RepositoryFilter
}

type cameraLensOutput struct {
	Body CameraLensStatsResponse
}

type timeDistributionInput struct {
	Type string `query:"type" default:"hourly" enum:"hourly,monthly" doc:"Distribution type: hourly or monthly"`
	RepositoryFilter
}

type timeDistributionOutput struct {
	Body TimeDistributionResponse
}

type dailyActivityInput struct {
	Year      int    `query:"year" minimum:"1900" maximum:"2200" doc:"Calendar year (e.g. 2024)"`
	StartDate string `query:"start_date" doc:"Start date in YYYY-MM-DD (must be used with end_date)"`
	EndDate   string `query:"end_date" doc:"End date in YYYY-MM-DD, inclusive (must be used with start_date)"`
	Days      int    `query:"days" minimum:"1" maximum:"36500" doc:"Deprecated fallback: number of days to look back (used only when year/start_date/end_date are absent)"`
	RepositoryFilter
}

type heatmapOutput struct {
	Body HeatmapResponse
}

type availableYearsOutput struct {
	Body AvailableYearsResponse
}

// ---- scopes

func callerOf(c *httpapi.Call) asset.Caller {
	if c.Principal == nil {
		return asset.Caller{}
	}
	return asset.Caller{Signed: true, User: c.Principal.User, Admin: c.Principal.IsAdmin()}
}

// eventOf is the Event the request filters by, "" for none.
func eventOf(f dto.AssetFilterDTO) string {
	if f.EventID == nil {
		return ""
	}
	return *f.EventID
}

// listScope is the scope of the list and the timeline for p, the signed-in
// caller RequirePrincipal answered (amendments 465, 567): an Event-filtered
// query is read in the caller's own Assets, an administrator's included
// (legacy: assetquery.ScopeToOwner, browse.go:59-69); any other request in
// p.Scope(), the scope the gate put in the ReadScope (one user's for a user,
// everyone's for an administrator). It takes the Principal, not the Call, so
// it cannot be reached with nobody.
func listScope(p httpapi.Principal, eventID string) owner.Scope {
	if strings.TrimSpace(eventID) != "" {
		return owner.Of(p.User)
	}
	return p.Scope()
}

// ---- answers

func optID(v id.ID) *string {
	if v.IsZero() {
		return nil
	}
	s := v.String()
	return &s
}

func optIDPtr(v *id.ID) *string {
	if v == nil {
		return nil
	}
	return optID(*v)
}

func narrow32(v *int64) *int32 {
	if v == nil {
		return nil
	}
	n := int32(*v)
	return &n
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	v := t.UTC()
	return &v
}

// The three states of an Asset's processing as the product shows it (legacy:
// assetquery.ToAssetStatusDTO).
const (
	stateProcessing = "processing"
	stateCompleted  = "completed"
	stateFailed     = "failed"
)

// statusState reads the catalog's status column: any value it cannot read as
// one of the three states counts as processing, so a tile keeps waiting rather
// than showing a failure the catalog never recorded.
func statusState(raw string) string {
	var stored struct {
		State string `json:"state"`
	}
	if raw == "" || json.Unmarshal([]byte(raw), &stored) != nil {
		return stateProcessing
	}
	switch stored.State {
	case stateCompleted, stateFailed, stateProcessing:
		return stored.State
	}
	return stateProcessing
}

// assetDTO is the old ToAssetDTO (legacy: api/assetquery/types.go:106-154):
// the file size, the hash, the predictions and the stack are left out (the
// stack of a media item is the media item's), and a stored metadata of none
// is null.
func assetDTO(a assetstore.Asset) dto.AssetDTO {
	ownerID := int32(a.Owner)
	d := dto.AssetDTO{
		AssetID: a.ID.String(), OwnerID: &ownerID, ContentID: a.ContentID.String(), Type: string(a.Type),
		OriginalFilename: a.OriginalFilename, MimeType: a.MimeType, Width: narrow32(a.Width), Height: narrow32(a.Height), Duration: a.Duration,
		UploadTime: a.UploadTime.UTC(), GPSLatitude: a.GPSLatitude, GPSLongitude: a.GPSLongitude, Rating: narrow32(a.Rating),
		LifecycleState: string(a.Lifecycle), Status: dto.AssetStatusDTO{State: statusState(a.Status)},
		Colors: dto.ColorsOf(a.Colors),
	}
	if a.TakenTime != nil {
		t := a.TakenTime.UTC()
		d.TakenTime = &t
	}
	if a.CaptureOffsetMinutes != nil {
		v := int16(*a.CaptureOffsetMinutes)
		d.CaptureOffsetMinutes = &v
	}
	liked := a.Liked
	d.Liked = &liked
	if a.SpecificMetadata != "" {
		d.Metadata = json.RawMessage(a.SpecificMetadata)
	}
	return d
}

func assetDTOs(rows []assetstore.Asset) httpapi.List[dto.AssetDTO] {
	out := make(httpapi.List[dto.AssetDTO], 0, len(rows))
	for _, r := range rows {
		out = append(out, assetDTO(r))
	}
	return out
}

func mediaItemDTO(m store.MediaItem) dto.BrowseMediaItemDTO {
	d := dto.BrowseMediaItemDTO{
		MediaItemID: m.ID.String(), MediaKind: m.Kind, PrimaryAsset: assetDTO(m.Primary),
		Composition: dto.MediaCompositionDTO{ComponentCount: int(m.ComponentCount), HasRAW: m.HasRAW, HasJPEG: m.HasJPEG, HasEdited: m.HasEdited, HasLiveMotion: m.HasLiveMotion},
	}
	if !m.Stack.IsZero() {
		d.Stack = &dto.StackPreviewDTO{StackID: m.Stack.String(), StackKind: m.StackKind}
	}
	return d
}

func members(ms []store.StackMember) httpapi.List[dto.BrowseStackMemberDTO] {
	out := make(httpapi.List[dto.BrowseStackMemberDTO], 0, len(ms))
	for _, m := range ms {
		out = append(out, dto.BrowseStackMemberDTO{MediaItemID: m.MediaItem.String(), PrimaryAssetID: m.PrimaryAsset.String()})
	}
	return out
}

// itemDTOs converts the rows: a collapsed stack with its cover and members, or
// one media item. A row with neither is dropped.
func itemDTOs(items []store.Item) httpapi.List[dto.BrowseItemDTO] {
	out := make(httpapi.List[dto.BrowseItemDTO], 0, len(items))
	for _, it := range items {
		switch {
		case it.Stack != nil:
			s := it.Stack
			cover := mediaItemDTO(s.Cover)
			size := len(s.Members)
			cover.Stack = &dto.StackPreviewDTO{StackID: s.ID.String(), StackKind: s.Kind, StackCover: true, StackSize: &size}
			out = append(out, dto.BrowseItemDTO{
				Type: "stack", ID: "stack:" + s.ID.String(),
				Stack: &dto.BrowseStackDTO{StackID: s.ID.String(), StackKind: s.Kind, Cover: cover, Members: members(s.Members), MatchedMembers: members(s.Matched)},
			})
		case it.Media != nil:
			m := mediaItemDTO(*it.Media)
			out = append(out, dto.BrowseItemDTO{Type: "media_item", ID: "media:" + it.Media.ID.String(), MediaItem: &m})
		}
	}
	return out
}

func int64p[T ~int | ~int32](v *T) *int64 {
	if v == nil {
		return nil
	}
	n := int64(*v)
	return &n
}

// filterOf is the model's form of the decoded filter.
func filterOf(f dto.AssetFilterDTO) browse.Filter {
	out := browse.Filter{
		RepositoryID: f.RepositoryID, EventID: f.EventID, AlbumID: int64p(f.AlbumID), Type: f.Type, Types: f.Types,
		OwnerID: int64p(f.OwnerID), Rating: int64p(f.Rating), Liked: f.Liked, LifecycleState: f.LifecycleState,
		CameraModel: f.CameraModel, Lens: f.Lens, PlaceKey: f.PlaceKey, RegionID: f.RegionID, TagName: f.TagName, TagSource: f.TagSource,
		TagNames: f.TagNames, PersonID: int64p(f.PersonID), FolderPath: f.FolderPath, FolderRecursive: f.FolderRecursive,
	}
	if f.MediaItem != nil {
		out.Composition = f.MediaItem.Composition
	}
	if f.Stack != nil {
		out.StackMembership, out.StackKinds = f.Stack.Membership, f.Stack.Kinds
	}
	if f.Filename != nil {
		out.Filename = &browse.Filename{Value: f.Filename.Value, Operator: f.Filename.Operator}
	}
	if f.Date != nil {
		out.Date = &browse.DateRange{From: f.Date.From, To: f.Date.To, FromDateOnly: f.Date.FromDateOnly, ToDateOnly: f.Date.ToDateOnly}
	}
	if f.Location != nil {
		out.Location = &browse.BBox{North: f.Location.North, South: f.Location.South, East: f.Location.East, West: f.Location.West}
	}
	return out
}

// ---- handlers

// list is POST /api/v1/assets/list (legacy: assetbrowse/browse.go:113-138):
// the pagination clamped, then the service's refusals in the old order.
func list(reads Reads, c *httpapi.Call, in *queryInput) (*queryOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	body := in.Body
	limit, offset := browse.NormalizePagination(body.Pagination.Limit, body.Pagination.Offset)
	res, err := reads.List(c.Read.Reader, c.Deadline(wait.ReadSnapshot), listScope(p, eventOf(body.Filter)), browse.Request{
		Query: body.Query, SearchType: body.SearchType, Filter: filterOf(body.Filter), SortBy: body.SortBy,
		ViewerTimezone: body.ViewerTimezone, StackMode: body.StackMode, Limit: limit, Offset: offset,
	})
	if err != nil {
		return nil, err
	}
	visible, mediaItems, files := int(res.Page.TotalVisible), int(res.Page.TotalMediaItems), int(res.Page.TotalFiles)
	return &queryOutput{Body: dto.QueryAssetsResponseDTO{
		Items: itemDTOs(res.Page.Items), TotalVisible: &visible, TotalMediaItems: &mediaItems, TotalFiles: &files,
		StackMode: res.StackMode, Limit: limit, Offset: offset,
	}}, nil
}

// timeline is POST /api/v1/assets/timeline (legacy: assetbrowse/browse.go:150-175).
func timeline(reads Reads, c *httpapi.Call, in *timelineInput) (*timelineOutput, error) {
	p, err := c.RequirePrincipal()
	if err != nil {
		return nil, err
	}
	body := in.Body
	tl, err := reads.Timeline(c.Read.Reader, c.Deadline(wait.ReadSnapshot), listScope(p, eventOf(body.Filter)), browse.Request{
		Query: body.Query, SearchType: body.SearchType, Filter: filterOf(body.Filter), SortBy: body.SortBy,
		ViewerTimezone: body.ViewerTimezone, StackMode: body.StackMode, Limit: 1,
	})
	if err != nil {
		return nil, err
	}
	out := AssetTimelineResponseDTO{Buckets: make(httpapi.List[AssetTimelineBucketDTO], 0, len(tl.Buckets)), TotalVisible: tl.TotalVisible}
	for _, b := range tl.Buckets {
		out.Buckets = append(out.Buckets, AssetTimelineBucketDTO{Month: b.Month, Count: b.Count, Offset: b.Offset})
	}
	return &timelineOutput{Body: out}, nil
}

// featured is GET /api/v1/assets/featured (legacy: assetbrowse/browse.go:335-379).
func featured(reads Reads, c *httpapi.Call, in *featuredInput) (*featuredOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	got, err := reads.Featured(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, ops.FeaturedInput{
		Count: in.Count, CandidateLimit: in.CandidateLimit, Days: in.Days, Seed: in.Seed, Repository: in.RepositoryID,
	}, c.Read.Clock.Now())
	if err != nil {
		return nil, err
	}
	assets := assetDTOs(got.Assets)
	return &featuredOutput{Body: FeaturedAssetsResponseDTO{
		Assets: assets, Count: len(assets), CandidateCount: got.CandidateCount, Seed: got.Seed,
		Strategy: browse.FeaturedStrategy, GeneratedAtTime: got.GeneratedAt,
	}}, nil
}

// mapPoints is GET /api/v1/assets/map-points (legacy: assetbrowse/browse.go:381-411):
// the viewport is checked by the service before it reads.
func mapPoints(reads Reads, c *httpapi.Call, in *mapPointsInput) (*mapPointsOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repository, err := ops.Repository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	q := store.MapQuery{
		Repository: repository, Limit: in.Limit, Offset: in.Offset,
		View: browse.Viewport{South: in.South.pointer(), North: in.North.pointer(), West: in.West.pointer(), East: in.East.pointer()},
	}
	page, err := reads.MapPoints(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, q)
	if err != nil {
		return nil, err
	}
	total := int(page.Total)
	out := AssetMapPointListResponseDTO{Points: make(httpapi.List[AssetMapPointDTO], 0, len(page.Points)), Total: &total, Limit: in.Limit, Offset: in.Offset}
	for _, p := range page.Points {
		out.Points = append(out.Points, AssetMapPointDTO{
			AssetID: p.Asset.String(), OriginalFilename: p.OriginalFilename, UploadTime: p.UploadTime.UTC(), TakenTime: utc(p.TakenTime),
			GPSLatitude: p.Latitude, GPSLongitude: p.Longitude, PlaceName: p.Place,
		})
	}
	return &mapPointsOutput{Body: out}, nil
}

// rated is GET /api/v1/assets/rating/{rating} (legacy: assetbrowse/browse.go:413-428):
// the page is clamped, then an anonymous caller is refused.
func rated(reads Reads, c *httpapi.Call, in *ratingInput) (*assetListOutput, error) {
	limit, offset := browse.ClampPage(in.Limit, in.Offset)
	rows, err := reads.Rated(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), c.Read.Scope, int64(in.Rating), limit, offset)
	if err != nil {
		return nil, err
	}
	return &assetListOutput{Body: AssetListResponseDTO{Assets: assetDTOs(rows), Limit: limit, Offset: offset}}, nil
}

// liked is GET /api/v1/assets/liked (legacy: assetbrowse/browse.go:430-452).
func liked(reads Reads, c *httpapi.Call, in *PageInput) (*assetListOutput, error) {
	limit, offset := browse.ClampPage(in.Limit, in.Offset)
	rows, err := reads.Liked(c.Read.Reader, c.Deadline(wait.ReadSnapshot), callerOf(c), c.Read.Scope, limit, offset)
	if err != nil {
		return nil, err
	}
	return &assetListOutput{Body: AssetListResponseDTO{Assets: assetDTOs(rows), Limit: limit, Offset: offset}}, nil
}

// types is GET /api/v1/assets/types (legacy: assetbrowse/browse.go:465-469).
func types(Reads, *httpapi.Call, *struct{}) (*typesOutput, error) {
	return &typesOutput{Body: AssetTypesResponseDTO{Types: httpapi.List[string]{string(asset.Photo), string(asset.Video), string(asset.Audio)}}}, nil
}

// filterOptions is GET /api/v1/assets/filter-options (legacy:
// assetbrowse/browse.go:480-492), read in the caller's scope: a user's own
// Assets, every owner's for an administrator (amendment 567; the old route read
// every owner's for every caller, questions B3).
func filterOptions(reads Reads, c *httpapi.Call, _ *struct{}) (*optionsOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	o, err := reads.FilterOptions(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope)
	if err != nil {
		return nil, err
	}
	return &optionsOutput{Body: OptionsResponseDTO{CameraModels: o.CameraModels, Lenses: o.Lenses}}, nil
}

// tagSummaries is GET /api/v1/assets/tag-summaries (legacy:
// assetbrowse/browse.go:503-523): the source and the text are trimmed by the
// service, and blank is none.
func tagSummaries(reads Reads, c *httpapi.Call, in *tagSummariesInput) (*tagSummariesOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repository, err := ops.Repository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	q := store.TagQuery{Repository: repository, Source: given(in.Source), Text: given(in.Query), Limit: in.Limit, Offset: in.Offset}
	tags, err := reads.TagSummaries(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, q)
	if err != nil {
		return nil, err
	}
	out := TagSummaryListResponseDTO{Tags: make(httpapi.List[TagSummaryDTO], 0, len(tags))}
	for _, t := range tags {
		out.Tags = append(out.Tags, TagSummaryDTO{
			TagID: int32(t.TagID), TagName: t.TagName, Source: t.Source, AssetCount: t.AssetCount, CoverAssetID: optIDPtr(t.Cover), LastUsedAt: utc(t.LastUsedAt),
		})
	}
	return &tagSummariesOutput{Body: out}, nil
}

// given is a query parameter's value, nil when it was absent or empty.
func given(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func folderDTO(f store.Folder) FolderSummaryDTO {
	return FolderSummaryDTO{
		RepositoryID: f.Repository.String(), RepositoryName: f.RepositoryName, FolderPath: f.Path, DisplayName: f.Name, Depth: f.Depth,
		AssetCount: f.AssetCount, PhotoCount: f.PhotoCount, VideoCount: f.VideoCount, AudioCount: f.AudioCount,
		DateStart: utc(f.DateStart), DateEnd: utc(f.DateEnd), CoverAssetID: optIDPtr(f.Cover),
	}
}

// folders is GET /api/v1/assets/folders (legacy: assetbrowse/browse.go:525-543).
func folders(reads Reads, c *httpapi.Call, in *foldersInput) (*foldersOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repository, err := ops.Repository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	parent, rows, err := reads.Folders(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, repository, in.Path)
	if err != nil {
		return nil, err
	}
	out := FolderListResponseDTO{Folders: make(httpapi.List[FolderSummaryDTO], 0, len(rows)), ParentPath: parent}
	for _, f := range rows {
		out.Folders = append(out.Folders, folderDTO(f))
	}
	return &foldersOutput{Body: out}, nil
}

// folderSummary is GET /api/v1/assets/folders/summary (legacy:
// assetbrowse/browse.go:545-558).
func folderSummary(reads Reads, c *httpapi.Call, in *folderSummaryInput) (*folderSummaryOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	f, err := reads.FolderSummary(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, in.RepositoryID, in.Path)
	if err != nil {
		return nil, err
	}
	return &folderSummaryOutput{Body: folderDTO(f)}, nil
}

// focalLength is GET /api/v1/stats/focal-length (legacy: api/assets/stats.go:79-96).
func focalLength(reads Reads, c *httpapi.Call, in *RepositoryFilter) (*focalLengthOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repository, err := ops.Repository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	rows, err := reads.FocalLengths(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, repository)
	if err != nil {
		return nil, err
	}
	out := FocalLengthDistributionResponse{Data: make(httpapi.List[FocalLengthBucket], 0, len(rows))}
	for _, r := range rows {
		out.Data = append(out.Data, FocalLengthBucket{FocalLength: r.Length, Count: r.Count})
		out.Total += r.Count
	}
	return &focalLengthOutput{Body: out}, nil
}

// cameraLens is GET /api/v1/stats/camera-lens (legacy: api/assets/stats.go:104-121).
func cameraLens(reads Reads, c *httpapi.Call, in *cameraLensInput) (*cameraLensOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repository, err := ops.Repository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	rows, err := reads.CameraLenses(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, repository, int64(in.Limit))
	if err != nil {
		return nil, err
	}
	out := CameraLensStatsResponse{Data: make(httpapi.List[CameraLensCombination], 0, len(rows))}
	for _, r := range rows {
		out.Data = append(out.Data, CameraLensCombination{CameraModel: r.Camera, LensModel: r.Lens, Count: r.Count})
		out.Total += r.Count
	}
	return &cameraLensOutput{Body: out}, nil
}

// timeDistribution is GET /api/v1/stats/time-distribution (legacy:
// api/assets/stats.go:129-149).
func timeDistribution(reads Reads, c *httpapi.Call, in *timeDistributionInput) (*timeDistributionOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repository, err := ops.Repository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	rows, err := reads.TimeDistribution(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, repository, in.Type == "monthly")
	if err != nil {
		return nil, err
	}
	out := TimeDistributionResponse{Data: make(httpapi.List[TimeBucket], 0, len(rows)), Type: in.Type}
	for _, r := range rows {
		out.Data = append(out.Data, TimeBucket{Label: r.Label, Value: r.Value, Count: r.Count})
	}
	return &timeDistributionOutput{Body: out}, nil
}

// dailyActivity is GET /api/v1/stats/daily-activity (legacy:
// api/assets/stats.go:159-179): the days are checked before the Repository.
func dailyActivity(reads Reads, c *httpapi.Call, in *dailyActivityInput) (*heatmapOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	rows, err := reads.DailyActivity(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope,
		browse.HeatmapInput{Year: in.Year, StartDate: in.StartDate, EndDate: in.EndDate, Days: in.Days}, in.RepositoryID, c.Read.Clock.Now())
	if err != nil {
		return nil, err
	}
	out := HeatmapResponse{Data: make(httpapi.List[HeatmapValue], 0, len(rows))}
	for _, r := range rows {
		out.Data = append(out.Data, HeatmapValue{Date: r.Date, Count: r.Count})
	}
	return &heatmapOutput{Body: out}, nil
}

// availableYears is GET /api/v1/stats/available-years (legacy:
// api/assets/stats.go:189-200).
func availableYears(reads Reads, c *httpapi.Call, in *RepositoryFilter) (*availableYearsOutput, error) {
	if _, err := c.RequirePrincipal(); err != nil {
		return nil, err
	}
	repository, err := ops.Repository(in.RepositoryID)
	if err != nil {
		return nil, err
	}
	years, err := reads.AvailableYears(c.Read.Reader, c.Deadline(wait.ReadSnapshot), c.Read.Scope, repository)
	if err != nil {
		return nil, err
	}
	out := AvailableYearsResponse{Years: make(httpapi.List[int], 0, len(years)), Counts: make(httpapi.List[YearCountDTO], 0, len(years))}
	for _, y := range years {
		out.Years = append(out.Years, y.Year)
		out.Counts = append(out.Counts, YearCountDTO{Year: y.Year, Count: y.Count})
	}
	return &availableYearsOutput{Body: out}, nil
}
