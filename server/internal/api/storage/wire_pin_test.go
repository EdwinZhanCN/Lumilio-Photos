package storage

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"server/internal/storage"
	"server/internal/storage/recovery"
	"server/internal/storage/repocfg"
	"server/internal/storage/scan"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// The storage wire JSON is pinned byte for byte: the expected strings were
// produced by the mapping from generated catalog rows, before storage spoke
// its own Repository, StorageLocation, and scan Run types (B13l).

var (
	pinRepositoryID = uuid.MustParse("4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10")
	pinLocationID   = uuid.MustParse("8b21e6c4-3d5a-4e7f-a1c2-6d9e0f4b7a31")
	pinScanID       = uuid.MustParse("c3d9a1b7-2e4f-4c6a-8b0d-1f5e7a9c3b52")
	pinCreatedAt    = time.Date(2026, 11, 30, 9, 15, 0, 123456000, time.UTC)
)

func pinRepository() storage.Repository {
	owner := int32(7)
	config := repocfg.NewRepositoryConfig("Archive")
	config.ID = pinRepositoryID.String()
	return storage.Repository{
		RepoID: pinRepositoryID, Name: "Archive", Path: "/Volumes/Photos/archive", Config: *config,
		Reachability: storagestate.RepositoryReachabilityActive, Activity: storagestate.RepositoryActivityPaused,
		PauseReason: "manual", DefaultOwnerID: &owner, Role: storagestate.RepoRoleRegular, StorageLocationID: pinLocationID,
	}
}

func pinJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}

func TestRepositoryDTOWireIsPinned(t *testing.T) {
	repository := pinRepository()
	require.Equal(t,
		`{"id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","name":"Archive","path":"/Volumes/Photos/archive","role":"regular","is_primary":false,"storage_location_id":"8b21e6c4-3d5a-4e7f-a1c2-6d9e0f4b7a31","reachability":"active","activity":"paused","default_owner_id":7,"storage_strategy":"date","local_settings":{"handle_duplicate_filenames":"uuid"}}`,
		pinJSON(t, toRepositoryDTO(&repository)))
	require.Equal(t, `{"id":"","name":"","path":"","role":"","is_primary":false,"storage_location_id":"","reachability":"","activity":"","storage_strategy":"","local_settings":{"handle_duplicate_filenames":""}}`, pinJSON(t, toRepositoryDTO(nil)))
}

func TestRepositoryScanRunDTOWireIsPinned(t *testing.T) {
	requestedBy := "admin"
	started, finished := pinCreatedAt.Add(time.Second), pinCreatedAt.Add(time.Minute)
	completed := scan.Run{
		ScanID: pinScanID, RepositoryID: pinRepositoryID, Trigger: scan.TriggerManual, ScopePath: "trips",
		Status: scan.StatusCompleted, RequestedBy: &requestedBy, Seen: 10, NewEntries: 2, Changed: 3, Hashed: 4,
		BytesHashed: 4096, Missing: 1, Restored: 1, Moved: 1, Deferred: 0, Errors: 0,
		CreatedAt: pinCreatedAt, StartedAt: &started, FinishedAt: &finished,
	}
	require.Equal(t,
		`{"operation_id":"c3d9a1b7-2e4f-4c6a-8b0d-1f5e7a9c3b52","repository_id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","mode":"manual","requested_by":"admin","scope_path":"trips","status":"completed","created_at":"2026-11-30T09:15:00.123456Z","started_at":"2026-11-30T09:15:01.123456Z","finished_at":"2026-11-30T09:16:00.123456Z","seen":10,"new_entries":2,"changed":3,"hashed":4,"bytes_hashed":4096,"missing":1,"restored":1,"moved":1,"deferred":0,"errors":0,"cancellation_requested":false}`,
		pinJSON(t, toRepositoryScanRunDTO(completed)))

	queued := scan.Run{
		ScanID: pinScanID, RepositoryID: pinRepositoryID, Trigger: scan.TriggerManual, Status: scan.StatusFailed,
		CancellationRequested: true, CreatedAt: pinCreatedAt,
	}
	require.Equal(t,
		`{"operation_id":"c3d9a1b7-2e4f-4c6a-8b0d-1f5e7a9c3b52","repository_id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","mode":"manual","scope_path":"","status":"failed","created_at":"2026-11-30T09:15:00.123456Z","seen":0,"new_entries":0,"changed":0,"hashed":0,"bytes_hashed":0,"missing":0,"restored":0,"moved":0,"deferred":0,"errors":0,"cancellation_requested":true,"problem":{"type":"https://lumilio.org/problems/repository/scan-failed","instance":"urn:lumilio:problem:aaa16d171fd8ad37990cb12ba24f41de","retryable":true}}`,
		pinJSON(t, toRepositoryScanRunDTO(queued)))
}

func TestStorageViewRepositoryWireIsPinned(t *testing.T) {
	repository := pinRepository()
	manager := &managerStub{repositories: []*storage.Repository{&repository}}
	deps := Deps{
		Repositories: manager,
		Counts:       countsStub{counts: recovery.Counts{Assets: 4, Missing: 1, Trash: 2, TrashBytes: 30, TrashHeldCount: 1}},
		Scans:        latestScanStub{scan: scan.Run{ScanID: pinScanID, Status: scan.StatusCompleted, Trigger: scan.TriggerManual, CreatedAt: pinCreatedAt}},
	}
	view, err := repositoryView(context.Background(), deps, repository)
	require.NoError(t, err)
	require.Equal(t,
		`{"id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","name":"Archive","role":"regular","storage_location_id":"8b21e6c4-3d5a-4e7f-a1c2-6d9e0f4b7a31","reachability":"active","write_policy":{"activity":"paused","pause_reason":"manual"},"activity":"paused","missing_count":1,"trash_count":2,"trash_bytes":30,"trash_held_count":1,"recovery_item_count":0,"asset_count":4,"verification":{"operation_id":"c3d9a1b7-2e4f-4c6a-8b0d-1f5e7a9c3b52","status":"completed","mode":"manual"},"actions":["verify","rename"],"unavailable_actions":[{"action":"detach","blockers":["repository_busy"],"alternatives":["wait_for_idle"]},{"action":"reconnect","blockers":["original_available","repository_busy"],"alternatives":["wait_for_idle"]}]}`,
		pinJSON(t, view))
}

func TestStorageTargetsWireIsPinned(t *testing.T) {
	repository := pinRepository()
	offline := storage.Repository{
		RepoID: pinScanID, Name: "Primary", Role: storagestate.RepoRolePrimary, StorageLocationID: pinLocationID,
		Reachability: storagestate.RepositoryReachabilityOffline, Activity: storagestate.RepositoryActivityIdle,
	}
	api := newTestAPI(t, Deps{Repositories: &managerStub{repositories: []*storage.Repository{&repository, &offline}}})
	recorder := api.Get("/api/v1/storage/targets", asUser)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t,
		`{"targets":[{"id":"4a7f0d32-6c1e-4f53-9b0e-2f7d1c9a5e10","name":"Archive","role":"regular","read":{"allowed":true,"reasons":[]},"upload":{"allowed":false,"reasons":["paused"]}},{"id":"c3d9a1b7-2e4f-4c6a-8b0d-1f5e7a9c3b52","name":"Primary","role":"primary","read":{"allowed":false,"reasons":["offline"]},"upload":{"allowed":false,"reasons":["offline"]}}]}`+"\n",
		recorder.Body.String())
}
