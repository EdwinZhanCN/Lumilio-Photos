package cloud

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"
	"server/internal/catalog/repo"
	"server/internal/ingest/cloud"
	"server/internal/storage"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
)

type cloudAccessServiceStub struct {
	cloud.CloudSyncService
	listAccess       cloud.CredentialAccess
	disconnectAccess cloud.CredentialAccess
	disconnectErr    error
	importErr        error
}

func (s *cloudAccessServiceStub) ListCredentials(_ context.Context, access cloud.CredentialAccess) ([]repo.CloudCredential, error) {
	s.listAccess = access
	return []repo.CloudCredential{{OwnerID: access.UserID, Provider: "icloud", DisplayName: "Mine"}}, nil
}

func (s *cloudAccessServiceStub) DisconnectCredential(_ context.Context, _ uuid.UUID, access cloud.CredentialAccess) error {
	s.disconnectAccess = access
	return s.disconnectErr
}

func (s *cloudAccessServiceStub) StartRepositoryImport(context.Context, cloud.StartRepositoryImportInput) (uuid.UUID, error) {
	return uuid.UUID{}, s.importErr
}

func (s *cloudAccessServiceStub) ProviderTitle(cloud.ProviderKind) string {
	return "iCloud"
}

// newAPI registers the cloud operations under humatest, signed in as user.
func newAPI(t *testing.T, service cloud.CloudSyncService, user *auth.UserResponse) humatest.TestAPI {
	t.Helper()
	_, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		next(huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), user)))
	})
	Register(api, service)
	return api
}

func TestListCloudCredentialsUsesOwnerScopeForRegularUser(t *testing.T) {
	serviceStub := &cloudAccessServiceStub{}
	response := newAPI(t, serviceStub, &auth.UserResponse{UserID: 7, Role: "user"}).Get("/api/v1/cloud/credentials")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if serviceStub.listAccess.UserID != 7 || serviceStub.listAccess.IsAdmin {
		t.Fatalf("access = %+v, want regular user 7", serviceStub.listAccess)
	}
}

func TestListCloudCredentialsAllowsAdministratorScope(t *testing.T) {
	serviceStub := &cloudAccessServiceStub{}
	response := newAPI(t, serviceStub, &auth.UserResponse{UserID: 1, Role: "admin"}).Get("/api/v1/cloud/credentials")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if serviceStub.listAccess.UserID != 1 || !serviceStub.listAccess.IsAdmin {
		t.Fatalf("access = %+v, want administrator 1", serviceStub.listAccess)
	}
}

func TestCloudCredentialIDOperationRejectsDifferentOwner(t *testing.T) {
	serviceStub := &cloudAccessServiceStub{disconnectErr: cloud.ErrCredentialAccessDenied}
	response := newAPI(t, serviceStub, &auth.UserResponse{UserID: 8, Role: "user"}).
		Post("/api/v1/cloud/credentials/550e8400-e29b-41d4-a716-446655440000/disconnect")
	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if serviceStub.disconnectAccess.UserID != 8 || serviceStub.disconnectAccess.IsAdmin {
		t.Fatalf("access = %+v, want regular user 8", serviceStub.disconnectAccess)
	}
}

// A Repository that cannot take an import is a 409, except one under a
// maintenance barrier, which is the retryable repository/busy Problem. The
// import body is optional, and the Repository operations are an
// administrator's only.
func TestRepositoryImportAdmission(t *testing.T) {
	admin := &auth.UserResponse{UserID: 1, Role: "admin"}
	path := "/api/v1/repositories/550e8400-e29b-41d4-a716-446655440000/cloud/import"
	for name, testCase := range map[string]struct {
		err        error
		status     int
		problem    string
		retryAfter string
	}{
		"busy":      {fmt.Errorf("%w: photos", storage.ErrRepositoryBusy), http.StatusServiceUnavailable, problem.RepositoryBusy.Type, httpx.RepositoryBusyRetryAfter},
		"read-only": {storage.ErrRepositoryReadOnly, http.StatusConflict, "about:blank", ""},
	} {
		t.Run(name, func(t *testing.T) {
			response := newAPI(t, &cloudAccessServiceStub{importErr: testCase.err}, admin).Post(path)
			var details problem.Details
			if err := json.Unmarshal(response.Body.Bytes(), &details); err != nil {
				t.Fatalf("%d %s: %v", response.Code, response.Body.String(), err)
			}
			if response.Code != testCase.status || details.Type != testCase.problem ||
				response.Header().Get("Retry-After") != testCase.retryAfter {
				t.Fatalf("import = %d %s Retry-After %q", response.Code, details.Type, response.Header().Get("Retry-After"))
			}
		})
	}

	invalid := newAPI(t, &cloudAccessServiceStub{}, admin).Post(path, map[string]any{"credential_id": "not-a-uuid"})
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid credential = %d %s", invalid.Code, invalid.Body.String())
	}
	user := newAPI(t, &cloudAccessServiceStub{}, &auth.UserResponse{UserID: 2, Role: "user"}).Post(path)
	var details problem.Details
	_ = json.Unmarshal(user.Body.Bytes(), &details)
	if user.Code != http.StatusForbidden || details.Type != problem.PermissionDenied.Type {
		t.Fatalf("non-administrator = %d %s", user.Code, details.Type)
	}
}

// The deprecated sync endpoint always refuses.
func TestDeprecatedSyncRefuses(t *testing.T) {
	response := newAPI(t, &cloudAccessServiceStub{}, &auth.UserResponse{UserID: 1, Role: "user"}).Post("/api/v1/cloud/sync")
	if response.Code != http.StatusBadRequest || response.Header().Get("Content-Type") != problem.MediaType {
		t.Fatalf("sync = %d %v", response.Code, response.Header())
	}
}
