package stacks

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/stacks"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the stack operations call. They are used only when a
// request arrives, so the spec export registers with a zero Deps.
type Deps struct {
	Stacks stacks.Service
	// Assets loads the Asset a request names, to check its owner.
	Assets assets.Service
}

// AssetInput names an Asset.
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID"`
}

// StackOutput is the stack an Asset belongs to.
type StackOutput struct {
	Body StackByAssetResponseDTO
}

// MediaItemOutput is the logical media item an Asset belongs to.
type MediaItemOutput struct {
	Body MediaItemByAssetResponseDTO
}

// CreateManualStackInput is the Assets to stack.
type CreateManualStackInput struct {
	Body CreateManualStackRequestDTO
}

// CreateManualStackOutput is the new stack.
type CreateManualStackOutput struct {
	Body StackDTO
}

// SuccessOutput reports that an operation succeeded.
type SuccessOutput struct {
	Body httpx.SuccessResponse
}

// RepositoryInput names a repository.
type RepositoryInput struct {
	ID string `path:"id" format:"uuid" doc:"Repository ID"`
}

// AutoDetectStacksOutput is the number of stacks detection created.
type AutoDetectStacksOutput struct {
	Body AutoDetectStacksResponseDTO
}

// Register adds the stack and media-item operations to api.
func Register(api huma.API, deps Deps) {
	// The asset group's optional authentication; reads check the Asset's
	// owner themselves and changes also require a session.
	read := []httpx.Guard{httpx.Initialized, httpx.OptionalAuth}
	change := []httpx.Guard{httpx.Initialized, httpx.OptionalAuth, httpx.Auth}
	notFound := httpx.Problem{Status: http.StatusNotFound, Description: http.StatusText(http.StatusNotFound)}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}/stack",
		Summary:     "Get asset stack",
		Description: "Returns the stack (group) that contains the specified asset",
		Tags:        []string{"assets"},
		Guards:      read,
		Problems:    []httpx.Problem{notFound},
	}, func(ctx context.Context, input *AssetInput) (*StackOutput, error) {
		assetID, err := authorizedAsset(ctx, deps.anyOwner, input.ID)
		if err != nil {
			return nil, err
		}
		info, err := deps.Stacks.GetStackByAssetAny(ctx, assetID, httpx.OwnerScope(ctx))
		if err != nil {
			if errors.Is(err, stacks.ErrStackNotFound) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			}
			return nil, err
		}
		return &StackOutput{Body: StackByAssetResponseDTO{AssetID: assetID.String(), Stack: toStackDTO(info)}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}/media-item",
		Summary:     "Get logical media item",
		Description: "Returns the logical media item and its RAW/JPEG, Live Photo, or edited components",
		Tags:        []string{"assets"},
		Guards:      read,
		Problems:    []httpx.Problem{notFound},
	}, func(ctx context.Context, input *AssetInput) (*MediaItemOutput, error) {
		assetID, err := authorizedAsset(ctx, deps.anyOwner, input.ID)
		if err != nil {
			return nil, err
		}
		item, err := deps.Stacks.GetMediaItemByAsset(ctx, assetID, httpx.OwnerScope(ctx))
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		components := make([]MediaItemComponentDTO, 0, len(item.Components))
		for _, component := range item.Components {
			components = append(components, MediaItemComponentDTO{
				AssetID: component.AssetID.String(), Relation: string(component.Relation), Position: component.Position,
			})
		}
		return &MediaItemOutput{Body: MediaItemByAssetResponseDTO{
			AssetID: assetID.String(),
			MediaItem: MediaItemDTO{
				MediaItemID: item.MediaItemID.String(), MediaKind: item.Kind,
				PrimaryAssetID: item.PrimaryAssetID.String(), Components: components,
			},
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/stacks",
		Summary:     "Create manual stack",
		Description: "Manually groups the specified assets into a new stack",
		Tags:        []string{"assets"},
		Guards:      change,
		Status:      http.StatusCreated,
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: http.StatusText(http.StatusBadRequest)},
			{Status: http.StatusConflict, Description: http.StatusText(http.StatusConflict)},
		},
	}, func(ctx context.Context, input *CreateManualStackInput) (*CreateManualStackOutput, error) {
		if len(input.Body.AssetIDs) < 2 {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("at least 2 asset IDs are required")))
		}
		assetIDs := make([]uuid.UUID, len(input.Body.AssetIDs))
		for i, raw := range input.Body.AssetIDs {
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			assetIDs[i] = id
		}
		// Every Asset in the stack must belong to the caller, unless the
		// caller is an administrator.
		for _, id := range assetIDs {
			if _, err := authorizedAsset(ctx, deps.activeOwner, id.String()); err != nil {
				return nil, err
			}
		}
		info, err := deps.Stacks.CreateManualStack(ctx, assetIDs)
		if err != nil {
			if errors.Is(err, stacks.ErrAssetAlreadyStacked) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			}
			return nil, err
		}
		return &CreateManualStackOutput{Body: toStackDTO(info)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/assets/{id}/stack",
		Summary:     "Remove asset from stack",
		Description: "Removes an asset from its stack, making it standalone",
		Tags:        []string{"assets"},
		Guards:      change,
	}, func(ctx context.Context, input *AssetInput) (*SuccessOutput, error) {
		assetID, err := authorizedAsset(ctx, deps.activeOwner, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Stacks.RemoveFromStack(ctx, assetID); err != nil {
			return nil, err
		}
		return &SuccessOutput{Body: httpx.SuccessResponse{Message: "Asset removed from stack"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/repositories/{id}/stacks/detect",
		Summary:     "Auto-detect stacks",
		Description: "Merges RAW/JPEG and Live Photo components into logical media items, then detects burst presentation stacks",
		Tags:        []string{"repositories"},
		Guards:      []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized},
	}, func(ctx context.Context, input *RepositoryInput) (*AutoDetectStacksOutput, error) {
		repositoryID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		count, err := deps.Stacks.AutoDetectStacks(ctx, repositoryID)
		if err != nil {
			return nil, err
		}
		return &AutoDetectStacksOutput{Body: AutoDetectStacksResponseDTO{RepositoryID: repositoryID.String(), StacksCreated: count}}, nil
	})
}

// ownerLoader reads the owner of an Asset.
type ownerLoader func(ctx context.Context, assetID uuid.UUID) (*int32, error)

// activeOwner reads the owner of an active Asset; anyOwner reads it in any
// lifecycle state.
func (d Deps) activeOwner(ctx context.Context, assetID uuid.UUID) (*int32, error) {
	asset, err := d.Assets.GetAsset(ctx, assetID)
	if err != nil {
		return nil, err
	}
	return asset.OwnerID, nil
}

func (d Deps) anyOwner(ctx context.Context, assetID uuid.UUID) (*int32, error) {
	asset, err := d.Assets.GetAssetAny(ctx, assetID)
	if err != nil {
		return nil, err
	}
	return asset.OwnerID, nil
}

// authorizedAsset parses raw and checks that the caller may use the Asset it
// names: a missing Asset is 404, and an Asset with an owner needs a session
// (401) of an administrator or the owner (403).
func authorizedAsset(ctx context.Context, owner ownerLoader, raw string) (uuid.UUID, error) {
	assetID, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	ownerID, err := owner(ctx, assetID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		return uuid.Nil, err
	}
	if ownerID == nil {
		return assetID, nil
	}
	user, ok := httpx.Principal(ctx)
	if !ok {
		return uuid.Nil, httpx.Fail(ctx, problem.New(problem.AuthenticationRequired, errors.New("authentication required")))
	}
	if auth.IsAdminRole(user.Role) || int32(user.UserID) == *ownerID {
		return assetID, nil
	}
	return uuid.Nil, httpx.Fail(ctx, problem.New(problem.PermissionDenied, errors.New("access denied")))
}

func toStackDTO(info *stacks.StackInfo) StackDTO {
	members := make([]StackMemberDTO, len(info.Members))
	for i, member := range info.Members {
		members[i] = StackMemberDTO{
			MediaItemID:    member.MediaItemID.String(),
			PrimaryAssetID: member.AssetID.String(),
			Position:       member.Position,
		}
	}
	return StackDTO{
		StackID:     info.StackID.String(),
		StackKind:   string(info.Kind),
		MemberCount: info.MemberCount,
		Members:     members,
	}
}
