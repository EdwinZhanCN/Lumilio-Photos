package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/work/states"
)

// OCRPass is the only writer of ocr_projection_pipeline_state: machine
// ocr-projection-pass, the one row (scope 'all') that says whether the text
// index has caught up with the outbox. The pass counter is the row's own, never
// an outbox revision (I-6).
type OCRPass struct{}

func loadPass(q db.Query) (*search.PassRow, error) {
	row, err := passRow(q)
	if noRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read OCR projection state: %w", err)
	}
	r := search.PassRow{Source: uint64(row.SourceRevision), Version: uint64(row.ProjectionVersion), Applied: uint64(row.AppliedRevision)}
	if row.TerminalError != nil {
		r.TerminalError = *row.TerminalError
	}
	return &r, nil
}

// Row reads the row, nil for none.
func (OCRPass) Row() db.Read[*search.PassRow] {
	return func(q db.Query) (*search.PassRow, error) { return loadPass(q) }
}

// State is the state of the pass.
func (OCRPass) State() db.Read[search.PassState] {
	return func(q db.Query) (search.PassState, error) {
		r, err := loadPass(q)
		return search.PassOf(r), err
	}
}

// Open is event E1, the repair the deriver submits at the start of every pass
// (DESIGN 7.3; legacy: ensureOCRState): a pass opens when the outbox has rows
// and there is no row or the previous pass is idle; the source revision and
// the version both become the old version plus one and the applied revision
// stays. A running pass is left alone, so its batches stay current, and rows
// added after its last read start the next pass once it completes; a failed
// pass is left alone too. It reports whether a pass was opened.
func (OCRPass) Open() db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		row, err := loadPass(tx)
		if err != nil {
			return false, err
		}
		has, err := outboxHasRows(tx)
		if err != nil {
			return false, fmt.Errorf("read OCR index outbox: %w", err)
		}
		open, err := search.DecideOpen(search.PassOf(row), has.HasRows != 0)
		if err != nil {
			return false, err
		}
		if !open.Write {
			return false, nil
		}
		if err := openPass(tx, openPassParams{UpdatedAt: db.TimeOf(tx.Now())}); err != nil {
			return false, fmt.Errorf("open OCR projection pass: %w", err)
		}
		return true, nil
	}
}

// Derive is the deriver's read (legacy: scheduler.go:373): the delivery of a
// pass that is running, exactly when search.PassDue says so.
func (OCRPass) Derive() db.Read[states.Plan] {
	return func(q db.Query) (states.Plan, error) {
		row, err := loadPass(q)
		if err != nil {
			return states.Plan{}, err
		}
		key, due := search.PassDue(row)
		if !due {
			return states.Plan{}, nil
		}
		return states.Plan{Due: []states.Insert{{Kind: search.Kind, Key: key.String(), Group: search.GroupOCR, Priority: states.Background}}}, nil
	}
}

// Commit applies an OCR batch after the text index took it (events E2 to E5;
// legacy: catalog_handlers.go:508-554): the claim is decided by
// search.DecidePassCommit against the row read here; an applied batch
// acknowledges its entries through OCROutbox.Acknowledge, and a complete one
// makes the applied revision the version and clears a terminal error. A stale
// or duplicate batch writes nothing.
func (OCRPass) Commit(claim search.PassClaim, entries []search.OutboxEntry) db.Write[CommitResult] {
	return func(tx db.Tx) (CommitResult, error) {
		if claim.Source == 0 || claim.Version == 0 {
			return CommitResult{}, fmt.Errorf("%w: OCR projection commit has no revision", search.ErrIncomplete)
		}
		row, err := loadPass(tx)
		if err != nil {
			return CommitResult{}, err
		}
		dec, err := search.DecidePassCommit(row, claim)
		if err != nil {
			return CommitResult{}, err
		}
		res := CommitResult{Outcome: dec.Outcome, Event: string(dec.Event)}
		if dec.Outcome != search.CommitApplied {
			return res, nil
		}
		if dec.Acknowledge {
			if _, err := (OCROutbox{}).Acknowledge(tx, entries); err != nil {
				return CommitResult{}, err
			}
		}
		if dec.Advance {
			n, err := advancePass(tx, advancePassParams{UpdatedAt: db.TimeOf(tx.Now()), SourceRevision: int64(claim.Source), ProjectionVersion: int64(claim.Version)})
			if err != nil {
				return CommitResult{}, fmt.Errorf("advance OCR projection pass: %w", err)
			}
			if n != 1 {
				return CommitResult{}, stale("advance OCR projection pass: affected=%d", n)
			}
		}
		return res, nil
	}
}

// Fail is event E6 (legacy: applyProjectionTerminalFailures kind ocr): a pass
// with work left, at the claimed revision and version, records the error. An
// idle pass refuses (the UPDATE needs applied < version); no row changes
// nothing, and a pass that moved on since the delivery (E1 opened the next one)
// keeps its state and nothing is written (amendment 495). It reports whether
// the error was written.
func (OCRPass) Fail(source, version uint64, msg string) db.Write[bool] {
	return func(tx db.Tx) (bool, error) {
		row, err := loadPass(tx)
		if err != nil {
			return false, err
		}
		_, write, err := search.DecidePassFail(row, source, version, msg)
		if err != nil || !write {
			return false, err
		}
		if err := failPass(tx, failPassParams{TerminalError: &msg, UpdatedAt: db.TimeOf(tx.Now()), SourceRevision: int64(source), ProjectionVersion: int64(version)}); err != nil {
			return false, fmt.Errorf("record OCR projection failure: %w", err)
		}
		return true, nil
	}
}

// Retry is event E7, the administrator's retry of the text_search stage
// (legacy: retryTextSearch): a failed pass loses its terminal error and is
// running again, derived by the scheduler. It returns how many rows it
// accepted: one for a failed pass, none for every other state.
func (OCRPass) Retry() db.Write[int64] {
	return func(tx db.Tx) (int64, error) {
		row, err := loadPass(tx)
		if err != nil {
			return 0, err
		}
		if _, err := search.DecidePassRetry(search.PassOf(row)); err != nil {
			if refusedCell(err) {
				return 0, nil
			}
			return 0, err
		}
		if search.PassOf(row) != search.PassFailed {
			return 0, nil
		}
		n, err := retryPass(tx, retryPassParams{UpdatedAt: db.TimeOf(tx.Now())})
		if err != nil {
			return 0, fmt.Errorf("retry OCR projection: %w", err)
		}
		return n, nil
	}
}
