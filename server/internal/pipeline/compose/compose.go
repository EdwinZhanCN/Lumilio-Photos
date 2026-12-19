// Package compose is the transactions of the pipeline service unit that change
// the tables of several units at once: the stage applies of an Asset's
// analysis, derivatives, enrichment and transcode (DESIGN 6.3 rule B,
// amendments 233, 303, 459), and the reads a delivery makes before and after
// it works. Each apply is one transaction body: load the stage row, decide with
// pipeline.DecideSuccess whether the result is of the generation the row
// wants, write the outcome through the exported functions of the owning
// stores, and acknowledge the stage through pipeline/store, so the status of
// the Asset and the receipts that wait for the stage follow in the same
// transaction. The package has no schema file and no statement of its own that
// writes: every write is a call into a store.
package compose

import (
	"errors"
	"fmt"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
)

// Identity names the generation of one stage of one Asset that a delivery
// ran: what its arguments carry and what its result is compared with.
type Identity = pipelinestore.Identity

// ErrInvalid is an apply asked with a value outside what its function takes.
var ErrInvalid = errors.New("pipeline compose: invalid apply")

// ErrStale is a source or an artifact that is not the one the delivery was
// derived for: the Asset is gone, inactive, of other content, or has no place
// to read from. The delivery is stale, not failed (queue-job E12).
var ErrStale = errors.New("pipeline compose: the delivery is stale")

var stages = pipelinestore.Stages{}

// fence reads the stage row of i in the caller's transaction and decides what
// a result of that generation is: applied when the row still wants it, a
// duplicate when the stage has been applied, stale when the row is another
// generation's or gone (legacy: ingest/commit/catalog_handlers.go
// applyAssetMetadata and its siblings, the fence and the duplicate test).
func fence(tx db.Tx, i Identity, stage pipeline.Stage) (pipeline.Outcome, error) {
	if i.Stage != stage {
		return 0, fmt.Errorf("%w: the %s apply was given a %s identity", ErrInvalid, stage, i.Stage)
	}
	if i.Asset.IsZero() || i.Fence.IsZero() || i.Version == "" || i.Desired <= 0 {
		return 0, fmt.Errorf("%w: an apply names its Asset, source, version and generation", ErrInvalid)
	}
	f, err := stages.Facts(i.Asset, stage, tx.Now())(tx)
	if err != nil {
		return 0, err
	}
	matches := f.Row != nil && f.Row.Fence == i.Fence && f.Row.Version == i.Version && f.Row.Desired == i.Desired
	d, err := pipeline.DecideSuccess(pipeline.StageOf(f), matches)
	if err != nil {
		return 0, err
	}
	return d.Outcome, nil
}

// settle acknowledges the stage in the apply's own transaction, so the stage
// row, the Asset's status and the receipts that wait for it move with the
// facts the apply wrote (followers.tsv: pipeline/store.Acknowledge). want is
// what the fence decided; the acknowledgement of the same row in the same
// transaction can only agree with it.
func settle(tx db.Tx, i Identity, want pipeline.Outcome) error {
	out, err := pipelinestore.Acknowledge(tx, pipelinestore.Ack{Identity: i})
	if err != nil {
		return err
	}
	if out != want {
		return fmt.Errorf("pipeline compose: acknowledging %s of %s came to %s, the fence decided %s", i.Stage, i.Asset, out, want)
	}
	return nil
}

// gone is a refusal that means the Asset left between the delivery's gate and
// its apply: nothing was written before it.
func gone(err error) bool { return errors.Is(err, assetstore.ErrNotFound) }
