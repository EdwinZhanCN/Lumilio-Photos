package store

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/storage"
)

// HostActions is the only writer of host_actions: machine host-action. A
// reader sees the state with its expiry projected (event L on every read);
// every write decides from that projected state through the table.
type HostActions struct{}

// actionRow is the host_actions row every task read of queries.sql returns:
// the generated row types of HostActionByID, HostActionByRequestID,
// ListPendingHostActions and ListHostActionsForActor have its fields, in its
// order, and convert to it.
type actionRow = hostActionByIDRow

func toHostAction(row actionRow, at time.Time) (storage.HostAction, error) {
	a := storage.HostAction{
		ActionID: row.ActionID, RequestID: row.RequestID, RequestHash: row.RequestHash, Kind: storage.HostActionKind(row.Kind),
		Actor: row.Actor, ActorUserID: row.ActorUserID, HostInstanceID: row.HostInstanceID, SessionID: row.SessionID,
		Nonce: row.Nonce, Status: row.Status,
	}
	if row.ExpectedVersion > 0 {
		a.ExpectedVersion = uint64(row.ExpectedVersion)
	}
	if err := json.Unmarshal([]byte(row.RequestSummary), &a.Summary); err != nil {
		return storage.HostAction{}, fmt.Errorf("decode host action summary: %w", err)
	}
	a.SelectedPath, a.ErrorCode, a.ErrorMessage = deref(row.SelectedPath), deref(row.ErrorCode), deref(row.ErrorMessage)
	if len(row.Result) > 0 {
		var r storage.HostActionResult
		if err := json.Unmarshal(row.Result, &r); err != nil {
			return storage.HostAction{}, fmt.Errorf("decode host action result: %w", err)
		}
		a.Result = &r
	}
	a.ExpiresAt, a.CreatedAt, a.UpdatedAt = row.ExpiresAt.Time, row.CreatedAt.Time, row.UpdatedAt.Time
	if row.CompletedAt.Valid {
		t := row.CompletedAt.Time
		a.CompletedAt = &t
	}
	stored, err := storage.HostActionStateOf(a.Status, a.Result)
	if err != nil {
		return storage.HostAction{}, err
	}
	a.State = storage.ProjectHostAction(stored, a.ExpiresAt, at)
	if a.State == storage.HostActionExpired && stored != storage.HostActionExpired {
		// Shown as expired on every read even when not yet stored.
		a.ErrorCode, a.ErrorMessage = "expired", "Native host approval expired"
		t := a.ExpiresAt
		a.CompletedAt = &t
	}
	return a, nil
}

func oneHostAction(row actionRow, err error, at time.Time) (storage.HostAction, bool, error) {
	if errors.Is(err, db.ErrNoRows) {
		return storage.HostAction{}, false, nil
	}
	if err != nil {
		return storage.HostAction{}, false, err
	}
	a, err := toHostAction(row, at)
	return a, err == nil, err
}

func actionByID(q db.Query, at time.Time, actionID string) (storage.HostAction, bool, error) {
	r, err := hostActionByID(q, hostActionByIDParams{ActionID: actionID})
	return oneHostAction(r, err, at)
}

func actionByRequestID(q db.Query, at time.Time, requestID string) (storage.HostAction, bool, error) {
	r, err := hostActionByRequestID(q, hostActionByRequestIDParams{RequestID: requestID})
	return oneHostAction(actionRow(r), err, at)
}

// ActionFound is a lookup that says whether there was a row.
type ActionFound struct {
	Action storage.HostAction
	Found  bool
}

// ByID reads a task, its expiry projected at `at`.
func (HostActions) ByID(actionID string, at time.Time) db.Read[ActionFound] {
	return func(q db.Query) (ActionFound, error) {
		a, ok, err := actionByID(q, at, actionID)
		return ActionFound{Action: a, Found: ok}, err
	}
}

// ByRequestID reads the task of a request id.
func (HostActions) ByRequestID(requestID string, at time.Time) db.Read[ActionFound] {
	return func(q db.Query) (ActionFound, error) {
		a, ok, err := actionByRequestID(q, at, requestID)
		return ActionFound{Action: a, Found: ok}, err
	}
}

// unexpired converts the rows of a list read, those past their expiry left
// out.
func unexpired[R any](rows []R, err error, conv func(R) actionRow, at time.Time) ([]storage.HostAction, error) {
	if err != nil {
		return nil, err
	}
	var out []storage.HostAction
	for _, row := range rows {
		a, err := toHostAction(conv(row), at)
		if err != nil {
			return nil, err
		}
		if a.State == storage.HostActionExpired {
			continue
		}
		out = append(out, a)
	}
	return out, nil
}

// ListPending reads the tasks waiting for the Desktop (pending or deciding),
// oldest first, those past their expiry left out.
func (HostActions) ListPending(at time.Time) db.Read[[]storage.HostAction] {
	return func(q db.Query) ([]storage.HostAction, error) {
		rows, err := listPendingHostActions(q)
		return unexpired(rows, err, func(r listPendingHostActionsRow) actionRow { return actionRow(r) }, at)
	}
}

// ListForActor reads the unfinished tasks of one web actor, newest first, so a
// refreshed browser recovers its own tasks and no one else's.
func (HostActions) ListForActor(userID int64, at time.Time) db.Read[[]storage.HostAction] {
	return func(q db.Query) ([]storage.HostAction, error) {
		rows, err := listHostActionsForActor(q, listHostActionsForActorParams{ActorUserID: &userID})
		return unexpired(rows, err, func(r listHostActionsForActorRow) actionRow { return actionRow(r) }, at)
	}
}

// Created is the answer to a create.
type Created struct {
	Action storage.HostAction
	// Replay is an existing task of the same request (CreateReplay, A).
	Replay bool
}

// Create makes a task in the state `(none)` x N Create leads to (pending),
// or answers the task of the same request id when the request hash is the
// same (A); another request under the same id is ErrHostActionConflict (B).
// The read by request id and the insert are one write transaction. The nonce is made by the caller from the system's
// randomness; it must be at least 32 characters and is never reused.
func (HostActions) Create(in storage.HostActionCreate, nonce string) db.Write[Created] {
	return func(tx db.Tx) (Created, error) {
		if err := storage.ValidateHostActionCreate(in); err != nil {
			return Created{}, err
		}
		if len(nonce) < 32 {
			return Created{}, fmt.Errorf("%w: nonce is shorter than 32 characters", storage.ErrHostActionInvalid)
		}
		requestID := strings.TrimSpace(in.RequestID)
		if requestID == "" {
			requestID = tx.NewID().String()
		}
		in.RequestID = requestID
		hash, err := storage.HostActionRequestHash(in)
		if err != nil {
			return Created{}, err
		}
		at := tx.Now()
		a, found, err := actionByRequestID(tx, at, requestID)
		if err != nil {
			return Created{}, err
		}
		state, err := storage.DecideHostActionCreate(found, a.State, a.RequestHash == hash)
		if err != nil {
			return Created{}, err
		}
		if found {
			return Created{Action: a, Replay: true}, nil
		}
		summary, err := json.Marshal(in.Summary)
		if err != nil {
			return Created{}, fmt.Errorf("encode host action summary: %w", err)
		}
		actor := strings.TrimSpace(in.Actor)
		if actor == "" {
			actor = "web:admin"
		}
		aid := tx.NewID().String()
		ts := now(tx)
		expires := db.TimeOf(at.Add(storage.HostActionTTL(in.TTL)))
		if err := insertHostAction(tx, insertHostActionParams{
			ActionID: aid, RequestID: requestID, RequestHash: hash, Kind: string(in.Kind), Actor: actor, ActorUserID: in.ActorUserID,
			SessionID: strings.TrimSpace(in.SessionID), RequestSummary: string(summary), ExpectedVersion: int64(in.ExpectedVersion),
			Nonce: nonce, Status: state.Status(), ExpiresAt: expires, CreatedAt: ts,
		}); err != nil {
			return Created{}, err
		}
		made, err := loadAction(tx, aid, storage.HostActionOnNCreate, storage.DesktopCaller())
		return Created{Action: made}, err
	}
}

func nonceOK(a storage.HostAction, nonce string) bool {
	return subtle.ConstantTimeCompare([]byte(a.Nonce), []byte(strings.TrimSpace(nonce))) == 1
}

// loadAction reads the task event ev is raised on, by c. An action id that
// names no row is the `(none)` row's cell of ev (DecideHostActionMiss): a
// refusal, or no row and nothing written (L, M, cancel-during-run), which
// answers ErrHostActionNotFound with the stepped cell, since there is no task
// to answer.
func loadAction(tx db.Tx, actionID string, ev storage.HostActionEvent, c storage.HostCaller) (storage.HostAction, error) {
	a, ok, err := actionByID(tx, tx.Now(), actionID)
	if err != nil || ok {
		return a, err
	}
	if err := storage.DecideHostActionMiss(ev, c); err != nil {
		return a, err
	}
	return a, fmt.Errorf("%w: %v takes no row", storage.ErrHostActionNotFound, ev)
}

func (HostActions) notPending(err error) error {
	if storage.Refused(err) {
		return fmt.Errorf("%w: %w", storage.ErrHostActionNotPending, err)
	}
	return err
}

// BindVersion binds a pending task to the Desktop's storage snapshot (C):
// only with the nonce, only while pending or deciding, and a repeat of the
// same version writes nothing. A newer presentation rebinds.
func (h HostActions) BindVersion(actionID, nonce string, version uint64) db.Write[storage.HostAction] {
	return func(tx db.Tx) (storage.HostAction, error) {
		if version == 0 {
			return storage.HostAction{}, fmt.Errorf("%w: expected storage version must be non-zero", storage.ErrHostActionInvalid)
		}
		ev, desktop := storage.HostActionOnCBindVersion, storage.DesktopCaller()
		a, err := loadAction(tx, actionID, ev, desktop)
		if err != nil {
			return a, err
		}
		if err := storage.DecideHostActionNonce(a.State, ev, nonceOK(a, nonce)); err != nil {
			return a, err
		}
		if err := storage.Take(storage.HostActionTable, a.State, ev, a.State); err != nil {
			return a, h.notPending(err)
		}
		if a.ExpectedVersion == version {
			return a, nil
		}
		if err := bindVersion(tx, bindVersionParams{ActionID: actionID, ExpectedVersion: int64(version), UpdatedAt: now(tx)}); err != nil {
			return a, err
		}
		return loadAction(tx, actionID, ev, desktop)
	}
}

// Claim is the native execute of a task: the pending task goes `running` with
// the host instance and the selected path (D), or a risk pause resumes (E)
// when every reported risk is acknowledged and the nonce is right (F
// otherwise: *storage.RiskConfirmationError).
type Claim struct {
	ActionID       string
	Nonce          string
	HostInstanceID string
	// SelectedPath is the canonical path the Desktop chose; a resumed risk
	// pause uses the stored one.
	SelectedPath      string
	AcknowledgedRisks []string
}

// Claimed is the answer to a claim.
type Claimed struct {
	Action storage.HostAction
	// Expired: the task was past its expiry; it is stored `expired` (L) and
	// the caller refuses with ErrHostActionNotPending. A refusal inside the
	// write would roll that back, so it is an answer.
	Expired bool
}

// Claim takes the task for execution.
func (h HostActions) Claim(c Claim) db.Write[Claimed] {
	return func(tx db.Tx) (Claimed, error) {
		desktop := storage.DesktopCaller()
		a, err := loadAction(tx, c.ActionID, storage.HostActionOnDNativeExecute, desktop)
		if err != nil {
			return Claimed{}, err
		}
		// The execute is D, or on a risk pause E (every reported risk
		// acknowledged) or F (host_action.go:517-526).
		host, path := strings.TrimSpace(c.HostInstanceID), c.SelectedPath
		ev, reported := storage.HostActionOnDNativeExecute, []string(nil)
		if a.State == storage.HostActionNeedsDecisionRisk {
			reported = a.Result.Conflict.RiskWarnings
			ev = storage.HostActionOnFResumeRiskNotAcked
			if storage.AcknowledgesRisks(c.AcknowledgedRisks, reported) {
				ev = storage.HostActionOnEResumeRiskAcked
			}
		}
		if err := storage.DecideHostActionNonce(a.State, ev, nonceOK(a, c.Nonce)); err != nil {
			return Claimed{}, err
		}
		if a.State == storage.HostActionExpired && a.Status != storage.StatusExpired {
			if err := h.storeExpired(tx, a); err != nil {
				return Claimed{}, err
			}
			a, err = loadAction(tx, c.ActionID, ev, desktop)
			return Claimed{Action: a, Expired: true}, err
		}
		if ev == storage.HostActionOnFResumeRiskNotAcked {
			return Claimed{}, storage.StepRefusal(storage.HostActionTable, a.State, ev, "StorageRiskConfirmationError", &storage.RiskConfirmationError{Risks: reported})
		}
		if ev == storage.HostActionOnEResumeRiskAcked {
			path = a.SelectedPath
			if host == "" {
				host = a.HostInstanceID
			}
		}
		if err := storage.Take(storage.HostActionTable, a.State, ev, storage.HostActionRunning); err != nil {
			return Claimed{}, h.notPending(err)
		}
		if path == "" {
			return Claimed{}, fmt.Errorf("%w: no selected path", storage.ErrHostActionInvalid)
		}
		res, err := claimHostAction(tx, claimHostActionParams{
			ActionID: c.ActionID, HostInstanceID: host, SelectedPath: &path, UpdatedAt: now(tx), Status: a.Status,
		})
		if err != nil {
			return Claimed{}, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return Claimed{}, storage.ErrHostActionNotPending
		}
		a, err = loadAction(tx, c.ActionID, ev, desktop)
		return Claimed{Action: a}, err
	}
}

// Resolve applies an answer to a task stopped at a decision, by c (an
// administrator through the resolve route): confirm_risk with every risk
// acknowledged resumes it (E), an identity answer the conflict allows resumes
// it (G) on the path already chosen. A caller who did not create the task is
// refused first with ErrHostActionNotOwned (the owner refusal of the cell). A
// risk pause answered otherwise, or with a risk missing, is
// *storage.RiskConfirmationError (F); an identity answer not allowed is
// ErrHostActionResolution (G2); a task not at a decision is
// ErrHostActionDecisionNeeded. Each refusal is the cell's.
func (h HostActions) Resolve(actionID string, c storage.HostCaller, resolution storage.Resolution, acknowledged []string) db.Write[storage.HostAction] {
	return func(tx db.Tx) (storage.HostAction, error) {
		a, err := loadAction(tx, actionID, storage.HostActionOnEResumeRiskAcked, c)
		if err != nil {
			return a, err
		}
		var conflict *storage.HostActionConflict
		if a.Result != nil {
			conflict = a.Result.Conflict
		}
		acked := conflict != nil && storage.AcknowledgesRisks(acknowledged, conflict.RiskWarnings)
		ev := storage.ResolveEvent(a.State, conflict, resolution, acked)
		if err := storage.DecideHostActionOwner(a, ev, c); err != nil {
			return a, err
		}
		if ev == storage.HostActionOnFResumeRiskNotAcked {
			var risks []string
			if conflict != nil {
				risks = conflict.RiskWarnings
			}
			return a, storage.StepRefusal(storage.HostActionTable, a.State, ev, "StorageRiskConfirmationError", &storage.RiskConfirmationError{Risks: risks})
		}
		if ev == storage.HostActionOnG2ResolveIdentityNotAllowed {
			return a, storage.StepRefusal(storage.HostActionTable, a.State, ev, "unsupported host action resolution", fmt.Errorf("%w: %q", storage.ErrHostActionResolution, resolution))
		}
		if err := storage.Take(storage.HostActionTable, a.State, ev, storage.HostActionRunning); err != nil {
			if storage.Refused(err) {
				return a, storage.StepRefusal(storage.HostActionTable, a.State, ev, "ErrHostActionDecisionNeeded", storage.ErrHostActionDecisionNeeded)
			}
			return a, err
		}
		if err := resolveHostAction(tx, resolveHostActionParams{ActionID: actionID, UpdatedAt: now(tx)}); err != nil {
			return a, err
		}
		return loadAction(tx, actionID, ev, c)
	}
}

// StopForDecision stops a running task at a decision (K1 for a risk, K2 for an
// identity conflict): it stores the conflict as the result and the selected
// path. The conflict's type says which.
func (h HostActions) StopForDecision(actionID, selectedPath string, conflict storage.HostActionConflict) db.Write[storage.HostAction] {
	return func(tx db.Tx) (storage.HostAction, error) {
		to, code, message := storage.HostActionNeedsDecisionIdentity, "identity_conflict", "A repository or Storage Location identity is already registered"
		ev := storage.HostActionOnK2RunStopsForIdentity
		if conflict.Type == storage.ConflictStorageRisk {
			to, code, message = storage.HostActionNeedsDecisionRisk, "risk_confirmation", "Storage risks must be acknowledged before continuing"
			ev = storage.HostActionOnK1RunStopsForRisk
		}
		a, err := loadAction(tx, actionID, ev, storage.DesktopCaller())
		if err != nil {
			return a, err
		}
		if conflict.Type != storage.ConflictStorageRisk && len(conflict.Actions) == 0 {
			// The statement's guard `status = 'running'` is K2's: a task
			// not running refuses it (not-running).
			if err := storage.Take(storage.HostActionTable, a.State, ev, to); err != nil {
				return a, h.notPending(err)
			}
			// No answer is allowed: the identity is online elsewhere, so the
			// run fails (event J; legacy host_action.go:843-845).
			return h.Finish(actionID, false, nil, "duplicate_identity_online", "The original and selected copy are both online")(tx)
		}
		if err := storage.Take(storage.HostActionTable, a.State, ev, to); err != nil {
			return a, h.notPending(err)
		}
		encoded, err := json.Marshal(storage.HostActionResult{Conflict: &conflict})
		if err != nil {
			return a, err
		}
		if err := stopForDecision(tx, stopForDecisionParams{
			ActionID: actionID, SelectedPath: &selectedPath, Result: db.JSON(encoded), ErrorCode: &code, ErrorMessage: &message, UpdatedAt: now(tx),
		}); err != nil {
			return a, err
		}
		return loadAction(tx, actionID, ev, storage.DesktopCaller())
	}
}

// Finish settles a task: succeeded with its result (I) from `running`, or
// failed with a typed code and message (J) from pending or running. The audit
// row is written in the same transaction. A task that is already terminal is
// left as it is and nothing is written (the old statement matched no row).
func (h HostActions) Finish(actionID string, succeeded bool, result *storage.HostActionResult, code, message string) db.Write[storage.HostAction] {
	return func(tx db.Tx) (storage.HostAction, error) {
		ev, to, status := storage.HostActionOnJRunFails, storage.HostActionFailed, storage.StatusHostFailed
		if succeeded {
			ev, to, status = storage.HostActionOnIRunSucceeds, storage.HostActionSucceeded, storage.StatusSucceeded
		}
		a, err := loadAction(tx, actionID, ev, storage.DesktopCaller())
		if err != nil {
			return a, err
		}
		// A terminal task, stored or projected, is `-> itself`: the old
		// statement's guard matched no row (host_action.go:904-912).
		if stored := storage.HostActionStateStored(a); stored.Terminal() || a.State.Terminal() {
			end := a.State
			if stored.Terminal() {
				end = stored
			}
			if err := storage.Take(storage.HostActionTable, end, ev, end); err != nil {
				return a, h.notPending(err)
			}
			return a, nil
		}
		if err := storage.Take(storage.HostActionTable, a.State, ev, to); err != nil {
			return a, h.notPending(err)
		}
		var encoded db.JSON
		if result != nil {
			b, err := json.Marshal(result)
			if err != nil {
				return a, err
			}
			encoded = db.JSON(b)
		}
		if err := finishHostAction(tx, finishHostActionParams{
			ActionID: actionID, Status: status, Result: encoded, ErrorCode: code, ErrorMessage: message, UpdatedAt: now(tx),
		}); err != nil {
			return a, err
		}
		if _, err := RecordAudit(tx, storage.HostActionAudit(a, status, result, code, message)); err != nil {
			return a, err
		}
		return loadAction(tx, actionID, ev, storage.DesktopCaller())
	}
}

// Cancel cancels a pending or deciding task that has not expired (H), by c:
// an administrator through the cancel route, who is refused first with
// ErrHostActionNotOwned when they did not create it, or the Desktop, which
// checks no owner (E119) and whose cancel of no row is ErrHostActionNotPending.
func (h HostActions) Cancel(actionID string, c storage.HostCaller) db.Write[storage.HostAction] {
	return func(tx db.Tx) (storage.HostAction, error) {
		ev := storage.HostActionOnHCancel
		a, err := loadAction(tx, actionID, ev, c)
		if err != nil {
			return a, err
		}
		if err := storage.DecideHostActionOwner(a, ev, c); err != nil {
			return a, err
		}
		if err := storage.Take(storage.HostActionTable, a.State, storage.HostActionOnHCancel, storage.HostActionCancelled); err != nil {
			return a, h.notPending(err)
		}
		if err := cancelHostAction(tx, cancelHostActionParams{ActionID: actionID, UpdatedAt: now(tx)}); err != nil {
			return a, err
		}
		return loadAction(tx, actionID, ev, c)
	}
}

func (HostActions) storeExpired(tx db.Tx, a storage.HostAction) error {
	if err := storage.Take(storage.HostActionTable, storage.HostActionStateStored(a), storage.HostActionOnLTTLElapses, storage.HostActionExpired); err != nil {
		return err
	}
	return storeExpired(tx, storeExpiredParams{ActionID: a.ActionID, UpdatedAt: now(tx)})
}

// ExpirePending stores every pending or deciding task past its expiry as
// expired (L); it answers the number stored.
func (HostActions) ExpirePending() db.Write[int64] {
	return func(tx db.Tx) (int64, error) { return expireAll(tx) }
}

func expireAll(tx db.Tx) (int64, error) {
	for _, s := range []storage.HostActionState{storage.HostActionPending, storage.HostActionNeedsDecisionRisk, storage.HostActionNeedsDecisionIdentity} {
		if err := storage.Take(storage.HostActionTable, s, storage.HostActionOnLTTLElapses, storage.HostActionExpired); err != nil {
			return 0, err
		}
	}
	res, err := expirePending(tx, expirePendingParams{UpdatedAt: now(tx)})
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RecoverInterrupted is the start-up recovery (M): a task left `running` goes
// back to `pending` so the Desktop can approve it again, then stale tasks
// expire. The replay is safe because the mutations a task reaches are
// idempotent. It answers the number of tasks returned to pending.
func (HostActions) RecoverInterrupted() db.Write[int64] {
	return func(tx db.Tx) (int64, error) {
		if err := storage.Take(storage.HostActionTable, storage.HostActionRunning, storage.HostActionOnMRestartRecovery, storage.HostActionPending); err != nil {
			return 0, err
		}
		res, err := recoverInterrupted(tx, recoverInterruptedParams{UpdatedAt: now(tx)})
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		if _, err := expireAll(tx); err != nil {
			return 0, err
		}
		return n, nil
	}
}
