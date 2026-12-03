package assetquery

import (
	"encoding/json"
	"testing"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/stretchr/testify/require"
)

func TestToAssetStatusDTOReadsTheCatalogState(t *testing.T) {
	cases := map[string]string{
		`{"state":"processing","message":"Pending processing"}`: AssetStateProcessing,
		`{"state":"completed"}`:                                 AssetStateCompleted,
		`{"state":"failed"}`:                                    AssetStateFailed,
		`{"state":"queued"}`:                                    AssetStateProcessing,
		`{}`:                                                    AssetStateProcessing,
		``:                                                      AssetStateProcessing,
	}
	for raw, want := range cases {
		require.Equal(t, want, ToAssetStatusDTO(dbtypes.JSON(raw)).State, raw)
	}
}

// The status reaches the browser as an object, not as base64 bytes.
func TestAssetDTOStatusIsAnObjectOnTheWire(t *testing.T) {
	encoded, err := json.Marshal(ToAssetDTO(repo.Asset{Status: dbtypes.JSON(`{"state":"failed"}`)}))
	require.NoError(t, err)

	var wire struct {
		Status map[string]string `json:"status"`
	}
	require.NoError(t, json.Unmarshal(encoded, &wire))
	require.Equal(t, map[string]string{"state": "failed"}, wire.Status)
}
