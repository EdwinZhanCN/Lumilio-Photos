package cloud

import (
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The row mappers keep what the transport rendered from the rows before
// B13m: an empty, invalid, or "{}" config is nil, an invalid timestamp is the
// zero time (created/updated) or nil (started/finished), and a NULL last run
// is nil. api/cloud's wire_pin_test pins the JSON of the same values.

var (
	recordCredentialID = uuid.MustParse("5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13")
	recordRunID        = uuid.MustParse("e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3")
	recordRepositoryID = uuid.MustParse("4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10")
	recordCreatedAt    = time.Date(2026, 11, 30, 9, 15, 0, 123456000, time.UTC)
)

func recordAt(offset time.Duration) dbtypes.Timestamp {
	return dbtypes.NewTimestamp(recordCreatedAt.Add(offset))
}

func TestToCredentialKeepsTheRenderedFields(t *testing.T) {
	artifactDir := "/state/icloud/x"
	require.Equal(t, Credential{
		CredentialID: recordCredentialID, Provider: "icloud", DisplayName: "Family", MaskedIdentity: "f***y@example.com",
		Status: "connected", OwnerID: 7, PublicConfig: map[string]string{"domain": "com", "region": "eu"},
		CreatedAt: recordCreatedAt, UpdatedAt: recordCreatedAt.Add(time.Hour),
	}, toCredential(repo.CloudCredential{
		CredentialID: recordCredentialID, Provider: "icloud", DisplayName: "Family", IdentityHash: "hash",
		MaskedIdentity: "f***y@example.com", Status: "connected", ArtifactDir: &artifactDir, OwnerID: 7,
		CreatedAt: recordAt(0), UpdatedAt: recordAt(time.Hour), PublicConfig: dbtypes.JSON(`{"domain":"com","region":"eu"}`),
		SecretCiphertext: []byte("secret"),
	}))
	for _, config := range []dbtypes.JSON{nil, dbtypes.JSON(`{}`), dbtypes.JSON(`not json`)} {
		require.Equal(t, Credential{CredentialID: recordCredentialID, Provider: "icloud", Status: "error"},
			toCredential(repo.CloudCredential{CredentialID: recordCredentialID, Provider: "icloud", Status: "error", PublicConfig: config}))
	}
}

func TestToImportRunKeepsTheRenderedFields(t *testing.T) {
	failure := "boom"
	started, finished := recordCreatedAt.Add(time.Second), recordCreatedAt.Add(time.Minute)
	require.Equal(t, ImportRun{
		RunID: recordRunID, RepositoryID: recordRepositoryID, CredentialID: recordCredentialID, OwnerID: 7, Provider: "icloud",
		Status: "failed", TotalSeen: 120, DownloadedCount: 80, ImportedCount: 75, SkippedCount: 40, FailedCount: 5,
		StartedAt: &started, FinishedAt: &finished, CreatedAt: recordCreatedAt, UpdatedAt: recordCreatedAt.Add(time.Minute),
	}, toImportRun(repo.CloudImportRun{
		RunID: recordRunID, RepositoryID: recordRepositoryID, CredentialID: recordCredentialID, OwnerID: 7, Provider: "icloud",
		Status: "failed", TotalSeen: 120, DownloadedCount: 80, ImportedCount: 75, SkippedCount: 40, FailedCount: 5,
		Error: &failure, StartedAt: recordAt(time.Second), FinishedAt: recordAt(time.Minute),
		CreatedAt: recordAt(0), UpdatedAt: recordAt(time.Minute),
	}))
	require.Equal(t, ImportRun{RunID: recordRunID, Status: "queued"}, toImportRun(repo.CloudImportRun{RunID: recordRunID, Status: "queued"}))
}

func TestToBindingKeepsTheRenderedFields(t *testing.T) {
	runID := recordRunID
	require.Equal(t, Binding{
		Provider: "icloud", OwnerID: 7, Enabled: true, RemoteScope: map[string]string{"album": "Favorites"}, LastImportRunID: &runID,
	}, toBinding(repo.RepositoryCloudBinding{
		RepositoryID: recordRepositoryID, CredentialID: recordCredentialID, OwnerID: 7, Provider: "icloud",
		RemoteScope: dbtypes.JSON(`{"album":"Favorites"}`), Enabled: true,
		LastImportRunID: uuid.NullUUID{UUID: recordRunID, Valid: true}, CreatedAt: recordAt(0), UpdatedAt: recordAt(0),
	}))
	require.Equal(t, Binding{Provider: "icloud", OwnerID: 8},
		toBinding(repo.RepositoryCloudBinding{OwnerID: 8, Provider: "icloud", RemoteScope: dbtypes.JSON(`{}`)}))
}
