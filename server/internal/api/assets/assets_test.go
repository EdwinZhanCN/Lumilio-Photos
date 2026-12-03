package assets

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/assets"
	"server/internal/assets/albums"
	"server/internal/assets/stats"
	"server/internal/auth"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/trash"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// fakeAssets owns every Asset in owners; any other is missing. Each
// lifecycle action counts a call and answers err.
type fakeAssets struct {
	assets.Service
	owners       map[uuid.UUID]*int32
	state        string
	availability assets.Availability
	calls        int
	err          error
	rating       *int
	request      trash.Request
	held         []uuid.UUID
	accepted     []uuid.UUID
	scope        uuid.NullUUID
	ownerScope   *int32
}

func (f *fakeAssets) HeldTrashAssetIDs(_ context.Context, repositoryID uuid.NullUUID, owner *int32) ([]uuid.UUID, error) {
	f.scope, f.ownerScope = repositoryID, owner
	return f.held, nil
}

func (f *fakeAssets) AcceptTrashRetention(_ context.Context, request trash.Request, repositoryID uuid.NullUUID, owner *int32) (trash.AcceptRetentionResult, error) {
	f.accepted, f.scope, f.ownerScope = request.AssetIDs, repositoryID, owner
	return trash.AcceptRetentionResult{Entries: int64(len(request.AssetIDs))}, nil
}

func (f *fakeAssets) GetAsset(_ context.Context, id uuid.UUID) (*repo.Asset, error) {
	owner, ok := f.owners[id]
	if !ok {
		return nil, sql.ErrNoRows
	}
	return &repo.Asset{AssetID: id, OwnerID: owner, Type: "PHOTO", LifecycleState: f.state}, nil
}

func (f *fakeAssets) GetAssetAny(ctx context.Context, id uuid.UUID) (*repo.Asset, error) {
	return f.GetAsset(ctx, id)
}

func (f *fakeAssets) Availability(context.Context, uuid.UUID, string) (assets.Availability, error) {
	return f.availability, nil
}

func (f *fakeAssets) DeleteAssets(_ context.Context, request trash.Request) (trash.DeleteResult, error) {
	f.calls++
	f.request = request
	return trash.DeleteResult{Assets: len(request.AssetIDs)}, f.err
}

func (f *fakeAssets) DeleteAssetsPermanently(context.Context, trash.Request) (trash.PurgeResult, error) {
	f.calls++
	return trash.PurgeResult{}, f.err
}

func (f *fakeAssets) RemoveMissingAssets(context.Context, trash.RemoveMissingRequest) (trash.PurgeResult, error) {
	f.calls++
	return trash.PurgeResult{}, f.err
}

func (f *fakeAssets) EmptyAssetTrash(context.Context, trash.Request, uuid.NullUUID, *int32) (trash.PurgeResult, error) {
	f.calls++
	return trash.PurgeResult{}, f.err
}

func (f *fakeAssets) UpdateAssetRating(_ context.Context, _ uuid.UUID, rating int) error {
	f.rating = &rating
	return nil
}

// newTestAPI signs a request in as user 7 when it carries an Authorization
// header, or as an administrator when that header is "admin".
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

func problemType(t *testing.T, body []byte) string {
	t.Helper()
	var details problem.Details
	require.NoError(t, json.Unmarshal(body, &details), string(body))
	return details.Type
}

const signedIn = "Authorization: Bearer x"

// A later Asset the caller may not use stops the whole selection before
// anything moves.
func TestLifecycleSelectionAuthorizesEveryAssetBeforeMoving(t *testing.T) {
	own, other := uuid.New(), uuid.New()
	fake := &fakeAssets{owners: map[uuid.UUID]*int32{own: owner(7), other: owner(8)}}
	api := newTestAPI(t, Deps{Assets: fake})

	response := api.Post("/api/v1/assets/trash", signedIn, map[string]any{"asset_ids": []string{own.String(), other.String()}})
	require.Equal(t, http.StatusForbidden, response.Code)
	require.Zero(t, fake.calls, "a later unauthorized Asset must prevent the first Asset from moving")

	response = api.Post("/api/v1/assets/trash", signedIn, "Idempotency-Key: retry-1", map[string]any{"asset_ids": []string{own.String(), own.String()}})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	require.Equal(t, []uuid.UUID{own}, fake.request.AssetIDs, "a repeated Asset is selected once")
	require.Equal(t, "web:user:7", fake.request.Actor)
	require.Equal(t, "retry-1", fake.request.RequestID)

	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/trash", signedIn, map[string]any{"asset_ids": []string{}}).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/trash", signedIn, map[string]any{"asset_ids": []string{"nope"}}).Code)
}

func TestLifecycleIrreversibleActionsRequireConfirmation(t *testing.T) {
	own := uuid.New()
	fake := &fakeAssets{owners: map[uuid.UUID]*int32{own: owner(7)}}
	api := newTestAPI(t, Deps{Assets: fake})
	for _, path := range []string{"/api/v1/assets/delete-permanently", "/api/v1/assets/remove-missing", "/api/v1/assets/accept-retention"} {
		require.Equal(t, http.StatusBadRequest, api.Post(path, signedIn, map[string]any{"asset_ids": []string{own.String()}, "confirm": false}).Code, path)
		require.Equal(t, http.StatusBadRequest, api.Post(path, signedIn, map[string]any{"asset_ids": []string{own.String()}}).Code, path)
	}
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/empty-trash", signedIn, map[string]any{"confirm": false}).Code)
	require.Zero(t, fake.calls)

	require.Equal(t, http.StatusOK, api.Post("/api/v1/assets/delete-permanently", signedIn, map[string]any{"asset_ids": []string{own.String()}, "confirm": true}).Code)
	require.Equal(t, http.StatusOK, api.Post("/api/v1/assets/empty-trash", signedIn, map[string]any{"confirm": true}).Code)
	require.Equal(t, 2, fake.calls)
	// Empty trash takes no selection; the others need one or a Repository.
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/empty-trash", signedIn, map[string]any{"asset_ids": []string{own.String()}, "confirm": true}).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/assets/remove-missing", signedIn, map[string]any{"confirm": true}).Code)
}

func TestLifecycleRepositoryWideActionsRequireAdmin(t *testing.T) {
	fake := &fakeAssets{}
	api := newTestAPI(t, Deps{Assets: fake})
	for _, path := range []string{"/api/v1/assets/remove-missing", "/api/v1/assets/empty-trash"} {
		response := api.Post(path, signedIn, map[string]any{"repository_id": uuid.NewString(), "confirm": true})
		require.Equal(t, http.StatusForbidden, response.Code, path)
		require.Equal(t, "about:blank", problemType(t, response.Body.Bytes()))
	}
	require.Zero(t, fake.calls)
}

// Availability checks the caller before it reports the Asset's state, and
// reports each unavailable state with its typed Problem.
func TestAssetAvailabilityAuthorizesBeforeState(t *testing.T) {
	assetID := uuid.New()
	fake := &fakeAssets{owners: map[uuid.UUID]*int32{assetID: owner(7)}, availability: assets.Offline}
	api := newTestAPI(t, Deps{Assets: fake})
	path := "/api/v1/assets/" + assetID.String() + "/availability"

	for availability, want := range map[assets.Availability]string{
		assets.Offline: problem.AssetOffline.Type,
		assets.Missing: problem.AssetMissing.Type,
		assets.Trashed: problem.AssetTrashed.Type,
	} {
		fake.availability = availability
		response := api.Get(path, signedIn)
		require.Equal(t, http.StatusConflict, response.Code)
		require.Equal(t, want, problemType(t, response.Body.Bytes()))
	}
	fake.availability = assets.Available
	response := api.Get(path, signedIn)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"message":"available"}`, response.Body.String())

	fake.availability = assets.Offline
	require.Equal(t, http.StatusUnauthorized, api.Get(path).Code)
	other := uuid.New()
	fake.owners[other] = owner(8)
	require.Equal(t, http.StatusForbidden, api.Get("/api/v1/assets/"+other.String()+"/availability", signedIn).Code)
}

// Lifecycle refusals keep their typed Problems, and a busy Repository is
// answered with the retryable busy Problem whatever the refusal was.
func TestLifecycleRefusalsKeepTheirProblems(t *testing.T) {
	assetID := uuid.New()
	fake := &fakeAssets{owners: map[uuid.UUID]*int32{assetID: owner(7)}}
	api := newTestAPI(t, Deps{Assets: fake})
	path := "/api/v1/assets/" + assetID.String()

	fake.err = &trash.Rejection{Reason: trash.ReasonRepositoryOffline, RepositoryID: uuid.New()}
	response := api.Delete(path, signedIn)
	require.Equal(t, http.StatusConflict, response.Code)
	require.Equal(t, problem.AssetOffline.Type, problemType(t, response.Body.Bytes()))

	fake.err = &trash.Rejection{Reason: trash.ReasonTrashFileMissing, RepositoryID: uuid.New()}
	require.Equal(t, problem.AssetMissing.Type, problemType(t, api.Delete(path, signedIn).Body.Bytes()))

	busy := fmt.Errorf("open repository: %w", storage.ErrRepositoryBusy)
	fake.err = &trash.Rejection{Reason: trash.ReasonRepositoryOffline, RepositoryID: uuid.New(), Cause: busy}
	response = api.Delete(path, signedIn)
	require.Equal(t, http.StatusServiceUnavailable, response.Code)
	require.Equal(t, problem.RepositoryBusy.Type, problemType(t, response.Body.Bytes()))
	require.NotEmpty(t, response.Header().Get("Retry-After"))

	fake.err = nil
	response = api.Delete(path, signedIn)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"message":"Asset deleted successfully"}`, response.Body.String())
}

// Rating is checked before the Asset is: 0 to 5, absent is 0.
func TestUpdateAssetRating(t *testing.T) {
	assetID := uuid.New()
	fake := &fakeAssets{owners: map[uuid.UUID]*int32{assetID: owner(7)}}
	api := newTestAPI(t, Deps{Assets: fake})
	path := "/api/v1/assets/" + assetID.String() + "/rating"

	require.Equal(t, http.StatusBadRequest, api.Put(path, signedIn, map[string]any{"rating": 6}).Code)
	require.Equal(t, http.StatusBadRequest, api.Put("/api/v1/assets/"+uuid.NewString()+"/rating", map[string]any{"rating": 9}).Code)
	require.Nil(t, fake.rating)
	require.Equal(t, http.StatusOK, api.Put(path, signedIn, map[string]any{"rating": 4}).Code)
	require.Equal(t, 4, *fake.rating)
	require.Equal(t, http.StatusOK, api.Put(path, signedIn, map[string]any{}).Code)
	require.Equal(t, 0, *fake.rating)
	require.Equal(t, http.StatusUnauthorized, api.Put(path, map[string]any{"rating": 1}).Code)
	require.Equal(t, http.StatusNotFound, api.Put("/api/v1/assets/"+uuid.NewString()+"/rating", signedIn, map[string]any{"rating": 1}).Code)
}

type fakeReprocessor struct {
	stages []string
	full   bool
	err    error
}

func (f *fakeReprocessor) Reprocess(_ context.Context, _, _ uuid.UUID, _ string, stages []string, full bool) (uuid.UUID, error) {
	f.stages, f.full = stages, full
	return uuid.New(), f.err
}

func TestReprocessAsset(t *testing.T) {
	assetID := uuid.New()
	reprocessor := &fakeReprocessor{}
	api := newTestAPI(t, Deps{Assets: &fakeAssets{owners: map[uuid.UUID]*int32{assetID: owner(7)}}, Reprocessor: reprocessor})
	path := "/api/v1/assets/" + assetID.String() + "/reprocess"

	response := api.Post(path, signedIn)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var body ReprocessAssetResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &body))
	require.Equal(t, "queued", body.Status)
	require.Empty(t, reprocessor.stages)

	require.Equal(t, http.StatusOK, api.Post(path, signedIn, map[string]any{"tasks": []string{"enrich"}, "legacy": true}).Code)
	require.Equal(t, []string{"enrich"}, reprocessor.stages)
	require.Equal(t, http.StatusBadRequest, api.Post(path, signedIn, map[string]any{"tasks": []string{"thumbnail"}}).Code)

	reprocessor.err = fmt.Errorf("%w: %w", assets.ErrReprocessUnlocated, storage.ErrRepositoryOffline)
	require.Equal(t, http.StatusConflict, api.Post(path, signedIn).Code)
	reprocessor.err = fmt.Errorf("%w: %w", assets.ErrReprocessRefused, fmt.Errorf("scan running"))
	require.Equal(t, http.StatusConflict, api.Post(path, signedIn).Code)
	reprocessor.err = fmt.Errorf("%w: %w", assets.ErrReprocessUnlocated, fmt.Errorf("no entry"))
	require.Equal(t, http.StatusInternalServerError, api.Post(path, signedIn).Code)
}

type fakeAlbums struct {
	albums.Service
	albums  map[int32]albums.Album
	added   []uuid.UUID
	rebuild error
}

func (f *fakeAlbums) GetAlbum(_ context.Context, id int32) (albums.Album, error) {
	album, ok := f.albums[id]
	if !ok {
		return albums.Album{}, sql.ErrNoRows
	}
	return album, nil
}

func (f *fakeAlbums) AddAssetToAlbum(_ context.Context, _ albums.Album, assetID uuid.UUID, _ int64) error {
	f.added = append(f.added, assetID)
	return nil
}

func (f *fakeAlbums) RebuildBioClip(context.Context, albums.Album) (int, error) {
	return 2, f.rebuild
}

func (f *fakeAlbums) ListAlbums(_ context.Context, _ int32, _ uuid.NullUUID, limit, offset int64) ([]albums.Summary, int64, error) {
	return []albums.Summary{{Album: albums.Album{ID: 1, Name: fmt.Sprintf("%d/%d", limit, offset)}}}, 1, nil
}

// An owned Asset joins only its owner's albums unless an administrator
// adds it.
func TestAddAssetToAlbumKeepsOwnersApart(t *testing.T) {
	mine, theirs := uuid.New(), uuid.New()
	fake := &fakeAlbums{albums: map[int32]albums.Album{1: {ID: 1, UserID: 7}, 2: {ID: 2, UserID: 8}}}
	api := newTestAPI(t, Deps{Assets: &fakeAssets{owners: map[uuid.UUID]*int32{mine: owner(7), theirs: owner(8)}}, Albums: fake})

	require.Equal(t, http.StatusOK, api.Post("/api/v1/albums/1/assets/"+mine.String(), signedIn).Code)
	require.Equal(t, http.StatusOK, api.Post("/api/v1/assets/"+mine.String()+"/albums/1", signedIn).Code)
	require.Equal(t, http.StatusForbidden, api.Post("/api/v1/albums/1/assets/"+theirs.String(), signedIn).Code)
	require.Equal(t, http.StatusForbidden, api.Post("/api/v1/albums/2/assets/"+mine.String(), signedIn).Code)
	response := api.Post("/api/v1/assets/"+mine.String()+"/albums/2", signedIn)
	require.Equal(t, http.StatusForbidden, response.Code)
	require.Equal(t, problem.PermissionDenied.Type, problemType(t, response.Body.Bytes()), "the album is checked first")
	response = api.Post("/api/v1/albums/1/assets/"+theirs.String(), "Authorization: admin")
	require.Equal(t, http.StatusOK, response.Code, "an administrator may add any Asset to any album")
	require.Equal(t, http.StatusOK, api.Post("/api/v1/albums/2/assets/"+mine.String(), "Authorization: admin", map[string]any{"position": 3}).Code)
	require.Equal(t, http.StatusNotFound, api.Post("/api/v1/albums/9/assets/"+mine.String(), signedIn).Code)
	require.Equal(t, []uuid.UUID{mine, mine, theirs, mine}, fake.added)
}

func TestAlbumRequestsAreChecked(t *testing.T) {
	fake := &fakeAlbums{albums: map[int32]albums.Album{1: {ID: 1, UserID: 7, Type: repo.AlbumTypeDefault}}}
	api := newTestAPI(t, Deps{Albums: fake})

	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/albums", signedIn, map[string]any{"album_name": ""}).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/albums", signedIn, map[string]any{"album_name": "x", "album_type": "film"}).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/albums", signedIn, map[string]any{"album_name": "x", "cover_asset_id": "nope"}).Code)
	require.Equal(t, http.StatusBadRequest, api.Put("/api/v1/albums/1", signedIn, map[string]any{"cover_asset_id": ""}).Code)
	require.Equal(t, http.StatusBadRequest, api.Put("/api/v1/albums/1/assets/"+uuid.NewString()+"/position", signedIn, map[string]any{"position": nil}).Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/albums/abc", signedIn).Code)

	response := api.Get("/api/v1/albums?limit=500&offset=-4", signedIn)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var page ListAlbumsResponseDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Equal(t, "100/0", page.Albums[0].AlbumName, "the page bounds clamp")
	require.Equal(t, 100, page.Limit)

	fake.rebuild = albums.ErrNotBioAlbum
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/albums/1/bioclip/rebuild", signedIn).Code)
	fake.rebuild = fmt.Errorf("%w: catalog writer is not configured", albums.ErrBioCLIPUnavailable)
	require.Equal(t, http.StatusServiceUnavailable, api.Post("/api/v1/albums/1/bioclip/rebuild", signedIn).Code)
	fake.rebuild = nil
	require.Equal(t, http.StatusOK, api.Post("/api/v1/albums/1/bioclip/rebuild", signedIn).Code)
}

type stubStatsQueries struct {
	stats.Queries
	repositoryID any
	heatmap      repo.GetDailyActivityHeatmapParams
}

func (s *stubStatsQueries) GetFocalLengthDistribution(_ context.Context, repositoryID any) ([]repo.GetFocalLengthDistributionRow, error) {
	s.repositoryID = repositoryID
	return []repo.GetFocalLengthDistributionRow{{FocalLength: float64(50), Count: 4}}, nil
}

func (s *stubStatsQueries) GetDailyActivityHeatmap(_ context.Context, arg repo.GetDailyActivityHeatmapParams) ([]repo.GetDailyActivityHeatmapRow, error) {
	s.heatmap = arg
	return nil, nil
}

func (s *stubStatsQueries) GetAvailableYears(_ context.Context, repositoryID any) ([]int64, error) {
	s.repositoryID = repositoryID
	return []int64{2025, 2024}, nil
}

func TestStatsScopeAndRanges(t *testing.T) {
	queries := &stubStatsQueries{}
	api := newTestAPI(t, Deps{Stats: stats.New(queries)})

	repositoryID := "550e8400-e29b-41d4-a716-446655440000"
	response := api.Get("/api/v1/stats/focal-length?repository_id=" + repositoryID)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"data":[{"focal_length":50,"count":4}],"total":4}`, response.Body.String())
	require.Equal(t, uuid.NullUUID{UUID: uuid.MustParse(repositoryID), Valid: true}, queries.repositoryID)

	response = api.Get("/api/v1/stats/available-years")
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"years":[2025,2024]}`, response.Body.String())
	require.Equal(t, uuid.NullUUID{}, queries.repositoryID)

	require.Equal(t, http.StatusOK, api.Get("/api/v1/stats/daily-activity?year=2024").Code)
	start, end := queries.heatmap.StartTime.Time.In(time.Local), queries.heatmap.EndTime.Time.In(time.Local)
	require.Equal(t, time.Date(2024, time.January, 1, 0, 0, 0, 0, time.Local), start)
	require.Equal(t, dbtypes.NewTimestamp(time.Date(2025, time.January, 1, 0, 0, 0, 0, time.Local).Add(-time.Nanosecond)).Time.In(time.Local), end)

	for _, query := range []string{
		"repository_id=bad-id",
		"start_date=2024-01-01",
		"year=2024&start_date=2024-01-01",
		"year=1800",
		"days=0",
		"start_date=2024-02-01&end_date=2024-01-01",
	} {
		require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/stats/daily-activity?"+query).Code, query)
	}
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/stats/time-distribution?type=weekly").Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/stats/camera-lens?limit=0").Code)
}

// Held listing and retention acceptance follow the Trash's scope rules: a
// user sees and decides only their own Assets; a Repository-wide acceptance
// is an administrator action; the explicit confirmation is required.
func TestTrashHoldsRespectOwnerScopeAndConfirmation(t *testing.T) {
	own, other := uuid.New(), uuid.New()
	fake := &fakeAssets{owners: map[uuid.UUID]*int32{own: owner(7), other: owner(8)}, held: []uuid.UUID{own}}
	api := newTestAPI(t, Deps{Assets: fake})

	response := api.Get("/api/v1/assets/trash-holds", signedIn)
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"asset_ids":["`+own.String()+`"],"count":1}`, response.Body.String())
	require.Equal(t, int32(7), *fake.ownerScope)
	repositoryID := uuid.New()
	require.Equal(t, http.StatusOK, api.Get("/api/v1/assets/trash-holds?repository_id="+repositoryID.String(), "Authorization: admin").Code)
	require.Nil(t, fake.ownerScope)
	require.Equal(t, uuid.NullUUID{UUID: repositoryID, Valid: true}, fake.scope)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/assets/trash-holds?repository_id=nope").Code)

	path := "/api/v1/assets/accept-retention"
	require.Equal(t, http.StatusForbidden, api.Post(path, signedIn, map[string]any{"asset_ids": []string{own.String(), other.String()}, "confirm": true}).Code)
	require.Empty(t, fake.accepted)
	require.Equal(t, http.StatusForbidden, api.Post(path, signedIn, map[string]any{"repository_id": uuid.NewString(), "confirm": true}).Code)
	response = api.Post(path, signedIn, map[string]any{"asset_ids": []string{own.String()}, "confirm": true})
	require.Equal(t, http.StatusOK, response.Code)
	require.JSONEq(t, `{"entries":1}`, response.Body.String())
	require.Equal(t, []uuid.UUID{own}, fake.accepted)
}

type detailAssets struct {
	*fakeAssets
	limit int
}

func (d detailAssets) GetAssetDetail(_ context.Context, id uuid.UUID) (assets.AssetDetail, error) {
	source := "manual"
	return assets.AssetDetail{
		Asset:       repo.Asset{AssetID: id, Type: "PHOTO", LifecycleState: "trashed"},
		FileSize:    42,
		ContentHash: "abc",
		Thumbnails:  []assets.AssetThumbnail{{ThumbnailID: 1, Size: "small", MimeType: "image/webp"}},
		Tags:        []assets.AssetTag{{TagID: 3, TagName: "cat", Source: &source}},
		OCR:         &assets.AssetOCRResult{ModelID: "ocr", TextItems: []assets.AssetOCRTextItem{}},
	}, nil
}

func (d *detailAssets) SearchTags(_ context.Context, _ string, limit int) ([]repo.Tag, error) {
	d.limit = limit
	return []repo.Tag{{TagID: 1, TagName: "cat"}}, nil
}

// The detail carries the content's size and hash and the relations the
// include flags ask for; a trashed Asset stays readable.
func TestGetAssetDetailHonoursIncludes(t *testing.T) {
	assetID := uuid.New()
	service := &detailAssets{fakeAssets: &fakeAssets{owners: map[uuid.UUID]*int32{assetID: owner(7)}}}
	api := newTestAPI(t, Deps{Assets: service})
	path := "/api/v1/assets/" + assetID.String()

	response := api.Get(path, signedIn)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var detail AssetDetailDTO
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &detail))
	require.Equal(t, int64(42), *detail.FileSize)
	require.Equal(t, "abc", *detail.Hash)
	require.Len(t, detail.Thumbnails, 1)
	require.Equal(t, "cat", detail.Tags[0].TagName)
	require.Nil(t, detail.OcrResult, "OCR is off by default")

	var narrowed AssetDetailDTO
	require.NoError(t, json.Unmarshal(api.Get(path+"?include_tags=false&include_ocr=true", signedIn).Body.Bytes(), &narrowed))
	require.Empty(t, narrowed.Tags)
	require.NotNil(t, narrowed.OcrResult)
	require.Equal(t, http.StatusUnauthorized, api.Get(path).Code)

	response = api.Get("/api/v1/assets/tags?limit=-3")
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, 20, service.limit, "a limit below 1 is the default")
	require.JSONEq(t, `{"tags":[{"tag_id":1,"tag_name":"cat"}]}`, response.Body.String())
}
