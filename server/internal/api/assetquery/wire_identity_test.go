package assetquery

import (
	"encoding/json"
	"testing"
	"time"

	"server/internal/assets"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// wireIdentityRows are a catalog Asset row with every column set and one
// with every nullable column NULL.
func wireIdentityRows() (full, sparse repo.Asset) {
	owner := int32(7)
	width, height, offset, rating := int64(4032), int64(3024), int64(-300), int64(4)
	duration, latitude, longitude := 12.5, 35.6586, 139.7454
	geohash5, geohash7 := "xn76u", "xn76urx"
	full = repo.Asset{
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
		GpsGeohash5:          &geohash5,
		GpsGeohash7:          &geohash7,
		ExifRaw:              dbtypes.JSON(`{"Make":"Apple"}`),
	}
	sparse = repo.Asset{
		AssetID:          uuid.MustParse("33333333-3333-3333-3333-333333333333"),
		ContentID:        uuid.MustParse("44444444-4444-4444-4444-444444444444"),
		Type:             "AUDIO",
		OriginalFilename: "voice.m4a",
		MimeType:         "audio/mp4",
		LifecycleState:   "trashed",
	}
	return full, sparse
}

// The wire JSON of an Asset is the one the row mapping produced before
// Assets had a type of their own (B13d): captured from the former
// ToAssetDTO(repo.Asset) for the same rows.
const (
	fullAssetWire   = `{"asset_id":"11111111-1111-1111-1111-111111111111","owner_id":7,"content_id":"22222222-2222-2222-2222-222222222222","type":"PHOTO","original_filename":"IMG_0001.HEIC","mime_type":"image/heic","width":4032,"height":3024,"duration":12.5,"upload_time":"2026-03-04T05:06:07.123456Z","taken_time":"2025-12-31T14:59:58.987654Z","capture_offset_minutes":-300,"gps_latitude":35.6586,"gps_longitude":139.7454,"rating":4,"liked":true,"lifecycle_state":"active","specific_metadata":{"camera_model":"iPhone 15 Pro","is_raw":false},"status":{"state":"completed"}}`
	sparseAssetWire = `{"asset_id":"33333333-3333-3333-3333-333333333333","owner_id":null,"content_id":"44444444-4444-4444-4444-444444444444","type":"AUDIO","original_filename":"voice.m4a","mime_type":"audio/mp4","width":null,"height":null,"duration":null,"upload_time":"0001-01-01T00:00:00Z","liked":false,"lifecycle_state":"trashed","specific_metadata":null,"status":{"state":"processing"}}`
)

func requireWire(t *testing.T, want string, dto AssetDTO) {
	t.Helper()
	encoded, err := json.Marshal(dto)
	require.NoError(t, err)
	require.Equal(t, want, string(encoded))
}

func TestRowToAssetDTOKeepsTheWireJSON(t *testing.T) {
	full, sparse := wireIdentityRows()
	requireWire(t, fullAssetWire, RowToAssetDTO(full))
	requireWire(t, sparseAssetWire, RowToAssetDTO(sparse))
}

// The Asset the capability maps from those rows (assets.toAsset: UTC
// times, a NULL capture time nil, a NULL upload time zero) renders the same
// bytes.
func TestToAssetDTOKeepsTheWireJSON(t *testing.T) {
	owner := int32(7)
	width, height, offset, rating := int64(4032), int64(3024), int64(-300), int64(4)
	duration, latitude, longitude := 12.5, 35.6586, 139.7454
	taken := time.Date(2025, 12, 31, 14, 59, 58, 987654000, time.UTC)
	requireWire(t, fullAssetWire, ToAssetDTO(assets.Asset{
		AssetID:              uuid.MustParse("11111111-1111-1111-1111-111111111111"),
		OwnerID:              &owner,
		ContentID:            uuid.MustParse("22222222-2222-2222-2222-222222222222"),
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
		SpecificMetadata:     assetmeta.SpecificMetadata(`{"camera_model":"iPhone 15 Pro","is_raw":false}`),
		Status:               dbtypes.JSON(`{"state":"completed"}`),
	}))
	requireWire(t, sparseAssetWire, ToAssetDTO(assets.Asset{
		AssetID:          uuid.MustParse("33333333-3333-3333-3333-333333333333"),
		ContentID:        uuid.MustParse("44444444-4444-4444-4444-444444444444"),
		Type:             "AUDIO",
		OriginalFilename: "voice.m4a",
		MimeType:         "audio/mp4",
		LifecycleState:   "trashed",
	}))
}
