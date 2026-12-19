package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine host-action (DESIGN 5.3): the cells of
// migration/design/machines/host-action.md, checked cell by cell by tabletest.Conform.

// HostActionState is a state of host-action; its text is the row label of the machine file.
type HostActionState string

// HostActionEvent is an event of host-action; its text is the column of the machine file.
type HostActionEvent string

// States of host-action.
const (
	HostActionNone                  HostActionState = "(none)"
	HostActionPending               HostActionState = "pending"
	HostActionRunning               HostActionState = "running"
	HostActionNeedsDecisionRisk     HostActionState = "needs_decision_risk"
	HostActionNeedsDecisionIdentity HostActionState = "needs_decision_identity"
	HostActionSucceeded             HostActionState = "succeeded"
	HostActionFailed                HostActionState = "failed"
	HostActionCancelled             HostActionState = "cancelled"
	HostActionExpired               HostActionState = "expired"
)

// Events of host-action.
const (
	HostActionOnACreateReplay               HostActionEvent = "A CreateReplay"
	HostActionOnBCreateConflict             HostActionEvent = "B CreateConflict"
	HostActionOnCBindVersion                HostActionEvent = "C BindVersion"
	HostActionOnDNativeExecute              HostActionEvent = "D NativeExecute"
	HostActionOnEResumeRiskAcked            HostActionEvent = "E ResumeRiskAcked"
	HostActionOnFResumeRiskNotAcked         HostActionEvent = "F ResumeRiskNotAcked"
	HostActionOnGResolveIdentity            HostActionEvent = "G ResolveIdentity"
	HostActionOnG2ResolveIdentityNotAllowed HostActionEvent = "G2 ResolveIdentityNotAllowed"
	HostActionOnHCancel                     HostActionEvent = "H Cancel"
	HostActionOnIRunSucceeds                HostActionEvent = "I RunSucceeds"
	HostActionOnJRunFails                   HostActionEvent = "J RunFails"
	HostActionOnK1RunStopsForRisk           HostActionEvent = "K1 RunStopsForRisk"
	HostActionOnK2RunStopsForIdentity       HostActionEvent = "K2 RunStopsForIdentity"
	HostActionOnLTTLElapses                 HostActionEvent = "L TTLElapses"
	HostActionOnMRestartRecovery            HostActionEvent = "M RestartRecovery"
	HostActionOnCancelDuringRun             HostActionEvent = "cancel-during-run"
	HostActionOnNCreate                     HostActionEvent = "N Create"
)

var hostActionTableStates = []HostActionState{HostActionNone, HostActionPending, HostActionRunning, HostActionNeedsDecisionRisk, HostActionNeedsDecisionIdentity, HostActionSucceeded, HostActionFailed, HostActionCancelled, HostActionExpired}
var hostActionTableEvents = []HostActionEvent{HostActionOnACreateReplay, HostActionOnBCreateConflict, HostActionOnCBindVersion, HostActionOnDNativeExecute, HostActionOnEResumeRiskAcked, HostActionOnFResumeRiskNotAcked, HostActionOnGResolveIdentity, HostActionOnG2ResolveIdentityNotAllowed, HostActionOnHCancel, HostActionOnIRunSucceeds, HostActionOnJRunFails, HostActionOnK1RunStopsForRisk, HostActionOnK2RunStopsForIdentity, HostActionOnLTTLElapses, HostActionOnMRestartRecovery, HostActionOnCancelDuringRun, HostActionOnNCreate}

// The owner and nonce refusals of host-action (amendment 534). Each is the
// first refusal of its cell for the caller it names: the owner refusal after
// the route's read, the nonce refusal after the Desktop's read
// (api/storage/hostactions.go:150-152,168-170,184-207; host_action.go:299-301,514-516).
const (
	hostActionOwnerRefusal        = "ErrHostActionNotOwned -> 403: the resolve route only, the caller is not the row's actor_user_id or the row has none"
	hostActionCancelOwnerRefusal  = "ErrHostActionNotOwned -> 403: the cancel route only, the caller is not the row's actor_user_id or the row has none, and the Desktop's cancel checks no owner, E119"
	hostActionDesktopNonceRefusal = "ErrHostActionNonceInvalid: the Desktop's nonce is not the row's, nothing written"
	hostActionExecuteNonceRefusal = "ErrHostActionNonceInvalid: the native execute only, the Desktop's nonce is not the row's"
)

// HostActionTable is migration/design/machines/host-action.md.
var HostActionTable = table.New("host-action", hostActionTableStates, hostActionTableEvents,
	// (none)
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnACreateReplay, "not-applicable: a request id that names no row is N Create"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnBCreateConflict, "not-applicable: a request id that names no row is N Create"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnCBindVersion, "ErrHostActionNotFound: no row, the Desktop's read misses"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnDNativeExecute, "ErrHostActionNotFound: no row, the Desktop's read misses"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnEResumeRiskAcked, "ErrHostActionNotFound -> 404: no row, the resolve route's read or the native execute's misses"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnFResumeRiskNotAcked, "ErrHostActionNotFound -> 404: no row, the resolve route's read or the native execute's misses"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnGResolveIdentity, "ErrHostActionNotFound -> 404: no row, the resolve route's read misses"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnG2ResolveIdentityNotAllowed, "ErrHostActionNotFound -> 404: no row, the resolve route's read misses"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnHCancel, "ErrHostActionNotFound -> 404: no row, the cancel route's read misses, and the Desktop's cancel statement matches no row and answers ErrHostActionNotPending"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnIRunSucceeds, "not-applicable: no run without a claimed row"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnJRunFails, "not-applicable: no run without a claimed row"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnK1RunStopsForRisk, "not-running: no row"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNone, HostActionOnK2RunStopsForIdentity, "not-running: no row"),
	table.Go(HostActionNone, HostActionOnLTTLElapses, HostActionNone),
	table.Go(HostActionNone, HostActionOnMRestartRecovery, HostActionNone),
	table.Go(HostActionNone, HostActionOnCancelDuringRun, HostActionNone),
	table.Go(HostActionNone, HostActionOnNCreate, HostActionPending),
	// pending
	table.Go(HostActionPending, HostActionOnACreateReplay, HostActionPending),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnBCreateConflict, "`ErrHostActionConflict` 409, host_action.go:174-176"),
	table.Go(HostActionPending, HostActionOnCBindVersion, HostActionPending).OrRefuse(hostActionDesktopNonceRefusal),
	table.Go(HostActionPending, HostActionOnDNativeExecute, HostActionRunning).OrRefuse(hostActionDesktopNonceRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnEResumeRiskAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded` 409: status not needs_decision, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnGResolveIdentity, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Go(HostActionPending, HostActionOnHCancel, HostActionCancelled).OrRefuse(hostActionCancelOwnerRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnIRunSucceeds, "not-applicable"),
	table.Go(HostActionPending, HostActionOnJRunFails, HostActionFailed),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnK1RunStopsForRisk, "not-running"),
	table.Refuse[HostActionState, HostActionEvent](HostActionPending, HostActionOnK2RunStopsForIdentity, "not-running"),
	table.Go(HostActionPending, HostActionOnLTTLElapses, HostActionExpired),
	table.Go(HostActionPending, HostActionOnMRestartRecovery, HostActionPending),
	table.Go(HostActionPending, HostActionOnCancelDuringRun, HostActionPending),
	table.Go(HostActionPending, HostActionOnNCreate, HostActionPending),
	// running
	table.Go(HostActionRunning, HostActionOnACreateReplay, HostActionRunning),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnBCreateConflict, "`ErrHostActionConflict`, host_action.go:174-176"),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnCBindVersion, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`: status not pending/needs_decision, host_action.go:302-304"),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnDNativeExecute, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:519-521"),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnEResumeRiskAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnGResolveIdentity, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionRunning, HostActionOnHCancel, hostActionCancelOwnerRefusal+" ; `ErrHostActionNotPending` 409: `WHERE ... status IN ('pending','needs_decision')` matches no row, host_action.go:826-837"),
	table.Go(HostActionRunning, HostActionOnIRunSucceeds, HostActionSucceeded),
	table.Go(HostActionRunning, HostActionOnJRunFails, HostActionFailed),
	table.Go(HostActionRunning, HostActionOnK1RunStopsForRisk, HostActionNeedsDecisionRisk),
	table.Go(HostActionRunning, HostActionOnK2RunStopsForIdentity, HostActionNeedsDecisionIdentity),
	table.Go(HostActionRunning, HostActionOnLTTLElapses, HostActionRunning),
	table.Go(HostActionRunning, HostActionOnMRestartRecovery, HostActionPending),
	table.Go(HostActionRunning, HostActionOnCancelDuringRun, HostActionRunning),
	table.Go(HostActionRunning, HostActionOnNCreate, HostActionRunning),
	// needs_decision_risk
	table.Go(HostActionNeedsDecisionRisk, HostActionOnACreateReplay, HostActionNeedsDecisionRisk),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnBCreateConflict, "`ErrHostActionConflict`, host_action.go:174-176"),
	table.Go(HostActionNeedsDecisionRisk, HostActionOnCBindVersion, HostActionNeedsDecisionRisk).OrRefuse(hostActionDesktopNonceRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnDNativeExecute, hostActionDesktopNonceRefusal+" ; by definition this call is E or F: `resumingRiskDecision`, host_action.go:517-531"),
	table.Go(HostActionNeedsDecisionRisk, HostActionOnEResumeRiskAcked, HostActionRunning).OrRefuse(hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `StorageRiskConfirmationError` -> `storage/confirmation-required`, host_action.go:524-526,681-684; row stays needs_decision"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnGResolveIdentity, hostActionOwnerRefusal+" ; `StorageRiskConfirmationError`: resolution other than `confirm_risk`, host_action.go:681-684"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `StorageRiskConfirmationError`, host_action.go:681-684"),
	table.Go(HostActionNeedsDecisionRisk, HostActionOnHCancel, HostActionCancelled).OrRefuse(hostActionCancelOwnerRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnIRunSucceeds, "not-applicable"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnJRunFails, "not-applicable"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnK1RunStopsForRisk, "not-running"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionRisk, HostActionOnK2RunStopsForIdentity, "not-running"),
	table.Go(HostActionNeedsDecisionRisk, HostActionOnLTTLElapses, HostActionExpired),
	table.Go(HostActionNeedsDecisionRisk, HostActionOnMRestartRecovery, HostActionNeedsDecisionRisk),
	table.Go(HostActionNeedsDecisionRisk, HostActionOnCancelDuringRun, HostActionNeedsDecisionRisk),
	table.Go(HostActionNeedsDecisionRisk, HostActionOnNCreate, HostActionNeedsDecisionRisk),
	// needs_decision_identity
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnACreateReplay, HostActionNeedsDecisionIdentity),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnBCreateConflict, "`ErrHostActionConflict`, host_action.go:174-176"),
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnCBindVersion, HostActionNeedsDecisionIdentity).OrRefuse(hostActionDesktopNonceRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnDNativeExecute, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`: not pending and not a risk pause, host_action.go:519-521"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnEResumeRiskAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `unsupported host action resolution \"confirm_risk\"` for identity conflicts, host_action.go:690-696; native call refused `ErrHostActionNotPending`, :519-521"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; unsupported resolution, host_action.go:690-696"),
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnGResolveIdentity, HostActionRunning).OrRefuse(hostActionOwnerRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `unsupported host action resolution` / `resolution is not allowed for this conflict`, host_action.go:690-699"),
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnHCancel, HostActionCancelled).OrRefuse(hostActionCancelOwnerRefusal),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnIRunSucceeds, "not-applicable"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnJRunFails, "not-applicable"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnK1RunStopsForRisk, "not-running"),
	table.Refuse[HostActionState, HostActionEvent](HostActionNeedsDecisionIdentity, HostActionOnK2RunStopsForIdentity, "not-running"),
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnLTTLElapses, HostActionExpired),
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnMRestartRecovery, HostActionNeedsDecisionIdentity),
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnCancelDuringRun, HostActionNeedsDecisionIdentity),
	table.Go(HostActionNeedsDecisionIdentity, HostActionOnNCreate, HostActionNeedsDecisionIdentity),
	// succeeded
	table.Go(HostActionSucceeded, HostActionOnACreateReplay, HostActionSucceeded),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnBCreateConflict, "`ErrHostActionConflict`, host_action.go:174-176"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnCBindVersion, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:302-304"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnDNativeExecute, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:519-521"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnEResumeRiskAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnGResolveIdentity, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnHCancel, hostActionCancelOwnerRefusal+" ; `ErrHostActionNotPending`, host_action.go:826-837"),
	table.Go(HostActionSucceeded, HostActionOnIRunSucceeds, HostActionSucceeded),
	table.Go(HostActionSucceeded, HostActionOnJRunFails, HostActionSucceeded),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnK1RunStopsForRisk, "not-running"),
	table.Refuse[HostActionState, HostActionEvent](HostActionSucceeded, HostActionOnK2RunStopsForIdentity, "not-running"),
	table.Go(HostActionSucceeded, HostActionOnLTTLElapses, HostActionSucceeded),
	table.Go(HostActionSucceeded, HostActionOnMRestartRecovery, HostActionSucceeded),
	table.Go(HostActionSucceeded, HostActionOnCancelDuringRun, HostActionSucceeded),
	table.Go(HostActionSucceeded, HostActionOnNCreate, HostActionSucceeded),
	// failed
	table.Go(HostActionFailed, HostActionOnACreateReplay, HostActionFailed),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnBCreateConflict, "`ErrHostActionConflict`, host_action.go:174-176"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnCBindVersion, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:302-304"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnDNativeExecute, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:519-521"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnEResumeRiskAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnGResolveIdentity, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnHCancel, hostActionCancelOwnerRefusal+" ; `ErrHostActionNotPending`, host_action.go:826-837"),
	table.Go(HostActionFailed, HostActionOnIRunSucceeds, HostActionFailed),
	table.Go(HostActionFailed, HostActionOnJRunFails, HostActionFailed),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnK1RunStopsForRisk, "not-running"),
	table.Refuse[HostActionState, HostActionEvent](HostActionFailed, HostActionOnK2RunStopsForIdentity, "not-running"),
	table.Go(HostActionFailed, HostActionOnLTTLElapses, HostActionFailed),
	table.Go(HostActionFailed, HostActionOnMRestartRecovery, HostActionFailed),
	table.Go(HostActionFailed, HostActionOnCancelDuringRun, HostActionFailed),
	table.Go(HostActionFailed, HostActionOnNCreate, HostActionFailed),
	// cancelled
	table.Go(HostActionCancelled, HostActionOnACreateReplay, HostActionCancelled),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnBCreateConflict, "`ErrHostActionConflict`, host_action.go:174-176"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnCBindVersion, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:302-304"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnDNativeExecute, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:519-521"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnEResumeRiskAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnGResolveIdentity, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnHCancel, hostActionCancelOwnerRefusal+" ; `ErrHostActionNotPending`, host_action.go:826-837"),
	table.Go(HostActionCancelled, HostActionOnIRunSucceeds, HostActionCancelled),
	table.Go(HostActionCancelled, HostActionOnJRunFails, HostActionCancelled),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnK1RunStopsForRisk, "not-running"),
	table.Refuse[HostActionState, HostActionEvent](HostActionCancelled, HostActionOnK2RunStopsForIdentity, "not-running"),
	table.Go(HostActionCancelled, HostActionOnLTTLElapses, HostActionCancelled),
	table.Go(HostActionCancelled, HostActionOnMRestartRecovery, HostActionCancelled),
	table.Go(HostActionCancelled, HostActionOnCancelDuringRun, HostActionCancelled),
	table.Go(HostActionCancelled, HostActionOnNCreate, HostActionCancelled),
	// expired
	table.Go(HostActionExpired, HostActionOnACreateReplay, HostActionExpired),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnBCreateConflict, "`ErrHostActionConflict`, host_action.go:174-176"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnCBindVersion, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:302-304"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnDNativeExecute, hostActionDesktopNonceRefusal+" ; `ErrHostActionNotPending`, host_action.go:519-521"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnEResumeRiskAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnFResumeRiskNotAcked, hostActionOwnerRefusal+" ; "+hostActionExecuteNonceRefusal+" ; `ErrHostActionDecisionNeeded`: projected status is expired, host_action.go:676-679,1028-1034"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnGResolveIdentity, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679,1028-1034"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnG2ResolveIdentityNotAllowed, hostActionOwnerRefusal+" ; `ErrHostActionDecisionNeeded`, host_action.go:676-679,1028-1034"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnHCancel, hostActionCancelOwnerRefusal+" ; `ErrHostActionNotPending`: `expires_at > ?`, host_action.go:826-837"),
	table.Go(HostActionExpired, HostActionOnIRunSucceeds, HostActionExpired),
	table.Go(HostActionExpired, HostActionOnJRunFails, HostActionExpired),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnK1RunStopsForRisk, "not-running"),
	table.Refuse[HostActionState, HostActionEvent](HostActionExpired, HostActionOnK2RunStopsForIdentity, "not-running"),
	table.Go(HostActionExpired, HostActionOnLTTLElapses, HostActionExpired),
	table.Go(HostActionExpired, HostActionOnMRestartRecovery, HostActionExpired),
	table.Go(HostActionExpired, HostActionOnCancelDuringRun, HostActionExpired),
	table.Go(HostActionExpired, HostActionOnNCreate, HostActionExpired),
)
