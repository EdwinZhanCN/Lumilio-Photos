package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
)

type hostActionPath struct {
	ID string `path:"id" doc:"Host action ID"`
}

type createHostActionInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           CreateHostActionRequestDTO
}

type resolveHostActionInput struct {
	ID   string `path:"id" doc:"Host action ID"`
	Body ResolveHostActionRequestDTO
}

type nativeCapabilityOutput struct{ Body NativeHostCapabilityDTO }

type hostActionOutput struct{ Body HostActionDTO }

type createHostActionOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           HostActionDTO
}

type hostActionListOutput struct{ Body []HostActionDTO }

var errHostActionNotOwned = errors.New("native host action is owned by another administrator")

func registerHostActions(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/storage/native-capability",
		Summary: "Get native host capability",
		Tags:    hostTags,
		Guards:  adminGuards,
	}, func(context.Context, *struct{}) (*nativeCapabilityOutput, error) {
		return &nativeCapabilityOutput{Body: NativeHostCapabilityDTO{Available: deps.NativeHost}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/storage/native-tasks",
		Summary: "List unfinished native host actions",
		Tags:    hostTags,
		Guards:  adminGuards,
	}, func(ctx context.Context, _ *struct{}) (*hostActionListOutput, error) {
		actorUserID := adminID(ctx)
		if actorUserID == nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("administrator identity unavailable")))
		}
		actions, err := deps.Repositories.ListHostActionsForActor(ctx, *actorUserID)
		if err != nil {
			return nil, err
		}
		items := make([]HostActionDTO, 0, len(actions))
		for _, action := range actions {
			items = append(items, toHostActionDTO(action))
		}
		return &hostActionListOutput{Body: items}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/native-tasks",
		Summary:     "Request a native host storage action",
		Description: "Creates a persistent, expiring task. Filesystem paths and approval nonces never enter this HTTP request or response.",
		Tags:        hostTags,
		Guards:      adminGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad Request"),
			documented(http.StatusConflict, "Conflict"),
		},
	}, func(ctx context.Context, input *createHostActionInput) (*createHostActionOutput, error) {
		if !deps.NativeHost {
			return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, errors.New("native_host_unavailable")))
		}
		requestID := requestKey(input.IdempotencyKey)
		actorUserID := adminID(ctx)
		actor := "web:admin"
		if actorUserID != nil {
			actor = fmt.Sprintf("web:user:%d", *actorUserID)
		}
		request := input.Body
		action, err := deps.Repositories.CreateHostAction(ctx, storage.CreateHostActionInput{
			RequestID:   requestID,
			Kind:        storage.HostActionKind(request.Kind),
			Actor:       actor,
			ActorUserID: actorUserID,
			SessionID:   strings.TrimSpace(request.SessionID),
			Summary: storage.HostActionSummary{
				Name: strings.TrimSpace(request.Name), Purpose: strings.TrimSpace(request.Purpose),
				StorageLocationID: strings.TrimSpace(request.StorageLocationID), RepositoryID: strings.TrimSpace(request.RepositoryID),
			},
			ExpectedVersion: request.ExpectedVersion,
			TTL:             time.Duration(request.ExpiresInSeconds) * time.Second,
		})
		if err != nil {
			if errors.Is(err, storage.ErrHostActionConflict) {
				return nil, keyed(ctx, requestID, problem.About(http.StatusConflict, err))
			}
			return nil, keyed(ctx, requestID, problem.About(http.StatusBadRequest, err))
		}
		return &createHostActionOutput{IdempotencyKey: requestID, Body: toHostActionDTO(action)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:   http.MethodGet,
		Path:     "/api/v1/storage/native-tasks/{id}",
		Summary:  "Get native host action",
		Tags:     hostTags,
		Guards:   adminGuards,
		Problems: []httpx.Problem{documented(http.StatusNotFound, "Not Found")},
	}, func(ctx context.Context, input *hostActionPath) (*hostActionOutput, error) {
		action, err := ownedHostAction(ctx, deps, input.ID)
		if err != nil {
			return nil, httpx.Fail(ctx, hostActionOwnershipFailure(err))
		}
		return &hostActionOutput{Body: toHostActionDTO(action)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/native-tasks/{id}/resolve",
		Summary:     "Resolve native host action conflict",
		Description: "Applies an explicit recovery decision after a native selection exposed an identity conflict.",
		Tags:        hostTags,
		Guards:      adminGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad Request"),
			documented(http.StatusConflict, "Conflict"),
		},
	}, func(ctx context.Context, input *resolveHostActionInput) (*hostActionOutput, error) {
		if _, err := ownedHostAction(ctx, deps, input.ID); err != nil {
			return nil, httpx.Fail(ctx, hostActionOwnershipFailure(err))
		}
		action, err := deps.Repositories.ResolveHostAction(ctx, input.ID, input.Body.Resolution, input.Body.AcknowledgedRisks)
		if err != nil {
			return nil, httpx.Fail(ctx, hostActionResolveFailure(err))
		}
		return &hostActionOutput{Body: toHostActionDTO(action)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:   http.MethodPost,
		Path:     "/api/v1/storage/native-tasks/{id}/cancel",
		Summary:  "Cancel native host action",
		Tags:     hostTags,
		Guards:   adminGuards,
		Problems: []httpx.Problem{documented(http.StatusConflict, "Conflict")},
	}, func(ctx context.Context, input *hostActionPath) (*hostActionOutput, error) {
		if _, err := ownedHostAction(ctx, deps, input.ID); err != nil {
			return nil, httpx.Fail(ctx, hostActionOwnershipFailure(err))
		}
		action, err := deps.Repositories.CancelHostAction(ctx, input.ID)
		if err != nil {
			switch {
			case errors.Is(err, storage.ErrHostActionNotPending):
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			default:
				return nil, httpx.Fail(ctx, notFoundOr(err, http.StatusBadRequest))
			}
		}
		return &hostActionOutput{Body: toHostActionDTO(action)}, nil
	})
}

// ownedHostAction reads a task the signed-in administrator created; another
// administrator's task is refused.
func ownedHostAction(ctx context.Context, deps Deps, id string) (storage.HostAction, error) {
	action, err := deps.Repositories.GetHostAction(ctx, id)
	if err != nil {
		return storage.HostAction{}, err
	}
	actorUserID := adminID(ctx)
	if actorUserID == nil || action.ActorUserID == nil || *action.ActorUserID != *actorUserID {
		return storage.HostAction{}, errHostActionNotOwned
	}
	return action, nil
}

func hostActionOwnershipFailure(err error) problem.Failure {
	switch {
	case errors.Is(err, errHostActionNotOwned):
		return problem.About(http.StatusForbidden, err)
	case errors.Is(err, sql.ErrNoRows):
		return problem.About(http.StatusNotFound, err)
	default:
		return problem.About(http.StatusBadRequest, err)
	}
}

func toHostActionDTO(action storage.HostAction) HostActionDTO {
	var result *HostActionResultDTO
	if action.Result != nil {
		result = &HostActionResultDTO{
			RepositoryID:      action.Result.RepositoryID,
			StorageLocationID: action.Result.StorageLocationID,
			Name:              action.Result.Name,
		}
		if conflict := action.Result.Conflict; conflict != nil {
			result.Conflict = &HostActionConflictDTO{
				Type:               conflict.Type,
				RepositoryID:       conflict.RepositoryID,
				StorageLocationID:  conflict.StorageLocationID,
				AllowedResolutions: storage.HostActionResolutions(conflict.Actions),
				RiskWarnings:       conflict.RiskWarnings,
			}
		}
	}
	var operationProblem *problem.Reference
	switch action.Status {
	case storage.HostActionExpired:
		value := problem.ReferenceFor(problem.HostActionExpired, action.ActionID, true)
		operationProblem = &value
	case storage.HostActionFailed:
		value := problem.ReferenceFor(hostActionFailureDescriptor(action.ErrorCode), action.ActionID, true)
		operationProblem = &value
	}
	var refusal *HostActionRefusalDTO
	if action.Result != nil && action.Result.Refusal != nil {
		refusal = &HostActionRefusalDTO{
			Action:       action.Result.Refusal.Action,
			Blockers:     append([]string(nil), action.Result.Refusal.Blockers...),
			Alternatives: append([]string(nil), action.Result.Refusal.Alternatives...),
		}
	}
	return HostActionDTO{
		ID: action.ActionID, RequestID: action.RequestID, Kind: string(action.Kind), Actor: action.Actor,
		Purpose: action.Summary.Purpose, Name: action.Summary.Name, ExpectedVersion: action.ExpectedVersion,
		StorageLocationID: action.Summary.StorageLocationID, RepositoryID: action.Summary.RepositoryID,
		Status: string(action.Status), Result: result, Problem: operationProblem, Refusal: refusal,
		ExpiresAt: action.ExpiresAt, CreatedAt: action.CreatedAt, UpdatedAt: action.UpdatedAt, CompletedAt: action.CompletedAt,
	}
}
