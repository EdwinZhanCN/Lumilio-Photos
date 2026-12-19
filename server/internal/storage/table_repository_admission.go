package storage

import "lumilio.dev/server/internal/kernel/table"

// The state table of the machine repository-admission (DESIGN 5.3): the cells of
// migration/design/machines/repository-admission.md, checked cell by cell by tabletest.Conform.

// AdmissionState is a state of repository-admission; its text is the row label of the machine file.
type AdmissionState string

// AdmissionEvent is an event of repository-admission; its text is the column of the machine file.
type AdmissionEvent string

// States of repository-admission.
const (
	AdmissionAllowed          AdmissionState = "allowed"
	AdmissionOffline          AdmissionState = "offline"
	AdmissionIdentityError    AdmissionState = "identity_error"
	AdmissionRecoveryRequired AdmissionState = "recovery_required"
	AdmissionBusy             AdmissionState = "busy"
	AdmissionPaused           AdmissionState = "paused"
	AdmissionLowSpace         AdmissionState = "low_space"
	AdmissionReadOnly         AdmissionState = "read_only"
)

// Events of repository-admission.
const (
	AdmissionOnReachabilityActive        AdmissionEvent = "reachability-active"
	AdmissionOnReachabilityOffline       AdmissionEvent = "reachability-offline"
	AdmissionOnReachabilityIdentityError AdmissionEvent = "reachability-identity-error"
	AdmissionOnReachabilityMaintenance   AdmissionEvent = "reachability-maintenance"
	AdmissionOnPauseMaintenance          AdmissionEvent = "pause-maintenance"
	AdmissionOnPauseLowSpace             AdmissionEvent = "pause-low-space"
	AdmissionOnPauseManual               AdmissionEvent = "pause-manual"
	AdmissionOnWriteFactsUnwritable      AdmissionEvent = "write-facts-unwritable"
	AdmissionOnWriteFactsLowSpace        AdmissionEvent = "write-facts-low-space"
	AdmissionOnFactsUnknown              AdmissionEvent = "facts-unknown"
)

var admissionTableStates = []AdmissionState{AdmissionAllowed, AdmissionOffline, AdmissionIdentityError, AdmissionRecoveryRequired, AdmissionBusy, AdmissionPaused, AdmissionLowSpace, AdmissionReadOnly}
var admissionTableEvents = []AdmissionEvent{AdmissionOnReachabilityActive, AdmissionOnReachabilityOffline, AdmissionOnReachabilityIdentityError, AdmissionOnReachabilityMaintenance, AdmissionOnPauseMaintenance, AdmissionOnPauseLowSpace, AdmissionOnPauseManual, AdmissionOnWriteFactsUnwritable, AdmissionOnWriteFactsLowSpace, AdmissionOnFactsUnknown}

// AdmissionTable is migration/design/machines/repository-admission.md.
var AdmissionTable = table.New("repository-admission", admissionTableStates, admissionTableEvents,
	// allowed
	table.Go(AdmissionAllowed, AdmissionOnReachabilityActive, AdmissionAllowed),
	table.Go(AdmissionAllowed, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionAllowed, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionAllowed, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionAllowed, AdmissionOnPauseMaintenance, AdmissionBusy),
	table.Go(AdmissionAllowed, AdmissionOnPauseLowSpace, AdmissionLowSpace),
	table.Go(AdmissionAllowed, AdmissionOnPauseManual, AdmissionPaused),
	table.Go(AdmissionAllowed, AdmissionOnWriteFactsUnwritable, AdmissionReadOnly),
	table.Go(AdmissionAllowed, AdmissionOnWriteFactsLowSpace, AdmissionLowSpace),
	table.Go(AdmissionAllowed, AdmissionOnFactsUnknown, AdmissionAllowed),
	// offline
	table.Go(AdmissionOffline, AdmissionOnReachabilityActive, AdmissionAllowed, AdmissionPaused, AdmissionLowSpace, AdmissionBusy, AdmissionReadOnly),
	table.Go(AdmissionOffline, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionOffline, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionOffline, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionOffline, AdmissionOnPauseMaintenance, AdmissionOffline),
	table.Go(AdmissionOffline, AdmissionOnPauseLowSpace, AdmissionOffline),
	table.Go(AdmissionOffline, AdmissionOnPauseManual, AdmissionOffline),
	table.Go(AdmissionOffline, AdmissionOnWriteFactsUnwritable, AdmissionOffline),
	table.Go(AdmissionOffline, AdmissionOnWriteFactsLowSpace, AdmissionOffline),
	table.Go(AdmissionOffline, AdmissionOnFactsUnknown, AdmissionOffline),
	// identity_error
	table.Go(AdmissionIdentityError, AdmissionOnReachabilityActive, AdmissionAllowed, AdmissionPaused, AdmissionLowSpace, AdmissionBusy, AdmissionReadOnly),
	table.Go(AdmissionIdentityError, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionIdentityError, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionIdentityError, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionIdentityError, AdmissionOnPauseMaintenance, AdmissionIdentityError),
	table.Go(AdmissionIdentityError, AdmissionOnPauseLowSpace, AdmissionIdentityError),
	table.Go(AdmissionIdentityError, AdmissionOnPauseManual, AdmissionIdentityError),
	table.Go(AdmissionIdentityError, AdmissionOnWriteFactsUnwritable, AdmissionIdentityError),
	table.Go(AdmissionIdentityError, AdmissionOnWriteFactsLowSpace, AdmissionIdentityError),
	table.Go(AdmissionIdentityError, AdmissionOnFactsUnknown, AdmissionIdentityError),
	// recovery_required
	table.Go(AdmissionRecoveryRequired, AdmissionOnReachabilityActive, AdmissionAllowed, AdmissionPaused, AdmissionLowSpace, AdmissionBusy, AdmissionReadOnly),
	table.Go(AdmissionRecoveryRequired, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionRecoveryRequired, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionRecoveryRequired, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionRecoveryRequired, AdmissionOnPauseMaintenance, AdmissionRecoveryRequired),
	table.Go(AdmissionRecoveryRequired, AdmissionOnPauseLowSpace, AdmissionRecoveryRequired),
	table.Go(AdmissionRecoveryRequired, AdmissionOnPauseManual, AdmissionRecoveryRequired),
	table.Go(AdmissionRecoveryRequired, AdmissionOnWriteFactsUnwritable, AdmissionRecoveryRequired),
	table.Go(AdmissionRecoveryRequired, AdmissionOnWriteFactsLowSpace, AdmissionRecoveryRequired),
	table.Go(AdmissionRecoveryRequired, AdmissionOnFactsUnknown, AdmissionRecoveryRequired),
	// busy
	table.Go(AdmissionBusy, AdmissionOnReachabilityActive, AdmissionAllowed, AdmissionPaused, AdmissionLowSpace, AdmissionBusy, AdmissionReadOnly),
	table.Go(AdmissionBusy, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionBusy, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionBusy, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionBusy, AdmissionOnPauseMaintenance, AdmissionBusy),
	table.Go(AdmissionBusy, AdmissionOnPauseLowSpace, AdmissionBusy),
	table.Go(AdmissionBusy, AdmissionOnPauseManual, AdmissionBusy),
	table.Go(AdmissionBusy, AdmissionOnWriteFactsUnwritable, AdmissionBusy),
	table.Go(AdmissionBusy, AdmissionOnWriteFactsLowSpace, AdmissionBusy),
	table.Go(AdmissionBusy, AdmissionOnFactsUnknown, AdmissionBusy),
	// paused
	table.Go(AdmissionPaused, AdmissionOnReachabilityActive, AdmissionPaused),
	table.Go(AdmissionPaused, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionPaused, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionPaused, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionPaused, AdmissionOnPauseMaintenance, AdmissionBusy),
	table.Go(AdmissionPaused, AdmissionOnPauseLowSpace, AdmissionLowSpace),
	table.Go(AdmissionPaused, AdmissionOnPauseManual, AdmissionPaused),
	table.Go(AdmissionPaused, AdmissionOnWriteFactsUnwritable, AdmissionPaused),
	table.Go(AdmissionPaused, AdmissionOnWriteFactsLowSpace, AdmissionPaused),
	table.Go(AdmissionPaused, AdmissionOnFactsUnknown, AdmissionPaused),
	// low_space
	table.Go(AdmissionLowSpace, AdmissionOnReachabilityActive, AdmissionLowSpace),
	table.Go(AdmissionLowSpace, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionLowSpace, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionLowSpace, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionLowSpace, AdmissionOnPauseMaintenance, AdmissionBusy),
	table.Go(AdmissionLowSpace, AdmissionOnPauseLowSpace, AdmissionLowSpace),
	table.Go(AdmissionLowSpace, AdmissionOnPauseManual, AdmissionPaused),
	table.Go(AdmissionLowSpace, AdmissionOnWriteFactsUnwritable, AdmissionLowSpace),
	table.Go(AdmissionLowSpace, AdmissionOnWriteFactsLowSpace, AdmissionLowSpace),
	table.Go(AdmissionLowSpace, AdmissionOnFactsUnknown, AdmissionLowSpace, AdmissionAllowed),
	// read_only
	table.Go(AdmissionReadOnly, AdmissionOnReachabilityActive, AdmissionReadOnly),
	table.Go(AdmissionReadOnly, AdmissionOnReachabilityOffline, AdmissionOffline),
	table.Go(AdmissionReadOnly, AdmissionOnReachabilityIdentityError, AdmissionIdentityError),
	table.Go(AdmissionReadOnly, AdmissionOnReachabilityMaintenance, AdmissionBusy),
	table.Go(AdmissionReadOnly, AdmissionOnPauseMaintenance, AdmissionBusy),
	table.Go(AdmissionReadOnly, AdmissionOnPauseLowSpace, AdmissionLowSpace),
	table.Go(AdmissionReadOnly, AdmissionOnPauseManual, AdmissionPaused),
	table.Go(AdmissionReadOnly, AdmissionOnWriteFactsUnwritable, AdmissionReadOnly),
	table.Go(AdmissionReadOnly, AdmissionOnWriteFactsLowSpace, AdmissionLowSpace),
	table.Go(AdmissionReadOnly, AdmissionOnFactsUnknown, AdmissionAllowed),
)
