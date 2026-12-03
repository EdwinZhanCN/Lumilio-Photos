package system

import (
	"context"
	"errors"
	"net/http"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/work/processing"

	"github.com/danielgtaylor/huma/v2"
)

// The administrator Processing read model and its one command, stage retry.
// Reads use the query-only Catalog and QueueDB readers; retry goes through
// the Catalog writer.

// processingGuards are the guards of the admin group, in order.
var processingGuards = []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized}

// processingReadTimeout bounds each Processing read.
const processingReadTimeout = 10 * time.Second

type processingOutput struct{ Body processing.Summary }

type stageItemsInput struct {
	Stage string `path:"stage" doc:"Stage ID: import, scan, metadata, thumbnails, video, analysis, events, places, text_search, or backup; any other is not found"`
	State string `query:"state" required:"true" enum:"failed,queued" doc:"Item state"`
	Limit int    `query:"limit" default:"50" doc:"Page size; a value outside 1–50 is 50"`
	// Cursor is the next_cursor of the previous page.
	Cursor string `query:"cursor" doc:"Cursor from the previous page"`
}

type stageItemsOutput struct{ Body processing.ItemsPage }

type stageRetryInput struct {
	Stage string `path:"stage" doc:"Stage ID: metadata, thumbnails, video, analysis, events, places, or text_search; import, scan, and backup are not retryable, and any other is not found"`
}

type stageRetryOutput struct{ Body processing.RetryResult }

type diagnosticsInput struct {
	ErrorLimit int `query:"error_limit" default:"5" doc:"Recent error samples per queue; a negative value is 5 and one above 20 is 20"`
}

type diagnosticsOutput struct{ Body DeliveryStatsDTO }

func registerProcessing(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/admin/processing",
		Summary:     "Get processing stages",
		Description: "One card per processing stage in a declared unit, plus overall totals. Catalog facts, with River supplying only running and retryable deliveries; not an atomic cross-database snapshot.",
		Tags:        []string{"Queue"},
		Guards:      processingGuards,
	}, func(ctx context.Context, _ *struct{}) (*processingOutput, error) {
		ctx, cancel := context.WithTimeout(ctx, processingReadTimeout)
		defer cancel()
		summary, err := deps.Processing.Summary(ctx)
		if err != nil {
			return nil, err
		}
		return &processingOutput{Body: summary}, nil
	})

	// The literal diagnostics path comes before the stage paths, for a
	// router that matches in registration order.
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/admin/processing/diagnostics",
		Summary:     "Get processing delivery diagnostics",
		Description: "Disposable River delivery totals and per-queue summaries with recent error samples. Delivery records are not file progress.",
		Tags:        []string{"Queue"},
		Guards:      processingGuards,
	}, func(ctx context.Context, input *diagnosticsInput) (*diagnosticsOutput, error) {
		ctx, cancel := context.WithTimeout(ctx, processingReadTimeout)
		defer cancel()
		deliveries, err := deps.Processing.Deliveries(ctx, processing.ClampErrorSamples(input.ErrorLimit))
		if err != nil {
			return nil, err
		}
		return &diagnosticsOutput{Body: ToDeliveryStatsDTO(deliveries)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/admin/processing/stages/{stage}/items",
		Summary:     "List a processing stage's items",
		Description: "One bounded page of a stage's failed (newest first) or queued (oldest first) subjects. Failures carry reason codes, never raw errors.",
		Tags:        []string{"Queue"},
		Guards:      processingGuards,
	}, func(ctx context.Context, input *stageItemsInput) (*stageItemsOutput, error) {
		ctx, cancel := context.WithTimeout(ctx, processingReadTimeout)
		defer cancel()
		page, err := deps.Processing.Items(ctx, processing.StageID(input.Stage), processing.ItemState(input.State), input.Limit, input.Cursor)
		if errors.Is(err, processing.ErrUnknownStage) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		if err != nil {
			return nil, err
		}
		return &stageItemsOutput{Body: page}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/admin/processing/stages/{stage}/retry",
		Summary:     "Retry a processing stage's failures",
		Description: "Re-requests at most 500 failed subjects of a stage through the Catalog. Import, Scan, and Backup are not retryable here.",
		Tags:        []string{"Queue"},
		Guards:      processingGuards,
	}, func(ctx context.Context, input *stageRetryInput) (*stageRetryOutput, error) {
		if deps.ProcessingRetry == nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusServiceUnavailable, errors.New("processing retry is not configured")))
		}
		result, err := deps.ProcessingRetry.Retry(ctx, processing.StageID(input.Stage))
		switch {
		case errors.Is(err, processing.ErrUnknownStage):
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		case errors.Is(err, processing.ErrStageNotRetryable):
			return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
		case err != nil:
			return nil, err
		}
		return &stageRetryOutput{Body: result}, nil
	})
}
