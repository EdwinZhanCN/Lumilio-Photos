package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"
	"server/internal/storage"
	"server/internal/storage/storagestate"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

// newTestAPI registers the storage operations on a test API whose
// Authorization header names the signed-in user as "<role> <id>".
func newTestAPI(t *testing.T, deps Deps) humatest.TestAPI {
	t.Helper()
	_, api := newTestServer(t, deps)
	return api
}

// newTestServer is newTestAPI with its handler, for a streamed response the
// test reads as the client does.
func newTestServer(t *testing.T, deps Deps) (http.Handler, humatest.TestAPI) {
	t.Helper()
	handler, api := humatest.New(t, httpx.Config())
	api.UseMiddleware(func(ctx huma.Context, next func(huma.Context)) {
		if role, id, ok := strings.Cut(ctx.Header("Authorization"), " "); ok {
			userID, _ := strconv.Atoi(id)
			ctx = huma.WithContext(ctx, httpx.WithPrincipal(ctx.Context(), &auth.UserResponse{UserID: userID, Role: role}))
		}
		next(ctx)
	})
	Register(api, deps)
	return handler, api
}

const (
	asAdmin = "Authorization: admin 99"
	asUser  = "Authorization: user 5"
)

// jsonBody is a raw JSON request body.
func jsonBody(body string) io.Reader { return strings.NewReader(body) }

func decode[T any](t *testing.T, recorder *httptest.ResponseRecorder) T {
	t.Helper()
	var value T
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &value), recorder.Body.String())
	return value
}

func requireProblem(t *testing.T, recorder *httptest.ResponseRecorder, want problem.Descriptor) {
	t.Helper()
	details := decode[problem.Details](t, recorder)
	require.Equal(t, want.Status, recorder.Code, recorder.Body.String())
	require.Equal(t, want.Type, details.Type, recorder.Body.String())
}

// managerStub answers the storage commands the operations call; a test sets
// the facts and refusals it needs.
type managerStub struct {
	storage.RepositoryManager

	hostOwnerID     *int32
	createdSpec     storage.CreateRepositorySpec
	createCalled    bool
	createErr       error
	assessment      *storage.CreateTargetAssessment
	assessErr       error
	assessedRequest storage.AssessCreateTargetRequest

	repository *storage.Repository
	renameErr  error
	removeErr  error
	receipt    storage.LifecycleReceipt
	removed    []string

	repositories []*storage.Repository
	locations    []storage.StorageLocation
	original     map[uuid.UUID]storage.OriginalIdentityState
	children     map[uuid.UUID]int64
	locationErr  error
	deleteErr    error

	adoptSpec   storage.AdoptPrimarySpec
	adoptResult *storage.AdoptPrimaryResult
	adoptErr    error

	openErr error

	hostAction    storage.HostAction
	hostActionErr error
	resolveErr    error
	resolveCalled bool
	resolution    string
	acknowledged  []string
	cancelCalled  bool
	createdAction storage.CreateHostActionInput

	audit       []storage.LifecycleAuditEvent
	auditFilter storage.LifecycleAuditFilter
}

func (s *managerStub) HostOwnerID(context.Context) (*int32, error) { return s.hostOwnerID, nil }

func (s *managerStub) CreateRepository(_ context.Context, spec storage.CreateRepositorySpec) (*storage.CreateRepositoryResult, error) {
	s.createCalled = true
	s.createdSpec = spec
	if s.createErr != nil {
		return nil, s.createErr
	}
	return &storage.CreateRepositoryResult{Repository: &storage.Repository{
		RepoID: uuid.MustParse("7e32cc57-bfe0-42b2-943b-d43e0510e0bd"), Name: spec.Name, Role: spec.Role,
		Reachability: storagestate.RepositoryReachabilityActive, Activity: storagestate.RepositoryActivityIdle, DefaultOwnerID: spec.OwnerID,
	}}, nil
}

func (s *managerStub) AssessCreateTarget(_ context.Context, request storage.AssessCreateTargetRequest) (*storage.CreateTargetAssessment, error) {
	s.assessedRequest = request
	if s.assessErr != nil {
		return nil, s.assessErr
	}
	if s.assessment != nil {
		return s.assessment, nil
	}
	return &storage.CreateTargetAssessment{
		Intent: request.Intent, DirectoryName: request.DirectoryName, Path: "/Volumes/Backup/" + request.DirectoryName,
		StorageLocationID: uuid.MustParse("6b767057-d6f1-465c-b816-d1229f622a20"), StorageLocationKind: storagestate.StorageLocationKindExternal,
		Risks: []storage.StorageRisk{storage.RiskRemovable, storage.RiskNonDefault}, Token: "v1.review",
	}, nil
}

func (s *managerStub) GetRepository(string) (*storage.Repository, error) {
	if s.repository == nil {
		return nil, sql.ErrNoRows
	}
	return s.repository, nil
}

func (s *managerStub) RenameRepository(_ context.Context, _, name string, _ ...storage.LifecycleRequest) (*storage.RepositoryRenameResult, error) {
	if s.renameErr != nil {
		return nil, s.renameErr
	}
	renamed := *s.repository
	renamed.Name = name
	return &storage.RepositoryRenameResult{Repository: renamed, Receipt: s.receipt}, nil
}

func (s *managerStub) RemoveRepository(_ context.Context, id string, _ ...storage.LifecycleRequest) (storage.LifecycleReceipt, error) {
	s.removed = append(s.removed, id)
	if s.removeErr != nil {
		return storage.LifecycleReceipt{}, s.removeErr
	}
	return s.receipt, nil
}

func (s *managerStub) ListRepositories() ([]*storage.Repository, error) { return s.repositories, nil }

func (s *managerStub) ListStorageLocations(context.Context) ([]storage.StorageLocation, error) {
	return s.locations, nil
}

func (s *managerStub) GetStorageLocation(_ context.Context, id string) (*storage.StorageLocation, error) {
	if s.locationErr != nil {
		return nil, s.locationErr
	}
	for index := range s.locations {
		if s.locations[index].StorageLocationID.String() == id {
			return &s.locations[index], nil
		}
	}
	return nil, sql.ErrNoRows
}

func (s *managerStub) DeleteStorageLocation(context.Context, string, ...storage.LifecycleRequest) error {
	return s.deleteErr
}

func (s *managerStub) PreviewStorageLocationRemoval(_ context.Context, id string) (storage.StorageLocationRemovalImpact, error) {
	parsed := uuid.MustParse(id)
	impact := storage.StorageLocationRemovalImpact{StorageLocationID: id, RepositoryCount: s.children[parsed], FilesPreserved: true}
	impact.CanRemove = impact.RepositoryCount == 0
	return impact, nil
}

func (s *managerStub) StorageLocationActionPolicyFor(_ context.Context, storageLocation storage.StorageLocation) (storage.StorageLocationActionPolicy, error) {
	return storage.DeriveStorageLocationActions(storage.StorageLocationActionFacts{
		Kind: storageLocation.Kind, Status: storageLocation.Status,
		RepositoryCount: s.children[storageLocation.StorageLocationID],
		Original:        s.original[storageLocation.StorageLocationID],
	}), nil
}

func (s *managerStub) RepositoryActionPolicyFor(_ context.Context, repository storage.Repository) (storage.RepositoryActionPolicy, error) {
	return storage.DeriveRepositoryActions(storage.RepositoryActionFacts{
		Role: repository.Role, Reachability: repository.Reachability, Activity: repository.Activity,
	}), nil
}

func (s *managerStub) AdoptPrimaryRepository(_ context.Context, spec storage.AdoptPrimarySpec) (*storage.AdoptPrimaryResult, error) {
	s.adoptSpec = spec
	if s.adoptErr != nil {
		return nil, s.adoptErr
	}
	return s.adoptResult, nil
}

func (s *managerStub) OpenDefaultRepositoryCandidate(_ context.Context, directoryName string, _ *int32, _ storage.LifecycleRequest) (*storage.Repository, error) {
	if s.openErr != nil {
		return nil, s.openErr
	}
	return &storage.Repository{RepoID: uuid.New(), Name: directoryName, Role: storagestate.RepoRoleRegular}, nil
}

func (s *managerStub) CreateHostAction(_ context.Context, input storage.CreateHostActionInput) (storage.HostAction, error) {
	s.createdAction = input
	return s.hostAction, s.hostActionErr
}

func (s *managerStub) GetHostAction(context.Context, string) (storage.HostAction, error) {
	return s.hostAction, s.hostActionErr
}

func (s *managerStub) ResolveHostAction(_ context.Context, _ string, resolution string, acknowledgedRisks []string) (storage.HostAction, error) {
	s.resolveCalled = true
	s.resolution = resolution
	s.acknowledged = acknowledgedRisks
	if s.resolveErr != nil {
		return storage.HostAction{}, s.resolveErr
	}
	return s.hostAction, nil
}

func (s *managerStub) CancelHostAction(context.Context, string) (storage.HostAction, error) {
	s.cancelCalled = true
	return s.hostAction, nil
}

func (s *managerStub) ListLifecycleAudit(_ context.Context, filter storage.LifecycleAuditFilter) ([]storage.LifecycleAuditEvent, error) {
	s.auditFilter = filter
	return s.audit, nil
}

// Only the upload targets reach a signed-in user; every other storage
// operation answers a non-administrator with permission-denied before it
// calls the capability, and a request without a session with
// authentication-required.
func TestStorageOperationsAreAdministratorOnlyExceptTheTargets(t *testing.T) {
	_, api := humatest.New(t, httpx.Config())
	Register(api, Deps{})
	for path, item := range api.OpenAPI().Paths {
		for method, operation := range map[string]*huma.Operation{
			http.MethodGet: item.Get, http.MethodPost: item.Post, http.MethodDelete: item.Delete,
		} {
			if operation == nil {
				continue
			}
			guards := httpx.Guards(operation)
			require.Contains(t, guards, httpx.Auth, "%s %s", method, path)
			switch {
			case path == "/api/v1/storage/targets":
				require.Equal(t, []httpx.Guard{httpx.Auth, httpx.Initialized}, guards)
			case path == "/api/v1/setup/primary-repository":
				require.Equal(t, []httpx.Guard{httpx.Auth}, guards)
			case path == "/api/v1/setup/primary-repository/adopt":
				require.Equal(t, []httpx.Guard{httpx.Auth, httpx.Admin}, guards)
			case path == "/api/v1/storage/repositories" || path == "/api/v1/storage/assessments":
				require.Equal(t, []httpx.Guard{httpx.Auth, httpx.Admin}, guards, "%s %s", method, path)
			default:
				require.True(t, strings.HasPrefix(path, "/api/v1/storage/"), path)
				require.Equal(t, []httpx.Guard{httpx.Auth, httpx.Admin, httpx.Initialized}, guards, "%s %s", method, path)
			}
		}
	}
}
