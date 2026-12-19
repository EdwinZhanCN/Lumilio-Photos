package store

import (
	"fmt"

	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/processing"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
)

// Retry re-requests the failed subjects of one stage in one transaction
// (legacy: retry.go Retrier.Retry). It never inserts a delivery: each unit's
// own request clears the terminal error of the row it owns, and the deriver
// finds the work again from catalog truth (DESIGN 7.1). A stage outside the
// catalog is processing.ErrUnknownStage and one with no retry
// processing.ErrNotRetryable, and nothing is written.
func (Monitor) Retry(stage processing.StageID) db.Write[processing.RetryResult] {
	return func(tx db.Tx) (processing.RetryResult, error) {
		spec, err := processing.DecideRetry(stage)
		if err != nil {
			return processing.RetryResult{}, err
		}
		switch {
		case spec.AssetStage != "":
			return retryAssetStage(tx, spec)
		case stage == processing.StageEvents:
			n, err := eventstore.Pipeline{}.RetryFailed(owner.Everyone(), processing.MaxRetryBatch)(tx)
			if err != nil {
				return processing.RetryResult{}, fmt.Errorf("retry the events stage: %w", err)
			}
			return processing.RetryResult{Accepted: int64(n)}, nil
		case stage == processing.StagePlaces:
			n, err := placestore.Projection{}.RetryTerminal(owner.Everyone(), tx, processing.MaxRetryBatch)
			if err != nil {
				return processing.RetryResult{}, fmt.Errorf("retry the location scopes: %w", err)
			}
			resolved, err := placestore.Resolution{}.RetryTerminal(tx)
			if err != nil {
				return processing.RetryResult{}, fmt.Errorf("retry the location resolution: %w", err)
			}
			if resolved {
				n++
			}
			return processing.RetryResult{Accepted: n}, nil
		case stage == processing.StageTextSearch:
			n, err := searchstore.OCRPass{}.Retry()(tx)
			if err != nil {
				return processing.RetryResult{}, fmt.Errorf("retry the text search pass: %w", err)
			}
			return processing.RetryResult{Accepted: n}, nil
		}
		return processing.RetryResult{}, processing.ErrNotRetryable
	}
}

// retryAssetStage requests the stage again for at most MaxRetryBatch Assets
// whose stage holds a terminal error, oldest first, under one receipt of kind
// retry that names the operation, so the analysis card can attribute the work
// to it. Nothing failed is no receipt and no write.
func retryAssetStage(tx db.Tx, spec processing.StageSpec) (processing.RetryResult, error) {
	type target struct{ asset, content id.ID }
	rows, err := retryTargets(tx, retryTargetsParams{Stage: string(spec.AssetStage), Batch: int64(processing.MaxRetryBatch)})
	if err != nil {
		return processing.RetryResult{}, fmt.Errorf("select failed %s rows: %w", spec.ID, err)
	}
	targets := make([]target, 0, len(rows))
	for _, r := range rows {
		a, err := id.Parse(r.AssetID)
		if err != nil {
			return processing.RetryResult{}, fmt.Errorf("select failed %s rows: %w", spec.ID, err)
		}
		c, err := id.Parse(r.ContentID)
		if err != nil {
			return processing.RetryResult{}, fmt.Errorf("select failed %s rows: %w", spec.ID, err)
		}
		targets = append(targets, target{a, c})
	}
	if len(targets) == 0 {
		return processing.RetryResult{}, nil
	}

	rid := tx.NewID()
	if err := receiptstore.Create(tx, rid, receipt.KindRetry, "stage:"+string(spec.ID)); err != nil {
		return processing.RetryResult{}, fmt.Errorf("create retry receipt: %w", err)
	}
	for _, t := range targets {
		if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
			Asset: t.asset, Content: t.content, Stages: []pipeline.Stage{spec.AssetStage},
			Version: pipeline.Version, Class: pipeline.Interactive, Correlation: rid,
		}); err != nil {
			return processing.RetryResult{}, fmt.Errorf("request %s of %s again: %w", spec.AssetStage, t.asset, err)
		}
	}
	remaining, err := retryRemaining(tx, retryRemainingParams{Stage: string(spec.AssetStage)})
	if err != nil {
		return processing.RetryResult{}, fmt.Errorf("count failed %s rows: %w", spec.ID, err)
	}
	return processing.RetryResult{Accepted: int64(len(targets)), Remaining: remaining.Remaining, ReceiptID: rid.String()}, nil
}
