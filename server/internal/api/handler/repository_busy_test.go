package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"server/internal/api"
	"server/internal/api/problem"
	"server/internal/storage"
	"server/internal/storage/recovery"
	"server/internal/storage/trash"
)

func busyTestContext() (*gin.Context, *httptest.ResponseRecorder) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	return ctx, recorder
}

func requireBusyProblem(t *testing.T, name string, recorder *httptest.ResponseRecorder) {
	t.Helper()
	var details problem.Details
	if err := json.Unmarshal(recorder.Body.Bytes(), &details); err != nil {
		t.Fatalf("%s: %d %s: %v", name, recorder.Code, recorder.Body.String(), err)
	}
	if recorder.Code != http.StatusServiceUnavailable || details.Type != problem.RepositoryBusy.Type {
		t.Fatalf("%s = %d %s, want 503 %s", name, recorder.Code, details.Type, problem.RepositoryBusy.Type)
	}
	if recorder.Header().Get("Retry-After") != api.RepositoryBusyRetryAfter {
		t.Fatalf("%s Retry-After = %q, want %q", name, recorder.Header().Get("Retry-After"), api.RepositoryBusyRetryAfter)
	}
}

// The handlers' error mappers funnel a busy refusal through api.WriteProblem,
// which answers it with the retryable busy Problem: never as an offline,
// missing, conflicting, or internal failure.
func TestRepositoryBusyIsAnsweredWithTheBusyProblem(t *testing.T) {
	busy := fmt.Errorf("open repository: %w", storage.ErrRepositoryBusy)

	ctx, recorder := busyTestContext()
	respondRepositoryResolveError(ctx, busy, "resolve")
	requireBusyProblem(t, "media resolve", recorder)

	ctx, recorder = busyTestContext()
	writeTrashProblem(ctx, &trash.Rejection{Reason: trash.ReasonRepositoryOffline, RepositoryID: uuid.New(), Cause: busy})
	requireBusyProblem(t, "Trash command", recorder)

	ctx, recorder = busyTestContext()
	writeRecoveryFailure(ctx, fmt.Errorf("%w: %w", recovery.ErrRepositoryOffline, busy))
	requireBusyProblem(t, "recovery action", recorder)

	// Without busy the answers stay what they were.
	ctx, recorder = busyTestContext()
	respondRepositoryResolveError(ctx, fmt.Errorf("open: %w", storage.ErrRepositoryOffline), "resolve")
	if recorder.Code != http.StatusConflict {
		t.Fatalf("offline media resolve = %d, want 409", recorder.Code)
	}
	ctx, recorder = busyTestContext()
	writeRecoveryFailure(ctx, recovery.ErrRepositoryOffline)
	if recorder.Code != http.StatusServiceUnavailable || recorder.Header().Get("Retry-After") != "" {
		t.Fatalf("unavailable recovery = %d Retry-After %q", recorder.Code, recorder.Header().Get("Retry-After"))
	}
	ctx, recorder = busyTestContext()
	if !writeUploadAdmissionError(ctx, fmt.Errorf("%w: photos", storage.ErrRepositoryBusy)) {
		t.Fatal("upload admission did not answer a busy Repository")
	}
	requireBusyProblem(t, "upload admission", recorder)
}

// The recovery handlers answer a busy service with the busy Problem.
func TestRepositoryRecoveryHandlerAnswersBusy(t *testing.T) {
	gin.SetMode(gin.TestMode)
	handler := NewStorageHandler(nil, nil, nil)
	handler.SetRecovery(&recoveryServiceStub{err: fmt.Errorf("%w: %w", recovery.ErrRepositoryOffline, storage.ErrRepositoryBusy)})
	ctx, recorder := recoveryTestContext(http.MethodGet, "/api/v1/storage/repositories/x/recovery", gin.Params{{Key: "id", Value: uuid.NewString()}})
	handler.GetRepositoryRecovery(ctx)
	requireBusyProblem(t, "recovery inventory", recorder)
}
