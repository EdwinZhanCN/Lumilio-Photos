package storage

import (
	"context"
	"net/http"
	"testing"

	"server/internal/api/problem"
	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type bootstrapStub struct{ ready bool }

func (s bootstrapStub) IsReady(context.Context) (bool, error) { return s.ready, nil }

// The setup primary command creates the Primary Repository for the Host
// Owner until setup is complete, then refuses before reading the body.
func TestSetupPrimaryRepositoryCreatesThePrimaryUntilSetupIsComplete(t *testing.T) {
	hostOwnerID := int32(1)
	manager := &managerStub{hostOwnerID: &hostOwnerID}
	api := newTestAPI(t, Deps{Repositories: manager, Bootstrap: bootstrapStub{}})

	recorder := api.Post("/api/v1/setup/primary-repository", asAdmin, "Idempotency-Key: setup-1",
		jsonBody(`{"name":"Primary","assessment_token":"v1.setup","acknowledged_risks":["removable_storage"]}`))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "setup-1", recorder.Header().Get("Idempotency-Key"))
	require.Equal(t, storagestate.RepoRolePrimary, manager.createdSpec.Role)
	require.Equal(t, "web:user:99", manager.createdSpec.Actor)
	require.Equal(t, "v1.setup", manager.createdSpec.AssessmentToken)
	require.Equal(t, hostOwnerID, *manager.createdSpec.OwnerID)

	// A signed-in user who is not an administrator is journaled as setup.
	require.Equal(t, http.StatusOK, api.Post("/api/v1/setup/primary-repository", asUser, jsonBody(`{"name":"Primary"}`)).Code)
	require.Equal(t, "web:setup", manager.createdSpec.Actor)
	require.Nil(t, manager.createdSpec.ActorUserID)

	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/setup/primary-repository", asAdmin,
		jsonBody(`{"name":"Primary","storage_strategy":"random"}`)).Code)

	manager.createErr = storage.ErrPrimaryRepositoryExists
	exists := api.Post("/api/v1/setup/primary-repository", asAdmin, "Idempotency-Key: setup-2", jsonBody(`{"name":"Primary"}`))
	requireProblem(t, exists, problem.Descriptor{Status: http.StatusConflict, Type: "about:blank"})
	require.Equal(t, "setup-2", exists.Header().Get("Idempotency-Key"))

	manager.createErr, manager.createCalled = nil, false
	done := newTestAPI(t, Deps{Repositories: manager, Bootstrap: bootstrapStub{ready: true}})
	require.Equal(t, http.StatusConflict, done.Post("/api/v1/setup/primary-repository", asAdmin, jsonBody(`{"name":"Primary"}`)).Code)
	require.False(t, manager.createCalled, "a completed setup never reaches the command")
}

// Adoption binds the administrator's review to the command, assigns the
// Host Owner, and maps every refusal to its registered Problem.
func TestAdoptPrimaryRepositoryBindsTheReviewAndMapsRefusals(t *testing.T) {
	hostOwner := int32(1)
	repositoryID := uuid.New()
	adopted := &repo.Repository{RepoID: repositoryID, Name: "Old Primary", Path: "/Volumes/Photos/primary", Role: storagestate.RepoRolePrimary, DefaultOwnerID: &hostOwner}
	receipt := &storage.RecoveryReceipt{
		ReceiptID: uuid.NewString(), Event: storage.RecoveryEventAdopt,
		Trash: storage.RecoverySummary{Files: 2, Bytes: 10}, AssetSidecars: storage.RecoverySummary{Files: 5, Bytes: 900},
		Items: []storage.RecoveryItem{{Class: storage.PrivateClassStudio}, {Class: storage.PrivateClassStaging}, {Class: storage.PrivateClassUnknown}},
	}
	manager := &managerStub{hostOwnerID: &hostOwner, adoptResult: &storage.AdoptPrimaryResult{
		Repository: adopted, AcknowledgedRisks: []storage.StorageRisk{storage.RiskRemovable}, ReceiptID: receipt.ReceiptID, Receipt: receipt, LayoutRepaired: []string{".lumilio"},
	}}
	api := newTestAPI(t, Deps{Repositories: manager, Bootstrap: bootstrapStub{}})
	body := `{"expected_repository_id":"` + repositoryID.String() + `","assessment_token":"v1.setup","acknowledged_risks":["removable_storage"]}`

	recorder := api.Post("/api/v1/setup/primary-repository/adopt", asAdmin, "Idempotency-Key: adopt-1", jsonBody(body))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "adopt-1", recorder.Header().Get("Idempotency-Key"))
	spec := manager.adoptSpec
	require.Equal(t, repositoryID.String(), spec.ExpectedRepositoryID)
	require.Equal(t, "v1.setup", spec.AssessmentToken)
	require.Equal(t, []string{"removable_storage"}, spec.AcknowledgedRisks)
	require.Equal(t, hostOwner, *spec.OwnerID)
	require.Equal(t, int32(99), *spec.ActorUserID)
	require.Equal(t, "web:user:99", spec.Actor)
	require.Equal(t, "adopt-1", spec.RequestID)
	response := decode[AdoptPrimaryRepositoryResponseDTO](t, recorder)
	require.Equal(t, repositoryID.String(), response.Repository.ID)
	require.True(t, response.Repository.IsPrimary)
	require.Equal(t, receipt.ReceiptID, response.RecoveryReceiptID)
	require.Equal(t, &SetupPrimaryRecoveryDTO{TrashFiles: 2, TrashBytes: 10, StudioRecords: 1, StagingFiles: 1, UnknownFiles: 1, AssetSidecarFiles: 5}, response.Recovery)
	require.Equal(t, []string{".lumilio"}, response.LayoutRepaired)
	require.Equal(t, []string{"removable_storage"}, response.AcknowledgedRisks)

	// The owner falls back to the acting administrator when no Host Owner exists yet.
	manager.hostOwnerID = nil
	api.Post("/api/v1/setup/primary-repository/adopt", asAdmin, jsonBody(body))
	require.Equal(t, int32(99), *manager.adoptSpec.OwnerID)

	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/setup/primary-repository/adopt", asAdmin, jsonBody(`{"assessment_token":"v1.setup"}`)).Code)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/setup/primary-repository/adopt", asAdmin,
		jsonBody(`{"expected_repository_id":"`+repositoryID.String()+`","assessment_token":""}`)).Code)

	for _, tc := range []struct {
		err  error
		want problem.Descriptor
	}{
		{&storage.StorageRiskConfirmationError{Risks: []storage.StorageRisk{storage.RiskRemovable}, Token: "v1.setup"}, problem.StorageConfirmationRequired},
		{storage.ErrStorageAssessmentStale, problem.StorageAssessmentStale},
		{storage.ErrSetupPrimaryNotAdoptable, problem.StorageAssessmentStale},
		{storage.ErrRepositoryLayoutObstructed, problem.StorageLayoutObstructed},
		{storage.ErrRepositoryOwnershipUnavailable, problem.StorageOwnershipUnavailable},
		{storage.ErrLifecycleRecoveryRequired, problem.StorageRecoveryRequired},
		{storage.ErrStorageUnsupportedFilesystem, problem.StorageUnsupportedFilesystem},
		{&storage.RepositoryConflictError{RepositoryID: repositoryID.String(), RegisteredPath: "/elsewhere", RequestedPath: "/Volumes/Photos/primary", Actions: []string{"copy"}}, problem.RepositoryConflict},
		{storage.ErrPrimaryRepositoryExists, problem.Descriptor{Status: http.StatusConflict, Type: "about:blank"}},
	} {
		manager.adoptErr = tc.err
		refused := api.Post("/api/v1/setup/primary-repository/adopt", asAdmin, "Idempotency-Key: adopt-2", jsonBody(body))
		requireProblem(t, refused, tc.want)
		require.Equal(t, "adopt-2", refused.Header().Get("Idempotency-Key"))
		require.NotContains(t, refused.Body.String(), "/Volumes")
		require.NotContains(t, refused.Body.String(), "/elsewhere")
	}

	// The handler refuses a session that is not an administrator's even if
	// a guard let it through.
	manager.adoptErr = nil
	requireProblem(t, api.Post("/api/v1/setup/primary-repository/adopt", asUser, jsonBody(body)), problem.PermissionDenied)
}
