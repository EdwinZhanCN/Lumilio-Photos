package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"server/internal/api/problem"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestCreateRepositoryUsesHostOwnerNotActingAdmin(t *testing.T) {
	hostOwnerID := int32(1)
	manager := &managerStub{hostOwnerID: &hostOwnerID}
	api := newTestAPI(t, Deps{Repositories: manager})

	recorder := api.Post("/api/v1/storage/repositories", asAdmin, "Idempotency-Key: create-1",
		jsonBody(`{"name":"Family Media","directory_name":"family-media"}`))

	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "create-1", recorder.Header().Get("Idempotency-Key"))
	spec := manager.createdSpec
	require.NotNil(t, spec.OwnerID)
	require.Equal(t, hostOwnerID, *spec.OwnerID, "the Repository belongs to the Host Owner")
	require.Equal(t, "Family Media", spec.Name)
	require.Equal(t, "family-media", spec.DirectoryName)
	require.Equal(t, "create-1", spec.RequestID)
	require.NotNil(t, spec.ActorUserID)
	require.Equal(t, int32(99), *spec.ActorUserID)
	require.Equal(t, "web:user:99", spec.Actor)
	require.NotEmpty(t, spec.HostInstanceID)

	// Without a Host Owner yet, the acting administrator owns it.
	manager.hostOwnerID = nil
	require.Equal(t, http.StatusOK, api.Post("/api/v1/storage/repositories", asAdmin,
		jsonBody(`{"name":"Family Media","directory_name":"family-media"}`)).Code)
	require.Equal(t, int32(99), *manager.createdSpec.OwnerID)
	require.NotEmpty(t, manager.createdSpec.RequestID, "a request without a key runs under a fresh one")
}

// Invalid input never reaches the capability: a bad name, a missing
// storage folder, the primary role, and values outside the documented
// role and strategy vocabularies.
func TestCreateRepositoryRejectsInvalidRequestsBeforeTheManager(t *testing.T) {
	hostOwnerID := int32(1)
	for name, body := range map[string]string{
		"invalid name":        `{"name":" Family","directory_name":"family"}`,
		"missing name":        `{"directory_name":"family"}`,
		"missing folder":      `{"name":"Family Media"}`,
		"primary role":        `{"name":"Family Media","directory_name":"family","role":"primary"}`,
		"unknown role":        `{"name":"Family Media","directory_name":"family","role":"archive"}`,
		"unknown strategy":    `{"name":"Family Media","directory_name":"family","storage_strategy":"random"}`,
		"malformed json body": `{"name":`,
	} {
		manager := &managerStub{hostOwnerID: &hostOwnerID}
		api := newTestAPI(t, Deps{Repositories: manager})
		recorder := api.Post("/api/v1/storage/repositories", asAdmin, jsonBody(body))
		require.Equal(t, http.StatusBadRequest, recorder.Code, "%s: %s", name, recorder.Body.String())
		require.False(t, manager.createCalled, name)
	}
	// An empty optional value is still accepted.
	manager := &managerStub{hostOwnerID: &hostOwnerID}
	api := newTestAPI(t, Deps{Repositories: manager})
	require.Equal(t, http.StatusOK, api.Post("/api/v1/storage/repositories", asAdmin,
		jsonBody(`{"name":"Family Media","directory_name":"family","role":"","storage_strategy":""}`)).Code)
}

func TestCreateRepositoryReturnsRecoveryFactsAsStructuredConflicts(t *testing.T) {
	hostOwnerID := int32(1)
	for _, tc := range []struct {
		err          error
		conflictType string
		actions      []string
	}{
		{&storage.ExistingRepositoryFoundError{RepositoryID: "7e32cc57-bfe0-42b2-943b-d43e0510e0bd", RequestedPath: "/storage/family-media"}, "existing_repository_found", []string{"open"}},
		{&storage.RepositoryMarkerInvalidError{RequestedPath: "/storage/family-media", Cause: errors.New("invalid marker")}, "repository_marker_invalid", []string{"diagnose"}},
		{&storage.RepositoryConflictError{RepositoryID: "7e32cc57-bfe0-42b2-943b-d43e0510e0bd", RegisteredPath: "/storage/registered", RequestedPath: "/storage/family-media", Actions: []string{"relocate", "copy"}}, "repository_identity", []string{"relocate", "copy"}},
		{storage.ErrRepositoryDirectoryConflict, "repository_directory_conflict", nil},
	} {
		manager := &managerStub{hostOwnerID: &hostOwnerID, createErr: tc.err}
		api := newTestAPI(t, Deps{Repositories: manager})
		recorder := api.Post("/api/v1/storage/repositories", asAdmin, "Idempotency-Key: create-2",
			jsonBody(`{"name":"Family Media","directory_name":"family-media"}`))
		require.Equal(t, http.StatusConflict, recorder.Code, recorder.Body.String())
		require.Equal(t, "create-2", recorder.Header().Get("Idempotency-Key"), "a refusal carries the key it ran under")
		response := decode[problem.RepositoryConflictDetails](t, recorder)
		require.Equal(t, tc.conflictType, response.ConflictType)
		require.Equal(t, tc.actions, response.Actions)
		require.NotContains(t, recorder.Body.String(), "/storage/", "no host path in the public Problem")
	}
}

func TestCreateRepositoryReturnsTheConsentProblemWithRisksAndToken(t *testing.T) {
	hostOwnerID := int32(1)
	manager := &managerStub{
		hostOwnerID: &hostOwnerID,
		createErr:   &storage.StorageRiskConfirmationError{Risks: []storage.StorageRisk{storage.RiskRemovable, storage.RiskNonDefault}, Token: "v1.review"},
	}
	api := newTestAPI(t, Deps{Repositories: manager})

	recorder := api.Post("/api/v1/storage/repositories", asAdmin, jsonBody(
		`{"name":"Archive","directory_name":"archive","storage_location_id":"6b767057-d6f1-465c-b816-d1229f622a20","assessment_token":"v1.old","acknowledged_risks":["removable_storage"]}`))

	require.Equal(t, http.StatusConflict, recorder.Code, recorder.Body.String())
	response := decode[problem.StorageConfirmationRequiredDetails](t, recorder)
	require.Equal(t, problem.StorageConfirmationRequired.Type, response.Type)
	require.Equal(t, "v1.review", response.AssessmentToken)
	require.Equal(t, []string{"removable_storage", "non_default_location"}, response.Risks)
	require.Equal(t, "v1.old", manager.createdSpec.AssessmentToken)
	require.Equal(t, []string{"removable_storage"}, manager.createdSpec.AcknowledgedRisks)
	require.NotContains(t, recorder.Body.String(), "/Volumes")
}

func TestCreateCommandsMapTypedStorageRefusals(t *testing.T) {
	hostOwnerID := int32(1)
	for _, tc := range []struct {
		err  error
		want problem.Descriptor
	}{
		{storage.ErrStorageAssessmentStale, problem.StorageAssessmentStale},
		{storage.ErrStorageUnsupportedFilesystem, problem.StorageUnsupportedFilesystem},
		{storage.ErrRepositoryExistingTargetNotMountPoint, problem.StorageNotMountedVolume},
		{storage.ErrStoragePermissionDenied, problem.StoragePermissionDenied},
		{storage.ErrStorageMaterializationRequired, problem.StorageMaterializationRequired},
		{storage.ErrStorageObservationUnknown, problem.StorageObservationUnknown},
	} {
		for path, body := range map[string]string{
			"/api/v1/storage/repositories":     `{"name":"Archive","directory_name":"archive"}`,
			"/api/v1/setup/primary-repository": `{"name":"Primary"}`,
		} {
			manager := &managerStub{hostOwnerID: &hostOwnerID, createErr: tc.err}
			api := newTestAPI(t, Deps{Repositories: manager, Bootstrap: bootstrapStub{}})
			requireProblem(t, api.Post(path, asAdmin, jsonBody(body)), tc.want)
		}
	}
}

func TestAssessStorageTargetReturnsTheReviewWithoutAHostPath(t *testing.T) {
	manager := &managerStub{}
	api := newTestAPI(t, Deps{Repositories: manager})

	recorder := api.Post("/api/v1/storage/assessments", asAdmin, jsonBody(
		`{"intent":"create_repository","storage_location_id":"6b767057-d6f1-465c-b816-d1229f622a20","directory_name":"archive"}`))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	response := decode[map[string]any](t, recorder)
	require.Equal(t, "v1.review", response["token"])
	require.Equal(t, "create_repository", response["intent"])
	require.Equal(t, "archive", response["directory_name"])
	require.Equal(t, "external", response["storage_location_kind"])
	require.Len(t, response["risks"], 2)
	require.NotContains(t, response, "path")
	require.NotContains(t, recorder.Body.String(), "/Volumes")
	require.Equal(t, storage.IntentCreateRepository, manager.assessedRequest.Intent)

	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/storage/assessments", asAdmin, jsonBody(`{"intent":"relocate"}`)).Code)
	manager.assessErr = storage.ErrRepositoryDirectoryConflict
	conflict := api.Post("/api/v1/storage/assessments", asAdmin, jsonBody(`{"intent":"create_repository","directory_name":"Archive"}`))
	require.Equal(t, http.StatusConflict, conflict.Code)
	require.Equal(t, "repository_directory_conflict", decode[problem.RepositoryConflictDetails](t, conflict).ConflictType)
}

func TestRenameRepositoryReturnsTheActionUnavailableProblemWithBlockers(t *testing.T) {
	manager := &managerStub{
		repository: &repo.Repository{RepoID: uuid.New(), Name: "Primary", Role: storagestate.RepoRolePrimary},
		renameErr: &storage.RepositoryActionUnavailableError{
			Action: storage.ActionRename, Blockers: []storage.RepositoryActionBlocker{storage.BlockerPrimaryProtected},
			Alternatives: []storage.RepositoryActionAlternative{storage.AlternativeDefaultConfiguration},
		},
	}
	api := newTestAPI(t, Deps{Repositories: manager})
	recorder := api.Post("/api/v1/storage/repositories/x/rename", asAdmin, "Idempotency-Key: rename-1", jsonBody(`{"name":"Renamed"}`))
	require.Equal(t, http.StatusConflict, recorder.Code, recorder.Body.String())
	require.Equal(t, "rename-1", recorder.Header().Get("Idempotency-Key"))
	body := decode[struct {
		Type         string   `json:"type"`
		Action       string   `json:"action"`
		Blockers     []string `json:"blockers"`
		Alternatives []string `json:"alternatives"`
	}](t, recorder)
	require.Equal(t, problem.StorageActionUnavailable.Type, body.Type)
	require.Equal(t, "rename", body.Action)
	require.Equal(t, []string{"primary_protected"}, body.Blockers)
	require.Equal(t, []string{"default_configuration"}, body.Alternatives)

	// A Repository the catalog does not know is a 404 that keeps the key.
	manager.renameErr = fmt.Errorf("rename: %w", sql.ErrNoRows)
	missing := api.Post("/api/v1/storage/repositories/x/rename", asAdmin, "Idempotency-Key: rename-2", jsonBody(`{"name":"Renamed"}`))
	require.Equal(t, http.StatusNotFound, missing.Code)
	require.Equal(t, "rename-2", missing.Header().Get("Idempotency-Key"))
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/storage/repositories/x/rename", asAdmin, jsonBody(`{"name":""}`)).Code)
}

// A storage command's own busy refusal stays storage/busy (the Repository
// row's lifecycle, not a maintenance barrier); the other typed refusals keep
// their Problems on rename and detach alike.
func TestRepositoryCommandsReturnTypedBarrierIdentityAndOnlineProblems(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want problem.Descriptor
	}{
		{"busy", storage.ErrRepositoryBusy, problem.StorageBusy},
		{"running operation", storage.ErrLifecycleOperationRunning, problem.StorageBusy},
		{"ownership", storage.ErrRepositoryOwnershipUnavailable, problem.StorageOwnershipUnavailable},
		{"identity", storage.ErrRepositoryIDMismatch, problem.StorageIdentityMismatch},
		{"original online", storage.ErrRepositoryOriginalOnline, problem.StorageOriginalOnline},
		{"offline", storage.ErrRepositoryOffline, problem.RepositoryUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manager := &managerStub{
				repository: &repo.Repository{RepoID: uuid.New(), Name: "Archive", Role: storagestate.RepoRoleRegular},
				renameErr:  fmt.Errorf("wrapped: %w", tc.err), removeErr: fmt.Errorf("wrapped: %w", tc.err),
			}
			api := newTestAPI(t, Deps{Repositories: manager})
			rename := api.Post("/api/v1/storage/repositories/x/rename", asAdmin, jsonBody(`{"name":"Renamed"}`))
			requireProblem(t, rename, tc.want)
			require.Empty(t, rename.Header().Get("Retry-After"))
			requireProblem(t, api.Post("/api/v1/storage/repositories/x/detach", asAdmin, jsonBody(`{"confirmation_name":"Archive"}`)), tc.want)
		})
	}
}

func TestDetachRepositoryReturnsItsReceiptAndReplaysAfterTheRowIsGone(t *testing.T) {
	receipt := storage.LifecycleReceipt{OperationID: "op-1", RequestID: "req-1", Kind: "detach_repository", Status: "completed"}
	manager := &managerStub{
		repository: &repo.Repository{RepoID: uuid.New(), Name: "Archive", Role: storagestate.RepoRoleRegular},
		receipt:    receipt,
	}
	api := newTestAPI(t, Deps{Repositories: manager})
	recorder := api.Post("/api/v1/storage/repositories/x/detach", asAdmin, "Idempotency-Key: req-1", jsonBody(`{"confirmation_name":"Archive"}`))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "req-1", recorder.Header().Get("Idempotency-Key"))
	response := decode[DetachRepositoryResponseDTO](t, recorder)
	require.Equal(t, "op-1", response.Operation.OperationID)
	require.True(t, response.FilesPreserved)
	require.False(t, response.Operation.Replayed)

	// The row is gone and the journal answers the retry with the same receipt.
	manager.repository = nil
	manager.receipt.Replayed = true
	recorder = api.Post("/api/v1/storage/repositories/x/detach", asAdmin, jsonBody(`{"confirmation_name":"Archive"}`))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	response = decode[DetachRepositoryResponseDTO](t, recorder)
	require.True(t, response.Operation.Replayed)

	// Without a journal entry a missing Repository is a 404.
	manager.receipt.Replayed = false
	require.Equal(t, http.StatusNotFound, api.Post("/api/v1/storage/repositories/x/detach", asAdmin, jsonBody(`{"confirmation_name":"Archive"}`)).Code)

	// A wrong confirmation never reaches the command.
	manager.repository = &repo.Repository{RepoID: uuid.New(), Name: "Archive", Role: storagestate.RepoRoleRegular}
	before := len(manager.removed)
	wrong := api.Post("/api/v1/storage/repositories/x/detach", asAdmin, "Idempotency-Key: req-3", jsonBody(`{"confirmation_name":"Other"}`))
	require.Equal(t, http.StatusBadRequest, wrong.Code)
	require.Equal(t, "req-3", wrong.Header().Get("Idempotency-Key"))
	require.Len(t, manager.removed, before)
}

func TestCandidateOpenMapsConflictsAndKeepsTheKey(t *testing.T) {
	hostOwnerID := int32(1)
	manager := &managerStub{hostOwnerID: &hostOwnerID}
	api := newTestAPI(t, Deps{Repositories: manager})

	opened := api.Post("/api/v1/storage/candidates/open", asAdmin, "Idempotency-Key: open-1", jsonBody(`{"directory_name":"family-archive"}`))
	require.Equal(t, http.StatusOK, opened.Code, opened.Body.String())
	require.Equal(t, "open-1", opened.Header().Get("Idempotency-Key"))
	require.Equal(t, "family-archive", decode[RepositoryDTO](t, opened).Name)

	manager.openErr = &storage.RepositoryConflictError{RepositoryID: uuid.NewString(), Actions: []string{"relocate", "copy"}}
	conflict := api.Post("/api/v1/storage/candidates/open", asAdmin, "Idempotency-Key: open-2", jsonBody(`{"directory_name":"family-archive"}`))
	require.Equal(t, http.StatusConflict, conflict.Code)
	require.Equal(t, "open-2", conflict.Header().Get("Idempotency-Key"))
	require.Equal(t, "repository_identity", decode[problem.RepositoryConflictDetails](t, conflict).ConflictType)

	manager.openErr = &storage.StorageRiskConfirmationError{Risks: []storage.StorageRisk{storage.RiskMountChanged}, Token: "v1.open"}
	consent := api.Post("/api/v1/storage/candidates/open", asAdmin, jsonBody(`{"directory_name":"family-archive"}`))
	requireProblem(t, consent, problem.StorageConfirmationRequired)
	require.Equal(t, "v1.open", decode[problem.StorageConfirmationRequiredDetails](t, consent).AssessmentToken)

	// A missing Host Owner refuses the open before any key is minted.
	manager.hostOwnerID = nil
	refused := api.Post("/api/v1/storage/candidates/open", asAdmin, "Idempotency-Key: open-3", jsonBody(`{"directory_name":"family-archive"}`))
	require.Equal(t, http.StatusBadRequest, refused.Code)
	require.Empty(t, refused.Header().Get("Idempotency-Key"))
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/storage/candidates/resolve", asAdmin,
		jsonBody(`{"directory_name":"family-archive","resolution":"merge"}`)).Code, "resolution outside the vocabulary")
}
