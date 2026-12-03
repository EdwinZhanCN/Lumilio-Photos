package system

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"server/internal/api/httpx"
	"server/internal/system"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/stretchr/testify/require"
)

type backupServiceStub struct {
	dir        string
	entries    []system.BackupEntry
	restored   system.RestoreOperation
	restoreErr error
	latestErr  error
	deleteErr  error
	restarted  chan string
	// flushed is whether the 202 receipt was on the wire before the
	// restart began.
	flushed  bool
	recorder *httptest.ResponseRecorder
}

func (s *backupServiceStub) List(context.Context) ([]system.BackupEntry, error) {
	return s.entries, nil
}
func (s *backupServiceStub) TriggerNow(context.Context) error { return nil }

func (s *backupServiceStub) ResolvePath(name string) (string, error) {
	if name == "bad" {
		return "", system.ErrInvalidBackupName
	}
	return filepath.Join(s.dir, name), nil
}

func (s *backupServiceStub) Delete(context.Context, string) error { return s.deleteErr }

func (s *backupServiceStub) Restore(context.Context, string) (system.RestoreOperation, error) {
	return s.restored, s.restoreErr
}

func (s *backupServiceStub) RestartRestore(operationID string) error {
	s.flushed = s.recorder != nil && s.recorder.Flushed && s.recorder.Body.Len() > 0
	s.restarted <- operationID
	return nil
}

func (s *backupServiceStub) GetRestoreOperation(_ context.Context, id string) (system.RestoreOperation, error) {
	if id != s.restored.ID {
		return system.RestoreOperation{}, &fs.PathError{Op: "open", Path: id, Err: os.ErrNotExist}
	}
	return s.restored, nil
}

func (s *backupServiceStub) LatestRestoreOperation(context.Context) (system.RestoreOperation, error) {
	return s.restored, s.latestErr
}

func TestBackupsListDeleteAndReadRestores(t *testing.T) {
	created := time.Date(2026, 7, 11, 2, 0, 0, 0, time.UTC)
	stub := &backupServiceStub{
		entries:  []system.BackupEntry{{Name: "20260711T020000.000000Z-library.sqlite3", SizeBytes: 10, CreatedAt: created}},
		restored: system.RestoreOperation{ID: "op-1", BackupName: "b", Status: "rolled_back"},
	}
	api := newTestAPI(t, Deps{Backups: stub})

	listed := api.Get("/api/v1/settings/backups")
	require.Equal(t, http.StatusOK, listed.Code)
	var list BackupListDTO
	require.NoError(t, json.Unmarshal(listed.Body.Bytes(), &list))
	require.Len(t, list.Backups, 1)

	triggered := api.Post("/api/v1/settings/backups")
	require.Equal(t, http.StatusAccepted, triggered.Code)
	require.JSONEq(t, `{"message":"backup enqueued"}`, triggered.Body.String())

	require.Equal(t, http.StatusOK, api.Delete("/api/v1/settings/backups/x").Code)
	stub.deleteErr = fmt.Errorf("delete: %w", system.ErrInvalidBackupName)
	require.Equal(t, http.StatusBadRequest, api.Delete("/api/v1/settings/backups/x").Code)
	stub.deleteErr = errors.New("disk")
	require.Equal(t, http.StatusInternalServerError, api.Delete("/api/v1/settings/backups/x").Code)

	// A rolled-back restore names its Problem; a missing one is a 404.
	latest := api.Get("/api/v1/settings/backup-restores/latest")
	require.Equal(t, http.StatusOK, latest.Code)
	var operation RestoreOperationDTO
	require.NoError(t, json.Unmarshal(latest.Body.Bytes(), &operation))
	require.Equal(t, "op-1", operation.ID)
	require.NotNil(t, operation.Problem)
	require.Equal(t, http.StatusOK, api.Get("/api/v1/settings/backup-restores/op-1").Code)
	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/settings/backup-restores/op-2").Code)
	stub.latestErr = os.ErrNotExist
	require.Equal(t, http.StatusNotFound, api.Get("/api/v1/settings/backup-restores/latest").Code)
}

// The download is the snapshot as an attachment named as the client asked;
// a name outside the backup grammar is a 400.
func TestBackupDownloadServesTheSnapshotAsAnAttachment(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "a.sqlite3"), []byte("snapshot"), 0o600))
	handler, api := humatest.New(t, httpx.Config())
	Register(api, Deps{Backups: &backupServiceStub{dir: dir}})

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/settings/backups/a.sqlite3/download", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, "snapshot", recorder.Body.String())
	require.Equal(t, `attachment; filename="a.sqlite3"`, recorder.Header().Get("Content-Disposition"))
	require.Equal(t, http.StatusBadRequest, api.Get("/api/v1/settings/backups/bad/download").Code)

	require.Equal(t, `attachment; filename="a\"b.sqlite3"`, attachmentDisposition(`a"b.sqlite3`))
	require.Equal(t, `attachment; filename*=UTF-8''%E5%A4%87%E4%BB%BD.sqlite3`, attachmentDisposition("备份.sqlite3"))
}

// The accepted restore is flushed to the client before the runtime
// restarts into it; refusals keep their statuses.
func TestBackupRestoreFlushesTheReceiptBeforeRestarting(t *testing.T) {
	stub := &backupServiceStub{restored: system.RestoreOperation{ID: "op-1", BackupName: "a.sqlite3", Status: "staged"}, restarted: make(chan string, 1)}
	handler, api := humatest.New(t, httpx.Config())
	Register(api, Deps{Backups: stub})

	stub.recorder = httptest.NewRecorder()
	handler.ServeHTTP(stub.recorder, httptest.NewRequest(http.MethodPost, "/api/v1/settings/backups/a.sqlite3/restore", nil))
	require.Equal(t, "op-1", <-stub.restarted)
	require.True(t, stub.flushed, "the receipt reached the client before the restart")
	require.Equal(t, http.StatusAccepted, stub.recorder.Code)
	require.Equal(t, "application/json", stub.recorder.Header().Get("Content-Type"))
	var operation RestoreOperationDTO
	require.NoError(t, json.Unmarshal(stub.recorder.Body.Bytes(), &operation))
	require.Equal(t, RestoreOperationDTO{ID: "op-1", BackupName: "a.sqlite3", Status: "staged"}, operation)

	stub.restoreErr = system.ErrRestoreInProgress
	require.Equal(t, http.StatusConflict, api.Post("/api/v1/settings/backups/a.sqlite3/restore").Code)
	stub.restoreErr = fmt.Errorf("stage: %w", system.ErrInvalidBackupName)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/settings/backups/a.sqlite3/restore").Code)
	stub.restoreErr = errors.New("disk")
	require.Equal(t, http.StatusInternalServerError, api.Post("/api/v1/settings/backups/a.sqlite3/restore").Code)
}
