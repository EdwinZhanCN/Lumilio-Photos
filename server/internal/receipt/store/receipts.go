package store

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/receipt"
)

// Receipts is the only writer of catalog_operation_receipts: machine
// operation-receipt. The functions that take a db.Tx run inside the caller's
// transaction, which is how an upload commit, a reindex request or a backup
// request writes its receipt with its own rows (followers.tsv, amendment 305);
// the db.Write and db.Read values are the same operations as one transaction.
type Receipts struct{}

// Outcome is what a settle did.
type Outcome int

const (
	// Applied: the receipt was pending and is now settled.
	Applied Outcome = iota + 1
	// Duplicate: the receipt was already settled; nothing changed (E15, E7 to
	// E14 on completed or failed).
	Duplicate
	// Stale: no row; nothing changed (the receipt left with its Repository or
	// was never written).
	Stale
	// Waiting: the receipt is pending and stays pending: the cell's -> pending
	// (E12 with a linked stage outstanding); nothing written. It is not
	// Duplicate, which names a settled row (amendment 491).
	Waiting
)

func (o Outcome) String() string {
	switch o {
	case Applied:
		return "applied"
	case Duplicate:
		return "duplicate"
	case Stale:
		return "stale"
	case Waiting:
		return "waiting"
	}
	return fmt.Sprintf("outcome(%d)", int(o))
}

var (
	// ErrInvalid is a create or settle with a value outside the closed sets.
	ErrInvalid = errors.New("receipt: invalid request")
	// ErrKindMismatch is a settle whose kind or subject is not the row's
	// (legacy: catalog_handlers.go:636-638, 793-795).
	ErrKindMismatch = errors.New("receipt: kind or subject does not match the receipt")
)

// Create inserts a pending receipt of kind for subject with desired version 1
// (E1 to E6). The id is the caller's: a fresh uuid per request, which for a
// reindex or backup receipt is also its subject and for a reprocess the
// correlation id of its stages. An existing id is refused (PRIMARY KEY) with
// the table's refusal and writes nothing.
func Create(tx db.Tx, rid id.ID, kind receipt.Kind, subject string) error {
	ev, ok := receipt.CreateEvent(kind)
	if !ok || rid.IsZero() || strings.TrimSpace(subject) == "" {
		return ErrInvalid
	}
	existing, found, err := load(tx, rid.String())
	if err != nil {
		return err
	}
	if found {
		// Every cell of an existing row refuses a creation (PRIMARY KEY).
		_, refusal := receipt.Table.Step(existing.State, ev)
		if refusal == nil {
			refusal = fmt.Errorf("receipt %s exists", rid)
		}
		return refusal
	}
	err = insertReceipt(tx, insertReceiptParams{ReceiptID: rid.String(), Kind: string(kind), SubjectID: subject, CreatedAt: db.TimeOf(tx.Now())})
	if err != nil {
		return fmt.Errorf("insert operation receipt: %w", err)
	}
	return nil
}

// Settle applies a settle event to a receipt: it reads the row, asks the
// pure decision (receipt.Settle), and writes the next state with
// terminal_error (a completing event must carry none: ErrInvalid) and
// applied_version. A missing row
// is Stale, a settled one Duplicate; neither writes. wantKind, when not
// empty, must be the row's kind and wantSubject, when not empty, its subject
// (the fences of E7, E8 and E9); a mismatch is ErrKindMismatch and writes
// nothing. An event that does not settle the row's kind is receipt.ErrKind.
// An event whose cell has several next states is receipt.ErrNeedsFacts and
// writes nothing: E12 goes through SettleLastPage (amendment 491).
func Settle(tx db.Tx, rid id.ID, ev receipt.Event, wantKind receipt.Kind, wantSubject, terminalError string) (Outcome, error) {
	r, found, err := load(tx, rid.String())
	if err != nil {
		return 0, err
	}
	if !found {
		return Stale, nil
	}
	if ev == receipt.OnE9BackupDone && !wantKind.Valid() {
		// pending x E9: the payload's kind must equal the row's (CH:627, 636-638).
		return 0, fmt.Errorf("%w: a backup settle names the receipt kind", ErrInvalid)
	}
	if (wantKind != "" && r.Kind != wantKind) || (wantSubject != "" && r.Subject != wantSubject) {
		return 0, ErrKindMismatch
	}
	to, err := receipt.Settle(r.State, r.Kind, ev)
	if err != nil {
		if errors.Is(err, receipt.ErrKind) {
			return 0, err
		}
		if r.State.Terminal() {
			return Duplicate, nil
		}
		return 0, err
	}
	if to == receipt.Failed && strings.TrimSpace(terminalError) == "" {
		return 0, fmt.Errorf("%w: a failed receipt carries a code", ErrInvalid)
	}
	if to == receipt.Completed && strings.TrimSpace(terminalError) != "" {
		// TODO(port): legacy E9 with a terminal error writes failed (CH:641-645);
		// the design table has no such cell, so refuse rather than drop the code.
		return 0, fmt.Errorf("%w: a completing event carries no terminal error", ErrInvalid)
	}
	return write(tx, r, to, terminalError)
}

// write is the one statement of a settle, shared by Settle and
// SettleLastPage: the next state to of the receipt r, with its terminal error
// (none when empty) and the applied version receipt.Applied gives, fenced on
// pending. One row is Applied, none Duplicate.
func write(tx db.Tx, r receipt.Receipt, to receipt.State, terminalError string) (Outcome, error) {
	var code *string
	if terminalError != "" {
		code = &terminalError
	}
	n, err := settleReceipt(tx, settleReceiptParams{
		State:          string(to),
		AppliedVersion: receipt.Applied(to, r.DesiredVersion, r.AppliedVersion),
		TerminalError:  code,
		UpdatedAt:      db.TimeOf(tx.Now()),
		ReceiptID:      r.ID,
	})
	if err != nil {
		return 0, fmt.Errorf("settle operation receipt: %w", err)
	}
	if n == 0 {
		return Duplicate, nil
	}
	return Applied, nil
}

// SettleLastPage takes E12 for the reindex receipt rid when its last page
// is committed: outstanding is the caller's read of the receipt's links
// after the page's stage requests in this transaction (receipt is built
// before the pipeline's tables, so the store cannot read them). Completed
// is written as Settle writes it (Applied); the cell's -> pending writes
// nothing and is Waiting. A missing row is Stale, a settled one Duplicate,
// another kind receipt.ErrKind (legacy: work/pipeline/catalog.go:239-253;
// amendment 491).
func SettleLastPage(tx db.Tx, rid id.ID, outstanding bool) (Outcome, error) {
	if rid.IsZero() {
		return 0, ErrInvalid
	}
	r, found, err := load(tx, rid.String())
	if err != nil {
		return 0, err
	}
	if !found {
		return Stale, nil
	}
	to, err := receipt.SettleLastPage(r.State, r.Kind, outstanding)
	if err != nil {
		if errors.Is(err, receipt.ErrKind) {
			return 0, err
		}
		if r.State.Terminal() {
			return Duplicate, nil
		}
		return 0, err
	}
	if to == receipt.Pending {
		return Waiting, nil
	}
	return write(tx, r, to, "")
}

// SettleIngest settles an ingest receipt from the attempt that read the
// staging commit commitID: completed when terminalError is empty (E7), failed
// with it otherwise (E8). The receipt's subject must be commitID.
func SettleIngest(tx db.Tx, rid id.ID, commitID id.ID, terminalError string) (Outcome, error) {
	if rid.IsZero() || commitID.IsZero() {
		return 0, ErrInvalid
	}
	// A row of another kind is absent to this lookup (CH:786-789, kind='ingest').
	if r, found, err := load(tx, rid.String()); err != nil {
		return 0, err
	} else if found && r.Kind != receipt.KindIngest {
		return Stale, nil
	}
	ev := receipt.OnE7IngestDoneOk
	if terminalError != "" {
		ev = receipt.OnE8IngestDoneTerminal
	}
	return Settle(tx, rid, ev, receipt.KindIngest, commitID.String(), terminalError)
}

// SettleBackup settles a receipt of kind (E9): completed. A non-empty
// terminalError is refused with ErrInvalid and writes nothing.
// TODO(port): legacy E9 with TerminalError writes failed (CH:641-645); design
// table has no such cell.
func SettleBackup(tx db.Tx, rid id.ID, kind receipt.Kind, terminalError string) (Outcome, error) {
	if rid.IsZero() || !kind.Valid() {
		return 0, ErrInvalid
	}
	return Settle(tx, rid, receipt.OnE9BackupDone, kind, "", terminalError)
}

// Get reads one receipt; found is false when there is no row.
func Get(q db.Query, rid id.ID) (receipt.Receipt, bool, error) { return load(q, rid.String()) }

// PendingIngest lists the pending ingest receipts, oldest update first, which
// the scheduler pass derives jobs from (E16: no startup code writes receipts).
func PendingIngest(q db.Query, limit int64) ([]receipt.Receipt, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := pendingIngestReceipts(q, pendingIngestReceiptsParams{Limit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]receipt.Receipt, 0, len(rows))
	for _, r := range rows {
		out = append(out, toReceipt(receiptRow(r)))
	}
	return out, nil
}

// Write wrappers: one operation as one transaction.

// Create is store.Create as a write.
func (Receipts) Create(rid id.ID, kind receipt.Kind, subject string) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, Create(tx, rid, kind, subject) }
}

// Settle is store.Settle as a write.
func (Receipts) Settle(rid id.ID, ev receipt.Event, kind receipt.Kind, subject, terminalError string) db.Write[Outcome] {
	return func(tx db.Tx) (Outcome, error) { return Settle(tx, rid, ev, kind, subject, terminalError) }
}

// SettleLastPage is store.SettleLastPage as a write.
func (Receipts) SettleLastPage(rid id.ID, outstanding bool) db.Write[Outcome] {
	return func(tx db.Tx) (Outcome, error) { return SettleLastPage(tx, rid, outstanding) }
}

// SettleIngest is store.SettleIngest as a write.
func (Receipts) SettleIngest(rid, commitID id.ID, terminalError string) db.Write[Outcome] {
	return func(tx db.Tx) (Outcome, error) { return SettleIngest(tx, rid, commitID, terminalError) }
}

// SettleBackup is store.SettleBackup as a write.
func (Receipts) SettleBackup(rid id.ID, kind receipt.Kind, terminalError string) db.Write[Outcome] {
	return func(tx db.Tx) (Outcome, error) { return SettleBackup(tx, rid, kind, terminalError) }
}

// Get is store.Get as a read.
func (Receipts) Get(rid id.ID) db.Read[*receipt.Receipt] {
	return func(q db.Query) (*receipt.Receipt, error) {
		r, ok, err := Get(q, rid)
		if err != nil || !ok {
			return nil, err
		}
		return &r, nil
	}
}

// PendingIngest is store.PendingIngest as a read.
func (Receipts) PendingIngest(limit int64) db.Read[[]receipt.Receipt] {
	return func(q db.Query) ([]receipt.Receipt, error) { return PendingIngest(q, limit) }
}

// receiptRow is the row every receipt read of queries.sql returns: the
// generated row types of ReceiptByID and PendingIngestReceipts have its
// fields, in its order, and convert to it.
type receiptRow = receiptByIDRow

func toReceipt(r receiptRow) receipt.Receipt {
	out := receipt.Receipt{
		ID: r.ReceiptID, Kind: receipt.Kind(r.Kind), Subject: r.SubjectID,
		DesiredVersion: r.DesiredVersion, AppliedVersion: r.AppliedVersion, State: receipt.State(r.State),
	}
	if r.TerminalError != nil {
		out.TerminalError = *r.TerminalError
	}
	return out
}

func load(q db.Query, rid string) (receipt.Receipt, bool, error) {
	r, err := receiptByID(q, receiptByIDParams{ReceiptID: rid})
	if errors.Is(err, db.ErrNoRows) {
		return receipt.Receipt{}, false, nil
	}
	if err != nil {
		return receipt.Receipt{}, false, err
	}
	return toReceipt(r), true, nil
}
