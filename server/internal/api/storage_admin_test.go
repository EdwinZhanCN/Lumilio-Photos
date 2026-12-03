package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	storageapi "server/internal/api/storage"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
	"github.com/gin-gonic/gin"
)

type tokenAuthenticator map[string]*auth.UserResponse

func (a tokenAuthenticator) AuthenticateAccessToken(_ context.Context, token string) (*auth.UserResponse, error) {
	if user, ok := a[token]; ok {
		return user, nil
	}
	return nil, errors.New("unknown token")
}

type targetsOnlyManager struct{ storage.RepositoryManager }

func (targetsOnlyManager) ListRepositories() ([]*repo.Repository, error) { return nil, nil }

// Through the real authentication guards, every storage operation but the
// upload targets refuses a signed-in user who is not an administrator with
// permission-denied, and a request without a session with
// session-expired; none reaches the capability (whose stub would panic).
func TestStorageOperationsRefuseANonAdministrator(t *testing.T) {
	gin.SetMode(gin.TestMode)
	guards := NewAuthGuards(tokenAuthenticator{"user": {UserID: 5, Role: "user"}})
	pass := func(c *gin.Context) { c.Next() }
	engine := gin.New()
	RegisterOperations(httpx.NewAPI(engine, httpx.Middleware{
		httpx.Initialized:    pass,
		httpx.OptionalAuth:   guards.OptionalAuthMiddleware(),
		httpx.Auth:           guards.AuthMiddleware(),
		httpx.Admin:          guards.RequireAdmin(),
		httpx.TrustedOrigin:  pass,
		httpx.AgentAvailable: pass,
	}), Operations{Storage: storageapi.Deps{Repositories: targetsOnlyManager{}}})

	spec := httpx.NewSpecAPI()
	RegisterOperations(spec, Operations{})
	checked := 0
	for path, item := range spec.OpenAPI().Paths {
		if !strings.HasPrefix(path, "/api/v1/storage/") && path != "/api/v1/setup/primary-repository/adopt" {
			continue
		}
		for method, operation := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodDelete: item.Delete,
		} {
			if operation == nil {
				continue
			}
			target := strings.NewReplacer("{id}", "x", "{operation_id}", "y", "{item}", "z").Replace(path)
			for _, session := range []struct {
				token string
				want  problem.Descriptor
			}{{"", problem.SessionExpired}, {"user", problem.PermissionDenied}} {
				request := httptest.NewRequest(method, target, strings.NewReader(`{}`))
				if session.token != "" {
					request.Header.Set("Authorization", "Bearer "+session.token)
				}
				recorder := httptest.NewRecorder()
				engine.ServeHTTP(recorder, request)
				want := session.want
				if path == "/api/v1/storage/targets" && session.token != "" {
					if recorder.Code != http.StatusOK {
						t.Errorf("%s %s as a user = %d %s, want 200", method, path, recorder.Code, recorder.Body.String())
					}
					continue
				}
				var details problem.Details
				_ = json.Unmarshal(recorder.Body.Bytes(), &details)
				if recorder.Code != want.Status || details.Type != want.Type {
					t.Errorf("%s %s with token %q = %d %s, want %d %s", method, path, session.token, recorder.Code, details.Type, want.Status, want.Type)
				}
			}
			checked++
		}
	}
	if checked != 30 {
		t.Fatalf("checked %d storage operations, want the 29 storage routes and the setup adoption", checked)
	}
}
