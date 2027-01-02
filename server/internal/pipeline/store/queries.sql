-- The static statements of the pipeline store (DESIGN 6.2, amendment 482).
-- Each block is named after the store function that runs it. The one insert of
-- asset_pipeline_state stays in RequestStages, which a confine row names
-- (followers.tsv, amendment 305).

-- name: BindReceiptStage :exec
-- Binds a reprocess, retry or reindex receipt to the generation a request
-- made (RequestStages); any other receipt, or none, binds nothing.
INSERT INTO asset_pipeline_receipt_stages (receipt_id, asset_id, stage, desired_version)
				SELECT r.receipt_id, sqlc.arg(asset_id), sqlc.arg(stage), sqlc.arg(desired_version) FROM catalog_operation_receipts r
				WHERE r.receipt_id = sqlc.arg(receipt_id) AND r.kind IN ('reprocess', 'retry', 'reindex')
				ON CONFLICT (receipt_id, asset_id, stage) DO UPDATE SET desired_version = excluded.desired_version;

-- name: ApplyStage :execrows
-- A success applies the generation it names (Acknowledge, E2).
UPDATE asset_pipeline_state SET applied_version = ?1, terminal_error = NULL, updated_at = ?2
			WHERE asset_id = ?3 AND stage = ?4 AND source_content_id = ?5 AND pipeline_version = ?6 AND desired_version = ?1 AND applied_version < ?1;

-- name: EndStage :execrows
-- A terminal error ends the generation it names (Acknowledge, E4, E5).
UPDATE asset_pipeline_state SET terminal_error = ?1, updated_at = ?2
			WHERE asset_id = ?3 AND stage = ?4 AND source_content_id = ?5 AND pipeline_version = ?6 AND desired_version = ?7 AND applied_version < ?7;

-- name: WaitingReceipts :many
-- The pending reprocess, retry and reindex receipts that wait for a stage of
-- the Asset (settleReceipts).
SELECT DISTINCT r.receipt_id, r.kind FROM catalog_operation_receipts r
		JOIN asset_pipeline_receipt_stages link ON link.receipt_id = r.receipt_id
		WHERE r.state = 'pending' AND r.kind IN ('reprocess', 'retry', 'reindex') AND link.asset_id = ?1
		ORDER BY r.receipt_id;

-- name: ReceiptLinks :many
-- The stages of an Asset that a receipt waits for, as their rows stand (linksOf).
SELECT link.stage, s.terminal_error, s.updated_at
		FROM asset_pipeline_receipt_stages link
		JOIN asset_pipeline_state s ON s.asset_id = link.asset_id AND s.stage = link.stage
		WHERE link.receipt_id = ?1 AND link.asset_id = ?2 ORDER BY link.stage;

-- name: OutstandingLink :many
-- One stage generation of a receipt that is still to come, if any is left
-- (settleReceipts): not one of an Asset that is gone, nor an enrichment whose
-- derivatives or transcode ended without a result, which never come. A rebuild
-- links every Asset of a library and asks at the end of each. Stages asked for
-- together are done in the order of their Assets, so it looks from the other end.
SELECT link.asset_id FROM asset_pipeline_receipt_stages link
		CROSS JOIN asset_pipeline_state s ON s.asset_id = link.asset_id AND s.stage = link.stage
		CROSS JOIN assets a ON a.asset_id = link.asset_id
		WHERE link.receipt_id = ?1 AND s.applied_version < link.desired_version AND a.lifecycle_state = 'active'
		  AND NOT (s.stage = 'enrich' AND EXISTS (SELECT 1 FROM asset_pipeline_state p
			WHERE p.asset_id = s.asset_id AND p.stage IN ('derivatives', 'transcode') AND p.terminal_error IS NOT NULL
			  AND p.source_content_id = s.source_content_id AND p.pipeline_version = s.pipeline_version))
		ORDER BY link.asset_id DESC LIMIT 1;

-- name: RecordFailure :exec
-- The failure row of a generation takes the count and the cooldown (Fail).
INSERT INTO asset_pipeline_failures (asset_id, stage, source_content_id, pipeline_version, desired_version, failure_count, retry_after, failure_code, updated_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9)
		ON CONFLICT (asset_id, stage) DO UPDATE SET source_content_id = excluded.source_content_id, pipeline_version = excluded.pipeline_version,
			desired_version = excluded.desired_version, failure_count = excluded.failure_count, retry_after = excluded.retry_after,
			failure_code = excluded.failure_code, updated_at = excluded.updated_at;

-- name: StageFacts :one
-- A stage row and its failure row (loadFacts).
-- column f_source_content_id: *string
-- column f_pipeline_version: *string
-- column f_desired_version: *int64
-- column f_failure_count: *int64
-- column f_retry_after: db.Time
-- column f_failure_code: *string
SELECT s.asset_id, s.stage, s.source_content_id, s.pipeline_version, s.desired_version, s.applied_version, s.priority, s.terminal_error, s.updated_at,
	f.source_content_id AS f_source_content_id, f.pipeline_version AS f_pipeline_version, f.desired_version AS f_desired_version, f.failure_count AS f_failure_count, f.retry_after AS f_retry_after, f.failure_code AS f_failure_code FROM asset_pipeline_state s
	LEFT JOIN asset_pipeline_failures f ON f.asset_id = s.asset_id AND f.stage = s.stage WHERE s.asset_id = ?1 AND s.stage = ?2;

-- name: AssetStages :many
-- Every stage row of an Asset with its failure row, in stage order (loadAll).
-- column f_source_content_id: *string
-- column f_pipeline_version: *string
-- column f_desired_version: *int64
-- column f_failure_count: *int64
-- column f_retry_after: db.Time
-- column f_failure_code: *string
SELECT s.asset_id, s.stage, s.source_content_id, s.pipeline_version, s.desired_version, s.applied_version, s.priority, s.terminal_error, s.updated_at,
	f.source_content_id AS f_source_content_id, f.pipeline_version AS f_pipeline_version, f.desired_version AS f_desired_version, f.failure_count AS f_failure_count, f.retry_after AS f_retry_after, f.failure_code AS f_failure_code FROM asset_pipeline_state s
	LEFT JOIN asset_pipeline_failures f ON f.asset_id = s.asset_id AND f.stage = s.stage WHERE s.asset_id = ?1 ORDER BY s.stage;

-- name: StageAsset :one
-- What an execution reads of the Asset of a stage (loadAsset).
SELECT type, lifecycle_state, content_id FROM assets WHERE asset_id = ?1;

-- name: NextRetry :one
-- The earliest end of a cooldown still running on a pending stage of an
-- active Asset (Stages.Due).
-- column next_retry: db.Time
SELECT MIN(f.retry_after) AS next_retry FROM asset_pipeline_state s
			JOIN asset_pipeline_failures f ON f.asset_id = s.asset_id AND f.stage = s.stage AND f.source_content_id = s.source_content_id
				AND f.pipeline_version = s.pipeline_version AND f.desired_version = s.desired_version
			JOIN assets a ON a.asset_id = s.asset_id AND a.content_id = s.source_content_id AND a.lifecycle_state = 'active'
			WHERE s.desired_version > s.applied_version AND s.terminal_error IS NULL AND f.retry_after > ?1;

-- name: DueCandidates :many
-- One page of the stages the prefilter lets through, with the facts of their
-- Asset (dueCandidates), less the enrichments that wait for a Lumi node. The
-- cooldown test is `0 = EXISTS`, the old `NOT EXISTS` (EXISTS is 0 or 1, never
-- NULL): sqlc v1.30.0 drops a parameter that only a NOT EXISTS holds, which the
-- generator refuses (amendment 498). Many enrichments may wait, so it goes from
-- the pending rows to their Assets, statistics or not, and the filter's
-- subqueries, which name the Asset, run after the hold.
-- param hold_photos: bool
-- param hold_videos: bool
-- column f_source_content_id: *string
-- column f_pipeline_version: *string
-- column f_desired_version: *int64
-- column f_failure_count: *int64
-- column f_retry_after: db.Time
-- column f_failure_code: *string
-- column present: bool
SELECT s.asset_id, s.stage, s.source_content_id, s.pipeline_version, s.desired_version, s.applied_version, s.priority, s.terminal_error, s.updated_at,
	f.source_content_id AS f_source_content_id, f.pipeline_version AS f_pipeline_version, f.desired_version AS f_desired_version, f.failure_count AS f_failure_count, f.retry_after AS f_retry_after, f.failure_code AS f_failure_code, a.type, a.lifecycle_state, a.content_id, EXISTS (SELECT 1 FROM repository_entries e WHERE e.asset_id = s.asset_id AND e.kind = 'file' AND e.state = 'present') AS present
		FROM asset_pipeline_state s INDEXED BY idx_asset_pipeline_pending
		CROSS JOIN assets a ON a.asset_id = s.asset_id AND a.content_id = s.source_content_id AND a.lifecycle_state = 'active'
		LEFT JOIN asset_pipeline_failures f ON f.asset_id = s.asset_id AND f.stage = s.stage
		WHERE s.desired_version > s.applied_version AND s.terminal_error IS NULL
		  AND (s.stage <> 'enrich' OR a.type <> 'PHOTO' OR sqlc.arg(hold_photos) = 0)
		  AND (s.stage <> 'enrich' OR a.type <> 'VIDEO' OR sqlc.arg(hold_videos) = 0)
		  AND EXISTS (SELECT 1 FROM repository_entries e WHERE e.asset_id = a.asset_id AND e.kind = 'file' AND e.state = 'present')
		  AND 0 = EXISTS (SELECT 1 FROM asset_pipeline_failures f
			WHERE f.asset_id = a.asset_id AND f.stage = s.stage AND f.source_content_id = s.source_content_id
			  AND f.pipeline_version = s.pipeline_version AND f.desired_version = s.desired_version AND f.retry_after > sqlc.arg(retry_after))
		ORDER BY CASE WHEN s.stage = 'analyze' AND s.applied_version = 0 THEN 0 ELSE 1 END, s.priority, s.updated_at, s.asset_id, s.stage
		LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: PutThumbnail :exec
-- The artifact of an Asset at a size, replacing the one it had (Thumbnails.Put).
INSERT INTO thumbnails (asset_id, size, artifact_fence, artifact_version, artifact_name, mime_type, repository_id, created_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
		ON CONFLICT (asset_id, size) DO UPDATE SET artifact_fence = excluded.artifact_fence, artifact_version = excluded.artifact_version,
			artifact_name = excluded.artifact_name, mime_type = excluded.mime_type, repository_id = excluded.repository_id,
			created_at = excluded.created_at;

-- name: Thumbnail :one
-- The artifact of an Asset at a size (Thumbnails.Get).
SELECT asset_id, size, artifact_fence, artifact_version, artifact_name, mime_type, repository_id FROM thumbnails WHERE asset_id = ?1 AND size = ?2;

-- name: AssetThumbnails :many
-- The artifacts of an Asset, in size order (Thumbnails.ForAsset).
SELECT asset_id, size, artifact_fence, artifact_version, artifact_name, mime_type, repository_id FROM thumbnails WHERE asset_id = ?1 ORDER BY size;

-- name: RequestStackDetection :exec
-- A Repository's stack detection is owed; a second request keeps the first.
INSERT INTO pipeline_stack_requests (repository_id, requested_at) VALUES (?1, ?2)
		ON CONFLICT (repository_id) DO NOTHING;

-- name: StackRequests :many
-- The Repositories whose detection is owed, by id.
SELECT repository_id FROM pipeline_stack_requests ORDER BY repository_id;

-- name: ClearStackRequest :exec
-- Removes a Repository's request.
DELETE FROM pipeline_stack_requests WHERE repository_id = ?1;
