package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/hostfs"
	"server/internal/storage/recovery"
	"server/internal/storage/scan"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestStorageTargetsJSONOmitsSensitiveFields(t *testing.T) {
	manager := &managerStub{repositories: []*repo.Repository{{
		RepoID: uuid.MustParse("550e8400-e29b-41d4-a716-446655440000"), Name: "Family Photos", Path: "/secret/path/primary",
		Role: storagestate.RepoRolePrimary, StorageLocationID: uuid.MustParse("660e8400-e29b-41d4-a716-446655440001"),
		Reachability: storagestate.RepositoryReachabilityActive, Activity: storagestate.RepositoryActivityIdle,
	}}}
	api := newTestAPI(t, Deps{Repositories: manager})

	recorder := api.Get("/api/v1/storage/targets", asUser)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	for _, forbidden := range []string{`"path"`, `"location_id"`, `"storage_location_id"`, `"capacity"`, `"verification"`, `"is_primary"`, "/secret/"} {
		require.NotContains(t, recorder.Body.String(), forbidden)
	}
	response := decode[StorageTargetsResponseDTO](t, recorder)
	require.Len(t, response.Targets, 1)
	require.Equal(t, "primary", response.Targets[0].Role)
	require.True(t, response.Targets[0].Read.Allowed)
	require.NotNil(t, response.Targets[0].Read.Reasons, "unrestricted reasons are an empty array")
	require.NotNil(t, response.Targets[0].Upload.Reasons)
}

type countsStub struct{ counts recovery.Counts }

func (s countsStub) Counts(context.Context, uuid.UUID) (recovery.Counts, error) {
	return s.counts, nil
}

type latestScanStub struct {
	ScanService
	scan repo.RepositoryScan
}

func (s latestScanStub) GetLatestScan(context.Context, string) (repo.RepositoryScan, error) {
	return s.scan, nil
}

// The storage view carries the kind-aware Location commands next to the row
// commands: the Default Storage Location is protected on both, a positively
// unavailable external Location offers Reconnect and withholds Detach while it
// still registers Repositories, and an online external one offers neither
// reason to reconnect. Each Repository row carries its catalog counts and its
// latest verification.
func TestStorageViewProjectsActionsCountsAndVerification(t *testing.T) {
	defaultID, movedID, onlineID := uuid.New(), uuid.New(), uuid.New()
	repositoryID, scanID := uuid.New(), uuid.New()
	manager := &managerStub{
		locations: []repo.StorageLocation{
			{StorageLocationID: defaultID, Name: "Default", Kind: storagestate.StorageLocationKindDefault, Status: storagestate.StorageLocationStatusActive},
			{StorageLocationID: movedID, Name: "Moved", Kind: storagestate.StorageLocationKindExternal, Status: storagestate.StorageLocationStatusActive},
			{StorageLocationID: onlineID, Name: "Online", Kind: storagestate.StorageLocationKindExternal, Status: storagestate.StorageLocationStatusActive},
		},
		original: map[uuid.UUID]storage.OriginalIdentityState{defaultID: storage.OriginalOnline, movedID: storage.OriginalAbsent, onlineID: storage.OriginalOnline},
		children: map[uuid.UUID]int64{defaultID: 1, movedID: 2},
		repositories: []*repo.Repository{{
			RepoID: repositoryID, Name: "Archive", Path: t.TempDir(), Role: storagestate.RepoRoleRegular, StorageLocationID: defaultID,
			Reachability: storagestate.RepositoryReachabilityActive, Activity: storagestate.RepositoryActivityIdle,
		}},
	}
	api := newTestAPI(t, Deps{
		Repositories: manager,
		Counts:       countsStub{counts: recovery.Counts{Assets: 4, Missing: 1, Trash: 2, TrashBytes: 30, TrashHeldCount: 1}},
		Scans:        latestScanStub{scan: repo.RepositoryScan{ScanID: scanID, Status: scan.StatusCompleted, Trigger: scan.TriggerManual}},
	})

	recorder := api.Get("/api/v1/storage/view", asAdmin)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	response := decode[StorageViewResponseDTO](t, recorder)
	require.Len(t, response.StorageLocations, 3)
	byID := map[string]StorageLocationViewDTO{}
	for _, location := range response.StorageLocations {
		byID[location.ID] = location
	}

	defaultView := byID[defaultID.String()]
	require.Equal(t, []string{}, defaultView.Actions)
	require.Len(t, defaultView.UnavailableActions, 2)
	for _, blocked := range defaultView.UnavailableActions {
		require.Contains(t, blocked.Blockers, "default_protected", blocked.Action)
		require.Contains(t, blocked.Alternatives, "default_configuration", blocked.Action)
	}
	movedView := byID[movedID.String()]
	require.Equal(t, []string{"reconnect"}, movedView.Actions)
	require.Equal(t, "detach", movedView.UnavailableActions[0].Action)
	require.Equal(t, []string{"registered_repositories"}, movedView.UnavailableActions[0].Blockers)
	require.False(t, movedView.CanRemove)
	onlineView := byID[onlineID.String()]
	require.Equal(t, []string{"detach"}, onlineView.Actions)
	require.Equal(t, []string{"original_available"}, onlineView.UnavailableActions[0].Blockers)
	require.True(t, onlineView.CanRemove)

	require.Len(t, response.Repositories, 1)
	row := response.Repositories[0]
	require.Equal(t, []string{"verify", "rename", "detach"}, row.Actions)
	require.Equal(t, "reconnect", row.UnavailableActions[0].Action)
	require.NotNil(t, row.AssetCount)
	require.Equal(t, int64(4), *row.AssetCount)
	require.Equal(t, [4]int64{1, 2, 30, 1}, [4]int64{row.MissingCount, row.TrashCount, row.TrashBytes, row.TrashHeldCount})
	require.Equal(t, &StorageRepositoryVerificationSummaryDTO{OperationID: scanID.String(), Status: scan.StatusCompleted, Mode: scan.TriggerManual}, row.Verification)
	require.NotNil(t, row.CapacityGroupID)

	// Without the catalog counts the view still answers, with no Asset count.
	bare := newTestAPI(t, Deps{Repositories: manager})
	response = decode[StorageViewResponseDTO](t, bare.Get("/api/v1/storage/view", asAdmin))
	require.Nil(t, response.Repositories[0].AssetCount)
	require.Nil(t, response.Repositories[0].Verification)
}

type scanServiceStub struct {
	ScanService
	cancelled                 repo.RepositoryScan
	repositoryID, operationID string
	limit, offset             int32
}

func (s *scanServiceStub) CancelScan(_ context.Context, repositoryID, operationID string) (repo.RepositoryScan, error) {
	s.repositoryID, s.operationID = repositoryID, operationID
	return s.cancelled, nil
}

func (s *scanServiceStub) ListScans(_ context.Context, _ string, limit, offset int32) ([]repo.RepositoryScan, error) {
	s.limit, s.offset = limit, offset
	return nil, nil
}

func (s *scanServiceStub) GetLatestScan(context.Context, string) (repo.RepositoryScan, error) {
	return repo.RepositoryScan{}, sql.ErrNoRows
}

func TestCancelRepositoryScanReturnsDurableCancellationState(t *testing.T) {
	repositoryID := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	operationID := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	stub := &scanServiceStub{cancelled: repo.RepositoryScan{
		ScanID: operationID, RepositoryID: repositoryID, Trigger: scan.TriggerManual, Status: scan.StatusWalking,
		CancellationRequested: 1, CreatedAt: dbtypes.NewTimestamp(time.Now().UTC()),
	}}
	api := newTestAPI(t, Deps{Scans: stub})

	recorder := api.Post("/api/v1/storage/repositories/"+repositoryID.String()+"/verifications/"+operationID.String()+"/cancel", asAdmin)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, repositoryID.String(), stub.repositoryID)
	require.Equal(t, operationID.String(), stub.operationID)
	response := decode[RepositoryScanRunDTO](t, recorder)
	require.Equal(t, operationID.String(), response.OperationID)
	require.True(t, response.CancellationRequested)

	// The latest scan is a literal path, not an operation ID; none is a 404.
	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/storage/repositories/"+repositoryID.String()+"/verifications/latest", asAdmin).Code)

	// The page defaults to the scanner's own; out-of-range values reach its clamp.
	require.Equal(t, http.StatusOK, api.Get("/api/v1/storage/repositories/"+repositoryID.String()+"/verifications", asAdmin).Code)
	require.Equal(t, [2]int32{20, 0}, [2]int32{stub.limit, stub.offset})
	require.Equal(t, http.StatusOK, api.Get("/api/v1/storage/repositories/"+repositoryID.String()+"/verifications?limit=500&offset=-3", asAdmin).Code)
	require.Equal(t, [2]int32{500, -3}, [2]int32{stub.limit, stub.offset})
}

func TestStorageDiagnosticsCarriesStorageEntitySemantics(t *testing.T) {
	storageLocationID, repositoryID := uuid.New(), uuid.New()
	manager := &managerStub{
		locations: []repo.StorageLocation{{
			StorageLocationID: storageLocationID, Name: "legacy default name", Path: t.TempDir(),
			Kind: storagestate.StorageLocationKindDefault, Status: storagestate.StorageLocationStatusActive,
		}},
		repositories: []*repo.Repository{{
			RepoID: repositoryID, StorageLocationID: storageLocationID, Name: "legacy primary name", Path: t.TempDir(),
			Role: storagestate.RepoRolePrimary, Reachability: storagestate.RepositoryReachabilityActive,
		}},
	}
	api := newTestAPI(t, Deps{Repositories: manager})
	response := decode[StorageDiagnosticsResponseDTO](t, api.Get("/api/v1/storage/diagnostics", asAdmin))
	require.Len(t, response.Items, 2)
	require.Equal(t, [2]string{"default", ""}, [2]string{response.Items[0].Kind, response.Items[0].Role})
	require.Equal(t, [2]string{"", "primary"}, [2]string{response.Items[1].Kind, response.Items[1].Role})
	require.Equal(t, storageLocationID.String(), response.Items[1].ParentTargetID)

	// The support bundle is the same facts as an attachment, every path redacted.
	manager.audit = []storage.LifecycleAuditEvent{{EventID: "e1", OldPath: "/Volumes/Private/Old", Details: []byte(`{"path":"/Volumes/Private/x"}`)}}
	bundle := api.Get("/api/v1/storage/support-bundle", asAdmin)
	require.Equal(t, http.StatusOK, bundle.Code, bundle.Body.String())
	require.Equal(t, `attachment; filename="lumilio-storage-support.json"`, bundle.Header().Get("Content-Disposition"))
	require.NotContains(t, bundle.Body.String(), "Private")
	require.NotContains(t, bundle.Body.String(), manager.locations[0].Path)
	require.Equal(t, int64(200), manager.auditFilter.Limit)
	payload := decode[StorageSupportBundleDTO](t, bundle)
	require.True(t, payload.PathsRedacted)
	require.Len(t, payload.AuditEvents, 1)

	// The audit page passes its filter on; the journal owns the clamp.
	audit := api.Get("/api/v1/storage/audit?limit=500&offset=2&target_type=repository&target_id=r1", asAdmin)
	require.Equal(t, http.StatusOK, audit.Code, audit.Body.String())
	require.Equal(t, storage.LifecycleAuditFilter{TargetType: "repository", TargetID: "r1", Limit: 500, Offset: 2}, manager.auditFilter)
	require.Contains(t, audit.Body.String(), "/Volumes/Private/Old", "the administrator's own audit view is not redacted")
	api.Get("/api/v1/storage/audit", asAdmin)
	require.Equal(t, storage.LifecycleAuditFilter{Limit: 100}, manager.auditFilter)
}

func TestStorageSupportBundleRedactionIsStableAndCoversEmbeddedPaths(t *testing.T) {
	path := "/Volumes/Private Family Disk/Photos"
	redacted := redactSupportPath(path)
	require.True(t, strings.HasPrefix(redacted, "<redacted:"))
	require.NotContains(t, redacted, "Private")
	require.Equal(t, redacted, redactSupportPath(path), "redaction is stable")

	item := storageDiagnosticDTO("repository", "repository-id", "storage-location-id", "Family Archive", t.TempDir(), "active", "repository-id",
		hostfs.PathInfo{CapacityKnown: true, TotalBytes: 100 << 30, AvailableBytes: 20 << 30}, false)
	require.Equal(t, uint64(5<<30), item.SafetyMarginBytes)
	require.Equal(t, uint64(15<<30), item.WritableBudgetBytes)

	details := json.RawMessage(`{"error":"open /Volumes/Private Family Disk/Photos/image.jpg: permission denied","nested":{"path":"C:\\Users\\Alice\\Pictures"},"safe":"offline"}`)
	text := string(redactSupportDetails(details, true))
	for _, secret := range []string{"Private Family Disk", "Alice", "/Volumes/", `C:\\Users`} {
		require.NotContains(t, text, secret)
	}
	require.Contains(t, text, `"safe":"offline"`)
	require.Contains(t, text, "redacted:")

	for name, tc := range map[string]struct{ value, secret string }{
		"parenthesized POSIX": {"open(/Volumes/Family Photos/private.jpg): denied", "Family Photos"},
		"file URI":            {"source=file:///Users/Alice/Pictures/private.jpg, retrying", "Alice"},
		"network URI":         {"source=smb://nas01/family-share/private.jpg", "family-share"},
		"UNC":                 {`source=(\\\\nas01\\family-share\\private.jpg); denied`, "family-share"},
		"Windows drive":       {`path=C:\\Users\\Alice\\Pictures\\private.jpg; denied`, "Alice"},
		"punctuation":         {`failed:[/srv/private-family/image.jpg], denied`, "private-family"},
	} {
		value, ok := redactSupportValue(tc.value).(string)
		require.True(t, ok, name)
		require.NotContains(t, value, tc.secret, name)
		require.True(t, strings.HasPrefix(value, "<redacted:"), name)
	}
}
