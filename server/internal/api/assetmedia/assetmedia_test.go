package assetmedia

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"server/internal/api/httpx"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/layout"
	"server/internal/storage/locations"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"
	"server/internal/work/pipeline"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeAssets serves the Assets of byID, each available, and the thumbnails
// of thumbnails.
type fakeAssets struct {
	assets.Service
	byID       map[uuid.UUID]*assets.Asset
	thumbnails map[uuid.UUID]assets.ThumbnailFile
}

func (f *fakeAssets) GetAssetAny(_ context.Context, id uuid.UUID) (*assets.Asset, error) {
	if asset, ok := f.byID[id]; ok {
		return asset, nil
	}
	return nil, sql.ErrNoRows
}

func (f *fakeAssets) Availability(context.Context, uuid.UUID, string) (assets.Availability, error) {
	return assets.Available, nil
}

func (f *fakeAssets) GetThumbnailByAssetIDAndSize(_ context.Context, id uuid.UUID, size string) (assets.ThumbnailFile, error) {
	if thumbnail, ok := f.thumbnails[id]; ok && thumbnail.Size == size {
		return thumbnail, nil
	}
	return assets.ThumbnailFile{}, sql.ErrNoRows
}

// repositoryFiles opens the media of one repository on disk.
type repositoryFiles struct {
	factory    *storage.RepositoryFSFactory
	repository repo.Repository
	paths      map[uuid.UUID]layout.Path
}

func (r *repositoryFiles) OpenAsset(ctx context.Context, assetID uuid.UUID) (*locations.OpenedMedia, error) {
	repositoryFS, err := r.factory.OpenContext(ctx, r.repository)
	if err != nil {
		return nil, err
	}
	repositoryPath, ok := r.paths[assetID]
	if !ok {
		_ = repositoryFS.Close()
		return nil, locations.ErrAssetUnavailable
	}
	file, err := repositoryFS.OpenMedia(repositoryPath)
	if err != nil {
		_ = repositoryFS.Close()
		return nil, err
	}
	return &locations.OpenedMedia{File: file, Repository: repositoryFS, Catalog: r.repository, Path: repositoryPath}, nil
}

func (r *repositoryFiles) LocalAssetPath(context.Context, uuid.UUID) (*locations.OpenedMedia, string, error) {
	return nil, "", errors.New("not used")
}

func (r *repositoryFiles) OpenPrivate(ctx context.Context, repositoryID uuid.UUID, repositoryPath layout.Path) (*storage.RepositoryFS, *os.File, error) {
	if repositoryID != r.repository.RepoID {
		return nil, nil, locations.ErrRepositoryUnresolved
	}
	repositoryFS, err := r.factory.OpenContext(ctx, r.repository)
	if err != nil {
		return nil, nil, err
	}
	file, err := repositoryFS.OpenPrivate(repositoryPath)
	if err != nil {
		_ = repositoryFS.Close()
		return nil, nil, err
	}
	return repositoryFS, file, nil
}

// mediaTokens admits "owner-token" as user 7's and refuses any other.
type mediaTokens struct{}

func (mediaTokens) ValidateMediaToken(_ context.Context, token string) (*auth.MediaTokenClaims, error) {
	if token == "owner-token" {
		return &auth.MediaTokenClaims{UserID: 7, Role: "user"}, nil
	}
	return nil, errors.New("invalid token")
}

// fixture is one repository on disk with the files written into it.
type fixture struct {
	dir   string
	files *repositoryFiles
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	dir := t.TempDir()
	repositoryID := uuid.New()
	config := repocfg.NewRepositoryConfig("media test")
	config.ID = repositoryID.String()
	require.NoError(t, config.SaveConfigToFile(dir))
	repository := repo.Repository{RepoID: repositoryID, Path: dir, Reachability: storagestate.RepositoryReachabilityActive, Config: *config}
	return fixture{dir: dir, files: &repositoryFiles{factory: storage.NewRepositoryFSFactory(nil, nil), repository: repository, paths: map[uuid.UUID]layout.Path{}}}
}

// original writes name into the repository as asset's original.
func (f fixture) original(t *testing.T, asset *assets.Asset, data []byte) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(f.dir, asset.OriginalFilename), data, 0o644))
	mediaPath, err := layout.ParseMedia(asset.OriginalFilename)
	require.NoError(t, err)
	f.files.paths[asset.AssetID] = mediaPath
}

// private writes data at the private path of identity.
func (f fixture) private(t *testing.T, identity artifact.Identity, data []byte) {
	t.Helper()
	privatePath, err := identity.Path()
	require.NoError(t, err)
	written := filepath.Join(f.dir, filepath.FromSlash(privatePath.String()))
	require.NoError(t, os.MkdirAll(filepath.Dir(written), 0o755))
	require.NoError(t, os.WriteFile(written, data, 0o644))
}

// newTestAPI serves the operations. A request whose Authorization is
// "admin" is an administrator's, any other non-empty one user 7's.
func newTestAPI(t *testing.T, deps Deps) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		switch ctx.Header("Authorization") {
		case "":
		case "admin":
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 1, Role: "admin"}))
		default:
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 7, Role: "user"}))
		}
		next(ctx)
	})
	Register(api, deps)
	return api
}

func owner(id int32) *int32 { return &id }

// A media element keeps range-requesting the URL it started with. When the
// transcoded MP3 is published mid-playback, a URL that silently switches from
// the original to the MP3 answers the next range with the wrong file (or a 416
// past the MP3's end) and playback hangs. Each representation must therefore
// live at its own URL, and the unpinned URL only redirects.
func TestWebMediaKeepsRangesOnTheRepresentationPlaybackStartedWith(t *testing.T) {
	original := bytes.Repeat([]byte("F"), 4096)
	transcoded := bytes.Repeat([]byte("M"), 1024)
	f := newFixture(t)
	asset := &assets.Asset{AssetID: uuid.New(), ContentID: uuid.New(), Type: "AUDIO", OriginalFilename: "track.flac", MimeType: "audio/flac", OwnerID: owner(7)}
	f.original(t, asset, original)
	api := newTestAPI(t, Deps{Assets: &fakeAssets{byID: map[uuid.UUID]*assets.Asset{asset.AssetID: asset}}, MediaTokens: mediaTokens{}, Files: f.files})
	base := "/api/v1/assets/" + asset.AssetID.String() + "/audio/web"

	// Before the transcode exists the unpinned URL pins the original.
	first := api.Get(base+"?mt=owner-token", "Range: bytes=0-")
	require.Equal(t, http.StatusTemporaryRedirect, first.Code, first.Body.String())
	require.Equal(t, "no-store", first.Header().Get("Cache-Control"))
	require.Equal(t, "web?mt=owner-token&variant=original", first.Header().Get("Location"))
	require.Equal(t, http.StatusNotFound, api.Get(base+"?mt=owner-token&variant=web").Code)

	// The MP3 is published while the original is playing.
	f.private(t, artifact.Identity{SourceFence: asset.ContentID.String(), Stage: "transcode", PipelineVersion: pipeline.AssetPipelineVersion, Name: "web.mp3"}, transcoded)

	// The playing element's next range still reads the original, including
	// offsets past the end of the MP3.
	resumed := api.Get(base+"?mt=owner-token&variant=original", "Range: bytes=3000-")
	require.Equal(t, http.StatusPartialContent, resumed.Code)
	require.Equal(t, "audio/flac", resumed.Header().Get("Content-Type"))
	require.Equal(t, "bytes 3000-4095/4096", resumed.Header().Get("Content-Range"))
	require.Equal(t, "bytes", resumed.Header().Get("Accept-Ranges"))
	require.Equal(t, "public, max-age=86400", resumed.Header().Get("Cache-Control"))
	require.Equal(t, original[3000:], resumed.Body.Bytes())

	// A new playback is pinned to the MP3.
	next := api.Get(base+"?mt=owner-token", "Range: bytes=0-")
	require.Equal(t, http.StatusTemporaryRedirect, next.Code)
	require.Equal(t, "web?mt=owner-token&variant=web", next.Header().Get("Location"))
	web := api.Get(base+"?mt=owner-token&variant=web", "Range: bytes=0-")
	require.Equal(t, http.StatusPartialContent, web.Code)
	require.Equal(t, "audio/mpeg", web.Header().Get("Content-Type"))
	require.Equal(t, transcoded, web.Body.Bytes())

	// HEAD describes the representation without its body.
	head := api.Do(http.MethodHead, base+"?mt=owner-token&variant=web")
	require.Equal(t, http.StatusOK, head.Code)
	require.Equal(t, "1024", head.Header().Get("Content-Length"))
	require.Empty(t, head.Body.Bytes())

	require.Equal(t, http.StatusBadRequest, api.Get(base+"?mt=owner-token&variant=best").Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/"+asset.AssetID.String()+"/video/web?mt=owner-token").Code, "an audio Asset is not a video")
}

// An owned Asset's media needs its owner or an administrator, signed in or
// presenting a media token; the refusals are the about:blank 401 and 403.
func TestOriginalAdmitsTheOwnerBySessionOrMediaToken(t *testing.T) {
	f := newFixture(t)
	asset := &assets.Asset{AssetID: uuid.New(), ContentID: uuid.New(), Type: "PHOTO", OriginalFilename: "photo.jpg", MimeType: "image/jpeg", OwnerID: owner(7)}
	f.original(t, asset, []byte("0123456789"))
	other := &assets.Asset{AssetID: uuid.New(), Type: "PHOTO", OriginalFilename: "other.jpg", MimeType: "image/jpeg", OwnerID: owner(8)}
	api := newTestAPI(t, Deps{Assets: &fakeAssets{byID: map[uuid.UUID]*assets.Asset{asset.AssetID: asset, other.AssetID: other}}, MediaTokens: mediaTokens{}, Files: f.files})
	path := "/api/v1/assets/" + asset.AssetID.String() + "/original"

	require.Equal(t, http.StatusUnauthorized, api.Get(path).Code)
	require.Equal(t, http.StatusUnauthorized, api.Get(path+"?mt=stolen").Code)
	require.Equal(t, http.StatusForbidden, api.Get("/api/v1/assets/"+other.AssetID.String()+"/original?mt=owner-token").Code)
	require.Equal(t, http.StatusForbidden, api.Get("/api/v1/assets/"+other.AssetID.String()+"/original", "Authorization: Bearer x").Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/not-a-uuid/original").Code)
	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/assets/"+uuid.NewString()+"/original").Code)

	served := api.Get(path+"?mt=owner-token", "Range: bytes=2-4")
	require.Equal(t, http.StatusPartialContent, served.Code, served.Body.String())
	require.Equal(t, "234", served.Body.String())
	require.Equal(t, "image/jpeg", served.Header().Get("Content-Type"))
	require.Equal(t, `inline; filename="photo.jpg"`, served.Header().Get("Content-Disposition"))
	require.Equal(t, "public, max-age=86400", served.Header().Get("Cache-Control"))

	admin := api.Get(path, "Authorization: admin")
	require.Equal(t, http.StatusOK, admin.Code)
	require.Equal(t, "0123456789", admin.Body.String())
}

// A thumbnail carries a content ETag, and a request that presents it is
// answered 304 without the file.
func TestThumbnailAnswersAConditionalRequestWithNotModified(t *testing.T) {
	f := newFixture(t)
	asset := &assets.Asset{AssetID: uuid.New(), ContentID: uuid.New(), Type: "PHOTO", OriginalFilename: "photo.jpg"}
	thumbnail := assets.ThumbnailFile{AssetID: asset.AssetID, RepositoryID: f.files.repository.RepoID, Size: "medium", MimeType: "image/webp",
		Artifact: artifact.Identity{SourceFence: asset.ContentID.String(), Stage: artifact.StageDerivatives, PipelineVersion: pipeline.AssetPipelineVersion, Name: "medium.webp"}}
	f.private(t, thumbnail.Artifact, []byte("thumbnail"))
	api := newTestAPI(t, Deps{
		Assets: &fakeAssets{byID: map[uuid.UUID]*assets.Asset{asset.AssetID: asset}, thumbnails: map[uuid.UUID]assets.ThumbnailFile{asset.AssetID: thumbnail}},
		Files:  f.files,
	})
	path := "/api/v1/assets/" + asset.AssetID.String() + "/thumbnail"

	served := api.Get(path)
	require.Equal(t, http.StatusOK, served.Code, served.Body.String())
	require.Equal(t, "thumbnail", served.Body.String())
	require.Equal(t, "image/webp", served.Header().Get("Content-Type"))
	require.Equal(t, "public, max-age=86400, must-revalidate", served.Header().Get("Cache-Control"))
	etag := served.Header().Get("ETag")
	require.NotEmpty(t, etag)

	cached := api.Get(path, "If-None-Match: "+etag)
	require.Equal(t, http.StatusNotModified, cached.Code)
	require.Empty(t, cached.Body.Bytes())
	require.Equal(t, etag, cached.Header().Get("ETag"))

	require.Equal(t, http.StatusBadRequest, api.Get(path+"?size=huge").Code)
	require.Equal(t, http.StatusNotFound, api.Get(path+"?size=small").Code, "a thumbnail of another size was never generated")
}

func TestDownloadRefusesAnEmptyOrInvalidSelection(t *testing.T) {
	api := newTestAPI(t, Deps{Assets: &fakeAssets{}})
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/download", map[string]any{"asset_ids": []string{}}).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/download", map[string]any{"asset_ids": []string{"not-a-uuid"}}).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/download", map[string]any{}).Code)
}

// The archive streams every selected original once each is authorized; one
// the caller may not read stops the download before anything is sent.
func TestDownloadStreamsTheSelectedOriginals(t *testing.T) {
	f := newFixture(t)
	first := &assets.Asset{AssetID: uuid.New(), Type: "PHOTO", OriginalFilename: "a.jpg", OwnerID: owner(7)}
	second := &assets.Asset{AssetID: uuid.New(), Type: "PHOTO", OriginalFilename: "b.jpg", OwnerID: owner(7)}
	other := &assets.Asset{AssetID: uuid.New(), Type: "PHOTO", OriginalFilename: "c.jpg", OwnerID: owner(8)}
	f.original(t, first, []byte("first"))
	f.original(t, second, []byte("second"))
	api := newTestAPI(t, Deps{Assets: &fakeAssets{byID: map[uuid.UUID]*assets.Asset{first.AssetID: first, second.AssetID: second, other.AssetID: other}}, Files: f.files})

	refused := api.Post("/api/v1/assets/download", "Authorization: Bearer x", map[string]any{"asset_ids": []string{first.AssetID.String(), other.AssetID.String()}})
	require.Equal(t, http.StatusForbidden, refused.Code)

	response := api.Post("/api/v1/assets/download", "Authorization: Bearer x", map[string]any{"asset_ids": []string{first.AssetID.String(), second.AssetID.String()}})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "application/zip", response.Header().Get("Content-Type"))
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	require.Contains(t, response.Header().Get("Content-Disposition"), "attachment; filename=\"lumilio-assets-")

	archive, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	require.NoError(t, err)
	contents := map[string]string{}
	for _, entry := range archive.File {
		reader, err := entry.Open()
		require.NoError(t, err)
		data, err := io.ReadAll(reader)
		require.NoError(t, err)
		contents[entry.Name] = string(data)
	}
	require.Equal(t, map[string]string{"a.jpg": "first", "b.jpg": "second"}, contents)
}

// failingFiles fails every open with err.
type failingFiles struct {
	repositoryFiles
	err error
}

func (f *failingFiles) OpenPrivate(context.Context, uuid.UUID, layout.Path) (*storage.RepositoryFS, *os.File, error) {
	return nil, nil, f.err
}

// A Repository under a maintenance barrier answers a thumbnail with the
// retryable busy Problem, an offline one with the about:blank 409, and any
// other failure to reach it with the 500.
func TestThumbnailMapsAnUnreachableRepository(t *testing.T) {
	asset := &assets.Asset{AssetID: uuid.New(), ContentID: uuid.New(), Type: "PHOTO"}
	thumbnail := assets.ThumbnailFile{AssetID: asset.AssetID, RepositoryID: uuid.New(), Size: "medium",
		Artifact: artifact.Identity{SourceFence: asset.ContentID.String(), Stage: artifact.StageDerivatives, PipelineVersion: pipeline.AssetPipelineVersion, Name: "medium.webp"}}
	fake := &fakeAssets{byID: map[uuid.UUID]*assets.Asset{asset.AssetID: asset}, thumbnails: map[uuid.UUID]assets.ThumbnailFile{asset.AssetID: thumbnail}}
	path := "/api/v1/assets/" + asset.AssetID.String() + "/thumbnail"
	for _, tc := range []struct {
		err    error
		status int
	}{
		{fmt.Errorf("%w: %w", locations.ErrRepositoryUnresolved, storage.ErrRepositoryOffline), http.StatusConflict},
		{fmt.Errorf("open: %w", storage.ErrRepositoryBusy), http.StatusServiceUnavailable},
		{locations.ErrRepositoryUnresolved, http.StatusInternalServerError},
	} {
		response := newTestAPI(t, Deps{Assets: fake, Files: &failingFiles{err: tc.err}}).Get(path)
		require.Equal(t, tc.status, response.Code, "%v: %s", tc.err, response.Body.String())
		if tc.status == http.StatusServiceUnavailable {
			require.Equal(t, httpx.RepositoryBusyRetryAfter, response.Header().Get("Retry-After"))
		}
	}
}
