package store

import (
	"fmt"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

// Request asks for stages of one Asset at one source (legacy:
// RequestAssetStagesTx).
type Request struct {
	Asset   id.ID
	Content id.ID
	Stages  []pipeline.Stage
	Version string
	Class   pipeline.Class
	// Correlation, when it names a receipt of kind reprocess, retry or reindex,
	// binds that receipt to the generation requested here; any other id, and the
	// zero id, binds nothing.
	Correlation id.ID
}

// RequestStages is event E1 for each stage of the request, and the one place a
// stage row is inserted or moved on: the desired generation rises by one, the
// source and version are the request's, the terminal error is cleared, and the
// priority is the lower of the old and the new while the stage is unfinished.
// The Asset is processing again (assets.status), whatever its other stages
// say. It is the one statement of its kind (followers.tsv, amendment 305): a
// bind, a reprocess, an admin retry, an album's enrichment and a reindex page
// all call it.
func RequestStages(tx db.Tx, r Request) error {
	if r.Asset.IsZero() || r.Content.IsZero() || r.Version == "" || !r.Class.Valid() {
		return fmt.Errorf("%w: a stage request names the Asset, the source, the version and a class", pipeline.ErrInvalid)
	}
	stages, err := pipeline.Dedup(r.Stages)
	if err != nil {
		return err
	}
	for _, stage := range stages {
		f, err := loadFacts(tx, r.Asset, stage, tx.Now())
		if err != nil {
			return err
		}
		d, err := pipeline.DecideRequest(pipeline.StageOf(f))
		if err != nil {
			return err
		}
		var desired int64
		// sqlc:unsupported confine RequestStages
		if err := tx.Row(`INSERT INTO asset_pipeline_state (asset_id, source_content_id, stage, pipeline_version, desired_version, applied_version, priority, terminal_error, updated_at)
			VALUES (?1, ?2, ?3, ?4, 1, 0, ?5, NULL, ?6)
			ON CONFLICT (asset_id, stage) DO UPDATE SET source_content_id = excluded.source_content_id,
				pipeline_version = excluded.pipeline_version,
				desired_version = asset_pipeline_state.desired_version + 1,
				priority = CASE WHEN asset_pipeline_state.desired_version > asset_pipeline_state.applied_version
					THEN MIN(asset_pipeline_state.priority, excluded.priority) ELSE excluded.priority END,
				terminal_error = NULL, updated_at = excluded.updated_at
			RETURNING desired_version`,
			r.Asset.String(), r.Content.String(), string(stage), r.Version, int64(r.Class), micros(tx.Now())).Scan(&desired); err != nil {
			return fmt.Errorf("request asset %s: %w", stage, err)
		}
		if !r.Correlation.IsZero() {
			if err := bindReceiptStage(tx, bindReceiptStageParams{AssetID: r.Asset.String(), Stage: string(stage), DesiredVersion: desired,
				ReceiptID: r.Correlation.String()}); err != nil {
				return fmt.Errorf("bind asset stage receipt: %w", err)
			}
		}
		if err := expect(tx, r.Asset, stage, d.To); err != nil {
			return err
		}
	}
	return assetstore.SetStatus(tx, r.Asset, pipeline.StatusAfterRequest)
}

// Request is RequestStages as one write.
func (Stages) Request(r Request) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) { return struct{}{}, RequestStages(tx, r) }
}

// Ack is the outcome of a stage: applied, or ended with a terminal error.
type Ack struct {
	Identity
	// Terminal is the terminal error code (pipeline.CodeUnsupportedMedia or
	// pipeline.CodeRetryExhausted), empty for a success.
	Terminal string
}

// Acknowledge is event E2 (a success), E4 or E5 (a terminal error) of the stage
// the outcome names, and the one place a stage is applied or ended (legacy:
// applyAssetStages). An outcome whose source, version or generation is not the
// row's is stale and changes nothing, and settles no receipt, also on a stage
// applied at another generation (CH:675-677, amendment 499); one of the row's
// generation for a stage already applied is a duplicate, which settles the
// receipts again (a success) or changes nothing.
// A write recomputes the status of the Asset from all its stages and settles
// the reprocess, retry and reindex receipts that wait for them (followers.tsv,
// amendment 305).
func Acknowledge(tx db.Tx, a Ack) (pipeline.Outcome, error) {
	if err := a.check(); err != nil {
		return 0, err
	}
	f, err := loadFacts(tx, a.Asset, a.Stage, tx.Now())
	if err != nil {
		return 0, err
	}
	from, matches := pipeline.StageOf(f), a.matches(f.Row)
	var d pipeline.Decision
	if a.Terminal == "" {
		d, err = pipeline.DecideSuccess(from, matches)
	} else {
		var ev pipeline.StageEvent
		if ev, err = pipeline.TerminalEvent(a.Terminal); err != nil {
			return 0, err
		}
		d, err = pipeline.DecideTerminal(from, ev, matches)
	}
	if err != nil {
		return 0, err
	}
	now := micros(tx.Now())
	switch d.Outcome {
	case pipeline.Stale:
		return pipeline.Stale, nil
	case pipeline.Duplicate:
		if a.Terminal == "" {
			if err := settleReceipts(tx, a.Asset); err != nil {
				return 0, err
			}
		}
		return pipeline.Duplicate, nil
	case pipeline.Applied:
	}
	var n int64
	if a.Terminal == "" {
		n, err = applyStage(tx, applyStageParams{AppliedVersion: a.Desired, UpdatedAt: now, AssetID: a.Asset.String(), Stage: string(a.Stage),
			SourceContentID: a.Fence.String(), PipelineVersion: a.Version})
		if err != nil {
			return 0, fmt.Errorf("apply asset stage: %w", err)
		}
	} else {
		terminal := a.Terminal
		n, err = endStage(tx, endStageParams{TerminalError: &terminal, UpdatedAt: now, AssetID: a.Asset.String(), Stage: string(a.Stage),
			SourceContentID: a.Fence.String(), PipelineVersion: a.Version, DesiredVersion: a.Desired})
		if err != nil {
			return 0, fmt.Errorf("end asset stage: %w", err)
		}
	}
	changed := n > 0
	if !changed {
		return pipeline.Stale, nil
	}
	if err := expect(tx, a.Asset, a.Stage, d.To); err != nil {
		return 0, err
	}
	all, err := loadAll(tx, a.Asset, tx.Now())
	if err != nil {
		return 0, err
	}
	states := make([]pipeline.StageState, len(all))
	for i, x := range all {
		states[i] = pipeline.StageOf(x)
	}
	if err := assetstore.SetStatus(tx, a.Asset, pipeline.StatusOf(states)); err != nil {
		return 0, err
	}
	if err := settleReceipts(tx, a.Asset); err != nil {
		return 0, err
	}
	return pipeline.Applied, nil
}

// Acknowledge is Acknowledge as one write.
func (Stages) Acknowledge(a Ack) db.Write[pipeline.Outcome] {
	return func(tx db.Tx) (pipeline.Outcome, error) { return Acknowledge(tx, a) }
}

// settleReceipts settles every pending reprocess, retry and reindex receipt
// that waits for a stage of the Asset, along the cells of operation-receipt
// (E10, E11) through receipt/store.
func settleReceipts(tx db.Tx, asset id.ID) error {
	type pending struct {
		id   id.ID
		kind receipt.Kind
	}
	rows, err := waitingReceipts(tx, waitingReceiptsParams{AssetID: asset.String()})
	if err != nil {
		return fmt.Errorf("read waiting receipts: %w", err)
	}
	var waiting []pending
	for _, r := range rows {
		v, err := parseID(r.ReceiptID)
		if err != nil {
			return err
		}
		waiting = append(waiting, pending{v, receipt.Kind(r.Kind)})
	}
	for _, w := range waiting {
		links, err := linksOf(tx, w.id, asset)
		if err != nil {
			return err
		}
		left, err := outstandingLink(tx, outstandingLinkParams{ReceiptID: w.id.String()})
		if err != nil {
			return fmt.Errorf("read the outstanding stages of %s: %w", w.id, err)
		}
		open, err := reindexOpen(tx, w.id, w.kind)
		if err != nil {
			return err
		}
		s := pipeline.DecideReceipt(w.kind, links, len(left) > 0, open)
		if !s.Settles() {
			continue
		}
		if _, err := receiptstore.Settle(tx, w.id, s.Event, "", "", s.Code); err != nil {
			return fmt.Errorf("settle receipt %s: %w", w.id, err)
		}
	}
	return nil
}

// reindexOpen reports whether a reindex receipt's request has a page still to
// request: only a receipt of kind reindex has a request row, and it is open
// while the request is paging (requested revision past the applied one). A
// missing row is not open (legacy: catalog_handlers.go:755-761, the NOT EXISTS
// of settleAssetPipelineReceipts; amendment 444). The state is search's own
// derivation, so the predicate is not written twice.
func reindexOpen(q db.Query, rid id.ID, kind receipt.Kind) (bool, error) {
	if kind != receipt.KindReindex {
		return false, nil
	}
	st, err := searchstore.Reindex{}.State(rid)(q)
	if err != nil {
		return false, fmt.Errorf("read reindex request of %s: %w", rid, err)
	}
	return st == search.ReindexPaging, nil
}

func linksOf(q db.Query, rid, asset id.ID) ([]pipeline.Link, error) {
	rows, err := receiptLinks(q, receiptLinksParams{ReceiptID: rid.String(), AssetID: asset.String()})
	if err != nil {
		return nil, fmt.Errorf("read receipt links of %s: %w", rid, err)
	}
	var out []pipeline.Link
	for _, r := range rows {
		l := pipeline.Link{Stage: pipeline.Stage(r.Stage), UpdatedAt: instant(r.UpdatedAt)}
		if r.TerminalError != nil {
			l.Terminal = *r.TerminalError
		}
		out = append(out, l)
	}
	return out, nil
}

// Failed is one failed execution of a stage generation.
type Failed struct {
	Identity
	// Previous is the failure count the worker read before it ran, the
	// compare-and-swap that stops a replay from spending another attempt.
	Previous int
	// Unsupported: the error wraps pipeline.ErrUnsupportedMedia.
	Unsupported bool
}

// Fail records a failed execution (events E3, E4, E5; legacy: ApplyAssetFailure):
// the failure row of the generation takes the count and the cooldown, and the
// stage is backing off, or terminal at once for unsupported media and for the
// last failure the budget allows, which ends it through Acknowledge. The
// outcome is stale when the stage is not the generation the worker ran or
// its Asset is not active with that source, and a duplicate when the stored
// count is not the one the worker read. Nothing about the delivery decides
// any of it (INV-68).
func (Stages) Fail(tx db.Tx, x Failed) (pipeline.Outcome, error) {
	if err := x.check(); err != nil {
		return 0, err
	}
	f, err := loadFacts(tx, x.Asset, x.Stage, tx.Now())
	if err != nil {
		return 0, err
	}
	a, err := loadAsset(tx, x.Asset)
	if err != nil {
		return 0, err
	}
	from := pipeline.StageOf(f)
	d, err := pipeline.DecideFailure(from, pipeline.FailureInput{
		Current: x.matches(f.Row) && a.found && a.active && a.content == x.Fence,
		Stored:  f.Failures(), Previous: x.Previous, Unsupported: x.Unsupported,
	})
	if err != nil || d.Outcome != pipeline.Applied {
		return d.Outcome, err
	}
	failures := f.Failures() + 1
	retry := tx.Now().Add(pipeline.FailureDelay(failures))
	if err := recordFailure(tx, recordFailureParams{AssetID: x.Asset.String(), Stage: string(x.Stage), SourceContentID: x.Fence.String(),
		PipelineVersion: x.Version, DesiredVersion: x.Desired, FailureCount: int64(failures), RetryAfter: micros(retry),
		FailureCode: pipeline.FailureCode(d.Event), UpdatedAt: micros(tx.Now())}); err != nil {
		return 0, fmt.Errorf("record asset failure: %w", err)
	}
	if d.Event == pipeline.StageE3FailureRetriable {
		return pipeline.Applied, expect(tx, x.Asset, x.Stage, d.To)
	}
	out, err := Acknowledge(tx, Ack{Identity: x.Identity, Terminal: pipeline.FailureCode(d.Event)})
	if err != nil {
		return 0, err
	}
	if out != pipeline.Applied {
		return 0, fmt.Errorf("%w: ending %s of %s came to %s", errInternal, x.Stage, x.Asset, out)
	}
	return out, nil
}

// FailWrite is Fail as one write.
func (s Stages) FailWrite(x Failed) db.Write[pipeline.Outcome] {
	return func(tx db.Tx) (pipeline.Outcome, error) { return s.Fail(tx, x) }
}
