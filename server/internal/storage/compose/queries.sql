-- name: RepositoryAssetCount :one
-- Active Assets with a present file in a Repository, whatever their
-- processing state (legacy: recovery.Counts). RepositoryCounts.
-- param repository_id: string
-- column asset_count: int64
SELECT COUNT(DISTINCT entry.asset_id) AS asset_count FROM repository_entries entry
			JOIN assets ON assets.asset_id = entry.asset_id
			WHERE entry.repository_id = ?1 AND entry.state = 'present' AND entry.kind = 'file' AND assets.lifecycle_state = 'active';

-- name: RepositoryEntryCounts :one
-- The missing Assets and the trashed files of a Repository, those held out of
-- automatic expiry included (legacy: recovery.Counts). RepositoryCounts.
-- param repository_id: string
-- column missing: int64
-- column trash: int64
-- column trash_bytes: int64
-- column trash_held: int64
-- column trash_held_bytes: int64
SELECT COUNT(DISTINCT CASE WHEN a.lifecycle_state = 'missing' AND e.state = 'missing' THEN e.asset_id END) AS missing,
				COUNT(CASE WHEN e.state = 'trashed' THEN 1 END) AS trash,
				CAST(COALESCE(SUM(CASE WHEN e.state = 'trashed' THEN e.size ELSE 0 END), 0) AS INTEGER) AS trash_bytes,
				COUNT(CASE WHEN e.state = 'trashed' AND r.trash_hold IS NOT NULL THEN 1 END) AS trash_held,
				CAST(COALESCE(SUM(CASE WHEN e.state = 'trashed' AND r.trash_hold IS NOT NULL THEN e.size ELSE 0 END), 0) AS INTEGER) AS trash_held_bytes
			FROM repository_entries e
			JOIN assets a ON a.asset_id = e.asset_id
			LEFT JOIN trash_retention r ON r.entry_id = e.entry_id
			WHERE e.repository_id = ?1;

-- name: RepositoryRemovalAssets :one
-- The active Assets a Repository holds and their media bytes (legacy:
-- PreviewRepositoryRemoval). RemovalImpact.
-- param repository_id: string
-- column assets: int64
-- column media_bytes: int64
WITH repository_assets AS (
				SELECT occurrence.asset_id, max(occurrence.file_size) AS file_size
				FROM active_asset_occurrences occurrence
				WHERE occurrence.repository_id = ?1
				GROUP BY occurrence.asset_id)
			SELECT count(*) AS assets, coalesce(sum(file_size), 0) AS media_bytes FROM repository_assets;

-- name: RepositoryActiveScans :one
-- The scans of a Repository not yet finished (legacy:
-- PreviewRepositoryRemoval). RemovalImpact.
-- param repository_id: string
-- column active_tasks: int64
SELECT count(*) AS active_tasks FROM repository_scans WHERE repository_id = ?1 AND status IN ('queued','walking','sweeping');

-- name: LocationActiveOperations :one
-- The lifecycle operations that hold a Storage Location: running, or failed
-- with a rollback still owed (legacy: DeleteStorageLocation). DetachLocation.
-- param target_id: string
-- column running: int64
SELECT COUNT(*) AS running FROM storage_operations
			WHERE target_type = 'storage_location' AND target_id = ?1
			  AND (status = 'running' OR (status = 'failed' AND phase = 'rollback_required'));
