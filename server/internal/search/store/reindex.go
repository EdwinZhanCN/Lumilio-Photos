package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/work/states"
)

// Reindex is the only writer of asset_reindex_requests: machine
// asset-reindex-request. A request is one row beside its receipt, written in
// one transaction; a page is applied by Apply in the transaction of the
// composition that requests the page's stages (search/compose, DESIGN 6.3 rule
// B, amendment 305).
type Reindex struct{}

func loadReindex(q db.Query, receiptID id.ID) (*search.ReindexRow, error) {
	row, err := reindexRow(q, reindexRowParams{ReceiptID: receiptID.String()})
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read reindex request: %w", err)
	}
	r := search.ReindexRow{Limit: int(row.PageLimit), Priority: int(row.Priority)}
	if r.Receipt, err = parseID(row.ReceiptID); err != nil {
		return nil, err
	}
	if row.RepositoryID != nil {
		if r.Repository, err = parseID(*row.RepositoryID); err != nil {
			return nil, err
		}
	}
	for _, t := range row.Tasks {
		r.Tasks = append(r.Tasks, search.Task(t))
	}
	if row.Cursor != nil {
		r.Cursor = *row.Cursor
	}
	r.MissingOnly, r.ResetSemantic = row.MissingOnly != 0, row.ResetSemantic != 0
	r.Requested, r.Applied = uint64(row.RequestedRevision), uint64(row.AppliedRevision)
	return &r, nil
}

// Row reads the request of a receipt, nil for none.
func (Reindex) Row(receiptID id.ID) db.Read[*search.ReindexRow] {
	return func(q db.Query) (*search.ReindexRow, error) { return loadReindex(q, receiptID) }
}

// State is the state of the request of a receipt.
func (Reindex) State(receiptID id.ID) db.Read[search.ReindexState] {
	return func(q db.Query) (search.ReindexState, error) {
		r, err := loadReindex(q, receiptID)
		return search.ReindexOf(r), err
	}
}

// Request is event E1 of POST /api/v1/assets/indexing/rebuild (legacy:
// RequestReindexTx): a pending receipt of kind reindex whose subject is its
// own id, and the request row at requested revision 1 and applied revision 0,
// in one transaction. It returns the receipt id. A request the old function
// refused (no task, a page outside 1..500, a priority outside 1..3) is
// search.ErrIncomplete.
func (Reindex) Request(req search.ReindexRequest) db.Write[id.ID] {
	return func(tx db.Tx) (id.ID, error) {
		rid := tx.NewID()
		req.Receipt = rid
		if err := req.Validate(); err != nil {
			return id.ID{}, err
		}
		existing, err := loadReindex(tx, rid)
		if err != nil {
			return id.ID{}, err
		}
		if _, err := search.DecideReindexRequest(search.ReindexOf(existing)); err != nil {
			return id.ID{}, err
		}
		if err := receiptstore.Create(tx, rid, receipt.KindReindex, rid.String()); err != nil {
			return id.ID{}, err
		}
		var repo *string
		if !req.Repository.IsZero() {
			s := req.Repository.String()
			repo = &s
		}
		tasks := make(db.Strings, len(req.Tasks))
		for i, t := range req.Tasks {
			tasks[i] = string(t)
		}
		if err := insertReindex(tx, insertReindexParams{
			ReceiptID: rid.String(), RepositoryID: repo, Tasks: tasks, PageLimit: int64(req.Limit),
			MissingOnly: boolInt(req.MissingOnly), ResetSemantic: boolInt(req.ResetSemantic), Priority: int64(req.Priority), UpdatedAt: db.TimeOf(tx.Now()),
		}); err != nil {
			return id.ID{}, fmt.Errorf("insert reindex request: %w", err)
		}
		return rid, nil
	}
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// Apply commits a prepared page against the request (events E2, E3, E4 and E5;
// legacy: ApplyPreparedReindexTx with AdvanceReindexTx and FinishReindexTx),
// inside the transaction of the composition that requests the page's stages.
// The claim is decided by search.DecideReindexPage against the row read here:
// a missing row, another revision or a finished request writes nothing and is
// reported by the outcome (a stale or duplicate page is a successful no-op at
// the delivery boundary, so the caller does not go on to request stages); an
// applied page that has a next moves the cursor to nextCursor and the requested
// revision on, the last one makes the applied revision the requested one.
//
// The receipt is not touched: the last page completes it through
// receipt/store once no linked stage is outstanding, which the composition
// reads from the pipeline's tables.
func (Reindex) Apply(tx db.Tx, receiptID id.ID, claim search.PageClaim, nextCursor string) (search.PageDecision, error) {
	if receiptID.IsZero() || claim.Revision == 0 {
		return search.PageDecision{}, fmt.Errorf("%w: reindex commit", search.ErrIncomplete)
	}
	row, err := loadReindex(tx, receiptID)
	if err != nil {
		return search.PageDecision{}, err
	}
	dec, err := search.DecideReindexPage(row, claim)
	if err != nil || dec.Outcome != search.CommitApplied {
		return dec, err
	}
	now := db.TimeOf(tx.Now())
	switch {
	case dec.Advance:
		if nextCursor == "" {
			return search.PageDecision{}, fmt.Errorf("%w: invalid reindex continuation", search.ErrIncomplete)
		}
		n, err := advanceReindex(tx, advanceReindexParams{
			Cursor: &nextCursor, NextRevision: int64(claim.Revision) + 1, UpdatedAt: now, ReceiptID: receiptID.String(), Revision: int64(claim.Revision),
		})
		if err != nil {
			return search.PageDecision{}, fmt.Errorf("advance reindex request: %w", err)
		}
		if n != 1 {
			return search.PageDecision{}, stale("advance reindex request: affected=%d", n)
		}
	case dec.Finish:
		n, err := finishReindex(tx, finishReindexParams{UpdatedAt: now, ReceiptID: receiptID.String(), RequestedRevision: int64(claim.Revision)})
		if err != nil {
			return search.PageDecision{}, fmt.Errorf("finish reindex request: %w", err)
		}
		if n != 1 {
			return search.PageDecision{}, stale("finish reindex request: affected=%d", n)
		}
	}
	return dec, nil
}

// ApplyWrite is Apply as one write, for a caller that has nothing to compose.
func (r Reindex) ApplyWrite(receiptID id.ID, claim search.PageClaim, nextCursor string) db.Write[search.PageDecision] {
	return func(tx db.Tx) (search.PageDecision, error) { return r.Apply(tx, receiptID, claim, nextCursor) }
}

// Pending counts the requests that have a page to do (legacy:
// countPendingReindexReceipts, the reindex_jobs of the stats).
func (Reindex) Pending() db.Read[int64] {
	return func(q db.Query) (int64, error) {
		row, err := pendingReindex(q)
		return row.Pending, err
	}
}

// Status is what GET /api/v1/assets/indexing/rebuild/{receipt_id} reports: the
// receipt's state and terminal error. A receipt that does not exist, or is not
// one of kind reindex, is search.ErrNotFound.
type Status struct {
	Receipt       id.ID
	State         string
	TerminalError string
}

// Status reads the receipt of a rebuild (legacy: GetReindexReceipt).
func (Reindex) Status(receiptID id.ID) db.Read[Status] {
	return func(q db.Query) (Status, error) {
		r, ok, err := receiptstore.Get(q, receiptID)
		if err != nil {
			return Status{}, err
		}
		if !ok || r.Kind != receipt.KindReindex {
			return Status{}, search.ErrNotFound
		}
		return Status{Receipt: receiptID, State: string(r.State), TerminalError: r.TerminalError}, nil
	}
}

// Derive is the deriver's read (legacy: scheduler.go:395): a delivery for every
// request of a pending receipt that has a page to do, oldest receipt first, at
// most limit of them, in the request's own service class. A request is due
// exactly when search.ReindexDue says so; the receipt being pending is the old
// query's other fact.
func (Reindex) Derive(limit int) db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		if limit <= 0 {
			return states.Plan{}, nil
		}
		rows, err := pendingReindexReceipts(q, pendingReindexReceiptsParams{Limit: int64(limit)})
		if err != nil {
			return states.Plan{}, fmt.Errorf("read pending reindex receipts: %w", err)
		}
		var plan states.Plan
		for _, pending := range rows {
			rid, err := parseID(pending.ReceiptID)
			if err != nil {
				return states.Plan{}, err
			}
			row, err := loadReindex(q, rid)
			if err != nil {
				return states.Plan{}, err
			}
			key, due := search.ReindexDue(row)
			if !due {
				continue
			}
			plan.Due = append(plan.Due, states.Insert{Kind: search.Kind, Key: key.String(), Group: search.GroupReindex, Priority: states.Class(row.Priority)})
		}
		return plan, nil
	}
}
