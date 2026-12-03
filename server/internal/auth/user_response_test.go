package auth

import (
	"encoding/json"
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// TestToUserResponseKeepsTheWireJSON pins the account answer every sign-in,
// profile, and user-list response carries, for a fully set row and a row with
// every nullable column NULL. The expected strings were captured from the
// former exported ConvertUserToResponse on the same rows.
func TestToUserResponseKeepsTheWireJSON(t *testing.T) {
	created := time.Date(2026, 3, 4, 5, 6, 7, 123456000, time.UTC)
	full := repo.User{
		UserID:             42,
		Username:           "ada",
		Password:           "hash",
		CreatedAt:          dbtypes.NewTimestamp(created),
		UpdatedAt:          dbtypes.NewTimestamp(created.Add(time.Hour)),
		IsActive:           true,
		LastLogin:          dbtypes.NewTimestamp(created.Add(2 * time.Hour)),
		DisplayName:        "  Ada Lovelace  ",
		AvatarAssetID:      uuid.NullUUID{UUID: uuid.MustParse("0b3f6c1e-8d2a-4f5b-9c7d-1e2f3a4b5c6d"), Valid: true},
		Role:               "admin",
		WebauthnUserHandle: []byte("handle"),
		AuthVersion:        3,
	}
	empty := repo.User{
		UserID:   7,
		Username: "bob",
		Role:     "unknown",
	}

	for name, tc := range map[string]struct {
		row  repo.User
		want string
	}{
		"full": {
			row:  full,
			want: `{"user_id":42,"username":"ada","display_name":"Ada Lovelace","avatar_asset_id":"0b3f6c1e-8d2a-4f5b-9c7d-1e2f3a4b5c6d","created_at":"2026-03-04T05:06:07.123456Z","updated_at":"2026-03-04T06:06:07.123456Z","is_active":true,"last_login":"2026-03-04T07:06:07.123456Z","role":"admin","permissions":["manage_users","manage_settings","view_all_assets","manage_all_assets","manage_own_profile"]}`,
		},
		"null": {
			row:  empty,
			want: `{"user_id":7,"username":"bob","display_name":"bob","created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z","is_active":false,"role":"user","permissions":["view_own_assets","manage_own_assets","manage_own_profile"]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := json.Marshal(toUserResponse(tc.row))
			require.NoError(t, err)
			require.Equal(t, tc.want, string(got))
		})
	}
}
