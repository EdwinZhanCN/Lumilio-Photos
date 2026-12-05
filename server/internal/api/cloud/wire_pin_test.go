package cloud

import (
	"encoding/json"
	"testing"
	"time"

	"server/internal/ingest/cloud"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The cloud wire JSON is pinned byte for byte: the expected strings were
// produced by the mapping from generated catalog rows (repo.CloudCredential,
// repo.CloudImportRun, repo.RepositoryCloudBinding), before ingest/cloud spoke
// its own Credential, ImportRun, and Binding types (B13m). The rows' empty
// "{}" config, invalid timestamps, and NULL last run became nil maps, zero
// times, and nil pointers; ingest/cloud's records_test pins that half.

var (
	pinCredentialID = uuid.MustParse("5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13")
	pinRunID        = uuid.MustParse("e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3")
	pinRepositoryID = uuid.MustParse("4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10")
	pinCreatedAt    = time.Date(2026, 11, 30, 9, 15, 0, 123456000, time.UTC)
)

func pinAt(offset time.Duration) *time.Time {
	at := pinCreatedAt.Add(offset)
	return &at
}

func pinFullCredential() cloud.Credential {
	return cloud.Credential{
		CredentialID: pinCredentialID, Provider: "icloud", DisplayName: "Family", MaskedIdentity: "f***y@example.com",
		Status: "connected", OwnerID: 7, PublicConfig: map[string]string{"domain": "com", "region": "eu"},
		CreatedAt: pinCreatedAt, UpdatedAt: pinCreatedAt.Add(time.Hour),
	}
}

func pinSparseCredential() cloud.Credential {
	return cloud.Credential{CredentialID: pinCredentialID, Provider: "icloud", Status: "error"}
}

func pinFailedRun() cloud.ImportRun {
	return cloud.ImportRun{
		RunID: pinRunID, RepositoryID: pinRepositoryID, CredentialID: pinCredentialID, OwnerID: 7, Provider: "icloud",
		Status: "failed", TotalSeen: 120, DownloadedCount: 80, ImportedCount: 75, SkippedCount: 40, FailedCount: 5,
		StartedAt: pinAt(time.Second), FinishedAt: pinAt(time.Minute), CreatedAt: pinCreatedAt, UpdatedAt: pinCreatedAt.Add(time.Minute),
	}
}

func pinJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}

func TestCloudCredentialDTOWireIsPinned(t *testing.T) {
	service := &cloudAccessServiceStub{}
	require.Equal(t, `{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":7,"provider":"icloud","provider_title":"iCloud","display_name":"Family","masked_identity":"f***y@example.com","status":"connected","public_config":{"domain":"com","region":"eu"},"created_at":"2026-11-30T09:15:00.123456Z","updated_at":"2026-11-30T10:15:00.123456Z"}`, pinJSON(t, toCloudCredentialDTO(pinFullCredential(), service)))
	require.Equal(t, `{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":0,"provider":"icloud","provider_title":"iCloud","display_name":"","masked_identity":"","status":"error","created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z"}`, pinJSON(t, toCloudCredentialDTO(pinSparseCredential(), service)))
	require.Equal(t, `{"credential":{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":7,"provider":"icloud","provider_title":"iCloud","display_name":"Family","masked_identity":"f***y@example.com","status":"connected","public_config":{"domain":"com","region":"eu"},"created_at":"2026-11-30T09:15:00.123456Z","updated_at":"2026-11-30T10:15:00.123456Z"},"auth_status":"connected"}`,
		pinJSON(t, CreateCloudCredentialResponse{Credential: toCloudCredentialDTO(pinFullCredential(), service), AuthStatus: "connected"}))
}

func TestCloudImportRunDTOWireIsPinned(t *testing.T) {
	require.Equal(t, `{"id":"e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3","owner_id":7,"repository_id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","credential_id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","provider":"icloud","status":"failed","total_seen":120,"downloaded_count":80,"imported_count":75,"skipped_count":40,"failed_count":5,"problem":{"type":"https://lumilio.org/problems/cloud/import-failed","instance":"urn:lumilio:problem:6986ebd7d1f0fbe22fef0bb174b27b9f","retryable":true},"started_at":"2026-11-30T09:15:01.123456Z","finished_at":"2026-11-30T09:16:00.123456Z","created_at":"2026-11-30T09:15:00.123456Z","updated_at":"2026-11-30T09:16:00.123456Z"}`, pinJSON(t, toCloudImportRunDTO(pinFailedRun())))
	queued := cloud.ImportRun{
		RunID: pinRunID, RepositoryID: pinRepositoryID, CredentialID: pinCredentialID, Provider: "icloud",
		Status: "queued", CreatedAt: pinCreatedAt,
	}
	require.Equal(t, `{"id":"e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3","owner_id":0,"repository_id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","credential_id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","provider":"icloud","status":"queued","total_seen":0,"downloaded_count":0,"imported_count":0,"skipped_count":0,"failed_count":0,"created_at":"2026-11-30T09:15:00.123456Z","updated_at":"0001-01-01T00:00:00Z"}`, pinJSON(t, toCloudImportRunDTO(queued)))
	require.Equal(t, `{"id":"e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3","owner_id":0,"repository_id":"00000000-0000-0000-0000-000000000000","credential_id":"00000000-0000-0000-0000-000000000000","provider":"","status":"interrupted","total_seen":0,"downloaded_count":0,"imported_count":0,"skipped_count":0,"failed_count":0,"problem":{"type":"https://lumilio.org/problems/cloud/import-failed","instance":"urn:lumilio:problem:6986ebd7d1f0fbe22fef0bb174b27b9f","retryable":true},"created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z"}`,
		pinJSON(t, toCloudImportRunDTO(cloud.ImportRun{RunID: pinRunID, Status: "interrupted"})))
}

func TestRepositoryCloudStatusDTOWireIsPinned(t *testing.T) {
	service := &cloudAccessServiceStub{}
	runID := pinRunID
	failed := pinFailedRun()
	bound := cloud.Binding{Provider: "icloud", OwnerID: 7, Enabled: true, RemoteScope: map[string]string{"album": "Favorites"}, LastImportRunID: &runID}
	bare := cloud.Binding{Provider: "icloud", OwnerID: 8}

	two := cloud.RepositoryCloudStatus{Sources: []cloud.RepositoryCloudSource{
		{Binding: bound, Credential: pinFullCredential(), LatestRun: &failed},
		{Binding: bare, Credential: pinSparseCredential()},
	}}
	two.Binding, two.Credential, two.LatestRun = &two.Sources[0].Binding, &two.Sources[0].Credential, two.Sources[0].LatestRun
	require.Equal(t, `{"sources":[{"provider":"icloud","owner_id":7,"enabled":true,"remote_scope":{"album":"Favorites"},"credential":{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":7,"provider":"icloud","provider_title":"iCloud","display_name":"Family","masked_identity":"f***y@example.com","status":"connected","public_config":{"domain":"com","region":"eu"},"created_at":"2026-11-30T09:15:00.123456Z","updated_at":"2026-11-30T10:15:00.123456Z"},"latest_run":{"id":"e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3","owner_id":7,"repository_id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","credential_id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","provider":"icloud","status":"failed","total_seen":120,"downloaded_count":80,"imported_count":75,"skipped_count":40,"failed_count":5,"problem":{"type":"https://lumilio.org/problems/cloud/import-failed","instance":"urn:lumilio:problem:6986ebd7d1f0fbe22fef0bb174b27b9f","retryable":true},"started_at":"2026-11-30T09:15:01.123456Z","finished_at":"2026-11-30T09:16:00.123456Z","created_at":"2026-11-30T09:15:00.123456Z","updated_at":"2026-11-30T09:16:00.123456Z"},"last_import_run_id":"e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3"},{"provider":"icloud","owner_id":8,"enabled":false,"remote_scope":null,"credential":{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":0,"provider":"icloud","provider_title":"iCloud","display_name":"","masked_identity":"","status":"error","created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z"}}],"provider":"icloud","owner_id":7,"enabled":true,"credential":{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":7,"provider":"icloud","provider_title":"iCloud","display_name":"Family","masked_identity":"f***y@example.com","status":"connected","public_config":{"domain":"com","region":"eu"},"created_at":"2026-11-30T09:15:00.123456Z","updated_at":"2026-11-30T10:15:00.123456Z"},"latest_run":{"id":"e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3","owner_id":7,"repository_id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","credential_id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","provider":"icloud","status":"failed","total_seen":120,"downloaded_count":80,"imported_count":75,"skipped_count":40,"failed_count":5,"problem":{"type":"https://lumilio.org/problems/cloud/import-failed","instance":"urn:lumilio:problem:6986ebd7d1f0fbe22fef0bb174b27b9f","retryable":true},"started_at":"2026-11-30T09:15:01.123456Z","finished_at":"2026-11-30T09:16:00.123456Z","created_at":"2026-11-30T09:15:00.123456Z","updated_at":"2026-11-30T09:16:00.123456Z"},"last_import_run_id":"e7a2b4c6-1d3f-4e58-a9b0-c2d4e6f8a1b3"}`, pinJSON(t, toRepositoryCloudStatusDTO(two, service)))

	unbound := cloud.RepositoryCloudStatus{Sources: []cloud.RepositoryCloudSource{}}
	require.Equal(t, `{"sources":[],"enabled":false}`, pinJSON(t, toRepositoryCloudStatusDTO(unbound, service)))

	one := cloud.RepositoryCloudStatus{Sources: []cloud.RepositoryCloudSource{{Binding: bare, Credential: pinSparseCredential()}}}
	one.Binding, one.Credential = &one.Sources[0].Binding, &one.Sources[0].Credential
	require.Equal(t, `{"sources":[{"provider":"icloud","owner_id":8,"enabled":false,"remote_scope":null,"credential":{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":0,"provider":"icloud","provider_title":"iCloud","display_name":"","masked_identity":"","status":"error","created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z"}}],"provider":"icloud","owner_id":8,"enabled":false,"credential":{"id":"5d1c8e2a-7b3f-4a90-9c61-0e4f2a8b7d13","owner_id":0,"provider":"icloud","provider_title":"iCloud","display_name":"","masked_identity":"","status":"error","created_at":"0001-01-01T00:00:00Z","updated_at":"0001-01-01T00:00:00Z"}}`, pinJSON(t, toRepositoryCloudStatusDTO(one, service)))
}
