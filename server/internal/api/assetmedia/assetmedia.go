package assetmedia

import (
	"archive/zip"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"server/internal/api/assetfiles"
	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/media/imagesource"
	"server/internal/media/imaging"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/layout"
	"server/internal/storage/locations"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
)

// Deps are what the media operations call.
type Deps struct {
	Assets assets.Service
	// MediaTokens admits a media request that carries a media token instead
	// of a session; [server/internal/auth.Service] is the production one.
	MediaTokens MediaTokens
	// Files opens originals, web representations, and thumbnails;
	// [server/internal/storage/locations.Resolver] is the production one.
	Files Files
}

// MediaTokens validates the short-lived media token of a media request.
type MediaTokens interface {
	ValidateMediaToken(ctx context.Context, token string) (*auth.MediaTokenClaims, error)
}

// Files opens an Asset's original, a local path to it, or a private file of
// a Repository.
type Files interface {
	assetfiles.Resolver
	LocalAssetPath(ctx context.Context, assetID uuid.UUID) (*locations.OpenedMedia, string, error)
	OpenPrivate(ctx context.Context, repositoryID uuid.UUID, repositoryPath layout.Path) (*storage.RepositoryFS, *os.File, error)
}

// Register adds the media operations to api.
func Register(api huma.API, deps Deps) {
	registerDownload(api, deps)
	for _, method := range []string{http.MethodGet, http.MethodHead} {
		registerThumbnail(api, deps, method)
		registerOriginal(api, deps, method)
		registerWebMedia(api, deps, method, "VIDEO", "video", "_web.mp4", "video/mp4")
		registerWebMedia(api, deps, method, "AUDIO", "audio", "_web.mp3", "audio/mpeg")
	}
	registerExport(api, deps)
}

// The media operations' guards: the setup gate and optional authentication;
// each operation checks the Asset's owner itself, admitting a media token in
// place of a session.
var mediaGuards = []httpx.Guard{httpx.Initialized, httpx.OptionalAuth}

// mediaCache is the Cache-Control of an original or web representation.
const mediaCache = "public, max-age=86400"

func documented(status int, description string) httpx.Problem {
	return httpx.Problem{Status: status, Description: description}
}

var (
	invalidID    = documented(http.StatusBadRequest, "Invalid asset ID")
	unauthorized = documented(http.StatusUnauthorized, "Authentication required")
	forbidden    = documented(http.StatusForbidden, "Forbidden")
	unavailable  = documented(http.StatusConflict, "asset_missing, asset_offline, or asset_trashed")
	internal     = documented(http.StatusInternalServerError, "Internal server error")
)

// MediaToken admits a media request without a session, such as an <img> or
// <video> that cannot send the Authorization header.
type MediaToken struct {
	MediaToken string `query:"mt" doc:"Media token, for a request without a session"`
}

// AssetMediaInput names an Asset whose media is served.
type AssetMediaInput struct {
	ID string `path:"id" doc:"Asset ID (UUID format)" example:"550e8400-e29b-41d4-a716-446655440000"`
	MediaToken
}

// authorizedAsset loads the Asset raw names and checks the caller may read
// its media: its owner or an administrator, signed in or presenting a media
// token. An Asset without an owner is readable by anyone.
func authorizedAsset(ctx context.Context, deps Deps, raw, mediaToken string) (*repo.Asset, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
	}
	asset, err := deps.Assets.GetAssetAny(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
		}
		return nil, err
	}
	if err := ownerAccess(ctx, deps, asset.OwnerID, mediaToken); err != nil {
		return nil, err
	}
	return asset, nil
}

func ownerAccess(ctx context.Context, deps Deps, ownerID *int32, mediaToken string) error {
	if ownerID == nil {
		return nil
	}
	denied := httpx.Fail(ctx, problem.About(http.StatusForbidden, errors.New("access denied")))
	if user, ok := httpx.Principal(ctx); ok {
		if auth.IsAdminRole(user.Role) || int32(user.UserID) == *ownerID {
			return nil
		}
		return denied
	}
	mediaToken = strings.TrimSpace(mediaToken)
	if mediaToken == "" {
		return httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("authentication required")))
	}
	if deps.MediaTokens == nil {
		return httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("media token authentication unavailable")))
	}
	claims, err := deps.MediaTokens.ValidateMediaToken(ctx, mediaToken)
	if err != nil {
		return httpx.Fail(ctx, problem.About(http.StatusUnauthorized, errors.New("invalid or expired media token")))
	}
	if auth.IsAdminRole(claims.Role) || int32(claims.UserID) == *ownerID {
		return nil
	}
	return denied
}

// available answers an Asset whose original cannot be opened now with its
// asset/offline, asset/trashed, or asset/missing Problem.
func available(ctx context.Context, deps Deps, asset *repo.Asset) error {
	availability, err := deps.Assets.Availability(ctx, asset.AssetID, asset.LifecycleState)
	if err != nil {
		return err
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
		return nil
	}
	return httpx.Fail(ctx, problem.New(descriptor, errors.New("asset unavailable")))
}

// unresolved answers a Repository that cannot be reached: an offline one is
// the about:blank 409, which a client can act on; anything else is the
// about:blank 500.
func unresolved(ctx context.Context, err error) error {
	if errors.Is(err, storage.ErrRepositoryOffline) {
		return httpx.Fail(ctx, problem.About(http.StatusConflict, err))
	}
	return err
}

// serveFile answers with file, closing it and its RepositoryFS once served:
// header first, then http.ServeContent, which answers Range, HEAD, and
// conditional requests.
func serveFile(repositoryFS *storage.RepositoryFS, file *os.File, filename string, modTime time.Time, header http.Header) *huma.StreamResponse {
	return httpx.Stream(func(w http.ResponseWriter, r *http.Request) {
		defer repositoryFS.Close()
		defer file.Close()
		for name := range header {
			w.Header().Set(name, header.Get(name))
		}
		http.ServeContent(w, r, filename, modTime, file)
	})
}

// ThumbnailInput names an Asset's thumbnail.
type ThumbnailInput struct {
	AssetMediaInput
	Size        string `query:"size" default:"medium" enum:"small,medium,large,waveform" doc:"Thumbnail size"`
	IfNoneMatch string `header:"If-None-Match" doc:"ETag of a cached thumbnail"`
}

func registerThumbnail(api huma.API, deps Deps, method string) {
	httpx.Register(api, httpx.Operation{
		Method:      method,
		Path:        "/api/v1/assets/{id}/thumbnail",
		Summary:     "Get asset thumbnail",
		Description: "Retrieve a specific thumbnail image for an asset by asset ID and size parameter. Returns the image file directly.",
		Tags:        []string{"assets"},
		Guards:      mediaGuards,
		Success:     "Thumbnail image file",
		Stream:      []string{"image/jpeg"},
		Responses:   []httpx.Response{{Status: http.StatusNotModified, Description: "Cached thumbnail is current"}},
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID or size parameter"),
			unauthorized, forbidden,
			documented(http.StatusNotFound, "Asset or thumbnail not found"),
			documented(http.StatusConflict, "Repository offline"),
			internal,
		},
	}, func(ctx context.Context, input *ThumbnailInput) (*huma.StreamResponse, error) {
		asset, err := authorizedAsset(ctx, deps, input.ID, input.MediaToken.MediaToken)
		if err != nil {
			return nil, err
		}
		thumbnail, err := deps.Assets.GetThumbnailByAssetIDAndSize(ctx, asset.AssetID, input.Size)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			}
			log.Printf("Failed to retrieve thumbnail metadata: %v", err)
			return nil, err
		}
		thumbnailPath, err := artifact.ThumbnailIdentity(*thumbnail).Path()
		if err != nil {
			return nil, err
		}
		repositoryFS, file, err := deps.Files.OpenPrivate(ctx, thumbnail.RepositoryID, thumbnailPath)
		if err != nil {
			switch {
			case errors.Is(err, locations.ErrRepositoryUnresolved):
				log.Printf("Failed to resolve repository for thumbnail request: %v", err)
				return nil, unresolved(ctx, err)
			case errors.Is(err, fs.ErrNotExist):
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			default:
				log.Printf("Failed to open thumbnail: %v", err)
				return nil, err
			}
		}
		info, err := file.Stat()
		if err != nil {
			_ = file.Close()
			_ = repositoryFS.Close()
			return nil, err
		}

		// A content-based ETag keeps caches consistent.
		etag := fmt.Sprintf(`"%s-%s-%d"`, thumbnail.AssetID.String()[:8], thumbnail.Size, info.ModTime().Unix())
		header := http.Header{}
		header.Set("ETag", etag)
		if thumbnail.MimeType != "" {
			header.Set("Content-Type", thumbnail.MimeType)
		}
		header.Set("Cache-Control", "public, max-age=86400, must-revalidate")
		header.Set("Vary", "Accept-Encoding")
		if input.IfNoneMatch == etag {
			_ = file.Close()
			_ = repositoryFS.Close()
			return httpx.Stream(func(w http.ResponseWriter, _ *http.Request) {
				for name := range header {
					w.Header().Set(name, header.Get(name))
				}
				w.WriteHeader(http.StatusNotModified)
			}), nil
		}
		return serveFile(repositoryFS, file, thumbnail.ArtifactName, info.ModTime(), header), nil
	})
}

func registerOriginal(api huma.API, deps Deps, method string) {
	httpx.Register(api, httpx.Operation{
		Method:      method,
		Path:        "/api/v1/assets/{id}/original",
		Summary:     "Get original file",
		Description: "Serve the original file content for an asset by asset ID. Returns the file as an octet-stream.",
		Tags:        []string{"assets"},
		Guards:      mediaGuards,
		Success:     "Original file content",
		Stream:      []string{"application/octet-stream"},
		Problems: []httpx.Problem{
			invalidID, unauthorized, forbidden,
			documented(http.StatusNotFound, "Asset not found"),
			unavailable, internal,
		},
	}, func(ctx context.Context, input *AssetMediaInput) (*huma.StreamResponse, error) {
		asset, err := authorizedAsset(ctx, deps, input.ID, input.MediaToken.MediaToken)
		if err != nil {
			return nil, err
		}
		if err := available(ctx, deps, asset); err != nil {
			return nil, err
		}
		opened, err := deps.Files.OpenAsset(ctx, asset.AssetID)
		if err != nil {
			log.Printf("Failed to resolve active location for original file: %v", err)
			switch {
			case errors.Is(err, storage.ErrRepositoryOffline):
				return nil, httpx.Fail(ctx, problem.New(problem.AssetOffline, err))
			case errors.Is(err, locations.ErrAssetUnavailable):
				return nil, httpx.Fail(ctx, problem.New(problem.AssetMissing, err))
			default:
				return nil, err
			}
		}
		info, err := opened.File.Stat()
		if err != nil {
			_ = opened.Close()
			return nil, err
		}
		return serveFile(opened.Repository, opened.File, asset.OriginalFilename, info.ModTime(), http.Header{
			"Cache-Control":       {mediaCache},
			"Content-Type":        {asset.MimeType},
			"Content-Disposition": {fmt.Sprintf("inline; filename=\"%s\"", asset.OriginalFilename)},
		}), nil
	})
}

// WebMediaInput names an Asset's web representation.
type WebMediaInput struct {
	AssetMediaInput
	Variant string `query:"variant" enum:"web,original" doc:"Pinned representation; omitted, the request redirects to the currently available one"`
}

func registerWebMedia(api huma.API, deps Deps, method, assetType, kind, suffix, mediaType string) {
	article := "a "
	if kind == "audio" {
		article = ""
	}
	format := map[string]string{"video": "MP4 video", "audio": "MP3 audio"}[kind]
	httpx.Register(api, httpx.Operation{
		Method:      method,
		Path:        "/api/v1/assets/{id}/" + kind + "/web",
		Summary:     "Get web-optimized " + kind,
		Description: "Serve the web-optimized " + format + " version for an asset by asset ID.",
		Tags:        []string{"assets"},
		Guards:      mediaGuards,
		Success:     "Web-optimized " + kind + " file",
		Stream:      []string{mediaType},
		Responses:   []httpx.Response{{Status: http.StatusTemporaryRedirect, Description: "Redirect to the pinned representation"}},
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid asset ID, variant, or not "+article+kind),
			unauthorized, forbidden,
			documented(http.StatusNotFound, "Asset or representation not found"),
			unavailable, internal,
		},
	}, func(ctx context.Context, input *WebMediaInput) (*huma.StreamResponse, error) {
		asset, err := authorizedAsset(ctx, deps, input.ID, input.MediaToken.MediaToken)
		if err != nil {
			return nil, err
		}
		if asset.Type != assetType {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, fmt.Errorf("asset is not %s%s", article, kind)))
		}
		if err := available(ctx, deps, asset); err != nil {
			return nil, err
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
				// the query, such as the media token, is preserved.
				query := r.URL.Query()
				query.Set(assetfiles.VariantQuery, string(opened))
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Location", path.Base(r.URL.Path)+"?"+query.Encode())
				w.WriteHeader(http.StatusTemporaryRedirect)
			}), nil
		}
		info, err := file.Stat()
		if err != nil {
			_ = file.Close()
			_ = repositoryFS.Close()
			return nil, err
		}
		servedType := mediaType
		if opened != assetfiles.Web && assetType == "AUDIO" {
			servedType = assetfiles.AudioContentType(asset.MimeType, asset.OriginalFilename)
		}
		return serveFile(repositoryFS, file, asset.OriginalFilename, info.ModTime(), http.Header{
			"Cache-Control": {mediaCache}, "Content-Type": {servedType}, "Accept-Ranges": {"bytes"},
		}), nil
	})
}

// ExportInput names an Asset to re-encode and how. Quality 0 is the
// format's default and any other value is clamped to 1–100; a dimension is
// clamped to 0–60000, where 0 leaves it unbounded.
type ExportInput struct {
	AssetMediaInput
	Format    string `query:"format" required:"true" doc:"Output format (jpeg, png, webp, avif)"`
	Quality   int    `query:"quality" doc:"Quality 1-100 for lossy formats"`
	MaxWidth  int    `query:"max_width" doc:"Maximum output width in pixels"`
	MaxHeight int    `query:"max_height" doc:"Maximum output height in pixels"`
	Filename  string `query:"filename" doc:"Base download filename (without extension)"`
}

func registerExport(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/assets/{id}/export",
		Summary:     "Export asset",
		Description: "Re-encode an asset's original file to JPEG, PNG, WebP, or AVIF with optional max dimensions and quality, and stream it back as a download.",
		Tags:        []string{"assets"},
		Guards:      mediaGuards,
		Success:     "Encoded image",
		Stream:      []string{"image/jpeg", "image/png", "image/webp", "image/avif"},
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request"),
			unauthorized, forbidden,
			documented(http.StatusNotFound, "Asset or original file not found"),
			documented(http.StatusConflict, "Repository offline"),
			documented(http.StatusUnprocessableEntity, "Source image could not be encoded"),
			internal,
		},
	}, func(ctx context.Context, input *ExportInput) (*huma.StreamResponse, error) {
		if _, err := uuid.Parse(input.ID); err != nil {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
		}
		format := strings.ToLower(strings.TrimSpace(input.Format))
		if !imaging.IsSupportedExportFormat(format) {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, fmt.Errorf("unsupported export format %q", format)))
		}
		asset, err := authorizedAsset(ctx, deps, input.ID, input.MediaToken.MediaToken)
		if err != nil {
			return nil, err
		}
		opened, fullPath, err := deps.Files.LocalAssetPath(ctx, asset.AssetID)
		if err != nil {
			log.Printf("Failed to resolve active location for export: %v", err)
			return nil, unresolved(ctx, err)
		}
		defer opened.Close()
		_ = opened.File.Close()
		opened.File = nil

		// OpenPhoto yields a libvips-decodable source for any photo: a RAW
		// file resolves to its embedded preview (full render as fallback),
		// anything else opens directly.
		reader, err := imagesource.OpenPhoto(ctx, fullPath, asset.OriginalFilename)
		if err != nil {
			log.Printf("Failed to open source for export of asset %s: %v", asset.AssetID, err)
			return nil, httpx.Fail(ctx, problem.About(http.StatusUnprocessableEntity, err))
		}
		defer reader.Close()
		source, err := io.ReadAll(reader)
		if err != nil {
			log.Printf("Failed to read source for export of asset %s: %v", asset.AssetID, err)
			return nil, err
		}
		quality := input.Quality
		if quality != 0 {
			quality = min(max(quality, 1), 100)
		}
		out, mime, ext, err := imaging.ExportImageBytes(source, imaging.ExportParams{
			Format:    format,
			Quality:   quality,
			MaxWidth:  min(max(input.MaxWidth, 0), 60000),
			MaxHeight: min(max(input.MaxHeight, 0), 60000),
		})
		if err != nil {
			log.Printf("Failed to export asset %s as %s: %v", asset.AssetID, format, err)
			return nil, httpx.Fail(ctx, problem.About(http.StatusUnprocessableEntity, err))
		}

		base := strings.TrimSuffix(asset.OriginalFilename, filepath.Ext(asset.OriginalFilename))
		if name := strings.TrimSpace(input.Filename); name != "" {
			base = name
		}
		if strings.TrimSpace(base) == "" {
			base = "export"
		}
		disposition := fmt.Sprintf("attachment; filename=%q", base+"."+ext)
		return httpx.Stream(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Cache-Control", "private, max-age=0")
			w.Header().Set("Content-Disposition", disposition)
			w.Header().Set("Content-Type", mime)
			w.Header().Set("Content-Length", strconv.Itoa(len(out)))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(out)
		}), nil
	})
}

// DownloadAssetsRequestDTO names the Assets whose originals to download.
type DownloadAssetsRequestDTO struct {
	AssetIDs []string `json:"asset_ids"`
}

type downloadInput struct {
	MediaToken
	Body DownloadAssetsRequestDTO
}

func registerDownload(api huma.API, deps Deps) {
	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/assets/download",
		Summary:     "Download assets",
		Description: "Serve original files for the requested asset IDs as a zip archive.",
		Tags:        []string{"assets"},
		Guards:      mediaGuards,
		Success:     "Zip archive",
		Stream:      []string{"application/zip"},
		Problems: []httpx.Problem{
			documented(http.StatusBadRequest, "Invalid request"),
			unauthorized, forbidden,
			documented(http.StatusNotFound, "Asset or original file not found"),
			unavailable, internal,
		},
	}, func(ctx context.Context, input *downloadInput) (*huma.StreamResponse, error) {
		if len(input.Body.AssetIDs) == 0 {
			return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("asset_ids is required")))
		}
		files := make([]repo.Asset, 0, len(input.Body.AssetIDs))
		for _, raw := range input.Body.AssetIDs {
			asset, err := authorizedAsset(ctx, deps, strings.TrimSpace(raw), input.MediaToken.MediaToken)
			if err != nil {
				return nil, err
			}
			if err := available(ctx, deps, asset); err != nil {
				return nil, err
			}
			files = append(files, *asset)
		}

		filename := fmt.Sprintf("lumilio-assets-%s.zip", time.Now().Format("20060102-150405"))
		return httpx.Stream(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
			w.WriteHeader(http.StatusOK)

			zipWriter := zip.NewWriter(w)
			archiveNames := make(map[string]int, len(files))
			for _, file := range files {
				if err := assetfiles.WriteZipEntry(r.Context(), deps.Files, zipWriter, archiveNames, file.AssetID, file.OriginalFilename); err != nil {
					log.Printf("Failed to write asset to zip: %v", err)
					_ = zipWriter.Close()
					return
				}
			}
			if err := zipWriter.Close(); err != nil {
				log.Printf("Failed to finalize asset download zip: %v", err)
			}
		}), nil
	})
}
