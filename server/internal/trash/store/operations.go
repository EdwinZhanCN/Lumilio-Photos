package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/trash"
)

// Operations is the only writer of trash_operations: machines
// trash-assets-operation and restore-assets-operation, the row a step list of
// trash/ops advances (DESIGN 6.8). Each function is one write transaction that
// reads the row, derives its state, asks the table through a decision of
// internal/trash, writes, and records the audit row where the old code did.
type Operations struct{}

// Actor is who a journal row is for: the audit's actor and the request id the
// Idempotency-Key becomes.
type Actor struct {
	// RequestID is the journal request id; empty makes a new one.
	RequestID string
	// Name is the actor string (`web:user:1`); empty is `server`.
	Name string
	// UserID is the signed-in user, nil for the server.
	UserID *int64
}

// ByID reads a journal row.
func (Operations) ByID(operationID string) db.Read[trash.OperationRow] {
	return func(q db.Query) (trash.OperationRow, error) { return loadOperation(q, operationID) }
}

// Found is a lookup that says whether there was a row.
type Found struct {
	Row   trash.OperationRow
	Found bool
}

// ByRequestID reads the journal row of a request id.
func (Operations) ByRequestID(requestID string) db.Read[Found] {
	return func(q db.Query) (Found, error) {
		r, ok, err := operationByRequest(q, requestID)
		return Found{Row: r, Found: ok}, err
	}
}

// Incomplete lists the rows recovery owns, oldest first: every `running` row
// (legacy: ListIncompleteLifecycleOperations, for the two trash kinds).
func (Operations) Incomplete() db.Read[[]trash.OperationRow] {
	return func(q db.Query) ([]trash.OperationRow, error) {
		rows, err := selectIncomplete(q)
		if err != nil {
			return nil, err
		}
		out := make([]trash.OperationRow, 0, len(rows))
		for _, r := range rows {
			out = append(out, operationOf(selectOperationRow(r)))
		}
		return out, nil
	}
}

func loadOperation(q db.Query, operationID string) (trash.OperationRow, error) {
	r, err := selectOperation(q, selectOperationParams{OperationID: operationID})
	if noRows(err) {
		return trash.OperationRow{}, ErrNotFound
	}
	if err != nil {
		return trash.OperationRow{}, err
	}
	return operationOf(r), nil
}

func operationByRequest(q db.Query, requestID string) (trash.OperationRow, bool, error) {
	r, err := selectOperationByRequest(q, selectOperationByRequestParams{RequestID: requestID})
	if noRows(err) {
		return trash.OperationRow{}, false, nil
	}
	if err != nil {
		return trash.OperationRow{}, false, err
	}
	return operationOf(selectOperationRow(r)), true, nil
}

// BeginDelete is E1: it re-reads, inside the transaction, that every Asset of
// the plan still exists (a purge between the View and the journal is
// ErrAssetGone) and that no running Restore journal names one of its entries
// (ErrJournalRunning), and inserts the row `running / prepared` with the
// plan's payload. A request id a row already has is ErrRequestExists.
func (Operations) BeginDelete(a Actor, plan trash.DeletePlan) db.Write[trash.OperationRow] {
	return func(tx db.Tx) (trash.OperationRow, error) {
		if plan.Empty() || len(plan.AssetIDs) == 0 {
			return trash.OperationRow{}, fmt.Errorf("%w: a Delete journal names a move", trash.ErrInvalid)
		}
		entries := make([]id.ID, 0, len(plan.Moves))
		for _, m := range plan.Moves {
			entries = append(entries, m.EntryID)
		}
		return begin(tx, trash.KindTrashAssets, a, plan.AssetIDs, entries, plan.Payload())
	}
}

// BeginRestore is R1.
func (Operations) BeginRestore(a Actor, payload trash.RestorePayload) db.Write[trash.OperationRow] {
	return func(tx db.Tx) (trash.OperationRow, error) {
		if len(payload.Moves) == 0 || len(payload.AssetIDs) == 0 {
			return trash.OperationRow{}, fmt.Errorf("%w: a Restore journal names a move", trash.ErrInvalid)
		}
		entries := make([]id.ID, 0, len(payload.Moves))
		for _, m := range payload.Moves {
			entries = append(entries, m.EntryID)
		}
		return begin(tx, trash.KindRestoreAssets, a, payload.AssetIDs, entries, payload)
	}
}

func begin(tx db.Tx, kind string, a Actor, assets, entries []id.ID, payload any) (trash.OperationRow, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return trash.OperationRow{}, err
	}
	sum := sha256.Sum256(encoded)
	requestID := strings.TrimSpace(a.RequestID)
	if requestID == "" {
		requestID = tx.NewID().String()
	}
	actor := strings.TrimSpace(a.Name)
	if actor == "" {
		actor = "server"
	}
	var facts trash.BeginFacts
	existing, ok, err := operationByRequest(tx, requestID)
	if err != nil {
		return trash.OperationRow{}, err
	}
	if ok {
		facts.Existing = &existing
	}
	if facts.GoneAssets, err = goneAssets(tx, assets); err != nil {
		return trash.OperationRow{}, err
	}
	if facts.BusyEntries, err = entriesOfRunningRestores(tx, entries); err != nil {
		return trash.OperationRow{}, err
	}
	switch kind {
	case trash.KindTrashAssets:
		_, err = trash.DecideBeginDelete(facts)
	case trash.KindRestoreAssets:
		_, err = trash.DecideBeginRestore(facts)
	default:
		return trash.OperationRow{}, fmt.Errorf("%w: kind %q", trash.ErrInvalid, kind)
	}
	if err != nil {
		return trash.OperationRow{}, err
	}
	opID := tx.NewID().String()
	if err := insertOperation(tx, insertOperationParams{
		OperationID: opID, RequestID: requestID, Kind: kind, PayloadHash: hex.EncodeToString(sum[:]), Payload: db.JSON(encoded),
		Actor: actor, ActorUserID: a.UserID, TargetID: assets[0].String(), CreatedAt: micros(tx.Now()),
	}); err != nil {
		return trash.OperationRow{}, fmt.Errorf("begin %s journal: %w", kind, err)
	}
	return loadOperation(tx, opID)
}

// goneAssets lists the Assets of a request that no longer exist.
func goneAssets(q db.Query, assets []id.ID) ([]id.ID, error) {
	// sqlc:unsupported json_each the one parameter is the array json_each reads, which sqlc v1.30.0 drops
	rows := q.Rows(`SELECT value FROM json_each(?1) WHERE value NOT IN (SELECT asset_id FROM assets) ORDER BY value`, db.IDsParam(assets))
	return idsOf(rows)
}

// entriesOfRunningRestores lists the entries of the request that a running
// Restore journal names (amendment 051).
func entriesOfRunningRestores(q db.Query, entries []id.ID) ([]id.ID, error) {
	// sqlc:unsupported json_each json_each(?1) and json_each(op.payload, ...) as tables; sqlc v1.30.0 refuses the alias
	rows := q.Rows(`SELECT DISTINCT wanted.value FROM json_each(?1) wanted
		WHERE EXISTS (SELECT 1 FROM trash_operations op, json_each(op.payload, '$.moves') move
			WHERE op.status = 'running' AND op.kind = 'restore_assets' AND json_extract(move.value, '$.entry_id') = wanted.value)
		ORDER BY wanted.value`, db.IDsParam(entries))
	return idsOf(rows)
}

// namedByRunning reports which of the Assets a running Delete or Restore
// journal names (the guard of a purge, amendment 015).
func namedByRunning(q db.Query, assets []id.ID) (map[id.ID]bool, error) {
	// sqlc:unsupported json_each json_each(?1) and json_each(op.payload, ...) as tables; sqlc v1.30.0 refuses the alias
	rows := q.Rows(`SELECT DISTINCT wanted.value FROM json_each(?1) wanted
		WHERE EXISTS (SELECT 1 FROM trash_operations op, json_each(op.payload, '$.asset_ids') named
			WHERE op.status = 'running' AND named.value = wanted.value)`, db.IDsParam(assets))
	found, err := idsOf(rows)
	out := make(map[id.ID]bool, len(found))
	for _, v := range found {
		out[v] = true
	}
	return out, err
}

func idsOf(rows db.Rows) ([]id.ID, error) {
	defer func() { _ = rows.Close() }()
	var out []id.ID
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		v, err := parseID(s)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Advance is E6 (a Delete) or R5 (a Restore): every move is done, the phase
// becomes filesystem_applied. A row that is not at prepared is a refusal of
// the table.
func (Operations) Advance(operationID string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		r, err := loadOperation(tx, operationID)
		if err != nil {
			return struct{}{}, err
		}
		switch r.Kind {
		case trash.KindTrashAssets:
			from, err := r.TrashState()
			if err != nil {
				return struct{}{}, err
			}
			if _, err := trash.DecideAdvanceDelete(from); err != nil {
				return struct{}{}, err
			}
		default:
			from, err := r.RestoreState()
			if err != nil {
				return struct{}{}, err
			}
			if _, err := trash.DecideAdvanceRestore(from); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, advancePhase(tx, operationID, trash.PhasePrepared, trash.PhaseFilesystemApplied)
	}
}

// advancePhase moves a running row from one phase to the next; the WHERE is
// the old UpdateLifecycleOperationPhase's (status running) and the phase read.
func advancePhase(tx db.Tx, operationID, from, to string) error {
	n, err := updatePhase(tx, updatePhaseParams{ToPhase: to, UpdatedAt: micros(tx.Now()), OperationID: operationID, FromPhase: from})
	if err != nil {
		return fmt.Errorf("advance journal: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: the journal row is not at %s", ErrNotFound, from)
	}
	return nil
}

func errText(err error) *string {
	if err == nil {
		return nil
	}
	s := err.Error()
	return &s
}

func auditOf(r trash.OperationRow, result, stage string, details map[string]any) storage.AuditInput {
	return storage.AuditInput{
		Actor: r.Actor, ActorUserID: r.ActorUserID, RequestID: r.RequestID, OperationID: r.OperationID,
		Action: r.Kind, TargetType: "asset", TargetID: r.TargetID, ConfirmationType: "none",
		Result: result, FailureStage: stage, Details: details,
	}
}

// settle settles a running row as completed with its result and the audit
// row, in the caller's transaction (legacy: completeJournalTx).
func settle(tx db.Tx, r trash.OperationRow, by trash.By, details map[string]any) error {
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	n, err := completeOperation(tx, completeOperationParams{OperationID: r.OperationID, Result: db.JSON(encoded), UpdatedAt: micros(tx.Now())})
	if err != nil {
		return fmt.Errorf("complete journal: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: the journal row is no longer running", ErrNotFound)
	}
	_, err = storagestore.RecordAudit(tx, auditOf(r, trash.AuditResult(by), "", details))
	return err
}

// fail settles a running row as rolled back, with the audit row `failed`
// (legacy: failJournal).
func fail(tx db.Tx, r trash.OperationRow, stage string, cause error) error {
	n, err := rollBackOperation(tx, rollBackOperationParams{OperationID: r.OperationID, Error: errText(cause), UpdatedAt: micros(tx.Now())})
	if err != nil {
		return fmt.Errorf("fail journal: %w", err)
	}
	if n != 1 {
		return fmt.Errorf("%w: the journal row is no longer running", ErrNotFound)
	}
	details := map[string]any{}
	if cause != nil {
		details["error"] = cause.Error()
	}
	_, err = storagestore.RecordAudit(tx, auditOf(r, storage.AuditResultFailed, stage, details))
	return err
}

// FailDeleteIn is the end of a Delete whose move failed.
type FailDeleteIn struct {
	OperationID string
	Failure     trash.DeleteFailure
	// Kept are the moves that could not be put back and stay in the trash
	// (SomeKept only); they are committed trashed in this transaction.
	Kept      []TrashedMove
	DeletedAt time.Time
	// RetentionDays is as CommitTrashIn's, for the kept files' rows.
	RetentionDays int
	Stage         string
	Cause         error
}

// FailDelete is E3, E4 or E5: the journal is rolled back, and for E4 the files
// that stayed in the trash are committed trashed in the same transaction
// (amendment 042). If the transaction fails nothing is committed and the
// journal stays `prepared` for recovery (E10).
func (Operations) FailDelete(in FailDeleteIn) db.Write[trash.OperationRow] {
	return func(tx db.Tx) (trash.OperationRow, error) {
		r, err := loadOperation(tx, in.OperationID)
		if err != nil {
			return trash.OperationRow{}, err
		}
		if r.Kind != trash.KindTrashAssets {
			return trash.OperationRow{}, fmt.Errorf("%w: %s is not a Delete journal", trash.ErrInvalid, in.OperationID)
		}
		if (in.Failure == trash.SomeKept) != (len(in.Kept) > 0) {
			return trash.OperationRow{}, fmt.Errorf("%w: kept files go with a failure that kept some", trash.ErrInvalid)
		}
		from, err := r.TrashState()
		if err != nil {
			return trash.OperationRow{}, err
		}
		if _, _, err := trash.DecideDeleteFailure(from, in.Failure); err != nil {
			return trash.OperationRow{}, err
		}
		if len(in.Kept) > 0 {
			if _, err := commitMoves(tx, in.Kept, in.DeletedAt, in.RetentionDays); err != nil {
				return trash.OperationRow{}, err
			}
		}
		if err := fail(tx, r, in.Stage, in.Cause); err != nil {
			return trash.OperationRow{}, err
		}
		return loadOperation(tx, in.OperationID)
	}
}

// FailRestore is R3 or R4: the files the moves took out are back in the trash
// and the journal is rolled back.
func (Operations) FailRestore(operationID string, repositoryUnavailable bool, stage string, cause error) db.Write[trash.OperationRow] {
	return func(tx db.Tx) (trash.OperationRow, error) {
		r, err := loadOperation(tx, operationID)
		if err != nil {
			return trash.OperationRow{}, err
		}
		if r.Kind != trash.KindRestoreAssets {
			return trash.OperationRow{}, fmt.Errorf("%w: %s is not a Restore journal", trash.ErrInvalid, operationID)
		}
		from, err := r.RestoreState()
		if err != nil {
			return trash.OperationRow{}, err
		}
		if _, _, err := trash.DecideRestoreFailure(from, repositoryUnavailable); err != nil {
			return trash.OperationRow{}, err
		}
		if err := fail(tx, r, stage, cause); err != nil {
			return trash.OperationRow{}, err
		}
		return loadOperation(tx, operationID)
	}
}

// ErrKind is a journal of the other kind than the function serves.
var ErrKind = errors.New("trash store: the journal is of another kind")
