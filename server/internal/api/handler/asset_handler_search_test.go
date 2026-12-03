package handler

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

	"server/internal/api"
	"server/internal/api/dto"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/search/indexing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type stubAssetService struct {
	assets.Service
	queryFn         func(ctx context.Context, params assets.QueryAssetsParams) ([]repo.Asset, int64, error)
	searchFn        func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchAssetsResult, error)
	queryBrowseFn   func(ctx context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error)
	queryTimelineFn func(ctx context.Context, params assets.QueryAssetsParams) (assets.TimelineResult, error)
	searchBrowseFn  func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchBrowseResult, error)
	getAssetFn      func(ctx context.Context, id uuid.UUID) (*repo.Asset, error)
}

func (s stubAssetService) GetAsset(ctx context.Context, id uuid.UUID) (*repo.Asset, error) {
	if s.getAssetFn == nil {
		return nil, sql.ErrNoRows
	}
	return s.getAssetFn(ctx, id)
}

func (s stubAssetService) GetAssetAny(ctx context.Context, id uuid.UUID) (*repo.Asset, error) {
	if s.getAssetFn == nil {
		return nil, sql.ErrNoRows
	}
	return s.getAssetFn(ctx, id)
}

func (s stubAssetService) QueryAssets(ctx context.Context, params assets.QueryAssetsParams) ([]repo.Asset, int64, error) {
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
func testMediaItemBrowseItems(rows []repo.Asset) []assets.BrowseItem {
	items := make([]assets.BrowseItem, 0, len(rows))
	for _, asset := range rows {
		if asset.AssetID == uuid.Nil {
			continue
		}
		items = append(items, testMediaItemBrowseItem(asset))
	}
	return items
}

func testMediaItemBrowseItem(asset repo.Asset) assets.BrowseItem {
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

func testHandlerAsset(t *testing.T, rawID string, filename string) repo.Asset {
	t.Helper()

	assetID, err := uuid.Parse(rawID)
	require.NoError(t, err)

	return repo.Asset{
		AssetID:          assetID,
		Type:             "PHOTO",
		OriginalFilename: filename,
		MimeType:         "image/jpeg",
		UploadTime:       dbtypes.NewTimestamp(time.Unix(1700000000, 0)),
	}
}

func TestAssetHandlerSearchAssets_ReturnsDegradedResultsWithout503(t *testing.T) {
	gin.SetMode(gin.TestMode)

	filenameResult := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "filename.jpg")
	handler := &AssetHandler{
		assetService: stubAssetService{
			searchFn: func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchAssetsResult, error) {
				require.Equal(t, "sunset", params.Query)
				require.Equal(t, assets.SearchEnhancementModeAuto, params.EnhancementMode)
				return assets.SearchAssetsResult{
					TopResults: []repo.Asset{},
					TopResultsMeta: assets.SearchTopResultsMeta{
						Enabled:     true,
						Degraded:    true,
						Reason:      "runtime_unavailable",
						SourceTypes: []string{"semantic"},
					},
					Results:      []repo.Asset{filenameResult},
					ResultsTotal: 1,
				}, nil
			},
		},
	}

	body, err := json.Marshal(dto.SearchAssetsRequestDTO{
		Query: "sunset",
		Pagination: dto.PaginationDTO{
			Limit:  20,
			Offset: 0,
		},
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.SearchAssets(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.SearchAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Empty(t, response.TopItems)
	require.Len(t, response.ResultItems, 1)
	require.True(t, response.TopResultsMeta.Enabled)
	require.True(t, response.TopResultsMeta.Degraded)
	require.Equal(t, "runtime_unavailable", response.TopResultsMeta.Reason)
}

func TestAssetHandlerSearchAssets_ReturnsTopResultsAndResults(t *testing.T) {
	gin.SetMode(gin.TestMode)

	topResult := testHandlerAsset(t, "bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb", "top.jpg")
	filenameResult := testHandlerAsset(t, "cccccccc-cccc-cccc-cccc-cccccccccccc", "filename.jpg")
	handler := &AssetHandler{
		assetService: stubAssetService{
			searchFn: func(ctx context.Context, params assets.SearchAssetsParams) (assets.SearchAssetsResult, error) {
				require.Equal(t, "date_captured", params.SortBy)
				require.Equal(t, "America/New_York", params.ViewerTimeZone)
				require.Equal(t, assets.SearchEnhancementModeOnly, params.EnhancementMode)
				return assets.SearchAssetsResult{
					TopResults: []repo.Asset{topResult},
					TopResultsMeta: assets.SearchTopResultsMeta{
						Enabled:     true,
						SourceTypes: []string{"semantic"},
					},
					Results:      []repo.Asset{filenameResult},
					ResultsTotal: 1,
				}, nil
			},
		},
	}

	body, err := json.Marshal(dto.SearchAssetsRequestDTO{
		Query:           "owl",
		SortBy:          "date_captured",
		ViewerTimezone:  "America/New_York",
		EnhancementMode: "only",
		Pagination: dto.PaginationDTO{
			Limit:  10,
			Offset: 0,
		},
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.SearchAssets(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.SearchAssetsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Len(t, response.TopItems, 1)
	require.Len(t, response.ResultItems, 1)
	require.True(t, response.TopResultsMeta.Enabled)
	require.False(t, response.TopResultsMeta.Degraded)
}

func TestAssetHandlerQueryAssets_InvalidSortByReturnsBadRequest(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := &AssetHandler{
		assetService: stubAssetService{},
	}

	body, err := json.Marshal(dto.AssetQueryRequestDTO{
		SortBy: "album",
		Pagination: dto.PaginationDTO{
			Limit:  20,
			Offset: 0,
		},
	})
	require.NoError(t, err)

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/list", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.QueryAssets(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssetHandlerSearchAssets_RejectsQueryAndSimilarTogether(t *testing.T) {
	gin.SetMode(gin.TestMode)

	similar := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	handler := &AssetHandler{assetService: stubAssetService{}}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body, err := json.Marshal(dto.SearchAssetsRequestDTO{
		Query:            "sunset",
		SimilarToAssetID: &similar,
		Pagination:       dto.PaginationDTO{Limit: 20, Offset: 0},
	})
	require.NoError(t, err)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.SearchAssets(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssetHandlerSearchAssets_SimilarMissingAssetIs404(t *testing.T) {
	gin.SetMode(gin.TestMode)

	similar := "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
	handler := &AssetHandler{
		assetService: stubAssetService{
			getAssetFn: func(context.Context, uuid.UUID) (*repo.Asset, error) {
				return nil, sql.ErrNoRows
			},
		},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body, err := json.Marshal(dto.SearchAssetsRequestDTO{
		SimilarToAssetID: &similar,
		Pagination:       dto.PaginationDTO{Limit: 20, Offset: 0},
	})
	require.NoError(t, err)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.SearchAssets(ctx)

	require.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestAssetHandlerSearchAssets_SimilarMissingEmbeddingIs409(t *testing.T) {
	gin.SetMode(gin.TestMode)

	queryAsset := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "query.jpg")
	ownerID := int32(1)
	queryAsset.OwnerID = &ownerID
	similar := queryAsset.AssetID.String()
	handler := &AssetHandler{
		assetService: stubAssetService{
			getAssetFn: func(context.Context, uuid.UUID) (*repo.Asset, error) {
				return &queryAsset, nil
			},
			searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
				return assets.SearchBrowseResult{}, assets.ErrEmbeddingMissing
			},
		},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Set("current_user", &auth.UserResponse{UserID: 1, Role: "user"})
	body, err := json.Marshal(dto.SearchAssetsRequestDTO{
		SimilarToAssetID: &similar,
		Pagination:       dto.PaginationDTO{Limit: 20, Offset: 0},
	})
	require.NoError(t, err)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.SearchAssets(ctx)

	require.Equal(t, http.StatusConflict, recorder.Code)
	var response api.ProblemResponse
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, problem.ImageEmbeddingMissing.Type, response.Type)
	require.Equal(t, http.StatusConflict, response.Status)
}

func TestAssetHandlerSearchAssets_SimilarUnavailableIs503(t *testing.T) {
	gin.SetMode(gin.TestMode)

	queryAsset := testHandlerAsset(t, "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa", "query.jpg")
	similar := queryAsset.AssetID.String()
	handler := &AssetHandler{
		assetService: stubAssetService{
			getAssetFn: func(context.Context, uuid.UUID) (*repo.Asset, error) {
				return &queryAsset, nil
			},
			searchBrowseFn: func(context.Context, assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
				return assets.SearchBrowseResult{}, indexing.ErrSemanticSearchUnavailable
			},
		},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body, err := json.Marshal(dto.SearchAssetsRequestDTO{
		SimilarToAssetID: &similar,
		Pagination:       dto.PaginationDTO{Limit: 12, Offset: 0},
	})
	require.NoError(t, err)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search", bytes.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.SearchAssets(ctx)

	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
}

func TestAssetHandlerSearchAssetsByImage_MissingFileIs400(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := &AssetHandler{assetService: stubAssetService{}}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	require.NoError(t, writer.Close())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search/by-image", body)
	ctx.Request.Header.Set("Content-Type", writer.FormDataContentType())

	handler.SearchAssetsByImage(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssetHandlerSearchAssetsByImage_UnavailableIs503(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := &AssetHandler{
		assetService: stubAssetService{
			searchBrowseFn: func(_ context.Context, params assets.SearchAssetsParams) (assets.SearchBrowseResult, error) {
				require.NotEmpty(t, params.QueryImage)
				require.Equal(t, "query.jpg", params.QueryImageFilename)
				require.Nil(t, params.SimilarToAssetID)
				return assets.SearchBrowseResult{}, indexing.ErrSemanticSearchUnavailable
			},
		},
	}
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "query.jpg")
	require.NoError(t, err)
	_, err = part.Write([]byte("fake-image"))
	require.NoError(t, err)
	require.NoError(t, writer.Close())
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/search/by-image", body)
	ctx.Request.Header.Set("Content-Type", writer.FormDataContentType())

	handler.SearchAssetsByImage(ctx)

	require.Equal(t, http.StatusServiceUnavailable, recorder.Code)
}
