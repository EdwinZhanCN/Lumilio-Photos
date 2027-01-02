-- The static statements of the processing monitor (DESIGN 6.2, amendment 482).
-- Each block is named after the store function that runs it. The unit owns no
-- table: every statement reads the tables of the units it is built after. The
-- item lists stay hand-written in items.go: their sources are wrapped in a page
-- at run time (migration/sqlc-exempt.tsv, itemSources).

-- name: AssetStageCounts :many
-- Per asset stage, the pending rows with no terminal error, the rows that hold
-- one, the pending rows still inside their cooldown at now, and when the
-- longest-waiting pending row last moved (Facts; legacy: summary.go
-- catalogCounts). Terminal rows stay behind their desired version, so pending
-- and failed both come from the pending partial index.
-- param now: db.Time
-- column pending: int64
-- column failed: int64
-- column retrying: int64
-- column oldest: db.Time
SELECT s.stage,
  COALESCE(SUM(s.terminal_error IS NULL), 0) AS pending,
  COALESCE(SUM(s.terminal_error IS NOT NULL), 0) AS failed,
  COALESCE(SUM(s.terminal_error IS NULL AND f.retry_after > sqlc.arg(now)), 0) AS retrying,
  MIN(CASE WHEN s.terminal_error IS NULL THEN s.updated_at END) AS oldest
FROM asset_pipeline_state s
JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
LEFT JOIN asset_pipeline_failures f ON f.asset_id = s.asset_id AND f.stage = s.stage
  AND f.source_content_id = s.source_content_id AND f.pipeline_version = s.pipeline_version
  AND f.desired_version = s.desired_version
WHERE s.desired_version > s.applied_version
GROUP BY s.stage;

-- name: AssetStageSources :many
-- Per asset stage, the Assets that wait by the kind of the receipt that
-- requested them (Facts; legacy: summary.go catalogCounts sources).
-- column assets: int64
SELECT s.stage, r.kind, COUNT(DISTINCT s.asset_id) AS assets
FROM asset_pipeline_state s
JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
JOIN asset_pipeline_receipt_stages rs ON rs.asset_id = s.asset_id AND rs.stage = s.stage AND rs.desired_version = s.desired_version
JOIN catalog_operation_receipts r ON r.receipt_id = rs.receipt_id
WHERE s.desired_version > s.applied_version AND s.terminal_error IS NULL
GROUP BY s.stage, r.kind;

-- name: AwaitingNode :one
-- The Assets that only wait for a Lumi node: the pending enrichments of the
-- kinds that are held, with no other stage left to do; of one owner, or of
-- everyone for owner 0 (AwaitingNode).
-- param owner_id: int64
-- param hold_photos: bool
-- param hold_videos: bool
SELECT COUNT(*) AS total
FROM asset_pipeline_state s
JOIN assets a ON a.asset_id = s.asset_id AND a.content_id = s.source_content_id AND a.lifecycle_state = 'active'
WHERE s.stage = 'enrich' AND s.desired_version > s.applied_version AND s.terminal_error IS NULL
  AND ((a.type = 'PHOTO' AND sqlc.arg(hold_photos) = 1) OR (a.type = 'VIDEO' AND sqlc.arg(hold_videos) = 1))
  AND (sqlc.arg(owner_id) = 0 OR a.owner_id = sqlc.arg(owner_id))
  AND NOT EXISTS (SELECT 1 FROM asset_pipeline_state o WHERE o.asset_id = s.asset_id AND o.stage <> 'enrich' AND o.desired_version > o.applied_version);

-- name: ImportCounts :one
-- The pending ingest receipts, the failed ones newer than the failure window's
-- cutoff, and when the oldest pending one was created (Facts; legacy:
-- summary.go catalogCounts import).
-- param cutoff: db.Time
-- column pending: int64
-- column failed: int64
-- column oldest: db.Time
SELECT COALESCE(SUM(state = 'pending'), 0) AS pending,
  COALESCE(SUM(state = 'failed' AND updated_at > sqlc.arg(cutoff)), 0) AS failed,
  MIN(CASE WHEN state = 'pending' THEN created_at END) AS oldest
FROM catalog_operation_receipts WHERE kind = 'ingest';

-- name: ScanCounts :one
-- The Repositories with a scan queued or running, those whose latest finished
-- scan failed and none is pending, and since when the oldest has waited
-- (Facts; legacy: summary.go catalogCounts scan).
-- column pending: int64
-- column failed: int64
-- column oldest: db.Time
SELECT COALESCE(SUM(pending), 0) AS pending,
  COALESCE(SUM(terminal_error IS NOT NULL AND NOT pending), 0) AS failed,
  MIN(pending_since) AS oldest
FROM repository_scan_state;

-- name: EventCounts :one
-- The Event projection owners behind their source and holding no terminal
-- error, those holding one, and when the oldest pending one last moved (Facts;
-- legacy: summary.go catalogCounts events).
-- column pending: int64
-- column failed: int64
-- column oldest: db.Time
SELECT COALESCE(SUM(source_revision > applied_revision AND terminal_error IS NULL), 0) AS pending,
  COALESCE(SUM(terminal_error IS NOT NULL), 0) AS failed,
  MIN(CASE WHEN source_revision > applied_revision AND terminal_error IS NULL THEN updated_at END) AS oldest
FROM event_projection_pipeline_state;

-- name: PlaceCounts :one
-- The location scopes behind their source and the resolution row behind its
-- version, holding no terminal error; the rows holding one; and when the oldest
-- pending one last moved (Facts; legacy: summary.go catalogCounts places).
-- column pending: int64
-- column failed: int64
-- column oldest: db.Time
WITH work AS (
  SELECT source_revision > published_revision AS pending, terminal_error, updated_at FROM location_projection_state
  UNION ALL
  SELECT projection_version > applied_revision AS pending, terminal_error, updated_at FROM location_resolution_pipeline_state
)
SELECT COALESCE(SUM(pending AND terminal_error IS NULL), 0) AS pending,
  COALESCE(SUM(terminal_error IS NOT NULL), 0) AS failed,
  MIN(CASE WHEN pending AND terminal_error IS NULL THEN updated_at END) AS oldest
FROM work;

-- name: TextSearchCounts :one
-- The OCR projection rows behind their version and holding no terminal error,
-- those holding one, and when the oldest pending one last moved (Facts; legacy:
-- summary.go catalogCounts text_search).
-- column pending: int64
-- column failed: int64
-- column oldest: db.Time
SELECT COALESCE(SUM(projection_version > applied_revision AND terminal_error IS NULL), 0) AS pending,
  COALESCE(SUM(terminal_error IS NOT NULL), 0) AS failed,
  MIN(CASE WHEN projection_version > applied_revision AND terminal_error IS NULL THEN updated_at END) AS oldest
FROM ocr_projection_pipeline_state;

-- name: BackupCounts :one
-- Of the latest backup receipt of each subject, the pending ones, the failed
-- ones, and when the oldest pending one was created (Facts; legacy: summary.go
-- catalogCounts backup).
-- column pending: int64
-- column failed: int64
-- column oldest: db.Time
WITH latest AS (
  SELECT state, created_at, ROW_NUMBER() OVER (PARTITION BY subject_id ORDER BY created_at DESC, receipt_id DESC) AS position
  FROM catalog_operation_receipts WHERE kind = 'backup'
)
SELECT COALESCE(SUM(state = 'pending'), 0) AS pending,
  COALESCE(SUM(state = 'failed'), 0) AS failed,
  MIN(CASE WHEN state = 'pending' THEN created_at END) AS oldest
FROM latest WHERE position = 1;

-- name: MediaOverview :one
-- The active Assets, those with a stage pending and none failed, and those with
-- a failed stage (Facts; legacy: summary.go Reader.Summary media overview).
-- column total: int64
-- column in_progress: int64
-- column failed: int64
WITH asset_work AS (
  SELECT s.asset_id, MAX(s.terminal_error IS NOT NULL) AS failed
  FROM asset_pipeline_state s
  JOIN assets a ON a.asset_id = s.asset_id
  WHERE s.desired_version > s.applied_version AND a.lifecycle_state = 'active'
  GROUP BY s.asset_id
)
SELECT (SELECT COUNT(*) FROM assets WHERE lifecycle_state = 'active') AS total,
  COALESCE(SUM(asset_work.failed = 0), 0) AS in_progress,
  COALESCE(SUM(asset_work.failed = 1), 0) AS failed
FROM asset_work;

-- name: OwnerOverview :one
-- MediaOverview for one owner's Assets (Of). Every client asks every few
-- seconds, so it reads only the rows with work left, statistics or not.
-- column in_progress: int64
-- column failed: int64
WITH asset_work AS (
  SELECT s.asset_id, MAX(s.terminal_error IS NOT NULL) AS failed
  FROM asset_pipeline_state s INDEXED BY idx_asset_pipeline_pending
  CROSS JOIN assets a ON a.asset_id = s.asset_id
  WHERE s.desired_version > s.applied_version AND a.lifecycle_state = 'active' AND a.owner_id = sqlc.arg(owner_id)
  GROUP BY s.asset_id
)
SELECT COALESCE(SUM(asset_work.failed = 0), 0) AS in_progress,
  COALESCE(SUM(asset_work.failed = 1), 0) AS failed
FROM asset_work;

-- name: DoneCounts :many
-- Per asset stage, the rows of active Assets applied at their desired
-- generation (Done; legacy: summary.go doneCounts).
-- column done: int64
SELECT s.stage, COUNT(*) AS done FROM asset_pipeline_state s
JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
WHERE s.desired_version = s.applied_version AND s.terminal_error IS NULL
GROUP BY s.stage;

-- name: RetryTargets :many
-- At most batch active Assets whose stage holds a terminal error, oldest first,
-- with the content each is requested on (Retry; legacy: retry.go
-- retryAssetStage).
-- param batch: int64
SELECT s.asset_id, a.content_id FROM asset_pipeline_state s
JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
WHERE s.stage = sqlc.arg(stage) AND s.terminal_error IS NOT NULL
ORDER BY s.updated_at, s.asset_id LIMIT sqlc.arg(batch);

-- name: RetryRemaining :one
-- The active Assets whose stage still holds a terminal error, counted after the
-- requests in the same transaction (Retry; legacy: retry.go retryAssetStage).
-- column remaining: int64
SELECT COUNT(*) AS remaining FROM asset_pipeline_state s
JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
WHERE s.stage = sqlc.arg(stage) AND s.terminal_error IS NOT NULL;
