package sharing

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"server/internal/api/assetfiles"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/locations"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// noStore keeps a token-gated response out of every cache.
const noStore = "private, max-age=0, no-store"

// mediaCache allows short private caching only: a share's media is
// token-gated, not a permanently public URL, so it must never be cached at a
// shared proxy.
const mediaCache = "private, max-age=300"

// PublicShareInput names a public share by its token.
type PublicShareInput struct {
	Token string `path:"token" doc:"Share token"`
}

// PublicShareOutput is a public share's metadata.
type PublicShareOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         PublicShareMetadataDTO
}

// ListPublicShareAssetsInput pages a public share. A missing body is the
// first page.
type ListPublicShareAssetsInput struct {
	Token string `path:"token" doc:"Share token"`
	Body  *PublicShareAssetListRequestDTO
}

// ListPublicShareAssetsOutput is one page of a public share.
type ListPublicShareAssetsOutput struct {
	CacheControl string `header:"Cache-Control"`
	Body         PublicShareAssetListResponseDTO
}

// PublicShareThumbnailInput names a share asset's thumbnail.
type PublicShareThumbnailInput struct {
	Token   string `path:"token" doc:"Share token"`
	AssetID string `path:"assetId" doc:"Asset ID"`
	Size    string `query:"size" default:"medium" enum:"small,medium,large" doc:"Thumbnail size"`
}

// PublicShareWebMediaInput names a share asset's web media and the
// representation it is pinned to.
type PublicShareWebMediaInput struct {
	Token   string `path:"token" doc:"Share token"`
	AssetID string `path:"assetId" doc:"Asset ID"`
	Variant string `query:"variant" enum:"web,original" doc:"Pinned representation; omitted, the request redirects to the currently available one"`
}

// PublicShareAssetInput names a share asset.
type PublicShareAssetInput struct {
	Token   string `path:"token" doc:"Share token"`
	AssetID string `path:"assetId" doc:"Asset ID"`
}

// DownloadPublicShareInput optionally scopes a share's download.
type DownloadPublicShareInput struct {
	Token string `path:"token" doc:"Share token"`
	Body  *PublicShareDownloadRequestDTO
}

func registerPublic(api huma.API, deps Deps) {
	guards := []httpx.Guard{httpx.Initialized}
	shareNotFound := httpx.Problem{Status: http.StatusNotFound, Description: "Share not found or no longer available"}
	notFound := httpx.Problem{Status: http.StatusNotFound, Description: "Not found"}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/public/shares/{token}",
		Summary:     "Get public share metadata",
		Description: "Get a public share's de-sensitized metadata (title, asset count, expiry, download policy). Records one view.",
		Tags:        []string{"public-shares"},
		Guards:      guards,
		Problems:    []httpx.Problem{shareNotFound},
	}, func(ctx context.Context, input *PublicShareInput) (*PublicShareOutput, error) {
		link, err := resolve(ctx, deps.Shares.ResolvePublic, input.Token)
		if err != nil {
			return nil, err
		}
		if err := deps.Shares.RecordView(ctx, link.ShareID); err != nil {
			log.Printf("Failed to record share view: %v", err)
		}
		metadata := PublicShareMetadataDTO{
			Title:            link.Title,
			Description:      link.Description,
			AssetCount:       int(link.AssetCount),
			AllowDownload:    link.AllowDownload,
			IncludeOriginals: link.IncludeOriginals,
		}
		if link.ExpiresAt.Valid {
			metadata.ExpiresAt = link.ExpiresAt.Time
		}
		if link.CreatedAt.Valid {
			metadata.CreatedAt = link.CreatedAt.Time
		}
		return &PublicShareOutput{CacheControl: noStore, Body: metadata}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/public/shares/{token}/assets/list",
		Summary:     "List public share assets",
		Description: "Browse a public share's assets in date order. v1 is browse-only: no filter/search/sort.",
		Tags:        []string{"public-shares"},
		Guards:      guards,
		Problems: []httpx.Problem{
			shareNotFound,
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *ListPublicShareAssetsInput) (*ListPublicShareAssetsOutput, error) {
		link, err := resolve(ctx, deps.Shares.ResolvePublic, input.Token)
		if err != nil {
			return nil, err
		}
		var page PublicShareAssetListRequestDTO
		if input.Body != nil {
			page = *input.Body
		}
		limit := page.Limit
		if limit <= 0 || limit > 200 {
			limit = 50
		}
		offset := max(page.Offset, 0)
		result, err := deps.Assets.QueryBrowseItems(ctx, assets.QueryAssetsParams{
			Source:    deps.Shares.PublicAssetSource(link),
			StackMode: assets.StackModeExpanded,
			SortBy:    "date_captured",
			Limit:     limit,
			Offset:    offset,
		})
		if err != nil {
			log.Printf("Failed to list public share assets: %v", err)
			return nil, err
		}
		items := make([]PublicAssetDTO, 0, len(result.Items))
		for _, item := range result.Items {
			if item.MediaItem == nil {
				continue
			}
			asset := item.MediaItem.PrimaryAsset
			public := PublicAssetDTO{AssetID: asset.AssetID.String(), Type: asset.Type, Duration: asset.Duration}
			if asset.Width != nil {
				width := int32(*asset.Width)
				public.Width = &width
			}
			if asset.Height != nil {
				height := int32(*asset.Height)
				public.Height = &height
			}
			if asset.TakenTime.Valid {
				taken := asset.TakenTime.Time
				public.TakenTime = &taken
			}
			items = append(items, public)
		}
		return &ListPublicShareAssetsOutput{CacheControl: noStore, Body: PublicShareAssetListResponseDTO{
			Items: items, Total: int(result.TotalVisible), Limit: limit, Offset: offset,
		}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/public/shares/{token}/assets/{assetId}/thumbnail",
		Summary:     "Get public share asset thumbnail",
		Description: "Serve a thumbnail for an asset that belongs to this share.",
		Tags:        []string{"public-shares"},
		Guards:      guards,
		Success:     "Thumbnail image file",
		Stream:      []string{"image/jpeg"},
		Problems:    []httpx.Problem{notFound},
	}, func(ctx context.Context, input *PublicShareThumbnailInput) (*huma.StreamResponse, error) {
		link, err := resolve(ctx, deps.Shares.ResolvePublic, input.Token)
		if err != nil {
			return nil, err
		}
		asset, err := resolveAsset(ctx, deps.Shares.AssetInShare, deps.Assets.GetAssetAny, link, input.AssetID)
		if err != nil {
			return nil, err
		}
		thumbnail, err := deps.Assets.GetThumbnailByAssetIDAndSize(ctx, asset.AssetID, input.Size)
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		repositoryPath, err := artifact.ThumbnailIdentity(*thumbnail).Path()
		if err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		repositoryFS, file, err := deps.Files.OpenPrivate(ctx, thumbnail.RepositoryID, repositoryPath)
		if err != nil {
			if !errors.Is(err, locations.ErrRepositoryUnresolved) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			}
			if errors.Is(err, storage.ErrRepositoryOffline) {
				// An unplugged drive is recoverable, never a server fault.
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			}
			return nil, err
		}
		return serveFile(ctx, repositoryFS, file, thumbnail.ArtifactName, http.Header{"Cache-Control": {mediaCache}})
	})

	webMedia := func(assetType, suffix, contentType, summary, description, success, mediaType string) {
		kind := strings.ToLower(assetType)
		httpx.Register(api, httpx.Operation{
			Method:      http.MethodGet,
			Path:        "/api/v1/public/shares/{token}/assets/{assetId}/web-" + kind,
			Summary:     summary,
			Description: description,
			Tags:        []string{"public-shares"},
			Guards:      guards,
			Success:     success,
			Stream:      []string{mediaType},
			Responses:   []httpx.Response{{Status: http.StatusTemporaryRedirect, Description: http.StatusText(http.StatusTemporaryRedirect)}},
			Problems:    []httpx.Problem{notFound},
		}, func(ctx context.Context, input *PublicShareWebMediaInput) (*huma.StreamResponse, error) {
			link, err := resolve(ctx, deps.Shares.ResolvePublic, input.Token)
			if err != nil {
				return nil, err
			}
			asset, err := resolveAsset(ctx, deps.Shares.AssetInShare, deps.Assets.GetAssetAny, link, input.AssetID)
			if err != nil {
				return nil, err
			}
			if asset.Type != assetType {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, fmt.Errorf("asset is not %s", kind)))
			}
			requested := assetfiles.Variant(input.Variant)
			repositoryFS, file, opened, err := assetfiles.OpenVariant(ctx, deps.Files, asset.AssetID, asset.ContentID, suffix, requested)
			if err != nil {
				switch {
				case errors.Is(err, storage.ErrRepositoryOffline):
					return nil, httpx.Fail(ctx, problem.New(problem.AssetOffline, err))
				case errors.Is(err, locations.ErrAssetUnavailable):
					return nil, httpx.Fail(ctx, problem.New(problem.AssetMissing, err))
				case errors.Is(err, fs.ErrNotExist):
					return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
				default:
					return nil, err
				}
			}
			if requested == "" {
				_ = file.Close()
				_ = repositoryFS.Close()
				return httpx.Stream(func(w http.ResponseWriter, r *http.Request) {
					// Path-relative (http.Redirect would root it) so an API
					// mounted under a proxy prefix still resolves; the rest of
					// the query is preserved.
					query := r.URL.Query()
					query.Set(assetfiles.VariantQuery, string(opened))
					w.Header().Set("Cache-Control", "no-store")
					w.Header().Set("Location", path.Base(r.URL.Path)+"?"+query.Encode())
					w.WriteHeader(http.StatusTemporaryRedirect)
				}), nil
			}
			servedType := contentType
			if opened != assetfiles.Web && assetType == "AUDIO" {
				servedType = assetfiles.AudioContentType(asset.MimeType, asset.OriginalFilename)
			}
			return serveFile(ctx, repositoryFS, file, asset.OriginalFilename, http.Header{
				"Cache-Control": {mediaCache}, "Content-Type": {servedType}, "Accept-Ranges": {"bytes"},
			})
		})
	}
	webMedia("VIDEO", "_web.mp4", "video/mp4", "Get public share asset web video",
		"Serve the web-optimized video for an asset that belongs to this share.", "Web-optimized video file", "video/mp4")
	webMedia("AUDIO", "_web.mp3", "audio/mpeg", "Get public share asset web audio",
		"Serve the web-optimized audio for an asset that belongs to this share.", "Web-optimized audio file", "audio/mpeg")

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/public/shares/{token}/assets/{assetId}/original",
		Summary:     "Get public share original file",
		Description: "Serve the original file for an asset that belongs to this share. Requires allow_download and include_originals to both be enabled.",
		Tags:        []string{"public-shares"},
		Guards:      guards,
		Success:     "Original file content",
		Stream:      []string{"application/octet-stream"},
		Problems: []httpx.Problem{
			{Status: http.StatusForbidden, Description: "Original downloads are not enabled for this share"},
			notFound,
		},
	}, func(ctx context.Context, input *PublicShareAssetInput) (*huma.StreamResponse, error) {
		link, err := resolve(ctx, deps.Shares.ResolvePublic, input.Token)
		if err != nil {
			return nil, err
		}
		if !link.AllowDownload || !link.IncludeOriginals {
			return nil, httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("original downloads are not enabled for this share")))
		}
		asset, err := resolveAsset(ctx, deps.Shares.AssetInShare, deps.Assets.GetAssetAny, link, input.AssetID)
		if err != nil {
			return nil, err
		}
		opened, err := deps.Files.OpenAsset(ctx, asset.AssetID)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			}
			return nil, err
		}
		return serveFile(ctx, opened.Repository, opened.File, asset.OriginalFilename, http.Header{
			"Cache-Control":       {noStore},
			"Content-Type":        {asset.MimeType},
			"Content-Disposition": {fmt.Sprintf("attachment; filename=\"%s\"", asset.OriginalFilename)},
		})
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/public/shares/{token}/download",
		Summary:     "Download public share",
		Description: "Serve the share's original files (optionally scoped to a subset via asset_ids) as a zip archive. Requires allow_download to be enabled.",
		Tags:        []string{"public-shares"},
		Guards:      guards,
		Success:     "Zip archive",
		Stream:      []string{"application/zip"},
		Problems: []httpx.Problem{
			{Status: http.StatusForbidden, Description: "Downloads are not enabled for this share"},
			notFound,
		},
	}, func(ctx context.Context, input *DownloadPublicShareInput) (*huma.StreamResponse, error) {
		link, err := resolve(ctx, deps.Shares.ResolvePublic, input.Token)
		if err != nil {
			return nil, err
		}
		if !link.AllowDownload {
			return nil, httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("downloads are not enabled for this share")))
		}
		var subset []string
		if input.Body != nil {
			subset = input.Body.AssetIDs
		}
		targetIDs := []uuid.UUID(link.AssetIds)
		if len(subset) > 0 {
			filtered := make([]uuid.UUID, 0, len(subset))
			for _, raw := range subset {
				id, err := uuid.Parse(raw)
				if err != nil {
					continue
				}
				if deps.Shares.AssetInShare(link, id) {
					filtered = append(filtered, id)
				}
			}
			targetIDs = filtered
		}
		type entry struct {
			assetID  uuid.UUID
			filename string
		}
		entries := make([]entry, 0, len(targetIDs))
		for _, assetID := range targetIDs {
			asset, err := deps.Assets.GetAssetAny(ctx, assetID)
			if err != nil {
				continue
			}
			opened, err := deps.Files.OpenAsset(ctx, asset.AssetID)
			if err != nil {
				continue
			}
			_ = opened.Close()
			entries = append(entries, entry{assetID: asset.AssetID, filename: asset.OriginalFilename})
		}
		if len(entries) == 0 {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, errors.New("no downloadable files in this share")))
		}

		filename := fmt.Sprintf("lumilio-share-%s.zip", time.Now().Format("20060102-150405"))
		return httpx.Stream(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
			w.WriteHeader(http.StatusOK)

			zipWriter := zip.NewWriter(w)
			archiveNames := make(map[string]int, len(entries))
			for _, entry := range entries {
				if err := assetfiles.WriteZipEntry(r.Context(), deps.Files, zipWriter, archiveNames, entry.assetID, entry.filename); err != nil {
					log.Printf("Failed to write share asset to zip: %v", err)
					_ = zipWriter.Close()
					return
				}
			}
			if err := zipWriter.Close(); err != nil {
				log.Printf("Failed to finalize share download zip: %v", err)
			}
		}), nil
	})
}

// resolve authorizes a public share token through resolvePublic, which
// returns the sharing capability's share link L. Every public operation
// calls it first; expired, revoked, and unknown tokens are deliberately
// indistinguishable, so a token cannot be probed.
func resolve[L any](ctx context.Context, resolvePublic func(context.Context, string) (L, error), token string) (L, error) {
	var none L
	token = strings.TrimSpace(token)
	if token == "" {
		return none, httpx.Fail(ctx, problem.About(http.StatusNotFound, errors.New("missing token")))
	}
	link, err := resolvePublic(ctx, token)
	if err != nil {
		return none, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return link, nil
}

// resolveAsset authorizes the asset raw names against the resolved share's
// snapshot before any media is touched, then loads it through getAsset. An
// asset outside the share is as missing as an unknown one.
func resolveAsset[L, A any](ctx context.Context, inShare func(L, uuid.UUID) bool, getAsset func(context.Context, uuid.UUID) (A, error), link L, raw string) (A, error) {
	var none A
	assetID, err := uuid.Parse(raw)
	if err != nil {
		return none, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	if !inShare(link, assetID) {
		return none, httpx.Fail(ctx, problem.About(http.StatusNotFound, errors.New("asset not in share")))
	}
	asset, err := getAsset(ctx, assetID)
	if err != nil {
		return none, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
	}
	return asset, nil
}

// serveFile answers with file, closing it and its RepositoryFS once served:
// header first, then http.ServeContent, which answers Range and conditional
// requests. A file that cannot be described is the about:blank 500.
func serveFile(ctx context.Context, repositoryFS *storage.RepositoryFS, file *os.File, filename string, header http.Header) (*huma.StreamResponse, error) {
	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		_ = repositoryFS.Close()
		return nil, err
	}
	return httpx.Stream(func(w http.ResponseWriter, r *http.Request) {
		defer repositoryFS.Close()
		defer file.Close()
		for name := range header {
			// An empty value leaves the header unset, so http.ServeContent
			// derives the Content-Type from the filename.
			if value := header.Get(name); value != "" {
				w.Header().Set(name, value)
			}
		}
		http.ServeContent(w, r, filename, info.ModTime(), file)
	}), nil
}
