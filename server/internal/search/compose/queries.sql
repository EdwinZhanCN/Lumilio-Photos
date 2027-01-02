-- name: ReceiptLinkOutstanding :one
-- Whether a stage the receipt is linked to is still to apply the generation the
-- link asks for, as OutstandingLink of pipeline/store has it (legacy: work/pipeline/catalog.go:252, the NOT EXISTS of
-- FinishReindexTx; amendment 491).
-- param receipt_id: string
SELECT EXISTS (
  SELECT 1 FROM asset_pipeline_receipt_stages link
  JOIN asset_pipeline_state stage ON stage.asset_id = link.asset_id AND stage.stage = link.stage
  JOIN assets a ON a.asset_id = link.asset_id AND a.lifecycle_state = 'active'
  WHERE link.receipt_id = sqlc.arg(receipt_id) AND stage.applied_version < link.desired_version
    AND NOT (stage.stage = 'enrich' AND EXISTS (SELECT 1 FROM asset_pipeline_state p
      WHERE p.asset_id = stage.asset_id AND p.stage IN ('derivatives', 'transcode') AND p.terminal_error IS NOT NULL
        AND p.source_content_id = stage.source_content_id AND p.pipeline_version = stage.pipeline_version))
) AS outstanding;

-- name: PhotosForIndexing :many
-- A page of the active photos, newest first (legacy: ListPhotoAssetsForIndexingBatch).
-- param repository_id: *string
-- param limit: int64
-- param offset: int64
SELECT a.asset_id, a.content_id FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
ORDER BY COALESCE(a.taken_time, a.upload_time) DESC, a.asset_id DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: VideosForIndexing :many
-- A page of the active videos, newest first (legacy: ListVideoAssetsForIndexingBatch).
-- param repository_id: *string
-- param limit: int64
-- param offset: int64
SELECT a.asset_id, a.content_id FROM assets a
WHERE a.type = 'VIDEO' AND a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
ORDER BY COALESCE(a.taken_time, a.upload_time) DESC, a.asset_id DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- The four lists of what is missing leave out the Assets whose enrichment is
-- asked for already and those that could not be prepared for one: asking again
-- would throw away a reading under way, or wait for one that never comes.

-- name: PhotosMissingSemantic :many
-- A page, after an Asset, of the active photos with no semantic vector (legacy: ListPhotoAssetsMissingSemanticEmbedding).
-- param repository_id: *string
-- param limit: int64
-- param after: string
SELECT a.asset_id, a.content_id FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND NOT EXISTS (SELECT 1 FROM search_embeddings se WHERE se.asset_id = a.asset_id AND se.frame_ts_ms IS NULL)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
  AND a.asset_id > sqlc.arg(after)
  AND NOT EXISTS (SELECT 1 FROM asset_pipeline_state p WHERE p.asset_id = a.asset_id AND (
    (p.stage = 'enrich' AND p.source_content_id = a.content_id AND p.desired_version > p.applied_version AND p.terminal_error IS NULL)
    OR (p.stage IN ('derivatives', 'transcode') AND p.source_content_id = a.content_id AND p.terminal_error IS NOT NULL)))
ORDER BY a.asset_id LIMIT sqlc.arg(limit);

-- name: PhotosMissingOCR :many
-- A page, after an Asset, of the active photos with no OCR result (legacy: ListPhotoAssetsMissingOCRResults).
-- param repository_id: *string
-- param limit: int64
-- param after: string
SELECT a.asset_id, a.content_id FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND NOT EXISTS (SELECT 1 FROM ocr_results o WHERE o.asset_id = a.asset_id)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
  AND a.asset_id > sqlc.arg(after)
  AND NOT EXISTS (SELECT 1 FROM asset_pipeline_state p WHERE p.asset_id = a.asset_id AND (
    (p.stage = 'enrich' AND p.source_content_id = a.content_id AND p.desired_version > p.applied_version AND p.terminal_error IS NULL)
    OR (p.stage IN ('derivatives', 'transcode') AND p.source_content_id = a.content_id AND p.terminal_error IS NOT NULL)))
ORDER BY a.asset_id LIMIT sqlc.arg(limit);

-- name: PhotosMissingFace :many
-- A page, after an Asset, of the active photos with no face result (legacy: ListPhotoAssetsMissingFaceResults).
-- param repository_id: *string
-- param limit: int64
-- param after: string
SELECT a.asset_id, a.content_id FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND NOT EXISTS (SELECT 1 FROM face_results f WHERE f.asset_id = a.asset_id)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
  AND a.asset_id > sqlc.arg(after)
  AND NOT EXISTS (SELECT 1 FROM asset_pipeline_state p WHERE p.asset_id = a.asset_id AND (
    (p.stage = 'enrich' AND p.source_content_id = a.content_id AND p.desired_version > p.applied_version AND p.terminal_error IS NULL)
    OR (p.stage IN ('derivatives', 'transcode') AND p.source_content_id = a.content_id AND p.terminal_error IS NOT NULL)))
ORDER BY a.asset_id LIMIT sqlc.arg(limit);

-- name: VideosMissingFrames :many
-- A page, after an Asset, of the active videos with no frame vector (legacy: ListVideoAssetsMissingSemanticFrames).
-- param repository_id: *string
-- param limit: int64
-- param after: string
SELECT a.asset_id, a.content_id FROM assets a
WHERE a.type = 'VIDEO' AND a.lifecycle_state = 'active'
  AND NOT EXISTS (SELECT 1 FROM search_embeddings se WHERE se.asset_id = a.asset_id AND se.frame_ts_ms IS NOT NULL)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
  AND a.asset_id > sqlc.arg(after)
  AND NOT EXISTS (SELECT 1 FROM asset_pipeline_state p WHERE p.asset_id = a.asset_id AND (
    (p.stage = 'enrich' AND p.source_content_id = a.content_id AND p.desired_version > p.applied_version AND p.terminal_error IS NULL)
    OR (p.stage IN ('derivatives', 'transcode') AND p.source_content_id = a.content_id AND p.terminal_error IS NOT NULL)))
ORDER BY a.asset_id LIMIT sqlc.arg(limit);

-- name: CountPhotos :one
-- The active photos (legacy: CountPhotoAssetsForIndexing).
-- param repository_id: *string
SELECT COUNT(*) AS total FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountVideos :one
-- The active videos (legacy: CountVideoAssetsForIndexing).
-- param repository_id: *string
SELECT COUNT(*) AS total FROM assets a
WHERE a.type = 'VIDEO' AND a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountPhotosSemantic :one
-- The active photos with a semantic vector (legacy: CountPhotoAssetsWithSemanticEmbedding).
-- param repository_id: *string
SELECT COUNT(*) AS total FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND  EXISTS (SELECT 1 FROM search_embeddings se WHERE se.asset_id = a.asset_id AND se.frame_ts_ms IS NULL)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountPhotosOCR :one
-- The active photos with an OCR result (legacy: CountPhotoAssetsWithOCRResults).
-- param repository_id: *string
SELECT COUNT(*) AS total FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND  EXISTS (SELECT 1 FROM ocr_results o WHERE o.asset_id = a.asset_id)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountPhotosFace :one
-- The active photos with a face result (legacy: CountPhotoAssetsWithFaceResults).
-- param repository_id: *string
SELECT COUNT(*) AS total FROM assets a
WHERE a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND  EXISTS (SELECT 1 FROM face_results f WHERE f.asset_id = a.asset_id)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountVideosFrames :one
-- The active videos with a frame vector (legacy: CountVideoAssetsWithSemanticFrames).
-- param repository_id: *string
SELECT COUNT(*) AS total FROM assets a
WHERE a.type = 'VIDEO' AND a.lifecycle_state = 'active'
  AND  EXISTS (SELECT 1 FROM search_embeddings se WHERE se.asset_id = a.asset_id AND se.frame_ts_ms IS NOT NULL)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountBioPhotos :one
-- The active photos of a bio album (legacy: CountBioAlbumPhotoAssets).
-- param repository_id: *string
SELECT COUNT(DISTINCT a.asset_id) AS total FROM album_assets aa
JOIN albums al ON al.album_id = aa.album_id
JOIN assets a ON a.asset_id = aa.asset_id
WHERE al.album_type = 'bio' AND a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountBioPhotosPredicted :one
-- The active photos of a bio album with a species prediction (legacy: CountBioAlbumPhotoAssetsWithSpeciesPredictions).
-- param repository_id: *string
SELECT COUNT(DISTINCT a.asset_id) AS total FROM album_assets aa
JOIN albums al ON al.album_id = aa.album_id
JOIN assets a ON a.asset_id = aa.asset_id
WHERE al.album_type = 'bio' AND a.type = 'PHOTO' AND a.lifecycle_state = 'active'
  AND EXISTS (SELECT 1 FROM species_predictions sp WHERE sp.asset_id = a.asset_id)
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: CountPendingEnrich :one
-- The active Assets with an enrichment to come, the queued_jobs of every task:
-- not one whose photo or video could not be prepared for it (legacy:
-- countPendingCatalogEnrichment).
SELECT COUNT(*) AS total FROM asset_pipeline_state s
JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
WHERE s.stage = 'enrich' AND s.desired_version > s.applied_version AND s.terminal_error IS NULL
  AND NOT EXISTS (SELECT 1 FROM asset_pipeline_state p
    WHERE p.asset_id = s.asset_id AND p.stage IN ('derivatives', 'transcode') AND p.terminal_error IS NOT NULL);
