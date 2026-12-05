package places

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/config"
	"server/internal/catalog"
	"server/internal/foundation/testutil"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestEncodeDecodePlaceKey(t *testing.T) {
	t.Parallel()

	key := EncodePlaceKey("Kyoto", "Kyoto Prefecture", "Japan")
	name, region, country, err := DecodePlaceKey(key)
	require.NoError(t, err)
	require.Equal(t, "kyoto", name)
	require.Equal(t, "kyoto prefecture", region)
	require.Equal(t, "japan", country)

	_, _, _, err = DecodePlaceKey("not-valid-base64!")
	require.Error(t, err)
}

func TestListPlacesGroupsClustersAndPicksNewestCover(t *testing.T) {
	ctx := context.Background()
	catalogDir := filepath.Join(t.TempDir(), "private")
	require.NoError(t, os.Mkdir(catalogDir, 0o700))
	cat, err := catalog.Open(ctx, config.DatabaseConfig{
		Path: filepath.Join(catalogDir, "catalog.sqlite3"),
	})
	require.NoError(t, err)
	defer cat.Close(context.Background())
	require.NoError(t, cat.Migrate(ctx))

	repoID := uuid.New()
	storageLocID := uuid.New()
	now := time.Now().UTC().UnixMicro()
	_, err = cat.SQL.ExecContext(ctx, `
		INSERT INTO users (
			user_id, username, password, created_at, updated_at,
			display_name, role, webauthn_user_handle
		) VALUES (1, 'owner', 'unused', ?, ?, 'Owner', 'admin', x'01');
		INSERT INTO storage_locations (
			storage_location_id, name, path, kind, created_at, updated_at
		) VALUES (?, 'Root', '/test/root', 'default', ?, ?);
		INSERT INTO repositories (
			repo_id, name, path, created_at, updated_at,
			default_owner_id, role, storage_location_id,
			path_case, path_normalization
		) VALUES (?, 'Repository', '/test/root/repository', ?, ?, 1, 'primary', ?, 'sensitive', 'none');
	`, now, now, storageLocID, now, now, repoID, now, now, storageLocID)
	require.NoError(t, err)

	insertAsset := func(id uuid.UUID, filename string, taken time.Time, lifecycle string) {
		_, occErr := testutil.InsertAssetOccurrence(ctx, cat.SQL, testutil.AssetOccurrenceParams{
			AssetID: id, RepositoryID: repoID, OwnerID: 1,
			Filename: filename, FileSize: 1024,
		})
		require.NoError(t, occErr)
		_, execErr := cat.SQL.ExecContext(ctx, `
			UPDATE assets
			SET lifecycle_state = ?, taken_time = ?, upload_time = ?
			WHERE asset_id = ?
		`, lifecycle, taken.UnixMicro(), taken.UnixMicro(), id.String())
		require.NoError(t, execErr)
	}

	insertCluster := func(id uuid.UUID, geohash string, lat, lng float64, city, region, country, status string, assetIDs ...uuid.UUID) {
		_, execErr := cat.SQL.ExecContext(ctx, `
			INSERT INTO location_clusters (
				cluster_id, owner_id, repository_id, geohash, precision,
				centroid_latitude, centroid_longitude, photo_count,
				label, city, region, country, geocode_status, created_at, updated_at
			) VALUES (?, 1, ?, ?, 7, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		`, id.String(), repoID.String(), geohash, lat, lng, len(assetIDs), city+", "+country, city, region, country, status, now, now)
		require.NoError(t, execErr)
		for _, assetID := range assetIDs {
			_, memberErr := cat.SQL.ExecContext(ctx, `
				INSERT INTO location_cluster_assets (cluster_id, asset_id, created_at)
				VALUES (?, ?, ?)
			`, id.String(), assetID.String(), now)
			require.NoError(t, memberErr)
		}
	}

	kyotoOld := uuid.New()
	kyotoMid := uuid.New()
	kyotoNew := uuid.New()
	kyotoTrashed := uuid.New()
	parisFR := uuid.New()
	parisUS := uuid.New()
	pendingPhoto := uuid.New()

	base := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	insertAsset(kyotoOld, "k1.jpg", base, "active")
	insertAsset(kyotoMid, "k2.jpg", base.Add(24*time.Hour), "active")
	insertAsset(kyotoNew, "k3.jpg", base.Add(48*time.Hour), "active")
	insertAsset(kyotoTrashed, "k4.jpg", base.Add(72*time.Hour), "trashed")
	insertAsset(parisFR, "p1.jpg", base.Add(10*time.Hour), "active")
	insertAsset(parisUS, "p2.jpg", base.Add(12*time.Hour), "active")
	insertAsset(pendingPhoto, "u1.jpg", base.Add(14*time.Hour), "active")

	// Two separate geohash clusters in Kyoto should merge into one PlaceSummary.
	insertCluster(uuid.New(), "xn0x1a0", 35.011, 135.768, "Kyoto", "Kyoto Prefecture", "Japan", "resolved", kyotoOld, kyotoMid)
	insertCluster(uuid.New(), "xn0x1b2", 35.021, 135.778, "Kyoto", "Kyoto Prefecture", "Japan", "cached", kyotoNew, kyotoTrashed)
	// Same city name in two countries must stay distinct.
	insertCluster(uuid.New(), "u09tunq", 48.856, 2.352, "Paris", "Ile-de-France", "France", "resolved", parisFR)
	insertCluster(uuid.New(), "9vg4m00", 33.660, -95.555, "Paris", "Texas", "United States", "resolved", parisUS)
	// Unresolved cluster must not appear as a named place.
	insertCluster(uuid.New(), "9q8yyk8", 37.774, -122.419, "", "", "", "pending", pendingPhoto)

	svc := New(cat.Queries, cat.Writer, cat.Reader)
	items, total, geocodingEnabled, err := svc.ListPlaces(ctx, ListPlacesParams{Limit: 50})
	require.NoError(t, err)
	require.False(t, geocodingEnabled)
	require.Equal(t, int64(3), total)
	require.Len(t, items, 3)

	// Kyoto is first with 3 active assets (trashed excluded) and kyotoNew as cover.
	require.Equal(t, "Kyoto", items[0].Name)
	require.Equal(t, int64(3), items[0].AssetCount)
	require.NotNil(t, items[0].CoverAssetID)
	require.Equal(t, kyotoNew.String(), *items[0].CoverAssetID)
	require.NotNil(t, items[0].Region)
	require.Equal(t, "Kyoto Prefecture", *items[0].Region)
	require.NotNil(t, items[0].Country)
	require.Equal(t, "Japan", *items[0].Country)
	require.Equal(t, EncodePlaceKey("Kyoto", "Kyoto Prefecture", "Japan"), items[0].PlaceKey)

	// Two Paris entries remain distinct by key and country.
	require.NotEqual(t, items[1].PlaceKey, items[2].PlaceKey)

	// Query filter matches country cleanly.
	q := "france"
	filtered, filteredTotal, _, err := svc.ListPlaces(ctx, ListPlacesParams{Query: &q, Limit: 50})
	require.NoError(t, err)
	require.Equal(t, int64(1), filteredTotal)
	require.Len(t, filtered, 1)
	require.Equal(t, "Paris", filtered[0].Name)
	require.Equal(t, "France", *filtered[0].Country)
}
