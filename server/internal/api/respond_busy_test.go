package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"server/internal/api/problem"
	"server/internal/storage"
)

func writeForTest(t *testing.T, failure problem.Failure) (*httptest.ResponseRecorder, problem.Details) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	WriteProblem(c, failure)
	var details problem.Details
	if err := json.Unmarshal(recorder.Body.Bytes(), &details); err != nil {
		t.Fatal(err)
	}
	return recorder, details
}

// A cause that wraps a busy Repository is answered with repository/busy and
// Retry-After, whatever the handler mapped it to; the storage commands' own
// storage/busy refusal and every other cause are written as given.
func TestWriteProblemAnswersABusyRepositoryWithTheBusyProblem(t *testing.T) {
	busy := fmt.Errorf("open repository: %w", storage.ErrRepositoryBusy)
	for name, failure := range map[string]problem.Failure{
		"internal":      Internal(busy),
		"not found":     NotFound(busy),
		"conflict":      StatusProblem(http.StatusConflict, busy),
		"asset offline": problem.New(problem.AssetOffline, busy),
		"busy":          problem.New(problem.RepositoryBusy, busy),
	} {
		recorder, details := writeForTest(t, failure)
		if recorder.Code != http.StatusServiceUnavailable || details.Type != problem.RepositoryBusy.Type {
			t.Errorf("%s with a busy cause = %d %s, want 503 %s", name, recorder.Code, details.Type, problem.RepositoryBusy.Type)
		}
		if recorder.Header().Get("Retry-After") != RepositoryBusyRetryAfter {
			t.Errorf("%s Retry-After = %q", name, recorder.Header().Get("Retry-After"))
		}
	}

	recorder, details := writeForTest(t, KnownProblem(problem.StorageBusy, busy))
	if recorder.Code != http.StatusConflict || details.Type != problem.StorageBusy.Type || recorder.Header().Get("Retry-After") != "" {
		t.Fatalf("storage command busy = %d %s Retry-After %q, want it kept", recorder.Code, details.Type, recorder.Header().Get("Retry-After"))
	}
	recorder, _ = writeForTest(t, Internal(errors.New("disk failed")))
	if recorder.Code != http.StatusInternalServerError || recorder.Header().Get("Retry-After") != "" {
		t.Fatalf("a non-busy internal failure = %d Retry-After %q", recorder.Code, recorder.Header().Get("Retry-After"))
	}
}
