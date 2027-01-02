-- name: CandidatePhotos :many
-- The active photos of a Repository with a primary perceptual hash, in the
-- scope's partition (Candidates; legacy: ListPHashEmbeddingsForRepository). An
-- owner_id of NULL is every owner.
-- param owner_id: *int64
SELECT a.asset_id, a.owner_id, content.file_size, a.taken_time, a.upload_time, a.rating, e.vector
	FROM assets a
	JOIN content_objects content ON content.content_id = a.content_id
	JOIN embeddings e ON e.asset_id = a.asset_id
	WHERE a.lifecycle_state = 'active' AND a.type = 'PHOTO'
	  AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
	              WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id))
	  AND e.embedding_type = 'phash' AND e.is_primary = 1
	  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	ORDER BY a.asset_id;

-- name: CandidateStacks :many
-- The presentation stack of each active Asset of a Repository, or its media
-- item when it has none (Candidates; legacy: GetStackMembershipForRepository).
-- param owner_id: *int64
SELECT mia.asset_id, COALESCE(asm.stack_id, mia.media_item_id) AS stack_id
	FROM media_item_assets mia
	LEFT JOIN asset_stack_members asm ON asm.media_item_id = mia.media_item_id
	INNER JOIN assets a ON a.asset_id = mia.asset_id
	WHERE a.lifecycle_state = 'active'
	  AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
	              WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id))
	  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id));

-- name: PendingGroupIDs :many
-- The pending groups of a Repository, which a detection replaces (Replace).
SELECT group_id FROM duplicate_groups WHERE repository_id = sqlc.arg(repository_id) AND status = 'pending' ORDER BY group_id;

-- name: DeletePendingGroup :exec
-- A pending group a detection replaces (Replace; legacy: duplicates.sql:56-61):
-- its members and edges go with it.
DELETE FROM duplicate_groups WHERE group_id = sqlc.arg(group_id) AND status = 'pending';

-- name: InsertGroup :exec
-- A group a detection found (Replace; legacy: service.go:445-460).
INSERT INTO duplicate_groups (group_id, repository_id, owner_id, method, status, asset_count, total_size,
		recommended_keeper_asset_id, detection_version, detected_at, created_at, updated_at)
	VALUES (sqlc.arg(group_id), sqlc.arg(repository_id), sqlc.arg(owner_id), sqlc.arg(method), sqlc.arg(status),
		sqlc.arg(asset_count), sqlc.arg(total_size), sqlc.arg(recommended_keeper_asset_id), sqlc.arg(detection_version),
		sqlc.arg(detected_at), sqlc.arg(detected_at), sqlc.arg(detected_at));

-- name: InsertMember :exec
-- One member of a group a detection found (Replace).
INSERT INTO duplicate_group_assets (group_id, asset_id, role, file_size) VALUES (sqlc.arg(group_id), sqlc.arg(asset_id), sqlc.arg(role), sqlc.arg(file_size));

-- name: InsertEdge :exec
-- One evidence edge of a group a detection found (Replace).
INSERT INTO duplicate_group_edges (group_id, asset_id_a, asset_id_b, method, distance, confidence)
	VALUES (sqlc.arg(group_id), sqlc.arg(asset_id_a), sqlc.arg(asset_id_b), sqlc.arg(method), sqlc.arg(distance), sqlc.arg(confidence));

-- name: GetGroup :one
-- A group by its id, unscoped: the store reads a row outside the caller's
-- scope as Absent (loadGroup; amendment 524). superseded tells of a merge that a
-- later one of a member stands.
SELECT g.group_id, g.repository_id, g.owner_id, g.method, g.status, g.asset_count, g.total_size, g.recommended_keeper_asset_id,
		g.keeper_asset_id, g.detection_version, g.detected_at, g.resolved_at,
		g.merge_changes, CAST(EXISTS (SELECT 1 FROM duplicate_group_assets mine
			CROSS JOIN duplicate_group_assets theirs ON theirs.asset_id = mine.asset_id
			CROSS JOIN duplicate_groups later ON later.group_id = theirs.group_id
			WHERE mine.group_id = g.group_id AND later.status = 'merged' AND later.resolved_at > g.resolved_at) AS INTEGER) AS superseded
	FROM duplicate_groups g WHERE g.group_id = sqlc.arg(group_id);

-- name: ListMembers :many
-- The members of a group, largest file first (loadMembers; legacy:
-- GetDuplicateGroupAssets), each with the path of its present file in the
-- group's Repository, empty when it has none, and its Asset's state. The + keeps
-- SQLite on the Asset's entries instead of the Repository's.
SELECT m.asset_id, m.role, m.file_size, a.lifecycle_state, CAST(COALESCE((
		SELECT e.path FROM repository_entries e JOIN duplicate_groups g ON g.group_id = m.group_id AND g.repository_id = +e.repository_id
		WHERE e.asset_id = m.asset_id AND e.kind = 'file' AND e.state = 'present' ORDER BY e.path LIMIT 1), '') AS TEXT) AS path
	FROM duplicate_group_assets m JOIN assets a ON a.asset_id = m.asset_id
	WHERE m.group_id = sqlc.arg(group_id) ORDER BY m.file_size DESC, m.asset_id ASC;

-- name: ListEdges :many
-- The evidence edges of a group (loadEdges).
SELECT asset_id_a, asset_id_b, method, distance, confidence FROM duplicate_group_edges
	WHERE group_id = sqlc.arg(group_id) ORDER BY method, asset_id_a, asset_id_b;

-- name: CountGroups :one
-- How many groups a list's filter matches (List; legacy: CountDuplicateGroups).
-- A NULL repository_id, owner_id or status filters nothing.
-- param repository_id: *string
-- param owner_id: *int64
-- param status: *string
SELECT COUNT(*) AS total FROM duplicate_groups g
	WHERE (sqlc.arg(repository_id) IS NULL OR g.repository_id = sqlc.arg(repository_id))
	  AND (sqlc.arg(owner_id) IS NULL OR g.owner_id = sqlc.arg(owner_id))
	  AND (sqlc.arg(status) IS NULL OR g.status = sqlc.arg(status));

-- name: ListGroups :many
-- One page of groups, pending ones newest first and resolved ones by their
-- resolution time (List; legacy: ListDuplicateGroups).
-- param repository_id: *string
-- param owner_id: *int64
-- param status: *string
SELECT g.group_id, g.repository_id, g.owner_id, g.method, g.status, g.asset_count, g.total_size, g.recommended_keeper_asset_id,
		g.keeper_asset_id, g.detection_version, g.detected_at, g.resolved_at,
		g.merge_changes, CAST(EXISTS (SELECT 1 FROM duplicate_group_assets mine
			CROSS JOIN duplicate_group_assets theirs ON theirs.asset_id = mine.asset_id
			CROSS JOIN duplicate_groups later ON later.group_id = theirs.group_id
			WHERE mine.group_id = g.group_id AND later.status = 'merged' AND later.resolved_at > g.resolved_at) AS INTEGER) AS superseded
	FROM duplicate_groups g
	WHERE (sqlc.arg(repository_id) IS NULL OR g.repository_id = sqlc.arg(repository_id))
	  AND (sqlc.arg(owner_id) IS NULL OR g.owner_id = sqlc.arg(owner_id))
	  AND (sqlc.arg(status) IS NULL OR g.status = sqlc.arg(status))
	ORDER BY CASE WHEN g.status = 'pending' THEN g.detected_at ELSE g.resolved_at END DESC NULLS LAST, g.group_id DESC
	LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: Summary :one
-- The metrics of the Utilities card (Summary; legacy: GetDuplicateSummary).
-- param repository_id: *string
-- param owner_id: *int64
-- column pending_groups: int64
-- column merged_groups: int64
-- column dismissed_groups: int64
-- column pending_assets: int64
-- column recoverable_assets: int64
-- column recoverable_bytes: int64
-- column last_detected_at: db.Time
SELECT
		COUNT(*) FILTER (WHERE g.status = 'pending') AS pending_groups,
		COUNT(*) FILTER (WHERE g.status = 'merged') AS merged_groups,
		COUNT(*) FILTER (WHERE g.status = 'dismissed') AS dismissed_groups,
		COALESCE(SUM(g.asset_count) FILTER (WHERE g.status = 'pending'), 0) AS pending_assets,
		COALESCE(SUM(max(g.asset_count - 1, 0)) FILTER (WHERE g.status = 'pending'), 0) AS recoverable_assets,
		COALESCE(SUM(CASE WHEN g.status = 'pending'
			THEN max(g.total_size - COALESCE((SELECT MAX(dga.file_size) FROM duplicate_group_assets dga WHERE dga.group_id = g.group_id), 0), 0)
			ELSE 0 END), 0) AS recoverable_bytes,
		MAX(g.detected_at) AS last_detected_at
	FROM duplicate_groups g
	WHERE (sqlc.arg(repository_id) IS NULL OR g.repository_id = sqlc.arg(repository_id))
	  AND (sqlc.arg(owner_id) IS NULL OR g.owner_id = sqlc.arg(owner_id));

-- name: SetMergedRoles :exec
-- The keeper's role and the duplicates' in a merged group (Merge; legacy:
-- UpdateDuplicateGroupKeeperRole).
UPDATE duplicate_group_assets SET role = CASE WHEN asset_id = sqlc.arg(keeper_asset_id) THEN 'keeper' ELSE 'duplicate' END
	WHERE group_id = sqlc.arg(group_id);

-- name: MarkMerged :execrows
-- A pending group becomes merged (Merge; legacy: MarkDuplicateGroupMerged); the
-- status is the one the decision chose. The count becomes that of the members
-- the merge saw, so that an undo knows whether one was purged since.
UPDATE duplicate_groups SET status = sqlc.arg(status), keeper_asset_id = sqlc.arg(keeper_asset_id), resolved_at = sqlc.arg(resolved_at),
		merge_changes = sqlc.arg(merge_changes), updated_at = sqlc.arg(resolved_at),
		asset_count = (SELECT COUNT(*) FROM duplicate_group_assets m WHERE m.group_id = sqlc.arg(group_id))
	WHERE group_id = sqlc.arg(group_id) AND status = 'pending';

-- name: MarkDismissed :execrows
-- A pending group becomes dismissed (Dismiss; legacy:
-- MarkDuplicateGroupDismissed); the status is the one the decision chose.
UPDATE duplicate_groups SET status = sqlc.arg(status), resolved_at = sqlc.arg(resolved_at), updated_at = sqlc.arg(resolved_at)
	WHERE group_id = sqlc.arg(group_id) AND status = 'pending';

-- name: PendingGroupsSharing :many
-- The pending groups, other than itself, that hold a member of a group (Undo).
SELECT DISTINCT other.group_id
	FROM duplicate_group_assets mine
	CROSS JOIN duplicate_group_assets theirs ON theirs.asset_id = mine.asset_id AND theirs.group_id <> mine.group_id
	CROSS JOIN duplicate_groups other ON other.group_id = theirs.group_id
	WHERE mine.group_id = sqlc.arg(group_id) AND other.status = 'pending' ORDER BY other.group_id;

-- name: ResetRoles :exec
-- The roles of a group that is pending again, as its detection gave them (Undo).
UPDATE duplicate_group_assets SET role = CASE
		WHEN asset_id = (SELECT g.recommended_keeper_asset_id FROM duplicate_groups g WHERE g.group_id = sqlc.arg(group_id)) THEN 'keeper'
		ELSE 'candidate' END
	WHERE group_id = sqlc.arg(group_id);

-- name: MarkUndone :execrows
-- A merged group is pending again (Undo); the status is the one the decision
-- chose.
UPDATE duplicate_groups SET status = sqlc.arg(status), keeper_asset_id = NULL, resolved_at = NULL, merge_changes = NULL,
		updated_at = sqlc.arg(updated_at)
	WHERE group_id = sqlc.arg(group_id) AND status = 'merged';
