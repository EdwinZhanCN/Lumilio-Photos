package store

import (
	"fmt"
	"sort"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
)

// OCRResults is the only writer of ocr_results and ocr_text_items: the text a
// recognition found in an Asset, in recognition order. Saving a result raises
// event E1 of ocr-index-outbox in the same transaction (INV-19, I-6).
type OCRResults struct{}

// Apply replaces the OCR result of an Asset in the transaction of the
// pipeline's enrich apply (legacy: ApplyOCRResultsTx): the old result and its
// items go, the new result is written with the items in recognition order, and
// the outbox row of the Asset is written at a new revision. A result with no
// regions is a result all the same: the Asset has been read.
func (OCRResults) Apply(tx db.Tx, asset id.ID, model string, processingMs int64, items []search.OCRItem) error {
	if asset.IsZero() {
		return fmt.Errorf("%w: OCR result commit", search.ErrIncomplete)
	}
	at := db.TimeOf(tx.Now())
	if err := deleteOCRResult(tx, deleteOCRResultParams{AssetID: asset.String()}); err != nil {
		return fmt.Errorf("failed to delete existing OCR results: %w", err)
	}
	if err := insertOCRResult(tx, insertOCRResultParams{
		AssetID: asset.String(), ModelID: model, TotalCount: int64(len(items)), ProcessingTimeMs: &processingMs, CreatedAt: at,
	}); err != nil {
		return fmt.Errorf("failed to create OCR result: %w", err)
	}
	for _, it := range items {
		if err := insertOCRTextItem(tx, insertOCRTextItemParams{
			AssetID: asset.String(), TextContent: it.Text, Confidence: it.Confidence, BoundingBox: it.Box, TextLength: it.Length, AreaPixels: it.Area, CreatedAt: at,
		}); err != nil {
			return fmt.Errorf("failed to insert OCR text items: %w", err)
		}
	}
	_, err := (OCROutbox{}).Saved(tx, asset)
	return err
}

// ApplyWrite is Apply as one write.
func (o OCRResults) ApplyWrite(asset id.ID, model string, processingMs int64, items []search.OCRItem) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, o.Apply(tx, asset, model, processingMs, items) }
}

// Item is one stored text region.
type Item struct {
	Text       string
	Confidence float64
	Box        db.JSON
	Length     int64
	Area       *float64
}

// Result is the OCR result of an Asset with its items in recognition order.
type Result struct {
	Asset        id.ID
	Model        string
	ProcessingMs *int64
	Items        []Item
}

// Get reads the OCR result of an Asset in recognition order (INV-19: the order
// of insertion, whether OCR is on or off). An Asset the scope does not see, or
// with no result, is nil.
func (OCRResults) Get(sc owner.Scope, asset id.ID) db.Read[*Result] {
	return func(q db.Query) (*Result, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return nil, nil
		}
		row, err := oCRResultOf(q, oCRResultOfParams{AssetID: asset.String(), OwnerID: arg})
		if noRows(err) {
			return nil, nil
		}
		if err != nil {
			return nil, fmt.Errorf("read OCR result: %w", err)
		}
		res := &Result{Asset: asset, Model: row.ModelID, ProcessingMs: row.ProcessingTimeMs}
		items, err := oCRTextItems(q, oCRTextItemsParams{AssetID: asset.String()})
		if err != nil {
			return nil, fmt.Errorf("read OCR text items: %w", err)
		}
		for _, it := range items {
			res.Items = append(res.Items, Item{Text: it.TextContent, Confidence: it.Confidence, Box: it.BoundingBox, Length: it.TextLength, Area: it.AreaPixels})
		}
		return res, nil
	}
}

// Documents reads the index documents of the given Assets (legacy:
// GetOCRDocumentsByAssetIDs): the Asset's owner, the Repository of its
// first active occurrence (by id, "" for none), type, lifecycle state, the
// revision the metadata holds and the text of its items in recognition order.
// An Asset the scope does not see, or without an OCR result, has none.
func (OCRResults) Documents(sc owner.Scope, assets []id.ID) db.Read[map[id.ID]search.OCRSource] {
	return func(q db.Query) (map[id.ID]search.OCRSource, error) {
		out := map[id.ID]search.OCRSource{}
		arg, ok := ownerArg(sc)
		if !ok || len(assets) == 0 {
			return out, nil
		}
		list := make(db.IDs, len(assets))
		copy(list, assets)
		// sqlc:unsupported json_each the Asset list is a json_each table
		rows := q.Rows(`SELECT a.asset_id, a.owner_id, COALESCE((SELECT MIN(occ.repository_id) FROM active_asset_occurrences occ WHERE occ.asset_id = a.asset_id), ''),
				a.type, a.lifecycle_state, m.revision, ti.text_content
			FROM ocr_results r
			JOIN assets a ON a.asset_id = r.asset_id
			JOIN ocr_index_metadata m ON m.asset_id = r.asset_id
			LEFT JOIN ocr_text_items ti ON ti.asset_id = r.asset_id
			WHERE r.asset_id IN (SELECT value FROM json_each(?1)) AND (?2 IS NULL OR a.owner_id = ?2)
			ORDER BY a.asset_id, ti.id`, list, arg)
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var (
				s    string
				text *string
				d    search.OCRSource
			)
			if err := rows.Scan(&s, &d.Owner, &d.Repository, &d.AssetType, &d.LifecycleState, &d.Revision, &text); err != nil {
				return nil, fmt.Errorf("read OCR documents: %w", err)
			}
			if err := addDocumentRow(out, s, d, text); err != nil {
				return nil, err
			}
		}
		return out, rows.Err()
	}
}

// DocumentsAfter reads the documents of up to batch Assets that have an OCR
// result, in id order, after the given id (the zero id for the first batch):
// one step of the rebuild of the text index (legacy: GetOCRDocumentsForRebuild).
// The Assets come in id order.
func (OCRResults) DocumentsAfter(sc owner.Scope, after id.ID, batch int) db.Read[[]search.OCRSource] {
	return func(q db.Query) ([]search.OCRSource, error) {
		arg, ok := ownerArg(sc)
		if !ok || batch <= 0 {
			return nil, nil
		}
		last := ""
		if !after.IsZero() {
			last = after.String()
		}
		rows, err := documentsAfter(q, documentsAfterParams{After: last, Batch: int64(batch), OwnerID: arg})
		if err != nil {
			return nil, fmt.Errorf("read OCR documents: %w", err)
		}
		m := map[id.ID]search.OCRSource{}
		for _, r := range rows {
			d := search.OCRSource{Owner: r.OwnerID, Repository: r.RepositoryID, AssetType: r.Type, LifecycleState: r.LifecycleState, Revision: r.Revision}
			if err := addDocumentRow(m, r.AssetID, d, r.TextContent); err != nil {
				return nil, err
			}
		}
		out := make([]search.OCRSource, 0, len(m))
		for _, d := range m {
			out = append(out, d)
		}
		sortSources(out)
		return out, nil
	}
}

func sortSources(s []search.OCRSource) {
	sort.Slice(s, func(i, j int) bool { return s[i].Asset.String() < s[j].Asset.String() })
}

// addDocumentRow folds one row of a documents read into out: the first row of
// an Asset makes its document, every row adds its text item (none for an
// Asset whose result has no items).
func addDocumentRow(out map[id.ID]search.OCRSource, asset string, d search.OCRSource, text *string) error {
	a, err := parseID(asset)
	if err != nil {
		return err
	}
	cur, seen := out[a]
	if !seen {
		d.Asset = a
		cur = d
	}
	if text != nil {
		cur.TextItems = append(cur.TextItems, *text)
	}
	out[a] = cur
	return nil
}
