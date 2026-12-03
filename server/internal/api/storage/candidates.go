package storage

import (
	"context"
	"errors"
	"net/http"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
)

type candidatesOutput struct {
	Body ListRepositoryCandidatesResponseDTO
}

type openCandidateInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           OpenRepositoryCandidateRequestDTO
}

type resolveCandidateInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           ResolveRepositoryCandidateRequestDTO
}

type candidateRepositoryOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           RepositoryDTO
}

func registerCandidates(api huma.API, deps Deps) {
	candidateProblems := []httpx.Problem{
		documented(http.StatusBadRequest, "Bad Request"),
		documented(http.StatusConflict, "Confirmation required, stale assessment, typed storage refusal, Repository conflict, or a Repository command refusal"),
	}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/storage/candidates",
		Summary:     "List repository candidates",
		Description: "Returns bounded direct-child facts for standalone and Docker workflows without accepting arbitrary filesystem paths.",
		Tags:        repoTags,
		Guards:      adminGuards,
	}, func(ctx context.Context, _ *struct{}) (*candidatesOutput, error) {
		candidates, err := deps.Repositories.ListDefaultRepositoryCandidates(ctx)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		items := make([]RepositoryCandidateDTO, 0, len(candidates))
		for _, candidate := range candidates {
			items = append(items, RepositoryCandidateDTO{
				DirectoryName: candidate.DirectoryName, Classification: candidate.Classification,
				RepositoryID: candidate.RepositoryID, Name: candidate.Name,
				Writable: candidate.Writable, MountPoint: candidate.MountPoint,
				CanCreate: candidate.CanCreate, CanOpen: candidate.CanOpen,
				AllowedResolutions: storage.HostActionResolutions(candidate.Actions),
				CapacityKnown:      candidate.CapacityKnown, TotalBytes: candidate.TotalBytes,
				AvailableBytes: candidate.AvailableBytes, Filesystem: candidate.Filesystem,
			})
		}
		return &candidatesOutput{Body: ListRepositoryCandidatesResponseDTO{Candidates: items}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/candidates/open",
		Summary:     "Open repository candidate",
		Description: "Opens a valid .lumiliorepo by portable directory name. Prior repository-private state is preserved by class under a recovery receipt (Trash held, Studio records reassociated on proven content, staging and interrupted writes kept for export) before an authoritative initial scan, which restores each Asset's rating, liked flag, and user tags from its asset sidecar on proven content. Albums, People, Events, and share links return only from a catalog backup.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Problems:    candidateProblems,
	}, func(ctx context.Context, input *openCandidateInput) (*candidateRepositoryOutput, error) {
		if err := storage.ValidateRepositoryDirectoryName(input.Body.DirectoryName); err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		ownerID, err := candidateOwner(ctx, deps)
		if err != nil {
			return nil, err
		}
		requestID := requestKey(input.IdempotencyKey)
		request := lifecycleRequest(ctx, requestID)
		request.AssessmentToken, request.AcknowledgedRisks = input.Body.AssessmentToken, input.Body.AcknowledgedRisks
		repository, err := deps.Repositories.OpenDefaultRepositoryCandidate(ctx, input.Body.DirectoryName, ownerID, request)
		if err != nil {
			var conflict *storage.RepositoryConflictError
			if errors.As(err, &conflict) {
				return nil, keyed(ctx, requestID, problem.NewRepositoryConflict(err, "repository_identity", conflict.RepositoryID, conflict.Actions))
			}
			return nil, keyed(ctx, requestID, candidateFailure(err))
		}
		return &candidateRepositoryOutput{IdempotencyKey: requestID, Body: toRepositoryDTO(repository)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/storage/candidates/resolve",
		Summary:     "Resolve repository candidate identity",
		Description: "Resolves a same-identity direct child using user-facing decisions; no arbitrary filesystem path is accepted.",
		Tags:        repoTags,
		Guards:      adminGuards,
		Problems:    candidateProblems,
	}, func(ctx context.Context, input *resolveCandidateInput) (*candidateRepositoryOutput, error) {
		ownerID, err := candidateOwner(ctx, deps)
		if err != nil {
			return nil, err
		}
		requestID := requestKey(input.IdempotencyKey)
		request := lifecycleRequest(ctx, requestID)
		request.AssessmentToken, request.AcknowledgedRisks = input.Body.AssessmentToken, input.Body.AcknowledgedRisks
		repository, err := deps.Repositories.ResolveDefaultRepositoryCandidate(ctx, input.Body.DirectoryName, input.Body.Resolution, ownerID, request)
		if err != nil {
			return nil, keyed(ctx, requestID, candidateFailure(err))
		}
		return &candidateRepositoryOutput{IdempotencyKey: requestID, Body: toRepositoryDTO(repository)}, nil
	})
}

// candidateOwner is the Host Owner an opened or resolved candidate belongs
// to; without one the command is refused.
func candidateOwner(ctx context.Context, deps Deps) (*int32, error) {
	ownerID, err := deps.Repositories.HostOwnerID(ctx)
	if err != nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	if ownerID == nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("Host Owner is unavailable")))
	}
	return ownerID, nil
}
