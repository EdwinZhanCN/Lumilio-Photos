package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"server/internal/api/dto"
	"server/internal/search/indexing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type stubAssetIndexingService struct {
	indexing.Service
	getIndexingStatsFn   func(ctx context.Context, repositoryID *string) (indexing.Stats, error)
	enqueueReindexAssets func(ctx context.Context, input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error)
	getReindexReceipt    func(ctx context.Context, receiptID uuid.UUID) (indexing.ReindexReceiptStatus, error)
}

func (s stubAssetIndexingService) GetReindexReceipt(ctx context.Context, receiptID uuid.UUID) (indexing.ReindexReceiptStatus, error) {
	return s.getReindexReceipt(ctx, receiptID)
}

func (s stubAssetIndexingService) GetIndexingStats(ctx context.Context, repositoryID *string) (indexing.Stats, error) {
	return s.getIndexingStatsFn(ctx, repositoryID)
}

func (s stubAssetIndexingService) EnqueueReindexAssets(ctx context.Context, input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
	return s.enqueueReindexAssets(ctx, input)
}

func TestAssetHandlerGetIndexingStats_ReturnsStats(t *testing.T) {
	gin.SetMode(gin.TestMode)

	repositoryID := "550e8400-e29b-41d4-a716-446655440000"
	handler := &AssetHandler{
		indexingService: stubAssetIndexingService{
			getIndexingStatsFn: func(ctx context.Context, requestRepositoryID *string) (indexing.Stats, error) {
				require.NotNil(t, requestRepositoryID)
				require.Equal(t, repositoryID, *requestRepositoryID)

				stats := indexing.Stats{
					PhotoTotal:  240,
					ReindexJobs: 2,
				}
				stats.Tasks.Semantic = indexing.TaskStats{IndexedCount: 120, QueuedJobs: 4, TotalCount: 240}
				stats.Tasks.BioCLIP = indexing.TaskStats{IndexedCount: 80, QueuedJobs: 5, TotalCount: 90}
				stats.Tasks.OCR = indexing.TaskStats{IndexedCount: 110, QueuedJobs: 3, TotalCount: 240}
				stats.Tasks.Face = indexing.TaskStats{IndexedCount: 60, QueuedJobs: 1, TotalCount: 240}
				return stats, nil
			},
		},
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/assets/indexing/stats?repository_id="+repositoryID, nil)

	handler.GetIndexingStats(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.AssetIndexingStatsResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, 240, response.PhotoTotal)
	require.Equal(t, 2, response.ReindexJobs)
	require.Equal(t, 120, response.Tasks.Semantic.IndexedCount)
	require.Equal(t, 4, response.Tasks.Semantic.QueuedJobs)
	require.Equal(t, 240, response.Tasks.Semantic.TotalCount)
	require.Equal(t, 80, response.Tasks.BioCLIP.IndexedCount)
	require.Equal(t, 5, response.Tasks.BioCLIP.QueuedJobs)
	require.Equal(t, 90, response.Tasks.BioCLIP.TotalCount)
	require.Equal(t, 110, response.Tasks.OCR.IndexedCount)
	require.Equal(t, 3, response.Tasks.OCR.QueuedJobs)
	require.Equal(t, 240, response.Tasks.OCR.TotalCount)
	require.Equal(t, 60, response.Tasks.Face.IndexedCount)
	require.Equal(t, 1, response.Tasks.Face.QueuedJobs)
	require.Equal(t, 240, response.Tasks.Face.TotalCount)
}

func TestAssetHandlerGetIndexingStats_RejectsInvalidRepositoryID(t *testing.T) {
	gin.SetMode(gin.TestMode)

	handler := &AssetHandler{
		indexingService: stubAssetIndexingService{
			getIndexingStatsFn: func(ctx context.Context, repositoryID *string) (indexing.Stats, error) {
				t.Fatal("service should not be called for invalid repository IDs")
				return indexing.Stats{}, nil
			},
		},
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/assets/indexing/stats?repository_id=not-a-uuid", nil)

	handler.GetIndexingStats(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssetHandlerRebuildAssetIndexes_QueuesDefaultBatch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	receiptID := uuid.New()

	handler := &AssetHandler{
		indexingService: stubAssetIndexingService{
			enqueueReindexAssets: func(ctx context.Context, input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
				require.Nil(t, input.RepositoryID)
				require.Nil(t, input.Tasks)
				require.Equal(t, 200, input.Limit)
				require.True(t, input.MissingOnly)

				return indexing.ReindexAssetsJobResult{
					ReceiptID:   receiptID,
					Requested:   []indexing.Task{indexing.TaskSemanticImage, indexing.TaskOCR},
					Limit:       input.Limit,
					MissingOnly: input.MissingOnly,
				}, nil
			},
		},
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/indexing/rebuild", bytes.NewReader([]byte("{}")))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.RebuildAssetIndexes(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.RebuildAssetIndexesResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, "queued", response.Status)
	require.Equal(t, receiptID.String(), response.ReceiptID)
	require.Equal(t, 200, response.Limit)
	require.True(t, response.MissingOnly)
	require.Equal(t, []string{"semantic", "ocr"}, response.RequestedTasks)
}

func TestAssetHandlerRebuildAssetIndexes_NormalizesTasksAndLimit(t *testing.T) {
	receiptID := uuid.New()
	gin.SetMode(gin.TestMode)

	repositoryID := "550e8400-e29b-41d4-a716-446655440000"
	requestBody, err := json.Marshal(dto.RebuildAssetIndexesRequestDTO{
		RepositoryID: repositoryID,
		Tasks:        []string{" semantic ", "OCR"},
		Limit:        999,
		MissingOnly:  boolPtr(false),
	})
	require.NoError(t, err)

	handler := &AssetHandler{
		indexingService: stubAssetIndexingService{
			enqueueReindexAssets: func(ctx context.Context, input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
				require.NotNil(t, input.RepositoryID)
				require.Equal(t, repositoryID, *input.RepositoryID)
				require.Equal(t, []indexing.Task{
					indexing.TaskSemanticImage,
					indexing.TaskOCR,
				}, input.Tasks)
				require.Equal(t, 500, input.Limit)
				require.False(t, input.MissingOnly)

				return indexing.ReindexAssetsJobResult{
					ReceiptID:    receiptID,
					Requested:    input.Tasks,
					Limit:        input.Limit,
					MissingOnly:  input.MissingOnly,
					RepositoryID: input.RepositoryID,
				}, nil
			},
		},
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/indexing/rebuild", bytes.NewReader(requestBody))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.RebuildAssetIndexes(ctx)

	require.Equal(t, http.StatusOK, recorder.Code)

	var response dto.RebuildAssetIndexesResponseDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, receiptID.String(), response.ReceiptID)
	require.Equal(t, 500, response.Limit)
	require.False(t, response.MissingOnly)
	require.Equal(t, repositoryID, *response.RepositoryID)
	require.Equal(t, []string{"semantic", "ocr"}, response.RequestedTasks)
}

func TestAssetHandlerRebuildAssetIndexes_RejectsInvalidTask(t *testing.T) {
	gin.SetMode(gin.TestMode)

	requestBody, err := json.Marshal(dto.RebuildAssetIndexesRequestDTO{
		Tasks: []string{"semantic", "bogus"},
	})
	require.NoError(t, err)

	handler := &AssetHandler{
		indexingService: stubAssetIndexingService{
			enqueueReindexAssets: func(ctx context.Context, input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
				t.Fatal("service should not be called for invalid tasks")
				return indexing.ReindexAssetsJobResult{}, nil
			},
		},
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/indexing/rebuild", bytes.NewReader(requestBody))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.RebuildAssetIndexes(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssetHandlerRebuildAssetIndexes_RejectsBioClipTask(t *testing.T) {
	gin.SetMode(gin.TestMode)

	requestBody, err := json.Marshal(dto.RebuildAssetIndexesRequestDTO{
		Tasks: []string{"bioclip"},
	})
	require.NoError(t, err)

	handler := &AssetHandler{
		indexingService: stubAssetIndexingService{
			enqueueReindexAssets: func(ctx context.Context, input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
				t.Fatal("service should not be called for album-scoped BioCLIP tasks")
				return indexing.ReindexAssetsJobResult{}, nil
			},
		},
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/indexing/rebuild", bytes.NewReader(requestBody))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.RebuildAssetIndexes(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func TestAssetHandlerRebuildAssetIndexes_RejectsRepositoryScopedSemanticReset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	repositoryID := "550e8400-e29b-41d4-a716-446655440000"
	requestBody, err := json.Marshal(dto.RebuildAssetIndexesRequestDTO{
		RepositoryID:  repositoryID,
		Tasks:         []string{"semantic"},
		ResetSemantic: boolPtr(true),
	})
	require.NoError(t, err)

	handler := &AssetHandler{
		indexingService: stubAssetIndexingService{
			enqueueReindexAssets: func(context.Context, indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
				return indexing.ReindexAssetsJobResult{}, indexing.ErrSemanticResetRequiresGlobalScope
			},
		},
	}

	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/v1/assets/indexing/rebuild", bytes.NewReader(requestBody))
	ctx.Request.Header.Set("Content-Type", "application/json")

	handler.RebuildAssetIndexes(ctx)

	require.Equal(t, http.StatusBadRequest, recorder.Code)
}

func boolPtr(value bool) *bool {
	return &value
}

func TestAssetHandlerGetAssetIndexRebuild_ReportsReceiptState(t *testing.T) {
	gin.SetMode(gin.TestMode)
	receiptID := uuid.New()
	handler := &AssetHandler{indexingService: stubAssetIndexingService{
		getReindexReceipt: func(_ context.Context, requested uuid.UUID) (indexing.ReindexReceiptStatus, error) {
			if requested != receiptID {
				return indexing.ReindexReceiptStatus{}, indexing.ErrReindexReceiptNotFound
			}
			return indexing.ReindexReceiptStatus{ReceiptID: receiptID, State: "completed"}, nil
		},
	}}
	get := func(id string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Params = gin.Params{{Key: "receipt_id", Value: id}}
		ctx.Request = httptest.NewRequest(http.MethodGet, "/api/v1/assets/indexing/rebuild/"+id, nil)
		handler.GetAssetIndexRebuild(ctx)
		return recorder
	}

	recorder := get(receiptID.String())
	require.Equal(t, http.StatusOK, recorder.Code)
	var response dto.AssetIndexingRebuildStatusDTO
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &response))
	require.Equal(t, receiptID.String(), response.ReceiptID)
	require.Equal(t, "completed", response.State)

	require.Equal(t, http.StatusNotFound, get(uuid.NewString()).Code)
	require.Equal(t, http.StatusBadRequest, get("not-a-uuid").Code)
}
