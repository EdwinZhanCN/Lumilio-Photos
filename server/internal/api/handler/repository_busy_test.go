package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"server/internal/api"
	"server/internal/api/problem"
	"server/internal/storage"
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

// The upload admission mapper funnels a busy refusal through
// api.WriteProblem, which answers it with the retryable busy Problem.
func TestRepositoryBusyIsAnsweredWithTheBusyProblem(t *testing.T) {
	ctx, recorder := busyTestContext()
	if !writeUploadAdmissionError(ctx, fmt.Errorf("%w: photos", storage.ErrRepositoryBusy)) {
		t.Fatal("upload admission did not answer a busy Repository")
	}
	requireBusyProblem(t, "upload admission", recorder)
}
