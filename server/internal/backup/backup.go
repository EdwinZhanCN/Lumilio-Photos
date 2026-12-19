// Package backup is the pure domain of the catalog backups and their restore
// (DESIGN 5.4, 8.1): the three state tables the unit owns (the backup request
// of the catalog, the pending-restore journal and the restore operation
// record) and the decisions the store and the operations take along them. It
// touches no file, no clock and no database.
//
// A backup request is a receipt of kind `backup` and a row of
// catalog_backup_requests (backup/store.Requests); its state is the receipt's.
// A restore is two files beside the catalog that backup/ops.Journal writes:
// the marker, whose `state` is restore-journal's, and the operation record,
// whose `status` is restore-operation's.
package backup

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/table"
)

var (
	// ErrInvalidName is a backup name that is not a snapshot name of the
	// backups directory (legacy: system.ErrInvalidBackupName; 400).
	ErrInvalidName = errors.New("invalid backup name")
	// ErrRestoreInProgress is a restore refused because another one holds the
	// journal (legacy: backup.ErrRestoreInProgress; 409).
	ErrRestoreInProgress = errors.New("another restore is already in progress")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a defect of the caller, not a refusal of the table.
	ErrTarget = errors.New("backup: the cell does not take that state")
	// ErrStale is a delivery or settle of a receipt that has no request:
	// catalog-backup-request (none) x E6 (OutcomeStale).
	ErrStale = errors.New("backup: the receipt names no backup request")
	// ErrDuplicate is a delivery or settle of a request already settled:
	// catalog-backup-request completed or failed x E6, E9 (OutcomeDuplicate).
	ErrDuplicate = errors.New("backup: the backup request is already settled")
)

// decide is one step of a decision along a table (DESIGN 5.3): the state want
// when the cell names it. A decision for an outcome the cell does not name is
// ErrTarget, or the cell's refusal when it refuses.
func decide[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	for _, o := range outs {
		if o.Kind == table.To && o.State == want {
			return want, nil
		}
	}
	if refusal != nil {
		return from, refusal
	}
	return from, fmt.Errorf("%w: %v x %v, wanted %v", ErrTarget, from, ev, want)
}

// only is the one outcome of a cell that names exactly one state: the
// outcome a create takes from the (none) row (DESIGN 5.3). A refusing cell
// answers its refusal; a cell of several outcomes or of another kind is
// ErrTarget.
func only[S, E comparable](t *table.Table[S, E], from S, ev E) (S, error) {
	outs, refusal := t.Step(from, ev)
	if len(outs) == 0 && refusal != nil {
		return from, refusal
	}
	if len(outs) != 1 || outs[0].Kind != table.To {
		return from, fmt.Errorf("%w: %v x %v has no single next state", ErrTarget, from, ev)
	}
	return outs[0].State, nil
}

// Take asks a table whether event ev is taken in state from and leads to
// state to: the link DESIGN 5.3 asks of every write of a state. The error is
// the table's *table.Refusal when the cell refuses and has no such outcome.
func Take[S, E comparable](t *table.Table[S, E], from S, ev E, to S) error {
	_, err := decide(t, from, ev, to)
	return err
}

// Refused reports whether err is a refusal of a cell.
func Refused(err error) bool {
	var r *table.Refusal
	return errors.As(err, &r)
}

// ---- catalog-backup-request ----

// RequestOf is the state of a request: (none) when the receipt or its request
// row is absent, else the receipt's stored state.
func RequestOf(found bool, receiptState string) (RequestState, error) {
	if !found {
		return RequestNone, nil
	}
	switch s := RequestState(receiptState); s {
	case RequestPending, RequestCompleted, RequestFailed:
		return s, nil
	case RequestNone:
	}
	return RequestNone, fmt.Errorf("backup: unknown receipt state %q", receiptState)
}

// DecideRequest is E1 request_forced (forced) or E2 request_periodic: a new
// receipt and request row, created from the (none) row. The state is the
// cell's; an existing request refuses (PRIMARY KEY).
func DecideRequest(from RequestState, forced bool) (RequestState, error) {
	ev := RequestOnE2RequestPeriodic
	if forced {
		ev = RequestOnE1RequestForced
	}
	return only(RequestTable, from, ev)
}

// Delivery is what a delivery of a request does before it runs.
type Delivery uint8

const (
	// DeliverRun: the request is pending; the job runs.
	DeliverRun Delivery = iota + 1
	// DeliverStale: no request; nothing runs and nothing is retried.
	DeliverStale
	// DeliverDuplicate: the request is settled; the delivery returns at once.
	DeliverDuplicate
)

// DecideDelivery is E9 duplicate_delivery, read before the job runs: a
// pending request runs, a settled one is the cell's refusal (OutcomeDuplicate,
// returned wrapped in ErrDuplicate with the delivery DeliverDuplicate), and no
// request is nothing to do (DeliverStale).
func DecideDelivery(from RequestState) (Delivery, error) {
	to, err := only(RequestTable, from, RequestOnE9DuplicateDelivery)
	switch {
	case Refused(err):
		return DeliverDuplicate, fmt.Errorf("%w: %w", ErrDuplicate, err)
	case err != nil:
		return 0, err
	case from == RequestNone && to == RequestNone:
		return DeliverStale, nil
	case to == RequestPending:
		return DeliverRun, nil
	}
	return 0, fmt.Errorf("%w: %v x %v leads to %v", ErrTarget, from, RequestOnE9DuplicateDelivery, to)
}

// Run is what one run of the job did (legacy: Scheduler.Run).
type Run uint8

const (
	// RunSnapshot: a snapshot was written (E3).
	RunSnapshot Run = iota + 1
	// RunSkipped: the run returned without one (E4): setup not ready, backups
	// disabled, not due, or an unreachable destination of a periodic run.
	RunSkipped
	// RunError: the run failed (E5); the receipt is untouched and the
	// delivery is retried.
	RunError
)

func (r Run) event() (RequestEvent, error) {
	switch r {
	case RunSnapshot:
		return RequestOnE3JobRunSnapshot, nil
	case RunSkipped:
		return RequestOnE4JobRunSkipped, nil
	case RunError:
		return RequestOnE5JobRunError, nil
	}
	return "", fmt.Errorf("%w: unknown run %d", ErrTarget, r)
}

// DecideRun is E3, E4 or E5 for the request the job ran for: the state the
// cell names, and whether the receipt is then settled (E6). A pending request
// whose run wrote a snapshot or skipped is settled; one whose run failed stays
// pending and settles nothing; a settled request's run settles nothing; no
// request is the cell's refusal.
func DecideRun(from RequestState, r Run) (to RequestState, settle bool, err error) {
	ev, err := r.event()
	if err != nil {
		return from, false, err
	}
	to, err = only(RequestTable, from, ev)
	if err != nil {
		return from, false, err
	}
	settle = from == RequestPending && (r == RunSnapshot || r == RunSkipped)
	return to, settle, nil
}

// DecideSettle is E6 receipt_applied: a pending request is completed and the
// receipt is written; a settled one is the refusal OutcomeDuplicate (in
// ErrDuplicate) and none is OutcomeStale (in ErrStale), and neither writes.
func DecideSettle(from RequestState) (to RequestState, write bool, err error) {
	to, err = only(RequestTable, from, RequestOnE6ReceiptApplied)
	switch {
	case Refused(err) && from == RequestNone:
		return from, false, fmt.Errorf("%w: %w", ErrStale, err)
	case Refused(err):
		return from, false, fmt.Errorf("%w: %w", ErrDuplicate, err)
	case err != nil:
		return from, false, err
	}
	return to, true, nil
}

// ---- restore-journal ----

// JournalOf is the state of the marker: (none) when there is no marker, else
// its stored state.
func JournalOf(found bool, state string) (JournalState, error) {
	if !found {
		return JournalNone, nil
	}
	for _, s := range journalStates {
		if s != JournalNone && string(s) == state {
			return s, nil
		}
	}
	return JournalNone, fmt.Errorf("unknown pending restore state %q", state)
}

// DecideStage is E1 stage (no marker) or E8 second_restore_request (a marker
// exists): the state a new marker is written in, the (none) row's; any marker
// refuses, with ErrRestoreInProgress (legacy: restore.go:115-117).
func DecideStage(from JournalState) (JournalState, error) {
	ev := JournalOnE8SecondRestoreRequest
	if from == JournalNone {
		ev = JournalOnE1Stage
	}
	to, err := only(JournalTable, from, ev)
	if Refused(err) {
		return from, fmt.Errorf("%w: %w", ErrRestoreInProgress, err)
	}
	return to, err
}

// Rollback reports whether the marker names a rollback (legacy: isRollbackState).
func Rollback(s JournalState) bool {
	switch s {
	case JournalRollbackStarted, JournalFailedPreserved, JournalPreviousRestored:
		return true
	case JournalNone, JournalStaged, JournalPreviousPreserved, JournalActiveInstalled, JournalVerified, JournalCompleted:
	}
	return false
}

// Applied reports whether the restored catalog is the active one and waits
// for its health (legacy: HasAppliedRestore).
func Applied(s JournalState) bool {
	return s == JournalActiveInstalled || s == JournalVerified
}

// StatusOf is the status of the restore operation the marker's state names
// at the start of an apply (E5; legacy: restore.go:183-203).
func StatusOf(s JournalState) OperationState {
	switch {
	case Rollback(s):
		return OperationRollingBack
	case Applied(s):
		return OperationVerifying
	case s == JournalCompleted:
		return OperationCompleted
	case s == JournalNone:
		return OperationNone
	}
	return OperationInstalling
}

// ---- restore-operation ----

// Operation is the restore operation record: the observation surface of a
// restore across the restart (legacy: backup.RestoreOperation). It holds no
// path and no internal error.
type Operation struct {
	ID           string
	BackupName   string
	Status       OperationState
	RestorePoint string
	RequestedAt  time.Time
	UpdatedAt    time.Time
	CompletedAt  *time.Time
}

// Terminal reports whether polling can stop (legacy: RestoreOperation.Terminal).
func Terminal(s OperationState) bool {
	switch s {
	case OperationCompleted, OperationRolledBack, OperationFailed:
		return true
	case OperationNone, OperationStaged, OperationRestartRequested, OperationInstalling, OperationVerifying, OperationRollingBack:
	}
	return false
}

// OperationOf is the state of a stored status; an unknown one is an error.
func OperationOf(status string) (OperationState, error) {
	for _, s := range operationStates {
		if s != OperationNone && string(s) == status {
			return s, nil
		}
	}
	return OperationNone, fmt.Errorf("unknown restore operation status %q", status)
}

// At is o in status s at now, the restore point named (legacy:
// updateRestoreOperation): a terminal status sets completed_at, any other
// clears it.
func (o Operation) At(s OperationState, now time.Time, restorePoint string) Operation {
	o.Status, o.UpdatedAt, o.RestorePoint = s, now, restorePoint
	if Terminal(s) {
		t := now
		o.CompletedAt = &t
	} else {
		o.CompletedAt = nil
	}
	return o
}

// DecideCreate is E1 stage (no record) or E12 new_restore (a record of an
// earlier restore): the new record is written staged. A record of a restore
// still running refuses with ErrRestoreInProgress (legacy:
// restore.go:115-117).
func DecideCreate(from OperationState) (OperationState, error) {
	ev := OperationOnE12NewRestore
	if from == OperationNone {
		ev = OperationOnE1Stage
	}
	to, err := decide(OperationTable, from, ev, OperationStaged)
	if Refused(err) {
		return from, fmt.Errorf("%w: %w", ErrRestoreInProgress, err)
	}
	return to, err
}

// DecideOperation is event ev of the record of an operation, asked to reach
// want (legacy: updateRestoreOperation and its callers): the state the cell
// takes and whether the Journal writes the record. want is OperationNone when
// the caller has nothing to write: no record and none to make (E4, E13), no
// marker, or a marker with an empty operation_id (RO:159-161; amendment 538);
// the (none) row's `-> (none)` then writes nothing. E13 of a terminal record
// settles nothing and writes nothing. Every other accepted event writes want,
// whatever the record read (the old updateRestoreOperation reads no status,
// restore_operation.go:158-188).
func DecideOperation(from OperationState, ev OperationEvent, want OperationState) (OperationState, bool, error) {
	to, err := decide(OperationTable, from, ev, want)
	if err != nil {
		return from, false, err
	}
	if to == OperationNone || (ev == OperationOnE13OrphanSettled && Terminal(from)) {
		return to, false, nil
	}
	return to, true, nil
}

// RefuseOperation is the refusal of the cell of (from, ev): the (none) row of
// E2 and E3 with no marker (RO:192-195, :254-258). A cell that does not refuse
// is ErrTarget.
func RefuseOperation(from OperationState, ev OperationEvent) error {
	if _, refusal := OperationTable.Step(from, ev); refusal != nil {
		return refusal
	}
	return fmt.Errorf("%w: %v x %v does not refuse", ErrTarget, from, ev)
}

// DecideOrphan is E13 orphan_settled, before an apply while no marker exists
// (amendments 027, 137): a record that is not terminal is settled failed.
func DecideOrphan(from OperationState) (OperationState, bool, error) {
	want := OperationFailed
	if from == OperationNone || Terminal(from) {
		want = from
	}
	return DecideOperation(from, OperationOnE13OrphanSettled, want)
}
