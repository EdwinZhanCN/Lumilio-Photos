package assetmeta

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPhotoSpecificMetadataOmitsMissingFieldsAndKeepsZeroExposureCompensation(t *testing.T) {
	zero := float32(0)
	encoded, err := json.Marshal(PhotoSpecificMetadata{
		CameraModel:          "NIKON Z fc",
		ExposureCompensation: &zero,
	})
	require.NoError(t, err)
	require.JSONEq(t, `{"camera_model":"NIKON Z fc","exposure_compensation":0}`, string(encoded))
}

func TestSpecificMetadataStoresValidJSONAsText(t *testing.T) {
	stored, err := SpecificMetadata(`{"camera_make":"Nikon"}`).Value()
	require.NoError(t, err)
	require.Equal(t, `{"camera_make":"Nikon"}`, stored)

	var scanned SpecificMetadata
	require.NoError(t, scanned.Scan([]byte(`{"codec":"h264"}`)))
	require.JSONEq(t, `{"codec":"h264"}`, string(scanned))
	require.NoError(t, scanned.Scan(nil))
	require.Nil(t, scanned)

	require.Error(t, scanned.Scan("{not json"))
	require.Error(t, scanned.Scan(42))
	_, err = SpecificMetadata(`{not json`).Value()
	require.Error(t, err)
	stored, err = SpecificMetadata(nil).Value()
	require.NoError(t, err)
	require.Nil(t, stored)
}
