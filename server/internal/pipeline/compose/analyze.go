package compose

import (
	"fmt"

	assetstore "lumilio.dev/server/internal/asset/store"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	musicstore "lumilio.dev/server/internal/music/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// MetadataReason is the reason of the event invalidation of a metadata apply
// (legacy: assets/service.go:523).
const MetadataReason = "asset_metadata_changed"

// Metadata is the result of an analysis: the facts the metadata read found.
type Metadata struct {
	Identity
	Extracted assetstore.Extracted
}

// ApplyMetadata is the old ApplyAssetExtractedMetadataTx with the fence of its
// commit handler: when the analyze row still wants this generation it writes
// the extracted facts (assetstore.ApplyExtractedMetadata, which only this
// function may call), brings the music track of an audio Asset to them and
// invalidates the owner's events, all in the caller's transaction (INV-22,
// INV-59; followers.tsv, amendment 303). A result of another generation, or of
// an Asset that is no longer active, is stale and writes nothing; one of an
// applied generation is a duplicate and writes nothing.
func ApplyMetadata(tx db.Tx, in Metadata) (pipeline.Outcome, error) {
	if in.Extracted.Asset != in.Asset {
		return 0, fmt.Errorf("%w: the extraction is of another Asset than the stage", ErrInvalid)
	}
	out, err := fence(tx, in.Identity, pipeline.Analyze)
	if err != nil || out != pipeline.Applied {
		return out, err
	}
	applied, err := assetstore.ApplyExtractedMetadata(tx, in.Extracted)
	if gone(err) {
		return pipeline.Stale, nil
	}
	if err != nil {
		return 0, err
	}
	if _, err := musicstore.SyncTrack(owner.Of(applied.Owner), in.Asset, applied.Specific)(tx); err != nil {
		return 0, fmt.Errorf("sync music track metadata: %w", err)
	}
	if _, err := eventstore.MarkFactsChanged(owner.Of(applied.Owner), applied.Owner, MetadataReason)(tx); err != nil {
		return 0, fmt.Errorf("invalidate events: %w", err)
	}
	return pipeline.Applied, nil
}

// StackResult is what the stack apply of an analysis came to.
type StackResult struct {
	Outcome pipeline.Outcome
	// Deferred: another Asset of the Repository has not read its metadata yet,
	// so the detection was not run; the Repository's request is recorded and
	// DetectRequestedStacks pays it (DESIGN 12, amendments 071, 462).
	Deferred bool
	Created  int
}

// ApplyStack is the old ApplyAssetStack: the stack detection of the Repository
// of the Asset's preferred present file (legacy: ingest/commit/
// catalog_handlers.go:229-256, ApplyAutoDetectStacksTx), when the analyze row
// still holds this generation. It is two parts (amendment 549). The
// reconcile of the Repository's component relations, with the re-pick of the
// items it wrote, runs at every such commit. The detection (merge, live
// photo, bursts) applies only when no other Asset of the
// Repository still waits for its first metadata read, so the detection runs
// once over every frame of a burst that was uploaded together, never over the
// frames that happened to be read first (DESIGN 12, amendments 071, 231).
// The apply that reads the last outstanding first read finds none outstanding
// and runs the detection, which covers the whole Repository. An apply that
// defers records the debt as the Repository's stack request (amendment 462),
// and an apply that detects clears it; every other way the last outstanding
// read stops being outstanding (terminal, trashed, deleted, re-pointed) is
// paid by DetectRequestedStacks.
func ApplyStack(tx db.Tx, i Identity) (StackResult, error) {
	out, err := fenceAnalysis(tx, i)
	if err != nil || out == pipeline.Stale {
		return StackResult{Outcome: pipeline.Stale}, err
	}
	places, err := (assetstore.Entries{}).PresentForAsset(tx, i.Asset)
	if err != nil {
		return StackResult{}, fmt.Errorf("read the place of the asset: %w", err)
	}
	if len(places) == 0 {
		return StackResult{Outcome: pipeline.Stale}, nil
	}
	repository := places[0].Repository
	// The reconcile reads file names and stored relations only, which exist
	// from ingest, so it runs at every commit, deferring or not (amendment
	// 549; legacy: catalog_handlers.go:240, service.go:239, 279-283).
	if _, err := (stackstore.Stacks{}).Reconcile(owner.System(), repository)(tx); err != nil {
		return StackResult{}, fmt.Errorf("reconcile component relations: %w", err)
	}
	waiting, err := outstanding(tx, repository, i.Asset)
	if err != nil {
		return StackResult{}, err
	}
	if waiting {
		if err := pipelinestore.RequestStackDetection(tx, repository); err != nil {
			return StackResult{}, err
		}
		return StackResult{Outcome: pipeline.Applied, Deferred: true}, nil
	}
	d, err := stackstore.Stacks{}.Detect(owner.System(), repository)(tx)
	if err != nil {
		return StackResult{}, fmt.Errorf("detect stacks: %w", err)
	}
	if err := pipelinestore.ClearStackRequest(tx, repository); err != nil {
		return StackResult{}, err
	}
	return StackResult{Outcome: pipeline.Applied, Created: d.Created}, nil
}

// fenceAnalysis is the fence of the stack apply: the analyze row names this
// generation, whether or not it has been applied yet (the old statement
// compared the source, version and generation only).
func fenceAnalysis(tx db.Tx, i Identity) (pipeline.Outcome, error) {
	if i.Stage != pipeline.Analyze {
		return 0, fmt.Errorf("%w: the stack apply was given a %s identity", ErrInvalid, i.Stage)
	}
	f, err := stages.Facts(i.Asset, pipeline.Analyze, tx.Now())(tx)
	if err != nil {
		return 0, err
	}
	if f.Row == nil || f.Row.Fence != i.Fence || f.Row.Version != i.Version || f.Row.Desired != i.Desired {
		return pipeline.Stale, nil
	}
	return pipeline.Applied, nil
}

// outstanding reports whether an active Asset other than except, with a
// present file in the Repository, has an analyze stage that was never applied
// and is not terminal: its first metadata read is outstanding.
func outstanding(q db.Query, repository, except id.ID) (bool, error) {
	r, err := firstReadsWaiting(q, firstReadsWaitingParams{RepositoryID: repository.String(), ExceptAsset: except.String()})
	if err != nil {
		return false, fmt.Errorf("read the outstanding first reads: %w", err)
	}
	return r.Waiting, nil
}

// Analysis is one analyze delivery's whole result.
type Analysis struct {
	Metadata
}

// Analyzed is what Analyze came to.
type Analyzed struct {
	Outcome pipeline.Outcome
	Stack   StackResult
}

// Analyze is the commit of an analyze delivery, in the old order and one
// transaction: the metadata apply, the stack apply, and the acknowledgement of
// the stage (legacy: pipeline_runtime.go analyze, ApplyAssetMetadata,
// ApplyAssetStack, submitAssetStage). A stale metadata apply skips the stack
// and the acknowledgement; a duplicate one acknowledges again, which settles
// the receipts that wait for the stage.
func Analyze(in Analysis) db.Write[Analyzed] {
	return func(tx db.Tx) (Analyzed, error) {
		out, err := ApplyMetadata(tx, in.Metadata)
		if err != nil {
			return Analyzed{}, err
		}
		res := Analyzed{Outcome: out}
		if out == pipeline.Stale {
			return res, nil
		}
		if res.Stack, err = ApplyStack(tx, in.Identity); err != nil {
			return Analyzed{}, err
		}
		return res, settle(tx, in.Identity, out)
	}
}

// DetectRequestedStacks is the repair that pays the stack detections the
// analyze commits deferred (DESIGN 7.3, 12, amendment 462): for each requested
// Repository in order, one whose row is gone has its request cleared, one with
// a first metadata read still outstanding is left, and any other is detected
// and cleared, all in the one transaction. A pass with no request writes
// nothing. Every way the last outstanding read stops being outstanding is a
// commit, whose signal starts the pass that runs this first.
func DetectRequestedStacks() db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		requests, err := pipelinestore.StackRequests(tx)
		if err != nil {
			return struct{}{}, err
		}
		for _, repository := range requests {
			r, err := (storagestore.Repositories{}).ByID(repository)(tx)
			if err != nil {
				return struct{}{}, fmt.Errorf("read the Repository of a stack request: %w", err)
			}
			if r.Found {
				waiting, err := outstanding(tx, repository, id.ID{})
				if err != nil {
					return struct{}{}, err
				}
				if waiting {
					continue
				}
				if _, err := (stackstore.Stacks{}).Detect(owner.System(), repository)(tx); err != nil {
					return struct{}{}, fmt.Errorf("detect stacks of %s: %w", repository, err)
				}
			}
			if err := pipelinestore.ClearStackRequest(tx, repository); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}
}

// AnalyzeSourceChanged acknowledges an analyze delivery whose original is not
// the size its content has: no metadata and no stack apply, only the
// acknowledgement of the stage, so the Asset is not derived again for a file
// the scan will rebind (K4 of DESIGN 7.3; legacy: pipeline_runtime.go:272-291,
// processors/metadata_task.go:46-50). A row of another generation is stale.
func AnalyzeSourceChanged(i Identity) db.Write[pipeline.Outcome] {
	return func(tx db.Tx) (pipeline.Outcome, error) {
		out, err := fence(tx, i, pipeline.Analyze)
		if err != nil || out == pipeline.Stale {
			return out, err
		}
		return out, settle(tx, i, out)
	}
}
