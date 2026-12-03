package assetbrowse

import (
	"context"
	"errors"
	"log"
	"net/http"
	"reflect"
	"strings"
	"time"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"
	"server/internal/search/indexing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the browse and search operations call.
type Deps struct {
	Assets assets.Service
}

// Register adds the browse and search operations to api. Every path is a
// literal under /assets, so a router that matches in registration order must
// see them before /assets/{id}.
func Register(api huma.API, deps Deps) {
	registerQueries(api, deps)
	registerSearch(api, deps)
	registerCollections(api, deps)
	registerMetadata(api, deps)
}

// The browse operations' guards: the setup gate and optional
// authentication; a signed-in non-administrator sees only their own Assets.
var browseGuards = []httpx.Guard{httpx.Initialized, httpx.OptionalAuth}

func documented(status int, description string) httpx.Problem {
	return httpx.Problem{Status: status, Description: description}
}

var (
	invalid  = documented(http.StatusBadRequest, "Invalid request parameters")
	internal = documented(http.StatusInternalServerError, "Internal server error")
)

func badRequest(ctx context.Context, err error) error {
	return httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
}

// scope limits params to the caller's Assets unless the caller is an
// administrator or anonymous.
func scope(ctx context.Context, params assets.QueryAssetsParams) assets.QueryAssetsParams {
	user, _ := httpx.Principal(ctx)
	return assetquery.ScopeToOwner(params, user)
}

// RepositoryFilter optionally scopes a read to one repository.
type RepositoryFilter struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
}

func (f RepositoryFilter) id() *string {
	if f.RepositoryID == "" {
		return nil
	}
	id := f.RepositoryID
	return &id
}

func assetDTOs(rows []repo.Asset) []assetquery.AssetDTO {
	dtos := make([]assetquery.AssetDTO, len(rows))
	for i, row := range rows {
		dtos[i] = assetquery.ToAssetDTO(row)
	}
	return dtos
}

type queryInput struct {
	Body assetquery.AssetQueryRequestDTO
}

type queryOutput struct {
	Body assetquery.QueryAssetsResponseDTO
}

type timelineInput struct {
	Body AssetTimelineRequestDTO
}

type timelineOutput struct {
	Body AssetTimelineResponseDTO
}

func registerQueries(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/list",
		Summary:     "Query assets (unified endpoint)",
		Description: "Unified endpoint for listing, filtering, and searching assets. Replaces separate /filter and /search endpoints. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Assets queried successfully",
		Problems: []httpx.Problem{
			invalid,
			documented(http.StatusServiceUnavailable, "Image Semantic Analysis unavailable"),
			internal,
		},
		// The handler clamps the pagination and validates the rest itself.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *queryInput) (*queryOutput, error) {
		request := input.Body
		assetquery.NormalizePagination(&request.Pagination)
		if err := validateBrowse(request.SearchType, request.SortBy, request.StackMode); err != nil {
			return nil, badRequest(ctx, err)
		}
		if request.SearchType == "" {
			request.SearchType = "filename"
		}
		params, err := assetquery.Build(request.Query, request.SearchType, request.SortBy, request.ViewerTimezone, request.StackMode, request.Filter, request.Pagination)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		result, err := deps.Assets.QueryBrowseItems(ctx, scope(ctx, params))
		if err != nil {
			switch {
			case errors.Is(err, assets.ErrInvalidBrowseFilter):
				return nil, badRequest(ctx, err)
			case errors.Is(err, indexing.ErrSemanticSearchUnavailable):
				return nil, httpx.Fail(ctx, problem.About(http.StatusServiceUnavailable, err))
			}
			log.Printf("Failed to query assets: %v", err)
			return nil, err
		}
		return &queryOutput{Body: assetquery.BrowseResponse(result, request.Pagination.Limit, request.Pagination.Offset)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/timeline",
		Summary:     "Query asset timeline buckets",
		Description: "Returns monthly asset counts and browse-list offsets for the active filter, sort order, stack mode, and viewer timezone.",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Timeline buckets retrieved successfully",
		Problems:    []httpx.Problem{invalid, internal},
		// The handler validates the request itself, as the list does.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *timelineInput) (*timelineOutput, error) {
		request := input.Body
		if err := validateBrowse(request.SearchType, request.SortBy, request.StackMode); err != nil {
			return nil, badRequest(ctx, err)
		}
		if request.SearchType == "" {
			request.SearchType = "filename"
		}
		params, err := assetquery.Build(request.Query, request.SearchType, request.SortBy, request.ViewerTimezone, request.StackMode, request.Filter, assetquery.PaginationDTO{Limit: 1, Offset: 0})
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		timeline, err := deps.Assets.QueryTimelineBuckets(ctx, scope(ctx, params))
		if err != nil {
			if errors.Is(err, assets.ErrInvalidBrowseFilter) {
				return nil, badRequest(ctx, err)
			}
			log.Printf("Failed to query asset timeline: %v", err)
			return nil, err
		}
		buckets := make([]AssetTimelineBucketDTO, 0, len(timeline.Buckets))
		for _, bucket := range timeline.Buckets {
			buckets = append(buckets, AssetTimelineBucketDTO{Month: bucket.Month, Count: bucket.Count, Offset: bucket.Offset})
		}
		return &timelineOutput{Body: AssetTimelineResponseDTO{Buckets: buckets, TotalVisible: timeline.TotalVisible}}, nil
	})
}

func validateBrowse(searchType, sortBy, stackMode string) error {
	if err := assetquery.ValidateSearchType(searchType); err != nil {
		return err
	}
	if err := assetquery.ValidateSortBy(sortBy); err != nil {
		return err
	}
	return assetquery.ValidateStackMode(stackMode)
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
// absent too.
type OptionalFloat struct {
	Value float64
	IsSet bool
}

// Schema documents the parameter as a number.
func (OptionalFloat) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Type: huma.TypeNumber, Format: "double"}
}

// Receiver is the value Huma parses the parameter into.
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

// viewport checks the map viewport: all four bounds or none, latitudes
// ordered within ±90, longitudes within ±180.
func viewport(input *mapPointsInput) error {
	bounds := []OptionalFloat{input.South, input.North, input.West, input.East}
	present := 0
	for _, bound := range bounds {
		if bound.IsSet {
			present++
		}
	}
	if present == 0 {
		return nil
	}
	if present != len(bounds) {
		return errors.New("south, north, west, and east must be provided together")
	}
	south, north, west, east := input.South.Value, input.North.Value, input.West.Value, input.East.Value
	if south < -90 || south > 90 || north < -90 || north > 90 || south > north {
		return errors.New("latitude bounds must satisfy -90 <= south <= north <= 90")
	}
	if west < -180 || west > 180 || east < -180 || east > 180 {
		return errors.New("longitude bounds must be between -180 and 180")
	}
	return nil
}

type PageInput struct {
	Limit  int `query:"limit" default:"20" doc:"Number of assets to return; not above zero is 20"`
	Offset int `query:"offset" default:"0" doc:"Number of assets to skip; negative is 0"`
}

// page clamps the page as the handlers always did.
func (p PageInput) page() (int, int) {
	limit, offset := p.Limit, p.Offset
	if limit <= 0 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

type ratingInput struct {
	Rating int `path:"rating" minimum:"0" maximum:"5" doc:"Rating (0-5)"`
	PageInput
}

type assetListOutput struct {
	Body AssetListResponseDTO
}

func registerCollections(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/featured",
		Summary:     "Get featured photos",
		Description: "Select a small set of featured photos using deterministic weighted sampling (A-ES) with diversity constraints.",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Featured photos selected successfully",
		Problems:    []httpx.Problem{invalid, internal},
	}, func(ctx context.Context, input *featuredInput) (*featuredOutput, error) {
		seed := strings.TrimSpace(input.Seed)
		now := time.Now().UTC()
		if seed == "" {
			seed = now.Format("2006-01-02")
		}
		var dateFrom *time.Time
		if input.Days > 0 {
			from := now.AddDate(0, 0, -input.Days)
			dateFrom = &from
		}
		photoType := assets.AssetTypePhoto
		candidates, _, err := deps.Assets.QueryAssets(ctx, scope(ctx, assets.QueryAssetsParams{
			SearchType:   "filename",
			RepositoryID: input.id(),
			AssetType:    &photoType,
			DateFrom:     dateFrom,
			Limit:        input.CandidateLimit,
			Offset:       0,
		}))
		if err != nil {
			log.Printf("Failed to query featured candidate assets: %v", err)
			return nil, err
		}
		selected := assets.SelectFeaturedPhotos(candidates, assets.FeaturedSelectionOptions{Count: input.Count, Seed: seed, Now: now})
		unique := make(map[uuid.UUID]struct{}, len(candidates))
		for _, candidate := range candidates {
			if candidate.AssetID != uuid.Nil {
				unique[candidate.AssetID] = struct{}{}
			}
		}
		featured := assetDTOs(selected)
		return &featuredOutput{Body: FeaturedAssetsResponseDTO{
			Assets:          featured,
			Count:           len(featured),
			CandidateCount:  len(unique),
			Seed:            seed,
			Strategy:        "weighted_aes_v1",
			GeneratedAtTime: now,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/map-points",
		Summary:     "Get photo map points",
		Description: "Return the located active photos, newest first, one page at a time, optionally inside a viewport.",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Map points retrieved successfully",
		Problems:    []httpx.Problem{invalid, internal},
	}, func(ctx context.Context, input *mapPointsInput) (*mapPointsOutput, error) {
		if err := viewport(input); err != nil {
			return nil, badRequest(ctx, err)
		}
		points, total, err := deps.Assets.QueryPhotoMapPoints(ctx, assets.QueryPhotoMapPointsParams{
			RepositoryID: input.id(),
			OwnerID:      httpx.OwnerScope(ctx),
			South:        input.South.pointer(),
			North:        input.North.pointer(),
			West:         input.West.pointer(),
			East:         input.East.pointer(),
			Limit:        input.Limit,
			Offset:       input.Offset,
		})
		if err != nil {
			log.Printf("Failed to query photo map points: %v", err)
			return nil, err
		}
		count := int(total)
		return &mapPointsOutput{Body: AssetMapPointListResponseDTO{
			Points: mapPointDTOs(points),
			Total:  &count,
			Limit:  input.Limit,
			Offset: input.Offset,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/rating/{rating}",
		Summary:     "Get assets by rating",
		Description: "Get assets with a specific rating (0-5)",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Assets retrieved successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad request"),
			documented(http.StatusUnauthorized, "Authentication required"),
			internal,
		},
	}, func(ctx context.Context, input *ratingInput) (*assetListOutput, error) {
		limit, offset := input.page()
		if _, err := httpx.RequirePrincipal(ctx); err != nil {
			return nil, err
		}
		rows, err := deps.Assets.GetAssetsByRating(ctx, input.Rating, httpx.OwnerScope(ctx), limit, offset)
		if err != nil {
			log.Printf("Failed to get assets by rating: %v", err)
			return nil, err
		}
		return &assetListOutput{Body: AssetListResponseDTO{Assets: assetDTOs(rows), Limit: limit, Offset: offset}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/liked",
		Summary:     "Get liked assets",
		Description: "Get all assets that have been liked/favorited",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Liked assets retrieved successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad request"),
			documented(http.StatusUnauthorized, "Authentication required"),
			internal,
		},
	}, func(ctx context.Context, input *PageInput) (*assetListOutput, error) {
		limit, offset := input.page()
		if _, err := httpx.RequirePrincipal(ctx); err != nil {
			return nil, err
		}
		rows, err := deps.Assets.GetLikedAssets(ctx, httpx.OwnerScope(ctx), limit, offset)
		if err != nil {
			log.Printf("Failed to get liked assets: %v", err)
			return nil, err
		}
		return &assetListOutput{Body: AssetListResponseDTO{Assets: assetDTOs(rows), Limit: limit, Offset: offset}}, nil
	})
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

// trimmed is s without surrounding space, or nil when nothing is left.
func trimmed(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

func registerMetadata(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/types",
		Summary:     "Get supported asset types",
		Description: "Retrieve a list of all supported asset types in the system.",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Asset types retrieved successfully",
	}, func(context.Context, *struct{}) (*typesOutput, error) {
		return &typesOutput{Body: AssetTypesResponseDTO{Types: []assetmeta.AssetType{
			assetmeta.AssetTypePhoto, assetmeta.AssetTypeVideo, assetmeta.AssetTypeAudio,
		}}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/filter-options",
		Summary:     "Get filter options",
		Description: "Get available camera models and lenses for filter dropdowns",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Filter options retrieved successfully",
		Problems:    []httpx.Problem{internal},
	}, func(ctx context.Context, _ *struct{}) (*optionsOutput, error) {
		cameraModels, err := deps.Assets.GetDistinctCameraModels(ctx)
		if err != nil {
			log.Printf("Failed to get camera models: %v", err)
			return nil, err
		}
		lenses, err := deps.Assets.GetDistinctLenses(ctx)
		if err != nil {
			log.Printf("Failed to get lenses: %v", err)
			return nil, err
		}
		return &optionsOutput{Body: OptionsResponseDTO{CameraModels: cameraModels, Lenses: lenses}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/tag-summaries",
		Summary:     "List tag summaries",
		Description: "List manual and AI/system tags with usage counts and covers, for the Tags collection view",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Tag summaries retrieved successfully",
		Problems:    []httpx.Problem{invalid, internal},
	}, func(ctx context.Context, input *tagSummariesInput) (*tagSummariesOutput, error) {
		summaries, err := deps.Assets.ListTagSummaries(ctx, httpx.OwnerScope(ctx), input.id(), trimmed(input.Source), trimmed(input.Query), input.Limit, input.Offset)
		if err != nil {
			log.Printf("Failed to list tag summaries: %v", err)
			return nil, err
		}
		items := make([]TagSummaryDTO, len(summaries))
		for i, summary := range summaries {
			items[i] = TagSummaryDTO{
				TagID:        summary.TagID,
				TagName:      summary.TagName,
				Source:       summary.Source,
				AssetCount:   summary.AssetCount,
				CoverAssetID: summary.CoverAssetID,
				LastUsedAt:   summary.LastUsedAt,
			}
		}
		return &tagSummariesOutput{Body: TagSummaryListResponseDTO{Tags: items}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/folders",
		Summary:     "List folder summaries",
		Description: "List immediate child folders of a repository-relative path, with recursive asset counts and covers, for the Folders collection view",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Folder summaries retrieved successfully",
		Problems:    []httpx.Problem{invalid, internal},
	}, func(ctx context.Context, input *foldersInput) (*foldersOutput, error) {
		parentPath := assetquery.NormalizeFolderPath(input.Path)
		summaries, err := deps.Assets.ListFolderSummaries(ctx, httpx.OwnerScope(ctx), input.id(), parentPath)
		if err != nil {
			log.Printf("Failed to list folder summaries: %v", err)
			return nil, err
		}
		items := make([]FolderSummaryDTO, len(summaries))
		for i, summary := range summaries {
			items[i] = folderSummary(summary)
		}
		return &foldersOutput{Body: FolderListResponseDTO{Folders: items, ParentPath: parentPath}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/folders/summary",
		Summary:     "Get one folder summary",
		Description: "Get recursive asset counts, date range, and cover for one repository-relative folder path, for the Folder detail header",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Folder summary retrieved successfully",
		Problems:    []httpx.Problem{invalid, internal},
	}, func(ctx context.Context, input *folderSummaryInput) (*folderSummaryOutput, error) {
		summary, err := deps.Assets.GetFolderSummary(ctx, httpx.OwnerScope(ctx), input.RepositoryID, assetquery.NormalizeFolderPath(input.Path))
		if err != nil {
			log.Printf("Failed to get folder summary: %v", err)
			return nil, err
		}
		return &folderSummaryOutput{Body: folderSummary(summary)}, nil
	})
}

func folderSummary(summary assets.FolderSummary) FolderSummaryDTO {
	return FolderSummaryDTO{
		RepositoryID:   summary.RepositoryID,
		RepositoryName: summary.RepositoryName,
		FolderPath:     summary.FolderPath,
		DisplayName:    summary.DisplayName,
		Depth:          summary.Depth,
		AssetCount:     summary.AssetCount,
		PhotoCount:     summary.PhotoCount,
		VideoCount:     summary.VideoCount,
		AudioCount:     summary.AudioCount,
		DateStart:      summary.DateStart,
		DateEnd:        summary.DateEnd,
		CoverAssetID:   summary.CoverAssetID,
	}
}

func mapPointDTOs(points []assets.PhotoMapPoint) []AssetMapPointDTO {
	out := make([]AssetMapPointDTO, 0, len(points))
	for _, point := range points {
		out = append(out, AssetMapPointDTO{
			AssetID:          point.AssetID,
			OriginalFilename: point.OriginalFilename,
			UploadTime:       point.UploadTime,
			TakenTime:        point.TakenTime,
			GPSLatitude:      point.GPSLatitude,
			GPSLongitude:     point.GPSLongitude,
		})
	}
	return out
}
