package trash

import (
	"encoding/json"
	"fmt"
	"path"
	"time"

	"lumilio.dev/server/internal/kernel/id"
)

// The kinds of journal trash_operations holds.
const (
	KindTrashAssets   = "trash_assets"
	KindRestoreAssets = "restore_assets"
)

// The phases and statuses of a row. A Delete is never at `catalog_committed`
// (its commit completes in one transaction); a Restore is, between its commit
// and the removal of its trash records.
const (
	PhasePrepared          = "prepared"
	PhaseFilesystemApplied = "filesystem_applied"
	PhaseCatalogCommitted  = "catalog_committed"
	PhaseCompleted         = "completed"
	PhaseFailed            = "failed"

	StatusRunning    = "running"
	StatusCompleted  = "completed"
	StatusRolledBack = "rolled_back"
)

// By says who settles a row: the request that began it, or the recovery pass.
type By uint8

// The two settlers.
const (
	ByRun By = iota
	ByRecover
)

// OperationRow is one row of trash_operations.
type OperationRow struct {
	OperationID string
	RequestID   string
	Kind        string
	PayloadHash string
	Payload     json.RawMessage
	Actor       string
	ActorUserID *int64
	// TargetID is the first Asset of the request.
	TargetID  string
	Phase     string
	Status    string
	Result    json.RawMessage
	Error     string
	CreatedAt time.Time
	UpdatedAt time.Time
	// CompletedAt is the zero time while the row is running.
	CompletedAt time.Time
}

// TrashOpStateOf is the state of trash-assets-operation a (status, phase) pair
// is; (none) is a row that does not exist and is not derived here.
func TrashOpStateOf(status, phase string) (TrashOpState, error) {
	switch {
	case status == StatusRunning && phase == PhasePrepared:
		return TrashOpPrepared, nil
	case status == StatusRunning && phase == PhaseFilesystemApplied:
		return TrashOpFilesystemApplied, nil
	case status == StatusCompleted && phase == PhaseCompleted:
		return TrashOpCompleted, nil
	case status == StatusRolledBack && phase == PhaseFailed:
		return TrashOpRolledBack, nil
	}
	return "", fmt.Errorf("trash: no trash-assets-operation state for status %q phase %q", status, phase)
}

// RestoreOpStateOf is the state of restore-assets-operation a (status, phase)
// pair is.
func RestoreOpStateOf(status, phase string) (RestoreOpState, error) {
	switch {
	case status == StatusRunning && phase == PhasePrepared:
		return RestoreOpPrepared, nil
	case status == StatusRunning && phase == PhaseFilesystemApplied:
		return RestoreOpFilesystemApplied, nil
	case status == StatusRunning && phase == PhaseCatalogCommitted:
		return RestoreOpCatalogCommitted, nil
	case status == StatusCompleted && phase == PhaseCompleted:
		return RestoreOpCompleted, nil
	case status == StatusRolledBack && phase == PhaseFailed:
		return RestoreOpRolledBack, nil
	}
	return "", fmt.Errorf("trash: no restore-assets-operation state for status %q phase %q", status, phase)
}

// TrashState is the row's state in trash-assets-operation.
func (r OperationRow) TrashState() (TrashOpState, error) { return TrashOpStateOf(r.Status, r.Phase) }

// RestoreState is the row's state in restore-assets-operation.
func (r OperationRow) RestoreState() (RestoreOpState, error) {
	return RestoreOpStateOf(r.Status, r.Phase)
}

// Running reports a row recovery owns.
func (r OperationRow) Running() bool { return r.Status == StatusRunning }

// TrashMove is one file's move into its Repository trash, as the journal
// records it (legacy: trashMove; the JSON names are the old ones).
type TrashMove struct {
	EntryID       id.ID  `json:"entry_id"`
	RepositoryID  id.ID  `json:"repository_id"`
	AssetID       id.ID  `json:"asset_id"`
	ContentID     id.ID  `json:"content_id"`
	Path          string `json:"path"`
	Size          int64  `json:"size"`
	MtimeNS       int64  `json:"mtime_ns"`
	TrashID       id.ID  `json:"trash_id"`
	HashAlgorithm string `json:"hash_algorithm"`
	ContentHash   string `json:"content_hash"`
}

// Name is the file's name inside its trash directory.
func (m TrashMove) Name() string { return path.Base(m.Path) }

// TrashPayload is the payload of a Delete journal: every move, known before
// the first file moves.
type TrashPayload struct {
	AssetIDs  []id.ID     `json:"asset_ids"`
	DeletedAt time.Time   `json:"deleted_at"`
	Moves     []TrashMove `json:"moves"`
}

// RestoreMove is one file's move out of its Repository trash.
type RestoreMove struct {
	EntryID      id.ID  `json:"entry_id"`
	RepositoryID id.ID  `json:"repository_id"`
	AssetID      id.ID  `json:"asset_id"`
	TrashID      id.ID  `json:"trash_id"`
	OriginalPath string `json:"original_path"`
	RestoredPath string `json:"restored_path"`
}

// Name is the file's name inside its trash directory: the base name of its
// original path.
func (m RestoreMove) Name() string { return path.Base(m.OriginalPath) }

// Renamed reports a file restored beside its original path.
func (m RestoreMove) Renamed() bool { return m.RestoredPath != m.OriginalPath }

// RestorePayload is the payload of a Restore journal.
type RestorePayload struct {
	AssetIDs []id.ID       `json:"asset_ids"`
	Moves    []RestoreMove `json:"moves"`
}

// BeginFacts are what the begin transaction of a journal reads (trash-assets-
// operation E1, restore-assets-operation R1).
type BeginFacts struct {
	// Existing is the journal row of the request id, nil when none has it.
	Existing *OperationRow
	// GoneAssets are the Assets of the request that no longer exist.
	GoneAssets []id.ID
	// BusyEntries are the entries of the request that a running Restore
	// journal names.
	BusyEntries []id.ID
}

// DecideBeginDelete is E1 from the row of the request id: prepared for a new
// request, ErrRequestExists for a request id a row has, ErrAssetGone when an
// Asset of the request was purged since its View, ErrJournalRunning when a
// running Restore journal names one of its entries.
func DecideBeginDelete(f BeginFacts) (TrashOpState, error) {
	from := TrashOpNone
	if f.Existing != nil {
		s, err := existingAsTrash(*f.Existing)
		if err != nil {
			return TrashOpNone, err
		}
		_, err = decide(TrashOpTable, s, TrashOpOnE1BeginJournal, s, ErrRequestExists)
		return s, err
	}
	return decide(TrashOpTable, from, TrashOpOnE1BeginJournal, TrashOpPrepared, beginRefusal(f))
}

// DecideBeginRestore is R1.
func DecideBeginRestore(f BeginFacts) (RestoreOpState, error) {
	from := RestoreOpNone
	if f.Existing != nil {
		s, err := existingAsRestore(*f.Existing)
		if err != nil {
			return RestoreOpNone, err
		}
		_, err = decide(RestoreOpTable, s, RestoreOpOnR1BeginJournal, s, ErrRequestExists)
		return s, err
	}
	return decide(RestoreOpTable, from, RestoreOpOnR1BeginJournal, RestoreOpPrepared, beginRefusal(f))
}

func beginRefusal(f BeginFacts) error {
	switch {
	case len(f.GoneAssets) > 0:
		return fmt.Errorf("%w: %s", ErrAssetGone, f.GoneAssets[0])
	case len(f.BusyEntries) > 0:
		return fmt.Errorf("%w: entry %s", ErrJournalRunning, f.BusyEntries[0])
	}
	return nil
}

// existingAsTrash is the state of a row that holds a request id, read in the
// table of a Delete: a row of the other kind counts as the state of the same
// status (every state of a row refuses a second begin alike).
func existingAsTrash(r OperationRow) (TrashOpState, error) {
	if s, err := r.TrashState(); err == nil {
		return s, nil
	}
	rs, err := r.RestoreState()
	if err != nil {
		return "", err
	}
	switch rs {
	case RestoreOpCompleted:
		return TrashOpCompleted, nil
	case RestoreOpRolledBack:
		return TrashOpRolledBack, nil
	case RestoreOpPrepared, RestoreOpFilesystemApplied, RestoreOpCatalogCommitted, RestoreOpNone:
	}
	return TrashOpPrepared, nil
}

func existingAsRestore(r OperationRow) (RestoreOpState, error) {
	if s, err := r.RestoreState(); err == nil {
		return s, nil
	}
	ts, err := r.TrashState()
	if err != nil {
		return "", err
	}
	switch ts {
	case TrashOpCompleted:
		return RestoreOpCompleted, nil
	case TrashOpRolledBack:
		return RestoreOpRolledBack, nil
	case TrashOpPrepared, TrashOpFilesystemApplied, TrashOpNone:
	}
	return RestoreOpPrepared, nil
}

// DeleteFailure says how a Delete's moves ended when one failed.
type DeleteFailure uint8

// The three ends of a failed Delete.
const (
	// AllRestored: every moved file was put back (E3).
	AllRestored DeleteFailure = iota + 1
	// SomeKept: a file could not go back and stays in the trash (E4).
	SomeKept
	// RepositoryUnavailable: the handle of the move window could not be opened
	// (E5).
	RepositoryUnavailable
)

// DecideDeleteFailure is E3, E4 or E5 from the journal's state: the event
// the failure raises and the state its write leads to, rolled_back. The
// cell's other outcome, prepared, is the write that does not commit: the
// failure transaction fails or is withdrawn, nothing is written, the request
// answers the move failure and recovery takes the journal (E10; amendment 500,
// legacy: storage/trash/service.go:308-329); it is no decision.
func DecideDeleteFailure(from TrashOpState, f DeleteFailure) (TrashOpEvent, TrashOpState, error) {
	var ev TrashOpEvent
	switch f {
	case AllRestored:
		ev = TrashOpOnE3MoveFailedAllRestored
	case SomeKept:
		ev = TrashOpOnE4MoveFailedSomeKept
	case RepositoryUnavailable:
		ev = TrashOpOnE5RepositoryUnavailableBeforeMoves
	default:
		return "", from, fmt.Errorf("%w: delete failure %d", ErrInvalid, f)
	}
	to, err := decide(TrashOpTable, from, ev, TrashOpRolledBack, nil)
	return ev, to, err
}

// DecideRestoreFailure is R3 (a move failed and the rollback went through) or
// R4 (the handle could not be opened) from the journal's state. As for a
// Delete, the stay at prepared is a failure write that does not commit
// (amendment 500).
func DecideRestoreFailure(from RestoreOpState, repositoryUnavailable bool) (RestoreOpEvent, RestoreOpState, error) {
	ev := RestoreOpOnR3MoveFailed
	if repositoryUnavailable {
		ev = RestoreOpOnR4RepositoryUnavailableBeforeMoves
	}
	to, err := decide(RestoreOpTable, from, ev, RestoreOpRolledBack, nil)
	return ev, to, err
}

// DecideAdvanceDelete is E6: all moves done.
func DecideAdvanceDelete(from TrashOpState) (TrashOpState, error) {
	return decide(TrashOpTable, from, TrashOpOnE6AdvanceFilesystemApplied, TrashOpFilesystemApplied, nil)
}

// DecideAdvanceRestore is R5.
func DecideAdvanceRestore(from RestoreOpState) (RestoreOpState, error) {
	return decide(RestoreOpTable, from, RestoreOpOnR5AdvanceFilesystemApplied, RestoreOpFilesystemApplied, nil)
}

// DecideCommitTrash is the catalog commit of a Delete: E7 of the request
// (from filesystem_applied) or E10 of the recovery pass (from prepared or
// filesystem_applied); either completes the journal. E10's stay is a
// recovery that returns before its commit (a disk check or the commit
// transaction failed) and writes nothing; the next pass takes the journal
// again (amendment 500, as R11's of amendment 253).
func DecideCommitTrash(from TrashOpState, by By) (TrashOpEvent, TrashOpState, error) {
	ev := TrashOpOnE7CatalogCommit
	if by == ByRecover {
		ev = TrashOpOnE10Recover
	}
	to, err := decide(TrashOpTable, from, ev, TrashOpCompleted, nil)
	return ev, to, err
}

// DecideCommitRestore is the catalog commit of a Restore: R6 of the request
// (from filesystem_applied) or R11 of the recovery pass (from prepared or
// filesystem_applied); either leaves the journal at catalog_committed, whose
// records are removed next.
func DecideCommitRestore(from RestoreOpState, by By) (RestoreOpEvent, RestoreOpState, error) {
	ev := RestoreOpOnR6CatalogCommit
	if by == ByRecover {
		ev = RestoreOpOnR11Recover
	}
	to, err := decide(RestoreOpTable, from, ev, RestoreOpCatalogCommitted, nil)
	return ev, to, err
}

// DecideFinishRestore is R8 of the request, or R11 of the recovery pass, from
// catalog_committed: the records are removed and the journal completes.
func DecideFinishRestore(from RestoreOpState, by By) (RestoreOpEvent, RestoreOpState, error) {
	ev := RestoreOpOnR8FinishCleanup
	if by == ByRecover {
		ev = RestoreOpOnR11Recover
	}
	to, err := decide(RestoreOpTable, from, ev, RestoreOpCompleted, nil)
	return ev, to, err
}

// AuditResult is the audit result of a settled journal: succeeded when the
// request settled it, recovered when the recovery pass did.
func AuditResult(by By) string {
	if by == ByRecover {
		return "recovered"
	}
	return "succeeded"
}
