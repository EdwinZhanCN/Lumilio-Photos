package search

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/search/indexing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the indexing and classifier operations call. They are used
// only when a request arrives, so the spec export registers with a zero
// Deps.
type Deps struct {
	Indexing   indexing.Service
	Classifier indexing.ClassifierService
}

// IndexingStatsInput optionally scopes the indexing stats to one repository.
type IndexingStatsInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
}

// IndexingStatsOutput is the index coverage and queue state.
type IndexingStatsOutput struct {
	Body AssetIndexingStatsResponseDTO
}

// RebuildAssetIndexesInput is an optional rebuild request; no body queues
// the default batch.
type RebuildAssetIndexesInput struct {
	Body *RebuildAssetIndexesRequestDTO
}

// RebuildAssetIndexesOutput is the queued (or skipped) rebuild.
type RebuildAssetIndexesOutput struct {
	Body RebuildAssetIndexesResponseDTO
}

// AssetIndexRebuildInput names a rebuild receipt.
type AssetIndexRebuildInput struct {
	ReceiptID string `path:"receipt_id" format:"uuid" doc:"Rebuild receipt ID"`
}

// AssetIndexRebuildOutput is a rebuild receipt's state.
type AssetIndexRebuildOutput struct {
	Body AssetIndexingRebuildStatusDTO
}

// PreviewClassifierInput is the classifier to evaluate.
type PreviewClassifierInput struct {
	Body ClassifierPreviewRequestDTO
}

// PreviewClassifierOutput is the ranked matches.
type PreviewClassifierOutput struct {
	Body ClassifierPreviewResponseDTO
}

// defaultRebuildLimit is the page size of a rebuild that names none.
const defaultRebuildLimit = 200

// Register adds the indexing and classifier operations to api.
func Register(api huma.API, deps Deps) {
	registerIndexing(api, deps)
	registerClassifier(api, deps)
}

func registerIndexing(api huma.API, deps Deps) {
	// The asset group's optional authentication, then the route's own
	// administrator check.
	guards := []httpx.Guard{httpx.Initialized, httpx.OptionalAuth, httpx.Auth, httpx.Admin}
	internal := httpx.Problem{Status: http.StatusInternalServerError, Description: "Internal server error"}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/indexing/stats",
		Summary:     "Get asset indexing stats",
		Description: "Return indexing coverage and queued job counts for photo AI tasks.",
		Tags:        []string{"assets"},
		Guards:      guards,
		Success:     "Indexing stats retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid repository ID"},
			internal,
		},
	}, func(ctx context.Context, input *IndexingStatsInput) (*IndexingStatsOutput, error) {
		var repositoryID *string
		if input.RepositoryID != "" {
			repositoryID = &input.RepositoryID
		}
		stats, err := deps.Indexing.GetIndexingStats(ctx, repositoryID)
		if err != nil {
			return nil, err
		}
		return &IndexingStatsOutput{Body: toIndexingStatsResponseDTO(stats)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/indexing/rebuild",
		Summary:     "Queue asset index rebuild",
		Description: "Queue a background batch that backfills AI indexing for existing photos.",
		Tags:        []string{"assets"},
		Guards:      guards,
		Success:     "Reindex job queued successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request parameters"},
			internal,
		},
	}, func(ctx context.Context, input *RebuildAssetIndexesInput) (*RebuildAssetIndexesOutput, error) {
		var request RebuildAssetIndexesRequestDTO
		if input.Body != nil {
			request = *input.Body
		}
		if request.RepositoryID != "" {
			if _, err := uuid.Parse(request.RepositoryID); err != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
		}
		tasks, err := parseIndexingTasks(request.Tasks)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}

		var repositoryID *string
		if trimmed := strings.TrimSpace(request.RepositoryID); trimmed != "" {
			repositoryID = &trimmed
		}
		missingOnly := true
		if request.MissingOnly != nil {
			missingOnly = *request.MissingOnly
		}
		resetSemantic := false
		if request.ResetSemantic != nil {
			resetSemantic = *request.ResetSemantic
		}
		limit := request.Limit
		if limit == 0 {
			limit = defaultRebuildLimit
		}

		result, err := deps.Indexing.EnqueueReindexAssets(ctx, indexing.ReindexAssetsInput{
			RepositoryID:  repositoryID,
			Tasks:         tasks,
			Limit:         limit,
			MissingOnly:   missingOnly,
			ResetSemantic: resetSemantic,
		})
		if err != nil {
			if errors.Is(err, indexing.ErrSemanticResetRequiresGlobalScope) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}

		requestedTasks := make([]string, 0, len(result.Requested))
		for _, task := range result.Requested {
			requestedTasks = append(requestedTasks, string(task))
		}
		disabledTasks := make([]string, 0, len(result.Disabled))
		for _, task := range result.Disabled {
			disabledTasks = append(disabledTasks, string(task))
		}
		status := "queued"
		message := "Index rebuild job queued successfully"
		if result.ReceiptID == uuid.Nil && len(result.Requested) == 0 {
			status = "skipped"
			message = "All requested indexing tasks are disabled in ML settings"
		}
		receiptID := ""
		if result.ReceiptID != uuid.Nil {
			receiptID = result.ReceiptID.String()
		}
		return &RebuildAssetIndexesOutput{Body: RebuildAssetIndexesResponseDTO{
			Status:         status,
			Message:        message,
			ReceiptID:      receiptID,
			RequestedTasks: requestedTasks,
			DisabledTasks:  disabledTasks,
			Limit:          result.Limit,
			MissingOnly:    result.MissingOnly,
			RepositoryID:   result.RepositoryID,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/indexing/rebuild/{receipt_id}",
		Summary:     "Get asset index rebuild status",
		Description: "Report whether a rebuild receipt is pending, completed, or failed. A receipt completes only after every page was requested and every enrichment stage it requested was applied.",
		Tags:        []string{"assets"},
		Guards:      guards,
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid receipt ID"},
			{Status: http.StatusNotFound, Description: "Rebuild receipt not found"},
			internal,
		},
	}, func(ctx context.Context, input *AssetIndexRebuildInput) (*AssetIndexRebuildOutput, error) {
		receiptID, err := uuid.Parse(input.ReceiptID)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		status, err := deps.Indexing.GetReindexReceipt(ctx, receiptID)
		if errors.Is(err, indexing.ErrReindexReceiptNotFound) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		if err != nil {
			return nil, err
		}
		return &AssetIndexRebuildOutput{Body: AssetIndexingRebuildStatusDTO{
			ReceiptID:     status.ReceiptID.String(),
			State:         status.State,
			TerminalError: status.TerminalError,
		}}, nil
	})
}

func registerClassifier(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/classifiers/preview",
		Summary:     "Preview a zero-shot classifier",
		Description: "Embed positive/negative prompts with Image Semantic Analysis and return catalog assets whose contrastive score exceeds the threshold. Used to tune prompts and thresholds before persisting a smart album. Requires the semantic embedding pipeline and a reachable semantic text-embed task.",
		Tags:        []string{"classifiers"},
		Guards:      []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized},
		Success:     "Preview matches retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusServiceUnavailable, Description: "Classification unavailable"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *PreviewClassifierInput) (*PreviewClassifierOutput, error) {
		request := input.Body
		for index, prompt := range request.PositivePrompts {
			if prompt == "" {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, fmt.Errorf("positive_prompts[%d] is empty", index)))
			}
		}
		matches, err := deps.Classifier.Preview(ctx, request.PositivePrompts, request.NegativePrompts, request.Threshold, request.Limit)
		if err != nil {
			if errors.Is(err, indexing.ErrSemanticSearchUnavailable) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusServiceUnavailable, err))
			}
			return nil, err
		}
		response := ClassifierPreviewResponseDTO{
			Count:   len(matches),
			Matches: make([]ClassifierPreviewMatchDTO, 0, len(matches)),
		}
		for _, match := range matches {
			response.Matches = append(response.Matches, ClassifierPreviewMatchDTO{AssetID: match.AssetID.String(), Score: match.Score})
		}
		return &PreviewClassifierOutput{Body: response}, nil
	})
}

// parseIndexingTasks reads the requested indexing tasks, in any case; none
// means every task. BioCLIP is rebuilt per album, never here.
func parseIndexingTasks(tasks []string) ([]indexing.Task, error) {
	if len(tasks) == 0 {
		return nil, nil
	}
	result := make([]indexing.Task, 0, len(tasks))
	for _, rawTask := range tasks {
		task := indexing.Task(strings.ToLower(strings.TrimSpace(rawTask)))
		switch task {
		case indexing.TaskSemanticImage,
			indexing.TaskOCR,
			indexing.TaskFaceRecognition,
			indexing.TaskVideoSemantic:
			result = append(result, task)
		case indexing.TaskBioCLIP:
			return nil, fmt.Errorf("bioclip indexing is album-scoped")
		default:
			return nil, fmt.Errorf("invalid indexing task: %s", rawTask)
		}
	}
	return result, nil
}

func toIndexingStatsResponseDTO(stats indexing.Stats) AssetIndexingStatsResponseDTO {
	task := func(stats indexing.TaskStats) AssetIndexingTaskStatsDTO {
		return AssetIndexingTaskStatsDTO{
			IndexedCount: int(stats.IndexedCount),
			QueuedJobs:   int(stats.QueuedJobs),
			TotalCount:   int(stats.TotalCount),
		}
	}
	return AssetIndexingStatsResponseDTO{
		PhotoTotal:  int(stats.PhotoTotal),
		VideoTotal:  int(stats.VideoTotal),
		ReindexJobs: int(stats.ReindexJobs),
		Tasks: AssetIndexingTaskSetStatsDTO{
			Semantic:      task(stats.Tasks.Semantic),
			BioCLIP:       task(stats.Tasks.BioCLIP),
			OCR:           task(stats.Tasks.OCR),
			Face:          task(stats.Tasks.Face),
			VideoSemantic: task(stats.Tasks.VideoSemantic),
		},
	}
}
