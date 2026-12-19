-- name: DeletePredictions :exec
DELETE FROM species_predictions WHERE asset_id = ?;

-- name: InsertPrediction :exec
INSERT INTO species_predictions (asset_id, label, score, created_at) VALUES (?, ?, ?, ?);

-- name: PredictionsOfAsset :many
-- The highest score first (legacy: GetSpeciesPredictionsByAsset).
SELECT label, score FROM species_predictions WHERE asset_id = ? ORDER BY score DESC, prediction_id;
