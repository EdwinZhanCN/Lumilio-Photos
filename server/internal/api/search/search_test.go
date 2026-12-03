package search

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"server/internal/api/httpx"
	"server/internal/search/indexing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeIndexing answers the indexing operations; a method the test does not
// set panics through the embedded nil interface.
type fakeIndexing struct {
	indexing.Service
	stats   func(repositoryID *string) (indexing.Stats, error)
	enqueue func(input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error)
	receipt func(receiptID uuid.UUID) (indexing.ReindexReceiptStatus, error)
}

func (f fakeIndexing) GetIndexingStats(_ context.Context, repositoryID *string) (indexing.Stats, error) {
	return f.stats(repositoryID)
}

func (f fakeIndexing) EnqueueReindexAssets(_ context.Context, input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
	return f.enqueue(input)
}

func (f fakeIndexing) GetReindexReceipt(_ context.Context, receiptID uuid.UUID) (indexing.ReindexReceiptStatus, error) {
	return f.receipt(receiptID)
}

type fakeClassifier struct {
	indexing.ClassifierService
	preview func(positive, negative []string, threshold float64, limit int) ([]indexing.ClassifierPreviewMatch, error)
}

func (f fakeClassifier) Preview(_ context.Context, positive, negative []string, threshold float64, limit int) ([]indexing.ClassifierPreviewMatch, error) {
	return f.preview(positive, negative, threshold, limit)
}

func newTestAPI(t *testing.T, deps Deps) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	Register(api, deps)
	return api
}

func unexpectedEnqueue(t *testing.T) func(indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
	return func(indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
		t.Fatal("the rebuild must be refused before it is queued")
		return indexing.ReindexAssetsJobResult{}, nil
	}
}

func TestIndexingStatsReportsEveryTask(t *testing.T) {
	repositoryID := "550e8400-e29b-41d4-a716-446655440000"
	api := newTestAPI(t, Deps{Indexing: fakeIndexing{stats: func(requested *string) (indexing.Stats, error) {
		require.NotNil(t, requested)
		require.Equal(t, repositoryID, *requested)
		stats := indexing.Stats{PhotoTotal: 240, ReindexJobs: 2}
		stats.Tasks.Semantic = indexing.TaskStats{IndexedCount: 120, QueuedJobs: 4, TotalCount: 240}
		stats.Tasks.BioCLIP = indexing.TaskStats{IndexedCount: 80, QueuedJobs: 5, TotalCount: 90}
		stats.Tasks.OCR = indexing.TaskStats{IndexedCount: 110, QueuedJobs: 3, TotalCount: 240}
		stats.Tasks.Face = indexing.TaskStats{IndexedCount: 60, QueuedJobs: 1, TotalCount: 240}
		return stats, nil
	}}})

	response := api.Get("/api/v1/assets/indexing/stats?repository_id=" + repositoryID)
	require.Equal(t, http.StatusOK, response.Code)
	var body AssetIndexingStatsResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, 240, body.PhotoTotal)
	require.Equal(t, 2, body.ReindexJobs)
	require.Equal(t, AssetIndexingTaskStatsDTO{IndexedCount: 120, QueuedJobs: 4, TotalCount: 240}, body.Tasks.Semantic)
	require.Equal(t, AssetIndexingTaskStatsDTO{IndexedCount: 80, QueuedJobs: 5, TotalCount: 90}, body.Tasks.BioCLIP)
	require.Equal(t, AssetIndexingTaskStatsDTO{IndexedCount: 110, QueuedJobs: 3, TotalCount: 240}, body.Tasks.OCR)
	require.Equal(t, AssetIndexingTaskStatsDTO{IndexedCount: 60, QueuedJobs: 1, TotalCount: 240}, body.Tasks.Face)

	api = newTestAPI(t, Deps{Indexing: fakeIndexing{stats: func(requested *string) (indexing.Stats, error) {
		require.Nil(t, requested)
		return indexing.Stats{}, nil
	}}})
	require.Equal(t, http.StatusOK, api.Get("/api/v1/assets/indexing/stats").Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/indexing/stats?repository_id=not-a-uuid").Code)
}

func TestRebuildWithoutABodyQueuesTheDefaultBatch(t *testing.T) {
	receiptID := uuid.New()
	enqueue := func(input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
		require.Nil(t, input.RepositoryID)
		require.Nil(t, input.Tasks)
		require.Equal(t, 200, input.Limit)
		require.True(t, input.MissingOnly)
		require.False(t, input.ResetSemantic)
		return indexing.ReindexAssetsJobResult{
			ReceiptID:   receiptID,
			Requested:   []indexing.Task{indexing.TaskSemanticImage, indexing.TaskOCR},
			Limit:       input.Limit,
			MissingOnly: input.MissingOnly,
		}, nil
	}
	api := newTestAPI(t, Deps{Indexing: fakeIndexing{enqueue: enqueue}})

	for _, response := range []*http.Response{
		api.Post("/api/v1/assets/indexing/rebuild").Result(),
		api.Post("/api/v1/assets/indexing/rebuild", map[string]any{}).Result(),
	} {
		require.Equal(t, http.StatusOK, response.StatusCode)
		var body RebuildAssetIndexesResponseDTO
		require.NoError(t, json.NewDecoder(response.Body).Decode(&body))
		require.Equal(t, "queued", body.Status)
		require.Equal(t, receiptID.String(), body.ReceiptID)
		require.Equal(t, 200, body.Limit)
		require.True(t, body.MissingOnly)
		require.Equal(t, []string{"semantic", "ocr"}, body.RequestedTasks)
	}
}

func TestRebuildNormalizesTasks(t *testing.T) {
	receiptID := uuid.New()
	repositoryID := "550e8400-e29b-41d4-a716-446655440000"
	api := newTestAPI(t, Deps{Indexing: fakeIndexing{enqueue: func(input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
		require.NotNil(t, input.RepositoryID)
		require.Equal(t, repositoryID, *input.RepositoryID)
		require.Equal(t, []indexing.Task{indexing.TaskSemanticImage, indexing.TaskOCR}, input.Tasks)
		require.Equal(t, 500, input.Limit)
		require.False(t, input.MissingOnly)
		return indexing.ReindexAssetsJobResult{
			ReceiptID: receiptID, Requested: input.Tasks, Limit: input.Limit,
			MissingOnly: input.MissingOnly, RepositoryID: input.RepositoryID,
		}, nil
	}}})

	response := api.Post("/api/v1/assets/indexing/rebuild", map[string]any{
		"repository_id": repositoryID,
		"tasks":         []string{" semantic ", "OCR"},
		"limit":         500,
		"missing_only":  false,
	})
	require.Equal(t, http.StatusOK, response.Code)
	var body RebuildAssetIndexesResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, receiptID.String(), body.ReceiptID)
	require.Equal(t, 500, body.Limit)
	require.False(t, body.MissingOnly)
	require.Equal(t, repositoryID, *body.RepositoryID)
	require.Equal(t, []string{"semantic", "ocr"}, body.RequestedTasks)
}

func TestRebuildRefusesBadRequests(t *testing.T) {
	api := newTestAPI(t, Deps{Indexing: fakeIndexing{enqueue: unexpectedEnqueue(t)}})
	for name, request := range map[string]map[string]any{
		"unknown task":            {"tasks": []string{"semantic", "bogus"}},
		"album-scoped BioCLIP":    {"tasks": []string{"bioclip"}},
		"repository not a UUID":   {"repository_id": "not-a-uuid"},
		"limit past the maximum":  {"limit": 999},
		"limit below the minimum": {"limit": 0},
	} {
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/indexing/rebuild", request).Code, name)
	}

	api = newTestAPI(t, Deps{Indexing: fakeIndexing{enqueue: func(indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
		return indexing.ReindexAssetsJobResult{}, indexing.ErrSemanticResetRequiresGlobalScope
	}}})
	response := api.Post("/api/v1/assets/indexing/rebuild", map[string]any{
		"repository_id": "550e8400-e29b-41d4-a716-446655440000", "tasks": []string{"semantic"}, "reset_semantic": true,
	})
	require.Equal(t, http.StatusBadRequest, response.Code)
}

func TestRebuildReportsDisabledTasksAsSkipped(t *testing.T) {
	api := newTestAPI(t, Deps{Indexing: fakeIndexing{enqueue: func(input indexing.ReindexAssetsInput) (indexing.ReindexAssetsJobResult, error) {
		return indexing.ReindexAssetsJobResult{Disabled: []indexing.Task{indexing.TaskOCR}, Limit: input.Limit, MissingOnly: true}, nil
	}}})
	response := api.Post("/api/v1/assets/indexing/rebuild", map[string]any{"tasks": []string{"ocr"}})
	require.Equal(t, http.StatusOK, response.Code)
	var body RebuildAssetIndexesResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "skipped", body.Status)
	require.Empty(t, body.ReceiptID)
	require.Equal(t, []string{"ocr"}, body.DisabledTasks)
	require.Equal(t, []string{}, body.RequestedTasks)
}

func TestRebuildReceiptReportsItsState(t *testing.T) {
	receiptID := uuid.New()
	api := newTestAPI(t, Deps{Indexing: fakeIndexing{receipt: func(requested uuid.UUID) (indexing.ReindexReceiptStatus, error) {
		if requested != receiptID {
			return indexing.ReindexReceiptStatus{}, indexing.ErrReindexReceiptNotFound
		}
		return indexing.ReindexReceiptStatus{ReceiptID: receiptID, State: "completed"}, nil
	}}})

	response := api.Get("/api/v1/assets/indexing/rebuild/" + receiptID.String())
	require.Equal(t, http.StatusOK, response.Code)
	var body AssetIndexingRebuildStatusDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, receiptID.String(), body.ReceiptID)
	require.Equal(t, "completed", body.State)

	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/assets/indexing/rebuild/"+uuid.NewString()).Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/indexing/rebuild/not-a-uuid").Code)
}

func TestClassifierPreview(t *testing.T) {
	assetID := uuid.New()
	api := newTestAPI(t, Deps{Classifier: fakeClassifier{preview: func(positive, negative []string, threshold float64, limit int) ([]indexing.ClassifierPreviewMatch, error) {
		require.Equal(t, []string{"a cat"}, positive)
		require.Nil(t, negative)
		require.Zero(t, threshold)
		require.Zero(t, limit)
		return []indexing.ClassifierPreviewMatch{{AssetID: assetID, Score: 0.4}}, nil
	}}})

	response := api.Post("/api/v1/classifiers/preview", map[string]any{"positive_prompts": []string{"a cat"}})
	require.Equal(t, http.StatusOK, response.Code)
	var body ClassifierPreviewResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, 1, body.Count)
	require.Equal(t, []ClassifierPreviewMatchDTO{{AssetID: assetID.String(), Score: 0.4}}, body.Matches)

	for name, request := range map[string]map[string]any{
		"no prompts":   {},
		"empty list":   {"positive_prompts": []string{}},
		"empty prompt": {"positive_prompts": []string{"a cat", ""}},
	} {
		require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/classifiers/preview", request).Code, name)
	}

	api = newTestAPI(t, Deps{Classifier: fakeClassifier{preview: func([]string, []string, float64, int) ([]indexing.ClassifierPreviewMatch, error) {
		return nil, indexing.ErrSemanticSearchUnavailable
	}}})
	require.Equal(t, http.StatusServiceUnavailable, api.Post("/api/v1/classifiers/preview", map[string]any{"positive_prompts": []string{"a cat"}}).Code)
}
