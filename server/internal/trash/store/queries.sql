-- The static statements of the trash store (DESIGN 6.2, amendment 482). Each
-- block is named after the store function that runs it. The statements that
-- read a JSON array of identifiers through json_each stay in the Go of the
-- store under `sqlc:unsupported json_each` (amendments 484, 498).

-- name: SelectOperation :one
SELECT operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id, target_id,
	phase, status, result, error, created_at, updated_at, completed_at FROM trash_operations WHERE operation_id = ?1;

-- name: SelectOperationByRequest :one
SELECT operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id, target_id,
	phase, status, result, error, created_at, updated_at, completed_at FROM trash_operations WHERE request_id = ?1;

-- name: SelectIncomplete :many
-- Every running row, oldest first (recovery's listing).
SELECT operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id, target_id,
	phase, status, result, error, created_at, updated_at, completed_at FROM trash_operations WHERE status = 'running' ORDER BY created_at ASC, operation_id ASC;

-- name: InsertOperation :exec
-- E1, R1: the row `running / prepared`; created_at and updated_at are one
-- instant (?9).
INSERT INTO trash_operations (operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id,
			target_id, phase, status, created_at, updated_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, 'prepared', 'running', ?9, ?9);

-- name: UpdatePhase :execrows
-- E6, R5, R6 and R11: the WHERE is the old UpdateLifecycleOperationPhase's
-- (status running) and the phase read.
UPDATE trash_operations SET phase = sqlc.arg(to_phase), updated_at = sqlc.arg(updated_at)
	WHERE operation_id = sqlc.arg(operation_id) AND status = 'running' AND phase = sqlc.arg(from_phase);

-- name: CompleteOperation :execrows
-- completed_at and updated_at are one instant (?3).
UPDATE trash_operations SET phase = 'completed', status = 'completed', result = ?2, error = NULL,
			updated_at = ?3, completed_at = ?3 WHERE operation_id = ?1 AND status = 'running';

-- name: RollBackOperation :execrows
-- completed_at and updated_at are one instant (?3).
UPDATE trash_operations SET phase = 'failed', status = 'rolled_back', error = ?2, updated_at = ?3, completed_at = ?3
		WHERE operation_id = ?1 AND status = 'running';

-- name: SelectRetention :one
SELECT trashed_at, trash_hold FROM trash_retention WHERE entry_id = ?1;

-- name: InsertRetention :exec
-- H1: ordinary retention counted from the request's time.
INSERT INTO trash_retention (entry_id, trashed_at, trash_hold) VALUES (?1, ?2, NULL);

-- name: DeleteRetention :exec
-- H6.
DELETE FROM trash_retention WHERE entry_id = ?1;

-- name: SelectHeldEntriesIn :many
-- The held trashed entries of one Repository in the scope (an owner of 0 sees
-- every owner).
-- param owner_id: int64
SELECT e.entry_id FROM repository_entries e JOIN trash_retention r ON r.entry_id = e.entry_id
				WHERE e.state = 'trashed' AND r.trash_hold IS NOT NULL AND e.repository_id = sqlc.arg(repository_id)
				  AND (sqlc.arg(owner_id) = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = sqlc.arg(owner_id)))
				ORDER BY e.entry_id;

-- name: ReleaseHold :execrows
-- H3: the hold goes and trashed_at is the acceptance time.
UPDATE trash_retention SET trash_hold = NULL, trashed_at = ?2 WHERE entry_id = ?1 AND trash_hold IS NOT NULL;

-- name: SelectHeldAssets :many
-- A repository of NULL is every Repository, an owner of 0 every owner.
-- param repository_id: *string
-- param owner_id: int64
SELECT DISTINCT e.asset_id FROM repository_entries e JOIN trash_retention r ON r.entry_id = e.entry_id
			WHERE e.state = 'trashed' AND r.trash_hold IS NOT NULL AND (sqlc.arg(repository_id) IS NULL OR e.repository_id = sqlc.arg(repository_id))
			  AND (sqlc.arg(owner_id) = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = sqlc.arg(owner_id)))
			ORDER BY e.asset_id;

-- name: InsertHeldRetention :exec
-- H2: the row of an adopted record, held.
INSERT INTO trash_retention (entry_id, trashed_at, trash_hold) VALUES (?1, ?2, ?3);

-- name: SelectEntryOfTrashID :one
SELECT entry_id FROM repository_entries WHERE trash_id = ?1 LIMIT 1;

-- name: SelectEntryRevision :one
SELECT state, revision FROM repository_entries WHERE entry_id = ?1;

-- name: CountEntriesOfAsset :one
SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1;

-- name: SelectAssetsOnlyIn :many
-- The Assets the removal of the Repository leaves without an entry.
SELECT DISTINCT e.asset_id FROM repository_entries e WHERE e.repository_id = ?1 AND e.asset_id IS NOT NULL
		AND NOT EXISTS (SELECT 1 FROM repository_entries other WHERE other.asset_id = e.asset_id AND other.repository_id <> ?1)
		ORDER BY e.asset_id;

-- name: SelectRetentionIn :many
-- The retention rows the removal of the Repository takes (H9).
SELECT r.entry_id FROM trash_retention r JOIN repository_entries e ON e.entry_id = r.entry_id
		WHERE e.repository_id = ?1 ORDER BY r.entry_id;

-- name: SelectExpired :many
-- P1: unheld trashed entries of one Repository trashed before the cutoff, by
-- (trashed_at, entry_id) after the cursor; an owner of 0 sees every owner. The
-- cursor's instant is microseconds (math.MinInt64 before the first entry).
-- param after_at: int64
-- param after_entry: string
-- param owner_id: int64
-- column order_at: db.Time
SELECT e.entry_id, e.asset_id, e.state, e.revision, e.repository_id, e.path, e.size, e.trash_id, r.trashed_at, r.trash_hold, COALESCE(r.trashed_at, e.updated_at) AS order_at
			FROM repository_entries e JOIN trash_retention r ON r.entry_id = e.entry_id
			WHERE e.state = 'trashed' AND e.repository_id = sqlc.arg(repository_id) AND r.trash_hold IS NULL AND r.trashed_at < sqlc.arg(cutoff)
			  AND (r.trashed_at, e.entry_id) > (sqlc.arg(after_at), sqlc.arg(after_entry))
			  AND (sqlc.arg(owner_id) = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = sqlc.arg(owner_id)))
			ORDER BY r.trashed_at, e.entry_id LIMIT sqlc.arg(limit);

-- name: SelectTrashed :many
-- P3: trashed entries of one Repository (NULL: every Repository), held or
-- not, by (COALESCE(trashed_at, updated_at), entry_id) after the cursor; an
-- owner of 0 sees every owner.
-- param repository_id: *string
-- param after_at: int64
-- param after_entry: string
-- param owner_id: int64
-- column order_at: db.Time
SELECT e.entry_id, e.asset_id, e.state, e.revision, e.repository_id, e.path, e.size, e.trash_id, r.trashed_at, r.trash_hold, COALESCE(r.trashed_at, e.updated_at) AS order_at
			FROM repository_entries e LEFT JOIN trash_retention r ON r.entry_id = e.entry_id
			WHERE e.state = 'trashed' AND (sqlc.arg(repository_id) IS NULL OR e.repository_id = sqlc.arg(repository_id))
			  AND (COALESCE(r.trashed_at, e.updated_at), e.entry_id) > (sqlc.arg(after_at), sqlc.arg(after_entry))
			  AND (sqlc.arg(owner_id) = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = sqlc.arg(owner_id)))
			ORDER BY COALESCE(r.trashed_at, e.updated_at), e.entry_id LIMIT sqlc.arg(limit);

-- name: SelectMissingIn :many
-- P4 by Repository: missing file entries by entry id after an entry; an owner
-- of 0 sees every owner.
-- param owner_id: int64
SELECT e.entry_id, e.asset_id, e.state, e.revision, e.repository_id, e.path, e.size, e.trash_id, e.updated_at
			FROM repository_entries e
			WHERE e.state = 'missing' AND e.kind = 'file' AND e.repository_id = sqlc.arg(repository_id) AND e.entry_id > sqlc.arg(after_entry)
			  AND (sqlc.arg(owner_id) = 0 OR EXISTS (SELECT 1 FROM assets a WHERE a.asset_id = e.asset_id AND a.owner_id = sqlc.arg(owner_id)))
			ORDER BY e.entry_id LIMIT sqlc.arg(limit);

