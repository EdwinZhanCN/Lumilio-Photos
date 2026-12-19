package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// HostActionKind is what a native task does with the folder the Desktop picks.
type HostActionKind string

// The kinds.
const (
	HostActionAuthorizeStorageLocation HostActionKind = "authorize_storage_location"
	HostActionOpenRepository           HostActionKind = "open_repository"
	HostActionLocateStorageLocation    HostActionKind = "locate_storage_location"
	HostActionLocateRepository         HostActionKind = "locate_repository"
)

// The status column's spellings. `needs_decision` is two states of the
// machine, told apart by the stored conflict's type.
const (
	StatusPending       = "pending"
	StatusHostRunning   = "running"
	StatusNeedsDecision = "needs_decision"
	StatusSucceeded     = "succeeded"
	StatusHostFailed    = "failed"
	StatusCancelled     = "cancelled"
	StatusExpired       = "expired"
)

// ConflictStorageRisk is the conflict type of a risk pause.
const ConflictStorageRisk = "storage_risk"

// The TTL of a task.
const (
	HostActionDefaultTTL = 10 * time.Minute
	HostActionMaxTTL     = 30 * time.Minute
)

// HostActionSummary is what a task is about.
type HostActionSummary struct {
	Name              string `json:"name,omitempty"`
	Purpose           string `json:"purpose,omitempty"`
	StorageLocationID string `json:"storage_location_id,omitempty"`
	RepositoryID      string `json:"repository_id,omitempty"`
}

// HostActionConflict is the decision a task stopped at.
type HostActionConflict struct {
	Type              string   `json:"type"`
	RepositoryID      string   `json:"repository_id,omitempty"`
	StorageLocationID string   `json:"storage_location_id,omitempty"`
	RegisteredPath    string   `json:"registered_path,omitempty"`
	RequestedPath     string   `json:"requested_path,omitempty"`
	Actions           []string `json:"actions,omitempty"`
	RiskWarnings      []string `json:"risk_warnings,omitempty"`
	// Fingerprint binds a risk decision to the facts it was made on; it is a
	// digest and never crosses the HTTP contract.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// HostActionRefusal is the policy's verdict when a native action was withheld.
type HostActionRefusal struct {
	Action       string   `json:"action"`
	Blockers     []string `json:"blockers,omitempty"`
	Alternatives []string `json:"alternatives,omitempty"`
}

// HostActionResult is the stored result of a task.
type HostActionResult struct {
	RepositoryID      string              `json:"repository_id,omitempty"`
	StorageLocationID string              `json:"storage_location_id,omitempty"`
	Name              string              `json:"name,omitempty"`
	Conflict          *HostActionConflict `json:"conflict,omitempty"`
	Refusal           *HostActionRefusal  `json:"refusal,omitempty"`
}

// HostActionCreate is the request that creates a task.
type HostActionCreate struct {
	RequestID       string
	Kind            HostActionKind
	Actor           string
	ActorUserID     *int64
	SessionID       string
	Summary         HostActionSummary
	ExpectedVersion uint64
	TTL             time.Duration
}

// ValidateHostActionCreate refuses a malformed request the way the old create
// did: an unknown kind, or a locate without the id it locates.
func ValidateHostActionCreate(in HostActionCreate) error {
	switch in.Kind {
	case HostActionAuthorizeStorageLocation, HostActionOpenRepository:
	case HostActionLocateStorageLocation:
		if !validUUID(in.Summary.StorageLocationID) {
			return fmt.Errorf("%w: locate Storage Location requires a valid storage_location_id", ErrHostActionInvalid)
		}
	case HostActionLocateRepository:
		if !validUUID(in.Summary.RepositoryID) {
			return fmt.Errorf("%w: locate repository requires a valid repository_id", ErrHostActionInvalid)
		}
	default:
		return fmt.Errorf("%w: unsupported kind %q", ErrHostActionInvalid, in.Kind)
	}
	return nil
}

func validUUID(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		switch {
		case i == 8 || i == 13 || i == 18 || i == 23:
			if c != '-' {
				return false
			}
		case c >= '0' && c <= '9', c >= 'a' && c <= 'f', c >= 'A' && c <= 'F':
		default:
			return false
		}
	}
	return true
}

// HostActionTTL clamps a requested TTL: ten minutes when unset, at most
// thirty.
func HostActionTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return HostActionDefaultTTL
	}
	if ttl > HostActionMaxTTL {
		return HostActionMaxTTL
	}
	return ttl
}

// HostActionRequestHash is the digest a repeated request id is compared by:
// the kind, summary, expected version and session, as the old create hashed.
func HostActionRequestHash(in HostActionCreate) (string, error) {
	b, err := json.Marshal(struct {
		Kind            HostActionKind    `json:"kind"`
		Summary         HostActionSummary `json:"summary"`
		ExpectedVersion uint64            `json:"expected_version"`
		SessionID       string            `json:"session_id"`
	}{in.Kind, in.Summary, in.ExpectedVersion, in.SessionID})
	if err != nil {
		return "", fmt.Errorf("encode host action request: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// HostActionStateOf is the state of host-action a stored status is; a
// `needs_decision` row is a risk pause when its conflict says `storage_risk`
// and an identity pause otherwise.
func HostActionStateOf(status string, result *HostActionResult) (HostActionState, error) {
	switch status {
	case StatusPending:
		return HostActionPending, nil
	case StatusHostRunning:
		return HostActionRunning, nil
	case StatusNeedsDecision:
		if result != nil && result.Conflict != nil && result.Conflict.Type == ConflictStorageRisk {
			return HostActionNeedsDecisionRisk, nil
		}
		return HostActionNeedsDecisionIdentity, nil
	case StatusSucceeded:
		return HostActionSucceeded, nil
	case StatusHostFailed:
		return HostActionFailed, nil
	case StatusCancelled:
		return HostActionCancelled, nil
	case StatusExpired:
		return HostActionExpired, nil
	}
	return "", fmt.Errorf("storage: unknown host action status %q", status)
}

// Status is the status column a state is stored as.
func (s HostActionState) Status() string {
	switch s {
	case HostActionNeedsDecisionRisk, HostActionNeedsDecisionIdentity:
		return StatusNeedsDecision
	case HostActionNone, HostActionPending, HostActionRunning, HostActionSucceeded, HostActionFailed, HostActionCancelled, HostActionExpired:
	}
	return string(s)
}

// Terminal reports a state no event changes.
func (s HostActionState) Terminal() bool {
	return s == HostActionSucceeded || s == HostActionFailed || s == HostActionCancelled || s == HostActionExpired
}

// ProjectHostAction is the state a reader sees: a pending or deciding row
// past its expiry reads as expired whether or not it is stored so yet (event
// L on every read).
func ProjectHostAction(s HostActionState, expiresAt, now time.Time) HostActionState {
	if (s == HostActionPending || s == HostActionNeedsDecisionRisk || s == HostActionNeedsDecisionIdentity) && !now.Before(expiresAt) {
		return HostActionExpired
	}
	return s
}

// Resolution is what an administrator answers a stopped task with.
type Resolution string

// The answers, and the protocol action each identity answer runs.
const (
	ResolutionConfirmRisk    Resolution = "confirm_risk"
	ResolutionUpdateLocation Resolution = "update_location"
	ResolutionAddSeparate    Resolution = "add_separate"
)

// ResolveEvent decides which column of host-action a resolution is, for a
// task in state s with its conflict: confirm_risk on a risk pause is E (F
// when a reported risk is not acknowledged), an identity answer the conflict
// allows is G, and any other is G2 (or F's refusal on a risk pause).
func ResolveEvent(s HostActionState, conflict *HostActionConflict, resolution Resolution, ackedAll bool) HostActionEvent {
	switch s {
	case HostActionNeedsDecisionRisk:
		if resolution != ResolutionConfirmRisk || !ackedAll {
			return HostActionOnFResumeRiskNotAcked
		}
		return HostActionOnEResumeRiskAcked
	case HostActionNeedsDecisionIdentity:
		protocol := ""
		switch resolution {
		case ResolutionUpdateLocation:
			protocol = "relocate"
		case ResolutionAddSeparate:
			protocol = "copy"
		case ResolutionConfirmRisk:
		}
		if protocol != "" && conflict != nil {
			for _, a := range conflict.Actions {
				if a == protocol {
					return HostActionOnGResolveIdentity
				}
			}
		}
		return HostActionOnG2ResolveIdentityNotAllowed
	case HostActionNone, HostActionPending, HostActionRunning, HostActionSucceeded, HostActionFailed, HostActionCancelled, HostActionExpired:
	}
	return HostActionOnEResumeRiskAcked // not at a decision: the table refuses it
}

// AcknowledgesRisks reports whether every reported risk code is acknowledged.
func AcknowledgesRisks(acknowledged, reported []string) bool {
	have := map[string]bool{}
	for _, a := range acknowledged {
		have[strings.TrimSpace(a)] = true
	}
	for _, r := range reported {
		if !have[r] {
			return false
		}
	}
	return true
}

// HostAction is one native task as the catalog records it. Nonce and
// SelectedPath never cross the HTTP contract: they are for the in-process
// native-host control plane only.
type HostAction struct {
	ActionID        string
	RequestID       string
	RequestHash     string
	Kind            HostActionKind
	Actor           string
	ActorUserID     *int64
	HostInstanceID  string
	SessionID       string
	Summary         HostActionSummary
	ExpectedVersion uint64
	Nonce           string
	// Status is the stored column; State is the machine's state with the
	// expiry projected at the reading's instant (event L on every read).
	Status       string
	State        HostActionState
	SelectedPath string
	Result       *HostActionResult
	ErrorCode    string
	ErrorMessage string
	ExpiresAt    time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
	CompletedAt  *time.Time
}

// RiskConfirmationError is a native resume or a resolution that left a
// reported risk unacknowledged (`storage/confirmation-required`).
type RiskConfirmationError struct{ Risks []string }

func (e *RiskConfirmationError) Error() string {
	return "storage risks must be acknowledged: " + strings.Join(e.Risks, ", ")
}

// HostActionAudit is the audit event the settling of a task writes: the
// task's kind is the action, the target is read from its summary and result,
// and the confirmation from the conflict it stopped at.
func HostActionAudit(a HostAction, status string, result *HostActionResult, code, message string) AuditInput {
	targetType, targetID := "runtime_config", ""
	switch a.Kind {
	case HostActionAuthorizeStorageLocation, HostActionLocateStorageLocation:
		targetType, targetID = "storage_location", a.Summary.StorageLocationID
	case HostActionOpenRepository, HostActionLocateRepository:
		targetType, targetID = "repository", a.Summary.RepositoryID
	}
	if result != nil {
		if result.StorageLocationID != "" {
			targetType, targetID = "storage_location", result.StorageLocationID
		}
		if result.RepositoryID != "" {
			targetType, targetID = "repository", result.RepositoryID
		}
	}
	confirmation, oldPath := "native_directory_selection", ""
	if a.Result != nil && a.Result.Conflict != nil {
		oldPath = a.Result.Conflict.RegisteredPath
		confirmation = "update_location"
		switch {
		case a.Result.Conflict.Type == ConflictStorageRisk:
			confirmation = "storage_risk_confirmed"
		case result != nil && a.Result.Conflict.RepositoryID != "" && result.RepositoryID != a.Result.Conflict.RepositoryID:
			confirmation = "independent_identity"
		}
	}
	auditResult := AuditResultRejected
	switch status {
	case StatusSucceeded:
		auditResult = AuditResultSucceeded
	case StatusHostFailed:
		auditResult = AuditResultFailed
	}
	return AuditInput{
		Actor: a.Actor, ActorUserID: a.ActorUserID, HostInstanceID: a.HostInstanceID,
		RequestID: a.RequestID, OperationID: a.ActionID, Action: string(a.Kind),
		TargetType: targetType, TargetID: targetID, Source: "desktop_host", ConfirmationType: confirmation,
		OldPath: oldPath, NewPath: a.SelectedPath, Result: auditResult, FailureStage: code,
		Details: map[string]any{"host_action_status": status, "message": message, "expected_version": a.ExpectedVersion},
	}
}

// HostActionStateStored is the state of a task as its status column says,
// without the expiry projection.
func HostActionStateStored(a HostAction) HostActionState {
	s, err := HostActionStateOf(a.Status, a.Result)
	if err != nil {
		return a.State
	}
	return s
}

// HostCaller is who raises a request event of host-action: an administrator,
// by user id, through the resolve and cancel routes, or the Desktop, whose
// cancel and execute check no owner (E119).
type HostCaller struct {
	desktop bool
	userID  int64
}

// AdminCaller is the administrator userID calling a route.
func AdminCaller(userID int64) HostCaller { return HostCaller{userID: userID} }

// DesktopCaller is the Desktop's control plane.
func DesktopCaller() HostCaller { return HostCaller{desktop: true} }

// Desktop reports the Desktop's control plane.
func (c HostCaller) Desktop() bool { return c.desktop }

// owns is the fact the owner refusal decides on: the Desktop, or the
// administrator who created the task (legacy ownedHostAction,
// api/storage/hostactions.go:184-207; a task whose actor is gone has none).
func (c HostCaller) owns(a HostAction) bool {
	return c.desktop || (a.ActorUserID != nil && *a.ActorUserID == c.userID)
}

// DecideHostActionCreate is the create of a task (POST native-tasks) after
// the read by request id: no row is `(none)` x N Create, whose one outcome is
// the state the row is inserted in; a row of the same request is A, which
// answers it unchanged; a row of another request is B's refusal,
// ErrHostActionConflict.
func DecideHostActionCreate(found bool, existing HostActionState, sameRequest bool) (HostActionState, error) {
	if !found {
		return StepCreate(HostActionTable, HostActionNone, HostActionOnNCreate, nil)
	}
	if !sameRequest {
		return existing, StepRefusal(HostActionTable, existing, HostActionOnBCreateConflict, "ErrHostActionConflict", ErrHostActionConflict)
	}
	if err := Take(HostActionTable, existing, HostActionOnACreateReplay, existing); err != nil {
		return existing, err
	}
	return existing, nil
}

// DecideHostActionMiss is event ev on an action id that names no row: the
// `(none)` row's cell. A refusal is ErrHostActionNotFound joined with it,
// except the Desktop's cancel, whose statement matched no row and answered
// ErrHostActionNotPending (host_action.go:835-837). A cell `-> (none)`
// answers nil: nothing is written.
func DecideHostActionMiss(ev HostActionEvent, c HostCaller) error {
	notFound := ErrHostActionNotFound
	if ev == HostActionOnHCancel && c.desktop {
		notFound = ErrHostActionNotPending
	}
	return StepAbsent(HostActionTable, HostActionNone, ev, notFound)
}

// DecideHostActionNonce is the nonce refusal of the Desktop's bind and execute
// (C, D, and E or F on a risk pause): the first refusal after the Desktop's
// read (host_action.go:299-301, :514-516). ok is the nonce's comparison.
func DecideHostActionNonce(from HostActionState, ev HostActionEvent, ok bool) error {
	if ok {
		return nil
	}
	return StepRefusal(HostActionTable, from, ev, "ErrHostActionNonceInvalid", ErrHostActionNonceInvalid)
}

// DecideHostActionOwner is the owner refusal of the resolve and cancel routes
// (E, F, G, G2, H): the first refusal after the route's read
// (api/storage/hostactions.go:150-152, :168-170). The Desktop is not refused.
func DecideHostActionOwner(a HostAction, ev HostActionEvent, c HostCaller) error {
	if c.owns(a) {
		return nil
	}
	return StepRefusal(HostActionTable, a.State, ev, "ErrHostActionNotOwned", ErrHostActionNotOwned)
}
