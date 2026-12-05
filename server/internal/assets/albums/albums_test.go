//go:build sqlite_fts5

package albums

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/repo"
	"server/internal/foundation/settings"
	"server/internal/foundation/testutil"
	"server/internal/lumen"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type bioAlbumFixture struct {
	database     *catalog.DB
	albums       Service
	repositoryID uuid.UUID
}

type bioCLIPEnabled struct{}

func (bioCLIPEnabled) GetEffectiveMLConfig(context.Context) (settings.ML, error) {
	return settings.ML{BioCLIPEnabled: true}, nil
}

type speciesRuntime struct{ lumen.Service }

func (speciesRuntime) IsTaskAvailable(task string) bool { return task == lumen.TaskSpeciesClassify }

func newBioAlbumFixture(t *testing.T) *bioAlbumFixture {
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
	return &bioAlbumFixture{
		database:     database,
		albums:       New(database.Queries, database.Writer, bioCLIPEnabled{}, speciesRuntime{}),
		repositoryID: repositoryID,
	}
}

func (f *bioAlbumFixture) seedPhoto(t *testing.T) uuid.UUID {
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

func (f *bioAlbumFixture) createAlbum(t *testing.T, name, albumType string, assets ...uuid.UUID) Album {
	t.Helper()
	ctx := context.Background()
	album, err := f.database.Queries.CreateAlbum(ctx, repo.CreateAlbumParams{UserID: 1, AlbumName: name, AlbumType: albumType})
	require.NoError(t, err)
	for idx, assetID := range assets {
		require.NoError(t, f.database.Queries.AddAssetToAlbum(ctx, repo.AddAssetToAlbumParams{AlbumID: album.AlbumID, AssetID: assetID, Position: int64(idx)}))
	}
	return toAlbum(album)
}

func (f *bioAlbumFixture) seedSpeciesPrediction(t *testing.T, assetID uuid.UUID, label string) {
	t.Helper()
	_, err := f.database.Queries.CreateSpeciesPrediction(context.Background(), repo.CreateSpeciesPredictionParams{AssetID: assetID, Label: label, Score: 0.95})
	require.NoError(t, err)
}

func (f *bioAlbumFixture) speciesCount(t *testing.T, assetID uuid.UUID) int {
	t.Helper()
	rows, err := f.database.Queries.GetSpeciesPredictionsByAsset(context.Background(), assetID)
	require.NoError(t, err)
	return len(rows)
}

func (f *bioAlbumFixture) enrichDesiredVersion(t *testing.T, assetID uuid.UUID) (uint64, bool) {
	t.Helper()
	var desired uint64
	err := f.database.SQL.QueryRowContext(context.Background(),
		`SELECT desired_version FROM asset_pipeline_state WHERE asset_id = ? AND stage = 'enrich'`, assetID.String(),
	).Scan(&desired)
	return desired, err == nil
}

func TestUpdateAlbumBioTransitions(t *testing.T) {
	f := newBioAlbumFixture(t)
	ctx := context.Background()
	missingPhoto := f.seedPhoto(t)
	sharedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, sharedPhoto, "Plantae/Tracheophyta")
	target := f.createAlbum(t, "Field Trip", repo.AlbumTypeDefault, missingPhoto, sharedPhoto)
	f.createAlbum(t, "Other Bio", repo.AlbumTypeBio, sharedPhoto)

	// Promote default -> bio: queues missingPhoto only; sharedPhoto already
	// has species predictions.
	bio := repo.AlbumTypeBio
	updated, err := f.albums.UpdateAlbum(ctx, target, Changes{Type: &bio})
	require.NoError(t, err)
	require.Equal(t, int64(2), updated.AssetCount)
	desired, ok := f.enrichDesiredVersion(t, missingPhoto)
	require.True(t, ok, "promoting default album to bio must queue enrich for photo missing species")
	require.Equal(t, uint64(1), desired)
	_, sharedQueued := f.enrichDesiredVersion(t, sharedPhoto)
	require.False(t, sharedQueued, "photo that already has species predictions should not be queued")

	// Seed species on missingPhoto, then demote bio -> default.
	f.seedSpeciesPrediction(t, missingPhoto, "Animalia/Aves")
	defaultType := repo.AlbumTypeDefault
	_, err = f.albums.UpdateAlbum(ctx, updated.Album, Changes{Type: &defaultType})
	require.NoError(t, err)
	require.Equal(t, 0, f.speciesCount(t, missingPhoto), "photo outside every bio album must lose species predictions")
	require.Equal(t, 1, f.speciesCount(t, sharedPhoto), "photo still in another bio album must keep species predictions")
}

func TestRemoveAssetFromBioAlbumCleansOrphanedSpecies(t *testing.T) {
	f := newBioAlbumFixture(t)
	ctx := context.Background()
	exclusivePhoto := f.seedPhoto(t)
	sharedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, exclusivePhoto, "Animalia/Chordata")
	f.seedSpeciesPrediction(t, sharedPhoto, "Fungi/Basidiomycota")
	bio := f.createAlbum(t, "Bio 1", repo.AlbumTypeBio, exclusivePhoto, sharedPhoto)
	f.createAlbum(t, "Bio 2", repo.AlbumTypeBio, sharedPhoto)

	require.NoError(t, f.albums.RemoveAssetFromAlbum(ctx, bio, exclusivePhoto))
	require.Equal(t, 0, f.speciesCount(t, exclusivePhoto))
	require.NoError(t, f.albums.RemoveAssetFromAlbum(ctx, bio, sharedPhoto))
	require.Equal(t, 1, f.speciesCount(t, sharedPhoto))
}

func TestDeleteBioAlbumCleansOrphanedSpecies(t *testing.T) {
	f := newBioAlbumFixture(t)
	exclusivePhoto := f.seedPhoto(t)
	sharedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, exclusivePhoto, "Animalia/Insecta")
	f.seedSpeciesPrediction(t, sharedPhoto, "Plantae/Magnoliopsida")
	// The cleanup is scoped to the deleted album's assets: a photo that was
	// never in it keeps its rows, whatever its own membership.
	unrelatedPhoto := f.seedPhoto(t)
	f.seedSpeciesPrediction(t, unrelatedPhoto, "Fungi/Agaricomycetes")
	bio := f.createAlbum(t, "Bio 1", repo.AlbumTypeBio, exclusivePhoto, sharedPhoto)
	f.createAlbum(t, "Bio 2", repo.AlbumTypeBio, sharedPhoto)
	f.createAlbum(t, "Holiday", repo.AlbumTypeDefault, unrelatedPhoto)

	require.NoError(t, f.albums.DeleteAlbum(context.Background(), bio))
	require.Equal(t, 0, f.speciesCount(t, exclusivePhoto))
	require.Equal(t, 1, f.speciesCount(t, sharedPhoto))
	require.Equal(t, 1, f.speciesCount(t, unrelatedPhoto))
}

// A photo that joins a bio album is queued for BioCLIP; the rebuild queues
// every photo of the album that still has no prediction.
func TestBioAlbumQueuesBioCLIP(t *testing.T) {
	f := newBioAlbumFixture(t)
	ctx := context.Background()
	added := f.seedPhoto(t)
	pending := f.seedPhoto(t)
	bio := f.createAlbum(t, "Bio", repo.AlbumTypeBio, pending)

	require.NoError(t, f.albums.AddAssetToAlbum(ctx, bio, added, 4))
	_, queued := f.enrichDesiredVersion(t, added)
	require.True(t, queued)

	count, err := f.albums.RebuildBioClip(ctx, bio)
	require.NoError(t, err)
	require.Equal(t, 2, count)
	_, err = f.albums.RebuildBioClip(ctx, f.createAlbum(t, "Plain", repo.AlbumTypeDefault))
	require.ErrorIs(t, err, ErrNotBioAlbum)

	memberships, err := f.albums.GetAssetAlbums(ctx, added)
	require.NoError(t, err)
	require.Len(t, memberships, 1)
	require.Equal(t, int32(4), memberships[0].Position)
}
