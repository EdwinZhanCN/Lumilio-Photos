package duplicates

import (
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The mappers keep the rows' NULL distinctions: a NULL keeper or resolution
// is nil, a NULL detection time the zero time, and nil row slices stay nil.
func TestMappersKeepTheRowsNullSemantics(t *testing.T) {
	groupID, keeper := uuid.New(), uuid.New()
	detected := time.Date(2026, 5, 12, 8, 23, 45, 123456000, time.UTC)
	resolved := time.Date(2026, 5, 12, 17, 25, 0, 0, time.FixedZone("JST", 9*3600))
	owner := int32(7)

	full := toGroup(repo.DuplicateGroup{
		GroupID: groupID, RepositoryID: groupID, OwnerID: &owner, Method: DuplicateMethodMixed,
		Status: DuplicateStatusMerged, AssetCount: 3, TotalSize: 60,
		RecommendedKeeperAssetID: uuid.NullUUID{UUID: keeper, Valid: true},
		KeeperAssetID:            uuid.NullUUID{UUID: keeper, Valid: true},
		DetectionVersion:         DuplicateDetectionVersion,
		DetectedAt:               dbtypes.NewTimestamp(detected),
		ResolvedAt:               dbtypes.NewTimestamp(resolved),
	})
	require.Equal(t, keeper, *full.RecommendedKeeperAssetID)
	require.Equal(t, keeper, *full.KeeperAssetID)
	require.Equal(t, detected, full.DetectedAt)
	require.Equal(t, resolved.UTC(), *full.ResolvedAt)

	sparse := toGroup(repo.DuplicateGroup{GroupID: groupID})
	require.Nil(t, sparse.RecommendedKeeperAssetID)
	require.Nil(t, sparse.KeeperAssetID)
	require.True(t, sparse.DetectedAt.IsZero())
	require.Nil(t, sparse.ResolvedAt)

	require.Nil(t, toMembers(nil))
	require.Equal(t, []Member{}, toMembers([]repo.DuplicateGroupAsset{}))
	require.Nil(t, toEdges(nil))
	require.Equal(t, []Edge{}, toEdges([]repo.DuplicateGroupEdge{}))

	asset := toAsset(repo.Asset{AssetID: keeper})
	require.True(t, asset.UploadTime.IsZero())
	require.Nil(t, asset.TakenTime)
	taken := toAsset(repo.Asset{TakenTime: dbtypes.NewTimestamp(resolved), UploadTime: dbtypes.NewTimestamp(detected)})
	require.Equal(t, resolved.UTC(), *taken.TakenTime)
	require.Equal(t, detected, taken.UploadTime)
}
