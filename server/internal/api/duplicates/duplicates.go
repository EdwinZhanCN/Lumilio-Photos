package duplicates

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/duplicates"
	"server/internal/storage/trash"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// SummaryInput optionally scopes the summary to one repository.
type SummaryInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Repository UUID to scope the summary"`
}

// SummaryOutput is the Utilities Rail card's metrics.
type SummaryOutput struct {
	Body DuplicateSummaryDTO
}

// ListGroupsInput filters and pages the duplicate groups. A limit outside
// 1–100 is the default 20, and a negative offset 0, as before Huma.
type ListGroupsInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Repository UUID"`
	Status       string `query:"status" enum:"pending,merged,dismissed" doc:"Group status; defaults to pending"`
	Limit        int    `query:"limit" default:"20" doc:"Page size (1-100)"`
	Offset       int    `query:"offset" default:"0" doc:"Page offset"`
}

// ListGroupsOutput is one page of duplicate groups.
type ListGroupsOutput struct {
	Body ListDuplicateGroupsResponseDTO
}

// GroupInput names a duplicate group.
type GroupInput struct {
	ID string `path:"id" format:"uuid" doc:"Duplicate group UUID"`
}

// GroupOutput is one duplicate group with its evidence edges.
type GroupOutput struct {
	Body DuplicateGroupDTO
}

// DetectInput names the repository to scan.
type DetectInput struct {
	Body DetectDuplicatesRequestDTO
}

// DetectOutput summarizes the detection run.
type DetectOutput struct {
	Body DetectDuplicatesResponseDTO
}

// MergeInput is the keeper and policy of a merge.
type MergeInput struct {
	ID             string `path:"id" format:"uuid" doc:"Duplicate group UUID"`
	IdempotencyKey string `header:"Idempotency-Key" doc:"Optional key that makes a retried merge one trash request"`
	Body           MergeDuplicateGroupRequestDTO
}

// MergeOutput summarizes the merge.
type MergeOutput struct {
	Body MergeDuplicateGroupResponseDTO
}

// DismissOutput reports that the group was dismissed.
type DismissOutput struct {
	Body assetquery.MessageResponseDTO
}

// Register adds the duplicate review operations to api. The service is used
// only when a request arrives.
func Register(api huma.API, service duplicates.Service) {
	// Reads and per-group merge and dismiss are owner-scoped by the service;
	// detection is a repository-wide maintenance job for an administrator.
	guards := []httpx.Guard{httpx.Auth, httpx.Initialized}
	problems := func(statuses ...int) []httpx.Problem {
		declared := make([]httpx.Problem, 0, len(statuses))
		for _, status := range statuses {
			declared = append(declared, httpx.Problem{Status: status, Description: http.StatusText(status)})
		}
		return declared
	}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/duplicates/summary",
		Summary:     "Get duplicate detection summary",
		Description: "Returns counts and recoverable space for pending duplicate groups, scoped by optional repository_id.",
		Tags:        []string{"duplicates"},
		Guards:      guards,
		Problems:    problems(http.StatusBadRequest, http.StatusInternalServerError),
	}, func(ctx context.Context, input *SummaryInput) (*SummaryOutput, error) {
		repositoryID, err := optionalRepositoryID(ctx, input.RepositoryID)
		if err != nil {
			return nil, err
		}
		summary, err := service.GetSummary(ctx, repositoryID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, err
		}
		return &SummaryOutput{Body: DuplicateSummaryDTO{
			PendingGroups:     summary.PendingGroups,
			MergedGroups:      summary.MergedGroups,
			DismissedGroups:   summary.DismissedGroups,
			PendingAssets:     summary.PendingAssets,
			RecoverableAssets: summary.RecoverableAssets,
			RecoverableBytes:  summary.RecoverableBytes,
			LastDetectedAt:    summary.LastDetectedAt,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/duplicates/groups",
		Summary:     "List duplicate groups",
		Description: "Paginated list of duplicate groups, scoped by repository and status (default pending).",
		Tags:        []string{"duplicates"},
		Guards:      guards,
		Problems:    problems(http.StatusBadRequest, http.StatusInternalServerError),
	}, func(ctx context.Context, input *ListGroupsInput) (*ListGroupsOutput, error) {
		repositoryID, err := optionalRepositoryID(ctx, input.RepositoryID)
		if err != nil {
			return nil, err
		}
		status := input.Status
		if status == "" {
			status = duplicates.DuplicateStatusPending
		}
		limit, offset := input.Limit, input.Offset
		if limit <= 0 || limit > 100 {
			limit = 20
		}
		if offset < 0 {
			offset = 0
		}
		result, err := service.ListGroups(ctx, duplicates.ListDuplicateGroupsParams{
			RepositoryID: repositoryID,
			OwnerID:      httpx.OwnerScope(ctx),
			Status:       status,
			Limit:        limit,
			Offset:       offset,
		})
		if err != nil {
			return nil, err
		}
		return &ListGroupsOutput{Body: ListDuplicateGroupsResponseDTO{
			Groups: toGroupDTOs(result.Groups, memberAssets(ctx, service, result.Groups), false),
			Total:  result.Total,
			Limit:  limit,
			Offset: offset,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/duplicates/groups/{id}",
		Summary:     "Get a duplicate group",
		Description: "Returns one duplicate group with all assets and evidence edges.",
		Tags:        []string{"duplicates"},
		Guards:      guards,
		Problems:    problems(http.StatusNotFound),
	}, func(ctx context.Context, input *GroupInput) (*GroupOutput, error) {
		groupID, err := parseGroupID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		detail, err := service.GetGroup(ctx, groupID, httpx.OwnerScope(ctx))
		if err != nil {
			if errors.Is(err, duplicates.ErrDuplicateGroupNotFound) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			}
			return nil, err
		}
		details := []duplicates.DuplicateGroupDetail{detail}
		return &GroupOutput{Body: toGroupDTOs(details, memberAssets(ctx, service, details), true)[0]}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/duplicates/detect",
		Summary:     "Detect duplicates for a repository",
		Description: "Rebuilds the pending duplicate graph for a repository by combining exact-hash and pHash edges.",
		Tags:        []string{"duplicates"},
		Guards:      []httpx.Guard{httpx.Auth, httpx.Initialized, httpx.Admin},
		Problems:    problems(http.StatusBadRequest, http.StatusInternalServerError),
	}, func(ctx context.Context, input *DetectInput) (*DetectOutput, error) {
		repositoryID, err := uuid.Parse(input.Body.RepositoryID)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		result, err := service.DetectForRepository(ctx, repositoryID)
		if err != nil {
			return nil, err
		}
		return &DetectOutput{Body: DetectDuplicatesResponseDTO{
			Groups:         result.Groups,
			ExactGroups:    result.ExactGroups,
			PHashGroups:    result.PHashGroups,
			MixedGroups:    result.MixedGroups,
			AssetsAffected: result.AssetsAffected,
			GeneratedAt:    result.GeneratedAt,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/duplicates/groups/{id}/merge",
		Summary:     "Merge a duplicate group",
		Description: "Keeps the chosen asset, unions metadata from duplicates, and soft-deletes the remaining members.",
		Tags:        []string{"duplicates"},
		Guards:      guards,
		Problems:    problems(http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusInternalServerError),
	}, func(ctx context.Context, input *MergeInput) (*MergeOutput, error) {
		groupID, err := parseGroupID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		request := input.Body
		keeperID, err := uuid.Parse(request.KeeperAssetID)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		duplicateIDs := make([]uuid.UUID, 0, len(request.DuplicateAssetIDs))
		for _, raw := range request.DuplicateAssetIDs {
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			duplicateIDs = append(duplicateIDs, id)
		}
		policy := duplicates.DefaultMergePolicy()
		if request.Policy != nil {
			apply(&policy.Albums, request.Policy.Albums)
			apply(&policy.Tags, request.Policy.Tags)
			apply(&policy.Rating, request.Policy.Rating)
			apply(&policy.Liked, request.Policy.Liked)
			apply(&policy.Description, request.Policy.Description)
			apply(&policy.Faces, request.Policy.Faces)
		}

		result, err := service.MergeGroup(ctx, duplicates.MergeGroupParams{
			GroupID:           groupID,
			KeeperAssetID:     keeperID,
			DuplicateAssetIDs: duplicateIDs,
			Policy:            policy,
			RequireOwner:      httpx.OwnerScope(ctx),
			Trash:             trashRequest(ctx, input.IdempotencyKey),
		})
		if err != nil {
			switch {
			case errors.Is(err, trash.ErrRejected):
				return nil, httpx.Fail(ctx, trashFailure(err))
			case errors.Is(err, duplicates.ErrDuplicateGroupNotFound):
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			case errors.Is(err, duplicates.ErrDuplicateGroupAlreadyResolved):
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			case errors.Is(err, duplicates.ErrDuplicateKeeperInvalid):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}

		mergedIDs := make([]string, len(result.MergedDuplicates))
		for i, id := range result.MergedDuplicates {
			mergedIDs[i] = id.String()
		}
		return &MergeOutput{Body: MergeDuplicateGroupResponseDTO{
			GroupID:          result.GroupID.String(),
			KeeperAssetID:    result.KeeperAssetID.String(),
			MergedDuplicates: mergedIDs,
			RecoveredBytes:   result.RecoveredBytes,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/duplicates/groups/{id}/dismiss",
		Summary:     "Dismiss a duplicate group",
		Description: "Marks a duplicate group as dismissed without merging any assets.",
		Tags:        []string{"duplicates"},
		Guards:      guards,
		Problems:    problems(http.StatusNotFound, http.StatusConflict),
	}, func(ctx context.Context, input *GroupInput) (*DismissOutput, error) {
		groupID, err := parseGroupID(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if err := service.DismissGroup(ctx, groupID, httpx.OwnerScope(ctx)); err != nil {
			switch {
			case errors.Is(err, duplicates.ErrDuplicateGroupNotFound):
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			case errors.Is(err, duplicates.ErrDuplicateGroupAlreadyResolved):
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			}
			return nil, err
		}
		return &DismissOutput{Body: assetquery.MessageResponseDTO{Message: "Duplicate group dismissed"}}, nil
	})
}

func optionalRepositoryID(ctx context.Context, raw string) (*uuid.UUID, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}
	id, err := uuid.Parse(trimmed)
	if err != nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return &id, nil
}

func parseGroupID(ctx context.Context, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return id, nil
}

func apply(dst *bool, src *bool) {
	if src != nil {
		*dst = *src
	}
}

// trashRequest names who moves the merged duplicates into the trash: the
// signed-in user, with the request's Idempotency-Key.
func trashRequest(ctx context.Context, idempotencyKey string) trash.Request {
	request := trash.Request{Actor: "web:user", RequestID: strings.TrimSpace(idempotencyKey)}
	if user, ok := httpx.Principal(ctx); ok {
		id := int32(user.UserID)
		request.ActorUserID = &id
		request.Actor = fmt.Sprintf("web:user:%d", id)
	}
	return request
}

// trashFailure is the Problem of a refused trash move: the typed Asset
// Problems for an unavailable file, and repository/conflict for a changed
// file or another refusal.
func trashFailure(err error) problem.Failure {
	var rejection *trash.Rejection
	if !errors.As(err, &rejection) {
		return problem.About(http.StatusInternalServerError, err)
	}
	switch rejection.Reason {
	case trash.ReasonRepositoryOffline:
		return problem.New(problem.AssetOffline, err)
	case trash.ReasonAssetMissing, trash.ReasonTrashFileMissing:
		return problem.New(problem.AssetMissing, err)
	}
	repositoryID := ""
	if rejection.RepositoryID != uuid.Nil {
		repositoryID = rejection.RepositoryID.String()
	}
	return problem.NewRepositoryConflict(err, rejection.Reason, repositoryID, rejection.Actions())
}

// toGroupDTOs converts groups with their member Assets ([memberAssets]); a
// member whose Asset is gone is left
// out. Evidence edges are included on request (the list omits them).
// Recoverable bytes are the total size minus the largest member, as in the
// summary: keep one, recover the rest.
func toGroupDTOs(details []duplicates.DuplicateGroupDetail, assetDTOs map[uuid.UUID]assetquery.AssetDTO, includeEdges bool) []DuplicateGroupDTO {
	groups := make([]DuplicateGroupDTO, 0, len(details))
	for _, detail := range details {
		group := detail.Group
		groupDTO := DuplicateGroupDTO{
			GroupID:          group.GroupID.String(),
			RepositoryID:     group.RepositoryID.String(),
			Method:           group.Method,
			Status:           group.Status,
			AssetCount:       int32(group.AssetCount),
			TotalSize:        group.TotalSize,
			DetectionVersion: group.DetectionVersion,
			DetectedAt:       group.DetectedAt,
		}
		if group.ResolvedAt != nil {
			resolvedAt := *group.ResolvedAt
			groupDTO.ResolvedAt = &resolvedAt
		}
		if group.RecommendedKeeperAssetID != nil {
			id := group.RecommendedKeeperAssetID.String()
			groupDTO.RecommendedKeeperAssetID = &id
		}
		if group.KeeperAssetID != nil {
			id := group.KeeperAssetID.String()
			groupDTO.KeeperAssetID = &id
		}

		largest := int64(0)
		for _, member := range detail.Assets {
			if member.FileSize > largest {
				largest = member.FileSize
			}
		}
		if group.AssetCount >= 2 && group.TotalSize > largest {
			groupDTO.RecoverableBytes = group.TotalSize - largest
		}

		groupDTO.Assets = make([]DuplicateAssetDTO, 0, len(detail.Assets))
		for _, member := range detail.Assets {
			asset, ok := assetDTOs[member.AssetID]
			if !ok {
				continue
			}
			groupDTO.Assets = append(groupDTO.Assets, DuplicateAssetDTO{
				Asset:    asset,
				Role:     member.Role,
				FileSize: member.FileSize,
			})
		}

		if includeEdges {
			groupDTO.Edges = make([]DuplicateEdgeDTO, 0, len(detail.Edges))
			for _, edge := range detail.Edges {
				groupDTO.Edges = append(groupDTO.Edges, DuplicateEdgeDTO{
					AssetIDA:   edge.AssetIDA.String(),
					AssetIDB:   edge.AssetIDB.String(),
					Method:     edge.Method,
					Distance:   edge.Distance,
					Confidence: edge.Confidence,
				})
			}
		}
		groups = append(groups, groupDTO)
	}
	return groups
}

// memberAssets loads the Assets the groups list through
// [duplicates.Service.MemberAssets] and renders them in the Asset wall's
// shape: a [duplicates.Asset] has exactly the fields of an [assets.Asset].
func memberAssets(ctx context.Context, service duplicates.Service, details []duplicates.DuplicateGroupDetail) map[uuid.UUID]assetquery.AssetDTO {
	loaded := service.MemberAssets(ctx, details)
	dtos := make(map[uuid.UUID]assetquery.AssetDTO, len(loaded))
	for id, asset := range loaded {
		dtos[id] = assetquery.ToAssetDTO(assets.Asset(asset))
	}
	return dtos
}
