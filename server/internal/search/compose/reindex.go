// Package compose is search-svc's reads and writes over several units' tables
// (DESIGN 6.3 rule B; amendments 231, 233, 491, 542): the reindex page, which
// commits the request row, the semantic reset, the pages's enrich requests and
// the receipt in one transaction; the reads a page is planned from; the
// indexing statistics; and the search reads, each one snapshot over the
// asset, browse, place and search tables, as the old single statements were.
package compose

import (
	"errors"
	"fmt"
	"strconv"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

var (
	reindexRows = searchstore.Reindex{}
	embeddings  = searchstore.Embeddings{}
)

// Candidate is an Asset a page asks the enrich stage of, at its source.
type Candidate struct {
	Asset   id.ID
	Content id.ID
}

// Page is a prepared page of a rebuild (legacy: PreparedReindex): the
// request's revision it was planned at, the candidates, the cursor of the
// next page when there is one, whether every requested task was off when it
// was planned, and whether it resets the semantic index.
type Page struct {
	Receipt    id.ID
	Revision   uint64
	Candidates []Candidate
	NextCursor string
	More       bool
	Disabled   bool
	Reset      bool
}

// PlanPage reads the request of a receipt at the delivery's revision and the
// candidates of its page under the configuration ml (legacy:
// PrepareReindexReceipt, IX:427-497). ok is false when the request has moved
// on from the revision or is finished: the page is a no-op. A missing request
// is an error, as the old read's.
func PlanPage(receipt id.ID, revision uint64, ml search.ML) db.Read[Planned] {
	return func(q db.Query) (Planned, error) {
		if receipt.IsZero() || revision == 0 {
			return Planned{}, fmt.Errorf("%w: invalid reindex receipt generation", search.ErrIncomplete)
		}
		row, err := reindexRows.Row(receipt)(q)
		if err != nil {
			return Planned{}, err
		}
		if row == nil {
			return Planned{}, fmt.Errorf("read reindex receipt %s: %w", receipt, db.ErrNoRows)
		}
		if row.Requested != revision || row.Applied >= row.Requested {
			return Planned{}, nil
		}
		enabled := search.EnabledTasks(row.Tasks, ml)
		page := Page{Receipt: receipt, Revision: revision}
		if len(enabled) == 0 {
			page.Disabled = true
			page.Reset = search.ResetOnPage(row.ResetSemantic, 0, enabled)
			return Planned{Page: page, OK: true}, nil
		}
		offset, err := search.ParseCursor(row.Cursor)
		if err != nil {
			return Planned{}, err
		}
		var repository *string
		if !row.Repository.IsZero() {
			s := row.Repository.String()
			repository = &s
		}
		cands, err := candidates(q, repository, enabled, row.Limit, offset, row.MissingOnly)
		if err != nil {
			return Planned{}, err
		}
		page.Candidates = cands
		next, more := search.NextPage(row.MissingOnly, len(cands), row.Limit, offset)
		if more {
			page.More, page.NextCursor = true, strconv.Itoa(next)
		}
		page.Reset = search.ResetOnPage(row.ResetSemantic, offset, enabled)
		return Planned{Page: page, OK: true}, nil
	}
}

// Planned is a page, or none (OK false) when the request is not at the
// revision or is finished.
type Planned struct {
	Page Page
	OK   bool
}

type assetRow struct{ AssetID, ContentID string }

// candidates is the old collectReindexCandidates (IX:533-638): a full rebuild
// lists the page window of the photos and of the videos each, a missing-only
// rebuild the first limit Assets missing each task, at most limit distinct
// Assets in all, in the order they were first listed.
func candidates(q db.Query, repository *string, tasks []search.Task, limit, offset int, missingOnly bool) ([]Candidate, error) {
	seen := map[string]bool{}
	out := make([]Candidate, 0, limit)
	add := func(rows []assetRow, bounded bool) error {
		for _, r := range rows {
			if seen[r.AssetID] {
				continue
			}
			if bounded && len(out) >= limit {
				continue
			}
			a, err := id.Parse(r.AssetID)
			if err != nil {
				return fmt.Errorf("reindex candidate %q: %w", r.AssetID, err)
			}
			c, err := id.Parse(r.ContentID)
			if err != nil {
				return fmt.Errorf("reindex candidate content %q: %w", r.ContentID, err)
			}
			seen[r.AssetID] = true
			out = append(out, Candidate{Asset: a, Content: c})
		}
		return nil
	}
	if !missingOnly {
		if len(search.PhotoTasks(tasks)) > 0 {
			rows, err := photosForIndexing(q, photosForIndexingParams{RepositoryID: repository, Limit: int64(limit), Offset: int64(offset)})
			if err != nil {
				return nil, fmt.Errorf("list photo assets for indexing: %w", err)
			}
			if err := add(rowsOf(rows, func(r photosForIndexingRow) assetRow { return assetRow(r) }), false); err != nil {
				return nil, err
			}
		}
		if len(search.VideoTasks(tasks)) > 0 {
			rows, err := videosForIndexing(q, videosForIndexingParams{RepositoryID: repository, Limit: int64(limit), Offset: int64(offset)})
			if err != nil {
				return nil, fmt.Errorf("list video assets for indexing: %w", err)
			}
			if err := add(rowsOf(rows, func(r videosForIndexingRow) assetRow { return assetRow(r) }), false); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	for _, t := range tasks {
		rows, err := missing(q, repository, t, limit)
		if err != nil {
			return nil, err
		}
		if err := add(rows, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func rowsOf[T any](rows []T, f func(T) assetRow) []assetRow {
	out := make([]assetRow, len(rows))
	for i, r := range rows {
		out[i] = f(r)
	}
	return out
}

// missing is the old listMissingAssetsForTask (IX:640-675).
func missing(q db.Query, repository *string, t search.Task, limit int) ([]assetRow, error) {
	switch t {
	case search.TaskSemantic:
		rows, err := photosMissingSemantic(q, photosMissingSemanticParams{RepositoryID: repository, Limit: int64(limit)})
		return rowsOf(rows, func(r photosMissingSemanticRow) assetRow { return assetRow(r) }), wrapList(err, t)
	case search.TaskOCR:
		rows, err := photosMissingOCR(q, photosMissingOCRParams{RepositoryID: repository, Limit: int64(limit)})
		return rowsOf(rows, func(r photosMissingOCRRow) assetRow { return assetRow(r) }), wrapList(err, t)
	case search.TaskFace:
		rows, err := photosMissingFace(q, photosMissingFaceParams{RepositoryID: repository, Limit: int64(limit)})
		return rowsOf(rows, func(r photosMissingFaceRow) assetRow { return assetRow(r) }), wrapList(err, t)
	case search.TaskVideoSemantic:
		rows, err := videosMissingFrames(q, videosMissingFramesParams{RepositoryID: repository, Limit: int64(limit)})
		return rowsOf(rows, func(r videosMissingFramesRow) assetRow { return assetRow(r) }), wrapList(err, t)
	case search.TaskBioCLIP:
	}
	return nil, fmt.Errorf("%w: unsupported indexing task: %s", search.ErrInvalid, t)
}

func wrapList(err error, t search.Task) error {
	if err != nil {
		return fmt.Errorf("list assets missing %s: %w", t, err)
	}
	return nil
}

// errSettleStale is a finished page whose receipt row is gone: the request
// was applied in this transaction, so the commit rolls back (amendment 491).
var errSettleStale = errors.New("search: the reindex receipt of a finished page is missing")

// ReindexPage is the page's transaction, in the order of amendment 491: the
// request's event (searchstore.Reindex.Apply: E2, E3 or E5; a stale or
// duplicate page stops here and writes nothing), the semantic reset when the
// page asks for it (semantic-vector-index E11), the enrich stage of every
// candidate at the maintenance class correlated to the receipt, and, on the
// last page, the receipt's E12 from the links still outstanding (legacy:
// ApplyPreparedReindexTx, IX:499-532; work/pipeline/catalog.go:239-253).
func ReindexPage(p Page) db.Write[search.PageDecision] {
	return func(tx db.Tx) (search.PageDecision, error) {
		dec, err := reindexRows.Apply(tx, p.Receipt, search.PageClaim{Revision: p.Revision, More: p.More, Disabled: p.Disabled}, p.NextCursor)
		if err != nil || dec.Outcome != search.CommitApplied {
			return dec, err
		}
		if p.Reset {
			if err := embeddings.Reset(tx); err != nil {
				return search.PageDecision{}, fmt.Errorf("reset semantic index: %w", err)
			}
		}
		for _, c := range p.Candidates {
			if c.Asset.IsZero() || c.Content.IsZero() {
				return search.PageDecision{}, fmt.Errorf("%w: invalid reindex candidate", search.ErrIncomplete)
			}
			if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
				Asset: c.Asset, Content: c.Content, Stages: []pipeline.Stage{pipeline.Enrich},
				Version: pipeline.Version, Class: pipeline.Maintenance, Correlation: p.Receipt,
			}); err != nil {
				return search.PageDecision{}, err
			}
		}
		if !dec.Finish {
			return dec, nil
		}
		row, err := receiptLinkOutstanding(tx, receiptLinkOutstandingParams{ReceiptID: p.Receipt.String()})
		if err != nil {
			return search.PageDecision{}, fmt.Errorf("read the reindex receipt's outstanding stages: %w", err)
		}
		out, err := receiptstore.SettleLastPage(tx, p.Receipt, row.Outstanding != 0)
		if err != nil {
			return search.PageDecision{}, fmt.Errorf("settle the reindex receipt: %w", err)
		}
		if out == receiptstore.Stale {
			return search.PageDecision{}, errSettleStale
		}
		return dec, nil
	}
}

// OpenPass is the deriver's repair of the OCR pass (searchstore.OCRPass.Open,
// event E1), whose report of a pass opened the repair does not read.
func OpenPass() db.Write[struct{}] {
	open := searchstore.OCRPass{}.Open()
	return func(tx db.Tx) (struct{}, error) {
		_, err := open(tx)
		return struct{}{}, err
	}
}
