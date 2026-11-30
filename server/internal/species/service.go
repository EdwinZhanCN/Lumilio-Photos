package species

import (
	"context"
	"fmt"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

// Service defines species prediction related operations interface
type Service interface {
	SaveSpeciesPredictions(ctx context.Context, assetID uuid.UUID, predictions []dbtypes.SpeciesPredictionMeta) error
	GetSpeciesPredictionsByAsset(ctx context.Context, assetID uuid.UUID) ([]repo.SpeciesPrediction, error)
	GetTopSpeciesForAsset(ctx context.Context, assetID uuid.UUID, minScore float32, limit int) ([]repo.SpeciesPrediction, error)
	SearchAssetsBySpecies(ctx context.Context, query string, limit, offset int) ([]repo.Asset, error)
	GetSpeciesPredictionsByLabel(ctx context.Context, label string, limit, offset int) ([]repo.SpeciesPrediction, error)
	DeleteSpeciesPredictions(ctx context.Context, assetID uuid.UUID) error
	GetSpeciesStats(ctx context.Context) (*repo.GetSpeciesStatsRow, error)
	GetTopSpeciesLabels(ctx context.Context, limit int) ([]repo.GetTopSpeciesLabelsRow, error)
}

// ApplyPredictionsTx replaces an asset's computed species facts inside
// a caller-owned catalog transaction. Predictions exist only for an asset in a
// bio album: membership is re-checked inside the transaction, so an asset that
// left its last bio album after enrichment read it keeps no predictions.
func ApplyPredictionsTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, predictions []dbtypes.SpeciesPredictionMeta) error {
	if queries == nil || assetID == uuid.Nil {
		return fmt.Errorf("species prediction commit is incomplete")
	}
	if err := queries.DeleteSpeciesPredictionsByAsset(ctx, assetID); err != nil {
		return fmt.Errorf("failed to delete existing species predictions: %w", err)
	}
	if len(predictions) == 0 {
		return nil
	}
	inBioAlbum, err := queries.IsAssetInBioAlbum(ctx, assetID)
	if err != nil {
		return fmt.Errorf("check bio album membership: %w", err)
	}
	if inBioAlbum == 0 {
		return nil
	}
	for _, pred := range predictions {
		if _, err := queries.CreateSpeciesPrediction(ctx, repo.CreateSpeciesPredictionParams{AssetID: assetID, Label: pred.Label, Score: float64(pred.Score)}); err != nil {
			return fmt.Errorf("failed to create species prediction: %w", err)
		}
	}
	return nil
}

type speciesService struct {
	queries *repo.Queries
}

// New creates a new species service instance
func New(queries *repo.Queries) Service {
	return &speciesService{
		queries: queries,
	}
}

// SaveSpeciesPredictions saves species predictions to database
func (s *speciesService) SaveSpeciesPredictions(ctx context.Context, assetID uuid.UUID, predictions []dbtypes.SpeciesPredictionMeta) error {
	return ApplyPredictionsTx(ctx, s.queries, assetID, predictions)
}

// GetSpeciesPredictionsByAsset retrieves all species predictions for an asset
func (s *speciesService) GetSpeciesPredictionsByAsset(ctx context.Context, assetID uuid.UUID) ([]repo.SpeciesPrediction, error) {
	predictions, err := s.queries.GetSpeciesPredictionsByAsset(ctx, assetID)
	if err != nil {
		return nil, fmt.Errorf("failed to get species predictions: %w", err)
	}
	return predictions, nil
}

// GetTopSpeciesForAsset retrieves top species predictions with minimum confidence
func (s *speciesService) GetTopSpeciesForAsset(ctx context.Context, assetID uuid.UUID, minScore float32, limit int) ([]repo.SpeciesPrediction, error) {
	params := repo.GetTopSpeciesForAssetParams{
		AssetID: assetID,
		Score:   float64(minScore),
		Limit:   int64(limit),
	}

	predictions, err := s.queries.GetTopSpeciesForAsset(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to get top species predictions: %w", err)
	}
	return predictions, nil
}

// SearchAssetsBySpecies searches assets by species label
func (s *speciesService) SearchAssetsBySpecies(ctx context.Context, query string, limit, offset int) ([]repo.Asset, error) {
	params := repo.SearchAssetsBySpeciesParams{
		Query:  &query,
		Offset: int64(offset),
		Limit:  int64(limit),
	}

	assets, err := s.queries.SearchAssetsBySpecies(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to search assets by species: %w", err)
	}
	return assets, nil
}

// GetSpeciesPredictionsByLabel retrieves predictions for a specific label
func (s *speciesService) GetSpeciesPredictionsByLabel(ctx context.Context, label string, limit, offset int) ([]repo.SpeciesPrediction, error) {
	params := repo.GetSpeciesPredictionsByLabelParams{
		Label:  label,
		Limit:  int64(limit),
		Offset: int64(offset),
	}

	predictions, err := s.queries.GetSpeciesPredictionsByLabel(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("failed to get predictions by label: %w", err)
	}
	return predictions, nil
}

// DeleteSpeciesPredictions deletes all species predictions for an asset
func (s *speciesService) DeleteSpeciesPredictions(ctx context.Context, assetID uuid.UUID) error {
	if err := s.queries.DeleteSpeciesPredictionsByAsset(ctx, assetID); err != nil {
		return fmt.Errorf("failed to delete species predictions: %w", err)
	}
	return nil
}

// GetSpeciesStats retrieves statistics about species predictions
func (s *speciesService) GetSpeciesStats(ctx context.Context) (*repo.GetSpeciesStatsRow, error) {
	stats, err := s.queries.GetSpeciesStats(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to get species stats: %w", err)
	}
	return &stats, nil
}

// GetTopSpeciesLabels retrieves the most common species labels
func (s *speciesService) GetTopSpeciesLabels(ctx context.Context, limit int) ([]repo.GetTopSpeciesLabelsRow, error) {
	labels, err := s.queries.GetTopSpeciesLabels(ctx, int64(limit))
	if err != nil {
		return nil, fmt.Errorf("failed to get top species labels: %w", err)
	}
	return labels, nil
}
