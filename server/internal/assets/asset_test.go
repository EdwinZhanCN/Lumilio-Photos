package assets

import (
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"
	"server/internal/storage/artifact"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// toAsset copies the row's columns; a NULL capture time is nil, a NULL
// upload time the zero time, and set times keep the catalog's UTC
// microseconds. Pointers keep their nil-ness.
func TestToAssetMapsNullableColumns(t *testing.T) {
	owner := int32(7)
	width, height, offset, rating := int64(4032), int64(3024), int64(-300), int64(4)
	duration, latitude, longitude := 12.5, 35.6586, 139.7454
	geohash := "xn76u"
	row := repo.Asset{
		AssetID:              uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		OwnerID:              &owner,
		ContentID:            uuid.MustParse("22222222-2222-2222-2222-222222222222"),
		Type:                 "PHOTO",
		OriginalFilename:     "IMG_0001.HEIC",
		MimeType:             "image/heic",
		Width:                &width,
		Height:               &height,
		Duration:             &duration,
		UploadTime:           dbtypes.NewTimestamp(time.Date(2026, 3, 4, 5, 6, 7, 123456789, time.UTC)),
		TakenTime:            dbtypes.NewTimestamp(time.Date(2025, 12, 31, 23, 59, 58, 987654000, time.FixedZone("JST", 9*3600))),
		CaptureOffsetMinutes: &offset,
		LifecycleState:       "active",
		SpecificMetadata:     assetmeta.SpecificMetadata(`{"camera_model":"iPhone 15 Pro","is_raw":false}`),
		Rating:               &rating,
		Liked:                true,
		Status:               dbtypes.JSON(`{"state":"completed"}`),
		UpdatedAt:            dbtypes.NewTimestamp(time.Date(2026, 3, 5, 0, 0, 0, 0, time.UTC)),
		GpsLatitude:          &latitude,
		GpsLongitude:         &longitude,
		GpsGeohash5:          &geohash,
		ExifRaw:              dbtypes.JSON(`{"Make":"Apple"}`),
	}
	taken := time.Date(2025, 12, 31, 14, 59, 58, 987654000, time.UTC)
	require.Equal(t, Asset{
		AssetID:              row.AssetID,
		OwnerID:              &owner,
		ContentID:            row.ContentID,
		Type:                 "PHOTO",
		OriginalFilename:     "IMG_0001.HEIC",
		MimeType:             "image/heic",
		Width:                &width,
		Height:               &height,
		Duration:             &duration,
		UploadTime:           time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC),
		TakenTime:            &taken,
		CaptureOffsetMinutes: &offset,
		GPSLatitude:          &latitude,
		GPSLongitude:         &longitude,
		Rating:               &rating,
		Liked:                true,
		LifecycleState:       "active",
		SpecificMetadata:     row.SpecificMetadata,
		Status:               row.Status,
	}, toAsset(row))

	sparse := toAsset(repo.Asset{AssetID: row.AssetID, LifecycleState: "trashed"})
	require.True(t, sparse.UploadTime.IsZero())
	require.Nil(t, sparse.TakenTime)
	require.Nil(t, sparse.OwnerID)
	require.Nil(t, sparse.Width)
	require.Nil(t, sparse.Rating)
	require.Nil(t, sparse.GPSLatitude)
	require.Nil(t, sparse.Status)

	require.Nil(t, toAssets(nil))
	require.Equal(t, []Asset{}, toAssets([]repo.Asset{}))
}

// A thumbnail locates its file by the same artifact identity the catalog
// row names.
func TestToThumbnailFileKeepsTheArtifactIdentity(t *testing.T) {
	row := repo.Thumbnail{
		ThumbnailID: 3, AssetID: uuid.New(), Size: "medium", ArtifactFence: "fence", ArtifactVersion: "v1",
		ArtifactName: "medium.webp", MimeType: "image/webp", RepositoryID: uuid.New(),
	}
	file := toThumbnailFile(row)
	require.Equal(t, ThumbnailFile{
		AssetID: row.AssetID, Size: "medium", MimeType: "image/webp", RepositoryID: row.RepositoryID,
		Artifact: artifact.Identity{SourceFence: "fence", Stage: artifact.StageDerivatives, PipelineVersion: "v1", Name: "medium.webp"},
	}, file)
}
