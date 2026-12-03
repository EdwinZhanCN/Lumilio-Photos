package duplicates

import (
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/duplicates"
	"server/internal/media/assetmeta"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The group responses' wire JSON is the one the row mapping produced before
// duplicates had types of its own (B13i): captured from the former
// toGroupDTOs over repo.DuplicateGroup rows and
// assetquery.RowToAssetDTO over the member Asset rows, for a group with
// every column set (one member Asset with every nullable column set, one
// with every nullable column NULL, one gone) and a group with every
// nullable column NULL.
const (
	fullGroupWire   = `{"group_id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","repository_id":"cccccccc-cccc-cccc-cccc-cccccccccccc","method":"mixed","status":"merged","asset_count":3,"total_size":60,"recoverable_bytes":30,"recommended_keeper_asset_id":"11111111-1111-1111-1111-111111111111","keeper_asset_id":"33333333-3333-3333-3333-333333333333","detection_version":"duplicates-v2","detected_at":"2026-05-12T08:23:45.123456Z","resolved_at":"2026-05-12T08:25:00Z","assets":[{"asset":{"asset_id":"11111111-1111-1111-1111-111111111111","owner_id":7,"content_id":"22222222-2222-2222-2222-222222222222","type":"PHOTO","original_filename":"IMG_0001.HEIC","mime_type":"image/heic","width":4032,"height":3024,"duration":12.5,"upload_time":"2026-03-04T05:06:07.123456Z","taken_time":"2025-12-31T14:59:58.987654Z","capture_offset_minutes":-300,"gps_latitude":35.6586,"gps_longitude":139.7454,"rating":4,"liked":true,"lifecycle_state":"active","specific_metadata":{"camera_model":"iPhone 15 Pro","is_raw":false},"status":{"state":"completed"}},"role":"keeper","file_size":30},{"asset":{"asset_id":"33333333-3333-3333-3333-333333333333","owner_id":null,"content_id":"44444444-4444-4444-4444-444444444444","type":"AUDIO","original_filename":"voice.m4a","mime_type":"audio/mp4","width":null,"height":null,"duration":null,"upload_time":"0001-01-01T00:00:00Z","liked":false,"lifecycle_state":"trashed","specific_metadata":null,"status":{"state":"processing"}},"role":"duplicate","file_size":20}],"edges":[{"asset_id_a":"11111111-1111-1111-1111-111111111111","asset_id_b":"33333333-3333-3333-3333-333333333333","method":"exact","distance":0,"confidence":1},{"asset_id_a":"11111111-1111-1111-1111-111111111111","asset_id_b":"55555555-5555-5555-5555-555555555555","method":"phash","distance":4,"confidence":0.375}]}`
	sparseGroupWire = `{"group_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","repository_id":"cccccccc-cccc-cccc-cccc-cccccccccccc","method":"exact","status":"pending","asset_count":1,"total_size":5,"recoverable_bytes":0,"detection_version":"","detected_at":"0001-01-01T00:00:00Z","assets":[]}`
	groupListWire   = `{"groups":[{"group_id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","repository_id":"cccccccc-cccc-cccc-cccc-cccccccccccc","method":"mixed","status":"merged","asset_count":3,"total_size":60,"recoverable_bytes":30,"recommended_keeper_asset_id":"11111111-1111-1111-1111-111111111111","keeper_asset_id":"33333333-3333-3333-3333-333333333333","detection_version":"duplicates-v2","detected_at":"2026-05-12T08:23:45.123456Z","resolved_at":"2026-05-12T08:25:00Z","assets":[{"asset":{"asset_id":"11111111-1111-1111-1111-111111111111","owner_id":7,"content_id":"22222222-2222-2222-2222-222222222222","type":"PHOTO","original_filename":"IMG_0001.HEIC","mime_type":"image/heic","width":4032,"height":3024,"duration":12.5,"upload_time":"2026-03-04T05:06:07.123456Z","taken_time":"2025-12-31T14:59:58.987654Z","capture_offset_minutes":-300,"gps_latitude":35.6586,"gps_longitude":139.7454,"rating":4,"liked":true,"lifecycle_state":"active","specific_metadata":{"camera_model":"iPhone 15 Pro","is_raw":false},"status":{"state":"completed"}},"role":"keeper","file_size":30},{"asset":{"asset_id":"33333333-3333-3333-3333-333333333333","owner_id":null,"content_id":"44444444-4444-4444-4444-444444444444","type":"AUDIO","original_filename":"voice.m4a","mime_type":"audio/mp4","width":null,"height":null,"duration":null,"upload_time":"0001-01-01T00:00:00Z","liked":false,"lifecycle_state":"trashed","specific_metadata":null,"status":{"state":"processing"}},"role":"duplicate","file_size":20}]},{"group_id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","repository_id":"cccccccc-cccc-cccc-cccc-cccccccccccc","method":"exact","status":"pending","asset_count":1,"total_size":5,"recoverable_bytes":0,"detection_version":"","detected_at":"0001-01-01T00:00:00Z","assets":[]}],"total":2,"limit":10,"offset":0}`
)

// TestGroupResponsesKeepTheWireJSON feeds the capability types the
// duplicates mappers build from those rows (UTC times, a NULL timestamp
// zero or nil, a NULL keeper nil) through the group operations.
func TestGroupResponsesKeepTheWireJSON(t *testing.T) {
	groupID := uuid.MustParse("aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa")
	sparseGroupID := uuid.MustParse("bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb")
	repositoryID := uuid.MustParse("cccccccc-cccc-cccc-cccc-cccccccccccc")
	keeper := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	sparseAsset := uuid.MustParse("33333333-3333-3333-3333-333333333333")
	gone := uuid.MustParse("55555555-5555-5555-5555-555555555555")
	owner := int32(7)
	width, height, offset, rating := int64(4032), int64(3024), int64(-300), int64(4)
	duration, latitude, longitude := 12.5, 35.6586, 139.7454
	resolved := time.Date(2026, 5, 12, 8, 25, 0, 0, time.UTC)
	taken := time.Date(2025, 12, 31, 14, 59, 58, 987654000, time.UTC)

	full := duplicates.DuplicateGroupDetail{
		Group: duplicates.Group{
			GroupID: groupID, RepositoryID: repositoryID, Method: "mixed", Status: "merged",
			AssetCount: 3, TotalSize: 60,
			RecommendedKeeperAssetID: &keeper,
			KeeperAssetID:            &sparseAsset,
			DetectionVersion:         "duplicates-v2",
			DetectedAt:               time.Date(2026, 5, 12, 8, 23, 45, 123456000, time.UTC),
			ResolvedAt:               &resolved,
		},
		Assets: []duplicates.Member{
			{AssetID: keeper, Role: "keeper", FileSize: 30},
			{AssetID: sparseAsset, Role: "duplicate", FileSize: 20},
			{AssetID: gone, Role: "candidate", FileSize: 10},
		},
		Edges: []duplicates.Edge{
			{AssetIDA: keeper, AssetIDB: sparseAsset, Method: "exact", Distance: 0, Confidence: 1},
			{AssetIDA: keeper, AssetIDB: gone, Method: "phash", Distance: 4, Confidence: 0.375},
		},
	}
	sparse := duplicates.DuplicateGroupDetail{
		Group: duplicates.Group{GroupID: sparseGroupID, RepositoryID: repositoryID, Method: "exact", Status: "pending", AssetCount: 1, TotalSize: 5},
	}
	members := map[uuid.UUID]duplicates.Asset{
		keeper: {
			AssetID: keeper, OwnerID: &owner, ContentID: uuid.MustParse("22222222-2222-2222-2222-222222222222"),
			Type: "PHOTO", OriginalFilename: "IMG_0001.HEIC", MimeType: "image/heic",
			Width: &width, Height: &height, Duration: &duration,
			UploadTime:           time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC),
			TakenTime:            &taken,
			CaptureOffsetMinutes: &offset, LifecycleState: "active",
			SpecificMetadata: assetmeta.SpecificMetadata(`{"camera_model":"iPhone 15 Pro","is_raw":false}`),
			Rating:           &rating, Liked: true, Status: dbtypes.JSON(`{"state":"completed"}`),
			GPSLatitude: &latitude, GPSLongitude: &longitude,
		},
		sparseAsset: {
			AssetID: sparseAsset, ContentID: uuid.MustParse("44444444-4444-4444-4444-444444444444"),
			Type: "AUDIO", OriginalFilename: "voice.m4a", MimeType: "audio/mp4", LifecycleState: "trashed",
		},
	}
	api := newTestAPI(t, fakeService{
		get: func(requested uuid.UUID, _ *int32) (duplicates.DuplicateGroupDetail, error) {
			if requested == groupID {
				return full, nil
			}
			return sparse, nil
		},
		list: func(duplicates.ListDuplicateGroupsParams) (duplicates.ListDuplicateGroupsResult, error) {
			listed := full
			listed.Edges = nil
			return duplicates.ListDuplicateGroupsResult{Groups: []duplicates.DuplicateGroupDetail{listed, sparse}, Total: 2}, nil
		},
		assets: members,
	})

	for path, want := range map[string]string{
		"/api/v1/duplicates/groups/" + groupID.String():       fullGroupWire,
		"/api/v1/duplicates/groups/" + sparseGroupID.String(): sparseGroupWire,
		"/api/v1/duplicates/groups?limit=10":                  groupListWire,
	} {
		response := api.Get(path)
		require.Equal(t, 200, response.Code, path)
		require.Equal(t, want+"\n", response.Body.String(), path)
	}
}
