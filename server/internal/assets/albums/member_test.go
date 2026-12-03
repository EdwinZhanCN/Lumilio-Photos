package albums

import (
	"testing"
	"time"

	"server/internal/assets"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// An album member carries the Asset as the library shows it: a NULL capture
// time is nil, a NULL upload time the zero time, and pointers keep their
// nil-ness.
func TestMemberAssetMapsNullableColumns(t *testing.T) {
	owner := int32(7)
	width, rating := int64(800), int64(3)
	latitude := 35.6586
	uploaded := time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)
	taken := time.Date(2025, 12, 31, 14, 59, 58, 987654000, time.UTC)
	row := repo.GetAlbumAssetsScopedRow{
		AssetID: uuid.New(), OwnerID: &owner, ContentID: uuid.New(), Type: "PHOTO",
		OriginalFilename: "a.jpg", MimeType: "image/jpeg", Width: &width,
		UploadTime: dbtypes.NewTimestamp(uploaded), TakenTime: dbtypes.NewTimestamp(taken),
		LifecycleState: "active", Rating: &rating, Liked: true, Status: dbtypes.JSON(`{"state":"completed"}`),
		GpsLatitude: &latitude, ExifRaw: dbtypes.JSON(`{}`), Position: 2,
	}
	require.Equal(t, assets.Asset{
		AssetID: row.AssetID, OwnerID: &owner, ContentID: row.ContentID, Type: "PHOTO",
		OriginalFilename: "a.jpg", MimeType: "image/jpeg", Width: &width,
		UploadTime: uploaded, TakenTime: &taken, GPSLatitude: &latitude,
		Rating: &rating, Liked: true, LifecycleState: "active", Status: row.Status,
	}, memberAsset(row))

	sparse := memberAsset(repo.GetAlbumAssetsScopedRow{AssetID: row.AssetID})
	require.True(t, sparse.UploadTime.IsZero())
	require.Nil(t, sparse.TakenTime)
	require.Nil(t, sparse.OwnerID)
}
