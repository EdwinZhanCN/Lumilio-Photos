package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// The kinds of storage command the journal `storage_operations` holds (the
// trash and restore journals are `trash_operations`, a later unit's).
const (
	KindCreateRepository       = "create_repository"
	KindCreateStorageLocation  = "create_storage_location"
	KindOpenRepository         = "open_repository"
	KindRegisterRepositoryCopy = "register_repository_copy"
	KindSwitchDefaultStorage   = "switch_default_storage_location"
	KindReconnectStorage       = "reconnect_storage_location"
	KindReconnectRepository    = "reconnect_repository"
	KindRenameRepository       = "rename_repository"
	KindDetachRepository       = "detach_repository"
	KindAdoptPrimaryRepository = "adopt_primary_repository"
)

// StorageKinds is every kind of storage command.
var StorageKinds = []string{
	KindCreateRepository, KindCreateStorageLocation, KindOpenRepository, KindRegisterRepositoryCopy,
	KindSwitchDefaultStorage, KindReconnectStorage, KindReconnectRepository, KindRenameRepository,
	KindDetachRepository, KindAdoptPrimaryRepository,
}

// IsStorageKind reports a kind this journal holds.
func IsStorageKind(kind string) bool {
	for _, k := range StorageKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// The phases and statuses of a row. `rollback_required` is the phase column's
// spelling of an undo that did not finish; the step that failed is kept in
// its own column (amendment 427).
const (
	PhasePrepared          = "prepared"
	PhaseFilesystemApplied = "filesystem_applied"
	PhaseCatalogCommitted  = "catalog_committed"
	PhaseRollbackRequired  = "rollback_required"
	PhaseCompleted         = "completed"
	PhaseFailed            = "failed"

	StatusRunning    = "running"
	StatusCompleted  = "completed"
	StatusFailed     = "failed"
	StatusRolledBack = "rolled_back"
)

// OperationStateOf is the state of lifecycle-operation a (status, phase) pair
// is. A running row whose phase is a step's name (a step list names its own
// phases, DESIGN 6.8) is read as the nearest of the table's three running
// states by the caller; here only the table's own phases are states.
func OperationStateOf(status, phase string) (OperationState, error) {
	switch {
	case status == StatusRunning && phase == PhasePrepared:
		return OperationRunningPrepared, nil
	case status == StatusRunning && phase == PhaseFilesystemApplied:
		return OperationRunningFilesystemApplied, nil
	case status == StatusRunning && phase == PhaseCatalogCommitted:
		return OperationRunningCatalogCommitted, nil
	case status == StatusCompleted && phase == PhaseCompleted:
		return OperationCompletedCompleted, nil
	case status == StatusRolledBack && phase == PhaseFailed:
		return OperationRolledBackFailed, nil
	case status == StatusFailed && phase == PhaseRollbackRequired:
		return OperationFailedRollbackRequired, nil
	}
	return "", fmt.Errorf("storage: no lifecycle-operation state for status %q phase %q", status, phase)
}

// Settled reports a state no step list writes any more.
func (s OperationState) Settled() bool {
	return s == OperationCompletedCompleted || s == OperationRolledBackFailed
}

// PayloadHash is the digest a request id is compared by: SHA-256 of the
// payload's JSON, as the old journal stored it.
func PayloadHash(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

// Begin is what the begin of a storage command does with a request id.
type Begin uint8

// The three answers.
const (
	BeginInsert   Begin = iota // no row has this request id: insert
	BeginReplay                // a row of the same kind and payload: answer it
	BeginConflict              // a row of another kind or payload
)

// DecideBegin looks the request id up first (DESIGN 6.8, amendment 047): an
// existing row of the same kind and payload hash is a replay, any other is a
// conflict, and only a request id no row has inserts. The lookup is repeated
// inside the inserting transaction.
func DecideBegin(exists bool, rowKind, rowHash, kind, hash string) Begin {
	switch {
	case !exists:
		return BeginInsert
	case rowKind == kind && rowHash == hash:
		return BeginReplay
	}
	return BeginConflict
}
