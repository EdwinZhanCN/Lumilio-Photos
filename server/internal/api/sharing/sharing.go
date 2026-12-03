package sharing

import (
	"context"
	"errors"
	"net/http"
	"os"

	"server/internal/api/assetfiles"
	"server/internal/api/dto"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/sharing"
	"server/internal/storage"
	"server/internal/storage/layout"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the share-link operations call. They are used only when a
// request arrives, so the spec export registers with a zero Deps.
type Deps struct {
	Shares sharing.Service
	// Assets resolves a share's assets and their thumbnails.
	Assets assets.Service
	// Files opens the originals, derivatives, and thumbnails a public share
	// serves; [server/internal/storage/locations.Resolver] is the production
	// one.
	Files Files
}

// Files opens an asset's present original and a private file of a
// Repository.
type Files interface {
	assetfiles.Resolver
	OpenPrivate(ctx context.Context, repositoryID uuid.UUID, repositoryPath layout.Path) (*storage.RepositoryFS, *os.File, error)
}

// CreateShareLinkInput is a new share link.
type CreateShareLinkInput struct {
	Body CreateShareLinkRequestDTO
}

// CreateShareLinkOutput is the new link and its raw token.
type CreateShareLinkOutput struct {
	Body dto.CreateShareLinkResponseDTO
}

// ListShareLinksOutput is the signed-in user's share links.
type ListShareLinksOutput struct {
	Body ListShareLinksResponseDTO
}

// ShareLinkInput names a share link. An ID that is not a UUID is not found.
type ShareLinkInput struct {
	ID string `path:"id" doc:"Share ID"`
}

// UpdateShareLinkInput is a change to a share link.
type UpdateShareLinkInput struct {
	ID   string `path:"id" doc:"Share ID"`
	Body UpdateShareLinkRequestDTO
}

// ShareLinkOutput is one share link.
type ShareLinkOutput struct {
	Body dto.ShareLinkDTO
}

// SuccessOutput reports that an operation succeeded.
type SuccessOutput struct {
	Body httpx.SuccessResponse
}

// Register adds the share-link management and public share operations to
// api.
func Register(api huma.API, deps Deps) {
	registerLinks(api, deps)
	registerPublic(api, deps)
}

func registerLinks(api huma.API, deps Deps) {
	guards := []httpx.Guard{httpx.Auth, httpx.Initialized}
	unauthorized := httpx.Problem{Status: http.StatusUnauthorized, Description: "Unauthorized"}
	notFound := httpx.Problem{Status: http.StatusNotFound, Description: "Share link not found"}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/share-links",
		Summary:     "Create a share link",
		Description: "Resolve a source into an asset snapshot and create a revocable, time-limited public share link. The raw token is returned only in this response.",
		Tags:        []string{"share-links"},
		Guards:      guards,
		Success:     "Share link created successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request or source"},
			unauthorized,
			{Status: http.StatusInternalServerError, Description: "Failed to create share link"},
		},
	}, func(ctx context.Context, input *CreateShareLinkInput) (*CreateShareLinkOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		request := input.Body
		explicitIDs := make([]uuid.UUID, 0, len(request.AssetIDs))
		for _, raw := range request.AssetIDs {
			id, err := uuid.Parse(raw)
			if err != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			explicitIDs = append(explicitIDs, id)
		}
		link, rawToken, err := deps.Shares.Create(ctx, sharing.ShareLinkCreateParams{
			OwnerID:          int32(user.UserID),
			OwnerScope:       httpx.OwnerScope(ctx),
			Title:            request.Title,
			Description:      request.Description,
			SourceKind:       request.SourceKind,
			SourceRef:        request.SourceRef,
			ExplicitAssetIDs: explicitIDs,
			ExpiresInDays:    request.ExpiresInDays,
			AllowDownload:    request.AllowDownload,
			IncludeOriginals: request.IncludeOriginals,
		})
		if err != nil {
			if errors.Is(err, sharing.ErrShareLinkTooLarge) ||
				errors.Is(err, sharing.ErrShareLinkSourceEmpty) ||
				errors.Is(err, sharing.ErrShareLinkInvalidSource) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		return &CreateShareLinkOutput{Body: dto.CreateShareLinkResponseDTO{ShareLinkDTO: dto.ToShareLinkDTO(link), Token: rawToken}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/share-links",
		Summary:     "List share links",
		Description: "List all share links owned by the current user, newest first.",
		Tags:        []string{"share-links"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized},
	}, func(ctx context.Context, _ *struct{}) (*ListShareLinksOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		links, err := deps.Shares.List(ctx, int32(user.UserID))
		if err != nil {
			return nil, err
		}
		items := make([]dto.ShareLinkDTO, 0, len(links))
		for _, link := range links {
			items = append(items, dto.ToShareLinkDTO(link))
		}
		return &ListShareLinksOutput{Body: ListShareLinksResponseDTO{Items: items}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/share-links/{id}",
		Summary:     "Get a share link",
		Description: "Get one share link's metadata (never the token).",
		Tags:        []string{"share-links"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized, notFound},
	}, func(ctx context.Context, input *ShareLinkInput) (*ShareLinkOutput, error) {
		ownerID, shareID, err := ownerAndShare(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		link, err := deps.Shares.Get(ctx, ownerID, shareID)
		if err != nil {
			return nil, failLookup(ctx, err)
		}
		return &ShareLinkOutput{Body: dto.ToShareLinkDTO(link)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/share-links/{id}",
		Summary:     "Update a share link",
		Description: "Patch a share link's title/description/download settings, and/or extend its expiry by extend_days.",
		Tags:        []string{"share-links"},
		Guards:      guards,
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request"},
			unauthorized,
			notFound,
		},
	}, func(ctx context.Context, input *UpdateShareLinkInput) (*ShareLinkOutput, error) {
		ownerID, shareID, err := ownerAndShare(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		link, err := deps.Shares.UpdateSettings(ctx, ownerID, shareID, sharing.ShareLinkUpdateParams{
			Title:            input.Body.Title,
			Description:      input.Body.Description,
			AllowDownload:    input.Body.AllowDownload,
			IncludeOriginals: input.Body.IncludeOriginals,
			ExtendDays:       input.Body.ExtendDays,
		})
		if err != nil {
			return nil, failLookup(ctx, err)
		}
		return &ShareLinkOutput{Body: dto.ToShareLinkDTO(link)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/share-links/{id}/revoke",
		Summary:     "Revoke a share link",
		Description: "Immediately disable public access for a share link.",
		Tags:        []string{"share-links"},
		Guards:      guards,
		Problems:    []httpx.Problem{unauthorized, notFound},
	}, func(ctx context.Context, input *ShareLinkInput) (*ShareLinkOutput, error) {
		ownerID, shareID, err := ownerAndShare(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		link, err := deps.Shares.Revoke(ctx, ownerID, shareID)
		if err != nil {
			return nil, failLookup(ctx, err)
		}
		return &ShareLinkOutput{Body: dto.ToShareLinkDTO(link)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/share-links/{id}",
		Summary:     "Delete a share link",
		Description: "Permanently remove a share link record. Only expired or revoked links may be deleted.",
		Tags:        []string{"share-links"},
		Guards:      guards,
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Share link must be expired or revoked first"},
			unauthorized,
			notFound,
		},
	}, func(ctx context.Context, input *ShareLinkInput) (*SuccessOutput, error) {
		ownerID, shareID, err := ownerAndShare(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Shares.Delete(ctx, ownerID, shareID); err != nil {
			if errors.Is(err, sharing.ErrShareLinkNotDeletable) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, failLookup(ctx, err)
		}
		return &SuccessOutput{Body: httpx.SuccessResponse{Message: "Share link deleted"}}, nil
	})
}

// ownerAndShare is the signed-in user and the share link raw names; a raw
// ID that is not a UUID is not found.
func ownerAndShare(ctx context.Context, raw string) (int32, uuid.UUID, error) {
	user, err := httpx.RequirePrincipal(ctx)
	if err != nil {
		return 0, uuid.Nil, err
	}
	shareID, err := uuid.Parse(raw)
	if err != nil {
		return 0, uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return int32(user.UserID), shareID, nil
}

// failLookup answers a missing share link with 404.
func failLookup(ctx context.Context, err error) error {
	if errors.Is(err, sharing.ErrShareLinkNotFound) {
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return err
}
