package species

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"server/config"
	"server/internal/catalog"
	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/foundation/testutil"
)

func openSpeciesTestCatalog(t *testing.T) (*catalog.DB, uuid.UUID) {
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
	return database, repositoryID
}

func seedSpeciesTestPhotoInBioAlbum(t *testing.T, database *catalog.DB, repositoryID uuid.UUID) (uuid.UUID, int32) {
	t.Helper()
	ctx := context.Background()
	assetID := uuid.New()
	_, err := testutil.InsertAssetOccurrence(ctx, database.SQL, testutil.AssetOccurrenceParams{
		AssetID:      assetID,
		RepositoryID: repositoryID,
		OwnerID:      1,
		AssetType:    "PHOTO",
		Filename:     assetID.String() + ".jpg",
		MIMEType:     "image/jpeg",
	})
	require.NoError(t, err)
	album, err := database.Queries.CreateAlbum(ctx, repo.CreateAlbumParams{UserID: 1, AlbumName: "Field", AlbumType: repo.AlbumTypeBio})
	require.NoError(t, err)
	require.NoError(t, database.Queries.AddAssetToAlbum(ctx, repo.AddAssetToAlbumParams{AlbumID: album.AlbumID, AssetID: assetID}))
	return assetID, album.AlbumID
}

func applySpeciesPredictions(t *testing.T, database *catalog.DB, assetID uuid.UUID, predictions []dbtypes.SpeciesPredictionMeta) {
	t.Helper()
	ctx := context.Background()
	require.NoError(t, database.Writer.Transact(ctx, catalogtx.OperationBackgroundCommitBatch, nil, func(tx *sql.Tx) error {
		return ApplyPredictionsTx(ctx, repo.New(tx), assetID, predictions)
	}))
}

// Enrichment reads bio album membership before inference; the photo can
// leave its last bio album before the result commits. The commit re-checks
// membership inside its transaction and writes nothing for it.
func TestApplyPredictionsTxWritesNothingForAssetThatLeftItsLastBioAlbumBeforeCommit(t *testing.T) {
	ctx := context.Background()
	database, repositoryID := openSpeciesTestCatalog(t)
	assetID, albumID := seedSpeciesTestPhotoInBioAlbum(t, database, repositoryID)
	predictions := []dbtypes.SpeciesPredictionMeta{{Label: "Animalia/Chordata/Aves", Score: 0.91}}

	// The enrichment read sees the photo in a bio album.
	member, err := database.ReaderQueries.IsAssetInBioAlbum(ctx, assetID)
	require.NoError(t, err)
	require.NotZero(t, member)

	// The photo leaves the album before the enrichment result commits.
	require.NoError(t, database.Queries.RemoveAssetFromAlbum(ctx, repo.RemoveAssetFromAlbumParams{AssetID: assetID, AlbumID: albumID}))

	applySpeciesPredictions(t, database, assetID, predictions)

	rows, err := database.Queries.GetSpeciesPredictionsByAsset(ctx, assetID)
	require.NoError(t, err)
	require.Empty(t, rows, "a photo in no bio album at commit time must keep no species predictions")
}

func TestApplyPredictionsTxWritesPredictionsForAssetStillInABioAlbum(t *testing.T) {
	ctx := context.Background()
	database, repositoryID := openSpeciesTestCatalog(t)
	assetID, _ := seedSpeciesTestPhotoInBioAlbum(t, database, repositoryID)

	applySpeciesPredictions(t, database, assetID, []dbtypes.SpeciesPredictionMeta{{Label: "Plantae/Tracheophyta", Score: 0.8}})

	rows, err := database.Queries.GetSpeciesPredictionsByAsset(ctx, assetID)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "Plantae/Tracheophyta", rows[0].Label)
}
