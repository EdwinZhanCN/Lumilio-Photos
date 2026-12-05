package sharing

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestNewShareLinkService_ReturnsSecretKeyError(t *testing.T) {
	cases := map[string]string{
		"relative path": "raw-secret-value",
		"empty path":    "",
	}
	for name, path := range cases {
		t.Run(name, func(t *testing.T) {
			var svc *shareLinkService
			var err error
			require.NotPanics(t, func() {
				svc, err = New(nil, nil, nil, path)
			})
			require.Error(t, err)
			require.Nil(t, svc)
			require.ErrorContains(t, err, "initialize share link root secret key")
		})
	}
}

func TestNewShareLinkService_ReturnsEmptySecretFileError(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "lumilio_secret_key")
	require.NoError(t, os.WriteFile(keyFile, []byte("  \n"), 0o600))

	svc, err := New(nil, nil, nil, keyFile)
	require.Nil(t, svc)
	require.ErrorContains(t, err, "secret key file is empty")
}

func TestNewShareLinkService_DerivesScopedKeyFromSecretFile(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "lumilio_secret_key")

	svc, err := New(nil, nil, nil, keyFile)
	require.NoError(t, err)
	require.Len(t, svc.hmacKey, 32)

	// The same root secret must derive the same hashing key, or every
	// existing share token would stop resolving after a restart.
	again, err := New(nil, nil, nil, keyFile)
	require.NoError(t, err)
	require.Equal(t, svc.hmacKey, again.hmacKey)
	require.Equal(t, svc.hashToken("token"), again.hashToken("token"))
}

func TestToShareLink_MapsNullableColumns(t *testing.T) {
	created := time.Date(2026, 1, 2, 3, 4, 5, 6000, time.UTC)
	revoked := created.Add(time.Hour)
	ids := dbtypes.UUIDs{uuid.New(), uuid.New()}
	description := "trip"

	link := toShareLink(repo.ShareLink{
		ShareID: uuid.New(), Title: "Trip", Description: &description, SourceKind: "album",
		AssetIds: ids, AssetCount: 2, Status: "revoked", ViewCount: 3,
		ExpiresAt: dbtypes.NewTimestamp(created.Add(24 * time.Hour)),
		CreatedAt: dbtypes.NewTimestamp(created), UpdatedAt: dbtypes.NewTimestamp(created),
		RevokedAt: dbtypes.NewTimestamp(revoked),
	})
	require.Equal(t, []uuid.UUID(ids), link.AssetIDs)
	require.Equal(t, &description, link.Description)
	require.Nil(t, link.SourceRef)
	require.Equal(t, created, link.CreatedAt)
	require.Equal(t, time.UTC, link.ExpiresAt.Location())
	require.NotNil(t, link.RevokedAt)
	require.Equal(t, revoked, *link.RevokedAt)
	require.Nil(t, link.LastViewedAt, "a NULL last_viewed_at stays nil")

	unset := toShareLink(repo.ShareLink{})
	require.True(t, unset.ExpiresAt.IsZero())
	require.Nil(t, unset.RevokedAt)
}
