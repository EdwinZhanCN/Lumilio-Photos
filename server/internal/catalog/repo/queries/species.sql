-- name: CreateSpeciesPrediction :one
INSERT INTO species_predictions (asset_id, label, score, created_at)
VALUES (?1, ?2, ?3, CAST(unixepoch('subsec') * 1000000 AS INTEGER))
RETURNING *;

-- name: GetSpeciesPredictionsByAsset :many
SELECT * FROM species_predictions
WHERE asset_id = ?1
ORDER BY score DESC;

-- name: DeleteSpeciesPredictionsByAsset :exec
DELETE FROM species_predictions WHERE asset_id = ?1;

-- name: IsAssetInBioAlbum :one
SELECT EXISTS (
  SELECT 1
  FROM album_assets aa
  JOIN albums al ON al.album_id = aa.album_id
  WHERE aa.asset_id = ?1
    AND al.album_type = 'bio'
);

-- name: DeleteSpeciesPredictionsLeavingBioAlbum :exec
DELETE FROM species_predictions
WHERE asset_id IN (
    SELECT aa.asset_id
    FROM album_assets aa
    WHERE aa.album_id = ?1
  )
  AND NOT EXISTS (
    SELECT 1
    FROM album_assets other
    JOIN albums al ON al.album_id = other.album_id
    WHERE other.asset_id = species_predictions.asset_id
      AND other.album_id <> ?1
      AND al.album_type = 'bio'
  );

-- name: DeleteSpeciesPredictionsOutsideBioAlbums :exec
DELETE FROM species_predictions
WHERE asset_id = ?1
  AND NOT EXISTS (
    SELECT 1
    FROM album_assets aa
    JOIN albums al ON al.album_id = aa.album_id
    WHERE aa.asset_id = species_predictions.asset_id
      AND al.album_type = 'bio'
  );
