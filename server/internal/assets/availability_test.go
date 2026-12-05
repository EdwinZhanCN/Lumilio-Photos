//go:build sqlite_fts5

package assets

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"server/config"
	"server/internal/catalog"
	"server/internal/foundation/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// Availability is offline only when every repository holding a copy is,
// and otherwise follows the Asset's lifecycle state.
func TestAvailabilityUsesAllCopies(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	require.NoError(t, os.Chmod(directory, 0o700))
	database, err := catalog.Open(ctx, config.DatabaseConfig{Path: filepath.Join(directory, "catalog.sqlite3")})
	require.NoError(t, err)
	require.NoError(t, database.Migrate(ctx))
	t.Cleanup(func() { require.NoError(t, database.Close(context.Background())) })
	locationID, first, second := uuid.New(), uuid.New(), uuid.New()
	_, err = database.SQL.ExecContext(ctx, `
		INSERT INTO users(user_id, username, password, created_at, updated_at, webauthn_user_handle) VALUES(1, 'owner', 'hash', 1, 1, x'01');
		INSERT INTO storage_locations(storage_location_id, name, path, kind, created_at, updated_at) VALUES(?, 'location', '/media', 'external', 1, 1);
		INSERT INTO repositories(repo_id, name, path, created_at, updated_at, default_owner_id, storage_location_id, path_case, path_normalization) VALUES(?, 'primary', '/media/primary', 1, 1, 1, ?, 'sensitive', 'none');`,
		locationID, first, locationID,
	)
	require.NoError(t, err)
	_, err = database.SQL.ExecContext(ctx, `
		UPDATE repositories SET reachability='offline';
		INSERT INTO repositories(repo_id, name, path, created_at, updated_at, reachability, storage_location_id, path_case, path_normalization)
		SELECT ?, 'second', '/media/second', 1, 1, 'offline', storage_location_id, 'sensitive', 'none' FROM repositories LIMIT 1;`, second)
	require.NoError(t, err)
	assetID := uuid.New()
	_, err = testutil.InsertAssetOccurrence(ctx, database.SQL, testutil.AssetOccurrenceParams{
		AssetID: assetID, RepositoryID: first, OwnerID: 1, AssetType: "PHOTO", Filename: "photo.jpg", MIMEType: "image/jpeg",
	})
	require.NoError(t, err)
	asset, err := database.Queries.GetAssetByIDAny(ctx, assetID)
	require.NoError(t, err)
	_, err = database.SQL.ExecContext(ctx, `INSERT INTO repository_entries(entry_id,repository_id,path,path_key,parent_key,kind,size,mtime_ns,stat_checked_ns,state,asset_id,content_id,revision,updated_at) VALUES(?,?,'copy.jpg','copy.jpg','','file',7,1,1,'present',?,?,1,1)`, uuid.New(), second, assetID, asset.ContentID)
	require.NoError(t, err)
	service := &assetService{readQueries: database.Queries}

	availability, err := service.Availability(ctx, assetID, "active")
	require.NoError(t, err)
	require.Equal(t, Offline, availability)
	_, err = database.SQL.ExecContext(ctx, `UPDATE repositories SET reachability='active' WHERE repo_id=?`, second)
	require.NoError(t, err)
	availability, err = service.Availability(ctx, assetID, "active")
	require.NoError(t, err)
	require.Equal(t, Available, availability)
	availability, err = service.Availability(ctx, assetID, "trashed")
	require.NoError(t, err)
	require.Equal(t, Trashed, availability)
	availability, err = service.Availability(ctx, assetID, "missing")
	require.NoError(t, err)
	require.Equal(t, Missing, availability)

	impact, err := service.DeleteImpact(ctx, []uuid.UUID{assetID})
	require.NoError(t, err)
	require.Equal(t, 2, impact.Files)
	require.Len(t, impact.Repositories, 2)
}
