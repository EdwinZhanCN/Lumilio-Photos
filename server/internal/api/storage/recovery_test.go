package storage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/recovery"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type recoveryServiceStub struct {
	inventory recovery.Inventory
	err       error
	deleted   string
	request   recovery.Request
	content   string
}

func (s *recoveryServiceStub) Inventory(context.Context, uuid.UUID) (recovery.Inventory, error) {
	return s.inventory, s.err
}

func (s *recoveryServiceStub) OpenItem(_ context.Context, _ uuid.UUID, itemID string) (io.ReadCloser, recovery.Item, error) {
	if s.err != nil {
		return nil, recovery.Item{}, s.err
	}
	for _, item := range s.inventory.Items {
		if item.ItemID == itemID {
			return io.NopCloser(strings.NewReader(s.content)), item, nil
		}
	}
	return nil, recovery.Item{}, recovery.ErrItemNotFound
}

func (s *recoveryServiceStub) DeleteItem(_ context.Context, _ uuid.UUID, itemID string, request recovery.Request) (recovery.Item, error) {
	s.request = request
	if s.err != nil {
		return recovery.Item{}, s.err
	}
	for _, item := range s.inventory.Items {
		if item.ItemID == itemID {
			if item.Disposition == storage.DispositionReassociated {
				return item, recovery.ErrItemNotDeletable
			}
			s.deleted = itemID
			item.Disposition, item.Present, item.Actions = storage.DispositionDeleted, false, nil
			return item, nil
		}
	}
	return recovery.Item{}, recovery.ErrItemNotFound
}

// The inventory projection carries receipts, items with their actions, and
// the held Trash; the export streams bytes as an attachment; refusals map to
// the shared Problems (unavailable Repository, missing item, non-deletable).
func TestRepositoryRecoveryProjectsInventoryAndMapsRefusals(t *testing.T) {
	repositoryID := uuid.New()
	now := time.Now().UTC()
	stagingID, studioID := uuid.NewString(), uuid.NewString()
	stub := &recoveryServiceStub{content: "staged bytes", inventory: recovery.Inventory{
		RepositoryID: repositoryID,
		Receipts: []recovery.ReceiptSummary{{ReceiptID: uuid.NewString(), Event: storage.RecoveryEventOpen, RecordedAt: now, Actor: "web:user:1",
			Trash: storage.RecoverySummary{Files: 2, Bytes: 10}, Logs: storage.RecoverySummary{Files: 2}}},
		Items: []recovery.Item{
			{RecoveryItem: storage.RecoveryItem{ItemID: stagingID, Class: storage.PrivateClassStaging, Path: ".lumilio/work/uploads/550e8400-e29b-41d4-a716-446655440000/a.part", Size: 12, Disposition: storage.DispositionMoved, MovedTo: ".lumilio/recovery/x/staging/incoming/a.part"}, Present: true, Actions: []string{"export", "delete"}},
			{RecoveryItem: storage.RecoveryItem{ItemID: studioID, Class: storage.PrivateClassStudio, Path: ".lumilio/user/studio/550e8400-e29b-41d4-a716-446655440001.lumilio-sidecar", Disposition: storage.DispositionReassociated, ResolvedAssetID: uuid.NewString()}, Present: true, Actions: []string{}},
		},
		TrashHeld:          recovery.TrashHeld{Count: 1, Bytes: 5},
		UnreadableReceipts: []string{},
	}}
	handler, api := newTestServer(t, Deps{Recovery: stub})
	base := "/api/v1/storage/repositories/" + repositoryID.String() + "/recovery"

	recorder := api.Get(base, asAdmin)
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	projected := decode[RepositoryRecoveryDTO](t, recorder)
	require.Equal(t, repositoryID.String(), projected.RepositoryID)
	require.Len(t, projected.Receipts, 1)
	require.Equal(t, 2, projected.Receipts[0].TrashFiles)
	require.Len(t, projected.Items, 2)
	require.Equal(t, []string{"export", "delete"}, projected.Items[0].Actions)
	require.Equal(t, "reassociated", projected.Items[1].Disposition)
	require.Equal(t, int64(1), projected.Trash.HeldCount)
	require.NotNil(t, projected.UnreadableReceipts)
	require.NotContains(t, recorder.Body.String(), `"moved_to"`)

	// The export streams the bytes as an attachment through the real handler.
	exported := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, base+"/items/"+stagingID+"/content", nil)
	request.Header.Set("Authorization", "admin 99")
	handler.ServeHTTP(exported, request)
	require.Equal(t, http.StatusOK, exported.Code, exported.Body.String())
	require.Equal(t, "staged bytes", exported.Body.String())
	require.Equal(t, "application/octet-stream", exported.Header().Get("Content-Type"))
	require.Equal(t, "attachment; filename=a.part", exported.Header().Get("Content-Disposition"))
	require.Equal(t, "nosniff", exported.Header().Get("X-Content-Type-Options"))
	require.Equal(t, "no-store", exported.Header().Get("Cache-Control"))
	require.Equal(t, "12", exported.Header().Get("Content-Length"))

	deleted := api.Delete(base+"/items/"+stagingID, asAdmin, "Idempotency-Key: decide-1")
	require.Equal(t, http.StatusOK, deleted.Code, deleted.Body.String())
	require.Equal(t, stagingID, stub.deleted)
	require.Contains(t, deleted.Body.String(), `"disposition":"deleted"`)
	require.Equal(t, recovery.Request{Actor: "web:user:99", ActorUserID: stub.request.ActorUserID, RequestID: "decide-1"}, stub.request)
	require.Equal(t, int32(99), *stub.request.ActorUserID)
	require.Empty(t, deleted.Header().Get("Idempotency-Key"), "the recovery decision does not echo its key")

	require.Equal(t, http.StatusConflict, api.Delete(base+"/items/"+studioID, asAdmin).Code, "a reassociated record is live state")
	require.Equal(t, http.StatusNotFound, api.Get(base+"/items/"+uuid.NewString()+"/content", asAdmin).Code)
	require.Equal(t, http.StatusBadRequest, api.Get(base+"/items/not-a-uuid/content", asAdmin).Code)
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/storage/repositories/not-a-uuid/recovery", asAdmin).Code)

	stub.err = recovery.ErrRepositoryOffline
	offline := api.Get(base, asAdmin)
	requireProblem(t, offline, problem.RepositoryUnavailable)
	require.Empty(t, offline.Header().Get("Retry-After"))
}

// A recovery read or decision that meets a maintenance barrier answers the
// retryable repository/busy Problem, never an offline or internal failure.
func TestRepositoryRecoveryAnswersBusyWithRetryAfter(t *testing.T) {
	repositoryID := uuid.NewString()
	busy := fmt.Errorf("%w: %w", recovery.ErrRepositoryOffline, storage.ErrRepositoryBusy)
	api := newTestAPI(t, Deps{Recovery: &recoveryServiceStub{err: busy}})
	base := "/api/v1/storage/repositories/" + repositoryID + "/recovery"
	for name, recorder := range map[string]*httptest.ResponseRecorder{
		"inventory": api.Get(base, asAdmin),
		"export":    api.Get(base+"/items/"+uuid.NewString()+"/content", asAdmin),
		"delete":    api.Delete(base+"/items/"+uuid.NewString(), asAdmin),
	} {
		requireProblem(t, recorder, problem.RepositoryBusy)
		require.Equal(t, httpx.RepositoryBusyRetryAfter, recorder.Header().Get("Retry-After"), name)
	}
}

// Detaching a Storage Location that a maintenance barrier holds is the
// retryable busy Problem with the key it ran under; one that still
// registers Repositories is a 409.
func TestDetachStorageLocationMapsBusyAndInUse(t *testing.T) {
	locationID := uuid.New()
	manager := &managerStub{locations: []repo.StorageLocation{{StorageLocationID: locationID, Kind: storagestate.StorageLocationKindExternal}}}
	api := newTestAPI(t, Deps{Repositories: manager})
	path := "/api/v1/storage/locations/" + locationID.String() + "/detach"

	done := api.Post(path, asAdmin, "Idempotency-Key: detach-1")
	require.Equal(t, http.StatusOK, done.Code, done.Body.String())
	require.Equal(t, "detach-1", done.Header().Get("Idempotency-Key"))

	manager.deleteErr = fmt.Errorf("detach: %w", storage.ErrRepositoryBusy)
	busy := api.Post(path, asAdmin, "Idempotency-Key: detach-2")
	requireProblem(t, busy, problem.RepositoryBusy)
	require.Equal(t, httpx.RepositoryBusyRetryAfter, busy.Header().Get("Retry-After"))
	require.Equal(t, "detach-2", busy.Header().Get("Idempotency-Key"))

	manager.deleteErr = storage.ErrStorageLocationInUse
	require.Equal(t, http.StatusConflict, api.Post(path, asAdmin).Code)
	require.Equal(t, http.StatusNotFound, api.Post("/api/v1/storage/locations/"+uuid.NewString()+"/detach", asAdmin).Code)
}
