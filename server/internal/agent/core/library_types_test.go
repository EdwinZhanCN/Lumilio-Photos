package core

import (
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The filter query's conditions are untyped, and a condition applies when
// its parameter is not NULL: an unset condition must stay a nil interface,
// never a typed nil pointer or an empty string.
func TestMediaItemRefsParamsLeavesUnsetConditionsNil(t *testing.T) {
	owner := int32(7)
	params := mediaItemRefsParams(AssetFilter{Limit: 10}, &owner)

	require.Equal(t, int64(10), params.Limit)
	require.Equal(t, &owner, params.OwnerID)
	for name, value := range map[string]any{
		"DateFrom": params.DateFrom, "DateTo": params.DateTo, "AssetType": params.AssetType,
		"FilenameVal": params.FilenameVal, "FilenameOperator": params.FilenameOperator,
		"Composition": params.Composition, "StackMembership": params.StackMembership,
		"Rating": params.Rating, "Liked": params.Liked, "Place": params.Place,
		"CameraModel": params.CameraModel, "LensModel": params.LensModel, "AlbumID": params.AlbumID,
	} {
		// require.Nil would accept a typed nil pointer.
		require.Truef(t, value == nil, "%s = %#v, want a nil interface", name, value)
	}
	require.Nil(t, params.StackKinds)
	require.Nil(t, params.TagNames)
}

func TestMediaItemRefsParamsMapsEveryCondition(t *testing.T) {
	from := time.Date(2024, 5, 1, 0, 0, 0, 0, time.UTC)
	to := from.Add(24*time.Hour - time.Nanosecond)
	assetType, filename, place, camera, lens := "PHOTO", "IMG", "Kyoto", "Z8", "50mm"
	rating, albumID, liked := int32(4), int32(3), true
	owner := int32(7)

	params := mediaItemRefsParams(AssetFilter{
		DateFrom: &from, DateTo: &to, AssetType: &assetType, FilenameContains: &filename,
		Composition: "jpeg_raw", StackMembership: "stacked", StackKinds: []string{"burst"},
		Rating: &rating, Liked: &liked, Place: &place, CameraModel: &camera, LensModel: &lens,
		AlbumID: &albumID, TagNames: []string{"sea", "sun"}, Limit: 5,
	}, &owner)

	require.Equal(t, dbtypes.NewTimestamp(from), params.DateFrom)
	require.Equal(t, dbtypes.NewTimestamp(to), params.DateTo)
	require.Equal(t, &assetType, params.AssetType)
	require.Equal(t, &filename, params.FilenameVal)
	operator := "contains"
	require.Equal(t, &operator, params.FilenameOperator)
	require.Equal(t, "jpeg_raw", params.Composition)
	require.Equal(t, "stacked", params.StackMembership)
	require.Equal(t, dbtypes.StringsJSONParam([]string{"burst"}), params.StackKinds)
	require.Equal(t, &rating, params.Rating)
	require.Equal(t, &liked, params.Liked)
	require.Equal(t, &place, params.Place)
	require.Equal(t, &camera, params.CameraModel)
	require.Equal(t, &lens, params.LensModel)
	require.Equal(t, &albumID, params.AlbumID)
	require.Equal(t, dbtypes.StringsJSONParam([]string{"sea", "sun"}), params.TagNames)
}

func TestToAssetsKeepsNullableColumns(t *testing.T) {
	taken := time.Date(2024, 5, 1, 9, 30, 0, 0, time.UTC)
	width := int64(4000)
	assets := toAssets([]repo.Asset{
		{AssetID: uuid.New(), TakenTime: dbtypes.NewTimestamp(taken), Width: &width, Status: dbtypes.JSON(`{"state":"complete"}`)},
		{AssetID: uuid.New()},
	})

	require.Equal(t, &taken, assets[0].TakenTime)
	require.Equal(t, &width, assets[0].Width)
	require.JSONEq(t, `{"state":"complete"}`, string(assets[0].Status))
	require.Nil(t, assets[1].TakenTime)
	require.True(t, assets[1].UploadTime.IsZero())
	require.Nil(t, assets[1].Width)
	require.Nil(t, toAssets(nil))
}

func TestToAssetPeeksDecodesUntypedColumns(t *testing.T) {
	captured := time.Date(2024, 5, 1, 9, 30, 0, 0, time.UTC)
	peeks := toAssetPeeks([]repo.AgentPeekAssetsRow{
		{CapturedAt: dbtypes.NewTimestamp(captured), Place: "Kyoto", People: `["Ann","Bo"]`},
		{Place: []byte("Nara"), People: []byte(`["Cy"]`)},
		{Place: nil, People: nil},
	})

	require.Equal(t, &captured, peeks[0].CapturedAt)
	require.Equal(t, "Kyoto", peeks[0].Place)
	require.Equal(t, []string{"Ann", "Bo"}, peeks[0].People)
	require.Nil(t, peeks[1].CapturedAt)
	require.Equal(t, "Nara", peeks[1].Place)
	require.Equal(t, []string{"Cy"}, peeks[1].People)
	require.Empty(t, peeks[2].Place)
	require.Nil(t, peeks[2].People)
}
