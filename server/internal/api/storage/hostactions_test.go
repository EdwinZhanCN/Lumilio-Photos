package storage

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"server/internal/storage"

	"github.com/stretchr/testify/require"
)

const asOwner = "Authorization: admin 7"

func TestHostActionRiskDecisionProjectionAndConfirmationRequest(t *testing.T) {
	ownerID := int32(7)
	now := time.Now().UTC()
	manager := &managerStub{hostAction: storage.HostAction{
		ActionID: "action-risk", ActorUserID: &ownerID, Status: storage.HostActionNeedsDecision,
		Result: &storage.HostActionResult{Conflict: &storage.HostActionConflict{
			Type: "storage_risk", Actions: []string{"confirm_risk"},
			RiskWarnings: []string{"removable_storage", "mount_fingerprint_changed"},
			Fingerprint:  "0123456789abcdef",
		}},
		ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now,
	}}
	projected := toHostActionDTO(manager.hostAction)
	require.NotNil(t, projected.Result)
	require.NotNil(t, projected.Result.Conflict)
	require.Len(t, projected.Result.Conflict.RiskWarnings, 2)
	require.Equal(t, []string{"confirm_risk"}, projected.Result.Conflict.AllowedResolutions)
	encoded, _ := json.Marshal(projected)
	require.NotContains(t, string(encoded), "0123456789abcdef", "the review fingerprint stays on the Server")

	api := newTestAPI(t, Deps{Repositories: manager, NativeHost: true})
	recorder := api.Post("/api/v1/storage/native-tasks/action-risk/resolve", asOwner,
		jsonBody(`{"resolution":"confirm_risk","acknowledged_risks":["removable_storage","mount_fingerprint_changed"]}`))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.True(t, manager.resolveCalled)
	require.Equal(t, "confirm_risk", manager.resolution)
	require.Equal(t, []string{"removable_storage", "mount_fingerprint_changed"}, manager.acknowledged)
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/storage/native-tasks/action-risk/resolve", asOwner,
		jsonBody(`{"resolution":"merge"}`)).Code)
}

// A refused decision answers with the same Problems as the HTTP storage
// commands: the consent gate names the risk codes still to acknowledge, and a
// review whose facts moved is a stale assessment.
func TestHostActionResolveRefusalsUseTheSharedStorageProblems(t *testing.T) {
	ownerID := int32(7)
	for _, test := range []struct {
		name     string
		err      error
		wantType string
		wantBody string
	}{
		{"consent names the outstanding risks", &storage.StorageRiskConfirmationError{Risks: []storage.StorageRisk{storage.RiskRemovable, storage.RiskNonDefault}},
			"https://lumilio.org/problems/storage/confirmation-required", `"risks":["removable_storage","non_default_location"]`},
		{"moved facts are a stale assessment", storage.ErrStorageAssessmentStale, "https://lumilio.org/problems/storage/assessment-stale", ""},
		{"an original that is online is typed", storage.ErrRepositoryOriginalOnline, "https://lumilio.org/problems/storage/original-online", ""},
		{"a task that is not pending", storage.ErrHostActionNotPending, "about:blank", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			manager := &managerStub{resolveErr: test.err, hostAction: storage.HostAction{ActionID: "action-risk", ActorUserID: &ownerID, Status: storage.HostActionNeedsDecision}}
			api := newTestAPI(t, Deps{Repositories: manager, NativeHost: true})
			recorder := api.Post("/api/v1/storage/native-tasks/action-risk/resolve", asOwner,
				jsonBody(`{"resolution":"confirm_risk","acknowledged_risks":["removable_storage"]}`))
			body := recorder.Body.String()
			require.Equal(t, http.StatusConflict, recorder.Code, body)
			require.Contains(t, body, test.wantType)
			require.Contains(t, body, test.wantBody)
		})
	}
}

// A failed task whose cause is a typed storage refusal is projected as that
// Problem with the policy verdict, so the Web renders the HTTP vocabulary;
// an untyped failure stays the generic host-action failure, and an expired
// task is its own normal outcome.
func TestHostActionFailureProjectionKeepsTheTypedReason(t *testing.T) {
	now := time.Now().UTC()
	refused := toHostActionDTO(storage.HostAction{
		ActionID: "action-refused", Kind: storage.HostActionLocateRepository, Status: storage.HostActionFailed,
		ErrorCode: "storage/action-unavailable", ErrorMessage: "withheld",
		Result: &storage.HostActionResult{Refusal: &storage.HostActionRefusal{
			Action: "reconnect", Blockers: []string{"primary_protected", "original_available"}, Alternatives: []string{"default_configuration"},
		}},
		ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now,
	})
	require.NotNil(t, refused.Problem)
	require.Equal(t, "https://lumilio.org/problems/storage/action-unavailable", refused.Problem.Type)
	require.Equal(t, &HostActionRefusalDTO{Action: "reconnect", Blockers: []string{"primary_protected", "original_available"}, Alternatives: []string{"default_configuration"}}, refused.Refusal)

	network := toHostActionDTO(storage.HostAction{
		ActionID: "action-network", Kind: storage.HostActionAuthorizeStorageLocation, Status: storage.HostActionFailed,
		ErrorCode: "storage/unsupported-filesystem", ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now,
	})
	require.Equal(t, "https://lumilio.org/problems/storage/unsupported-filesystem", network.Problem.Type)
	require.Nil(t, network.Refusal)

	generic := toHostActionDTO(storage.HostAction{
		ActionID: "action-generic", Kind: storage.HostActionOpenRepository, Status: storage.HostActionFailed,
		ErrorCode: "open_repository_failed", ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now,
	})
	require.Equal(t, "https://lumilio.org/problems/storage/host-action-failed", generic.Problem.Type)

	expired := toHostActionDTO(storage.HostAction{
		ActionID: "action-expired", Kind: storage.HostActionOpenRepository, Status: storage.HostActionExpired,
		ErrorCode: "expired", ExpiresAt: now.Add(-time.Minute), CreatedAt: now, UpdatedAt: now,
	})
	require.Equal(t, "https://lumilio.org/problems/storage/host-action-expired", expired.Problem.Type)
}

func TestHostActionHTTPProjectionUsesUserFacingResolutions(t *testing.T) {
	now := time.Now().UTC()
	projected := toHostActionDTO(storage.HostAction{
		ActionID: "action-1", RequestID: "request-1", Kind: storage.HostActionOpenRepository,
		Actor: "web:user:1", Status: storage.HostActionNeedsDecision,
		Summary: storage.HostActionSummary{RepositoryID: "repository-1", Purpose: "Open an existing repository"},
		Result: &storage.HostActionResult{Conflict: &storage.HostActionConflict{
			Type: "repository_identity", RepositoryID: "repository-1",
			RegisteredPath: "/old", RequestedPath: "/new", Actions: []string{"relocate", "copy", "unknown"},
		}},
		ExpiresAt: now.Add(time.Minute), CreatedAt: now, UpdatedAt: now,
	})
	require.Equal(t, []string{"update_location", "add_separate"}, projected.Result.Conflict.AllowedResolutions)
	require.Equal(t, "web:user:1", projected.Actor)
	require.Equal(t, "repository-1", projected.RepositoryID)
	encoded, err := json.Marshal(projected)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "/old")
	require.NotContains(t, string(encoded), "/new")
}

func TestHostActionEndpointsRejectAnotherActor(t *testing.T) {
	ownerID := int32(7)
	manager := &managerStub{hostAction: storage.HostAction{ActionID: "action-1", ActorUserID: &ownerID, Status: storage.HostActionPending}}
	api := newTestAPI(t, Deps{Repositories: manager, NativeHost: true})
	const anotherAdmin = "Authorization: admin 8"
	require.Equal(t, http.StatusForbidden, api.Get("/api/v1/storage/native-tasks/action-1", anotherAdmin).Code)
	require.Equal(t, http.StatusForbidden, api.Post("/api/v1/storage/native-tasks/action-1/resolve", anotherAdmin, jsonBody(`{"resolution":"add_separate"}`)).Code)
	require.Equal(t, http.StatusForbidden, api.Post("/api/v1/storage/native-tasks/action-1/cancel", anotherAdmin).Code)
	require.False(t, manager.resolveCalled || manager.cancelCalled, "a cross-actor request reached a host-action mutation")

	require.Equal(t, http.StatusOK, api.Get("/api/v1/storage/native-tasks/action-1", asOwner).Code)
	require.Equal(t, http.StatusOK, api.Post("/api/v1/storage/native-tasks/action-1/cancel", asOwner).Code)
	require.True(t, manager.cancelCalled)
}

// A task request needs the in-process Desktop host; with it, the request
// is journaled under its key for the signed-in administrator.
func TestCreateHostActionNeedsTheNativeHost(t *testing.T) {
	ownerID := int32(7)
	manager := &managerStub{hostAction: storage.HostAction{ActionID: "action-1", ActorUserID: &ownerID, Kind: storage.HostActionOpenRepository, Status: storage.HostActionPending}}
	body := `{"kind":"open_repository","purpose":" Open an archive ","expires_in_seconds":600}`

	without := newTestAPI(t, Deps{Repositories: manager})
	refused := without.Post("/api/v1/storage/native-tasks", asOwner, jsonBody(body))
	require.Equal(t, http.StatusConflict, refused.Code)
	require.Empty(t, refused.Header().Get("Idempotency-Key"))
	capability := without.Get("/api/v1/storage/native-capability", asOwner)
	require.JSONEq(t, `{"available":false}`, capability.Body.String())

	api := newTestAPI(t, Deps{Repositories: manager, NativeHost: true})
	recorder := api.Post("/api/v1/storage/native-tasks", asOwner, "Idempotency-Key: task-1", jsonBody(body))
	require.Equal(t, http.StatusOK, recorder.Code, recorder.Body.String())
	require.Equal(t, "task-1", recorder.Header().Get("Idempotency-Key"))
	require.Equal(t, "task-1", manager.createdAction.RequestID)
	require.Equal(t, "web:user:7", manager.createdAction.Actor)
	require.Equal(t, "Open an archive", manager.createdAction.Summary.Purpose)
	require.Equal(t, 10*time.Minute, manager.createdAction.TTL)
	require.False(t, strings.Contains(recorder.Body.String(), "nonce"))

	manager.hostActionErr = storage.ErrHostActionConflict
	conflict := api.Post("/api/v1/storage/native-tasks", asOwner, "Idempotency-Key: task-2", jsonBody(body))
	require.Equal(t, http.StatusConflict, conflict.Code)
	require.Equal(t, "task-2", conflict.Header().Get("Idempotency-Key"))
	require.Equal(t, http.StatusBadRequest, api.Post("/api/v1/storage/native-tasks", asOwner, jsonBody(`{"kind":"format_disk"}`)).Code)
}
