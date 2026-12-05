package assets

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/storage/trash"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// IdempotencyKey names a Delete or Restore in the trash journal, so a
// retried request is recognized.
type IdempotencyKey struct {
	Key string `header:"Idempotency-Key" doc:"Journal request ID of the action"`
}

// AssetLifecycleInput names an Asset to delete or restore.
type AssetLifecycleInput struct {
	AssetInput
	IdempotencyKey
}

// AssetSelectionInput is a selection of Assets to move.
type AssetSelectionInput struct {
	IdempotencyKey
	Body AssetSelectionDTO
}

// DeleteImpactInput is a selection of Assets to preview.
type DeleteImpactInput struct {
	Body AssetSelectionDTO
}

// AssetPurgeInput is a confirmed selection or Repository.
type AssetPurgeInput struct {
	IdempotencyKey
	Body AssetPurgeRequestDTO
}

// TrashHoldsInput optionally limits the held Assets to one repository.
type TrashHoldsInput struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Limit to one Repository"`
}

// AssetLifecycleOutput reports what a lifecycle action did.
type AssetLifecycleOutput struct {
	Body AssetLifecycleResultDTO
}

// AssetDeleteImpactOutput is what a deletion would move.
type AssetDeleteImpactOutput struct {
	Body AssetDeleteImpactDTO
}

// AssetTrashHoldsOutput is the held Assets.
type AssetTrashHoldsOutput struct {
	Body AssetTrashHoldsDTO
}

// AssetRetentionAcceptedOutput reports the released holds.
type AssetRetentionAcceptedOutput struct {
	Body AssetRetentionAcceptedDTO
}

func registerLifecycle(api huma.API, deps Deps) {
	selectionProblems := []httpx.Problem{
		documented(http.StatusBadRequest, http.StatusText(http.StatusBadRequest)),
		documented(http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized)),
		documented(http.StatusForbidden, http.StatusText(http.StatusForbidden)),
		documented(http.StatusNotFound, http.StatusText(http.StatusNotFound)),
		documented(http.StatusConflict, http.StatusText(http.StatusConflict)),
		documented(http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)),
	}

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodGet,
		Path:    "/api/v1/assets/{id}/availability",
		Summary: "Check asset availability",
		Tags:    []string{"assets"},
		Guards:  assetGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, http.StatusText(http.StatusBadRequest)),
			documented(http.StatusForbidden, http.StatusText(http.StatusForbidden)),
			documented(http.StatusNotFound, http.StatusText(http.StatusNotFound)),
			documented(http.StatusConflict, "asset_missing, asset_offline, or asset_trashed"),
		},
	}, func(ctx context.Context, input *AssetInput) (*MessageOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		asset, err := readableAsset(ctx, deps.Assets, id)
		if err != nil {
			return nil, err
		}
		availability, err := deps.Assets.Availability(ctx, asset.ID, asset.LifecycleState)
		if err != nil {
			return nil, err
		}
		var descriptor problem.Descriptor
		switch availability {
		case assets.Offline:
			descriptor = problem.AssetOffline
		case assets.Trashed:
			descriptor = problem.AssetTrashed
		case assets.Missing:
			descriptor = problem.AssetMissing
		default:
			return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "available"}}, nil
		}
		return nil, httpx.Fail(ctx, problem.New(descriptor, errors.New("asset unavailable")))
	})

	httpx.Register(api, httpx.Operation{
		Method:  http.MethodPost,
		Path:    "/api/v1/assets/delete-impact",
		Summary: "Preview asset deletion",
		Tags:    []string{"assets"},
		Guards:  assetGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, http.StatusText(http.StatusBadRequest)),
			documented(http.StatusForbidden, http.StatusText(http.StatusForbidden)),
			documented(http.StatusNotFound, http.StatusText(http.StatusNotFound)),
			documented(http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)),
		},
	}, func(ctx context.Context, input *DeleteImpactInput) (*AssetDeleteImpactOutput, error) {
		ids, err := authorizeSelection(ctx, deps.Assets, input.Body.AssetIDs)
		if err != nil {
			return nil, err
		}
		impact, err := deps.Assets.DeleteImpact(ctx, ids)
		if err != nil {
			return nil, err
		}
		repositories := make([]AssetImpactRepositoryDTO, 0, len(impact.Repositories))
		for _, repository := range impact.Repositories {
			repositories = append(repositories, AssetImpactRepositoryDTO{ID: repository.ID.String(), Name: repository.Name})
		}
		return &AssetDeleteImpactOutput{Body: AssetDeleteImpactDTO{
			Assets:        len(ids),
			Files:         impact.Files,
			Bytes:         impact.Bytes,
			Repositories:  repositories,
			RetentionDays: deps.TrashRetentionDays,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/trash",
		Summary:     "TrashAssets",
		Description: "Move all present files of the selection into their Repository trash. Preflight applies to the whole selection.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems:    selectionProblems,
	}, func(ctx context.Context, input *AssetSelectionInput) (*AssetLifecycleOutput, error) {
		ids, err := authorizeSelection(ctx, deps.Assets, input.Body.AssetIDs)
		if err != nil {
			return nil, err
		}
		result, err := deps.Assets.DeleteAssets(ctx, trashRequest(ctx, input.Key, ids...))
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &AssetLifecycleOutput{Body: AssetLifecycleResultDTO{Assets: result.Assets, Files: result.Files, Bytes: result.Bytes, Renamed: []AssetRestoredPathDTO{}}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/restore",
		Summary:     "RestoreAssets",
		Description: "Restore selected trashed files without overwriting. Reports each renamed destination.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems:    selectionProblems,
	}, func(ctx context.Context, input *AssetSelectionInput) (*AssetLifecycleOutput, error) {
		ids, err := authorizeSelection(ctx, deps.Assets, input.Body.AssetIDs)
		if err != nil {
			return nil, err
		}
		result, err := deps.Assets.RestoreAssets(ctx, trashRequest(ctx, input.Key, ids...))
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &AssetLifecycleOutput{Body: restoreDTO(result)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/delete-permanently",
		Summary:     "DeleteAssetsPermanently",
		Description: "Permanently unlink selected trashed files and purge their entries. Requires explicit confirmation.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems:    selectionProblems,
	}, func(ctx context.Context, input *AssetPurgeInput) (*AssetLifecycleOutput, error) {
		request, repositoryID, err := purgeRequest(ctx, deps.Assets, input, false)
		if err != nil {
			return nil, err
		}
		if repositoryID.Valid {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("permanent delete requires a selection")))
		}
		result, err := deps.Assets.DeleteAssetsPermanently(ctx, request)
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &AssetLifecycleOutput{Body: purgeDTO(result)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/remove-missing",
		Summary:     "RemoveMissingAssets",
		Description: "Remove missing entries of a selection or one Repository. No files are touched; metadata is lost if no entry remains.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems:    selectionProblems,
	}, func(ctx context.Context, input *AssetPurgeInput) (*AssetLifecycleOutput, error) {
		request, repositoryID, err := purgeRequest(ctx, deps.Assets, input, false)
		if err != nil {
			return nil, err
		}
		result, err := deps.Assets.RemoveMissingAssets(ctx, trash.RemoveMissingRequest{Request: request, RepositoryID: repositoryID.UUID})
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &AssetLifecycleOutput{Body: purgeDTO(result)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/empty-trash",
		Summary:     "EmptyAssetTrash",
		Description: "Empty the authenticated owner scope or one administrator-selected Repository. Preserves copies outside the scope.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems:    selectionProblems,
	}, func(ctx context.Context, input *AssetPurgeInput) (*AssetLifecycleOutput, error) {
		request, repositoryID, err := purgeRequest(ctx, deps.Assets, input, true)
		if err != nil {
			return nil, err
		}
		result, err := deps.Assets.EmptyAssetTrash(ctx, request, repositoryID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &AssetLifecycleOutput{Body: purgeDTO(result)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/trash-holds",
		Summary:     "List held trashed Assets",
		Description: "List the Assets whose trashed files are held out of automatic expiry because the Trash inherited them from a Repository opened, copied, or restored into this catalog. Scoped to the caller's own Assets unless the caller is an administrator.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, http.StatusText(http.StatusBadRequest)),
			documented(http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized)),
			documented(http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)),
		},
	}, func(ctx context.Context, input *TrashHoldsInput) (*AssetTrashHoldsOutput, error) {
		repositoryID, err := RepositoryScope{RepositoryID: input.RepositoryID}.repository(ctx)
		if err != nil {
			return nil, err
		}
		held, err := deps.Assets.HeldTrashAssetIDs(ctx, repositoryID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		ids := make([]string, 0, len(held))
		for _, id := range held {
			ids = append(ids, id.String())
		}
		return &AssetTrashHoldsOutput{Body: AssetTrashHoldsDTO{AssetIDs: ids, Count: len(ids)}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/accept-retention",
		Summary:     "Accept retention for held trashed Assets",
		Description: "Lift the hold on the selected Assets' trashed files, or on every held file of one Repository in the caller's scope. The files then follow the configured retention counted from this acceptance; nothing is deleted now. Requires explicit confirmation.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, http.StatusText(http.StatusBadRequest)),
			documented(http.StatusUnauthorized, http.StatusText(http.StatusUnauthorized)),
			documented(http.StatusForbidden, http.StatusText(http.StatusForbidden)),
			documented(http.StatusNotFound, http.StatusText(http.StatusNotFound)),
			documented(http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)),
		},
	}, func(ctx context.Context, input *AssetPurgeInput) (*AssetRetentionAcceptedOutput, error) {
		request, repositoryID, err := purgeRequest(ctx, deps.Assets, input, false)
		if err != nil {
			return nil, err
		}
		result, err := deps.Assets.AcceptTrashRetention(ctx, request, repositoryID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &AssetRetentionAcceptedOutput{Body: AssetRetentionAcceptedDTO{Entries: result.Entries}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/assets/{id}",
		Summary:     "Delete asset",
		Description: "Move every file of the asset into its Repository's trash (.lumilio/trash). The asset is hidden from browsing with its metadata kept and can be restored until the trash retention expires. Nothing moves when a Repository is offline or a file changed since the last scan.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Asset deleted successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID format"),
			documented(http.StatusConflict, "asset_offline, asset_missing, or repository/conflict; no files moved"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *AssetLifecycleInput) (*MessageOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if _, err := readableAsset(ctx, deps.Assets, id); err != nil {
			return nil, err
		}
		if _, err := deps.Assets.DeleteAssets(ctx, trashRequest(ctx, input.Key, id)); err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Asset deleted successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/{id}/restore",
		Summary:     "Restore asset",
		Description: "Move the asset's trashed files back to their original paths and show it again with its metadata. A taken path is never overwritten; the file is restored under a free sibling name.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Asset restored; renamed destination paths are reported",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID format"),
			documented(http.StatusConflict, "asset_offline, asset_missing, or repository/conflict; no files moved"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *AssetLifecycleInput) (*AssetLifecycleOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if _, err := readableAsset(ctx, deps.Assets, id); err != nil {
			return nil, err
		}
		result, err := deps.Assets.RestoreAssets(ctx, trashRequest(ctx, input.Key, id))
		if err != nil {
			return nil, trashFailure(ctx, err)
		}
		return &AssetLifecycleOutput{Body: restoreDTO(result)}, nil
	})
}

// authorizeSelection checks the whole selection, each Asset once, before
// any side effect.
func authorizeSelection(ctx context.Context, service assets.Service, values []string) ([]uuid.UUID, error) {
	ids := make([]uuid.UUID, 0, len(values))
	seen := map[uuid.UUID]bool{}
	for _, value := range values {
		id, err := parseAsset(ctx, value)
		if err != nil {
			return nil, err
		}
		if seen[id] {
			continue
		}
		if _, err := readableAsset(ctx, service, id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
		seen[id] = true
	}
	return ids, nil
}

// purgeRequest checks a confirmed selection or Repository: exactly one of
// them (none of either for an empty trash, which then covers the caller's
// scope), a Repository only for an administrator, and every selected Asset
// accessible. The request records the explicit confirmation.
func purgeRequest(ctx context.Context, service assets.Service, input *AssetPurgeInput, empty bool) (trash.Request, uuid.NullUUID, error) {
	body := input.Body
	if !body.Confirm {
		return trash.Request{}, uuid.NullUUID{}, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("confirm must be true")))
	}
	if (empty && len(body.AssetIDs) != 0) || (!empty && len(body.AssetIDs) == 0 && body.RepositoryID == nil) || (len(body.AssetIDs) > 0 && body.RepositoryID != nil) {
		return trash.Request{}, uuid.NullUUID{}, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("choose a selection or one Repository")))
	}
	var repositoryID uuid.NullUUID
	if body.RepositoryID != nil {
		user, ok := httpx.Principal(ctx)
		if !ok || !auth.IsAdminRole(user.Role) {
			return trash.Request{}, repositoryID, httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("Repository-wide lifecycle actions require administrator access")))
		}
		id, err := uuid.Parse(*body.RepositoryID)
		if err != nil {
			return trash.Request{}, repositoryID, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		if err := service.CheckRepository(ctx, id); err != nil {
			return trash.Request{}, repositoryID, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		repositoryID = uuid.NullUUID{UUID: id, Valid: true}
	}
	ids, err := authorizeSelection(ctx, service, body.AssetIDs)
	if err != nil {
		return trash.Request{}, repositoryID, err
	}
	request := trashRequest(ctx, input.Key, ids...)
	request.ConfirmationType = "explicit_lifecycle_action"
	return request, repositoryID, nil
}

// trashRequest names the signed-in user as the actor of a lifecycle action;
// the Idempotency-Key becomes its journal request ID.
func trashRequest(ctx context.Context, key string, assetIDs ...uuid.UUID) trash.Request {
	request := trash.Request{AssetIDs: assetIDs, Actor: "web:user", RequestID: strings.TrimSpace(key)}
	if user, ok := httpx.Principal(ctx); ok {
		id := int32(user.UserID)
		request.ActorUserID = &id
		request.Actor = fmt.Sprintf("web:user:%d", id)
	}
	return request
}

// trashFailure answers a lifecycle failure: typed Asset Problems for
// unavailable files, repository/conflict for changed files or refused
// moves, and the 500 for anything else.
func trashFailure(ctx context.Context, err error) error {
	var rejection *trash.Rejection
	if !errors.As(err, &rejection) {
		log.Printf("asset trash operation failed: %v", err)
		return err
	}
	switch rejection.Reason {
	case trash.ReasonRepositoryOffline:
		return httpx.Fail(ctx, problem.New(problem.AssetOffline, err))
	case trash.ReasonAssetMissing, trash.ReasonTrashFileMissing:
		return httpx.Fail(ctx, problem.New(problem.AssetMissing, err))
	}
	repositoryID := ""
	if rejection.RepositoryID != uuid.Nil {
		repositoryID = rejection.RepositoryID.String()
	}
	return httpx.Fail(ctx, problem.NewRepositoryConflict(err, rejection.Reason, repositoryID, rejection.Actions()))
}

func purgeDTO(result trash.PurgeResult) AssetLifecycleResultDTO {
	return AssetLifecycleResultDTO{Files: result.Files, Assets: result.Assets, Entries: result.Entries, Bytes: result.Bytes, Renamed: []AssetRestoredPathDTO{}}
}

func restoreDTO(result trash.RestoreResult) AssetLifecycleResultDTO {
	renamed := make([]AssetRestoredPathDTO, 0, len(result.Renamed))
	for _, file := range result.Renamed {
		renamed = append(renamed, AssetRestoredPathDTO{AssetID: file.AssetID.String(), OriginalPath: file.OriginalPath, RestoredPath: file.RestoredPath})
	}
	return AssetLifecycleResultDTO{Files: result.Files, Renamed: renamed}
}
