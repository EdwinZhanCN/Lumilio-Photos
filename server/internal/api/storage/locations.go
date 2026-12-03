package storage

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
)

type locationPath struct {
	ID string `path:"id" doc:"Storage Location UUID"`
}

type detachLocationInput struct {
	ID             string `path:"id" doc:"Storage Location UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
}

type locationImpactOutput struct {
	Body StorageLocationRemovalImpactDTO
}

type detachLocationOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           httpx.SuccessResponse
}

func registerLocations(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/storage/locations/{id}/detach-impact",
		Summary: "Preview Storage Location detach impact",
		Tags:    storageTags,
		Guards:  adminGuards,
	}, func(ctx context.Context, input *locationPath) (*locationImpactOutput, error) {
		impact, err := deps.Repositories.PreviewStorageLocationRemoval(ctx, strings.TrimSpace(input.ID))
		if err != nil {
			return nil, httpx.Fail(ctx, notFoundOr(err, http.StatusInternalServerError))
		}
		return &locationImpactOutput{Body: StorageLocationRemovalImpactDTO{
			StorageLocationID:    impact.StorageLocationID,
			StorageLocationName:  impact.StorageLocationName,
			Kind:                 string(impact.Kind),
			RepositoryCount:      impact.RepositoryCount,
			ActiveOperationCount: impact.ActiveOperationCount,
			CanRemove:            impact.CanRemove,
			BlockingReason:       impact.BlockingReason,
			FilesPreserved:       impact.FilesPreserved,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/locations/{id}/detach",
		Summary:     "Detach Storage Location registration",
		Description: "Remove an empty, idle external Storage Location from Lumilio. Original files are preserved.",
		Tags:        storageTags,
		Guards:      adminGuards,
	}, func(ctx context.Context, input *detachLocationInput) (*detachLocationOutput, error) {
		id := strings.TrimSpace(input.ID)
		if _, err := deps.Repositories.GetStorageLocation(ctx, id); err != nil {
			return nil, httpx.Fail(ctx, notFoundOr(err, http.StatusBadRequest))
		}
		requestID := requestKey(input.IdempotencyKey)
		if err := deps.Repositories.DeleteStorageLocation(ctx, id, lifecycleRequest(ctx, requestID)); err != nil {
			if errors.Is(err, storage.ErrStorageLocationNotRemovable) ||
				errors.Is(err, storage.ErrStorageLocationInUse) || errors.Is(err, storage.ErrRepositoryBusy) {
				return nil, keyed(ctx, requestID, problem.About(http.StatusConflict, err))
			}
			return nil, keyed(ctx, requestID, problem.About(http.StatusInternalServerError, err))
		}
		return &detachLocationOutput{
			IdempotencyKey: requestID,
			Body:           httpx.SuccessResponse{Message: "Storage Location registration removed; files were preserved"},
		}, nil
	})
}
