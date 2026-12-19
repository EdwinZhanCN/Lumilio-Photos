-- name: LocateAsset :one
-- The facts a media route decides on, of an Asset in any lifecycle state that
-- the scope sees (Locate; legacy: GetAssetAny). An owner_id of NULL is every
-- owner.
-- param owner_id: *int64
SELECT type, mime_type, original_filename, content_id, lifecycle_state
	FROM assets WHERE asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id));

-- name: AssetCopies :many
-- Every file entry of an Asset, whatever its state, with the reachability of
-- its Repository: the facts of the availability (Locate; legacy:
-- ListRepositoryEntriesForAssets, then GetRepository per entry). The Repository
-- is left-joined so that an entry whose Repository cannot be read is seen as
-- such, as the old per-entry read failed.
-- param asset_id: string
-- column reachability: *string
SELECT e.repository_id, r.reachability
	FROM repository_entries e
	LEFT JOIN repositories r ON r.repo_id = e.repository_id
	WHERE e.asset_id = sqlc.arg(asset_id) AND e.kind = 'file'
	ORDER BY e.repository_id, e.path;

-- name: PresentFiles :many
-- The present file entries of an Asset, in the order media I/O prefers
-- (Locate; legacy: ListPresentRepositoryEntriesForAsset).
-- param asset_id: string
SELECT repository_id, path FROM repository_entries
	WHERE asset_id = sqlc.arg(asset_id) AND state = 'present' AND kind = 'file'
	ORDER BY repository_id, path;

-- name: AssetInScope :one
-- Whether the scope sees an Asset in any lifecycle state (Thumbnail: the
-- thumbnail row has no owner of its own). An owner_id of NULL is every owner.
-- param owner_id: *int64
SELECT 1 AS one FROM assets WHERE asset_id = sqlc.arg(asset_id) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id));
