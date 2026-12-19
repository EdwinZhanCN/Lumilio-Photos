package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/search"
)

// OCROutbox is the only writer of ocr_index_outbox and ocr_index_metadata:
// machine ocr-index-outbox. The outbox row says an Asset's OCR document has to
// be published (or, when the Asset is gone, withdrawn) in the text index at the
// revision it holds. Events E2 (a lifecycle change) and E7 (a purge) are the
// followers of this schema on `assets`; E1, E3 and E4 are the functions below.
type OCROutbox struct{}

type outboxFacts struct {
	hasMetadata bool
	revision    int64 // the metadata revision, 0 for none
	hasOutbox   bool
	rowRevision int64 // the outbox row's revision, 0 for none
}

func (f outboxFacts) state() search.OutboxState { return search.OutboxOf(f.hasMetadata, f.hasOutbox) }

func loadOutbox(q db.Query, asset id.ID) (outboxFacts, error) {
	var f outboxFacts
	row, err := outboxRevisions(q, outboxRevisionsParams{AssetID: asset.String()})
	if err != nil {
		return f, fmt.Errorf("read OCR outbox of %s: %w", asset, err)
	}
	if row.MetadataRevision != nil {
		f.hasMetadata, f.revision = true, *row.MetadataRevision
	}
	if row.OutboxRevision != nil {
		f.hasOutbox, f.rowRevision = true, *row.OutboxRevision
	}
	return f, nil
}

// State is the state of an Asset's OCR document in the outbox machine.
func (OCROutbox) State(asset id.ID) db.Read[search.OutboxState] {
	return func(q db.Query) (search.OutboxState, error) {
		f, err := loadOutbox(q, asset)
		return f.state(), err
	}
}

// Revision reads the revision the Asset's OCR document is at (the metadata
// row's), 0 for an Asset that never had an OCR result.
func (OCROutbox) Revision(asset id.ID) db.Read[int64] {
	return func(q db.Query) (int64, error) {
		f, err := loadOutbox(q, asset)
		return f.revision, err
	}
}

// Saved is event E1 inside the transaction that replaced the Asset's OCR
// result (legacy: BumpOCRIndexRevision and UpsertOCRIndexOutbox): the revision
// moves on from every state and the outbox row is written at it. It returns the
// new revision.
func (OCROutbox) Saved(tx db.Tx, asset id.ID) (int64, error) {
	f, err := loadOutbox(tx, asset)
	if err != nil {
		return 0, err
	}
	if _, err := search.DecideOCRSaved(f.state()); err != nil {
		return 0, err
	}
	at := db.TimeOf(tx.Now())
	if err := bumpOCRMetadata(tx, bumpOCRMetadataParams{AssetID: asset.String(), UpdatedAt: at}); err != nil {
		return 0, fmt.Errorf("increment OCR index revision: %w", err)
	}
	revision := f.revision + 1
	if err := upsertOCROutbox(tx, upsertOCROutboxParams{AssetID: asset.String(), Revision: revision, UpdatedAt: at}); err != nil {
		return 0, fmt.Errorf("enqueue OCR index revision %d: %w", revision, err)
	}
	return revision, nil
}

// OutboxPage is a bounded page of the outbox, oldest first.
type OutboxPage struct {
	Entries []search.OutboxEntry
	// More says rows are left beyond the page.
	More bool
}

// Batch reads one page of up to limit rows, oldest first (legacy:
// ListOCRIndexOutboxBatch asked for limit+1 to know whether more are left).
func (OCROutbox) Batch(limit int) db.Read[OutboxPage] {
	return func(q db.Query) (OutboxPage, error) {
		var page OutboxPage
		if limit <= 0 {
			return page, nil
		}
		rows, err := outboxBatch(q, outboxBatchParams{Limit: int64(limit) + 1})
		if err != nil {
			return OutboxPage{}, fmt.Errorf("read OCR index outbox: %w", err)
		}
		for _, row := range rows {
			a, err := parseID(row.AssetID)
			if err != nil {
				return OutboxPage{}, err
			}
			page.Entries = append(page.Entries, search.OutboxEntry{Asset: a, Revision: row.Revision})
		}
		if len(page.Entries) > limit {
			page.Entries, page.More = page.Entries[:limit], true
		}
		return page, nil
	}
}

// Count is the rows the outbox holds.
func (OCROutbox) Count() db.Read[int64] {
	return func(q db.Query) (int64, error) {
		row, err := outboxCount(q)
		return row.Total, err
	}
}

// Acknowledge is event E3 inside the transaction of a projection commit
// (legacy: AcknowledgeOCRIndexOutbox): each entry's row is deleted only while
// it still holds the entry's revision, so a newer save keeps its row; an
// entry whose Asset has no row is a duplicate acknowledgement, the cell's
// refusal, and changes nothing. It returns the rows deleted.
func (OCROutbox) Acknowledge(tx db.Tx, entries []search.OutboxEntry) (int, error) {
	deleted := 0
	for _, e := range entries {
		if e.Asset.IsZero() || e.Revision <= 0 {
			return deleted, fmt.Errorf("%w: invalid OCR projection entry", search.ErrIncomplete)
		}
		f, err := loadOutbox(tx, e.Asset)
		if err != nil {
			return deleted, err
		}
		ack, err := search.DecideAcknowledge(f.state(), f.rowRevision, e.Revision)
		if err != nil {
			if refusedCell(err) {
				continue
			}
			return deleted, err
		}
		if !ack.Delete {
			continue
		}
		n, err := acknowledgeOutbox(tx, acknowledgeOutboxParams{AssetID: e.Asset.String(), Revision: e.Revision})
		if err != nil {
			return deleted, fmt.Errorf("acknowledge OCR index revision %s@%d: %w", e.Asset, e.Revision, err)
		}
		deleted += int(n)
	}
	return deleted, nil
}

// Rebuilt is event E4 after the text index was rebuilt from the catalog and
// swapped in (legacy: ClearOCRIndexOutbox, closed by QUESTIONS E155): the
// rebuild reports the revision it read of each Asset it indexed, and only the
// rows at or below it are cleared, in one transaction, so a save that landed
// after the read keeps its row and the next pass publishes it. An Asset the
// rebuild did not read keeps its row. It returns the rows cleared.
//
// A row newer than the read stays pending (pending x E4 -> pending).
func (OCROutbox) Rebuilt(read []search.OutboxEntry) db.Write[int] {
	return func(tx db.Tx) (int, error) {
		cleared := 0
		for _, e := range read {
			if e.Asset.IsZero() || e.Revision <= 0 {
				return cleared, fmt.Errorf("%w: invalid OCR rebuild fence", search.ErrIncomplete)
			}
			f, err := loadOutbox(tx, e.Asset)
			if err != nil {
				return cleared, err
			}
			to, err := search.DecideIndexRebuilt(f.state(), f.rowRevision, e.Revision)
			if err != nil {
				if refusedCell(err) {
					continue
				}
				return cleared, err
			}
			if to != search.OutboxClean || !f.hasOutbox {
				continue
			}
			n, err := clearRebuiltOutbox(tx, clearRebuiltOutboxParams{AssetID: e.Asset.String(), Revision: e.Revision})
			if err != nil {
				return cleared, fmt.Errorf("clear rebuilt OCR outbox: %w", err)
			}
			cleared += int(n)
		}
		return cleared, nil
	}
}
