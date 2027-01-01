-- name: ScopedAsset :one
-- The Asset the scope sees (locate): an owner of NULL is every owner (the
-- Everyone and System scopes), and any_state 1 reads an Asset in any lifecycle
-- state, 0 an active one only.
-- param asset_id: string
-- param owner_id: *int64
-- param any_state: int64
SELECT owner_id, content_id, type FROM assets
	WHERE asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id))
	  AND (sqlc.arg(any_state) = 1 OR lifecycle_state = 'active');

-- name: PresentFiles :many
-- The present file entries of an Asset, in the order media I/O prefers:
-- repository, then path (Facts.Places; legacy:
-- ListPresentRepositoryEntriesForAsset).
-- param asset_id: string
SELECT entry_id, repository_id, path FROM repository_entries
	WHERE asset_id = sqlc.arg(asset_id) AND state = 'present' AND kind = 'file' ORDER BY repository_id, path;

-- name: AssetDetail :one
-- An Asset the scope sees, in any lifecycle state, with its content's hash and
-- size (Detail.Of; legacy: GetAssetWithRelations). An owner of NULL is every
-- owner.
-- param asset_id: string
-- param owner_id: *int64
SELECT a.asset_id, a.owner_id, a.content_id, a.type, a.original_filename, a.mime_type, a.width, a.height,
		a.duration, a.upload_time, a.taken_time, a.capture_offset_minutes, a.lifecycle_state, a.specific_metadata,
		a.rating, a.liked, a.status, a.gps_latitude, a.gps_longitude, a.colors, c.full_hash, c.file_size
	FROM assets a JOIN content_objects c ON c.content_id = a.content_id
	WHERE a.asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: AssetPlacement :one
-- Where the user finds the Asset's file: the entry media I/O would open, in
-- Facts.Places' order, else one that is missing or in the Trash (Detail.Of).
-- param asset_id: string
SELECT r.repo_id, r.name, r.role, e.path FROM repository_entries e JOIN repositories r ON r.repo_id = e.repository_id
	WHERE e.asset_id = sqlc.arg(asset_id) AND e.kind = 'file'
	ORDER BY e.state <> 'present', e.repository_id, e.path LIMIT 1;

-- name: AssetThumbnails :many
-- The stored thumbnails of an Asset, small, medium, large; a size of no rank
-- (the waveform) sorts first, as the old CASE left it (NULL).
-- param asset_id: string
SELECT thumbnail_id, size, mime_type FROM thumbnails WHERE asset_id = sqlc.arg(asset_id)
	ORDER BY CASE size WHEN 'small' THEN 1 WHEN 'medium' THEN 2 WHEN 'large' THEN 3 END, thumbnail_id;

-- name: AssetTagList :many
-- The tags on an Asset with their confidence and source, by name.
-- param asset_id: string
SELECT tg.tag_id, tg.tag_name, at.confidence, at.source
	FROM asset_tags at JOIN tags tg ON at.tag_id = tg.tag_id
	WHERE at.asset_id = sqlc.arg(asset_id) ORDER BY tg.tag_name, tg.tag_id;

-- name: AssetPredictions :many
-- The species predictions of an Asset, the best first.
-- param asset_id: string
SELECT label, score FROM species_predictions WHERE asset_id = sqlc.arg(asset_id) ORDER BY score DESC, label;

-- name: OcrResult :one
-- The OCR result of an Asset.
-- param asset_id: string
SELECT model_id, total_count, processing_time_ms, created_at, updated_at FROM ocr_results WHERE asset_id = sqlc.arg(asset_id);

-- name: OcrItems :many
-- The recognized text items of an Asset, in the id order. The bounding box is
-- read as its stored text.
-- param asset_id: string
-- column bounding_box: string
SELECT id, text_content, confidence, bounding_box, text_length, area_pixels FROM ocr_text_items
	WHERE asset_id = sqlc.arg(asset_id) ORDER BY id ASC;

-- name: FaceResult :one
-- The face result of an Asset.
-- param asset_id: string
SELECT model_id, total_faces, processing_time_ms, created_at, updated_at FROM face_results WHERE asset_id = sqlc.arg(asset_id);

-- name: FaceItems :many
-- The detected faces of an Asset with their cluster, if any: the primary face
-- first, then by confidence. The bounding box is read as its stored text.
-- param asset_id: string
-- column bounding_box: string
-- column cluster_id: *int64
-- column cluster_name: *string
SELECT fi.id, fi.face_id, fi.bounding_box, fi.confidence, fi.age_group, fi.gender, fi.ethnicity, fi.expression,
		fi.is_primary, fcm.cluster_id, fc.cluster_name
	FROM face_items fi
	LEFT JOIN face_cluster_members fcm ON fi.id = fcm.face_id
	LEFT JOIN face_clusters fc ON fcm.cluster_id = fc.cluster_id
	WHERE fi.asset_id = sqlc.arg(asset_id) ORDER BY fi.is_primary DESC, fi.confidence DESC, fi.id;

-- name: OwnerTagVocabulary :many
-- The tag definitions on at least one of the owner's Assets, whatever its
-- lifecycle state, whose name contains the pattern (NULL lists every one), by
-- name, at most limit (Tags.Vocabulary in owner.Of; amendment 567). The
-- columns, the pattern, the order and the limit are asset/store's SearchTags.
-- param owner_id: int64
-- param pattern: *string
-- param limit: int64
SELECT tag_id, tag_name, category, is_ai_generated FROM tags
	WHERE (sqlc.arg(pattern) IS NULL OR tag_name LIKE '%' || sqlc.arg(pattern) || '%')
	  AND EXISTS (SELECT 1 FROM asset_tags at JOIN assets a ON a.asset_id = at.asset_id
		WHERE at.tag_id = tags.tag_id AND a.owner_id = sqlc.arg(owner_id))
	ORDER BY tag_name ASC LIMIT sqlc.arg(limit);
