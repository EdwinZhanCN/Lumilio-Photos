package assetbrowse

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/dbtypes"
	"server/internal/media/assetmeta"
	"server/internal/search/indexing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The browse contract is media-item-first: rows are `media_item` or `stack`,
// ids are `media:<uuid>` / `stack:<uuid>`, and totals are reported as
// total_visible / total_media_items / total_files. There is no `asset` row
// type and no total_assets.

// newTestAPI serves the operations over service. A request whose
// Authorization is "admin" is an administrator's, any other non-empty one
// user 7's.
func newTestAPI(t *testing.T, service assets.Service) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		switch ctx.Header("Authorization") {
		case "":
		case "admin":
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 1, Role: "admin"}))
		default:
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 7, Role: "user"}))
		}
		next(ctx)
	})
	Register(api, Deps{Assets: service})
	return api
}

func postJSON(t *testing.T, path string, payload any, service assets.Service, headers ...any) *httptest.ResponseRecorder {
	t.Helper()
	return newTestAPI(t, service).Post(path, append(headers, payload)...)
}

func problemType(t *testing.T, body []byte) string {
	t.Helper()
	var details problem.Details
	require.NoError(t, json.Unmarshal(body, &details), string(body))
	return details.Type
}

func queryAssetsRequest(stackMode string, filter assetquery.AssetFilterDTO) assetquery.AssetQueryRequestDTO {
	return assetquery.AssetQueryRequestDTO{
		SortBy:     "date_captured",
		StackMode:  stackMode,
		Filter:     filter,
		Pagination: assetquery.PaginationDTO{Limit: 20, Offset: 0},
	}
}

func searchAssetsRequest(query string, filter assetquery.AssetFilterDTO) assetquery.SearchAssetsRequestDTO {
	return assetquery.SearchAssetsRequestDTO{
		Query:           query,
		SortBy:          "date_captured",
		EnhancementMode: "auto",
		Filter:          filter,
		Pagination:      assetquery.PaginationDTO{Limit: 10, Offset: 0},
	}
}

type stubAssetService struct {
	assets.Service
	queryFn         func(ctx context.Context, params assets.QueryAssetsParams) ([]assets.Asset, int64, error)
	searchFn        func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchAssetsResult, error)
	queryBrowseFn   func(ctx context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error)
	queryTimelineFn func(ctx context.Context, params assets.QueryAssetsParams) (assets.TimelineResult, error)
	searchBrowseFn  func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchBrowseResult, error)
	getAssetFn      func(ctx context.Context, id uuid.UUID) (*assets.Asset, error)
	mapPointsFn     func(ctx context.Context, params assets.QueryPhotoMapPointsParams) ([]assets.PhotoMapPoint, int64, error)
	ratedFn         func(ctx context.Context, rating int, ownerID *int32, limit, offset int) ([]assets.Asset, error)
}

func (s stubAssetService) GetAsset(ctx context.Context, id uuid.UUID) (*assets.Asset, error) {
	if s.getAssetFn == nil {
		return nil, sql.ErrNoRows
	}
	return s.getAssetFn(ctx, id)
}

func (s stubAssetService) GetAssetAny(ctx context.Context, id uuid.UUID) (*assets.Asset, error) {
	if s.getAssetFn == nil {
		return nil, sql.ErrNoRows
	}
	return s.getAssetFn(ctx, id)
}

func (s stubAssetService) QueryAssets(ctx context.Context, params assets.QueryAssetsParams) ([]assets.Asset, int64, error) {
	return s.queryFn(ctx, params)
}

func (s stubAssetService) SearchAssets(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchAssetsResult, error) {
	return s.searchFn(ctx, params)
}

func (s stubAssetService) QueryBrowseItems(ctx context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
	if s.queryBrowseFn != nil {
		return s.queryBrowseFn(ctx, params)
	}
	rows, total, err := s.queryFn(ctx, params)
	if err != nil {
		return assets.BrowseQueryResult{}, err
	}
	items := testMediaItemBrowseItems(rows)
	return assets.BrowseQueryResult{
		Items:           items,
		TotalVisible:    total,
		TotalMediaItems: total,
		TotalFiles:      total,
		StackMode:       assets.StackModeCollapsed,
	}, nil
}

// testMediaItemBrowseItems models the plain case: one media item per asset,
// with the asset as its own primary component.
func testMediaItemBrowseItems(rows []assets.Asset) []assets.BrowseItem {
	items := make([]assets.BrowseItem, 0, len(rows))
	for _, asset := range rows {
		if asset.AssetID == uuid.Nil {
			continue
		}
		items = append(items, testMediaItemBrowseItem(asset))
	}
	return items
}

func testMediaItemBrowseItem(asset assets.Asset) assets.BrowseItem {
	media := assets.BrowseMediaItem{
		MediaItemID:    asset.AssetID,
		MediaKind:      "photo",
		PrimaryAsset:   asset,
		ComponentCount: 1,
		HasJPEG:        true,
	}
	return assets.BrowseItem{
		Type:      assets.BrowseItemTypeMediaItem,
		ID:        "media:" + asset.AssetID.String(),
		MediaItem: &media,
	}
}

func (s stubAssetService) QueryTimelineBuckets(ctx context.Context, params assets.QueryAssetsParams) (assets.TimelineResult, error) {
	if s.queryTimelineFn != nil {
		return s.queryTimelineFn(ctx, params)
	}
	return assets.TimelineResult{Buckets: []assets.TimelineBucket{}}, nil
}

func (s stubAssetService) SearchBrowseItems(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
	if s.searchBrowseFn != nil {
		return s.searchBrowseFn(ctx, params)
	}
	result, err := s.searchFn(ctx, params)
	if err != nil {
		return assets.SearchBrowseResult{}, err
	}

	return assets.SearchBrowseResult{
		TopResults:             testMediaItemBrowseItems(result.TopResults),
		TopResultsMeta:         result.TopResultsMeta,
		Results:                testMediaItemBrowseItems(result.Results),
		ResultsTotalVisible:    result.ResultsTotal,
		ResultsTotalMediaItems: result.ResultsTotal,
	}, nil
}

func testHandlerAsset(t *testing.T, rawID string, filename string) assets.Asset {
	t.Helper()

	assetID, err := uuid.Parse(rawID)
	require.NoError(t, err)

	return assets.Asset{
		AssetID:          assetID,
		Type:             "PHOTO",
		OriginalFilename: filename,
		MimeType:         "image/jpeg",
		UploadTime:       dbtypes.NewTimestamp(time.Unix(1700000000, 0)).Time,
	}
}

func (s stubAssetService) QueryPhotoMapPoints(ctx context.Context, params assets.QueryPhotoMapPointsParams) ([]assets.PhotoMapPoint, int64, error) {
	return s.mapPointsFn(ctx, params)
}

func (s stubAssetService) GetAssetsByRating(ctx context.Context, rating int, ownerID *int32, limit, offset int) ([]assets.Asset, error) {
	return s.ratedFn(ctx, rating, ownerID, limit, offset)
}

func TestSearchAssetsReturnsDegradedResultsWithout503(t *testing.T) {
	filenameResult := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "filename.jpg")
	service := stubAssetService{
		searchFn: func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchAssetsResult, error) {
			require.Equal(t, "sunset", params.Query)
			require.Equal(t, assets.SearchEnhancementModeAuto, params.EnhancementMode)
			return assets.SearchAssetsResult{
				TopResults: []assets.Asset{},
				TopResultsMeta: assets.SearchTopResultsMeta{
					Enabled:     true,
					Degraded:    true,
					Reason:      "runtime_unavailable",
					SourceTypes: []string{"semantic"},
				},
				Results:      []assets.Asset{filenameResult},
				ResultsTotal: 1,
			}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/search", assetquery.SearchAssetsRequestDTO{
		Query:      "sunset",
		Pagination: assetquery.PaginationDTO{Limit: 20, Offset: 0},
	}, service)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var response assetquery.SearchAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Empty(t, response.TopItems)
	require.Len(t, response.ResultItems, 1)
	require.True(t, response.TopResultsMeta.Enabled)
	require.True(t, response.TopResultsMeta.Degraded)
	require.Equal(t, "runtime_unavailable", response.TopResultsMeta.Reason)
}

func TestSearchAssetsReturnsTopResultsAndResults(t *testing.T) {
	topResult := testHandlerAsset(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "top.jpg")
	filenameResult := testHandlerAsset(t, "cccccccc-cccc-cccc-cccc-cccccccccccc", "filename.jpg")
	service := stubAssetService{
		searchFn: func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchAssetsResult, error) {
			require.Equal(t, "date_captured", params.SortBy)
			require.Equal(t, "America/New_York", params.ViewerTimeZone)
			require.Equal(t, assets.SearchEnhancementModeOnly, params.EnhancementMode)
			return assets.SearchAssetsResult{
				TopResults:     []assets.Asset{topResult},
				TopResultsMeta: assets.SearchTopResultsMeta{Enabled: true, SourceTypes: []string{"semantic"}},
				Results:        []assets.Asset{filenameResult},
				ResultsTotal:   1,
			}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/search", assetquery.SearchAssetsRequestDTO{
		Query:           "owl",
		SortBy:          "date_captured",
		ViewerTimezone:  "America/New_York",
		EnhancementMode: "only",
		Pagination:      assetquery.PaginationDTO{Limit: 10, Offset: 0},
	}, service)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())

	var response assetquery.SearchAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.TopItems, 1)
	require.Len(t, response.ResultItems, 1)
	require.True(t, response.TopResultsMeta.Enabled)
	require.False(t, response.TopResultsMeta.Degraded)
}

// A page past the bounds the request schema documents is clamped, not
// refused: the handler normalizes the pagination itself.
func TestQueryAssetsClampsPaginationInsteadOfRejectingIt(t *testing.T) {
	var limit, offset int
	service := stubAssetService{
		queryBrowseFn: func(_ context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
			limit, offset = params.Limit, params.Offset
			return assets.BrowseQueryResult{Items: []assets.BrowseItem{}}, nil
		},
	}
	recorder := postJSON(t, "/api/v1/assets/list", map[string]any{"pagination": map[string]int{"limit": 500, "offset": -3}}, service)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, 20, limit)
	require.Equal(t, 0, offset)
}

func TestQueryAssetsInvalidSortByReturnsBadRequest(t *testing.T) {
	recorder := postJSON(t, "/api/v1/assets/list", assetquery.AssetQueryRequestDTO{
		SortBy:     "album",
		Pagination: assetquery.PaginationDTO{Limit: 20, Offset: 0},
	}, stubAssetService{})
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestSearchAssetsRejectsQueryAndSimilarTogether(t *testing.T) {
	similar := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	recorder := postJSON(t, "/api/v1/assets/search", assetquery.SearchAssetsRequestDTO{
		Query:            "sunset",
		SimilarToAssetID: &similar,
		Pagination:       assetquery.PaginationDTO{Limit: 20, Offset: 0},
	}, stubAssetService{})
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestSearchAssetsSimilarMissingAssetIs404(t *testing.T) {
	similar := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	service := stubAssetService{
		getAssetFn: func(context.Context, uuid.UUID) (*assets.Asset, error) { return nil, sql.ErrNoRows },
	}
	recorder := postJSON(t, "/api/v1/assets/search", assetquery.SearchAssetsRequestDTO{
		SimilarToAssetID: &similar,
		Pagination:       assetquery.PaginationDTO{Limit: 20, Offset: 0},
	}, service)
	require.Equal(t, http.StatusNotFound, recorder.Code)
}

// Another owner's query Asset is as missing as an unknown one, to an
// anonymous caller and to a signed-in non-owner alike.
func TestSearchAssetsSimilarToAnotherOwnersAssetIs404(t *testing.T) {
	queryAsset := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "query.jpg")
	ownerID := int32(8)
	queryAsset.OwnerID = &ownerID
	similar := queryAsset.AssetID.String()
	service := stubAssetService{
		getAssetFn: func(context.Context, uuid.UUID) (*assets.Asset, error) { return &queryAsset, nil },
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			return assets.SearchBrowseResult{}, nil
		},
	}
	request := assetquery.SearchAssetsRequestDTO{SimilarToAssetID: &similar, Pagination: assetquery.PaginationDTO{Limit: 20}}
	require.Equal(t, http.StatusNotFound, postJSON(t, "/api/v1/assets/search", request, service).Code)
	require.Equal(t, http.StatusNotFound, postJSON(t, "/api/v1/assets/search", request, service, "Authorization: Bearer x").Code)
	require.Equal(t, http.StatusOK, postJSON(t, "/api/v1/assets/search", request, service, "Authorization: admin").Code)
}

func TestSearchAssetsSimilarMissingEmbeddingIs409(t *testing.T) {
	queryAsset := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "query.jpg")
	ownerID := int32(7)
	queryAsset.OwnerID = &ownerID
	similar := queryAsset.AssetID.String()
	service := stubAssetService{
		getAssetFn: func(context.Context, uuid.UUID) (*assets.Asset, error) { return &queryAsset, nil },
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			return assets.SearchBrowseResult{}, assets.ErrEmbeddingMissing
		},
	}
	recorder := postJSON(t, "/api/v1/assets/search", assetquery.SearchAssetsRequestDTO{
		SimilarToAssetID: &similar,
		Pagination:       assetquery.PaginationDTO{Limit: 20, Offset: 0},
	}, service, "Authorization: Bearer x")
	require.Equal(t, http.StatusConflict, recorder.Code, recorder.Body.String())
	require.Equal(t, problem.ImageEmbeddingMissing.Type, problemType(t, recorder.Body.Bytes()))
}

func TestSearchAssetsSimilarUnavailableIs503(t *testing.T) {
	queryAsset := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "query.jpg")
	similar := queryAsset.AssetID.String()
	service := stubAssetService{
		getAssetFn: func(context.Context, uuid.UUID) (*assets.Asset, error) { return &queryAsset, nil },
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			return assets.SearchBrowseResult{}, indexing.ErrSemanticSearchUnavailable
		},
	}
	recorder := postJSON(t, "/api/v1/assets/search", assetquery.SearchAssetsRequestDTO{
		SimilarToAssetID: &similar,
		Pagination:       assetquery.PaginationDTO{Limit: 12, Offset: 0},
	}, service)
	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
	require.Equal(t, problem.SemanticAnalysisUnavailable.Type, problemType(t, recorder.Body.Bytes()))
}

func imageSearchRequest(t *testing.T, file []byte, fields map[string]string) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for name, value := range fields {
		require.NoError(t, writer.WriteField(name, value))
	}
	if file != nil {
		part, err := writer.CreateFormFile("file", "query.jpg")
		require.NoError(t, err)
		_, err = part.Write(file)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return body, "Content-Type: " + writer.FormDataContentType()
}

func TestSearchAssetsByImageMissingFileIs400(t *testing.T) {
	body, contentType := imageSearchRequest(t, nil, nil)
	recorder := newTestAPI(t, stubAssetService{}).Post("/api/v1/assets/search/by-image", contentType, body)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

// The form is read as the client sends it, its fields included; the image
// reaches the search, and an unavailable search is the 503 Problem.
func TestSearchAssetsByImageUnavailableIs503(t *testing.T) {
	service := stubAssetService{
		searchBrowseFn: func(_ context.Context, params assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			require.Equal(t, []byte("fake-image"), params.QueryImage)
			require.Equal(t, "query.jpg", params.QueryImageFilename)
			require.Nil(t, params.SimilarToAssetID)
			require.Equal(t, 5, params.Limit)
			require.Equal(t, 12, params.TopResultsLimit)
			return assets.SearchBrowseResult{}, indexing.ErrSemanticSearchUnavailable
		},
	}
	body, contentType := imageSearchRequest(t, []byte("fake-image"), map[string]string{"limit": "5", "top_results_limit": "12"})
	recorder := newTestAPI(t, service).Post("/api/v1/assets/search/by-image", contentType, body)
	require.Equal(t, http.StatusServiceUnavailable, recorder.Code, recorder.Body.String())
}

// A body past 256 MiB of image plus 8 MiB of form is refused as too large
// while it is read, before the search runs.
func TestSearchAssetsByImageRefusesAnOversizedBody(t *testing.T) {
	service := stubAssetService{
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			t.Fatal("an oversized image must not reach the search")
			return assets.SearchBrowseResult{}, nil
		},
	}
	body, contentType := imageSearchRequest(t, bytes.Repeat([]byte{1}, maxImageSearchUploadBytes+imageSearchMultipartOverheadBytes), nil)
	recorder := newTestAPI(t, service).Post("/api/v1/assets/search/by-image", contentType, body)
	require.Equal(t, http.StatusBadRequest, recorder.Code, recorder.Body.String())
}

func TestMapPointsViewport(t *testing.T) {
	var captured assets.QueryPhotoMapPointsParams
	service := stubAssetService{
		mapPointsFn: func(_ context.Context, params assets.QueryPhotoMapPointsParams) ([]assets.PhotoMapPoint, int64, error) {
			captured = params
			return nil, 0, nil
		},
	}
	api := newTestAPI(t, service)

	t.Run("allows an omitted viewport", func(t *testing.T) {
		recorder := api.Get("/api/v1/assets/map-points?limit=10&south=")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.Nil(t, captured.South)
		require.Nil(t, captured.East)
		require.Equal(t, 10, captured.Limit)
	})

	t.Run("parses a complete antimeridian viewport", func(t *testing.T) {
		recorder := api.Get("/api/v1/assets/map-points?south=-20&north=20&west=170&east=-170")
		require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
		require.Equal(t, -20.0, *captured.South)
		require.Equal(t, 20.0, *captured.North)
		require.Equal(t, 170.0, *captured.West)
		require.Equal(t, -170.0, *captured.East)
	})

	t.Run("rejects partial or inverted latitude bounds", func(t *testing.T) {
		require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/map-points?south=-20").Code)
		require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/map-points?south=20&north=-20&west=-30&east=30").Code)
		require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/map-points?limit=5001").Code)
	})

	t.Run("scopes a non-administrator to their own photos", func(t *testing.T) {
		require.Equal(t, http.StatusOK, api.Get("/api/v1/assets/map-points", "Authorization: Bearer x").Code)
		require.Equal(t, int32(7), *captured.OwnerID)
		require.Equal(t, http.StatusOK, api.Get("/api/v1/assets/map-points", "Authorization: admin").Code)
		require.Nil(t, captured.OwnerID)
	})
}

// Rating and liked pages keep clamping an out-of-range page, and need a
// signed-in caller.
func TestRatingAndLikedClampTheirPage(t *testing.T) {
	var limit, offset int
	service := stubAssetService{
		ratedFn: func(_ context.Context, rating int, _ *int32, l, o int) ([]assets.Asset, error) {
			require.Equal(t, 4, rating)
			limit, offset = l, o
			return nil, nil
		},
	}
	api := newTestAPI(t, service)
	require.Equal(t, http.StatusUnauthorized, api.Get("/api/v1/assets/rating/4").Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/rating/6", "Authorization: Bearer x").Code)
	recorder := api.Get("/api/v1/assets/rating/4?limit=0&offset=-2", "Authorization: Bearer x")
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, 20, limit)
	require.Equal(t, 0, offset)
}

// testBrowseStackItem builds a collapsed stack row whose cover is the first
// member and whose matched subset can be narrower than its membership.
func testBrowseStackItem(
	t *testing.T,
	stackID uuid.UUID,
	kind assetmeta.StackKind,
	cover assets.BrowseMediaItem,
	members []assets.BrowseStackMember,
	matched []assets.BrowseStackMember,
) assets.BrowseItem {
	t.Helper()

	cover.StackID = stackID
	cover.StackKind = kind
	return assets.BrowseItem{
		Type: assets.BrowseItemTypeStack,
		ID:   "stack:" + stackID.String(),
		Stack: &assets.BrowseStack{
			StackID:        stackID,
			Kind:           kind,
			Cover:          cover,
			Members:        members,
			MatchedMembers: matched,
		},
	}
}

func testBrowseMediaItem(t *testing.T, rawID, filename string) assets.BrowseMediaItem {
	t.Helper()

	asset := testHandlerAsset(t, rawID, filename)
	return assets.BrowseMediaItem{
		MediaItemID:    asset.AssetID,
		MediaKind:      "photo",
		PrimaryAsset:   asset,
		ComponentCount: 1,
		HasJPEG:        true,
	}
}

func TestQueryAssetsStackModeCollapsed_ReturnsStackRows(t *testing.T) {
	stackID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	cover := testBrowseMediaItem(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "cover.jpg")
	member := testBrowseMediaItem(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "member.jpg")

	members := []assets.BrowseStackMember{
		{MediaItemID: cover.MediaItemID, PrimaryAssetID: cover.PrimaryAsset.AssetID},
		{MediaItemID: member.MediaItemID, PrimaryAssetID: member.PrimaryAsset.AssetID},
	}
	matched := members[1:]

	service := stubAssetService{
		queryBrowseFn: func(_ context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
			require.Equal(t, assets.StackModeCollapsed, params.StackMode)
			return assets.BrowseQueryResult{
				Items:           []assets.BrowseItem{testBrowseStackItem(t, stackID, assetmeta.StackKindBurst, cover, members, matched)},
				TotalVisible:    1,
				TotalMediaItems: 2,
				TotalFiles:      3,
				StackMode:       assets.StackModeCollapsed,
			}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/list",
		queryAssetsRequest(assets.StackModeCollapsed, assetquery.AssetFilterDTO{}), service)
	require.Equal(t, http.StatusOK, recorder.Code)

	var response assetquery.QueryAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Items, 1)

	row := response.Items[0]
	require.Equal(t, "stack", row.Type)
	require.Equal(t, "stack:"+stackID.String(), row.ID)
	require.Nil(t, row.MediaItem)
	require.NotNil(t, row.Stack)
	require.Equal(t, stackID.String(), row.Stack.StackID)
	require.Equal(t, "burst", row.Stack.StackKind)
	require.Len(t, row.Stack.Members, 2)
	require.Len(t, row.Stack.MatchedMembers, 1)
	require.Equal(t, member.MediaItemID.String(), row.Stack.MatchedMembers[0].MediaItemID)

	// The cover carries the badge payload: cover flag plus member count.
	require.NotNil(t, row.Stack.Cover.Stack)
	require.True(t, row.Stack.Cover.Stack.StackCover)
	require.NotNil(t, row.Stack.Cover.Stack.StackSize)
	require.Equal(t, 2, *row.Stack.Cover.Stack.StackSize)

	require.NotNil(t, response.TotalVisible)
	require.Equal(t, 1, *response.TotalVisible)
	require.NotNil(t, response.TotalMediaItems)
	require.Equal(t, 2, *response.TotalMediaItems)
	require.NotNil(t, response.TotalFiles)
	require.Equal(t, 3, *response.TotalFiles)
	require.Equal(t, assets.StackModeCollapsed, response.StackMode)
}

func TestQueryAssetsStackModeExpanded_ReturnsMediaItemRows(t *testing.T) {
	stackID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	first := testBrowseMediaItem(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "a.jpg")
	second := testBrowseMediaItem(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "b.jpg")
	// An expanded row keeps its stack pointer but carries no member count, so
	// the gallery renders no stack overlay badge for it.
	second.StackID = stackID
	second.StackKind = assetmeta.StackKindBurst

	service := stubAssetService{
		queryBrowseFn: func(_ context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
			require.Equal(t, assets.StackModeExpanded, params.StackMode)
			return assets.BrowseQueryResult{
				Items: []assets.BrowseItem{
					{Type: assets.BrowseItemTypeMediaItem, ID: "media:" + first.MediaItemID.String(), MediaItem: &first},
					{Type: assets.BrowseItemTypeMediaItem, ID: "media:" + second.MediaItemID.String(), MediaItem: &second},
				},
				TotalVisible:    2,
				TotalMediaItems: 2,
				TotalFiles:      2,
				StackMode:       assets.StackModeExpanded,
			}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/list",
		queryAssetsRequest(assets.StackModeExpanded, assetquery.AssetFilterDTO{}), service)
	require.Equal(t, http.StatusOK, recorder.Code)

	var response assetquery.QueryAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Items, 2)

	for _, row := range response.Items {
		require.Equal(t, "media_item", row.Type)
		require.Nil(t, row.Stack)
		require.NotNil(t, row.MediaItem)
		require.Equal(t, "media:"+row.MediaItem.MediaItemID, row.ID)
	}
	require.Nil(t, response.Items[0].MediaItem.Stack)
	require.NotNil(t, response.Items[1].MediaItem.Stack)
	require.Equal(t, stackID.String(), response.Items[1].MediaItem.Stack.StackID)
	require.Nil(t, response.Items[1].MediaItem.Stack.StackSize)

	require.NotNil(t, response.TotalVisible)
	require.Equal(t, 2, *response.TotalVisible)
	require.NotNil(t, response.TotalMediaItems)
	require.Equal(t, 2, *response.TotalMediaItems)
	require.Equal(t, assets.StackModeExpanded, response.StackMode)
}

func TestQueryAssetsReturnsCompositionFactsForBadges(t *testing.T) {
	pair := testBrowseMediaItem(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "pair.jpg")
	pair.ComponentCount = 2
	pair.HasRAW = true
	pair.HasEdited = true

	service := stubAssetService{
		queryBrowseFn: func(context.Context, assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
			return assets.BrowseQueryResult{
				Items:           []assets.BrowseItem{{Type: assets.BrowseItemTypeMediaItem, ID: "media:" + pair.MediaItemID.String(), MediaItem: &pair}},
				TotalVisible:    1,
				TotalMediaItems: 1,
				TotalFiles:      2,
				StackMode:       assets.StackModeCollapsed,
			}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/list",
		queryAssetsRequest(assets.StackModeCollapsed, assetquery.AssetFilterDTO{}), service)
	require.Equal(t, http.StatusOK, recorder.Code)

	var response assetquery.QueryAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.Items, 1)
	composition := response.Items[0].MediaItem.Composition
	require.Equal(t, 2, composition.ComponentCount)
	require.True(t, composition.HasRAW)
	require.True(t, composition.HasJPEG)
	require.True(t, composition.HasEdited)
	require.False(t, composition.HasLiveMotion)
}

func TestQueryAssetsAcceptsCompositionAndStackFilters(t *testing.T) {
	composition := assetquery.MediaCompositionJPEGRAW
	membership := assetquery.StackMembershipStacked

	var captured assets.QueryAssetsParams
	service := stubAssetService{
		queryBrowseFn: func(_ context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
			captured = params
			return assets.BrowseQueryResult{Items: []assets.BrowseItem{}, StackMode: params.StackMode}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/list", queryAssetsRequest(assets.StackModeCollapsed, assetquery.AssetFilterDTO{
		MediaItem: &assetquery.MediaItemFilterDTO{Composition: &composition},
		Stack:     &assetquery.StackFilterDTO{Membership: &membership, Kinds: []string{"burst", "manual"}},
	}), service)

	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, assets.MediaCompositionJPEGRAW, captured.MediaComposition)
	require.Equal(t, assets.StackMembershipStacked, captured.StackMembership)
	require.Equal(t, []string{"burst", "manual"}, captured.StackKinds)
}

func TestQueryAssetsRejectsInvalidBrowseFilters(t *testing.T) {
	unknownComposition := assetquery.MediaComposition("sidecar")
	unknownMembership := assetquery.StackMembership("grouped")
	unstacked := assetquery.StackMembershipUnstacked

	cases := map[string]assetquery.AssetFilterDTO{
		"unknown composition": {MediaItem: &assetquery.MediaItemFilterDTO{Composition: &unknownComposition}},
		"unknown membership":  {Stack: &assetquery.StackFilterDTO{Membership: &unknownMembership}},
		"unknown stack kind":  {Stack: &assetquery.StackFilterDTO{Kinds: []string{"panorama"}}},
		// Kinds imply "stacked", so pairing them with unstacked can only ever
		// return an empty, misleading page.
		"unstacked with kinds": {Stack: &assetquery.StackFilterDTO{Membership: &unstacked, Kinds: []string{"burst"}}},
	}

	for name, filter := range cases {
		t.Run(name, func(t *testing.T) {
			service := stubAssetService{
				queryBrowseFn: func(context.Context, assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
					t.Fatal("service must not be called for an invalid filter")
					return assets.BrowseQueryResult{}, nil
				},
			}

			recorder := postJSON(t, "/api/v1/assets/list",
				queryAssetsRequest(assets.StackModeCollapsed, filter), service)
			require.Equal(t, http.StatusBadRequest, recorder.Code)
		})
	}
}

func TestQueryAssetsInvalidStackModeReturnsBadRequest(t *testing.T) {
	service := stubAssetService{}

	recorder := postJSON(t, "/api/v1/assets/list",
		queryAssetsRequest("fancy", assetquery.AssetFilterDTO{}), service)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestSearchAssetsReturnsFlatMediaItemRows(t *testing.T) {
	first := testBrowseMediaItem(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "a.jpg")
	second := testBrowseMediaItem(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "b.jpg")

	items := []assets.BrowseItem{
		{Type: assets.BrowseItemTypeMediaItem, ID: "media:" + first.MediaItemID.String(), MediaItem: &first},
		{Type: assets.BrowseItemTypeMediaItem, ID: "media:" + second.MediaItemID.String(), MediaItem: &second},
	}

	service := stubAssetService{
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			return assets.SearchBrowseResult{
				TopResults:             items[:1],
				Results:                items,
				ResultsTotalVisible:    2,
				ResultsTotalMediaItems: 2,
			}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/search",
		searchAssetsRequest("sunset", assetquery.AssetFilterDTO{}), service)
	require.Equal(t, http.StatusOK, recorder.Code)

	var response assetquery.SearchAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))

	require.Len(t, response.TopItems, 1)
	require.Equal(t, "media_item", response.TopItems[0].Type)
	require.Len(t, response.ResultItems, 2)
	for _, row := range response.ResultItems {
		require.Equal(t, "media_item", row.Type)
		require.Nil(t, row.Stack)
	}

	require.NotNil(t, response.ResultsTotalVisible)
	require.Equal(t, 2, *response.ResultsTotalVisible)
	require.NotNil(t, response.ResultsTotalMediaItems)
	require.Equal(t, 2, *response.ResultsTotalMediaItems)
}

// Search results are always flat: collapsing them would reorder the relevance
// set. stack_mode left the search contract entirely, and a request that still
// sends it is rejected rather than silently served under a different shape.
func TestSearchAssetsRejectsStackModeInRequestBody(t *testing.T) {
	service := stubAssetService{
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			t.Fatal("service must not be called for a request carrying stack_mode")
			return assets.SearchBrowseResult{}, nil
		},
	}

	for _, mode := range []string{"collapsed", "expanded"} {
		recorder := postJSON(t, "/api/v1/assets/search", map[string]any{
			"query":            "sunset",
			"sort_by":          "date_captured",
			"enhancement_mode": "auto",
			"stack_mode":       mode,
			"pagination":       map[string]int{"limit": 10, "offset": 0},
		}, service)
		require.Equal(t, http.StatusBadRequest, recorder.Code, "stack_mode=%s", mode)
	}
}

// The search response schema has no stack_mode field to echo back.
func TestSearchAssetsResponseOmitsStackMode(t *testing.T) {
	item := testBrowseMediaItem(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "a.jpg")

	service := stubAssetService{
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			return assets.SearchBrowseResult{
				Results:                []assets.BrowseItem{{Type: assets.BrowseItemTypeMediaItem, ID: "media:" + item.MediaItemID.String(), MediaItem: &item}},
				ResultsTotalVisible:    1,
				ResultsTotalMediaItems: 1,
			}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/search",
		searchAssetsRequest("sunset", assetquery.AssetFilterDTO{}), service)
	require.Equal(t, http.StatusOK, recorder.Code)

	var raw map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &raw))
	require.NotContains(t, raw, "stack_mode")
	require.NotContains(t, raw, "results_total_assets")
}

func TestSearchAssetsRejectsInvalidBrowseFilters(t *testing.T) {
	unstacked := assetquery.StackMembershipUnstacked
	service := stubAssetService{
		searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
			t.Fatal("service must not be called for an invalid filter")
			return assets.SearchBrowseResult{}, nil
		},
	}

	recorder := postJSON(t, "/api/v1/assets/search", searchAssetsRequest("sunset", assetquery.AssetFilterDTO{
		Stack: &assetquery.StackFilterDTO{Membership: &unstacked, Kinds: []string{"burst"}},
	}), service)
	require.Equal(t, http.StatusBadRequest, recorder.Code)
}
