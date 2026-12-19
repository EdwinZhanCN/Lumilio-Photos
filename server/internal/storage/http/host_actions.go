package http

import (
	"errors"
	"fmt"
	nethttp "net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/storage"
	"lumilio.dev/server/internal/storage/ops"
	"lumilio.dev/server/internal/storage/policy"
	"lumilio.dev/server/internal/storage/store"
)

// The native host actions of the Storage page (legacy:
// server/internal/api/storage/hostactions.go). A task asks the Desktop to run a
// storage command on a folder it picks; this build has no Desktop in process
// (QUESTIONS C4), so the capability answers false and no task is created over
// HTTP. Filesystem paths and approval nonces never cross this edge.

// HostReads is what the Read operations ask; the production value is
// *ops.HostReads (DESIGN 9.3, amendment 468).
type HostReads interface {
	Capability() bool
	ForActor(r *catalog.Reader, dl wait.Deadline, userID int64) ([]storage.HostAction, error)
	Get(r *catalog.Reader, dl wait.Deadline, actionID string, userID int64) (storage.HostAction, error)
}

// HostWrites is what the Write operations ask; the production value is
// *ops.Hosts. The resolve and the cancel are raised by the calling
// administrator, whose owner refusal is the store's cell (amendment 534).
type HostWrites interface {
	Create(dl wait.Deadline, in storage.HostActionCreate) (store.Created, error)
	Resolve(dl wait.Deadline, actionID string, by storage.HostCaller, resolution string, acknowledged []string) (storage.HostAction, error)
	Cancel(dl wait.Deadline, actionID string, by storage.HostCaller) (storage.HostAction, error)
}

var (
	_ HostReads  = (*ops.HostReads)(nil)
	_ HostWrites = (*ops.Hosts)(nil)
)

var hostTags = []string{"host-actions"}

// NativeHostCapabilityDTO tells the Web client whether this Server process has
// an in-process Desktop host that can present a native directory picker.
type NativeHostCapabilityDTO struct {
	Available bool `json:"available"`
}

// CreateHostActionRequestDTO requests one native host storage action.
type CreateHostActionRequestDTO struct {
	Kind              string `json:"kind" enum:"authorize_storage_location,open_repository,locate_storage_location,locate_repository" example:"open_repository"`
	SessionID         string `json:"session_id,omitempty" example:"web-session-4d4d"`
	Purpose           string `json:"purpose,omitempty" example:"Open an existing photo repository"`
	Name              string `json:"name,omitempty" example:"External Archive"`
	StorageLocationID string `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID      string `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ExpectedVersion   uint64 `json:"expected_version,omitempty" example:"0"`
	ExpiresInSeconds  int64  `json:"expires_in_seconds,omitempty" example:"600"`
}

// ResolveHostActionRequestDTO answers a review the native task stopped at. A
// confirm_risk resolution acknowledges the storage_risk review by its exact
// risk codes; an acknowledgement that does not cover every reported code is
// refused.
type ResolveHostActionRequestDTO struct {
	Resolution        string   `json:"resolution" enum:"update_location,add_separate,confirm_risk" example:"add_separate"`
	AcknowledgedRisks []string `json:"acknowledged_risks,omitempty" example:"removable_storage"`
}

// HostActionRefusalDTO is the role-aware policy verdict that withheld a native
// task, in the vocabulary of the storage/action-unavailable Problem.
type HostActionRefusalDTO struct {
	Action       string               `json:"action" example:"reconnect" enum:"verify,rename,detach,reconnect"`
	Blockers     httpapi.List[string] `json:"blockers,omitempty" example:"primary_protected"`
	Alternatives httpapi.List[string] `json:"alternatives,omitempty" example:"default_configuration"`
}

// HostActionConflictDTO is a review the task stopped at: an identity conflict
// with its legal resolutions, or a storage_risk review with its risk codes.
type HostActionConflictDTO struct {
	Type               string               `json:"type" example:"repository_identity" enum:"repository_identity,storage_location_identity,storage_risk"`
	RepositoryID       string               `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	StorageLocationID  string               `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	AllowedResolutions httpapi.List[string] `json:"allowed_resolutions,omitempty" example:"add_separate"`
	RiskWarnings       httpapi.List[string] `json:"risk_warnings,omitempty" example:"removable_storage"`
}

// HostActionResultDTO is what a native task produced.
type HostActionResultDTO struct {
	RepositoryID      string                 `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	StorageLocationID string                 `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Name              string                 `json:"name,omitempty" example:"External Archive"`
	Conflict          *HostActionConflictDTO `json:"conflict,omitempty"`
}

// HostActionProblemDTO is the Problem reference of a failed or expired task.
type HostActionProblemDTO struct {
	Type      string `json:"type"`
	Instance  string `json:"instance"`
	Retryable bool   `json:"retryable"`
}

// Schema documents the reference as the contract's ProblemReference union,
// as the old Reference did (legacy: api/problem/problem.go:491-495).
func (HostActionProblemDTO) Schema(huma.Registry) *huma.Schema {
	return &huma.Schema{Ref: "#/components/schemas/ProblemReference"}
}

// HostActionDTO omits the native-host nonce and the selected path: they stay
// inside the in-process Desktop control plane.
type HostActionDTO struct {
	ID                string               `json:"id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RequestID         string               `json:"request_id" example:"web-host-action-4d4d"`
	Kind              string               `json:"kind" example:"open_repository"`
	Actor             string               `json:"actor" example:"web:user:1"`
	Purpose           string               `json:"purpose,omitempty" example:"Open an existing photo repository"`
	Name              string               `json:"name,omitempty" example:"External Archive"`
	StorageLocationID string               `json:"storage_location_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryID      string               `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	ExpectedVersion   uint64               `json:"expected_version,omitempty"`
	Status            string               `json:"status" example:"pending" enum:"pending,running,needs_decision,succeeded,failed,cancelled,expired"`
	Result            *HostActionResultDTO `json:"result,omitempty"`
	// Problem names why a failed or expired task ended: the typed storage
	// Problem of the refusal when the cause has one, else the generic
	// host-action failure. Refusal carries the policy verdict's blockers.
	Problem     *HostActionProblemDTO `json:"problem,omitempty"`
	Refusal     *HostActionRefusalDTO `json:"refusal,omitempty"`
	ExpiresAt   time.Time             `json:"expires_at"`
	CreatedAt   time.Time             `json:"created_at"`
	UpdatedAt   time.Time             `json:"updated_at"`
	CompletedAt *time.Time            `json:"completed_at,omitempty"`
}

// HostActionPath names one task (legacy: hostactions.go:19-21).
type HostActionPath struct {
	ID string `path:"id" doc:"Host action ID"`
}

// CreateHostActionInput requests a task under its key (legacy:
// hostactions.go:23-26).
type CreateHostActionInput struct {
	IdempotencyKey string `header:"Idempotency-Key" doc:"Stable request identifier"`
	Body           CreateHostActionRequestDTO
}

// ResolveHostActionInput answers a task's review (legacy: hostactions.go:28-31).
type ResolveHostActionInput struct {
	ID   string `path:"id" doc:"Host action ID"`
	Body ResolveHostActionRequestDTO
}

// NativeCapabilityOutput is the capability (legacy: hostactions.go:33).
type NativeCapabilityOutput struct{ Body NativeHostCapabilityDTO }

// HostActionOutput is one task (legacy: hostactions.go:35).
type HostActionOutput struct{ Body HostActionDTO }

// CreateHostActionOutput is the task under its key (legacy: hostactions.go:37-40).
type CreateHostActionOutput struct {
	IdempotencyKey string `header:"Idempotency-Key"`
	Body           HostActionDTO
}

// HostActionListOutput is the administrator's unfinished tasks, a top-level
// array (legacy: hostactions.go:42).
type HostActionListOutput struct{ Body httpapi.List[HostActionDTO] }

func hostRead[I, O any](reads HostReads, f func(HostReads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

func hostWrite[I, O any](writes HostWrites, f func(HostWrites, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// RegisterHostActions adds the six operations of the native host actions to
// api, in the old order (legacy: hostactions.go:45-180). The capability, the
// list and the get are Read operations over the read value; the create, the
// resolve and the cancel are Write operations (DESIGN 9.3). Their gates are
// gates.tsv's (User, Admin and Initialized).
func RegisterHostActions(api *httpapi.API, reads HostReads, writes HostWrites) {
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodGet,
		Path:    "/api/v1/storage/native-capability",
		Summary: "Get native host capability",
		Tags:    hostTags,
		Access:  httpapi.Read,
	}, hostRead(reads, nativeCapability))
	httpapi.Register(api, httpapi.Operation{
		Method:  nethttp.MethodGet,
		Path:    "/api/v1/storage/native-tasks",
		Summary: "List unfinished native host actions",
		Tags:    hostTags,
		Access:  httpapi.Read,
	}, hostRead(reads, listHostActions))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/native-tasks",
		Summary:     "Request a native host storage action",
		Description: "Creates a persistent, expiring task. Filesystem paths and approval nonces never enter this HTTP request or response.",
		Tags:        hostTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Bad Request"),
			documented(nethttp.StatusConflict, "Conflict"),
		},
	}, hostWrite(writes, createHostAction))
	httpapi.Register(api, httpapi.Operation{
		Method:   nethttp.MethodGet,
		Path:     "/api/v1/storage/native-tasks/{id}",
		Summary:  "Get native host action",
		Tags:     hostTags,
		Access:   httpapi.Read,
		Problems: []httpapi.Problem{documented(nethttp.StatusNotFound, "Not Found")},
	}, hostRead(reads, getHostAction))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/storage/native-tasks/{id}/resolve",
		Summary:     "Resolve native host action conflict",
		Description: "Applies an explicit recovery decision after a native selection exposed an identity conflict.",
		Tags:        hostTags,
		Access:      httpapi.Write,
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Bad Request"),
			documented(nethttp.StatusConflict, "Conflict"),
		},
	}, hostWrite(writes, resolveHostAction))
	httpapi.Register(api, httpapi.Operation{
		Method:   nethttp.MethodPost,
		Path:     "/api/v1/storage/native-tasks/{id}/cancel",
		Summary:  "Cancel native host action",
		Tags:     hostTags,
		Access:   httpapi.Write,
		Problems: []httpapi.Problem{documented(nethttp.StatusConflict, "Conflict")},
	}, hostWrite(writes, cancelHostAction))
}

// errNoAdministrator is legacy adminID answering nil: no signed-in
// administrator. The Admin gate refuses such a caller first, so it is not
// reached through the edge.
var errNoAdministrator = errors.New("administrator identity unavailable")

// adminUser is the signed-in administrator (legacy adminID): false for anyone
// else.
func adminUser(c *httpapi.Call) (int64, bool) {
	if c.Principal == nil || !c.Principal.IsAdmin() {
		return 0, false
	}
	return int64(c.Principal.User), true
}

func nativeCapability(reads HostReads, _ *httpapi.Call, _ *struct{}) (*NativeCapabilityOutput, error) {
	return &NativeCapabilityOutput{Body: NativeHostCapabilityDTO{Available: reads.Capability()}}, nil
}

func listHostActions(reads HostReads, c *httpapi.Call, _ *struct{}) (*HostActionListOutput, error) {
	uid, ok := adminUser(c)
	if !ok {
		return nil, problem.Refuse(problem.AboutForbidden, errNoAdministrator)
	}
	actions, err := reads.ForActor(c.Read.Reader, c.Deadline(wait.ReadSnapshot), uid)
	if err != nil {
		return nil, err
	}
	items := make(httpapi.List[HostActionDTO], 0, len(actions))
	for _, a := range actions {
		items = append(items, hostActionDTO(a))
	}
	return &HostActionListOutput{Body: items}, nil
}

// createHostAction is legacy hostactions.go:90-121: the missing native host is
// refused first, without a key; the actor is the signed-in administrator; any
// other refusal answers the key it ran under.
func createHostAction(writes HostWrites, c *httpapi.Call, in *CreateHostActionInput) (*CreateHostActionOutput, error) {
	body := in.Body
	key := headerKey(in.IdempotencyKey)
	actor, actorUser := "web:admin", (*int64)(nil)
	if uid, ok := adminUser(c); ok {
		actor, actorUser = fmt.Sprintf("web:user:%d", uid), &uid
	}
	created, err := writes.Create(c.Deadline(wait.Lease), storage.HostActionCreate{
		RequestID: key, Kind: storage.HostActionKind(body.Kind), Actor: actor, ActorUserID: actorUser,
		SessionID: strings.TrimSpace(body.SessionID),
		Summary: storage.HostActionSummary{
			Name: strings.TrimSpace(body.Name), Purpose: strings.TrimSpace(body.Purpose),
			StorageLocationID: strings.TrimSpace(body.StorageLocationID), RepositoryID: strings.TrimSpace(body.RepositoryID),
		},
		ExpectedVersion: body.ExpectedVersion,
		TTL:             time.Duration(body.ExpiresInSeconds) * time.Second,
	})
	switch {
	case err == nil:
	case errors.Is(err, ops.ErrNativeHostUnavailable):
		return nil, problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, storage.ErrHostActionConflict):
		return nil, keyed(c, key, problem.Refuse(problem.AboutConflict, err))
	default:
		return nil, keyed(c, key, problem.Refuse(problem.AboutBadRequest, err))
	}
	return &CreateHostActionOutput{IdempotencyKey: key, Body: hostActionDTO(created.Action)}, nil
}

// ownershipFailure is hostActionOwnershipFailure (legacy hostactions.go:209-218):
// another administrator's task is forbidden, a missing one not found. ok is
// false for any other cause.
func ownershipFailure(err error) (problem.Refusal, bool) {
	switch {
	case errors.Is(err, storage.ErrHostActionNotOwned):
		return problem.Refuse(problem.AboutForbidden, err), true
	case errors.Is(err, storage.ErrHostActionNotFound):
		return problem.Refuse(problem.AboutNotFound, err), true
	}
	return problem.Refusal{}, false
}

// hostCaller is the signed-in administrator as the raiser of a resolve or a
// cancel; anyone else is refused as another administrator's caller (legacy
// ownedHostAction with adminID nil), which the Admin gate makes unreachable.
func hostCaller(c *httpapi.Call) (storage.HostCaller, error) {
	uid, ok := adminUser(c)
	if !ok {
		return storage.HostCaller{}, problem.Refuse(problem.AboutForbidden, fmt.Errorf("%w: %w", storage.ErrHostActionNotOwned, errNoAdministrator))
	}
	return storage.AdminCaller(uid), nil
}

// getHostAction is a read: a task id that is not a UUID is a bad request
// (legacy GetHostAction, host_action.go:242-245), then a missing task is not
// found and another administrator's forbidden; it raises no event.
func getHostAction(reads HostReads, c *httpapi.Call, in *HostActionPath) (*HostActionOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	uid, ok := adminUser(c)
	if !ok {
		return nil, problem.Refuse(problem.AboutForbidden, fmt.Errorf("%w: %w", storage.ErrHostActionNotOwned, errNoAdministrator))
	}
	a, err := reads.Get(c.Read.Reader, c.Deadline(wait.ReadSnapshot), aid.String(), uid)
	if err != nil {
		if r, ok := ownershipFailure(err); ok {
			return nil, r
		}
		return nil, httpapi.BadRequest(err)
	}
	return &HostActionOutput{Body: hostActionDTO(a)}, nil
}

// resolveFailure maps a refused decision (legacy: hostActionOwnershipFailure,
// then hostActionResolveFailure, problems.go:151-175): the store's refusals of
// the read first, a missing task 404 and another administrator's 403
// (amendment 534), then the Problems the storage commands use, so the Web
// renders one vocabulary for both transports.
func resolveFailure(err error) problem.Refusal {
	if r, ok := ownershipFailure(err); ok {
		return r
	}
	var consent *storage.RiskConfirmationError
	switch {
	case errors.As(err, &consent):
		r := problem.Refuse(problem.StorageConfirmationRequired, err)
		r.Risks, r.AssessmentToken = append([]string{}, consent.Risks...), problem.Str("")
		return r
	case errors.Is(err, storage.ErrHostActionDecisionNeeded), errors.Is(err, storage.ErrHostActionNotPending):
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, ops.ErrStorageLocationOriginalOnline):
		return problem.Refuse(problem.StorageOriginalOnline, err)
	}
	// The classification's refusal of a re-review is the task's recorded
	// failure, not the classification Problem (legacy host_action.go:575,
	// storage_consent.go:96-110).
	var ref *policy.Refusal
	if errors.As(err, &ref) && ref.Stage == "storage_support" {
		return problem.Refuse(problem.StorageHostActionFailed, err)
	}
	if r, ok := assessmentRefusal(err); ok {
		return r
	}
	// The typed refusals of the reconnect and open commands are the same
	// Problems the HTTP commands answer; the task also records them.
	if r, ok := commandFailure(err); ok {
		return r
	}
	// Any other failure of the resumed command is the task's recorded outcome;
	// the Web reads the task for its reason.
	return problem.Refuse(problem.StorageHostActionFailed, err)
}

// resolveHostAction is legacy hostactions.go:149-158: the id, then the
// decision raised by the calling administrator, whose refusals the store
// decides in the route's old order (a missing task, another's, then the
// decision's own).
func resolveHostAction(writes HostWrites, c *httpapi.Call, in *ResolveHostActionInput) (*HostActionOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	by, err := hostCaller(c)
	if err != nil {
		return nil, err
	}
	a, err := writes.Resolve(c.Deadline(wait.Lease), aid.String(), by, in.Body.Resolution, in.Body.AcknowledgedRisks)
	if err != nil {
		return nil, resolveFailure(err)
	}
	return &HostActionOutput{Body: hostActionDTO(a)}, nil
}

// cancelHostAction is legacy hostactions.go:167-181: a missing task is 404 and
// another administrator's 403 (the store's refusals of the read, amendment
// 534), a task no longer pending 409, anything else 400.
func cancelHostAction(writes HostWrites, c *httpapi.Call, in *HostActionPath) (*HostActionOutput, error) {
	aid, err := parseID(in.ID)
	if err != nil {
		return nil, err
	}
	by, err := hostCaller(c)
	if err != nil {
		return nil, err
	}
	a, err := writes.Cancel(c.Deadline(wait.Lease), aid.String(), by)
	if err == nil {
		return &HostActionOutput{Body: hostActionDTO(a)}, nil
	}
	if r, ok := ownershipFailure(err); ok {
		return nil, r
	}
	if errors.Is(err, storage.ErrHostActionNotPending) {
		return nil, problem.Refuse(problem.AboutConflict, err)
	}
	return nil, problem.Refuse(problem.AboutBadRequest, err)
}

// failureCode is the Problem a failed task's error code names: a code of a
// registered typed row (the refusals the native path shares with the HTTP
// commands) is that Problem, any other the generic host-action failure (legacy
// hostActionFailureDescriptor).
func failureCode(code string) problem.Code {
	code = strings.TrimSpace(code)
	if code == "" || strings.Contains(code, "host-action") {
		return problem.StorageHostActionFailed
	}
	if row, ok := problem.Lookup(problem.Code(code)); ok && row.Typed {
		return row.Code
	}
	return problem.StorageHostActionFailed
}

func reference(code problem.Code, actionID string) *HostActionProblemDTO {
	row, _ := problem.Lookup(code)
	return &HostActionProblemDTO{Type: row.Type, Instance: problem.StableInstance(code, actionID), Retryable: true}
}

func listOf(v []string) httpapi.List[string] {
	if len(v) == 0 {
		return nil
	}
	return append(httpapi.List[string](nil), v...)
}

func hostActionDTO(a storage.HostAction) HostActionDTO {
	var result *HostActionResultDTO
	if a.Result != nil {
		result = &HostActionResultDTO{RepositoryID: a.Result.RepositoryID, StorageLocationID: a.Result.StorageLocationID, Name: a.Result.Name}
		if cf := a.Result.Conflict; cf != nil {
			result.Conflict = &HostActionConflictDTO{
				Type: cf.Type, RepositoryID: cf.RepositoryID, StorageLocationID: cf.StorageLocationID,
				AllowedResolutions: listOf(hostResolutions(cf.Actions)), RiskWarnings: listOf(cf.RiskWarnings),
			}
		}
	}
	var ref *HostActionProblemDTO
	switch a.State {
	case storage.HostActionExpired:
		ref = reference(problem.StorageHostActionExpired, a.ActionID)
	case storage.HostActionFailed:
		ref = reference(failureCode(a.ErrorCode), a.ActionID)
	case storage.HostActionNone, storage.HostActionPending, storage.HostActionRunning, storage.HostActionNeedsDecisionRisk,
		storage.HostActionNeedsDecisionIdentity, storage.HostActionSucceeded, storage.HostActionCancelled:
	}
	var refusal *HostActionRefusalDTO
	if a.Result != nil && a.Result.Refusal != nil {
		r := a.Result.Refusal
		refusal = &HostActionRefusalDTO{Action: r.Action, Blockers: listOf(r.Blockers), Alternatives: listOf(r.Alternatives)}
	}
	return HostActionDTO{
		ID: a.ActionID, RequestID: a.RequestID, Kind: string(a.Kind), Actor: a.Actor,
		Purpose: a.Summary.Purpose, Name: a.Summary.Name, ExpectedVersion: a.ExpectedVersion,
		StorageLocationID: a.Summary.StorageLocationID, RepositoryID: a.Summary.RepositoryID,
		Status: a.State.Status(), Result: result, Problem: ref, Refusal: refusal,
		ExpiresAt: a.ExpiresAt, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt, CompletedAt: a.CompletedAt,
	}
}

// hostResolutions maps a conflict's protocol actions to the resolutions the Web
// sends (legacy HostActionResolutions).
func hostResolutions(actions []string) []string {
	out := make([]string, 0, len(actions))
	for _, a := range actions {
		switch a {
		case "relocate":
			out = append(out, "update_location")
		case "copy":
			out = append(out, "add_separate")
		case "confirm_risk":
			out = append(out, "confirm_risk")
		}
	}
	return out
}
