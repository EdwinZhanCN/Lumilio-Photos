package assetquery

import (
	"testing"

	"server/internal/assets"
	"server/internal/auth"

	"github.com/stretchr/testify/require"
)

func TestScopeToOwner_AdminEventQueryUsesCurrentOwner(t *testing.T) {
	eventID := "event-1"
	params := ScopeToOwner(assets.QueryAssetsParams{EventID: &eventID}, &auth.UserResponse{UserID: 42, Role: "admin"})

	require.NotNil(t, params.OwnerID)
	require.Equal(t, int32(42), *params.OwnerID)
}

func TestScopeToOwner_AdminLibraryQueryRemainsGlobal(t *testing.T) {
	params := ScopeToOwner(assets.QueryAssetsParams{}, &auth.UserResponse{UserID: 42, Role: "admin"})

	require.Nil(t, params.OwnerID)
}
