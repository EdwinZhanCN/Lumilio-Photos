package indexing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/search"

	"github.com/google/uuid"
)

const embeddingDistanceMetricL2 = "l2"

// ErrSemanticSearchUnavailable reports that semantic search or a semantic
// classifier cannot run: no embedding service or Lumen embedding task is
// available, or no embedding space matches the query.
var ErrSemanticSearchUnavailable = errors.New("semantic search unavailable")

// EmbeddingService interface defines the contract for embedding operations.
type EmbeddingService interface {
	ResolveDefaultSearchSpace(ctx context.Context, embeddingType EmbeddingType, model string, dimensions int) (search.EmbeddingSpace, error)
	GetSearchQueryEmbedding(ctx context.Context, assetID uuid.UUID) (PrimaryEmbedding, error)
}

// VideoFrameEmbedding is one sampled video frame's semantic vector.
type VideoFrameEmbedding struct {
	FrameTsMs int32
	Vector    []float32
}

// ApplyEmbeddingTx persists one computed embedding in an existing catalog
// transaction. Callers use this from the asynchronous commit coordinator so
// compute workers never acquire a catalog writer.
func ApplyEmbeddingTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, embeddingType EmbeddingType, model string, vector []float32, isPrimary bool) error {
	if queries == nil || assetID == uuid.Nil || strings.TrimSpace(model) == "" || len(vector) == 0 {
		return errors.New("embedding commit is incomplete")
	}
	if embeddingType == EmbeddingTypeSemantic {
		vector = CanonicalizeSemanticVector(vector)
	}
	space, err := queries.UpsertEmbeddingSpace(ctx, repo.UpsertEmbeddingSpaceParams{
		EmbeddingType: string(embeddingType), ModelID: model,
		Dimensions: int64(len(vector)), DistanceMetric: embeddingDistanceMetricL2,
	})
	if err != nil {
		return fmt.Errorf("upsert embedding space: %w", err)
	}
	if embeddingType == EmbeddingTypeSemantic {
		space, err = promoteOrUseDefaultSpace(ctx, queries, embeddingType, space)
		if err != nil {
			return err
		}
		if err := queries.DeleteSearchEmbeddingsByAsset(ctx, assetID); err != nil {
			return fmt.Errorf("clear search embeddings: %w", err)
		}
		if err := queries.InsertSearchEmbedding(ctx, repo.InsertSearchEmbeddingParams{
			AssetID: assetID, SpaceID: space.ID, Vector: dbtypes.NewVector(vector), ModelID: model,
		}); err != nil {
			return fmt.Errorf("insert search embedding: %w", err)
		}
		return nil
	}
	if err := queries.UpsertEmbedding(ctx, repo.UpsertEmbeddingParams{
		AssetID: assetID, EmbeddingType: string(embeddingType), EmbeddingModel: model,
		EmbeddingDimensions: int64(len(vector)), SpaceID: space.ID,
		Vector: dbtypes.NewVector(vector), IsPrimary: isPrimary,
	}); err != nil {
		return fmt.Errorf("upsert embedding: %w", err)
	}
	return nil
}

// ApplyAestheticScoreTx persists an aesthetic score in an existing catalog
// transaction owned by the commit coordinator.
func ApplyAestheticScoreTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, score float32, modelVersion string) error {
	if queries == nil || assetID == uuid.Nil || strings.TrimSpace(modelVersion) == "" {
		return errors.New("aesthetic score commit is incomplete")
	}
	if _, err := queries.UpsertAssetQualityScore(ctx, repo.UpsertAssetQualityScoreParams{AssetID: assetID, Score: float64(score), ModelVersion: modelVersion}); err != nil {
		return fmt.Errorf("upsert aesthetic score: %w", err)
	}
	return nil
}

// ApplyVideoFrameEmbeddingsTx persists a computed video-frame vector set in an
// existing catalog transaction. It is used by the asynchronous commit
// coordinator so workers never acquire the catalog writer themselves.
func ApplyVideoFrameEmbeddingsTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, model string, frames []VideoFrameEmbedding) error {
	if queries == nil || assetID == uuid.Nil || strings.TrimSpace(model) == "" || len(frames) == 0 {
		return errors.New("video frame embedding commit is incomplete")
	}
	canonical := make([]VideoFrameEmbedding, 0, len(frames))
	seen := make(map[int32]struct{}, len(frames))
	for _, frame := range frames {
		if frame.FrameTsMs < 0 || len(frame.Vector) == 0 {
			return fmt.Errorf("invalid video frame embedding at ts=%d", frame.FrameTsMs)
		}
		if _, exists := seen[frame.FrameTsMs]; exists {
			return fmt.Errorf("duplicate frame timestamp: %d", frame.FrameTsMs)
		}
		seen[frame.FrameTsMs] = struct{}{}
		canonical = append(canonical, VideoFrameEmbedding{FrameTsMs: frame.FrameTsMs, Vector: CanonicalizeSemanticVector(frame.Vector)})
	}
	space, err := queries.UpsertEmbeddingSpace(ctx, repo.UpsertEmbeddingSpaceParams{EmbeddingType: string(EmbeddingTypeSemantic), ModelID: model, Dimensions: int64(len(canonical[0].Vector)), DistanceMetric: embeddingDistanceMetricL2})
	if err != nil {
		return fmt.Errorf("upsert video embedding space: %w", err)
	}
	space, err = promoteOrUseDefaultSpace(ctx, queries, EmbeddingTypeSemantic, space)
	if err != nil {
		return err
	}
	if err := queries.DeleteSearchEmbeddingsByAsset(ctx, assetID); err != nil {
		return fmt.Errorf("clear video search embeddings: %w", err)
	}
	for _, frame := range canonical {
		ts := int64(frame.FrameTsMs)
		if err := queries.InsertSearchEmbedding(ctx, repo.InsertSearchEmbeddingParams{AssetID: assetID, SpaceID: space.ID, FrameTsMs: &ts, Vector: dbtypes.NewVector(frame.Vector), ModelID: model}); err != nil {
			return fmt.Errorf("insert video frame embedding at ts=%d: %w", frame.FrameTsMs, err)
		}
	}
	return nil
}

func promoteOrUseDefaultSpace(ctx context.Context, queries *repo.Queries, embeddingType EmbeddingType, space repo.EmbeddingSpace) (repo.EmbeddingSpace, error) {
	promoted, err := queries.PromoteEmbeddingSpaceAsDefaultIfNone(ctx, repo.PromoteEmbeddingSpaceAsDefaultIfNoneParams{ID: space.ID, EmbeddingType: string(embeddingType)})
	if err == nil {
		return promoted, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return repo.EmbeddingSpace{}, fmt.Errorf("promote embedding space as default: %w", err)
	}
	defaultSpace, err := queries.GetDefaultEmbeddingSpaceByType(ctx, string(embeddingType))
	if errors.Is(err, sql.ErrNoRows) {
		return space, nil
	}
	if err != nil {
		return repo.EmbeddingSpace{}, fmt.Errorf("load default embedding space: %w", err)
	}
	return defaultSpace, nil
}

// PrimaryEmbedding is the decoded primary embedding for an asset/type, returned
// as a plain []float32 so callers are independent of its database encoding.
type PrimaryEmbedding struct {
	Vector     []float32
	Model      string
	Dimensions int
}

type embeddingService struct {
	queries *repo.Queries
	writer  *catalogtx.Writer
}

type EmbeddingType string

const (
	EmbeddingTypeSemantic EmbeddingType = "semantic"
	EmbeddingTypeFace     EmbeddingType = "face"
	EmbeddingTypePHash    EmbeddingType = "phash"
)

// NewEmbeddingService resolves the default search space through the writer,
// which may promote the first space of a type to the default, and reads query
// embeddings through the query set.
func NewEmbeddingService(queries *repo.Queries, writer *catalogtx.Writer) EmbeddingService {
	return &embeddingService{queries: queries, writer: writer}
}

func (e *embeddingService) ResolveDefaultSearchSpace(ctx context.Context, embeddingType EmbeddingType, model string, dimensions int) (search.EmbeddingSpace, error) {
	if dimensions <= 0 {
		return search.EmbeddingSpace{}, fmt.Errorf("invalid embedding dimensions: %d", dimensions)
	}

	tx, err := e.writer.BeginTx(ctx, catalogtx.OperationEmbeddingSearchSpaceResolve, nil)
	if err != nil {
		return search.EmbeddingSpace{}, fmt.Errorf("begin embedding space transaction: %w", err)
	}
	defer tx.Rollback()

	queries := e.queries.WithTx(tx.Raw())

	space, err := e.upsertEmbeddingSpace(ctx, queries, embeddingType, model, dimensions)
	if err != nil {
		return search.EmbeddingSpace{}, err
	}

	defaultSpace, err := e.ensureDefaultSpace(ctx, queries, embeddingType, space)
	if err != nil {
		return search.EmbeddingSpace{}, err
	}

	if defaultSpace.ModelID != model || int(defaultSpace.Dimensions) != dimensions {
		return search.EmbeddingSpace{}, fmt.Errorf(
			"%w: default %s search space is %s/%d, query embedding is %s/%d",
			ErrSemanticSearchUnavailable,
			embeddingType,
			defaultSpace.ModelID,
			defaultSpace.Dimensions,
			model,
			dimensions,
		)
	}

	if err := tx.Commit(); err != nil {
		return search.EmbeddingSpace{}, fmt.Errorf("commit embedding space transaction: %w", err)
	}

	return toEmbeddingSpace(defaultSpace), nil
}

// toEmbeddingSpace keeps the fields a search reads from the space row.
func toEmbeddingSpace(row repo.EmbeddingSpace) search.EmbeddingSpace {
	return search.EmbeddingSpace{ID: row.ID, ModelID: row.ModelID, Dimensions: row.Dimensions}
}

// GetSearchQueryEmbedding returns the catalog vector used as a visual-similarity
// query: the photo primary row (frame_ts_ms IS NULL), or the earliest video
// frame when no primary row exists.
func (e *embeddingService) GetSearchQueryEmbedding(ctx context.Context, assetID uuid.UUID) (PrimaryEmbedding, error) {
	row, err := e.queries.GetSearchQueryEmbedding(ctx, assetID)
	if err != nil {
		return PrimaryEmbedding{}, err
	}
	if row.Vector == nil {
		return PrimaryEmbedding{}, fmt.Errorf("search query embedding has no vector")
	}
	vec := row.Vector.Slice()
	return PrimaryEmbedding{
		Vector:     vec,
		Model:      row.ModelID,
		Dimensions: len(vec),
	}, nil
}

func (e *embeddingService) upsertEmbeddingSpace(ctx context.Context, queries *repo.Queries, embeddingType EmbeddingType, model string, dimensions int) (repo.EmbeddingSpace, error) {
	space, err := queries.UpsertEmbeddingSpace(ctx, repo.UpsertEmbeddingSpaceParams{
		EmbeddingType:  string(embeddingType),
		ModelID:        model,
		Dimensions:     int64(dimensions),
		DistanceMetric: embeddingDistanceMetricL2,
	})
	if err != nil {
		return repo.EmbeddingSpace{}, fmt.Errorf("upsert embedding space: %w", err)
	}
	return space, nil
}

func (e *embeddingService) ensureDefaultSpace(ctx context.Context, queries *repo.Queries, embeddingType EmbeddingType, space repo.EmbeddingSpace) (repo.EmbeddingSpace, error) {
	return promoteOrUseDefaultSpace(ctx, queries, embeddingType, space)
}
