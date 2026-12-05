package system

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"server/internal/storage"
	"server/internal/system"

	"github.com/google/uuid"
)

type setupManagerStub struct {
	storage.RepositoryManager
	review   *storage.SetupPrimaryAssessment
	defaults storage.DefaultStorageAssessment
}

func (s *setupManagerStub) AssessSetupPrimaryTarget(context.Context) (*storage.SetupPrimaryAssessment, error) {
	return s.review, nil
}

func (s *setupManagerStub) AssessDefaultStorageLocation(_ context.Context, path string) (storage.DefaultStorageAssessment, error) {
	result := s.defaults
	result.ConfiguredPath = path
	return result, nil
}

func (s *setupManagerStub) GetRepositoryDefaults(context.Context) (storage.RepoDefaults, error) {
	return storage.RepoDefaults{Strategy: "date", DuplicateHandling: "rename"}, nil
}

func (s *setupManagerStub) StorageRuntimeStatus(context.Context) (storage.StorageRuntimeStatus, error) {
	return storage.StorageRuntimeStatus{State: storage.StorageRuntimeStateActive}, nil
}

type setupBootstrapStub struct{ ready bool }

func (s setupBootstrapStub) Phase(context.Context) (string, error) {
	if s.ready {
		return system.BootstrapPhaseReady, nil
	}
	return system.BootstrapPhaseAdminCreated, nil
}
func (s setupBootstrapStub) Reconcile(ctx context.Context) (string, error) { return s.Phase(ctx) }
func (s setupBootstrapStub) IsReady(context.Context) (bool, error)         { return s.ready, nil }

// The public status is phase-only; the administrator's review carries the
// defaults, the default Storage Location state, and the primary target with
// its actions, identity, and recovery preview, but no host path for the
// Repository itself.
func TestSetupStatusIsPhaseOnlyAndThePrimaryTargetCarriesTheReview(t *testing.T) {
	repositoryID := uuid.NewString()
	manager := &setupManagerStub{
		defaults: storage.DefaultStorageAssessment{Registered: true, State: storage.DefaultStorageReady, RegisteredPath: "/Volumes/Photos"},
		review: &storage.SetupPrimaryAssessment{
			CreateTargetAssessment: &storage.CreateTargetAssessment{Intent: storage.IntentSetupPrimary, DirectoryName: "primary", Path: "/Volumes/Photos/primary", Token: "v1.setup", Risks: []storage.StorageRisk{storage.RiskRemovable}},
			State:                  storage.SetupPrimaryLayoutRepairable, Actions: []string{storage.SetupActionAdopt, storage.SetupActionFreshElsewhere},
			LayoutMissing: []string{".lumilio"},
			Existing:      &storage.SetupPrimaryExisting{RepositoryID: repositoryID, Name: "Old Primary", MarkerVersion: "1.0"},
			Recovery: &storage.SetupPrimaryRecoveryPreview{Receipt: storage.RecoveryReceipt{
				Trash: storage.RecoverySummary{Files: 2}, AssetSidecars: storage.RecoverySummary{Files: 3},
				Items: []storage.RecoveryItem{{Class: storage.PrivateClassStudio}, {Class: storage.PrivateClassStaging}, {Class: storage.PrivateClassStaging}, {Class: storage.PrivateClassUnknown}},
			}},
		},
	}
	api := newTestAPI(t, Deps{Setup: system.NewSetupService(setupBootstrapStub{}, manager, "/Volumes/Photos"), NativeHost: true})

	recorder := api.Get("/api/v1/setup/status")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d %s", recorder.Code, recorder.Body.String())
	}
	body := recorder.Body.String()
	if strings.Contains(body, "/Volumes") || strings.Contains(body, "v1.setup") || strings.Contains(body, repositoryID) || strings.Contains(body, "repository_defaults") {
		t.Fatalf("public setup status leaks host facts: %s", body)
	}
	var status SetupStatusDTO
	if err := json.Unmarshal(recorder.Body.Bytes(), &status); err != nil || !status.AdminInitialized || status.PrimaryRepositoryInitialized {
		t.Fatalf("status = %+v err=%v", status, err)
	}

	recorder = api.Get("/api/v1/setup/primary-target")
	if recorder.Code != http.StatusOK {
		t.Fatalf("primary target = %d %s", recorder.Code, recorder.Body.String())
	}
	var target SetupPrimaryTargetDTO
	if err := json.Unmarshal(recorder.Body.Bytes(), &target); err != nil {
		t.Fatal(err)
	}
	if target.SetupComplete || !target.NativeHost || target.RepositoryDefaults.StorageLocation != "/Volumes/Photos" || target.RepositoryDefaults.Strategy != "date" ||
		target.DefaultStorage.State != "ready" || target.DefaultStorage.Path != "/Volumes/Photos" || !target.DefaultStorage.Registered {
		t.Fatalf("primary target = %+v", target)
	}
	review := target.Target
	if review == nil || review.State != "layout_repairable" || len(review.Actions) != 2 || review.Actions[0] != "adopt" ||
		review.Assessment.Token != "v1.setup" || len(review.Assessment.Risks) != 1 || review.LayoutMissing[0] != ".lumilio" ||
		review.Existing == nil || review.Existing.RepositoryID != repositoryID || review.Existing.Name != "Old Primary" ||
		review.Recovery == nil || review.Recovery.TrashFiles != 2 || review.Recovery.StudioRecords != 1 || review.Recovery.StagingFiles != 2 ||
		review.Recovery.UnknownFiles != 1 || review.Recovery.AssetSidecarFiles != 3 {
		t.Fatalf("review = %+v existing=%+v recovery=%+v", review, review.Existing, review.Recovery)
	}
	if strings.Contains(recorder.Body.String(), "/Volumes/Photos/primary") {
		t.Fatalf("review leaks the Repository path: %s", recorder.Body.String())
	}

	// Once setup is complete the review is not computed at all.
	done := newTestAPI(t, Deps{Setup: system.NewSetupService(setupBootstrapStub{ready: true}, manager, "/Volumes/Photos")})
	recorder = done.Get("/api/v1/setup/primary-target")
	var completed SetupPrimaryTargetDTO
	if err := json.Unmarshal(recorder.Body.Bytes(), &completed); err != nil || !completed.SetupComplete || completed.Target != nil || completed.NativeHost {
		t.Fatalf("completed primary target = %+v err=%v", completed, err)
	}
}
