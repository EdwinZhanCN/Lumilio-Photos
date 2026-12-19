-- name: ScanWork :many
-- The Repositories with scan work at now (legacy:
-- ingest/queue/scheduler.go:253-293): a walking or sweeping scan, a queued
-- scan that is due, or, when the Repository is active, entries waiting for
-- their hash; with the trigger of the oldest unfinished scan, periodic when
-- there is none. Derive.
-- param now: db.Time
-- param max_repositories: int64
-- column scan_trigger: string
SELECT repository.repo_id,
				COALESCE((SELECT scan.trigger FROM repository_scans scan
					WHERE scan.repository_id = repository.repo_id AND scan.status IN ('queued', 'walking', 'sweeping')
					ORDER BY scan.created_at LIMIT 1), 'periodic') AS scan_trigger
			FROM repositories repository
			WHERE EXISTS (SELECT 1 FROM repository_scans scan
					WHERE scan.repository_id = repository.repo_id
					AND (scan.status IN ('walking', 'sweeping')
						OR (scan.status = 'queued' AND (scan.not_before IS NULL OR scan.not_before <= sqlc.arg(now)))))
				OR (repository.reachability = 'active' AND EXISTS (SELECT 1 FROM repository_entries entry
					WHERE entry.repository_id = repository.repo_id AND entry.state = 'pending_hash'))
			ORDER BY repository.repo_id LIMIT sqlc.arg(max_repositories);

-- name: AlbumsHolding :one
-- The Albums that hold an Asset present in a Repository (legacy:
-- PreviewRepositoryRemoval, the album_count of a detach preview).
-- AlbumsHolding.
-- param repository_id: string
-- column album_count: int64
SELECT count(DISTINCT album_assets.album_id) AS album_count FROM album_assets
			JOIN active_asset_occurrences occurrence ON occurrence.asset_id = album_assets.asset_id
			WHERE occurrence.repository_id = sqlc.arg(repository_id);
