package species

import (
	"context"
	"fmt"

	"server/internal/catalog/repo"

	"github.com/google/uuid"
)

// ApplyPredictionsTx replaces an asset's computed species facts inside
// a caller-owned catalog transaction. Predictions exist only for an asset in a
// bio album: membership is re-checked inside the transaction, so an asset that
// left its last bio album after enrichment read it keeps no predictions.
func ApplyPredictionsTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, predictions []SpeciesPredictionMeta) error {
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
