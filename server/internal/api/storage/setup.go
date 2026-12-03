package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/storage"
	"server/internal/storage/storagestate"

	"github.com/danielgtaylor/huma/v2"
)

type setupPrimaryInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           SetupPrimaryRepositoryRequestDTO
}

type adoptPrimaryInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           AdoptPrimaryRepositoryRequestDTO
}

type adoptPrimaryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           AdoptPrimaryRepositoryResponseDTO
}

// registerSetup adds the two first-run setup commands that create the
// Primary Repository. Both reach the authenticated administrator before
// setup is complete, which is exactly when they are needed; the setup
// status and target review are in [server/internal/api/system].
func registerSetup(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/setup/primary-repository",
		Summary:     "Create primary repository during setup",
		Description: "Create the single primary repository when first-run setup has not completed. Returns 409 once setup is complete.",
		Tags:        setupTags,
		Guards:      []httpx.Guard{httpx.Auth},
		Problems: []httpx.Problem{
			documented(http.StatusConflict, "Setup already completed, Repository conflict, or typed storage refusal"),
		},
	}, func(ctx context.Context, input *setupPrimaryInput) (*createRepositoryOutput, error) {
		if deps.Bootstrap != nil {
			ready, err := deps.Bootstrap.IsReady(ctx)
			if err != nil {
				return nil, err
			}
			if ready {
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, storage.ErrPrimaryRepositoryExists))
			}
		}
		if err := optionalOneOf(ctx, "storage_strategy", input.Body.StorageStrategy, storageStrategies...); err != nil {
			return nil, err
		}
		if err := storage.ValidateRepositoryName(input.Body.Name); err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		ownerID, err := hostOwner(ctx, deps)
		if err != nil {
			return nil, err
		}
		requestID := requestKey(input.IdempotencyKey)
		result, err := deps.Repositories.CreateRepository(ctx, storage.CreateRepositorySpec{
			RequestID:         requestID,
			Actor:             actor(ctx, "web:setup"),
			ActorUserID:       adminID(ctx),
			HostInstanceID:    hostInstanceID(),
			Name:              input.Body.Name,
			Role:              storagestate.RepoRolePrimary,
			OwnerID:           ownerID,
			StorageStrategy:   input.Body.StorageStrategy,
			AssessmentToken:   input.Body.AssessmentToken,
			AcknowledgedRisks: input.Body.AcknowledgedRisks,
		})
		if err != nil {
			if errors.Is(err, storage.ErrPrimaryRepositoryExists) {
				return nil, keyed(ctx, requestID, problem.About(http.StatusConflict, err))
			}
			return nil, keyed(ctx, requestID, createFailure(err))
		}
		return &createRepositoryOutput{IdempotencyKey: requestID, Body: CreateRepositoryResponseDTO{
			Repository:        toRepositoryDTO(result.Repository),
			AcknowledgedRisks: storage.RiskCodes(result.AcknowledgedRisks),
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/setup/primary-repository/adopt",
		Summary:     "Adopt the existing Primary Repository during setup",
		Description: "Explicitly register the compatible, unregistered Repository found at the Default Storage Location's primary/ folder as this catalog's Primary Repository, keeping its identity and originals. The command binds to the setup primary target review: the expected Repository identity, the assessment token, and every reported risk acknowledged. Private state (Trash, Studio records, asset sidecars, unfinished uploads, interrupted writes, unknown files) is preserved by class under a recovery receipt; the initial scan restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content, while Albums, People, Events, and share links return only from a catalog backup. A missing layout is completed with empty directories only. Returns 409 once setup is complete, when the target is not adoptable, or with a typed storage refusal.",
		Tags:        setupTags,
		Guards:      []httpx.Guard{httpx.Auth, httpx.Admin},
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
			documented(http.StatusConflict, "Setup already completed, target not adoptable, layout obstructed, Repository conflict, or typed storage refusal"),
		},
	}, func(ctx context.Context, input *adoptPrimaryInput) (*adoptPrimaryOutput, error) {
		// No readiness short-circuit here: the journaled command answers a
		// retry of a completed adoption with its result (Idempotency-Key), and
		// refuses any new adoption once the primary exists.
		actorID := adminID(ctx)
		if actorID == nil {
			return nil, httpx.Fail(ctx, problem.New(problem.PermissionDenied, errors.New("setup adoption requires an administrator")))
		}
		ownerID, err := hostOwner(ctx, deps)
		if err != nil {
			return nil, err
		}
		requestID := requestKey(input.IdempotencyKey)
		result, err := deps.Repositories.AdoptPrimaryRepository(ctx, storage.AdoptPrimarySpec{
			RequestID:            requestID,
			Actor:                fmt.Sprintf("web:user:%d", *actorID),
			ActorUserID:          actorID,
			HostInstanceID:       hostInstanceID(),
			OwnerID:              ownerID,
			ExpectedRepositoryID: input.Body.ExpectedRepositoryID,
			AssessmentToken:      input.Body.AssessmentToken,
			AcknowledgedRisks:    input.Body.AcknowledgedRisks,
		})
		if err != nil {
			return nil, keyed(ctx, requestID, adoptFailure(err))
		}
		return &adoptPrimaryOutput{IdempotencyKey: requestID, Body: toAdoptPrimaryResponseDTO(result)}, nil
	})
}

// adoptFailure maps a refused adoption: a target that is not adoptable is a
// stale review, then the adoption's own refusals, then the create refusals.
func adoptFailure(err error) problem.Failure {
	switch {
	case errors.Is(err, storage.ErrSetupPrimaryNotAdoptable):
		return problem.New(problem.StorageAssessmentStale, err)
	case errors.Is(err, storage.ErrRepositoryLayoutObstructed):
		return problem.New(problem.StorageLayoutObstructed, err)
	case errors.Is(err, storage.ErrRepositoryOwnershipUnavailable):
		return problem.New(problem.StorageOwnershipUnavailable, err)
	case errors.Is(err, storage.ErrLifecycleRecoveryRequired):
		return problem.New(problem.StorageRecoveryRequired, err)
	case errors.Is(err, storage.ErrPrimaryRepositoryExists):
		return problem.About(http.StatusConflict, err)
	default:
		return createFailure(err)
	}
}

// toAdoptPrimaryResponseDTO projects the adoption result.
func toAdoptPrimaryResponseDTO(result *storage.AdoptPrimaryResult) AdoptPrimaryRepositoryResponseDTO {
	risks := storage.RiskCodes(result.AcknowledgedRisks)
	if risks == nil {
		risks = []string{}
	}
	response := AdoptPrimaryRepositoryResponseDTO{
		Repository: toRepositoryDTO(result.Repository), AcknowledgedRisks: risks, RecoveryReceiptID: result.ReceiptID,
		LayoutRepaired: append([]string(nil), result.LayoutRepaired...), Replayed: result.Replayed,
	}
	if result.Receipt != nil {
		response.Recovery = ToSetupPrimaryRecoveryDTO(*result.Receipt, 0)
	}
	return response
}
