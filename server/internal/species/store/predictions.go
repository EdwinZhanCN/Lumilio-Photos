package store

import (
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/species"
)

// Predictions reads species_predictions; the writes are the package-level
// ApplyPredictions and ClearPredictions below.
type Predictions struct{}

// ApplyPredictions replaces an Asset's predictions inside the caller's
// transaction: the old ones go, then the new ones are written when inBio is
// true and none otherwise (species.PlanApply). The caller reads the membership
// (albumstore.InBioAlbum) in the same transaction; this store names no album
// table (DESIGN 6.3, amendment 459). A score outside 0 to 1 or a repeated
// label fails the statement and so the caller's transaction, as in the old
// server (legacy: species/apply_predictions.go). Its caller is
// pipeline/compose.ApplyEnrichment.
func ApplyPredictions(tx db.Tx, asset id.ID, inBio bool, predictions []species.Prediction) error {
	// TODO(port): the old refusal before the delete (legacy:
	// species/apply_predictions.go:17-19), kept first; no cell carries it and
	// the enrichment commit, the one caller, always has both (sweep species).
	if tx == nil || asset.IsZero() {
		return fmt.Errorf("species prediction commit is incomplete")
	}
	if err := deletePredictions(tx, deletePredictionsParams{AssetID: asset.String()}); err != nil {
		return fmt.Errorf("failed to delete existing species predictions: %w", err)
	}
	if len(predictions) == 0 {
		return nil
	}
	now := db.TimeOf(tx.Now())
	for _, p := range species.PlanApply(inBio, predictions) {
		if err := insertPrediction(tx, insertPredictionParams{
			AssetID: asset.String(), Label: p.Label, Score: float64(p.Score), CreatedAt: now,
		}); err != nil {
			return fmt.Errorf("failed to create species prediction: %w", err)
		}
	}
	return nil
}

// ClearPredictions removes one Asset's predictions inside the caller's
// transaction. Its callers are album/store, which selects the Assets that
// left their last bio album (DESIGN 6.3, amendment 459).
func ClearPredictions(tx db.Tx, asset id.ID) error {
	// TODO(port): the old album deletes had no such guard (legacy:
	// species/bio_albums.go:18-32); kept as the conservative refusal, before the
	// delete, unreachable from album/store, which passes a selected Asset.
	if tx == nil || asset.IsZero() {
		return fmt.Errorf("species prediction commit is incomplete")
	}
	if err := deletePredictions(tx, deletePredictionsParams{AssetID: asset.String()}); err != nil {
		return fmt.Errorf("failed to delete species predictions: %w", err)
	}
	return nil
}

// OfAsset reads an Asset's predictions, the highest score first (legacy:
// GetSpeciesPredictionsByAsset).
func (Predictions) OfAsset(asset id.ID) db.Read[[]species.Prediction] {
	return func(q db.Query) ([]species.Prediction, error) {
		rows, err := predictionsOfAsset(q, predictionsOfAssetParams{AssetID: asset.String()})
		if err != nil {
			return nil, err
		}
		out := make([]species.Prediction, 0, len(rows))
		for _, r := range rows {
			out = append(out, species.Prediction{Label: r.Label, Score: float32(r.Score)})
		}
		return out, nil
	}
}
