package assetbrowse

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"server/internal/api/assetquery"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/search/indexing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

const (
	maxImageSearchUploadBytes         = 256 << 20
	imageSearchMultipartMemoryBytes   = 32 << 20
	imageSearchMultipartOverheadBytes = 8 << 20
)

type searchInput struct {
	Body assetquery.SearchAssetsRequestDTO
}

type searchOutput struct {
	Body assetquery.SearchAssetsResponseDTO
}

type searchByImageInput struct {
	httpx.RequestBody
}

var imageSearchBody = &huma.RequestBody{
	Required: true,
	Content: map[string]*huma.MediaType{"multipart/form-data": {Schema: &huma.Schema{
		Type:     huma.TypeObject,
		Required: []string{"file"},
		Properties: map[string]*huma.Schema{
			"file":              {Type: huma.TypeString, Format: "binary", Description: "Query image"},
			"filter":            {Type: huma.TypeString, Description: "JSON AssetFilterDTO"},
			"limit":             {Type: huma.TypeInteger, Description: "Page size"},
			"offset":            {Type: huma.TypeInteger, Description: "Page offset"},
			"top_results_limit": {Type: huma.TypeInteger, Description: "KNN cap, maximum 200"},
			"viewer_timezone":   {Type: huma.TypeString, Description: "Viewer timezone"},
		},
	}}},
}

func registerSearch(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/search",
		Summary:     "Search assets",
		Description: "Search assets with optional top results enhancement, filename fallback, or visual similarity to a catalog asset. A limit outside 1–100 is 20 and a negative offset 0.",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Assets searched successfully",
		Problems: []httpx.Problem{
			invalid,
			documented(http.StatusNotFound, "Query asset not found"),
			documented(http.StatusConflict, "Query asset has no Image Semantic Analysis embedding"),
			documented(http.StatusServiceUnavailable, "Image Semantic Analysis unavailable"),
			internal,
		},
		// The handler clamps the pagination and validates the rest itself.
		SkipValidateBody: true,
	}, func(ctx context.Context, input *searchInput) (*searchOutput, error) {
		request := input.Body
		assetquery.NormalizePagination(&request.Pagination)
		if err := assetquery.ValidateSortBy(request.SortBy); err != nil {
			return nil, badRequest(ctx, err)
		}
		if err := assetquery.RejectSearchStackMode(request.StackMode); err != nil {
			return nil, badRequest(ctx, err)
		}
		if err := assetquery.ValidateEnhancementMode(request.EnhancementMode); err != nil {
			return nil, badRequest(ctx, err)
		}
		if strings.TrimSpace(request.EnhancementMode) == "" {
			request.EnhancementMode = string(assets.SearchEnhancementModeAuto)
		}

		similarID, err := similarTo(request.SimilarToAssetID)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		query := strings.TrimSpace(request.Query)
		if similarID != nil && query != "" {
			return nil, badRequest(ctx, errors.New("query and similar_to_asset_id are mutually exclusive"))
		}
		if similarID != nil {
			if err := visibleQueryAsset(ctx, deps, *similarID); err != nil {
				return nil, err
			}
		}

		params, err := assetquery.Build(query, "filename", request.SortBy, request.ViewerTimezone, "", request.Filter, request.Pagination)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		result, err := deps.Assets.SearchBrowseItems(ctx, assets.SearchAssetsParams{
			QueryAssetsParams: scope(ctx, params),
			EnhancementMode:   assets.SearchEnhancementMode(request.EnhancementMode),
			TopResultsLimit:   request.TopResultsLimit,
			Debug:             request.Debug,
			SimilarToAssetID:  similarID,
		})
		if err != nil {
			log.Printf("Failed to search assets: %v", err)
			return nil, searchFailure(ctx, err)
		}
		return &searchOutput{Body: assetquery.SearchResponse(result, request.Pagination.Limit, request.Pagination.Offset)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/search/by-image",
		Summary:     "Search assets by image",
		Description: "Embed an uploaded image with Image Semantic Analysis and return visually similar catalog media. The original is reduced to an in-memory medium thumbnail, then discarded; it is not stored. RAW uses the same OpenPhoto path as ingest. Maximum upload size is 256 MiB.",
		Tags:        []string{"assets"},
		Guards:      browseGuards,
		Success:     "Assets searched successfully",
		Request:     imageSearchBody,
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request parameters, or an image over 256 MiB"),
			documented(http.StatusServiceUnavailable, "Image Semantic Analysis unavailable"),
			internal,
		},
		// The image may be up to 256 MiB, with 8 MiB for the rest of the
		// form, as before Huma; the form spills past 32 MiB to temporary
		// files. No read timeout, as before.
		MaxBodyBytes:    maxImageSearchUploadBytes + imageSearchMultipartOverheadBytes,
		BodyReadTimeout: -1,
	}, func(ctx context.Context, input *searchByImageInput) (*searchOutput, error) {
		request := input.Request()
		if err := request.ParseMultipartForm(imageSearchMultipartMemoryBytes); err != nil {
			if tooLarge(err) {
				return nil, badRequest(ctx, assets.ErrAssetFileTooLarge)
			}
			return nil, badRequest(ctx, err)
		}
		file, header, err := request.FormFile("file")
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		defer file.Close()
		if header.Size > maxImageSearchUploadBytes {
			return nil, badRequest(ctx, assets.ErrAssetFileTooLarge)
		}

		filename := filepath.Base(filepath.ToSlash(header.Filename))
		if filename == "." || filename == string(filepath.Separator) {
			filename = ""
		}
		queryPath, queryBytes, err := readImageSearchUpload(file, header)
		if err != nil {
			if tooLarge(err) {
				return nil, badRequest(ctx, assets.ErrAssetFileTooLarge)
			}
			return nil, badRequest(ctx, err)
		}
		if queryPath == "" && len(queryBytes) == 0 {
			return nil, badRequest(ctx, errors.New("empty image file"))
		}

		filter, err := imageSearchFilter(request.PostFormValue("filter"))
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		pagination := assetquery.PaginationDTO{
			Limit:  formInt(request.PostFormValue("limit"), 20),
			Offset: formInt(request.PostFormValue("offset"), 0),
		}
		assetquery.NormalizePagination(&pagination)
		params, err := assetquery.Build("", "filename", "", request.PostFormValue("viewer_timezone"), "", filter, pagination)
		if err != nil {
			return nil, badRequest(ctx, err)
		}
		result, err := deps.Assets.SearchBrowseItems(ctx, assets.SearchAssetsParams{
			QueryAssetsParams:  scope(ctx, params),
			EnhancementMode:    assets.SearchEnhancementModeOnly,
			TopResultsLimit:    formInt(request.PostFormValue("top_results_limit"), 0),
			QueryImage:         queryBytes,
			QueryImagePath:     queryPath,
			QueryImageFilename: filename,
		})
		if err != nil {
			log.Printf("Failed to search assets by image: %v", err)
			return nil, searchFailure(ctx, err)
		}
		return &searchOutput{Body: assetquery.SearchResponse(result, pagination.Limit, pagination.Offset)}, nil
	})
}

// searchFailure answers a search the assets capability could not run.
func searchFailure(ctx context.Context, err error) error {
	switch {
	case errors.Is(err, assets.ErrEmbeddingMissing):
		return httpx.Fail(ctx, problem.New(problem.ImageEmbeddingMissing, err))
	case errors.Is(err, indexing.ErrSemanticSearchUnavailable):
		return httpx.Fail(ctx, problem.New(problem.SemanticAnalysisUnavailable, err))
	case errors.Is(err, assets.ErrInvalidImageQuery), errors.Is(err, assets.ErrInvalidBrowseFilter):
		return badRequest(ctx, err)
	default:
		return err
	}
}

func similarTo(raw *string) (*uuid.UUID, error) {
	if raw == nil {
		return nil, nil
	}
	value := strings.TrimSpace(*raw)
	if value == "" {
		return nil, nil
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// visibleQueryAsset checks the caller may search by the Asset id: one
// without an owner, or one the caller owns or administers. Any other is as
// missing as an unknown one.
func visibleQueryAsset(ctx context.Context, deps Deps, id uuid.UUID) error {
	asset, err := deps.Assets.GetAssetAny(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		return err
	}
	if asset.OwnerID == nil {
		return nil
	}
	if user, ok := httpx.Principal(ctx); ok && (auth.IsAdminRole(user.Role) || int32(user.UserID) == *asset.OwnerID) {
		return nil
	}
	return httpx.Fail(ctx, problem.About(http.StatusNotFound, errors.New("asset not found")))
}

func readImageSearchUpload(file multipart.File, header *multipart.FileHeader) (string, []byte, error) {
	if osFile, ok := file.(*os.File); ok {
		if header.Size == 0 {
			info, err := osFile.Stat()
			if err != nil {
				return "", nil, err
			}
			if info.Size() == 0 {
				return "", nil, nil
			}
			if info.Size() > maxImageSearchUploadBytes {
				return "", nil, &http.MaxBytesError{Limit: maxImageSearchUploadBytes}
			}
		}
		return osFile.Name(), nil, nil
	}
	imageBytes, err := io.ReadAll(io.LimitReader(file, maxImageSearchUploadBytes+1))
	if err != nil {
		return "", nil, err
	}
	if int64(len(imageBytes)) > maxImageSearchUploadBytes {
		return "", nil, &http.MaxBytesError{Limit: maxImageSearchUploadBytes}
	}
	return "", imageBytes, nil
}

func tooLarge(err error) bool {
	var maxBytes *http.MaxBytesError
	return errors.As(err, &maxBytes)
}

func imageSearchFilter(raw string) (assetquery.AssetFilterDTO, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return assetquery.AssetFilterDTO{}, nil
	}
	var filter assetquery.AssetFilterDTO
	if err := json.Unmarshal([]byte(raw), &filter); err != nil {
		return assetquery.AssetFilterDTO{}, err
	}
	return filter, nil
}

// formInt reads an integer form field; absent or not an integer is fallback.
func formInt(raw string, fallback int) int {
	value, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil {
		return fallback
	}
	return value
}
