package storage

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/storage/hostfs"
	"server/internal/storage/pathsemantics"
	"server/internal/storage/storagestate"

	"github.com/google/uuid"
)

type HostActionKind string
type HostActionStatus string

const (
	HostActionAuthorizeStorageLocation HostActionKind = "authorize_storage_location"
	HostActionOpenRepository           HostActionKind = "open_repository"
	HostActionLocateStorageLocation    HostActionKind = "locate_storage_location"
	HostActionLocateRepository         HostActionKind = "locate_repository"

	HostActionPending       HostActionStatus = "pending"
	HostActionRunning       HostActionStatus = "running"
	HostActionNeedsDecision HostActionStatus = "needs_decision"
	HostActionSucceeded     HostActionStatus = "succeeded"
	HostActionFailed        HostActionStatus = "failed"
	HostActionCancelled     HostActionStatus = "cancelled"
	HostActionExpired       HostActionStatus = "expired"
)

var (
	ErrHostActionConflict       = errors.New("host action request ID was reused with a different request")
	ErrHostActionNotPending     = errors.New("host action is not pending")
	ErrHostActionNonceInvalid   = errors.New("host action nonce is invalid")
	ErrHostActionDecisionNeeded = errors.New("host action requires a recovery decision")
)

type HostActionSummary struct {
	Name              string `json:"name,omitempty"`
	Purpose           string `json:"purpose,omitempty"`
	StorageLocationID string `json:"storage_location_id,omitempty"`
	RepositoryID      string `json:"repository_id,omitempty"`
}

// RiskMountChanged is the continuity risk of a reconnect: the selected tree
// sits on a different mount than the one the registration recorded. It joins
// the P1 risk vocabulary for the native review and is acknowledged by code.
const RiskMountChanged StorageRisk = "mount_fingerprint_changed"

type HostActionConflict struct {
	Type              string   `json:"type"`
	RepositoryID      string   `json:"repository_id,omitempty"`
	StorageLocationID string   `json:"storage_location_id,omitempty"`
	RegisteredPath    string   `json:"registered_path,omitempty"`
	RequestedPath     string   `json:"requested_path,omitempty"`
	Actions           []string `json:"actions,omitempty"`
	// RiskWarnings are the stable risk codes of a `storage_risk` decision,
	// the same vocabulary the HTTP create review reports.
	RiskWarnings []string `json:"risk_warnings,omitempty"`
	// Fingerprint binds a `storage_risk` decision to the facts it was made
	// on; an acknowledgement of a different fingerprint is stale. It is a
	// digest, never the facts, and it never crosses the HTTP contract.
	Fingerprint string `json:"fingerprint,omitempty"`
}

// HostActionRefusal is the role-aware policy's verdict when a native action
// was withheld, so the Web renders the same blockers and alternatives it
// would for the HTTP command.
type HostActionRefusal struct {
	Action       string   `json:"action"`
	Blockers     []string `json:"blockers,omitempty"`
	Alternatives []string `json:"alternatives,omitempty"`
}

type HostActionResult struct {
	RepositoryID      string              `json:"repository_id,omitempty"`
	StorageLocationID string              `json:"storage_location_id,omitempty"`
	Name              string              `json:"name,omitempty"`
	Conflict          *HostActionConflict `json:"conflict,omitempty"`
	Refusal           *HostActionRefusal  `json:"refusal,omitempty"`
}

// Host action failure codes that name a registered Problem type. A failed
// action whose ErrorCode is one of these is projected as that Problem rather
// than the generic host-action failure, so a domain reason survives the
// native transport.
const (
	hostActionCodeActionUnavailable    = "storage/action-unavailable"
	hostActionCodeOriginalOnline       = "storage/original-online"
	hostActionCodeIdentityMismatch     = "storage/identity-mismatch"
	hostActionCodeOwnershipUnavailable = "storage/ownership-unavailable"
	hostActionCodeBusy                 = "storage/busy"
	hostActionCodeVolumeUnqualified    = "storage/volume-unqualified"
	hostActionCodeNameCollision        = "storage/name-collision"
	hostActionCodeRepositoryConflict   = "repository/conflict"
)

type HostAction struct {
	ActionID        string
	RequestID       string
	Kind            HostActionKind
	Actor           string
	ActorUserID     *int32
	HostInstanceID  string
	SessionID       string
	Summary         HostActionSummary
	ExpectedVersion uint64
	Status          HostActionStatus
	Result          *HostActionResult
	ErrorCode       string
	ErrorMessage    string
	ExpiresAt       time.Time
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CompletedAt     *time.Time

	// These fields never cross the shared HTTP contract. They are consumed only
	// by the in-process native-host control plane.
	nonce        string
	selectedPath string
	requestHash  string
}

type CreateHostActionInput struct {
	RequestID       string
	Kind            HostActionKind
	Actor           string
	ActorUserID     *int32
	SessionID       string
	Summary         HostActionSummary
	ExpectedVersion uint64
	TTL             time.Duration
}

// NativeHostNonce is intentionally available only to the in-process control
// adapter; HTTP DTOs never call it or serialize the backing field.
func (a HostAction) NativeHostNonce() string { return a.nonce }

func (rm *DefaultRepositoryManager) CreateHostAction(ctx context.Context, input CreateHostActionInput) (HostAction, error) {
	if err := validateHostActionInput(input); err != nil {
		return HostAction{}, err
	}
	requestID := strings.TrimSpace(input.RequestID)
	if requestID == "" {
		requestID = uuid.NewString()
	}
	input.RequestID = requestID
	requestBytes, err := json.Marshal(struct {
		Kind            HostActionKind    `json:"kind"`
		Summary         HostActionSummary `json:"summary"`
		ExpectedVersion uint64            `json:"expected_version"`
		SessionID       string            `json:"session_id"`
	}{input.Kind, input.Summary, input.ExpectedVersion, input.SessionID})
	if err != nil {
		return HostAction{}, fmt.Errorf("encode host action request: %w", err)
	}
	digest := sha256.Sum256(requestBytes)
	requestHash := hex.EncodeToString(digest[:])
	if existing, err := rm.getHostActionByRequestID(ctx, requestID); err == nil {
		if existing.requestHash != requestHash {
			return HostAction{}, ErrHostActionConflict
		}
		return existing, nil
	} else if !errors.Is(err, sql.ErrNoRows) {
		return HostAction{}, err
	}

	nonceBytes := make([]byte, 32)
	if _, err := rand.Read(nonceBytes); err != nil {
		return HostAction{}, fmt.Errorf("generate host action nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes)
	summary, err := json.Marshal(input.Summary)
	if err != nil {
		return HostAction{}, fmt.Errorf("encode host action summary: %w", err)
	}
	ttl := input.TTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if ttl > 30*time.Minute {
		ttl = 30 * time.Minute
	}
	now := time.Now().UTC()
	actionID := uuid.NewString()
	actor := strings.TrimSpace(input.Actor)
	if actor == "" {
		actor = "web:admin"
	}
	_, err = rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		INSERT INTO host_actions (
			action_id, request_id, request_hash, kind, actor, actor_user_id,
			session_id, request_summary, expected_version, nonce, status,
			expires_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'pending', ?, ?, ?)
	`, actionID, requestID, requestHash, input.Kind, actor, input.ActorUserID,
		strings.TrimSpace(input.SessionID), string(summary), input.ExpectedVersion, nonce,
		dbtypes.NewTimestamp(now.Add(ttl)), dbtypes.NewTimestamp(now), dbtypes.NewTimestamp(now))
	if err != nil {
		if existing, readErr := rm.getHostActionByRequestID(ctx, requestID); readErr == nil {
			if existing.requestHash != requestHash {
				return HostAction{}, ErrHostActionConflict
			}
			return existing, nil
		}
		return HostAction{}, fmt.Errorf("create host action: %w", err)
	}
	return rm.GetHostAction(ctx, actionID)
}

func validateHostActionInput(input CreateHostActionInput) error {
	switch input.Kind {
	case HostActionAuthorizeStorageLocation, HostActionOpenRepository:
	case HostActionLocateStorageLocation:
		if _, err := uuid.Parse(strings.TrimSpace(input.Summary.StorageLocationID)); err != nil {
			return fmt.Errorf("locate Storage Location requires a valid storage_location_id: %w", err)
		}
	case HostActionLocateRepository:
		if _, err := uuid.Parse(strings.TrimSpace(input.Summary.RepositoryID)); err != nil {
			return fmt.Errorf("locate repository requires a valid repository_id: %w", err)
		}
	default:
		return fmt.Errorf("unsupported host action kind %q", input.Kind)
	}
	return nil
}

func (rm *DefaultRepositoryManager) GetHostAction(ctx context.Context, id string) (HostAction, error) {
	if _, err := uuid.Parse(strings.TrimSpace(id)); err != nil {
		return HostAction{}, fmt.Errorf("invalid host action id: %w", err)
	}
	return rm.scanHostAction(rm.reader.Statements().QueryRowContext(ctx, hostActionSelect+" WHERE action_id = ?", id))
}

func (rm *DefaultRepositoryManager) getHostActionByRequestID(ctx context.Context, requestID string) (HostAction, error) {
	return rm.scanHostAction(rm.reader.Statements().QueryRowContext(ctx, hostActionSelect+" WHERE request_id = ?", requestID))
}

func (rm *DefaultRepositoryManager) ListPendingHostActions(ctx context.Context) ([]HostAction, error) {
	rows, err := rm.reader.Statements().QueryContext(ctx, hostActionSelect+" WHERE status IN ('pending', 'needs_decision') ORDER BY created_at")
	if err != nil {
		return nil, fmt.Errorf("list pending host actions: %w", err)
	}
	defer rows.Close()
	var actions []HostAction
	for rows.Next() {
		action, err := rm.scanHostAction(rows)
		if err != nil {
			return nil, err
		}
		if action.Status == HostActionExpired {
			continue
		}
		actions = append(actions, action)
	}
	return actions, rows.Err()
}

func (rm *DefaultRepositoryManager) expirePendingHostActions(ctx context.Context) error {
	now := dbtypes.NewTimestamp(time.Now().UTC())
	if _, err := rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		UPDATE host_actions
		SET status = 'expired', error_code = 'expired',
			error_message = 'Native host approval expired', updated_at = ?, completed_at = ?
		WHERE status IN ('pending', 'needs_decision') AND expires_at <= ?
	`, now, now, now); err != nil {
		return fmt.Errorf("expire host actions: %w", err)
	}
	return nil
}

// SetHostActionExpectedVersion binds a pending request to the Desktop storage
// snapshot on which it was presented. Only the native control plane has the
// nonce needed to bind it, and presenting the request again after the
// storage snapshot moved rebinds it: a stale binding is restarted by the
// next presentation, never left un-approvable.
func (rm *DefaultRepositoryManager) SetHostActionExpectedVersion(ctx context.Context, actionID, nonce string, version uint64) (HostAction, error) {
	if version == 0 {
		return HostAction{}, errors.New("expected storage version must be non-zero")
	}
	action, err := rm.GetHostAction(ctx, actionID)
	if err != nil {
		return HostAction{}, err
	}
	if subtle.ConstantTimeCompare([]byte(action.nonce), []byte(strings.TrimSpace(nonce))) != 1 {
		return HostAction{}, ErrHostActionNonceInvalid
	}
	if action.Status != HostActionPending && action.Status != HostActionNeedsDecision {
		return HostAction{}, ErrHostActionNotPending
	}
	if action.ExpectedVersion == version {
		return action, nil
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	result, err := rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		UPDATE host_actions SET expected_version = ?, updated_at = ?
		WHERE action_id = ? AND status IN ('pending', 'needs_decision') AND expires_at > ?
	`, version, now, actionID, now)
	if err != nil {
		return HostAction{}, fmt.Errorf("bind host action expected version: %w", err)
	}
	if rows, _ := result.RowsAffected(); rows != 1 {
		return rm.GetHostAction(ctx, actionID)
	}
	return rm.GetHostAction(ctx, actionID)
}

// RecoverHostActions makes a native operation that was interrupted after it
// was claimed available for approval again. The filesystem/catalog mutations
// reached by ExecuteHostAction are independently idempotent or validate their
// already-applied result, so replay is safer than leaving an eternal `running`
// row that neither Web nor Desktop can finish.
func (rm *DefaultRepositoryManager) RecoverHostActions(ctx context.Context) error {
	now := dbtypes.NewTimestamp(time.Now().UTC())
	if _, err := rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		UPDATE host_actions
		SET status = 'pending', host_instance_id = '', selected_path = NULL,
			error_code = 'interrupted',
			error_message = 'The previous Desktop execution was interrupted; approve the task again',
			updated_at = ?
		WHERE status = 'running'
	`, now); err != nil {
		return fmt.Errorf("recover interrupted host actions: %w", err)
	}
	return rm.expirePendingHostActions(ctx)
}

// ListHostActionsForActor returns durable unfinished work owned by one Web
// actor. It is intentionally actor-scoped so a refreshed browser can recover
// its tasks without exposing another administrator's workflow.
func (rm *DefaultRepositoryManager) ListHostActionsForActor(ctx context.Context, actorUserID int32) ([]HostAction, error) {
	rows, err := rm.reader.Statements().QueryContext(ctx, hostActionSelect+`
		WHERE actor_user_id = ? AND status IN ('pending', 'running', 'needs_decision')
		ORDER BY created_at DESC`, actorUserID)
	if err != nil {
		return nil, fmt.Errorf("list actor host actions: %w", err)
	}
	defer rows.Close()
	var actions []HostAction
	for rows.Next() {
		action, scanErr := rm.scanHostAction(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		if action.Status == HostActionExpired {
			continue
		}
		actions = append(actions, action)
	}
	return actions, rows.Err()
}

// hostActionReview is the shared assessment of a natively selected folder:
// the P1 observation and classification of the exact path the Desktop
// returned, the risks the administrator must acknowledge, and the fingerprint
// an acknowledgement is bound to. It is the native twin of the HTTP create
// review, so both transports refuse and warn on the same facts.
type hostActionReview struct {
	Assessment  StorageAssessment
	Risks       []StorageRisk
	Fingerprint string
}

func (r hostActionReview) Problem() StorageProblemCode { return r.Assessment.Classification.Problem }

// refusalError maps the classification to the typed storage error the HTTP
// create command returns, before any consent is considered.
func (r hostActionReview) refusalError() error {
	return (&CreateTargetAssessment{Assessment: r.Assessment}).RefusalError()
}

// reviewHostActionTarget samples the selected path through the installed
// observer. Authorizing or reconnecting a Storage Location is always outside
// the Default Storage Location; opening or reconnecting a Repository takes
// the kind of the Storage Location that contains the selected folder. A
// reconnect adds the continuity risk when the selected tree sits on a
// different mount than the registration recorded. Nothing here writes.
func (rm *DefaultRepositoryManager) reviewHostActionTarget(ctx context.Context, action HostAction, selectedPath string) hostActionReview {
	nonDefault := true
	expectedRepositoryID := ""
	previousFingerprint := ""
	switch action.Kind {
	case HostActionOpenRepository:
		nonDefault = rm.hostActionPathIsOutsideDefault(ctx, selectedPath)
	case HostActionLocateRepository:
		expectedRepositoryID = strings.TrimSpace(action.Summary.RepositoryID)
		nonDefault = rm.hostActionPathIsOutsideDefault(ctx, selectedPath)
		if repositoryID, err := uuid.Parse(expectedRepositoryID); err == nil {
			if repository, repositoryErr := rm.queries.GetRepository(ctx, repositoryID); repositoryErr == nil {
				if root, rootErr := rm.queries.GetStorageLocation(ctx, repository.StorageLocationID); rootErr == nil {
					previousFingerprint = root.MountFingerprint
				}
			}
		}
	case HostActionLocateStorageLocation:
		if storageLocationID, err := uuid.Parse(strings.TrimSpace(action.Summary.StorageLocationID)); err == nil {
			if root, rootErr := rm.queries.GetStorageLocation(ctx, storageLocationID); rootErr == nil {
				previousFingerprint = root.MountFingerprint
			}
		}
	}
	review := hostActionReview{Assessment: AssessStorageTarget(ctx, rm.observerOrDefault(), selectedPath, nonDefault, expectedRepositoryID)}
	review.Risks = append(review.Risks, review.Assessment.Classification.Risks...)
	if previousFingerprint != "" && review.Problem() == "" {
		if current := hostfs.InspectPathReadOnly(selectedPath).MountFingerprint; current != "" && current != previousFingerprint {
			review.Risks = append(review.Risks, RiskMountChanged)
		}
	}
	review.Fingerprint = hostActionFingerprint(action, selectedPath, review)
	return review
}

func (rm *DefaultRepositoryManager) hostActionPathIsOutsideDefault(ctx context.Context, path string) bool {
	defaultLocation, err := rm.queries.GetDefaultStorageLocation(ctx)
	if err != nil {
		return true
	}
	return !pathIsDirectChild(defaultLocation.Path, path)
}

// hostActionFingerprint is the fact set a native acknowledgement is bound to:
// the task, the selected path, the risk vocabulary, and the marker and mount
// facts that decide the classification. Capacity figures are excluded, so
// free-space drift keeps a review valid while a replaced disk or a changed
// marker always asks again. Only its digest is stored.
func hostActionFingerprint(action HostAction, selectedPath string, review hostActionReview) string {
	risks := RiskCodes(review.Risks)
	sort.Strings(risks)
	observed := review.Assessment.Observation
	fields := []string{
		"lumilio.storage.host-action.v1",
		action.ActionID,
		string(action.Kind),
		filepath.Clean(selectedPath),
		string(review.Assessment.Classification.Support),
		string(review.Assessment.Classification.Problem),
		strings.Join(risks, ","),
		string(observed.Access.State),
		fmt.Sprintf("empty=%t", observed.Empty),
		fmt.Sprintf("placeholder=%t", observed.Placeholder),
		observed.Volume.Filesystem,
		observed.Mount.Platform,
		observed.Mount.MountID,
		observed.Mount.MountSource,
		observed.Mount.MountPath,
		observed.Mount.Device,
		fmt.Sprintf("remote=%t", observed.Mount.Remote),
		fmt.Sprintf("removable=%t", observed.Mount.Removable),
		observed.Mount.CloudProvider,
		string(observed.RootMarker.State),
		observed.RootMarker.UUID,
		string(observed.RepositoryMarker.State),
		observed.RepositoryMarker.UUID,
	}
	digest := sha256.Sum256([]byte(strings.Join(fields, "\x00")))
	return hex.EncodeToString(digest[:])
}

func hostActionProblemMessage(code StorageProblemCode) string {
	switch code {
	case ProblemUnsupportedFilesystem:
		return "The selected folder is on a network or remote filesystem, which this release does not support"
	case ProblemNotMountedVolume:
		return NotMountedVolumeMessage
	case ProblemPermissionDenied:
		return "The Server was denied access to the selected folder"
	case ProblemMaterializationRequired:
		return "The selected folder holds files that must be downloaded first"
	default:
		return "The selected folder could not be observed"
	}
}

func risksFromCodes(codes []string) []StorageRisk {
	risks := make([]StorageRisk, 0, len(codes))
	for _, code := range codes {
		risks = append(risks, StorageRisk(strings.TrimSpace(code)))
	}
	return risks
}

func storageRiskConflict(path string, review hostActionReview) HostActionConflict {
	return HostActionConflict{
		Type: "storage_risk", RequestedPath: path, Actions: []string{"confirm_risk"},
		RiskWarnings: RiskCodes(review.Risks), Fingerprint: review.Fingerprint,
	}
}

// ExecuteHostAction runs a native task on the folder the Desktop chose. The
// first call carries the selected path; a call that resumes a `storage_risk`
// decision carries the acknowledged risk codes instead and re-samples the
// same path, so an acknowledgement given for facts that have since changed
// is stale and a new review is presented. The selected path and the nonce
// never cross the HTTP contract.
func (rm *DefaultRepositoryManager) ExecuteHostAction(ctx context.Context, actionID, nonce, hostInstanceID, selectedPath string, acknowledgedRisks []string) (HostAction, error) {
	action, err := rm.GetHostAction(ctx, actionID)
	if err != nil {
		return HostAction{}, err
	}
	if subtle.ConstantTimeCompare([]byte(action.nonce), []byte(strings.TrimSpace(nonce))) != 1 {
		return HostAction{}, ErrHostActionNonceInvalid
	}
	resumingRiskDecision := action.Status == HostActionNeedsDecision && action.Result != nil &&
		action.Result.Conflict != nil && action.Result.Conflict.Type == "storage_risk"
	if action.Status != HostActionPending && !resumingRiskDecision {
		return HostAction{}, ErrHostActionNotPending
	}
	if resumingRiskDecision {
		reviewed := risksFromCodes(action.Result.Conflict.RiskWarnings)
		if !acknowledgesRisks(acknowledgedRisks, reviewed) {
			return HostAction{}, &StorageRiskConfirmationError{Risks: reviewed}
		}
		selectedPath = action.selectedPath
		if strings.TrimSpace(hostInstanceID) == "" {
			hostInstanceID = action.HostInstanceID
		}
	}
	if !time.Now().UTC().Before(action.ExpiresAt) {
		_ = rm.finishHostAction(ctx, actionID, HostActionExpired, nil, "expired", "Native host approval expired")
		return HostAction{}, ErrHostActionNotPending
	}
	cleanPath, err := CanonicalizeRepositoryPath(selectedPath)
	if err != nil {
		return rm.failHostAction(ctx, actionID, "invalid_path", "The selected directory is unavailable", err)
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	expectedStatus := HostActionPending
	if resumingRiskDecision {
		expectedStatus = HostActionNeedsDecision
	}
	result, err := rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		UPDATE host_actions SET status = 'running', host_instance_id = ?, selected_path = ?, updated_at = ?
		WHERE action_id = ? AND status = ? AND expires_at > ?
	`, strings.TrimSpace(hostInstanceID), cleanPath, now, actionID, expectedStatus, now)
	if err != nil {
		return HostAction{}, fmt.Errorf("claim host action: %w", err)
	}
	if rows, _ := result.RowsAffected(); rows != 1 {
		return HostAction{}, ErrHostActionNotPending
	}

	// The native host goes through the same role-aware policy as the HTTP
	// command: a reconnect the policy withholds is refused with its verdict
	// before the selected folder is even reviewed.
	switch action.Kind {
	case HostActionLocateRepository:
		if current, lookupErr := rm.GetRepository(action.Summary.RepositoryID); lookupErr == nil && current != nil {
			if admitErr := rm.admitReconnect(ctx, *current); admitErr != nil {
				return rm.failHostActionTyped(ctx, actionID, "locate_repository_failed", "Repository could not be reconnected", admitErr)
			}
		}
	case HostActionLocateStorageLocation:
		if current, lookupErr := rm.GetStorageLocation(ctx, action.Summary.StorageLocationID); lookupErr == nil && current != nil {
			if admitErr := rm.admitStorageLocationAction(ctx, *current, LocationActionReconnect); admitErr != nil {
				return rm.failHostActionTyped(ctx, actionID, "locate_storage_location_failed", "Storage Location could not be reconnected", admitErr)
			}
		}
	}
	review := rm.reviewHostActionTarget(ctx, action, cleanPath)
	if review.Problem() != "" {
		return rm.failHostAction(ctx, actionID, string(review.Problem()), hostActionProblemMessage(review.Problem()), review.refusalError())
	}
	if review.Assessment.Observation.Access.State == AccessAbsent {
		// The picker returns folders that exist; one that is gone by the
		// time the task runs is unavailable, never created on its behalf.
		return rm.failHostAction(ctx, actionID, "invalid_path", "The selected directory is unavailable", fmt.Errorf("%w: %s", ErrStorageLocationOffline, cleanPath))
	}
	if len(review.Risks) > 0 {
		if resumingRiskDecision && review.Fingerprint != action.Result.Conflict.Fingerprint {
			// The facts moved under the acknowledgement: present the current
			// review instead of running on consent given for other facts.
			stale, storeErr := rm.storeHostActionConflict(ctx, action, cleanPath, storageRiskConflict(cleanPath, review), ErrStorageAssessmentStale)
			if storeErr != nil {
				return stale, storeErr
			}
			return stale, ErrStorageAssessmentStale
		}
		if !acknowledgesRisks(acknowledgedRisks, review.Risks) {
			return rm.storeHostActionConflict(ctx, action, cleanPath, storageRiskConflict(cleanPath, review), ErrRepositoryRiskConfirmationRequired)
		}
	}
	confirmedRisk := len(review.Risks) > 0

	var actionResult HostActionResult
	switch action.Kind {
	case HostActionAuthorizeStorageLocation:
		root, callErr := rm.AddStorageLocation(ctx, cleanPath, action.Summary.Name,
			LifecycleRequest{RequestID: "host-action:" + action.ActionID, Actor: "desktop_host:" + hostInstanceID, ActorUserID: action.ActorUserID, HostInstanceID: hostInstanceID, ConfirmationType: hostActionConfirmationType(confirmedRisk, "native_directory_selection"), RiskConfirmation: confirmedRisk})
		if callErr != nil {
			var conflict *StorageLocationConflictError
			if errors.As(callErr, &conflict) {
				return rm.storeHostActionConflict(ctx, action, cleanPath, HostActionConflict{
					Type: "storage_location_identity", StorageLocationID: conflict.StorageLocationID,
					RegisteredPath: conflict.RegisteredPath, RequestedPath: conflict.RequestedPath,
					Actions: conflict.Actions,
				}, callErr)
			}
			return rm.failHostActionTyped(ctx, actionID, "storage_location_failed", "Storage Location could not be added", callErr)
		}
		actionResult = HostActionResult{StorageLocationID: root.StorageLocationID.String(), Name: root.Name}
	case HostActionOpenRepository:
		ownerID, callErr := rm.HostOwnerID(ctx)
		if callErr == nil && ownerID == nil {
			callErr = errors.New("Host Owner is unavailable")
		}
		var repositoryID string
		if callErr == nil {
			repository, addErr := rm.OpenRepository(ctx, cleanPath, ownerID, storagestate.RepoRoleRegular,
				LifecycleRequest{RequestID: "host-action-open:" + action.ActionID, Actor: action.Actor, ActorUserID: action.ActorUserID, HostInstanceID: hostInstanceID, ConfirmationType: hostActionConfirmationType(confirmedRisk, "native_directory_selection"), RiskConfirmation: confirmedRisk})
			callErr = addErr
			if repository != nil {
				repositoryID = repository.RepoID.String()
				actionResult = HostActionResult{RepositoryID: repositoryID, Name: repository.Name}
			}
		}
		if callErr != nil {
			var conflict *RepositoryConflictError
			if errors.As(callErr, &conflict) {
				return rm.storeHostActionConflict(ctx, action, cleanPath, HostActionConflict{
					Type: "repository_identity", RepositoryID: conflict.RepositoryID,
					RegisteredPath: conflict.RegisteredPath, RequestedPath: conflict.RequestedPath,
					Actions: conflict.Actions,
				}, callErr)
			}
			return rm.failHostActionTyped(ctx, actionID, "open_repository_failed", "Repository could not be opened", callErr)
		}
	case HostActionLocateStorageLocation:
		root, callErr := rm.ReconnectStorageLocation(ctx, action.Summary.StorageLocationID, cleanPath, LifecycleRequest{
			RequestID: "host-action-reconnect-root:" + action.ActionID, Actor: action.Actor,
			ActorUserID: action.ActorUserID, HostInstanceID: hostInstanceID,
			ConfirmationType: hostActionConfirmationType(confirmedRisk, "native_directory_selection"), RiskConfirmation: confirmedRisk,
		})
		if callErr != nil {
			return rm.failHostActionTyped(ctx, actionID, "locate_storage_location_failed", "Storage Location could not be reconnected", callErr)
		}
		actionResult = HostActionResult{StorageLocationID: root.StorageLocationID.String(), Name: root.Name}
	case HostActionLocateRepository:
		repository, callErr := rm.ReconnectRepository(ctx, action.Summary.RepositoryID, cleanPath, LifecycleRequest{
			RequestID: "host-action-reconnect:" + action.ActionID, Actor: action.Actor,
			ActorUserID: action.ActorUserID, HostInstanceID: hostInstanceID,
			ConfirmationType: hostActionConfirmationType(confirmedRisk, "native_directory_selection"), RiskConfirmation: confirmedRisk,
		})
		if callErr != nil {
			return rm.failHostActionTyped(ctx, actionID, "locate_repository_failed", "Repository could not be reconnected", callErr)
		}
		actionResult = HostActionResult{RepositoryID: repository.RepoID.String(), Name: repository.Name}
	}
	if err := rm.finishHostAction(ctx, actionID, HostActionSucceeded, &actionResult, "", ""); err != nil {
		return HostAction{}, err
	}
	return rm.GetHostAction(ctx, actionID)
}

// ResolveHostAction applies an administrator's decision to a task that stopped
// at a review: the acknowledgement of a `storage_risk` review by its risk
// codes, or the moved-original / independent-copy answer to an identity
// conflict. The answer is applied to the path the Desktop already chose.
func (rm *DefaultRepositoryManager) ResolveHostAction(ctx context.Context, actionID, resolution string, acknowledgedRisks []string) (HostAction, error) {
	action, err := rm.GetHostAction(ctx, actionID)
	if err != nil {
		return HostAction{}, err
	}
	if action.Status != HostActionNeedsDecision || action.Result == nil || action.Result.Conflict == nil {
		return HostAction{}, ErrHostActionDecisionNeeded
	}
	conflict := action.Result.Conflict
	if conflict.Type == "storage_risk" {
		if strings.TrimSpace(resolution) != "confirm_risk" {
			return HostAction{}, &StorageRiskConfirmationError{Risks: risksFromCodes(conflict.RiskWarnings)}
		}
		return rm.ExecuteHostAction(ctx, actionID, action.nonce, action.HostInstanceID, action.selectedPath, acknowledgedRisks)
	}
	protocolAction := ""
	switch strings.TrimSpace(resolution) {
	case "update_location":
		protocolAction = "relocate"
	case "add_separate":
		protocolAction = "copy"
	default:
		return HostAction{}, fmt.Errorf("unsupported host action resolution %q", resolution)
	}
	if !containsString(conflict.Actions, protocolAction) {
		return HostAction{}, fmt.Errorf("resolution %q is not allowed for this conflict", resolution)
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	result, err := rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		UPDATE host_actions SET status = 'running', updated_at = ?
		WHERE action_id = ? AND status = 'needs_decision'
	`, now, actionID)
	if err != nil {
		return HostAction{}, err
	}
	if rows, _ := result.RowsAffected(); rows != 1 {
		return HostAction{}, ErrHostActionDecisionNeeded
	}

	var actionResult HostActionResult
	if conflict.Type == "storage_location_identity" {
		if protocolAction != "relocate" {
			return rm.failHostAction(ctx, actionID, "unsupported_resolution", "A copied Storage Location cannot be registered automatically", nil)
		}
		root, callErr := rm.ReconnectStorageLocation(ctx, conflict.StorageLocationID, action.selectedPath, LifecycleRequest{
			RequestID: "host-action-resolve-reconnect-root:" + action.ActionID, Actor: action.Actor,
			ActorUserID: action.ActorUserID, HostInstanceID: action.HostInstanceID,
			ConfirmationType: "update_location",
		})
		if callErr != nil {
			return rm.failHostActionTyped(ctx, actionID, "resolution_failed", "Storage Location could not be reconnected", callErr)
		}
		actionResult = HostActionResult{StorageLocationID: root.StorageLocationID.String(), Name: root.Name}
	} else {
		var repositoryID string
		if protocolAction == "relocate" {
			repository, callErr := rm.ReconnectRepository(ctx, conflict.RepositoryID, action.selectedPath, LifecycleRequest{
				RequestID: "host-action-resolve-reconnect:" + action.ActionID, Actor: action.Actor,
				ActorUserID: action.ActorUserID, HostInstanceID: action.HostInstanceID,
				ConfirmationType: "update_location",
			})
			if callErr != nil {
				return rm.failHostActionTyped(ctx, actionID, "resolution_failed", "Repository could not be reconnected", callErr)
			}
			repositoryID = repository.RepoID.String()
			actionResult = HostActionResult{RepositoryID: repositoryID, Name: repository.Name}
		} else {
			ownerID, callErr := rm.HostOwnerID(ctx)
			if callErr == nil && ownerID == nil {
				callErr = errors.New("Host Owner is unavailable")
			}
			var repositoryName string
			if callErr == nil {
				repository, copyErr := rm.RegisterRepositoryCopy(ctx, action.selectedPath, ownerID, storagestate.RepoRoleRegular,
					LifecycleRequest{RequestID: "host-action-resolve:" + actionID, Actor: action.Actor,
						ActorUserID: action.ActorUserID, HostInstanceID: action.HostInstanceID,
						ConfirmationType: "independent_identity", RiskConfirmation: true})
				callErr = copyErr
				if repository != nil {
					repositoryID = repository.RepoID.String()
					repositoryName = repository.Name
				}
			}
			if callErr != nil {
				return rm.failHostActionTyped(ctx, actionID, "resolution_failed", "Repository copy could not be added separately", callErr)
			}
			actionResult = HostActionResult{RepositoryID: repositoryID, Name: repositoryName}
		}
	}
	if err := rm.finishHostAction(ctx, actionID, HostActionSucceeded, &actionResult, "", ""); err != nil {
		return HostAction{}, err
	}
	return rm.GetHostAction(ctx, actionID)
}

func hostActionConfirmationType(riskConfirmed bool, fallback string) string {
	if riskConfirmed {
		return "storage_risk_confirmed"
	}
	return fallback
}

// failHostActionTyped records a failed task whose cause is a typed storage
// refusal under that refusal's Problem code, keeping the policy verdict's
// blockers and alternatives, so the Web presents the same reason the HTTP
// command would. Other causes keep the task-specific fallback code.
func (rm *DefaultRepositoryManager) failHostActionTyped(ctx context.Context, actionID, fallbackCode, message string, cause error) (HostAction, error) {
	code := fallbackCode
	var refusal *HostActionRefusal
	var unavailable *RepositoryActionUnavailableError
	var locationUnavailable *StorageLocationActionUnavailableError
	var collision *PathKeyCollisionError
	switch {
	case errors.As(cause, &unavailable):
		code = hostActionCodeActionUnavailable
		refusal = &HostActionRefusal{
			Action: string(unavailable.Action), Blockers: BlockerCodes(unavailable.Blockers),
			Alternatives: AlternativeCodes(unavailable.Alternatives),
		}
	case errors.As(cause, &locationUnavailable):
		code = hostActionCodeActionUnavailable
		refusal = &HostActionRefusal{
			Action: string(locationUnavailable.Action), Blockers: BlockerCodes(locationUnavailable.Blockers),
			Alternatives: AlternativeCodes(locationUnavailable.Alternatives),
		}
	case errors.Is(cause, ErrRepositoryOriginalOnline), errors.Is(cause, ErrStorageLocationOriginalOnline):
		code = hostActionCodeOriginalOnline
	case errors.Is(cause, ErrRepositoryIDMismatch):
		code = hostActionCodeIdentityMismatch
	case errors.Is(cause, ErrRepositoryOwnershipUnavailable):
		code = hostActionCodeOwnershipUnavailable
	case errors.Is(cause, ErrRepositoryBusy):
		code = hostActionCodeBusy
	case errors.Is(cause, pathsemantics.ErrUnqualified):
		code = hostActionCodeVolumeUnqualified
	case errors.As(cause, &collision):
		code = hostActionCodeNameCollision
	}
	var result *HostActionResult
	if refusal != nil {
		result = &HostActionResult{Refusal: refusal}
	}
	if err := rm.finishHostAction(ctx, actionID, HostActionFailed, result, code, message); err != nil {
		return HostAction{}, err
	}
	action, err := rm.GetHostAction(ctx, actionID)
	if err != nil {
		return HostAction{}, err
	}
	return action, cause
}

func (rm *DefaultRepositoryManager) CancelHostAction(ctx context.Context, actionID string) (HostAction, error) {
	now := dbtypes.NewTimestamp(time.Now().UTC())
	result, err := rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		UPDATE host_actions
		SET status = 'cancelled', error_code = 'cancelled', error_message = 'Cancelled by administrator',
			updated_at = ?, completed_at = ?
		WHERE action_id = ? AND status IN ('pending', 'needs_decision') AND expires_at > ?
	`, now, now, actionID, now)
	if err != nil {
		return HostAction{}, err
	}
	if rows, _ := result.RowsAffected(); rows != 1 {
		return HostAction{}, ErrHostActionNotPending
	}
	return rm.GetHostAction(ctx, actionID)
}

func (rm *DefaultRepositoryManager) storeHostActionConflict(ctx context.Context, action HostAction, selectedPath string, conflict HostActionConflict, cause error) (HostAction, error) {
	result := HostActionResult{Conflict: &conflict}
	if len(conflict.Actions) == 0 {
		return rm.failHostAction(ctx, action.ActionID, "duplicate_identity_online", "The original and selected copy are both online", cause)
	}
	encoded, err := json.Marshal(result)
	if err != nil {
		return HostAction{}, err
	}
	code, message := "identity_conflict", "A repository or Storage Location identity is already registered"
	if conflict.Type == "storage_risk" {
		code, message = "risk_confirmation", "Storage risks must be acknowledged before continuing"
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	_, err = rm.writer.ExecContext(ctx, catalogtx.OperationRepositoryHostActionMutation, `
		UPDATE host_actions
		SET status = 'needs_decision', selected_path = ?, result = ?,
			error_code = ?, error_message = ?, updated_at = ?
		WHERE action_id = ?
	`, selectedPath, string(encoded), code, message, now, action.ActionID)
	if err != nil {
		return HostAction{}, err
	}
	return rm.GetHostAction(ctx, action.ActionID)
}

func (rm *DefaultRepositoryManager) failHostAction(ctx context.Context, actionID, code, message string, cause error) (HostAction, error) {
	if cause != nil && strings.TrimSpace(message) == "" {
		message = cause.Error()
	}
	if err := rm.finishHostAction(ctx, actionID, HostActionFailed, nil, code, message); err != nil {
		return HostAction{}, err
	}
	action, err := rm.GetHostAction(ctx, actionID)
	if err != nil {
		return HostAction{}, err
	}
	if cause != nil {
		return action, cause
	}
	return action, errors.New(message)
}

func (rm *DefaultRepositoryManager) finishHostAction(ctx context.Context, actionID string, status HostActionStatus, result *HostActionResult, code, message string) error {
	var encoded any
	if result != nil {
		data, err := json.Marshal(result)
		if err != nil {
			return err
		}
		encoded = string(data)
	}
	now := dbtypes.NewTimestamp(time.Now().UTC())
	tx, err := rm.writer.BeginTx(ctx, catalogtx.OperationRepositoryHostActionFinish, nil)
	if err != nil {
		return fmt.Errorf("begin host action completion: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	action, err := rm.scanHostAction(tx.QueryRowContext(ctx, hostActionSelect+" WHERE action_id = ?", actionID))
	if err != nil {
		return err
	}
	updateResult, err := tx.ExecContext(ctx, `
		UPDATE host_actions
		SET status = ?, result = ?, error_code = NULLIF(?, ''), error_message = NULLIF(?, ''),
			updated_at = ?, completed_at = ?
		WHERE action_id = ? AND status NOT IN ('succeeded', 'failed', 'cancelled', 'expired')
	`, status, encoded, code, message, now, now, actionID)
	if err != nil {
		return err
	}
	if changed, _ := updateResult.RowsAffected(); changed == 0 {
		return tx.Commit()
	}
	if _, err := recordLifecycleAuditWithQueries(ctx, rm.queries.WithTx(tx.Raw()), hostActionAuditInput(action, status, result, code, message)); err != nil {
		return err
	}
	return tx.Commit()
}

func hostActionAuditInput(action HostAction, status HostActionStatus, result *HostActionResult, code, message string) LifecycleAuditInput {
	targetType, targetID := "runtime_config", ""
	switch action.Kind {
	case HostActionAuthorizeStorageLocation, HostActionLocateStorageLocation:
		targetType, targetID = "storage_location", action.Summary.StorageLocationID
	case HostActionOpenRepository, HostActionLocateRepository:
		targetType, targetID = "repository", action.Summary.RepositoryID
	}
	if result != nil {
		if result.StorageLocationID != "" {
			targetType, targetID = "storage_location", result.StorageLocationID
		}
		if result.RepositoryID != "" {
			targetType, targetID = "repository", result.RepositoryID
		}
	}
	confirmation := "native_directory_selection"
	oldPath := ""
	if action.Result != nil && action.Result.Conflict != nil {
		oldPath = action.Result.Conflict.RegisteredPath
		confirmation = "update_location"
		if action.Result.Conflict.Type == "storage_risk" {
			confirmation = "storage_risk_confirmed"
		} else if result != nil && action.Result.Conflict.RepositoryID != "" && result.RepositoryID != action.Result.Conflict.RepositoryID {
			confirmation = "independent_identity"
		}
	}
	auditResult := AuditResultRejected
	if status == HostActionSucceeded {
		auditResult = AuditResultSucceeded
	} else if status == HostActionFailed {
		auditResult = AuditResultFailed
	}
	return LifecycleAuditInput{
		Actor: action.Actor, ActorUserID: action.ActorUserID, HostInstanceID: action.HostInstanceID,
		RequestID: action.RequestID, OperationID: action.ActionID, Action: string(action.Kind),
		TargetType: targetType, TargetID: targetID, Source: "desktop_host", ConfirmationType: confirmation,
		OldPath: oldPath, NewPath: action.selectedPath, Result: auditResult, FailureStage: code,
		Details: map[string]any{"host_action_status": status, "message": message, "expected_version": action.ExpectedVersion},
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

const hostActionSelect = `
	SELECT action_id, request_id, request_hash, kind, actor, actor_user_id,
		host_instance_id, session_id, request_summary, expected_version,
		nonce, status, selected_path, result, error_code, error_message,
		expires_at, created_at, updated_at, completed_at
	FROM host_actions`

type hostActionScanner interface {
	Scan(...any) error
}

func (rm *DefaultRepositoryManager) scanHostAction(row hostActionScanner) (HostAction, error) {
	var action HostAction
	var actorUserID sql.NullInt64
	var expectedVersion int64
	var summary string
	var selectedPath, result, errorCode, errorMessage sql.NullString
	var expiresAt, createdAt, updatedAt dbtypes.Timestamp
	var completedAt dbtypes.Timestamp
	if err := row.Scan(
		&action.ActionID, &action.RequestID, &action.requestHash, &action.Kind, &action.Actor, &actorUserID,
		&action.HostInstanceID, &action.SessionID, &summary, &expectedVersion,
		&action.nonce, &action.Status, &selectedPath, &result, &errorCode, &errorMessage,
		&expiresAt, &createdAt, &updatedAt, &completedAt,
	); err != nil {
		return HostAction{}, err
	}
	if actorUserID.Valid {
		value := int32(actorUserID.Int64)
		action.ActorUserID = &value
	}
	if expectedVersion >= 0 {
		action.ExpectedVersion = uint64(expectedVersion)
	}
	if err := json.Unmarshal([]byte(summary), &action.Summary); err != nil {
		return HostAction{}, fmt.Errorf("decode host action summary: %w", err)
	}
	if selectedPath.Valid {
		action.selectedPath = selectedPath.String
	}
	if result.Valid {
		var decoded HostActionResult
		if err := json.Unmarshal([]byte(result.String), &decoded); err != nil {
			return HostAction{}, fmt.Errorf("decode host action result: %w", err)
		}
		action.Result = &decoded
	}
	action.ErrorCode = errorCode.String
	action.ErrorMessage = errorMessage.String
	action.ExpiresAt = expiresAt.Time
	action.CreatedAt = createdAt.Time
	action.UpdatedAt = updatedAt.Time
	if completedAt.Valid {
		value := completedAt.Time
		action.CompletedAt = &value
	}
	if (action.Status == HostActionPending || action.Status == HostActionNeedsDecision) &&
		!time.Now().UTC().Before(action.ExpiresAt) {
		action.Status = HostActionExpired
		action.ErrorCode = "expired"
		action.ErrorMessage = "Native host approval expired"
		completedAt := action.ExpiresAt
		action.CompletedAt = &completedAt
	}
	return action, nil
}
