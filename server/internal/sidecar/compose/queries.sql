-- name: EarliestDeferred :one
-- The earliest future instant at which a deferred Asset or removal becomes
-- due (Drain.Plan; legacy: GetEarliestDeferredWorkDue).
-- column next_due: db.Time
SELECT MIN(due) AS next_due FROM (
				SELECT o.retry_after AS due FROM asset_sidecar_outbox o WHERE o.applied_revision < o.revision AND o.retry_after > sqlc.arg(now)
				UNION ALL
				SELECT r.retry_after FROM asset_sidecar_removals r WHERE r.retry_after > sqlc.arg(now));

-- name: StudioAsset :one
-- An active Asset and its content identity, as the scope sees it (owner_id
-- NULL: every owner). Studio.Locate.
-- param owner_id: *int64
SELECT a.original_filename, a.mime_type, a.width, a.height, c.full_hash, c.file_size
			FROM assets a JOIN content_objects c ON c.content_id = a.content_id
			WHERE a.asset_id = sqlc.arg(asset_id) AND a.lifecycle_state = 'active' AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: StudioEntries :many
-- The present file entries of an Asset, in the order media I/O prefers
-- (legacy: ListPresentRepositoryEntriesForAsset). Studio.Locate.
-- param asset_id: string
SELECT entry_id, repository_id, path FROM repository_entries
			WHERE asset_id = ?1 AND state = 'present' AND kind = 'file' ORDER BY repository_id, path;
