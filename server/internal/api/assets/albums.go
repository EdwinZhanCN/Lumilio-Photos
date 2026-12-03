package assets

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"regexp"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets/albums"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// CreateAlbumInput describes a new album.
type CreateAlbumInput struct {
	Body CreateAlbumRequestDTO
}

// AlbumOutput is an album with its count and cover.
type AlbumOutput struct {
	Body GetAlbumResponseDTO
}

// AlbumInput names an album.
type AlbumInput struct {
	ID int32 `path:"id" doc:"Album ID"`
}

// ScopedAlbumInput names an album and optionally scopes its Assets to one
// repository.
type ScopedAlbumInput struct {
	AlbumInput
	RepositoryScope
}

// ListAlbumsInput pages the caller's albums. A limit below 1 is the default
// 20 and one above 100 is 100; a negative offset is 0.
type ListAlbumsInput struct {
	Limit  int `query:"limit" default:"20" doc:"Maximum number of results (max 100)"`
	Offset int `query:"offset" default:"0" doc:"Number of results to skip for pagination"`
	RepositoryScope
}

// ListAlbumsOutput is one page of albums.
type ListAlbumsOutput struct {
	Body ListAlbumsResponseDTO
}

// UpdateAlbumInput changes an album.
type UpdateAlbumInput struct {
	AlbumInput
	Body UpdateAlbumRequestDTO
}

// AlbumAssetsOutput is the Assets of an album.
type AlbumAssetsOutput struct {
	Body AlbumAssetsResponseDTO
}

// AlbumAssetInput names an album and an Asset.
type AlbumAssetInput struct {
	AlbumInput
	AssetID string `path:"assetId" format:"uuid" doc:"Asset ID (UUID format)"`
}

// AddAssetToAlbumInput places an Asset in an album; an absent body places
// it at 0.
type AddAssetToAlbumInput struct {
	AlbumAssetInput
	Body *AddAssetToAlbumRequestDTO
}

// UpdateAssetPositionInput moves an Asset within an album.
type UpdateAssetPositionInput struct {
	AlbumAssetInput
	Body UpdateAssetPositionRequestDTO
}

// RebuildAlbumBioClipOutput reports the queued BioCLIP jobs.
type RebuildAlbumBioClipOutput struct {
	Body RebuildAlbumBioClipResponseDTO
}

func registerAlbums(api huma.API, deps Deps) {
	// The albums group authenticates first, then checks the setup gate.
	guards := []httpx.Guard{httpx.Auth, httpx.Initialized}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/albums",
		Summary:     "Create a new album",
		Description: "Create a new album for the authenticated user",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Album created successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request data"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusInternalServerError, "Failed to create album"),
		},
	}, func(ctx context.Context, input *CreateAlbumInput) (*AlbumOutput, error) {
		user, err := signedInUser(ctx)
		if err != nil {
			return nil, err
		}
		request := input.Body
		if err := checkAlbumType(ctx, request.AlbumType); err != nil {
			return nil, err
		}
		album := albums.NewAlbum{UserID: user, Name: request.AlbumName, Description: request.Description, Type: request.AlbumType}
		if request.CoverAssetID != nil && *request.CoverAssetID != "" {
			cover, err := coverAsset(ctx, *request.CoverAssetID)
			if err != nil {
				return nil, err
			}
			album.CoverAssetID = uuid.NullUUID{UUID: cover, Valid: true}
		}
		created, err := deps.Albums.CreateAlbum(ctx, album)
		if err != nil {
			log.Printf("Failed to create album: %v", err)
			return nil, err
		}
		return &AlbumOutput{Body: toAlbumResponseDTO(created)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/albums",
		Summary:     "List albums",
		Description: "Retrieve a paginated list of albums for the authenticated user",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Albums retrieved successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid parameters"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusInternalServerError, "Failed to retrieve albums"),
		},
	}, func(ctx context.Context, input *ListAlbumsInput) (*ListAlbumsOutput, error) {
		user, err := signedInUser(ctx)
		if err != nil {
			return nil, err
		}
		limit, offset := input.Limit, input.Offset
		if limit < 1 {
			limit = 20
		}
		if limit > 100 {
			limit = 100
		}
		if offset < 0 {
			offset = 0
		}
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		page, total, err := deps.Albums.ListAlbums(ctx, user, repositoryID, int64(limit), int64(offset))
		if err != nil {
			log.Printf("Failed to list albums for user %d: %v", user, err)
			return nil, err
		}
		items := make([]GetAlbumResponseDTO, len(page))
		for i, album := range page {
			items[i] = toAlbumResponseDTO(album)
		}
		return &ListAlbumsOutput{Body: ListAlbumsResponseDTO{Albums: items, Total: int(total), Limit: limit, Offset: offset}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/albums/{id}",
		Summary:     "Get album by ID",
		Description: "Retrieve a specific album by its ID",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Album retrieved successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album ID"),
			documented(http.StatusNotFound, "Album not found"),
		},
	}, func(ctx context.Context, input *ScopedAlbumInput) (*AlbumOutput, error) {
		if _, err := ownedAlbum(ctx, deps.Albums, input.ID); err != nil {
			return nil, err
		}
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		album, err := deps.Albums.GetAlbumSummary(ctx, input.ID, repositoryID)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		return &AlbumOutput{Body: toAlbumResponseDTO(album)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/albums/{id}",
		Summary:     "Update album",
		Description: "Update an existing album's information",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Album updated successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album ID or request data"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
			documented(http.StatusNotFound, "Album not found"),
			documented(http.StatusInternalServerError, "Failed to update album"),
		},
	}, func(ctx context.Context, input *UpdateAlbumInput) (*AlbumOutput, error) {
		request := input.Body
		if err := checkAlbumType(ctx, request.AlbumType); err != nil {
			return nil, err
		}
		if request.CoverAssetID != nil && *request.CoverAssetID != "" {
			if _, err := coverAsset(ctx, *request.CoverAssetID); err != nil {
				return nil, err
			}
		}
		album, err := ownedAlbum(ctx, deps.Albums, input.ID)
		if err != nil {
			return nil, err
		}
		changes := albums.Changes{Name: request.AlbumName, Description: request.Description, Type: request.AlbumType}
		if request.CoverAssetID != nil {
			cover, err := uuid.Parse(*request.CoverAssetID)
			if err != nil {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			changes.CoverAssetID = &cover
		}
		updated, err := deps.Albums.UpdateAlbum(ctx, album, changes)
		if err != nil {
			log.Printf("Failed to update album %d: %v", input.ID, err)
			return nil, err
		}
		return &AlbumOutput{Body: toAlbumResponseDTO(updated)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/albums/{id}",
		Summary:     "Delete album",
		Description: "Delete an album by its ID",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Album deleted successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album ID"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
			documented(http.StatusNotFound, "Album not found"),
			documented(http.StatusInternalServerError, "Failed to delete album"),
		},
	}, func(ctx context.Context, input *AlbumInput) (*SuccessOutput, error) {
		album, err := ownedAlbum(ctx, deps.Albums, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Albums.DeleteAlbum(ctx, album); err != nil {
			log.Printf("Failed to delete album %d: %v", input.ID, err)
			return nil, err
		}
		return &SuccessOutput{Body: httpx.SuccessResponse{Message: "Album deleted successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/albums/{id}/assets",
		Summary:     "Get assets in album",
		Description: "Retrieve all assets in a specific album",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Assets retrieved successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album ID"),
			documented(http.StatusNotFound, "Album not found"),
			documented(http.StatusInternalServerError, "Failed to retrieve album assets"),
		},
	}, func(ctx context.Context, input *ScopedAlbumInput) (*AlbumAssetsOutput, error) {
		repositoryID, err := input.repository(ctx)
		if err != nil {
			return nil, err
		}
		if _, err := ownedAlbum(ctx, deps.Albums, input.ID); err != nil {
			return nil, err
		}
		members, err := deps.Albums.GetAlbumAssets(ctx, input.ID, repositoryID)
		if err != nil {
			log.Printf("Failed to retrieve assets for album %d: %v", input.ID, err)
			return nil, err
		}
		items := make([]AlbumAssetDTO, 0, len(members))
		for _, member := range members {
			position := member.Position
			items = append(items, AlbumAssetDTO{AssetDTO: assetquery.ToAssetDTO(member.Asset), Position: &position, AddedTime: member.AddedTime})
		}
		return &AlbumAssetsOutput{Body: AlbumAssetsResponseDTO{AlbumID: int64(input.ID), Assets: items, Count: len(items)}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/albums/{id}/bioclip/rebuild",
		Summary:     "Queue BioCLIP for a bio album",
		Description: "Queue BioCLIP processing for photo assets in a bio album that do not yet have species predictions.",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "BioCLIP jobs queued successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album or album type"),
			documented(http.StatusUnauthorized, "Unauthorized"),
			documented(http.StatusForbidden, "Forbidden"),
			documented(http.StatusNotFound, "Album not found"),
			documented(http.StatusServiceUnavailable, "BioCLIP unavailable"),
		},
	}, func(ctx context.Context, input *AlbumInput) (*RebuildAlbumBioClipOutput, error) {
		album, err := ownedAlbum(ctx, deps.Albums, input.ID)
		if err != nil {
			return nil, err
		}
		queued, err := deps.Albums.RebuildBioClip(ctx, album)
		switch {
		case errors.Is(err, albums.ErrNotBioAlbum):
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		case errors.Is(err, albums.ErrBioCLIPUnavailable):
			return nil, httpx.Fail(ctx, problem.About(http.StatusServiceUnavailable, err))
		case err != nil:
			return nil, err
		}
		return &RebuildAlbumBioClipOutput{Body: RebuildAlbumBioClipResponseDTO{
			Status:       "queued",
			Message:      "BioCLIP processing queued successfully",
			QueuedAssets: queued,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/albums/{id}/assets/{assetId}",
		Summary:     "Add asset to album",
		Description: "Add an asset to a specific album",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Asset added to album successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album ID or asset ID"),
			documented(http.StatusNotFound, "Album not found"),
			documented(http.StatusInternalServerError, "Failed to add asset to album"),
		},
	}, func(ctx context.Context, input *AddAssetToAlbumInput) (*SuccessOutput, error) {
		assetID, err := parseAsset(ctx, input.AssetID)
		if err != nil {
			return nil, err
		}
		album, err := ownedAlbum(ctx, deps.Albums, input.ID)
		if err != nil {
			return nil, err
		}
		asset, err := deps.Assets.GetAsset(ctx, assetID)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		if err := ownerAccess(ctx, asset.OwnerID); err != nil {
			return nil, err
		}
		if err := sameOwner(ctx, asset.OwnerID, album); err != nil {
			return nil, err
		}
		var position int64
		if input.Body != nil && input.Body.Position != nil {
			position = int64(*input.Body.Position)
		}
		if err := deps.Albums.AddAssetToAlbum(ctx, album, assetID, position); err != nil {
			log.Printf("Failed to add asset %s to album %d: %v", assetID, input.ID, err)
			return nil, err
		}
		return &SuccessOutput{Body: httpx.SuccessResponse{Message: "Asset added to album successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/albums/{id}/assets/{assetId}",
		Summary:     "Remove asset from album",
		Description: "Remove an asset from a specific album",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Asset removed from album successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album ID or asset ID"),
			documented(http.StatusInternalServerError, "Failed to remove asset from album"),
		},
	}, func(ctx context.Context, input *AlbumAssetInput) (*SuccessOutput, error) {
		assetID, err := parseAsset(ctx, input.AssetID)
		if err != nil {
			return nil, err
		}
		album, err := ownedAlbum(ctx, deps.Albums, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Albums.RemoveAssetFromAlbum(ctx, album, assetID); err != nil {
			log.Printf("Failed to remove asset %s from album %d: %v", assetID, input.ID, err)
			return nil, err
		}
		return &SuccessOutput{Body: httpx.SuccessResponse{Message: "Asset removed from album successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/albums/{id}/assets/{assetId}/position",
		Summary:     "Update asset position in album",
		Description: "Update the position of an asset within a specific album",
		Tags:        []string{"albums"},
		Guards:      guards,
		Success:     "Asset position updated successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid album ID or asset ID"),
			documented(http.StatusInternalServerError, "Failed to update asset position"),
		},
	}, func(ctx context.Context, input *UpdateAssetPositionInput) (*SuccessOutput, error) {
		assetID, err := parseAsset(ctx, input.AssetID)
		if err != nil {
			return nil, err
		}
		if _, err := ownedAlbum(ctx, deps.Albums, input.ID); err != nil {
			return nil, err
		}
		if err := deps.Albums.MoveAssetInAlbum(ctx, input.ID, assetID, int64(input.Body.Position)); err != nil {
			log.Printf("Failed to update asset position in album: %v", err)
			return nil, err
		}
		return &SuccessOutput{Body: httpx.SuccessResponse{Message: "Asset position updated successfully"}}, nil
	})
}

// signedInUser is the ID of the session's user; the Auth guard has already
// required one.
func signedInUser(ctx context.Context) (int32, error) {
	user, ok := httpx.Principal(ctx)
	if !ok {
		return 0, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("user ID not found in token")))
	}
	return int32(user.UserID), nil
}

// ownedAlbum loads an album the caller owns, or any album for an
// administrator: a missing album is 404.
func ownedAlbum(ctx context.Context, service albums.Service, id int32) (albums.Album, error) {
	album, err := service.GetAlbum(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return albums.Album{}, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		return albums.Album{}, err
	}
	if err := ownerAccess(ctx, &album.UserID); err != nil {
		return albums.Album{}, err
	}
	return album, nil
}

// checkAlbumType accepts no type, an empty one, default, or bio.
func checkAlbumType(ctx context.Context, albumType *string) error {
	if albumType == nil {
		return nil
	}
	switch *albumType {
	case "", "default", "bio":
		return nil
	}
	return httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("album_type must be default or bio")))
}

// uuid4 is the form gin's uuid4 binding accepted for a cover Asset ID.
var uuid4 = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// coverAsset parses a cover Asset ID, which must be a lowercase version 4
// UUID, as gin's binding required.
func coverAsset(ctx context.Context, raw string) (uuid.UUID, error) {
	if !uuid4.MatchString(raw) {
		return uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("cover_asset_id must be a UUID")))
	}
	return uuid.Parse(raw)
}

func toAlbumDTO(album albums.Album) AlbumDTO {
	var cover *string
	if album.CoverAssetID.Valid {
		text := album.CoverAssetID.UUID.String()
		cover = &text
	}
	return AlbumDTO{
		AlbumID:      album.ID,
		UserID:       album.UserID,
		AlbumName:    album.Name,
		CreatedAt:    album.CreatedAt,
		UpdatedAt:    album.UpdatedAt,
		Description:  album.Description,
		CoverAssetID: cover,
		AlbumType:    album.Type,
	}
}

func toAlbumResponseDTO(album albums.Summary) GetAlbumResponseDTO {
	return GetAlbumResponseDTO{AlbumDTO: toAlbumDTO(album.Album), AssetCount: album.AssetCount, DisplayCoverAssetID: album.DisplayCoverAssetID}
}
