-- name: StackRow :one
-- The scope and kind of one stack row (loadRow; legacy: GetStackScope).
SELECT owner_id, repository_id, stack_kind, cover_media_item_id FROM asset_stacks WHERE stack_id = ?1;

-- name: StackMembers :many
-- The memberships of a stack with the scope of their media items, in order
-- (loadMembers).
SELECT member.media_item_id, member.position, item.owner_id, item.repository_id
	FROM asset_stack_members member JOIN media_items item ON item.media_item_id = member.media_item_id
	WHERE member.stack_id = ?1 ORDER BY member.position, member.created_at, member.media_item_id;

-- name: CompactMemberPosition :exec
-- One member moved to its compacted position (normalize; legacy:
-- UpdateStackMemberPosition).
UPDATE asset_stack_members SET position = sqlc.arg(position) WHERE stack_id = sqlc.arg(stack_id) AND media_item_id = sqlc.arg(media_item_id);

-- name: RepairStackCover :exec
-- A cover that is no member replaced by the first member (normalize; legacy:
-- UpdateStackCover).
UPDATE asset_stacks SET cover_media_item_id = sqlc.arg(cover_media_item_id), updated_at = sqlc.arg(updated_at) WHERE stack_id = sqlc.arg(stack_id);

-- name: StackOfItem :one
-- The stack a media item is a member of (stackOfItem).
SELECT stack_id FROM asset_stack_members WHERE media_item_id = ?1;

-- name: KindOfItem :one
-- The kind of the stack a media item is a member of (kindOfItem).
SELECT stack.stack_kind FROM asset_stack_members member JOIN asset_stacks stack ON stack.stack_id = member.stack_id
	WHERE member.media_item_id = ?1;

-- name: StackInfoMembers :many
-- Every member of a stack the owner filter sees, whatever the lifecycle of
-- its primary Asset (info of a read; legacy: GetStackByAssetAny).
-- param owner_id: *int64
SELECT member.media_item_id, item.primary_asset_id, member.position
	FROM asset_stack_members member
	JOIN media_items item ON item.media_item_id = member.media_item_id
	LEFT JOIN assets primary_asset ON primary_asset.asset_id = item.primary_asset_id
	WHERE member.stack_id = sqlc.arg(stack_id) AND (sqlc.arg(owner_id) IS NULL OR item.owner_id = sqlc.arg(owner_id))
	ORDER BY member.position, member.created_at;

-- name: StackActiveMembers :many
-- The members of a stack the owner filter sees whose primary Asset is active
-- (info of a create).
-- param owner_id: *int64
SELECT member.media_item_id, item.primary_asset_id, member.position
	FROM asset_stack_members member
	JOIN media_items item ON item.media_item_id = member.media_item_id
	LEFT JOIN assets primary_asset ON primary_asset.asset_id = item.primary_asset_id
	WHERE member.stack_id = sqlc.arg(stack_id) AND (sqlc.arg(owner_id) IS NULL OR item.owner_id = sqlc.arg(owner_id))
	  AND primary_asset.lifecycle_state = 'active'
	ORDER BY member.position, member.created_at;

-- name: MediaItemComponents :many
-- The components of a media item of the owner filter's owners (MediaItem;
-- legacy: GetMediaItemComponents).
-- param owner_id: *int64
SELECT member.asset_id, member.relation, member.position
	FROM media_item_assets member JOIN assets component ON component.asset_id = member.asset_id
	WHERE member.media_item_id = sqlc.arg(media_item_id) AND (sqlc.arg(owner_id) IS NULL OR component.owner_id = sqlc.arg(owner_id))
	ORDER BY member.position, member.created_at, member.asset_id;

-- name: RehomeStacks :execrows
-- Every stack of a Repository with a member whose media item lives in
-- another Repository moves there (RehomeStacks; legacy:
-- storage/repo_manager.go:1084-1109).
-- param owner_id: *int64
UPDATE asset_stacks SET repository_id = (
		SELECT item.repository_id FROM asset_stack_members member
		JOIN media_items item ON item.media_item_id = member.media_item_id
		WHERE member.stack_id = asset_stacks.stack_id
		  AND item.repository_id IS NOT NULL AND item.repository_id <> sqlc.arg(repository_id)
		ORDER BY item.repository_id LIMIT 1)
	WHERE repository_id = sqlc.arg(repository_id) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id))
	  AND EXISTS (
		SELECT 1 FROM asset_stack_members member
		JOIN media_items item ON item.media_item_id = member.media_item_id
		WHERE member.stack_id = asset_stacks.stack_id
		  AND item.repository_id IS NOT NULL AND item.repository_id <> sqlc.arg(repository_id));

-- name: StructuralCandidates :many
-- The active photo Assets with a present file in the Repository, with the
-- media item and relation they hold (structuralCandidates; legacy:
-- FindCandidatesForStackingByName).
-- param owner_id: *int64
SELECT a.asset_id, member.media_item_id, member.relation, a.owner_id, a.original_filename, a.taken_time, a.upload_time
	FROM assets a JOIN media_item_assets member ON member.asset_id = a.asset_id
	WHERE a.lifecycle_state = 'active' AND a.type = 'PHOTO'
	  AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
		WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id))
	  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	ORDER BY lower(a.original_filename), a.original_filename, a.asset_id;

-- name: StackPosition :one
-- The stack, kind and position of one media item's membership
-- (stackPositions; legacy: GetStackMembershipsByMediaItemIDs).
SELECT member.stack_id, stack.stack_kind, member.position FROM asset_stack_members member
	JOIN asset_stacks stack ON stack.stack_id = member.stack_id WHERE member.media_item_id = ?1;

-- name: LivePhotoCandidates :many
-- The still and motion Assets of the Repository that share a content
-- identifier and were never matched (joinLivePhotos; legacy:
-- runLivePhotoConsistencyWithQueries).
-- param owner_id: *int64
-- column content_identifier: string
WITH identified AS (
		SELECT a.owner_id AS owner_id, a.asset_id AS asset_id, a.type AS asset_type, member.media_item_id AS media_item_id,
			CAST(json_extract(a.specific_metadata, '$.content_identifier') AS TEXT) AS content_identifier
		FROM assets a JOIN media_item_assets member ON member.asset_id = a.asset_id
		WHERE a.lifecycle_state = 'active'
		  AND EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
			WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id))
		  AND a.type IN ('PHOTO', 'VIDEO')
		  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
		  AND NULLIF(json_extract(a.specific_metadata, '$.content_identifier'), '') IS NOT NULL
	), paired AS (
		SELECT owner_id, content_identifier FROM identified
		GROUP BY owner_id, content_identifier HAVING COUNT(DISTINCT asset_type) = 2
	)
	SELECT i.owner_id, i.asset_id, i.asset_type, i.media_item_id, i.content_identifier
	FROM identified i
	JOIN paired p ON p.owner_id = i.owner_id AND p.content_identifier = i.content_identifier
	WHERE NOT EXISTS (SELECT 1 FROM media_item_assets existing
		WHERE existing.media_item_id = i.media_item_id
		  AND existing.relation IN ('live_photo_still', 'live_photo_video'))
	ORDER BY i.content_identifier, i.asset_type, i.asset_id;

-- name: BurstCandidates :many
-- The photo media items of the Repository in no stack whose primary Asset is
-- active (burstCandidates; legacy: FindMediaItemsForBurstDetection).
-- param owner_id: *int64
-- column camera_model: string
-- column burst_id: string
SELECT item.media_item_id, item.owner_id, item.repository_id, primary_asset.original_filename,
		primary_asset.taken_time, primary_asset.upload_time,
		CAST(COALESCE(json_extract(primary_asset.specific_metadata, '$.camera_model'), '') AS TEXT) AS camera_model,
		CAST(COALESCE(
			MAX(NULLIF(json_extract(component.exif_raw, '$.BurstUUID'), '')),
			MAX(NULLIF(json_extract(component.exif_raw, '$.BurstID'), '')),
			MAX(NULLIF(json_extract(component.exif_raw, '$.BurstGroupID'), '')),
			'') AS TEXT) AS burst_id
	FROM media_items item
	JOIN assets primary_asset ON primary_asset.asset_id = item.primary_asset_id
	JOIN media_item_assets member ON member.media_item_id = item.media_item_id
	JOIN assets component ON component.asset_id = member.asset_id
	LEFT JOIN asset_stack_members stacked ON stacked.media_item_id = item.media_item_id
	WHERE item.repository_id = sqlc.arg(repository_id) AND item.media_kind = 'photo'
	  AND primary_asset.lifecycle_state = 'active' AND stacked.media_item_id IS NULL
	  AND (sqlc.arg(owner_id) IS NULL OR item.owner_id = sqlc.arg(owner_id))
	GROUP BY item.media_item_id, primary_asset.asset_id
	ORDER BY COALESCE(primary_asset.taken_time, primary_asset.upload_time), item.media_item_id;

-- name: BurstStackOfKey :one
-- The burst stack of a group key (burstStack; legacy:
-- GetBurstStackByGroupKey).
SELECT stack_id, stack_kind FROM asset_stacks WHERE stack_kind = 'burst' AND group_key = ?1;

-- name: NextStackPosition :one
-- The position after a stack's last member (burstStack).
-- column next_position: int64
SELECT CAST(COALESCE(MAX(position) + 1, 0) AS INTEGER) AS next_position FROM asset_stack_members WHERE stack_id = ?1;

-- name: CreateStack :exec
-- A new stack row with the kind of the state its create stepped to
-- (applyMembers; legacy: CreateAssetStack, service.go:722-733, 785-795).
INSERT INTO asset_stacks (stack_id, owner_id, repository_id, stack_kind, cover_media_item_id, group_key, created_at, updated_at)
	VALUES (sqlc.arg(stack_id), sqlc.arg(owner_id), sqlc.arg(repository_id), sqlc.arg(stack_kind), sqlc.arg(cover_media_item_id),
		sqlc.arg(group_key), sqlc.arg(created_at), sqlc.arg(created_at));
