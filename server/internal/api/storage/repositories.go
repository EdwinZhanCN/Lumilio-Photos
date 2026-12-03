package storage

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/storagestate"

	"github.com/danielgtaylor/huma/v2"
)

type repositoryPath struct {
	ID string `path:"id" doc:"Repository UUID"`
}

type createRepositoryInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           CreateRepositoryRequestDTO
}

type createRepositoryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           CreateRepositoryResponseDTO
}

type assessInput struct{ Body StorageAssessmentRequestDTO }

type assessOutput struct{ Body StorageAssessmentDTO }

type renameInput struct {
	ID             string `path:"id" doc:"Repository UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           RenameRepositoryRequestDTO
}

type renameOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           RenameRepositoryResponseDTO
}

type removalImpactOutput struct{ Body RepositoryRemovalImpactDTO }

type detachInput struct {
	ID             string `path:"id" doc:"Repository UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           RemoveRepositoryRequestDTO
}

type detachOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           DetachRepositoryResponseDTO
}

func registerRepositories(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/repositories",
		Summary:     "Create repository",
		Description: "Create a repository in an explicit direct-child storage folder below a registered Storage Location. Empty storage_location_id selects the configured default. Existing .lumiliorepo targets are returned as structured recovery facts and are never opened implicitly.",
		Tags:        repoTags,
		Guards:      createGuards,
		Success:     "Repository created successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
			documented(http.StatusConflict, "Repository conflict or typed storage refusal (confirmation required, stale assessment, unsupported filesystem, not a mounted volume, observation unknown, permission denied, materialization required)"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *createRepositoryInput) (*createRepositoryOutput, error) {
		request := input.Body
		if err := optionalOneOf(ctx, "role", request.Role, "primary", "regular"); err != nil {
			return nil, err
		}
		if err := optionalOneOf(ctx, "storage_strategy", request.StorageStrategy, storageStrategies...); err != nil {
			return nil, err
		}
		if err := storage.ValidateRepositoryName(request.Name); err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		role := repositoryRole(request.Role)
		if role == storagestate.RepoRolePrimary {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("primary repository must be created through setup")))
		}
		if err := storage.ValidateRepositoryDirectoryName(request.DirectoryName); err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		ownerID, err := hostOwner(ctx, deps)
		if err != nil {
			return nil, err
		}
		requestID := requestKey(input.IdempotencyKey)
		result, err := deps.Repositories.CreateRepository(ctx, storage.CreateRepositorySpec{
			RequestID:         requestID,
			Actor:             actor(ctx, "web:admin"),
			ActorUserID:       adminID(ctx),
			HostInstanceID:    hostInstanceID(),
			Name:              request.Name,
			DirectoryName:     request.DirectoryName,
			Role:              role,
			StorageLocationID: strings.TrimSpace(request.StorageLocationID),
			OwnerID:           ownerID,
			StorageStrategy:   request.StorageStrategy,
			AssessmentToken:   request.AssessmentToken,
			AcknowledgedRisks: request.AcknowledgedRisks,
		})
		if err != nil {
			return nil, keyed(ctx, requestID, createFailure(err))
		}
		return &createRepositoryOutput{IdempotencyKey: requestID, Body: CreateRepositoryResponseDTO{
			Repository:        toRepositoryDTO(result.Repository),
			AcknowledgedRisks: storage.RiskCodes(result.AcknowledgedRisks),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/assessments",
		Summary:     "Assess a Repository create target",
		Description: "Read-only review of the direct-child folder a create command would use below a registered Storage Location: support, typed refusal, the risks the administrator must acknowledge, and the token those acknowledgements are bound to. Capacity changes keep the token valid; a changed mount, marker, or risk set invalidates it. No path is accepted or returned.",
		Tags:        repoTags,
		Guards:      createGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
			documented(http.StatusConflict, "Storage Location or storage folder conflict"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *assessInput) (*assessOutput, error) {
		assessment, err := deps.Repositories.AssessCreateTarget(ctx, storage.AssessCreateTargetRequest{
			Intent:            storage.StorageIntent(input.Body.Intent),
			StorageLocationID: strings.TrimSpace(input.Body.StorageLocationID),
			DirectoryName:     input.Body.DirectoryName,
		})
		if err != nil {
			return nil, httpx.Fail(ctx, createFailure(err))
		}
		return &assessOutput{Body: ToStorageAssessmentDTO(assessment)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/rename",
		Summary:     "Rename repository",
		Description: "Change the display name without changing identity, path, storage strategy, duplicate handling, owner, role, or root.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad Request"),
			documented(http.StatusNotFound, "Not Found"),
			documented(http.StatusConflict, "Action withheld by the role-aware policy, Repository busy, ownership held elsewhere, identity mismatch, or a reused Idempotency-Key with another payload"),
		},
	}, func(ctx context.Context, input *renameInput) (*renameOutput, error) {
		requestID := requestKey(input.IdempotencyKey)
		renamed, err := deps.Repositories.RenameRepository(ctx, strings.TrimSpace(input.ID), input.Body.Name, lifecycleRequest(ctx, requestID))
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, keyed(ctx, requestID, problem.About(http.StatusNotFound, err))
			}
			if failure, ok := commandFailure(err); ok {
				return nil, keyed(ctx, requestID, failure)
			}
			return nil, keyed(ctx, requestID, problem.About(http.StatusBadRequest, err))
		}
		return &renameOutput{IdempotencyKey: requestID, Body: RenameRepositoryResponseDTO{
			Repository: toRepositoryDTO(&renamed.Repository), Operation: toLifecycleReceiptDTO(renamed.Receipt),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/storage/repositories/{id}/detach-impact",
		Summary: "Preview repository detach impact",
		Tags:    storageTags,
		Guards:  adminGuards,
	}, func(ctx context.Context, input *repositoryPath) (*removalImpactOutput, error) {
		impact, err := deps.Repositories.PreviewRepositoryRemoval(ctx, strings.TrimSpace(input.ID))
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		return &removalImpactOutput{Body: RepositoryRemovalImpactDTO{
			RepositoryID: impact.RepositoryID, RepositoryName: impact.RepositoryName,
			AssetCount: impact.AssetCount, CatalogMediaBytes: impact.CatalogMediaBytes,
			AlbumCount: impact.AlbumCount, ActiveTaskCount: impact.ActiveTaskCount,
			CloudImportCount:  impact.CloudImportCount,
			PrivateStateBytes: impact.PrivateStateBytes, PrivateStateFound: impact.PrivateStateFound,
			FilesPreserved: true,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/repositories/{id}/detach",
		Summary:     "Detach repository registration",
		Description: "Remove a non-primary repository registration after an exact repository-name confirmation. Original media remains on disk.",
		Tags:        storageTags,
		Guards:      adminGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad Request"),
			documented(http.StatusNotFound, "Not Found"),
			documented(http.StatusConflict, "Action withheld by the role-aware policy (the Primary is protected), Repository busy, or a reused Idempotency-Key with another payload"),
		},
	}, func(ctx context.Context, input *detachInput) (*detachOutput, error) {
		id := strings.TrimSpace(input.ID)
		requestID := requestKey(input.IdempotencyKey)
		request := lifecycleRequest(ctx, requestID)
		existing, err := deps.Repositories.GetRepository(id)
		if err != nil {
			// A retry after a completed detach finds no row; the journal answers it.
			if receipt, replayErr := deps.Repositories.RemoveRepository(ctx, id, request); replayErr == nil && receipt.Replayed {
				return &detachOutput{IdempotencyKey: requestID, Body: DetachRepositoryResponseDTO{Operation: toLifecycleReceiptDTO(receipt), FilesPreserved: true}}, nil
			}
			return nil, keyed(ctx, requestID, problem.About(http.StatusNotFound, err))
		}
		if input.Body.ConfirmationName != existing.Name {
			return nil, keyed(ctx, requestID, problem.About(http.StatusBadRequest, errors.New("repository name confirmation does not match")))
		}
		receipt, err := deps.Repositories.RemoveRepository(ctx, id, request)
		if err != nil {
			if failure, ok := commandFailure(err); ok {
				return nil, keyed(ctx, requestID, failure)
			}
			return nil, keyed(ctx, requestID, problem.About(http.StatusInternalServerError, err))
		}
		return &detachOutput{IdempotencyKey: requestID, Body: DetachRepositoryResponseDTO{Operation: toLifecycleReceiptDTO(receipt), FilesPreserved: true}}, nil
	})
}

// hostOwner is the Host Owner a new Repository belongs to. Authenticated
// first-run setup always has an administrator, but a Repository created
// before the primary pins the Host Owner identity falls back to the acting
// administrator.
func hostOwner(ctx context.Context, deps Deps) (*int32, error) {
	ownerID, err := deps.Repositories.HostOwnerID(ctx)
	if err != nil {
		return nil, err
	}
	if ownerID == nil {
		ownerID = adminID(ctx)
	}
	return ownerID, nil
}

// storageStrategies are the layouts a new Repository may use.
var storageStrategies = []string{"date", "flat", "cas"}

func repositoryRole(raw string) storagestate.RepoRole {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case string(storagestate.RepoRolePrimary):
		return storagestate.RepoRolePrimary
	default:
		return storagestate.RepoRoleRegular
	}
}

func toLifecycleReceiptDTO(receipt storage.LifecycleReceipt) LifecycleReceiptDTO {
	return LifecycleReceiptDTO{
		OperationID: receipt.OperationID, RequestID: receipt.RequestID,
		Kind: receipt.Kind, Status: receipt.Status, Replayed: receipt.Replayed,
	}
}

func toRepositoryDTO(repository *repo.Repository) RepositoryDTO {
	if repository == nil {
		return RepositoryDTO{}
	}
	return RepositoryDTO{
		ID:                repository.RepoID.String(),
		Name:              repository.Name,
		Path:              repository.Path,
		Role:              string(repository.Role),
		IsPrimary:         repository.Role == storagestate.RepoRolePrimary,
		StorageLocationID: repository.StorageLocationID.String(),
		Reachability:      string(repository.Reachability),
		Activity:          string(repository.Activity),
		DefaultOwnerID:    repository.DefaultOwnerID,
		StorageStrategy:   repository.Config.StorageStrategy,
		LocalSettings: RepositoryLocalSettings{
			HandleDuplicateFilenames: repository.Config.LocalSettings.HandleDuplicateFilenames,
		},
	}
}
