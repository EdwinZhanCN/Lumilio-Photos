package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/storage"
)

// Operations is the only writer of storage_operations: machine
// lifecycle-operation, the row a step list of internal/journal advances
// (DESIGN 6.8). The functions are the writes of that interface; the adapter
// that holds a writer and a deadline is storage-svc's.
type Operations struct{}

// opRow is the storage_operations row every journal read of queries.sql
// returns: the generated row types of OperationByID, OperationByRequestID,
// IncompleteOperations and PendingInitialScans have its fields, in its order,
// and convert to it.
type opRow = operationByIDRow

func toOperation(row opRow) (storage.OperationRow, error) {
	if _, err := storage.OperationStateOf(row.Status, row.Phase); err != nil {
		return storage.OperationRow{}, err
	}
	return storage.OperationRow{
		OperationID: row.OperationID, RequestID: row.RequestID, Kind: row.Kind, PayloadHash: row.PayloadHash,
		Payload: json.RawMessage(row.Payload), Actor: row.Actor, ActorUserID: row.ActorUserID, HostInstanceID: row.HostInstanceID,
		TargetType: row.TargetType, TargetID: deref(row.TargetID), Phase: row.Phase, Status: row.Status,
		Result: json.RawMessage(row.Result), State: json.RawMessage(row.State), UndoStep: row.UndoStep, Error: deref(row.Error),
	}, nil
}

func oneOperation(row opRow, err error) (storage.OperationRow, bool, error) {
	if errors.Is(err, db.ErrNoRows) {
		return storage.OperationRow{}, false, nil
	}
	if err != nil {
		return storage.OperationRow{}, false, err
	}
	r, err := toOperation(row)
	return r, err == nil, err
}

func toOperations[R any](rows []R, conv func(R) opRow) ([]storage.OperationRow, error) {
	var out []storage.OperationRow
	for _, row := range rows {
		r, err := toOperation(conv(row))
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func opByID(q db.Query, opID string) (storage.OperationRow, bool, error) {
	return oneOperation(operationByID(q, operationByIDParams{OperationID: opID}))
}

func opByRequestID(q db.Query, requestID string) (storage.OperationRow, bool, error) {
	r, err := operationByRequestID(q, operationByRequestIDParams{RequestID: requestID})
	return oneOperation(opRow(r), err)
}

// OperationFound is a lookup that says whether there was a row.
type OperationFound struct {
	Row   storage.OperationRow
	Found bool
}

// ByID reads a journal row.
func (Operations) ByID(opID string) db.Read[OperationFound] {
	return func(q db.Query) (OperationFound, error) {
		r, ok, err := opByID(q, opID)
		return OperationFound{Row: r, Found: ok}, err
	}
}

// ByRequestID reads the journal row of a request id.
func (Operations) ByRequestID(requestID string) db.Read[OperationFound] {
	return func(q db.Query) (OperationFound, error) {
		r, ok, err := opByRequestID(q, requestID)
		return OperationFound{Row: r, Found: ok}, err
	}
}

// Incomplete lists the rows recovery owns, oldest first: every `running` row
// and every `failed / rollback_required` row, whose undo is retried from its
// recorded state (amendments 045, 046).
func (Operations) Incomplete() db.Read[[]storage.OperationRow] {
	return func(q db.Query) ([]storage.OperationRow, error) {
		rows, err := incompleteOperations(q)
		if err != nil {
			return nil, err
		}
		return toOperations(rows, func(r incompleteOperationsRow) opRow { return opRow(r) })
	}
}

// BeginRequest is the insert of a storage command.
type BeginRequest struct {
	RequestID      string // empty: a new one is made
	Kind           string
	Payload        json.RawMessage // the command's payload; its hash is the replay key
	Actor          string
	ActorUserID    *int64
	HostInstanceID string
	TargetType     string
	TargetID       string
	// State is what is known when the command starts (the rollback data of
	// the first effect, when it has any).
	State json.RawMessage
}

// Began is the answer to a begin.
type Began struct {
	Row storage.OperationRow
	// Replay is a row of the same request id, kind and payload: the caller
	// answers it (a completed result, a running refusal) and starts nothing.
	Replay bool
}

// Begin looks the request id up first and inserts only when no row has it
// (amendment 047): a row of the same kind and payload is a replay, any other a
// conflict (ErrLifecycleRequestConflict). The row starts `running /
// prepared`. The precondition of the command itself is read after this, by
// the caller, so a retry of a completed command answers its replay.
func (Operations) Begin(req BeginRequest) db.Write[Began] {
	return func(tx db.Tx) (Began, error) {
		if !storage.IsStorageKind(req.Kind) {
			return Began{}, fmt.Errorf("store: %q is not a storage command", req.Kind)
		}
		if len(req.Payload) == 0 || !json.Valid(req.Payload) {
			return Began{}, fmt.Errorf("store: a storage command needs a JSON payload")
		}
		requestID := strings.TrimSpace(req.RequestID)
		if requestID == "" {
			requestID = tx.NewID().String()
		}
		actor := strings.TrimSpace(req.Actor)
		if actor == "" {
			actor = "server"
		}
		hash := storage.PayloadHash(req.Payload)
		existing, ok, err := opByRequestID(tx, requestID)
		if err != nil {
			return Began{}, err
		}
		switch storage.DecideBegin(ok, existing.Kind, existing.PayloadHash, req.Kind, hash) {
		case storage.BeginReplay:
			if err := storage.Take(storage.OperationTable, stateOf(existing), storage.OperationOnBegin, stateOf(existing)); err != nil {
				return Began{}, err
			}
			return Began{Row: existing, Replay: true}, nil
		case storage.BeginConflict:
			return Began{}, storage.ErrLifecycleRequestConflict
		case storage.BeginInsert:
		}
		if err := storage.Take(storage.OperationTable, storage.OperationNoRow, storage.OperationOnBegin, storage.OperationRunningPrepared); err != nil {
			return Began{}, err
		}
		opID := tx.NewID().String()
		at := now(tx)
		err = insertOperation(tx, insertOperationParams{
			OperationID: opID, RequestID: requestID, Kind: req.Kind, PayloadHash: hash, Payload: db.JSON(req.Payload), Actor: actor,
			ActorUserID: req.ActorUserID, HostInstanceID: strings.TrimSpace(req.HostInstanceID), TargetType: req.TargetType,
			TargetID: optional(req.TargetID), State: jsonOrNil(req.State), CreatedAt: at,
		})
		if err != nil {
			return Began{}, err
		}
		row, _, err := opByID(tx, opID)
		return Began{Row: row}, err
	}
}

// jsonOrNil is NULL for an empty value.
func jsonOrNil(b json.RawMessage) db.JSON {
	if len(b) == 0 {
		return nil
	}
	return db.JSON(b)
}

// stateOf is the state of a row scanOperation read: it checked the pair, and a
// CHECK of the table makes every stored pair one of the machine's states.
func stateOf(r storage.OperationRow) storage.OperationState {
	s, _ := storage.OperationStateOf(r.Status, r.Phase)
	return s
}

func loadOp(tx db.Tx, opID string) (storage.OperationRow, error) {
	r, ok, err := opByID(tx, opID)
	if err != nil {
		return r, err
	}
	if !ok {
		return r, storage.ErrLifecycleOperationNotFound
	}
	return r, nil
}

func settledRefusal(err error) error {
	if storage.Refused(err) {
		return fmt.Errorf("%w: %w", storage.ErrLifecycleOperationSettled, err)
	}
	return err
}

// Save writes the step's state with the phase unchanged (advance-phase to the
// same phase): a step's plan, before its effect.
func (Operations) Save(opID string, state json.RawMessage) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, err := loadOp(tx, opID)
		if err != nil {
			return struct{}{}, err
		}
		s := stateOf(r)
		if err := storage.Take(storage.OperationTable, s, storage.OperationOnAdvancePhase, s); err != nil {
			return struct{}{}, settledRefusal(err)
		}
		return struct{}{}, saveOperationState(tx, saveOperationStateParams{OperationID: opID, State: jsonOrNil(state), UpdatedAt: now(tx)})
	}
}

// Advance writes the phase of a finished step with its state. The phase is one
// of the table's three running phases and never goes back.
func (Operations) Advance(opID, phase string, state json.RawMessage) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, err := loadOp(tx, opID)
		if err != nil {
			return struct{}{}, err
		}
		to, err := storage.OperationStateOf(storage.StatusRunning, phase)
		if err != nil {
			return struct{}{}, err
		}
		if err := storage.Take(storage.OperationTable, stateOf(r), storage.OperationOnAdvancePhase, to); err != nil {
			return struct{}{}, settledRefusal(err)
		}
		return struct{}{}, advanceOperation(tx, advanceOperationParams{OperationID: opID, Phase: phase, State: jsonOrNil(state), UpdatedAt: now(tx)})
	}
}

// Complete settles the row as completed with its result, and records the
// audit row in the same transaction (`succeeded`, or `recovered` when the
// recovery completed it). A row already settled is refused.
func (Operations) Complete(opID string, result json.RawMessage, recovered bool) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, err := loadOp(tx, opID)
		if err != nil {
			return struct{}{}, err
		}
		ev := storage.OperationOnComplete
		if recovered {
			ev = storage.OperationOnCrashRestart
		}
		if err := storage.Take(storage.OperationTable, stateOf(r), ev, storage.OperationCompletedCompleted); err != nil {
			return struct{}{}, settledRefusal(err)
		}
		if err := completeOperation(tx, completeOperationParams{OperationID: opID, Result: jsonOrNil(result), UpdatedAt: now(tx)}); err != nil {
			return struct{}{}, err
		}
		auditResult := storage.AuditResultSucceeded
		if recovered {
			auditResult = storage.AuditResultRecovered
		}
		_, err = RecordAudit(tx, storage.JournalAudit(r, auditResult, "", decodeAny(result)))
		return struct{}{}, err
	}
}

// Fail settles the row as failed and rolled back (every undo that had to run
// returned nil), with the audit row. A Run settles by fail-rolled-back; a
// recovery by crash-restart. A row already settled, or one whose undo failed
// and which a Run does not own, is left as it is (the old statement matched no
// row).
func (Operations) Fail(opID string, state json.RawMessage, cause error, recovered bool) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, ok, err := opByID(tx, opID)
		if err != nil || !ok {
			return struct{}{}, err
		}
		from := stateOf(r)
		ev := storage.OperationOnFailRolledBack
		if recovered {
			ev = storage.OperationOnCrashRestart
		}
		if from.Settled() || (from == storage.OperationFailedRollbackRequired && !recovered) {
			return struct{}{}, nil
		}
		if err := storage.Take(storage.OperationTable, from, ev, storage.OperationRolledBackFailed); err != nil {
			return struct{}{}, settledRefusal(err)
		}
		return struct{}{}, settleRolledBack(tx, r, state, cause, recovered)
	}
}

// UndoFailed records that the undo of step `step` failed. A Run
// (recovered=false) takes fail-rollback-required from `running / *`; a
// recovery (recovered=true) takes crash-restart from `running / *` or
// `failed / rollback_required`. The row becomes `failed / rollback_required`
// with the step's name beside the phase. A Run writes nothing over a row
// already there (it never owns it); a recovery rewrites it with the new step.
// One audit per operation, written from `running / *` only: `failed` for a
// Run, `recovered` (source `recovery`) for a recovery.
func (Operations) UndoFailed(opID, step string, state json.RawMessage, cause error, recovered bool) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, ok, err := opByID(tx, opID)
		if err != nil || !ok {
			return struct{}{}, err
		}
		from := stateOf(r)
		already := from == storage.OperationFailedRollbackRequired
		if from.Settled() || (already && !recovered) {
			return struct{}{}, nil
		}
		ev := storage.OperationOnFailRollbackRequired
		if recovered {
			ev = storage.OperationOnCrashRestart
		}
		if err := storage.Take(storage.OperationTable, from, ev, storage.OperationFailedRollbackRequired); err != nil {
			return struct{}{}, settledRefusal(err)
		}
		if err := undoFailed(tx, undoFailedParams{
			OperationID: opID, UndoStep: step, State: jsonOrNil(state), Error: errText(cause), UpdatedAt: now(tx),
		}); err != nil {
			return struct{}{}, err
		}
		if already {
			// One rollback_required audit per operation (legacy
			// FailLifecycleOperation matches only status 'running').
			return struct{}{}, nil
		}
		auditResult := storage.AuditResultFailed
		if recovered {
			auditResult = storage.AuditResultRecovered
		}
		details := map[string]any{"rolled_back": false}
		if cause != nil {
			details["error"] = cause.Error()
		}
		_, err = RecordAudit(tx, storage.JournalAudit(r, auditResult, storage.PhaseRollbackRequired, details))
		return struct{}{}, err
	}
}

func settleRolledBack(tx db.Tx, r storage.OperationRow, state json.RawMessage, cause error, recovered bool) error {
	if err := settleFailed(tx, settleFailedParams{
		OperationID: r.OperationID, State: jsonOrNil(state), Error: errText(cause), UpdatedAt: now(tx),
	}); err != nil {
		return err
	}
	auditResult := storage.AuditResultFailed
	if recovered {
		auditResult = storage.AuditResultRecovered
	}
	details := map[string]any{"rolled_back": true}
	if cause != nil {
		details["error"] = cause.Error()
	}
	_, err := RecordAudit(tx, storage.JournalAudit(r, auditResult, storage.PhaseFailed, details))
	return err
}

// errText is NULL for no error.
func errText(err error) *string {
	if err == nil {
		return nil
	}
	s := err.Error()
	return &s
}

func decodeAny(b json.RawMessage) any {
	if len(b) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	return v
}

// PatchInitialScanQueued sets `initial_scan_queued` of a completed row's
// result (initial-scan-handoff); a row that is not completed is refused.
func (Operations) PatchInitialScanQueued(opID string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, err := loadOp(tx, opID)
		if err != nil {
			return struct{}{}, err
		}
		s := stateOf(r)
		if err := storage.Take(storage.OperationTable, s, storage.OperationOnInitialScanHandoff, s); err != nil {
			return struct{}{}, settledRefusal(err)
		}
		return struct{}{}, patchInitialScanQueued(tx, patchInitialScanQueuedParams{OperationID: opID, UpdatedAt: now(tx)})
	}
}

// PendingInitialScans lists completed open, copy and adoption rows whose initial
// scan was never queued (initial-scan-retry), oldest first. The old server
// queued the scan of an adoption itself, right after it completed
// (setup_primary.go:428), and its retry listed only the other two; here the
// scan unit's loop queues every one, so an adoption's scan does not wait for
// the periodic one.
func (Operations) PendingInitialScans() db.Read[[]storage.OperationRow] {
	return func(q db.Query) ([]storage.OperationRow, error) {
		rows, err := pendingInitialScans(q)
		if err != nil {
			return nil, err
		}
		return toOperations(rows, func(r pendingInitialScansRow) opRow { return opRow(r) })
	}
}
