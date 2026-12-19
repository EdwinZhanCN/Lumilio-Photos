// Package store is the store of the backup unit: the table
// catalog_backup_requests and its only writer, Requests (machine
// catalog-backup-request, DESIGN 5.4, 6.3). A request is a receipt of kind
// `backup` (receipt/store) and a request row written in one transaction
// (followers.tsv, amendment 305); its state is the receipt's, which E6 settles
// through receipt/store as well. Every transition is load, decide (a pure
// function of internal/backup, through its table), apply.
package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/backup"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	setupstore "lumilio.dev/server/internal/setup/store"
	"lumilio.dev/server/internal/work/states"
)

// Requests is the only writer of catalog_backup_requests.
type Requests struct{}

// Request is one request row and the state of its receipt.
type Request struct {
	Receipt id.ID
	State   backup.RequestState
	Force   bool
	Class   states.Class
}

// load reads the request of rid; State is (none) when there is none.
func load(q db.Query, rid id.ID) (Request, error) {
	row, err := backupRequest(q, backupRequestParams{ReceiptID: rid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return Request{Receipt: rid, State: backup.RequestNone}, nil
	}
	if err != nil {
		return Request{}, fmt.Errorf("read backup request: %w", err)
	}
	st, err := backup.RequestOf(true, row.State)
	if err != nil {
		return Request{}, err
	}
	class := states.Class(row.Priority)
	if !class.Valid() {
		return Request{}, fmt.Errorf("backup request %s has priority %d", rid, row.Priority)
	}
	return Request{Receipt: rid, State: st, Force: row.Force != 0, Class: class}, nil
}

// Get reads the request of a receipt; its State is (none) when there is none.
func (Requests) Get(rid id.ID) db.Read[Request] {
	return func(q db.Query) (Request, error) { return load(q, rid) }
}

// Request is E1 request_forced (force) or E2 request_periodic: a pending
// receipt of kind backup whose subject is its own id, and the request row with
// the service class of its delivery, in one transaction (legacy:
// RequestBackupWithQoSTx, work/pipeline/catalog.go:256-271). The state is the
// (none) row's cell; the receipt store creates receipts pending only, so a cell
// that names another state is backup.ErrTarget and writes nothing. It returns
// the receipt id.
func (Requests) Request(force bool, class states.Class) db.Write[id.ID] {
	return func(tx db.Tx) (id.ID, error) {
		if !class.Valid() {
			return id.ID{}, fmt.Errorf("%w: backup request class %d", receiptstore.ErrInvalid, class)
		}
		rid := tx.NewID()
		existing, err := load(tx, rid)
		if err != nil {
			return id.ID{}, err
		}
		to, err := backup.DecideRequest(existing.State, force)
		if err != nil {
			return id.ID{}, err
		}
		if to != backup.RequestPending {
			return id.ID{}, fmt.Errorf("%w: a request is created %s, the receipt store creates it pending", backup.ErrTarget, to)
		}
		if err := receiptstore.Create(tx, rid, receipt.KindBackup, rid.String()); err != nil {
			return id.ID{}, err
		}
		var f int64
		if force {
			f = 1
		}
		if err := insertBackupRequest(tx, insertBackupRequestParams{ReceiptID: rid.String(), Force: f, Priority: int64(class)}); err != nil {
			return id.ID{}, fmt.Errorf("insert backup request: %w", err)
		}
		return rid, nil
	}
}

// Settle is E6 receipt_applied (legacy: ApplyOperationReceipt of kind backup,
// catalog_handlers.go:625-653): the request read in the transaction is decided
// by backup.DecideSettle; a pending one is completed through receipt/store. A
// settled request is backup.ErrDuplicate and none backup.ErrStale, each with
// the cell's refusal, and neither writes. It returns the state written.
func (Requests) Settle(rid id.ID) db.Write[backup.RequestState] {
	return func(tx db.Tx) (backup.RequestState, error) {
		r, err := load(tx, rid)
		if err != nil {
			return "", err
		}
		to, write, err := backup.DecideSettle(r.State)
		if err != nil || !write {
			return r.State, err
		}
		out, err := receiptstore.SettleBackup(tx, rid, receipt.KindBackup, "")
		if err != nil {
			return r.State, err
		}
		if out != receiptstore.Applied {
			// The row was read pending in this transaction; anything else is
			// a defect of the receipt store, not a settle to report as done.
			return r.State, fmt.Errorf("settle backup receipt %s: %s", rid, out)
		}
		return to, nil
	}
}

// Pending is the pending requests, oldest update first, at most limit
// (legacy: ingest/queue/scheduler.go:430-454).
func (Requests) Pending(limit int64) db.Read[[]Request] {
	return func(q db.Query) ([]Request, error) {
		if limit <= 0 {
			return nil, fmt.Errorf("%w: pending backup requests limit %d", receiptstore.ErrInvalid, limit)
		}
		rows, err := pendingBackupRequests(q, pendingBackupRequestsParams{Limit: limit})
		if err != nil {
			return nil, fmt.Errorf("read pending backup requests: %w", err)
		}
		out := make([]Request, 0, len(rows))
		for _, row := range rows {
			rid, err := id.Parse(row.ReceiptID)
			if err != nil {
				return nil, fmt.Errorf("backup request: bad receipt id %q: %w", row.ReceiptID, err)
			}
			class := states.Class(row.Priority)
			if !class.Valid() {
				return nil, fmt.Errorf("backup request %s has priority %d", rid, row.Priority)
			}
			out = append(out, Request{Receipt: rid, State: backup.RequestPending, Force: row.Force != 0, Class: class})
		}
		return out, nil
	}
}

// Plan is the deriver's read of the pending requests: one delivery of kind
// for each, at most limit, keyed by its receipt and in its class (legacy:
// queue/scheduler.go:430-454).
func (Requests) Plan(kind string, limit int64) db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		rs, err := Requests{}.Pending(limit)(q)
		if err != nil {
			return states.Plan{}, err
		}
		var plan states.Plan
		for _, r := range rs {
			plan.Due = append(plan.Due, states.Insert{Kind: kind, Key: r.Receipt.String(), Priority: r.Class})
		}
		return plan, nil
	}
}

// Library is the library identity a catalog names; "" before its
// system_state row exists.
func Library() db.Read[string] { return library }

func library(q db.Query) (string, error) {
	st, err := setupstore.SystemState{}.Stored()(q)
	if err != nil {
		return "", fmt.Errorf("read library identity: %w", err)
	}
	return st.LibraryID, nil
}
