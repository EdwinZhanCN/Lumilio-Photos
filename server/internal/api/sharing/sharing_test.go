package sharing

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/sharing"
	"server/internal/storage"
	"server/internal/storage/artifact"
	"server/internal/storage/layout"
	"server/internal/storage/locations"
	"server/internal/storage/repocfg"
	"server/internal/storage/storagestate"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeShares resolves the one token "good" to link; a method the test does
// not use panics through the embedded nil interface.
type fakeShares struct {
	sharing.Service
	link   sharing.ShareLink
	views  int
	get    func(ownerID int32, shareID uuid.UUID) (sharing.ShareLink, error)
	delete func(ownerID int32, shareID uuid.UUID) error
	create func(params sharing.ShareLinkCreateParams) (sharing.ShareLink, string, error)
}

func (f *fakeShares) ResolvePublic(_ context.Context, token string) (sharing.ShareLink, error) {
	if token != "good" {
		return sharing.ShareLink{}, sharing.ErrShareLinkNotFound
	}
	return f.link, nil
}

func (f *fakeShares) RecordView(context.Context, uuid.UUID) error {
	f.views++
	return nil
}

func (f *fakeShares) AssetInShare(link sharing.ShareLink, assetID uuid.UUID) bool {
	for _, id := range link.AssetIDs {
		if id == assetID {
			return true
		}
	}
	return false
}

func (f *fakeShares) PublicAssetSource(sharing.ShareLink) *assets.AssetSetSource { return nil }

func (f *fakeShares) Get(_ context.Context, ownerID int32, shareID uuid.UUID) (sharing.ShareLink, error) {
	return f.get(ownerID, shareID)
}

func (f *fakeShares) Delete(_ context.Context, ownerID int32, shareID uuid.UUID) error {
	return f.delete(ownerID, shareID)
}

func (f *fakeShares) Create(_ context.Context, params sharing.ShareLinkCreateParams) (sharing.ShareLink, string, error) {
	return f.create(params)
}

type fakeAssets struct {
	assets.Service
	assets     map[uuid.UUID]assets.Asset
	thumbnails map[uuid.UUID]assets.ThumbnailFile
	browse     func(params assets.QueryAssetsParams) (assets.BrowseQueryResult, error)
}

func (f *fakeAssets) GetAssetAny(_ context.Context, id uuid.UUID) (*assets.Asset, error) {
	asset, ok := f.assets[id]
	if !ok {
		return nil, errors.New("no asset")
	}
	return &asset, nil
}

func (f *fakeAssets) GetThumbnailByAssetIDAndSize(_ context.Context, assetID uuid.UUID, size string) (assets.ThumbnailFile, error) {
	thumbnail, ok := f.thumbnails[assetID]
	if !ok || size != "medium" {
		return assets.ThumbnailFile{}, errors.New("no thumbnail")
	}
	return thumbnail, nil
}

func (f *fakeAssets) QueryBrowseItems(_ context.Context, params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
	return f.browse(params)
}

// fakeFiles serves one Repository on disk.
type fakeFiles struct {
	factory    *storage.RepositoryFSFactory
	repository repo.Repository
	paths      map[uuid.UUID]layout.Path
}

func (f *fakeFiles) OpenAsset(ctx context.Context, assetID uuid.UUID) (*locations.OpenedMedia, error) {
	repositoryPath, ok := f.paths[assetID]
	if !ok {
		return nil, locations.ErrAssetUnavailable
	}
	repositoryFS, err := f.factory.OpenContext(ctx, f.repository)
	if err != nil {
		return nil, err
	}
	file, err := repositoryFS.OpenMedia(repositoryPath)
	if err != nil {
		_ = repositoryFS.Close()
		return nil, err
	}
	return &locations.OpenedMedia{File: file, Repository: repositoryFS, Catalog: f.repository, Path: repositoryPath}, nil
}

func (f *fakeFiles) OpenPrivate(ctx context.Context, repositoryID uuid.UUID, repositoryPath layout.Path) (*storage.RepositoryFS, *os.File, error) {
	if repositoryID != f.repository.RepoID {
		return nil, nil, fmt.Errorf("%w: no such repository", locations.ErrRepositoryUnresolved)
	}
	repositoryFS, err := f.factory.OpenContext(ctx, f.repository)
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

type fixture struct {
	api    humatest.TestAPI
	shares *fakeShares
	assets *fakeAssets
	audio  assets.Asset
	photo  assets.Asset
	// outside is an asset the share does not hold.
	outside  assets.Asset
	original []byte
	thumb    []byte
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	repositoryID := uuid.New()
	config := repocfg.NewRepositoryConfig("share test")
	config.ID = repositoryID.String()
	require.NoError(t, config.SaveConfigToFile(root))
	repository := repo.Repository{RepoID: repositoryID, Path: root, Reachability: storagestate.RepositoryReachabilityActive, Config: *config}

	f := &fixture{original: bytes.Repeat([]byte("F"), 4096), thumb: []byte("thumbnail-bytes")}
	f.audio = assets.Asset{AssetID: uuid.New(), ContentID: uuid.New(), Type: "AUDIO", OriginalFilename: "track.flac", MimeType: "audio/flac"}
	f.photo = assets.Asset{AssetID: uuid.New(), ContentID: uuid.New(), Type: "PHOTO", OriginalFilename: "photo.jpg", MimeType: "image/jpeg"}
	f.outside = assets.Asset{AssetID: uuid.New(), Type: "PHOTO", OriginalFilename: "secret.jpg"}
	require.NoError(t, os.WriteFile(filepath.Join(root, "track.flac"), f.original, 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "photo.jpg"), []byte("photo"), 0o644))
	audioPath, err := layout.ParseMedia("track.flac")
	require.NoError(t, err)
	photoPath, err := layout.ParseMedia("photo.jpg")
	require.NoError(t, err)

	thumbnail := assets.ThumbnailFile{AssetID: f.photo.AssetID, Size: "medium", RepositoryID: repositoryID,
		Artifact: artifact.Identity{SourceFence: f.photo.ContentID.String(), Stage: artifact.StageDerivatives, PipelineVersion: "v1", Name: "medium.jpg"}}
	thumbnailPath, err := thumbnail.Artifact.Path()
	require.NoError(t, err)
	onDisk := filepath.Join(root, filepath.FromSlash(thumbnailPath.String()))
	require.NoError(t, os.MkdirAll(filepath.Dir(onDisk), 0o755))
	require.NoError(t, os.WriteFile(onDisk, f.thumb, 0o644))

	f.shares = &fakeShares{link: sharing.ShareLink{
		ShareID: uuid.New(), Title: "Trip", AssetIDs: []uuid.UUID{f.audio.AssetID, f.photo.AssetID}, AssetCount: 2,
		AllowDownload: true, IncludeOriginals: true,
		ExpiresAt: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC),
	}}
	f.assets = &fakeAssets{
		assets:     map[uuid.UUID]assets.Asset{f.audio.AssetID: f.audio, f.photo.AssetID: f.photo, f.outside.AssetID: f.outside},
		thumbnails: map[uuid.UUID]assets.ThumbnailFile{f.photo.AssetID: thumbnail, f.audio.AssetID: {RepositoryID: uuid.New(), Artifact: artifact.Identity{SourceFence: "x", Stage: artifact.StageDerivatives, PipelineVersion: "v1", Name: "a.jpg"}}},
	}
	files := &fakeFiles{factory: storage.NewRepositoryFSFactory(nil, nil), repository: repository, paths: map[uuid.UUID]layout.Path{
		f.audio.AssetID: audioPath, f.photo.AssetID: photoPath,
	}}

	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		if ctx.Header("Authorization") != "" {
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: 7, Role: "user"}))
		}
		next(ctx)
	})
	Register(api, Deps{Shares: f.shares, Assets: f.assets, Files: files})
	f.api = api
	return f
}

func (f *fixture) media(assetID uuid.UUID, rest string) string {
	return "/api/v1/public/shares/good/assets/" + assetID.String() + "/" + rest
}

func requireProblem(t *testing.T, status int, response interface{ Result() *http.Response }) {
	t.Helper()
	result := response.Result()
	require.Equal(t, status, result.StatusCode)
	require.Equal(t, problem.MediaType, result.Header.Get("Content-Type"))
	var details problem.Details
	require.NoError(t, json.NewDecoder(result.Body).Decode(&details))
	require.Equal(t, status, details.Status)
}

func TestPublicShareMetadataIsUncachedAndRecordsAView(t *testing.T) {
	f := newFixture(t)
	response := f.api.Get("/api/v1/public/shares/good")
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "private, max-age=0, no-store", response.Header().Get("Cache-Control"))
	require.JSONEq(t, `{"title":"Trip","asset_count":2,"allow_download":true,"include_originals":true,
		"expires_at":"2027-01-02T03:04:05Z","created_at":"0001-01-01T00:00:00Z"}`, response.Body.String())
	require.Equal(t, 1, f.shares.views)

	requireProblem(t, http.StatusNotFound, f.api.Get("/api/v1/public/shares/unknown"))
	requireProblem(t, http.StatusNotFound, f.api.Get("/api/v1/public/shares/%20"))
}

// Media is authorized against the share's snapshot first: an asset outside
// the share is exactly as missing as an unknown one or a malformed ID.
func TestPublicMediaIsAuthorizedAgainstTheShare(t *testing.T) {
	f := newFixture(t)
	requireProblem(t, http.StatusNotFound, f.api.Get(f.media(f.outside.AssetID, "original")))
	requireProblem(t, http.StatusNotFound, f.api.Get(f.media(uuid.New(), "thumbnail")))
	requireProblem(t, http.StatusNotFound, f.api.Get("/api/v1/public/shares/good/assets/nope/web-audio"))
	requireProblem(t, http.StatusNotFound, f.api.Get("/api/v1/public/shares/bad/assets/"+f.audio.AssetID.String()+"/original"))
}

func TestPublicWebAudioRedirectsToAPinnedRepresentationAndServesRanges(t *testing.T) {
	f := newFixture(t)

	redirect := f.api.Get(f.media(f.audio.AssetID, "web-audio"))
	require.Equal(t, http.StatusTemporaryRedirect, redirect.Code)
	require.Equal(t, "no-store", redirect.Header().Get("Cache-Control"))
	require.Equal(t, "web-audio?variant=original", redirect.Header().Get("Location"))
	require.Empty(t, redirect.Body.Bytes())

	pinned := f.api.Get(f.media(f.audio.AssetID, "web-audio?variant=original"), "Range: bytes=4000-")
	require.Equal(t, http.StatusPartialContent, pinned.Code)
	require.Equal(t, "audio/flac", pinned.Header().Get("Content-Type"))
	require.Equal(t, "private, max-age=300", pinned.Header().Get("Cache-Control"))
	require.Equal(t, "bytes", pinned.Header().Get("Accept-Ranges"))
	require.Equal(t, "bytes 4000-4095/4096", pinned.Header().Get("Content-Range"))
	require.Equal(t, f.original[4000:], pinned.Body.Bytes())

	requireProblem(t, http.StatusNotFound, f.api.Get(f.media(f.audio.AssetID, "web-audio?variant=web")))
	requireProblem(t, http.StatusBadRequest, f.api.Get(f.media(f.audio.AssetID, "web-audio?variant=best")))
	requireProblem(t, http.StatusBadRequest, f.api.Get(f.media(f.audio.AssetID, "web-video")))
}

func TestPublicOriginalNeedsDownloadsAndOriginals(t *testing.T) {
	f := newFixture(t)
	response := f.api.Get(f.media(f.audio.AssetID, "original"), "Range: bytes=0-9")
	require.Equal(t, http.StatusPartialContent, response.Code)
	require.Equal(t, "private, max-age=0, no-store", response.Header().Get("Cache-Control"))
	require.Equal(t, "audio/flac", response.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="track.flac"`, response.Header().Get("Content-Disposition"))
	require.Equal(t, f.original[:10], response.Body.Bytes())

	f.shares.link.IncludeOriginals = false
	requireProblem(t, http.StatusForbidden, f.api.Get(f.media(f.audio.AssetID, "original")))
}

func TestPublicThumbnailIsServedFromItsRepository(t *testing.T) {
	f := newFixture(t)
	response := f.api.Get(f.media(f.photo.AssetID, "thumbnail"))
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "private, max-age=300", response.Header().Get("Cache-Control"))
	require.Equal(t, "image/jpeg", response.Header().Get("Content-Type"))
	require.Equal(t, f.thumb, response.Body.Bytes())

	requireProblem(t, http.StatusBadRequest, f.api.Get(f.media(f.photo.AssetID, "thumbnail?size=huge")))
	requireProblem(t, http.StatusNotFound, f.api.Get(f.media(f.photo.AssetID, "thumbnail?size=small")))
	// The audio thumbnail names a Repository the catalog cannot resolve.
	requireProblem(t, http.StatusInternalServerError, f.api.Get(f.media(f.audio.AssetID, "thumbnail")))
}

func TestPublicDownloadStreamsTheShareAsAZip(t *testing.T) {
	f := newFixture(t)
	response := f.api.Post("/api/v1/public/shares/good/download", map[string]any{})
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "application/zip", response.Header().Get("Content-Type"))
	require.Equal(t, "no-store", response.Header().Get("Cache-Control"))
	require.Regexp(t, `^attachment; filename="lumilio-share-\d{8}-\d{6}\.zip"$`, response.Header().Get("Content-Disposition"))
	reader, err := zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len()))
	require.NoError(t, err)
	require.Len(t, reader.File, 2)
	entry, err := reader.File[0].Open()
	require.NoError(t, err)
	content, err := io.ReadAll(entry)
	require.NoError(t, err)
	require.Equal(t, f.original, content)

	subset := f.api.Post("/api/v1/public/shares/good/download", map[string]any{"asset_ids": []string{f.photo.AssetID.String(), f.outside.AssetID.String(), "nope"}})
	require.Equal(t, http.StatusOK, subset.Code)
	reader, err = zip.NewReader(bytes.NewReader(subset.Body.Bytes()), int64(subset.Body.Len()))
	require.NoError(t, err)
	require.Len(t, reader.File, 1)
	require.Equal(t, "photo.jpg", reader.File[0].Name)

	requireProblem(t, http.StatusNotFound, f.api.Post("/api/v1/public/shares/good/download", map[string]any{"asset_ids": []string{f.outside.AssetID.String()}}))
	f.shares.link.AllowDownload = false
	requireProblem(t, http.StatusForbidden, f.api.Post("/api/v1/public/shares/good/download"))
}

// A missing body is the first page; a page past the documented bounds is
// refused.
func TestPublicAssetListPagesTheShare(t *testing.T) {
	f := newFixture(t)
	var got assets.QueryAssetsParams
	width := int64(640)
	f.assets.browse = func(params assets.QueryAssetsParams) (assets.BrowseQueryResult, error) {
		got = params
		return assets.BrowseQueryResult{TotalVisible: 1, Items: []assets.BrowseItem{
			{MediaItem: &assets.BrowseMediaItem{PrimaryAsset: assets.Asset{AssetID: f.photo.AssetID, Type: "PHOTO", Width: &width}}},
			{Stack: &assets.BrowseStack{}},
		}}, nil
	}
	response := f.api.Post("/api/v1/public/shares/good/assets/list")
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, "private, max-age=0, no-store", response.Header().Get("Cache-Control"))
	require.Equal(t, 50, got.Limit)
	require.Equal(t, "date_captured", got.SortBy)
	require.JSONEq(t, fmt.Sprintf(`{"items":[{"asset_id":%q,"type":"PHOTO","width":640}],"total":1,"limit":50,"offset":0}`, f.photo.AssetID), response.Body.String())

	require.Equal(t, http.StatusOK, f.api.Post("/api/v1/public/shares/good/assets/list", map[string]any{"limit": 10, "offset": 20}).Code)
	require.Equal(t, 10, got.Limit)
	require.Equal(t, 20, got.Offset)
	requireProblem(t, http.StatusBadRequest, f.api.Post("/api/v1/public/shares/good/assets/list", map[string]any{"limit": 201}))
}

func TestOwnerOperationsNeedASignedInUserAndKnownLink(t *testing.T) {
	f := newFixture(t)
	shareID := uuid.New()
	f.shares.get = func(ownerID int32, id uuid.UUID) (sharing.ShareLink, error) {
		require.Equal(t, int32(7), ownerID)
		if id != shareID {
			return sharing.ShareLink{}, sharing.ErrShareLinkNotFound
		}
		return sharing.ShareLink{ShareID: id, Title: "Mine", SourceKind: "album", Status: "active"}, nil
	}
	f.shares.delete = func(int32, uuid.UUID) error { return sharing.ErrShareLinkNotDeletable }
	auth := "Authorization: Bearer x"

	requireProblem(t, http.StatusUnauthorized, f.api.Get("/api/v1/share-links/"+shareID.String()))
	requireProblem(t, http.StatusNotFound, f.api.Get("/api/v1/share-links/not-a-uuid", auth))
	requireProblem(t, http.StatusNotFound, f.api.Get("/api/v1/share-links/"+uuid.NewString(), auth))
	response := f.api.Get("/api/v1/share-links/"+shareID.String(), auth)
	require.Equal(t, http.StatusOK, response.Code)
	require.Contains(t, response.Body.String(), `"title":"Mine"`)

	requireProblem(t, http.StatusBadRequest, f.api.Delete("/api/v1/share-links/"+shareID.String(), auth))
}

func TestCreatingAShareLinkValidatesTheRequest(t *testing.T) {
	f := newFixture(t)
	var params sharing.ShareLinkCreateParams
	f.shares.create = func(p sharing.ShareLinkCreateParams) (sharing.ShareLink, string, error) {
		params = p
		if p.SourceKind == "album" && p.SourceRef == nil {
			return sharing.ShareLink{}, "", fmt.Errorf("%w: album needs a source_ref", sharing.ErrShareLinkInvalidSource)
		}
		return sharing.ShareLink{ShareID: uuid.New(), Title: p.Title, SourceKind: p.SourceKind, Status: "active"}, "raw-token", nil
	}
	auth := "Authorization: Bearer x"
	assetID := uuid.New()

	response := f.api.Post("/api/v1/share-links", auth, map[string]any{"title": "T", "source_kind": "asset_snapshot", "asset_ids": []string{assetID.String()}})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Contains(t, response.Body.String(), `"token":"raw-token"`)
	require.Equal(t, []uuid.UUID{assetID}, params.ExplicitAssetIDs)
	require.Equal(t, int32(7), *params.OwnerScope)

	for _, body := range []map[string]any{
		{"title": "", "source_kind": "asset_snapshot"},
		{"title": "T", "source_kind": "folder"},
		{"title": "T", "source_kind": "asset_snapshot", "asset_ids": []string{"nope"}},
		{"title": "T", "source_kind": "album"},
	} {
		requireProblem(t, http.StatusBadRequest, f.api.Post("/api/v1/share-links", auth, body))
	}
}
