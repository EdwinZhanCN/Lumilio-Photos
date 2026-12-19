-- The static statements of the search store (DESIGN 6.2, amendment 482).
-- Each block is named after the store function that runs it.

-- name: PassRow :one
-- The one row of ocr-projection-pass (loadPass).
SELECT source_revision, projection_version, applied_revision, terminal_error FROM ocr_projection_pipeline_state WHERE scope = 'all';

-- name: OutboxHasRows :one
-- Whether the OCR index outbox holds a row (OCRPass.Open).
SELECT EXISTS (SELECT 1 FROM ocr_index_outbox) AS has_rows;

-- name: OpenPass :exec
-- Event E1: the first pass, or the next one once the last completed
-- (OCRPass.Open; legacy: scheduler.go:149-155).
INSERT INTO ocr_projection_pipeline_state (scope, source_revision, projection_version, applied_revision, updated_at)
	VALUES ('all', 1, 1, 0, ?1)
	ON CONFLICT (scope) DO UPDATE SET
		source_revision = ocr_projection_pipeline_state.projection_version + 1,
		projection_version = ocr_projection_pipeline_state.projection_version + 1,
		updated_at = excluded.updated_at
	WHERE ocr_projection_pipeline_state.applied_revision >= ocr_projection_pipeline_state.projection_version;

-- name: AdvancePass :execrows
-- Event E3: the pass completes, fenced on its revision and version
-- (OCRPass.Commit; legacy: catalog_handlers.go:547).
UPDATE ocr_projection_pipeline_state SET applied_revision = projection_version, terminal_error = NULL, updated_at = ?1
	WHERE scope = 'all' AND source_revision = ?2 AND projection_version = ?3 AND applied_revision < projection_version;

-- name: FailPass :exec
-- Event E6: the terminal error of the pass, fenced on the delivery's
-- revision and version (OCRPass.Fail; legacy: catalog_handlers.go:420).
UPDATE ocr_projection_pipeline_state SET terminal_error = ?1, updated_at = ?2
	WHERE scope = 'all' AND source_revision = ?3 AND projection_version = ?4 AND applied_revision < projection_version;

-- name: RetryPass :execrows
-- Event E7: the administrator's retry clears the terminal error (OCRPass.Retry;
-- legacy: retry.go:208-215).
UPDATE ocr_projection_pipeline_state SET terminal_error = NULL, updated_at = ?1 WHERE scope = 'all' AND terminal_error IS NOT NULL;

-- name: ReindexRow :one
-- The request of a receipt (loadReindex).
SELECT receipt_id, repository_id, tasks, page_limit, cursor, missing_only, reset_semantic, priority, requested_revision, applied_revision
	FROM asset_reindex_requests WHERE receipt_id = ?1;

-- name: InsertReindex :exec
-- Event E1: the request row beside its receipt (Reindex.Request).
INSERT INTO asset_reindex_requests (receipt_id, repository_id, tasks, page_limit, missing_only, reset_semantic, priority, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8);

-- name: AdvanceReindex :execrows
-- An applied page that has a next: the cursor and the requested revision
-- move on, fenced on the claimed revision (Reindex.Apply; legacy:
-- AdvanceReindexTx, catalog.go:228).
UPDATE asset_reindex_requests SET cursor = sqlc.arg(cursor), requested_revision = sqlc.arg(next_revision), updated_at = sqlc.arg(updated_at)
	WHERE receipt_id = sqlc.arg(receipt_id) AND requested_revision = sqlc.arg(revision) AND applied_revision < sqlc.arg(revision);

-- name: FinishReindex :execrows
-- The last page: the applied revision becomes the requested one (Reindex.Apply;
-- legacy: FinishReindexTx, catalog.go:244).
UPDATE asset_reindex_requests SET applied_revision = requested_revision, updated_at = ?1
	WHERE receipt_id = ?2 AND requested_revision = ?3 AND applied_revision < requested_revision;

-- name: PendingReindex :one
-- The requests that have a page to do (Reindex.Pending).
SELECT count(*) AS pending FROM asset_reindex_requests WHERE requested_revision > applied_revision;

-- name: PendingReindexReceipts :many
-- The pending receipts whose request has a page to do, oldest first
-- (Reindex.Derive; legacy: scheduler.go:395).
SELECT r.receipt_id FROM catalog_operation_receipts r
	JOIN asset_reindex_requests q ON q.receipt_id = r.receipt_id
	WHERE r.state = 'pending' AND q.requested_revision > q.applied_revision
	ORDER BY r.updated_at, r.receipt_id LIMIT ?1;

-- name: DeleteOCRResult :exec
-- The old OCR result of an Asset goes, its items with it (OCRResults.Apply).
DELETE FROM ocr_results WHERE asset_id = ?1;

-- name: InsertOCRResult :exec
-- The new OCR result of an Asset (OCRResults.Apply).
INSERT INTO ocr_results (asset_id, model_id, total_count, processing_time_ms, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?5);

-- name: InsertOCRTextItem :exec
-- One text region, in recognition order (OCRResults.Apply).
-- param area_pixels: float64
INSERT INTO ocr_text_items (asset_id, text_content, confidence, bounding_box, text_length, area_pixels, created_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7);

-- name: OCRResultOf :one
-- The OCR result of an Asset the scope sees (OCRResults.Get).
-- param owner_id: *int64
SELECT r.model_id, r.processing_time_ms FROM ocr_results r
	JOIN assets a ON a.asset_id = r.asset_id
	WHERE r.asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: OCRTextItems :many
-- The text regions of an Asset in recognition order (OCRResults.Get).
SELECT text_content, confidence, bounding_box, text_length, area_pixels FROM ocr_text_items WHERE asset_id = ?1 ORDER BY id;

-- name: OutboxRevisions :one
-- The metadata and the outbox revision of an Asset, NULL for none
-- (loadOutbox). The asset_id of each subquery is qualified: sqlc v1.30.0
-- reads the two as ambiguous.
-- column metadata_revision: *int64
-- column outbox_revision: *int64
SELECT
	(SELECT revision FROM ocr_index_metadata WHERE ocr_index_metadata.asset_id = ?1) AS metadata_revision,
	(SELECT revision FROM ocr_index_outbox WHERE ocr_index_outbox.asset_id = ?1) AS outbox_revision;

-- name: BumpOCRMetadata :exec
-- Event E1: the revision of an Asset's OCR document moves on
-- (OCROutbox.Saved; legacy: BumpOCRIndexRevision).
INSERT INTO ocr_index_metadata (asset_id, revision, updated_at) VALUES (?1, 1, ?2)
	ON CONFLICT (asset_id) DO UPDATE SET revision = ocr_index_metadata.revision + 1, updated_at = excluded.updated_at;

-- name: UpsertOCROutbox :exec
-- Event E1: the outbox row at the new revision (OCROutbox.Saved; legacy:
-- UpsertOCRIndexOutbox).
INSERT INTO ocr_index_outbox (asset_id, revision, updated_at) VALUES (?1, ?2, ?3)
	ON CONFLICT (asset_id) DO UPDATE SET revision = excluded.revision, updated_at = excluded.updated_at;

-- name: OutboxBatch :many
-- One page of the outbox, oldest first (OCROutbox.Batch).
SELECT asset_id, revision FROM ocr_index_outbox ORDER BY updated_at, asset_id LIMIT ?1;

-- name: OutboxCount :one
-- The rows the outbox holds (OCROutbox.Count).
SELECT count(*) AS total FROM ocr_index_outbox;

-- name: AcknowledgeOutbox :execrows
-- Event E3: an entry's row goes only while it holds the entry's revision
-- (OCROutbox.Acknowledge; legacy: catalog_handlers.go:540).
DELETE FROM ocr_index_outbox WHERE asset_id = ?1 AND revision = ?2;

-- name: ClearRebuiltOutbox :execrows
-- Event E4: the rows at or below the revision the rebuild read
-- (OCROutbox.Rebuilt; QUESTIONS E155).
DELETE FROM ocr_index_outbox WHERE asset_id = ?1 AND revision <= ?2;

-- name: VectorIndexRow :one
-- The one row of semantic-vector-index (loadVector).
SELECT mode, row_count, trained_row_count, rebuild_pending FROM semantic_vector_index_state WHERE id = 1;

-- name: WriteVectorIndex :exec
-- A policy step of the size policy (writeMaintenance).
UPDATE semantic_vector_index_state SET mode = ?1, trained_row_count = ?2, rebuild_pending = ?3, config = ?4, updated_at = ?5 WHERE id = 1;

-- name: SearchEmbeddingCount :one
-- The vectors of the search index (VectorIndex.Reconcile, Embeddings.Count).
SELECT count(*) AS total FROM search_embeddings;

-- name: RepairVectorIndex :exec
-- Event E3's repair of a count mismatch (VectorIndex.Reconcile; legacy:
-- index.go:88-101).
UPDATE semantic_vector_index_state SET row_count = ?1, rebuild_pending = 1, updated_at = ?2 WHERE id = 1;

-- name: UpsertSpace :exec
-- The space of a type, model and size (ensureSpace).
INSERT INTO embedding_spaces (embedding_type, model_id, dimensions, distance_metric, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?5)
	ON CONFLICT (embedding_type, model_id, dimensions, distance_metric) DO UPDATE SET updated_at = excluded.updated_at;

-- name: SpaceOf :one
-- The space of a type, model and size after its upsert (ensureSpace).
SELECT id, embedding_type, model_id, dimensions, is_default_search FROM embedding_spaces
	WHERE embedding_type = ?1 AND model_id = ?2 AND dimensions = ?3 AND distance_metric = ?4;

-- name: PromoteSpace :execrows
-- The space becomes the default of its type when the type has none
-- (promoteOrUseDefault; legacy: promoteOrUseDefaultSpace).
UPDATE embedding_spaces SET search_enabled = 1, is_default_search = 1, updated_at = ?3
	WHERE id = ?1 AND embedding_type = ?2
	  AND NOT EXISTS (SELECT 1 FROM embedding_spaces existing WHERE existing.embedding_type = ?2 AND existing.is_default_search = 1);

-- name: DefaultSpace :one
-- The default search space of a type (promoteOrUseDefault, Embeddings.Default).
SELECT id, embedding_type, model_id, dimensions FROM embedding_spaces WHERE embedding_type = ?1 AND is_default_search = 1 LIMIT 1;

-- name: ClearSearchEmbeddings :exec
-- Every search vector of an Asset (Embeddings.Put, Embeddings.PutFrames).
DELETE FROM search_embeddings WHERE asset_id = ?1;

-- name: InsertSearchEmbedding :exec
-- The one search vector of a photo (Embeddings.Put).
INSERT INTO search_embeddings (asset_id, space_id, frame_ts_ms, vector, model_id, created_at) VALUES (?1, ?2, NULL, ?3, ?4, ?5);

-- name: InsertFrameEmbedding :exec
-- One frame's search vector of a video (Embeddings.PutFrames).
-- param frame_ts_ms: int64
INSERT INTO search_embeddings (asset_id, space_id, frame_ts_ms, vector, model_id, created_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6);

-- name: UpsertEmbedding :exec
-- A vector of any other type, one per Asset, type and model (Embeddings.Put).
INSERT INTO embeddings (asset_id, embedding_type, embedding_model, embedding_dimensions, space_id, vector, is_primary, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8)
	ON CONFLICT (asset_id, embedding_type, embedding_model) DO UPDATE SET
		space_id = excluded.space_id, vector = excluded.vector, embedding_dimensions = excluded.embedding_dimensions,
		is_primary = excluded.is_primary, updated_at = excluded.updated_at;

-- name: UpsertScore :exec
-- An aesthetic score (Embeddings.PutScore).
INSERT INTO asset_quality_scores (asset_id, score, model_version, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?4)
	ON CONFLICT (asset_id) DO UPDATE SET score = excluded.score, model_version = excluded.model_version, updated_at = excluded.updated_at;

-- name: DeleteAllSearchEmbeddings :exec
-- Every search vector, row by row so the count follows (Embeddings.Reset).
DELETE FROM search_embeddings;

-- name: ClearDefaultSpace :exec
-- The type has no default space (Embeddings.Reset).
UPDATE embedding_spaces SET is_default_search = 0, updated_at = ?2 WHERE embedding_type = ?1 AND is_default_search = 1;

-- name: QueryEmbedding :one
-- The vector an Asset the scope sees is searched by: the photo's row, else
-- the earliest frame (Embeddings.Query; legacy: GetSearchQueryEmbedding).
-- param owner_id: *int64
SELECT e.space_id, e.model_id, e.vector FROM search_embeddings e
	JOIN assets a ON a.asset_id = e.asset_id
	WHERE e.asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	ORDER BY CASE WHEN e.frame_ts_ms IS NULL THEN 0 ELSE 1 END, e.frame_ts_ms ASC LIMIT 1;

-- name: DocumentsAfter :many
-- The index documents of up to batch Assets with an OCR result after an id
-- (OCRResults.DocumentsAfter; legacy: GetOCRDocumentsForRebuild). The page's
-- ocr_results is aliased and its columns qualified: sqlc v1.30.0 reads them
-- as ambiguous with the outer r's (same rows).
-- param owner_id: *int64
-- column repository_id: string
SELECT a.asset_id, a.owner_id, COALESCE((SELECT MIN(occ.repository_id) FROM active_asset_occurrences occ WHERE occ.asset_id = a.asset_id), '') AS repository_id,
		a.type, a.lifecycle_state, m.revision, ti.text_content
	FROM ocr_results r
	JOIN assets a ON a.asset_id = r.asset_id
	JOIN ocr_index_metadata m ON m.asset_id = r.asset_id
	LEFT JOIN ocr_text_items ti ON ti.asset_id = r.asset_id
	WHERE r.asset_id IN (SELECT page.asset_id FROM ocr_results page WHERE page.asset_id > sqlc.arg(after) ORDER BY page.asset_id LIMIT sqlc.arg(batch)) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	ORDER BY a.asset_id, ti.id;
