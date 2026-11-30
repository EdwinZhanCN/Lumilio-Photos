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

-- name: GetSpeciesPredictionsByLabel :many
SELECT * FROM species_predictions
WHERE label = ?1
ORDER BY score DESC
LIMIT ?2 OFFSET ?3;

-- name: GetTopSpeciesForAsset :many
SELECT * FROM species_predictions
WHERE asset_id = ?1 AND score >= ?2
ORDER BY score DESC
LIMIT ?3;

-- name: SearchAssetsBySpecies :many
WITH page_ids AS (
    SELECT
        a.asset_id,
        MAX(sp.score) AS best_score,
        a.upload_time
    FROM assets a
    JOIN species_predictions sp ON a.asset_id = sp.asset_id
    WHERE sp.label LIKE '%' || sqlc.arg('query') || '%'
      AND a.lifecycle_state = 'active'
    GROUP BY a.asset_id, a.upload_time
    ORDER BY MAX(sp.score) DESC, a.upload_time DESC, a.asset_id DESC
    LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset')
)
SELECT a.*
FROM page_ids p
JOIN assets a ON a.asset_id = p.asset_id
ORDER BY p.best_score DESC, p.upload_time DESC, p.asset_id DESC;

-- name: GetSpeciesStats :one
SELECT
    COUNT(DISTINCT asset_id) as total_assets,
    COUNT(*) as total_predictions,
    AVG(score) as avg_score
FROM species_predictions;

-- name: GetTopSpeciesLabels :many
SELECT label, COUNT(DISTINCT asset_id) as asset_count, AVG(score) as avg_score
FROM species_predictions
GROUP BY label
ORDER BY asset_count DESC
LIMIT ?1;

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
