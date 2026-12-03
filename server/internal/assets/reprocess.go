package assets

import (
	"context"
	"errors"
	"fmt"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"
	"server/internal/storage"
	"server/internal/storage/locations"
	"server/internal/storage/storagestate"
	"server/internal/work/pipeline"
	"server/internal/work/qos"

	"github.com/google/uuid"
)

var (
	// ErrReprocessUnlocated: the Asset has no location that can be opened.
	// It wraps the resolver's error, such as an offline repository.
	ErrReprocessUnlocated = errors.New("asset has no available location")
	// ErrReprocessRefused: the Asset's repository refused new processing
	// work. It wraps the refusal, such as a busy repository.
	ErrReprocessRefused = errors.New("repository refused processing work")
)

// AssetLocator opens the location of an Asset's original.
type AssetLocator interface {
	OpenAsset(ctx context.Context, assetID uuid.UUID) (*locations.OpenedMedia, error)
}

// RepositoryWork admits processing work on the repository id; the release
// BeginRepositoryWork returns ends it.
// [server/internal/storage.RepositoryManager] is the production one.
type RepositoryWork interface {
	BeginRepositoryWork(ctx context.Context, id string, activity storagestate.RepositoryActivity) (*storage.Repository, func() error, error)
}

// Reprocessor requests a new fenced asset-pipeline generation for an
// Asset: the catalog-owned analysis, derivative, transcode, and enrichment
// stages, tracked by a reprocess receipt rather than by the Asset's status.
type Reprocessor struct {
	writer       *catalogtx.Writer
	locator      AssetLocator
	repositories RepositoryWork
}

// NewReprocessor builds the reprocessor.
func NewReprocessor(writer *catalogtx.Writer, locator AssetLocator, repositories RepositoryWork) *Reprocessor {
	return &Reprocessor{writer: writer, locator: locator, repositories: repositories}
}

// ValidReprocessStage reports whether stage is a pipeline stage a caller may
// request. Queue names are not part of the contract.
func ValidReprocessStage(stage string) bool {
	switch pipeline.Stage(stage) {
	case pipeline.StageAnalyze, pipeline.StageDerivatives, pipeline.StageTranscode, pipeline.StageEnrich:
		return true
	default:
		return false
	}
}

// Reprocess requests stages for an Asset of assetType whose bytes are
// contentID and returns the receipt that reports their progress. No stages,
// or full, requests every stage the Asset's type has. It runs while the
// Asset's repository admits processing work.
func (r *Reprocessor) Reprocess(ctx context.Context, assetID, contentID uuid.UUID, assetType string, stages []string, full bool) (uuid.UUID, error) {
	opened, err := r.locator.OpenAsset(ctx, assetID)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %w", ErrReprocessUnlocated, err)
	}
	repositoryID := opened.Catalog.RepoID
	if err := opened.Close(); err != nil {
		return uuid.Nil, err
	}

	_, releaseWork, err := r.repositories.BeginRepositoryWork(ctx, repositoryID.String(), storagestate.RepositoryActivityProcessing)
	if err != nil {
		return uuid.Nil, fmt.Errorf("%w: %w", ErrReprocessRefused, err)
	}
	released := false
	defer func() {
		if !released {
			_ = releaseWork()
		}
	}()
	tx, err := r.writer.BeginTx(ctx, catalogtx.OperationAssetReprocess, nil)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback()
	requested := requestedAssetStages(stages, assetmeta.AssetType(assetType), len(stages) == 0 || full)
	receiptID := uuid.New()
	if err := repo.New(tx.Raw()).CreateReprocessReceipt(ctx, repo.CreateReprocessReceiptParams{
		ReceiptID: receiptID.String(),
		AssetID:   assetID.String(),
		Now:       dbtypes.NewTimestamp(time.Now()),
	}); err != nil {
		return uuid.Nil, err
	}
	if err := pipeline.RequestAssetStagesTx(ctx, tx.Raw(), assetID, contentID, requested, pipeline.AssetPipelineVersion, qos.Interactive, receiptID); err != nil {
		return uuid.Nil, err
	}
	if err := tx.Commit(); err != nil {
		return uuid.Nil, err
	}
	released = true
	if err := releaseWork(); err != nil {
		return uuid.Nil, err
	}
	return receiptID, nil
}

func requestedAssetStages(requested []string, assetType assetmeta.AssetType, full bool) []pipeline.Stage {
	if !full {
		result := make([]pipeline.Stage, 0, len(requested))
		for _, stage := range requested {
			result = append(result, pipeline.Stage(stage))
		}
		return result
	}
	result := []pipeline.Stage{pipeline.StageAnalyze, pipeline.StageEnrich}
	switch assetType {
	case assetmeta.AssetTypePhoto:
		return append(result, pipeline.StageDerivatives)
	case assetmeta.AssetTypeVideo:
		return append(result, pipeline.StageDerivatives, pipeline.StageTranscode)
	case assetmeta.AssetTypeAudio:
		return append(result, pipeline.StageTranscode)
	}
	return result
}
