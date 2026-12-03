package assets

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/assets/albums"
	"server/internal/assets/stats"
	"server/internal/auth"
	"server/internal/search/indexing"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the asset, album, and stats operations call. They are used
// only when a request arrives, so the spec export registers with a zero
// Deps.
type Deps struct {
	Assets assets.Service
	Albums albums.Service
	Stats  *stats.Reader
	// Reprocessor requests pipeline stages for an Asset.
	Reprocessor Reprocessor
	// Locations opens an Asset's original, to find the repository that
	// keeps its edit sidecar.
	Locations assets.AssetLocator
	// Sidecars reads and writes the Studio edit sidecars.
	Sidecars SidecarStore
	// TrashRetentionDays is how long the repository trash keeps a deleted
	// file, reported by the delete preview.
	TrashRetentionDays int
}

// Reprocessor requests pipeline stages for an Asset; [assets.Reprocessor]
// implements it.
type Reprocessor interface {
	Reprocess(ctx context.Context, assetID, contentID uuid.UUID, assetType string, stages []string, full bool) (uuid.UUID, error)
}

// SidecarStore reads and writes the Studio edit sidecar an Asset keeps in
// its repository's .lumilio directory; a sidecar never written reads as nil.
type SidecarStore interface {
	ReadRepositorySidecar(ctx context.Context, repositoryID, assetID string) ([]byte, error)
	WriteRepositorySidecar(ctx context.Context, repositoryID, assetID string, data []byte) error
}

// AssetInput names an Asset.
type AssetInput struct {
	ID string `path:"id" format:"uuid" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// GetAssetInput names an Asset and the relations to include with it.
type GetAssetInput struct {
	AssetInput
	IncludeThumbnails bool `query:"include_thumbnails" default:"true" doc:"Include thumbnails"`
	IncludeTags       bool `query:"include_tags" default:"true" doc:"Include tags"`
	IncludeAlbums     bool `query:"include_albums" default:"true" doc:"Include albums"`
	IncludeSpecies    bool `query:"include_species" default:"true" doc:"Include species predictions"`
	IncludeOCR        bool `query:"include_ocr" default:"false" doc:"Include OCR Text Recognition results"`
	IncludeFaces      bool `query:"include_faces" default:"false" doc:"Include Person Recognition results"`
}

// AssetDetailOutput is an Asset with its relations.
type AssetDetailOutput struct {
	Body AssetDetailDTO
}

// AssetExifOutput is an Asset's raw EXIF.
type AssetExifOutput struct {
	Body AssetExifResponseDTO
}

// UpdateAssetInput replaces an Asset's specific metadata.
type UpdateAssetInput struct {
	AssetInput
	Body UpdateAssetRequestDTO
}

// MessageOutput reports what an operation did.
type MessageOutput struct {
	Body assetquery.MessageResponseDTO
}

// SuccessOutput reports that an operation succeeded.
type SuccessOutput struct {
	Body httpx.SuccessResponse
}

// AssetSidecarOutput is an Asset's edit sidecar.
type AssetSidecarOutput struct {
	Body AssetSidecarResponseDTO
}

// UpdateAssetSidecarInput stores an Asset's edit sidecar.
type UpdateAssetSidecarInput struct {
	AssetInput
	Body LumilioSidecarV1DTO
}

// AssetAlbumInput names an Asset and an album.
type AssetAlbumInput struct {
	AssetInput
	AlbumID int32 `path:"albumId" doc:"Album ID" example:"123"`
}

// AssetAlbumsOutput is the albums an Asset belongs to.
type AssetAlbumsOutput struct {
	Body AssetAlbumsResponseDTO
}

// UpdateRatingInput sets an Asset's rating.
type UpdateRatingInput struct {
	AssetInput
	Body UpdateRatingRequestDTO
}

// UpdateLikeInput sets whether an Asset is liked.
type UpdateLikeInput struct {
	AssetInput
	Body UpdateLikeRequestDTO
}

// UpdateRatingAndLikeInput sets an Asset's rating and like together.
type UpdateRatingAndLikeInput struct {
	AssetInput
	Body UpdateRatingAndLikeRequestDTO
}

// UpdateDescriptionInput sets an Asset's description.
type UpdateDescriptionInput struct {
	AssetInput
	Body UpdateDescriptionRequestDTO
}

// AssetTagsOutput is the tags on an Asset.
type AssetTagsOutput struct {
	Body AssetTagsResponseDTO
}

// AddAssetTagInput adds a manual tag to an Asset.
type AddAssetTagInput struct {
	AssetInput
	Body AddAssetTagRequestDTO
}

// AssetTagOutput is the tag an Asset now has.
type AssetTagOutput struct {
	Body AssetTagDTO
}

// AssetTagInput names an Asset and one of its tags.
type AssetTagInput struct {
	AssetInput
	TagID int `path:"tagId" doc:"Tag ID"`
}

// ListTagsInput searches the tag vocabulary. A limit below 1 is the default
// 20.
type ListTagsInput struct {
	Query string `query:"q" doc:"Search query (substring match)"`
	Limit int    `query:"limit" default:"20" doc:"Max results"`
}

// TagListOutput is a list of tags.
type TagListOutput struct {
	Body TagListResponseDTO
}

// ReprocessAssetInput names the stages to request for an Asset; an absent
// body requests every stage.
type ReprocessAssetInput struct {
	AssetInput
	Body *ReprocessAssetRequestDTO
}

// ReprocessAssetOutput is the receipt of a reprocess request.
type ReprocessAssetOutput struct {
	Body ReprocessAssetResponseDTO
}

// Register adds the asset, lifecycle, album, and stats operations to api.
func Register(api huma.API, deps Deps) {
	// Static paths first: a router that matches in registration order must
	// not take /assets/tags or /assets/trash-holds for an Asset ID.
	registerTags(api, deps)
	registerLifecycle(api, deps)
	registerAssets(api, deps)
	registerAlbums(api, deps)
	registerStats(api, deps)
}

// The asset group's guards: the setup gate and optional authentication;
// each operation checks the Asset's owner itself.
var assetGuards = []httpx.Guard{httpx.Initialized, httpx.OptionalAuth}

func documented(status int, description string) httpx.Problem {
	return httpx.Problem{Status: status, Description: description}
}

func registerAssets(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}",
		Summary:     "Get asset by ID",
		Description: "Retrieve detailed information about a specific asset. Optionally include thumbnails, tags, albums, BioCLIP Species Recognition predictions, OCR Text Recognition results, Person Recognition results, and captions.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Asset details with optional relationships",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID"),
			documented(http.StatusNotFound, "Asset not found"),
		},
	}, func(ctx context.Context, input *GetAssetInput) (*AssetDetailOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if _, err := readableAsset(ctx, deps.Assets, id); err != nil {
			return nil, err
		}
		detail, err := deps.Assets.GetAssetDetail(ctx, id)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		return &AssetDetailOutput{Body: toAssetDetailDTO(detail, input)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}/exif",
		Summary:     "Get raw asset EXIF",
		Description: "Retrieve the full exiftool JSON object stored for an asset during metadata processing.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Raw EXIF JSON",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID"),
			documented(http.StatusNotFound, "Asset or EXIF not found"),
		},
	}, func(ctx context.Context, input *AssetInput) (*AssetExifOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if _, err := readableAsset(ctx, deps.Assets, id); err != nil {
			return nil, err
		}
		raw, err := deps.Assets.GetAssetExifRaw(ctx, id)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		if len(raw) == 0 {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, errors.New("raw EXIF has not been extracted for this asset")))
		}
		var exif map[string]any
		if err := json.Unmarshal(raw, &exif); err != nil {
			return nil, err
		}
		return &AssetExifOutput{Body: AssetExifResponseDTO{AssetID: id.String(), ExifRaw: exif}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/assets/{id}",
		Summary:     "Update asset metadata",
		Description: "Update the specific metadata of an asset (e.g., photo EXIF data, video metadata).",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Asset updated successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID or request body"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
		// specific_metadata is stored as sent, whichever media type's shape
		// it has; its oneOf documents the shapes rather than checking them.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *UpdateAssetInput) (*MessageOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if _, err := activeAsset(ctx, deps.Assets, id); err != nil {
			return nil, err
		}
		if err := deps.Assets.UpdateAssetMetadata(ctx, id, input.Body.Metadata); err != nil {
			log.Printf("Failed to update asset metadata: %v", err)
			return nil, err
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Asset updated successfully"}}, nil
	})

	registerSidecar(api, deps)
	registerMetadata(api, deps)

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/{id}/albums/{albumId}",
		Summary:     "Add asset to album",
		Description: "Associate an asset with a specific album by asset ID and album ID.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Asset added to album successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID or album ID"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *AssetAlbumInput) (*MessageOutput, error) {
		assetID, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		asset, err := activeAsset(ctx, deps.Assets, assetID)
		if err != nil {
			return nil, err
		}
		album, err := deps.Albums.GetAlbum(ctx, input.AlbumID)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		if err := ownerAccess(ctx, &album.UserID); err != nil {
			return nil, err
		}
		if err := sameOwner(ctx, asset.OwnerID, album); err != nil {
			return nil, err
		}
		if err := deps.Albums.AddAssetToAlbum(ctx, album, assetID, 0); err != nil {
			log.Printf("Failed to add asset to album: %v", err)
			return nil, err
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Asset added to album successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}/albums",
		Summary:     "Get albums containing asset",
		Description: "Retrieve all albums that contain a specific asset",
		Tags:        []string{"albums"},
		Guards:      assetGuards,
		Success:     "Albums retrieved successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID"),
			documented(http.StatusInternalServerError, "Failed to retrieve asset albums"),
		},
	}, func(ctx context.Context, input *AssetInput) (*AssetAlbumsOutput, error) {
		assetID, err := parseAsset(ctx, input.ID)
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
		memberships, err := deps.Albums.GetAssetAlbums(ctx, assetID)
		if err != nil {
			log.Printf("Failed to retrieve albums for asset %s: %v", assetID, err)
			return nil, err
		}
		// An administrator sees every album; anyone else only their own.
		user, signedIn := httpx.Principal(ctx)
		items := make([]AssetAlbumDTO, 0, len(memberships))
		for _, membership := range memberships {
			if !signedIn || (!auth.IsAdminRole(user.Role) && int32(user.UserID) != membership.UserID) {
				continue
			}
			items = append(items, AssetAlbumDTO{
				GetAlbumResponseDTO: GetAlbumResponseDTO{AlbumDTO: toAlbumDTO(membership.Album)},
				Position:            &membership.Position,
				AddedTime:           membership.AddedTime,
			})
		}
		return &AssetAlbumsOutput{Body: AssetAlbumsResponseDTO{AssetID: assetID.String(), Albums: items, Count: len(items)}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/{id}/reprocess",
		Summary:     "Reprocess asset",
		Description: "Request catalog-owned analysis, derivative, transcode, and enrichment stages for an asset. Progress is reported from the receipt and desired/applied catalog state.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, http.StatusText(http.StatusBadRequest)),
			documented(http.StatusNotFound, http.StatusText(http.StatusNotFound)),
			documented(http.StatusInternalServerError, http.StatusText(http.StatusInternalServerError)),
		},
		// The body is optional and lenient, as before: unknown fields are
		// ignored.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *ReprocessAssetInput) (*ReprocessAssetOutput, error) {
		assetID, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		var request ReprocessAssetRequestDTO
		if input.Body != nil {
			request = *input.Body
		}
		for _, stage := range request.Tasks {
			if !assets.ValidReprocessStage(stage) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("invalid pipeline stage: "+stage)))
			}
		}
		asset, err := activeAsset(ctx, deps.Assets, assetID)
		if err != nil {
			return nil, err
		}
		receiptID, err := deps.Reprocessor.Reprocess(ctx, asset.ID, asset.ContentID, asset.Type, request.Tasks, request.ForceFullRetry)
		switch {
		case errors.Is(err, assets.ErrReprocessUnlocated):
			return nil, resolveFailure(ctx, err)
		case errors.Is(err, assets.ErrReprocessRefused):
			return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
		case err != nil:
			return nil, err
		}
		return &ReprocessAssetOutput{Body: ReprocessAssetResponseDTO{
			AssetID:   assetID.String(),
			ReceiptID: receiptID.String(),
			Status:    "queued",
			Message:   "Reprocessing request accepted",
		}}, nil
	})
}

func registerSidecar(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}/sidecar",
		Summary:     "Get asset edit sidecar",
		Description: "Retrieve the non-destructive Studio edit sidecar stored under the asset repository .lumilio directory.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Asset sidecar",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID"),
			documented(http.StatusNotFound, "Asset not found"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *AssetInput) (*AssetSidecarOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		asset, err := activeAsset(ctx, deps.Assets, id)
		if err != nil {
			return nil, err
		}
		repositoryID, source, err := deps.sidecarSource(ctx, id, asset)
		if err != nil {
			return nil, err
		}
		sidecar := LumilioSidecarV1DTO{Version: 1, AssetID: id.String(), Source: source, UpdatedAt: time.Now().UTC()}
		exists := false
		content, err := deps.Sidecars.ReadRepositorySidecar(ctx, repositoryID, id.String())
		if err != nil {
			return nil, err
		}
		if content != nil {
			if err := json.Unmarshal(content, &sidecar); err != nil {
				return nil, err
			}
			exists = true
		}
		if sidecar.Version == 0 {
			sidecar.Version = 1
		}
		if sidecar.AssetID == "" {
			sidecar.AssetID = id.String()
		}
		return &AssetSidecarOutput{Body: AssetSidecarResponseDTO{AssetID: id.String(), Exists: exists, Sidecar: sidecar}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/assets/{id}/sidecar",
		Summary:     "Update asset edit sidecar",
		Description: "Store non-destructive Studio edit data under the asset repository .lumilio directory.",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Asset sidecar saved",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID or request body"),
			documented(http.StatusNotFound, "Asset not found"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
		// The Server fills in version, asset_id, source, and updated_at, so
		// a client may leave them out, and the edit fields stay as lenient
		// as gin's binding was.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *UpdateAssetSidecarInput) (*AssetSidecarOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		asset, err := activeAsset(ctx, deps.Assets, id)
		if err != nil {
			return nil, err
		}
		sidecar := input.Body
		sidecar.Version = 1
		sidecar.AssetID = id.String()
		repositoryID, source, err := deps.sidecarSource(ctx, id, asset)
		if err != nil {
			return nil, err
		}
		sidecar.Source = source
		sidecar.UpdatedAt = time.Now().UTC()
		content, err := json.MarshalIndent(sidecar, "", "  ")
		if err != nil {
			return nil, err
		}
		if err := deps.Sidecars.WriteRepositorySidecar(ctx, repositoryID, id.String(), content); err != nil {
			return nil, err
		}
		return &AssetSidecarOutput{Body: AssetSidecarResponseDTO{AssetID: id.String(), Exists: true, Sidecar: sidecar}}, nil
	})
}

// sidecarSource finds the repository that keeps an Asset's sidecar and
// describes the original the edit applies to.
func (d Deps) sidecarSource(ctx context.Context, id uuid.UUID, asset assetFacts) (string, LumilioSidecarSourceDTO, error) {
	opened, err := d.Locations.OpenAsset(ctx, id)
	if err != nil {
		return "", LumilioSidecarSourceDTO{}, resolveFailure(ctx, err)
	}
	repositoryID := opened.Catalog.RepoID.String()
	projectedPath := opened.Path.String()
	_ = opened.Close()
	content, err := d.Assets.GetContent(ctx, asset.ContentID)
	if err != nil {
		return "", LumilioSidecarSourceDTO{}, err
	}
	hash := content.FullHash
	source := LumilioSidecarSourceDTO{
		OriginalFilename: asset.OriginalFilename,
		StoragePath:      projectedPath,
		MimeType:         asset.MimeType,
		FileSize:         content.FileSize,
		Hash:             &hash,
	}
	if asset.Width != nil {
		value := int32(*asset.Width)
		source.Width = &value
	}
	if asset.Height != nil {
		value := int32(*asset.Height)
		source.Height = &value
	}
	return repositoryID, source, nil
}

func registerMetadata(api huma.API, deps Deps) {
	metadataProblems := []httpx.Problem{
		documented(http.StatusBadRequest, "Bad request"),
		documented(http.StatusNotFound, "Asset not found"),
		documented(http.StatusInternalServerError, "Internal server error"),
	}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/assets/{id}/rating",
		Summary:     "Update asset rating",
		Description: "Update the rating (0-5) of a specific asset",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Rating updated successfully",
		Problems:    metadataProblems,
	}, func(ctx context.Context, input *UpdateRatingInput) (*MessageOutput, error) {
		id, err := changeableAsset(ctx, deps.Assets, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Assets.UpdateAssetRating(ctx, id, input.Body.Rating); err != nil {
			log.Printf("Failed to update asset rating: %v", err)
			return nil, err
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Rating updated successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/assets/{id}/like",
		Summary:     "Update asset like status",
		Description: "Update the like/favorite status of a specific asset",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Like status updated successfully",
		Problems:    metadataProblems,
	}, func(ctx context.Context, input *UpdateLikeInput) (*MessageOutput, error) {
		id, err := changeableAsset(ctx, deps.Assets, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Assets.UpdateAssetLike(ctx, id, input.Body.Liked); err != nil {
			log.Printf("Failed to update asset like status: %v", err)
			return nil, err
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Like status updated successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/assets/{id}/rating-and-like",
		Summary:     "Update asset rating and like status",
		Description: "Update both the rating (0-5) and like/favorite status of a specific asset",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Rating and like status updated successfully",
		Problems:    metadataProblems,
	}, func(ctx context.Context, input *UpdateRatingAndLikeInput) (*MessageOutput, error) {
		id, err := changeableAsset(ctx, deps.Assets, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Assets.UpdateAssetRatingAndLike(ctx, id, input.Body.Rating, input.Body.Liked); err != nil {
			log.Printf("Failed to update asset rating and like status: %v", err)
			return nil, err
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Rating and like status updated successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPut,
		Path:        "/api/v1/assets/{id}/description",
		Summary:     "Update asset description",
		Description: "Update the description metadata of an asset",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Description updated successfully",
		Problems:    metadataProblems,
	}, func(ctx context.Context, input *UpdateDescriptionInput) (*MessageOutput, error) {
		id, err := changeableAsset(ctx, deps.Assets, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Assets.UpdateAssetDescription(ctx, id, input.Body.Description); err != nil {
			log.Printf("Failed to update asset description: %v", err)
			return nil, err
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Description updated successfully"}}, nil
	})
}

func registerTags(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/tags",
		Summary:     "List/search tags",
		Description: "List all tags or search by name for autocomplete suggestions",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Tags retrieved successfully",
		Problems:    []httpx.Problem{documented(http.StatusInternalServerError, "Internal server error")},
	}, func(ctx context.Context, input *ListTagsInput) (*TagListOutput, error) {
		limit := input.Limit
		if limit <= 0 {
			limit = 20
		}
		tags, err := deps.Assets.SearchTags(ctx, input.Query, limit)
		if err != nil {
			log.Printf("Failed to list tags: %v", err)
			return nil, err
		}
		items := make([]TagDTO, 0, len(tags))
		for _, tag := range tags {
			item := TagDTO{TagID: tag.TagID, TagName: tag.TagName}
			if tag.Category != nil {
				item.Category = *tag.Category
			}
			items = append(items, item)
		}
		return &TagListOutput{Body: TagListResponseDTO{Tags: items}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}/tags",
		Summary:     "Get asset tags",
		Description: "Get all tags (manual and AI-generated) attached to an asset",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Tags retrieved successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad request"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *AssetInput) (*AssetTagsOutput, error) {
		id, err := parseAsset(ctx, input.ID)
		if err != nil {
			return nil, err
		}
		if _, err := readableAsset(ctx, deps.Assets, id); err != nil {
			return nil, err
		}
		raw, err := deps.Assets.GetAssetTags(ctx, id)
		if err != nil {
			log.Printf("Failed to get asset tags: %v", err)
			return nil, err
		}
		tags := []AssetTagDTO{}
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &tags); err != nil {
				log.Printf("Failed to decode asset tags: %v", err)
				return nil, err
			}
		}
		return &AssetTagsOutput{Body: AssetTagsResponseDTO{Tags: tags}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/{id}/tags",
		Summary:     "Add a manual tag to an asset",
		Description: "Resolve (creating if needed) a tag by name and link it to the asset with the manual source",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Tag added successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad request"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *AddAssetTagInput) (*AssetTagOutput, error) {
		id, err := changeableAsset(ctx, deps.Assets, input.ID)
		if err != nil {
			return nil, err
		}
		tag, err := deps.Assets.AddManualTagToAsset(ctx, id, input.Body.TagName)
		if err != nil {
			log.Printf("Failed to add tag to asset: %v", err)
			return nil, err
		}
		source := indexing.AssetTagSourceUser
		return &AssetTagOutput{Body: AssetTagDTO{TagID: tag.TagID, TagName: tag.TagName, Source: &source}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodDelete,
		Path:        "/api/v1/assets/{id}/tags/{tagId}",
		Summary:     "Remove a tag from an asset",
		Description: "Unlink a tag from an asset by tag ID",
		Tags:        []string{"assets"},
		Guards:      assetGuards,
		Success:     "Tag removed successfully",
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Bad request"),
			documented(http.StatusInternalServerError, "Internal server error"),
		},
	}, func(ctx context.Context, input *AssetTagInput) (*MessageOutput, error) {
		id, err := changeableAsset(ctx, deps.Assets, input.ID)
		if err != nil {
			return nil, err
		}
		if err := deps.Assets.RemoveTagFromAsset(ctx, id, input.TagID); err != nil {
			log.Printf("Failed to remove tag from asset: %v", err)
			return nil, err
		}
		return &MessageOutput{Body: assetquery.MessageResponseDTO{Message: "Tag removed successfully"}}, nil
	})
}

func toAssetDetailDTO(detail assets.AssetDetail, include *GetAssetInput) AssetDetailDTO {
	base := assetquery.ToAssetDTO(detail.Asset)
	fileSize := detail.FileSize
	hash := detail.ContentHash
	base.FileSize = &fileSize
	base.Hash = &hash
	if include.IncludeSpecies {
		base.SpeciesPredictions = detail.SpeciesPredictions
	}
	result := AssetDetailDTO{AssetDTO: base}
	if include.IncludeThumbnails && detail.Thumbnails != nil {
		result.Thumbnails = make([]AssetThumbnailDTO, len(detail.Thumbnails))
		for i, thumbnail := range detail.Thumbnails {
			result.Thumbnails[i] = AssetThumbnailDTO(thumbnail)
		}
	}
	if include.IncludeTags && detail.Tags != nil {
		result.Tags = make([]AssetTagDTO, len(detail.Tags))
		for i, tag := range detail.Tags {
			result.Tags[i] = AssetTagDTO(tag)
		}
	}
	if include.IncludeAlbums && detail.Albums != nil {
		result.Albums = make([]AssetAlbumRefDTO, len(detail.Albums))
		for i, album := range detail.Albums {
			result.Albums[i] = AssetAlbumRefDTO(album)
		}
	}
	if include.IncludeOCR && detail.OCR != nil {
		items := make([]AssetOCRTextItemDTO, len(detail.OCR.TextItems))
		for i, item := range detail.OCR.TextItems {
			items[i] = AssetOCRTextItemDTO(item)
		}
		result.OcrResult = &AssetOCRResultDTO{
			ModelID:          detail.OCR.ModelID,
			TotalCount:       detail.OCR.TotalCount,
			ProcessingTimeMs: detail.OCR.ProcessingTimeMs,
			CreatedAt:        detail.OCR.CreatedAt,
			UpdatedAt:        detail.OCR.UpdatedAt,
			TextItems:        items,
		}
	}
	if include.IncludeFaces && detail.Faces != nil {
		faces := make([]AssetFaceItemDTO, len(detail.Faces.Faces))
		for i, face := range detail.Faces.Faces {
			faces[i] = AssetFaceItemDTO(face)
		}
		result.FaceResult = &AssetFaceResultDTO{
			ModelID:          detail.Faces.ModelID,
			TotalFaces:       detail.Faces.TotalFaces,
			ProcessingTimeMs: detail.Faces.ProcessingTimeMs,
			CreatedAt:        detail.Faces.CreatedAt,
			UpdatedAt:        detail.Faces.UpdatedAt,
			Faces:            faces,
		}
	}
	return result
}

// parseAsset parses an Asset ID; Huma has already checked its format.
func parseAsset(ctx context.Context, raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return id, nil
}

// assetFacts are the fields of an Asset the operations act on.
type assetFacts struct {
	ID               uuid.UUID
	OwnerID          *int32
	ContentID        uuid.UUID
	Type             string
	OriginalFilename string
	MimeType         string
	Width            *int64
	Height           *int64
	LifecycleState   string
}

// activeAsset loads an active Asset the caller may use: a missing one is
// 404, and one with an owner needs a session (401) of an administrator or
// the owner (403).
func activeAsset(ctx context.Context, service assets.Service, id uuid.UUID) (assetFacts, error) {
	asset, err := service.GetAsset(ctx, id)
	if err != nil {
		return assetFacts{}, found(ctx, err)
	}
	return accessible(ctx, asset.AssetID, asset.OwnerID, asset.ContentID, asset.Type, asset.OriginalFilename, asset.MimeType, asset.Width, asset.Height, asset.LifecycleState)
}

// readableAsset loads an Asset in any lifecycle state, checked as
// [activeAsset] checks it: Missing and trashed metadata stays readable.
func readableAsset(ctx context.Context, service assets.Service, id uuid.UUID) (assetFacts, error) {
	asset, err := service.GetAssetAny(ctx, id)
	if err != nil {
		return assetFacts{}, found(ctx, err)
	}
	return accessible(ctx, asset.AssetID, asset.OwnerID, asset.ContentID, asset.Type, asset.OriginalFilename, asset.MimeType, asset.Width, asset.Height, asset.LifecycleState)
}

func accessible(ctx context.Context, id uuid.UUID, ownerID *int32, contentID uuid.UUID, assetType, filename, mimeType string, width, height *int64, state string) (assetFacts, error) {
	if err := ownerAccess(ctx, ownerID); err != nil {
		return assetFacts{}, err
	}
	return assetFacts{
		ID: id, OwnerID: ownerID, ContentID: contentID, Type: assetType,
		OriginalFilename: filename, MimeType: mimeType, Width: width, Height: height, LifecycleState: state,
	}, nil
}

// changeableAsset parses raw and checks it names an active Asset the caller
// may change.
func changeableAsset(ctx context.Context, service assets.Service, raw string) (uuid.UUID, error) {
	id, err := parseAsset(ctx, raw)
	if err != nil {
		return uuid.Nil, err
	}
	if _, err := activeAsset(ctx, service, id); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// found answers a failed load: a missing row is 404, anything else 500.
func found(ctx context.Context, err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return err
}

// ownerAccess lets anyone use what has no owner, and otherwise needs a
// session (auth/authentication-required) of an administrator or the owner
// (auth/permission-denied).
func ownerAccess(ctx context.Context, ownerID *int32) error {
	if ownerID == nil {
		return nil
	}
	user, ok := httpx.Principal(ctx)
	if !ok {
		return httpx.Fail(ctx, problem.New(problem.AuthenticationRequired, errors.New("authentication required")))
	}
	if auth.IsAdminRole(user.Role) || int32(user.UserID) == *ownerID {
		return nil
	}
	return httpx.Fail(ctx, problem.New(problem.PermissionDenied, errors.New("access denied")))
}

// sameOwner refuses, unless the caller is an administrator, to put an owned
// Asset in another user's album.
func sameOwner(ctx context.Context, assetOwner *int32, album albums.Album) error {
	if assetOwner == nil || *assetOwner == album.UserID {
		return nil
	}
	if user, ok := httpx.Principal(ctx); ok && auth.IsAdminRole(user.Role) {
		return nil
	}
	return httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("cross-user album access denied")))
}

// resolveFailure answers a failure to open an Asset's location: an offline
// repository is a 409 the user can act on, anything else a 500.
func resolveFailure(ctx context.Context, err error) error {
	if errors.Is(err, storage.ErrRepositoryOffline) {
		return httpx.Fail(ctx, problem.About(http.StatusConflict, err))
	}
	return err
}

// RepositoryScope optionally scopes a read to one repository.
type RepositoryScope struct {
	RepositoryID string `query:"repository_id" format:"uuid" doc:"Optional repository UUID filter"`
}

func (scope RepositoryScope) repository(ctx context.Context) (uuid.NullUUID, error) {
	raw := strings.TrimSpace(scope.RepositoryID)
	if raw == "" {
		return uuid.NullUUID{}, nil
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.NullUUID{}, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	return uuid.NullUUID{UUID: id, Valid: true}, nil
}
