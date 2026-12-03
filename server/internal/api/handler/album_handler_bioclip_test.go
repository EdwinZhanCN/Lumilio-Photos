package handler

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"server/config"
	"server/internal/assets"
	"server/internal/auth"
	"server/internal/catalog"
	"server/internal/catalog/repo"
	"server/internal/foundation/settings"
	"server/internal/foundation/testutil"
	"server/internal/lumen"
	"server/internal/system"
)

type albumBioClipTestFixture struct {
	database     *catalog.DB
	handler      *AlbumHandler
	repositoryID uuid.UUID
}

func newAlbumBioClipTestFixture(t *testing.T) *albumBioClipTestFixture {
	t.Helper()
	ctx := context.Background()
	directory := t.TempDir()
	require.NoError(t, os.Chmod(directory, 0o700))

	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(directory, "catalog.sqlite3")})
	require.NoError(t, err)
	require.NoError(t, database.Migrate(ctx))
	t.Cleanup(func() { require.NoError(t, database.Close(context.Background())) })

	locationID, repositoryID := uuid.New(), uuid.New()
	_, err = database.SQL.ExecContext(ctx, `
		INSERT INTO users(user_id, username, password, created_at, updated_at, webauthn_user_handle) VALUES(1, 'owner', 'hash', 1, 1, x'01');
		INSERT INTO storage_locations(storage_location_id, name, path, kind, created_at, updated_at) VALUES(?, 'location', '/media', 'external', 1, 1);
		INSERT INTO repositories(repo_id, name, path, created_at, updated_at, default_owner_id, storage_location_id, path_case, path_normalization) VALUES(?, 'primary', '/media/primary', 1, 1, 1, ?, 'sensitive', 'none');`,
		locationID, repositoryID, locationID,
	)
	require.NoError(t, err)

	albumSvc := assets.NewAlbumService(database.Queries)
	handler := NewAlbumHandler(
		&albumSvc,
		database.Queries,
		database.Writer,
		stubSettingsService{
			getEffectiveMLFn: func(context.Context) (settings.ML, error) {
				return settings.ML{BioCLIPEnabled: true}, nil
			},
		},
		stubLumenService{
			isTaskAvailFn: func(task string) bool {
				return task == lumen.TaskSpeciesClassify
			},
		},
	)
	return &albumBioClipTestFixture{
		database:     database,
		handler:      handler,
		repositoryID: repositoryID,
	}
}

func (f *albumBioClipTestFixture) seedPhoto(t *testing.T) uuid.UUID {
	t.Helper()
	assetID := uuid.New()
	_, err := testutil.InsertAssetOccurrence(context.Background(), f.database.SQL, testutil.AssetOccurrenceParams{
		AssetID:      assetID,
		RepositoryID: f.repositoryID,
		OwnerID:      1,
		AssetType:    "PHOTO",
		Filename:     assetID.String() + ".jpg",
		MIMEType:     "image/jpeg",
	})
	require.NoError(t, err)
	return assetID
}

func (f *albumBioClipTestFixture) createAlbum(t *testing.T, name, albumType string, assets ...uuid.UUID) int32 {
	t.Helper()
	ctx := context.Background()
	album, err := f.database.Queries.CreateAlbum(ctx, repo.CreateAlbumParams{
		UserID:    1,
		AlbumName: name,
		AlbumType: albumType,
	})
	require.NoError(t, err)
	for idx, assetID := range assets {
		require.NoError(t, f.database.Queries.AddAssetToAlbum(ctx, repo.AddAssetToAlbumParams{
			AlbumID:  album.AlbumID,
			AssetID:  assetID,
			Position: int64(idx),
		}))
	}
	return album.AlbumID
}

func (f *albumBioClipTestFixture) seedSpeciesPrediction(t *testing.T, assetID uuid.UUID, label string) {
	t.Helper()
	_, err := f.database.Queries.CreateSpeciesPrediction(context.Background(), repo.CreateSpeciesPredictionParams{
		AssetID: assetID,
		Label:   label,
		Score:   0.95,
	})
	require.NoError(t, err)
}

func (f *albumBioClipTestFixture) speciesCount(t *testing.T, assetID uuid.UUID) int {
	t.Helper()
	rows, err := f.database.Queries.GetSpeciesPredictionsByAsset(context.Background(), assetID)
	require.NoError(t, err)
	return len(rows)
}

func (f *albumBioClipTestFixture) enrichDesiredVersion(t *testing.T, assetID uuid.UUID) (uint64, bool) {
	t.Helper()
	var desired uint64
	err := f.database.SQL.QueryRowContext(context.Background(),
		`SELECT desired_version FROM asset_pipeline_state WHERE asset_id = ? AND stage = 'enrich'`,
		assetID.String(),
	).Scan(&desired)
	if err != nil {
		return 0, false
	}
	return desired, true
}

func albumHandlerTestContext(method, path, body string, params gin.Params) (*gin.Context, *httptest.ResponseRecorder) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Set("current_user", &auth.UserResponse{UserID: 1, Role: "user"})
	c.Params = params
	c.Request = httptest.NewRequest(method, path, bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	return c, w
}

func TestAlbumHandler_UpdateAlbumBioTransitions(t *testing.T) {
	gin.SetMode(gin.TestMode)
	f := newAlbumBioClipTestFixture(t)

	missingPhoto := f.seedPhoto(t)
	sharedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, sharedPhoto, "Plantae/Tracheophyta")

	targetAlbumID := f.createAlbum(t, "Field Trip", repo.AlbumTypeDefault, missingPhoto, sharedPhoto)
	otherBioAlbumID := f.createAlbum(t, "Other Bio", repo.AlbumTypeBio, sharedPhoto)
	require.NotZero(t, otherBioAlbumID)

	// Promote default -> bio: queues missingPhoto only; sharedPhoto already has species predictions.
	c, w := albumHandlerTestContext(
		http.MethodPut,
		fmt.Sprintf("/api/v1/albums/%d", targetAlbumID),
		`{"album_type":"bio"}`,
		gin.Params{{Key: "id", Value: fmt.Sprintf("%d", targetAlbumID)}},
	)
	f.handler.UpdateAlbum(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	desired, ok := f.enrichDesiredVersion(t, missingPhoto)
	require.True(t, ok, "promoting default album to bio must queue enrich for photo missing species")
	require.Equal(t, uint64(1), desired)

	_, sharedQueued := f.enrichDesiredVersion(t, sharedPhoto)
	require.False(t, sharedQueued, "photo that already has species predictions should not be queued")

	// Seed species on missingPhoto, then demote bio -> default.
	f.seedSpeciesPrediction(t, missingPhoto, "Animalia/Aves")
	require.Equal(t, 1, f.speciesCount(t, missingPhoto))
	require.Equal(t, 1, f.speciesCount(t, sharedPhoto))

	c, w = albumHandlerTestContext(
		http.MethodPut,
		fmt.Sprintf("/api/v1/albums/%d", targetAlbumID),
		`{"album_type":"default"}`,
		gin.Params{{Key: "id", Value: fmt.Sprintf("%d", targetAlbumID)}},
	)
	f.handler.UpdateAlbum(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	require.Equal(t, 0, f.speciesCount(t, missingPhoto), "photo outside every bio album must lose species predictions")
	require.Equal(t, 1, f.speciesCount(t, sharedPhoto), "photo still in another bio album must keep species predictions")
}

func TestAlbumHandler_RemoveAssetFromBioAlbumCleansOrphanedSpecies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	f := newAlbumBioClipTestFixture(t)

	exclusivePhoto := f.seedPhoto(t)
	sharedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, exclusivePhoto, "Animalia/Chordata")
	f.seedSpeciesPrediction(t, sharedPhoto, "Fungi/Basidiomycota")

	bioAlbum1 := f.createAlbum(t, "Bio 1", repo.AlbumTypeBio, exclusivePhoto, sharedPhoto)
	_ = f.createAlbum(t, "Bio 2", repo.AlbumTypeBio, sharedPhoto)

	c, w := albumHandlerTestContext(
		http.MethodDelete,
		fmt.Sprintf("/api/v1/albums/%d/assets/%s", bioAlbum1, exclusivePhoto),
		"",
		gin.Params{{Key: "id", Value: fmt.Sprintf("%d", bioAlbum1)}, {Key: "assetId", Value: exclusivePhoto.String()}},
	)
	f.handler.RemoveAssetFromAlbum(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, 0, f.speciesCount(t, exclusivePhoto))

	c, w = albumHandlerTestContext(
		http.MethodDelete,
		fmt.Sprintf("/api/v1/albums/%d/assets/%s", bioAlbum1, sharedPhoto),
		"",
		gin.Params{{Key: "id", Value: fmt.Sprintf("%d", bioAlbum1)}, {Key: "assetId", Value: sharedPhoto.String()}},
	)
	f.handler.RemoveAssetFromAlbum(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, 1, f.speciesCount(t, sharedPhoto))
}

func TestAlbumHandler_DeleteBioAlbumCleansOrphanedSpecies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	f := newAlbumBioClipTestFixture(t)

	exclusivePhoto := f.seedPhoto(t)
	sharedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, exclusivePhoto, "Animalia/Insecta")
	f.seedSpeciesPrediction(t, sharedPhoto, "Plantae/Magnoliopsida")
	// The cleanup is scoped to the deleted album's assets: a photo that was
	// never in it keeps its rows, whatever its own membership.
	unrelatedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, unrelatedPhoto, "Fungi/Agaricomycetes")

	bioAlbum1 := f.createAlbum(t, "Bio 1", repo.AlbumTypeBio, exclusivePhoto, sharedPhoto)
	_ = f.createAlbum(t, "Bio 2", repo.AlbumTypeBio, sharedPhoto)
	_ = f.createAlbum(t, "Holiday", repo.AlbumTypeDefault, unrelatedPhoto)

	c, w := albumHandlerTestContext(
		http.MethodDelete,
		fmt.Sprintf("/api/v1/albums/%d", bioAlbum1),
		"",
		gin.Params{{Key: "id", Value: fmt.Sprintf("%d", bioAlbum1)}},
	)
	f.handler.DeleteAlbum(c)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())

	require.Equal(t, 0, f.speciesCount(t, exclusivePhoto))
	require.Equal(t, 1, f.speciesCount(t, sharedPhoto))
	require.Equal(t, 1, f.speciesCount(t, unrelatedPhoto))
}

type stubSettingsService struct {
	system.SettingsService
	getEffectiveMLFn func(ctx context.Context) (settings.ML, error)
}

func (s stubSettingsService) GetEffectiveMLConfig(ctx context.Context) (settings.ML, error) {
	return s.getEffectiveMLFn(ctx)
}

type stubLumenService struct {
	lumen.Service
	isTaskAvailFn func(string) bool
}

func (s stubLumenService) IsTaskAvailable(taskName string) bool { return s.isTaskAvailFn(taskName) }
