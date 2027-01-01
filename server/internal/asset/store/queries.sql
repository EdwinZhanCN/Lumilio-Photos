-- name: AssetByID :one
-- Assets.ByID; a miss is db.ErrNoRows.
SELECT asset_id, owner_id, content_id, type, original_filename, mime_type, width, height, duration, upload_time, taken_time, capture_offset_minutes, lifecycle_state, specific_metadata, rating, liked, status, updated_at, gps_latitude, gps_longitude, gps_geohash_5, gps_geohash_7, colors FROM assets WHERE asset_id = ?1;

-- name: ActiveAssetByID :one
SELECT asset_id, owner_id, content_id, type, original_filename, mime_type, width, height, duration, upload_time, taken_time, capture_offset_minutes, lifecycle_state, specific_metadata, rating, liked, status, updated_at, gps_latitude, gps_longitude, gps_geohash_5, gps_geohash_7, colors FROM assets WHERE asset_id = ?1 AND lifecycle_state = 'active';

-- name: AssetByOwnerContent :one
SELECT asset_id, owner_id, content_id, type, original_filename, mime_type, width, height, duration, upload_time, taken_time, capture_offset_minutes, lifecycle_state, specific_metadata, rating, liked, status, updated_at, gps_latitude, gps_longitude, gps_geohash_5, gps_geohash_7, colors FROM assets WHERE owner_id = ?1 AND content_id = ?2;

-- name: AssetExifRaw :one
SELECT exif_raw FROM assets WHERE asset_id = ?1;

-- name: SetAssetRating :execresult
UPDATE assets SET rating = ?2 WHERE asset_id = ?1;

-- name: SetAssetLiked :execresult
UPDATE assets SET liked = ?2 WHERE asset_id = ?1;

-- name: SetAssetRatingAndLiked :execresult
UPDATE assets SET rating = ?2, liked = ?3 WHERE asset_id = ?1;

-- name: SetAssetDescription :execresult
-- The user's description, marked edited so a re-extraction keeps it.
-- param description: string
UPDATE assets SET specific_metadata = json_set(COALESCE(specific_metadata, '{}'),
    '$.description', sqlc.arg(description), '$.description_edited', json('true')) WHERE asset_id = sqlc.arg(asset_id);

-- name: SetAssetSpecificMetadata :execresult
UPDATE assets SET specific_metadata = ?2 WHERE asset_id = ?1;

-- name: SetAssetDuration :execresult
UPDATE assets SET duration = ?2 WHERE asset_id = ?1;

-- name: SetAssetDimensions :execresult
UPDATE assets SET width = ?2, height = ?3 WHERE asset_id = ?1;

-- name: CopyAssetUserMetadata :execresult
-- param source_id: string
-- param target_id: string
UPDATE assets SET
    rating = (SELECT src.rating FROM assets src WHERE src.asset_id = sqlc.arg(source_id)),
    liked = (SELECT src.liked FROM assets src WHERE src.asset_id = sqlc.arg(source_id)),
    specific_metadata = COALESCE((
        SELECT json_set(COALESCE(assets.specific_metadata, '{}'),
            '$.description', json_extract(src.specific_metadata, '$.description'),
            '$.description_edited', json('true'))
        FROM assets src
        WHERE src.asset_id = sqlc.arg(source_id) AND json_extract(src.specific_metadata, '$.description_edited') = 1
    ), specific_metadata)
    WHERE assets.asset_id = sqlc.arg(target_id);

-- name: CountActiveInRepository :one
SELECT COUNT(DISTINCT entry.asset_id) FROM repository_entries entry
    JOIN assets ON assets.asset_id = entry.asset_id
    WHERE entry.repository_id = ?1 AND entry.state = 'present' AND entry.kind = 'file' AND assets.lifecycle_state = 'active';

-- name: AssetLifecycle :one
-- Assets.Lifecycle and recompute.
SELECT lifecycle_state FROM assets WHERE asset_id = ?1;

-- name: WriteAssetLifecycle :exec
-- recompute: asset-lifecycle L1 to L4.
UPDATE assets SET lifecycle_state = ?2 WHERE asset_id = ?1;

-- name: AssetEntryStates :many
SELECT state FROM repository_entries WHERE asset_id = ?1;

-- name: AvatarOf :one
SELECT asset_id FROM user_avatars WHERE user_id = ?1;

-- name: ActiveAssetType :one
SELECT type FROM assets WHERE asset_id = ?1 AND lifecycle_state = 'active';

-- name: SetAvatar :exec
INSERT INTO user_avatars (user_id, asset_id) VALUES (?1, ?2)
    ON CONFLICT (user_id) DO UPDATE SET asset_id = ?2;

-- name: ClearAvatar :exec
DELETE FROM user_avatars WHERE user_id = ?1;

-- name: InsertContentObject :exec
-- Bind: the content identity, kept when it exists.
INSERT INTO content_objects (content_id, hash_algorithm, full_hash, file_size, created_at)
    VALUES (?1, ?2, ?3, ?4, ?5)
    ON CONFLICT (hash_algorithm, full_hash, file_size) DO UPDATE SET created_at = content_objects.created_at;

-- name: ContentObjectID :one
SELECT content_id FROM content_objects WHERE hash_algorithm = ?1 AND full_hash = ?2 AND file_size = ?3;

-- name: CountOtherUnmissingEntries :one
-- Bind: whether the bound Asset keeps another entry that is not missing.
SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1 AND entry_id <> ?2 AND state <> 'missing';

-- name: BindEntry :execrows
-- Bind (B1, B4): a pending_hash row at the revision read becomes present.
UPDATE repository_entries SET state = 'present', content_id = ?2, asset_id = ?3, size = ?4, mtime_ns = ?5,
        ctime_ns = ?6, file_id = ?7, quick_fingerprint = ?8, quick_fingerprint_version = ?9, stat_checked_ns = ?10,
        revision = revision + 1, updated_at = ?11
    WHERE entry_id = ?1 AND revision = ?12 AND state = 'pending_hash';

-- name: DeleteMissingEntriesOfAsset :execrows
-- Bind (B5).
DELETE FROM repository_entries WHERE asset_id = ?1 AND state = 'missing';

-- name: EntryByID :one
-- Entries.Get; a miss is db.ErrNoRows.
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries WHERE entry_id = ?1;

-- name: EntryChildren :many
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE repository_id = ?1 AND parent_key = ?2 AND state <> 'trashed' ORDER BY path_key, entry_id;

-- name: LiveEntryByKey :one
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE repository_id = ?1 AND path_key = ?2 AND state IN ('pending_hash', 'present');

-- name: PendingHashEntries :many
-- param limit: int64
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE repository_id = ?1 AND state = 'pending_hash' ORDER BY entry_id LIMIT ?2;

-- name: LiveEntriesUnder :many
-- param directory: string
-- param before: string
-- param limit: int64
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE repository_id = sqlc.arg(repository_id)
      AND (path = sqlc.arg(directory) OR (path > sqlc.arg(directory) || '/' AND path < sqlc.arg(directory) || '0'))
      AND (sqlc.arg(before) = '' OR path < sqlc.arg(before)) AND state IN ('pending_hash', 'present', 'unsupported')
    ORDER BY path DESC LIMIT sqlc.arg(limit);

-- name: PresentEntriesForAsset :many
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE asset_id = ?1 AND state = 'present' AND kind = 'file' ORDER BY repository_id, path;

-- name: MissingEntriesIn :many
-- param limit: int64
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE repository_id = ?1 AND state = 'missing' AND kind = 'file' ORDER BY entry_id LIMIT ?2;

-- name: TrashedEntries :many
-- A repository of NULL is every Repository, an owner of 0 every owner.
-- param repository_id: *string
-- param owner_id: int64
-- param after: string
-- param limit: int64
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries entry
    WHERE entry.state = 'trashed'
      AND (sqlc.arg(repository_id) IS NULL OR entry.repository_id = sqlc.arg(repository_id))
      AND (sqlc.arg(owner_id) = 0 OR EXISTS (SELECT 1 FROM assets WHERE assets.asset_id = entry.asset_id AND assets.owner_id = sqlc.arg(owner_id)))
      AND entry.entry_id > sqlc.arg(after)
    ORDER BY entry.entry_id LIMIT sqlc.arg(limit);

-- name: PresentEntriesByContent :many
-- A subquery, not a join: the columns are not qualified, and content_id is a
-- column of both tables.
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries entry
    WHERE entry.repository_id = ?1 AND entry.state = 'present'
      AND entry.content_id IN (SELECT content_id FROM content_objects
        WHERE hash_algorithm = ?2 AND full_hash = ?3 AND file_size = ?4)
    ORDER BY entry.path;

-- name: CountEntriesWithTrashID :one
SELECT COUNT(*) FROM repository_entries WHERE trash_id = ?1;

-- name: CountOtherPresentEntries :one
SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1 AND entry_id <> ?2 AND state = 'present';

-- name: CountOtherTrashedAt :one
SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1 AND repository_id = ?2
    AND path_key = ?3 AND entry_id <> ?4 AND state = 'trashed';

-- name: EntryRekeyPage :many
-- param after: string
-- param limit: int64
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE repository_id = sqlc.arg(repository_id) AND entry_id > sqlc.arg(after) ORDER BY entry_id LIMIT sqlc.arg(limit);

-- name: CountLiveAtKey :one
-- insert and EnsureDirectories: one live row per path key.
SELECT COUNT(*) FROM repository_entries WHERE repository_id = ?1 AND path_key = ?2
    AND state IN ('pending_hash', 'present');

-- name: InsertEntry :exec
-- Revision 1.
INSERT INTO repository_entries (entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns,
        ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id,
        revision, missing_since, trash_id, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, 1, ?17, ?18, ?19);

-- name: ObserveEntry :execrows
-- param checked_revision: int64
UPDATE repository_entries SET path = ?2, size = ?3, mtime_ns = ?4, ctime_ns = ?5, file_id = ?6,
        stat_checked_ns = ?7, state = ?8, missing_since = NULL, revision = revision + 1, updated_at = ?9
    WHERE entry_id = ?1 AND revision = sqlc.arg(checked_revision);

-- name: CountLiveBelow :one
-- MarkMissing: a directory row waits while a live row is below its path.
-- param directory: string
SELECT COUNT(*) FROM repository_entries
    WHERE repository_id = sqlc.arg(repository_id) AND path > sqlc.arg(directory) || '/' AND path < sqlc.arg(directory) || '0'
      AND state IN ('pending_hash', 'present', 'unsupported');

-- name: DeleteEntryAtRevision :execrows
DELETE FROM repository_entries WHERE entry_id = ?1 AND revision = ?2;

-- name: MarkEntryMissing :execrows
-- A row that was never hashed under its last tuple keeps no tuple (clear).
-- param clear: int64
UPDATE repository_entries SET state = 'missing', missing_since = sqlc.arg(missing_since),
        size = CASE WHEN sqlc.arg(clear) THEN 0 ELSE size END, mtime_ns = CASE WHEN sqlc.arg(clear) THEN 0 ELSE mtime_ns END,
        ctime_ns = CASE WHEN sqlc.arg(clear) THEN NULL ELSE ctime_ns END, file_id = CASE WHEN sqlc.arg(clear) THEN NULL ELSE file_id END,
        stat_checked_ns = CASE WHEN sqlc.arg(clear) THEN 0 ELSE stat_checked_ns END,
        revision = revision + 1, updated_at = sqlc.arg(missing_since)
    WHERE entry_id = sqlc.arg(entry_id) AND revision = sqlc.arg(revision);

-- name: MarkEntryUnsupported :execrows
-- param checked_revision: int64
UPDATE repository_entries SET state = 'unsupported', size = ?2, mtime_ns = ?3, ctime_ns = ?4, file_id = ?5,
        stat_checked_ns = ?6, revision = revision + 1, updated_at = ?7 WHERE entry_id = ?1 AND revision = sqlc.arg(checked_revision);

-- name: TrashEntry :exec
UPDATE repository_entries SET state = 'trashed', missing_since = NULL, trash_id = ?2,
        revision = revision + 1, updated_at = ?3 WHERE entry_id = ?1 AND state IN ('present', 'missing');

-- name: RestoreEntry :exec
UPDATE repository_entries SET state = ?2, path = ?3, path_key = ?4, parent_key = ?5, size = ?6, mtime_ns = ?7,
        ctime_ns = ?8, file_id = ?9, stat_checked_ns = ?10, trash_id = NULL, revision = revision + 1, updated_at = ?11
    WHERE entry_id = ?1 AND state = 'trashed';

-- name: DeleteTrashedEntry :exec
DELETE FROM repository_entries WHERE entry_id = ?1 AND state = 'trashed';

-- name: UnboundEntriesAtKey :many
SELECT entry_id, repository_id, path, path_key, parent_key, kind, size, mtime_ns, ctime_ns, file_id, stat_checked_ns, state, content_id, quick_fingerprint, quick_fingerprint_version, asset_id, revision, missing_since, trash_id, updated_at FROM repository_entries
    WHERE repository_id = ?1 AND path_key = ?2 AND asset_id IS NULL
      AND state IN ('pending_hash', 'present', 'unsupported') ORDER BY entry_id;

-- name: DeleteUnboundEntry :exec
DELETE FROM repository_entries WHERE entry_id = ?1 AND asset_id IS NULL;

-- name: RekeyEntry :execrows
-- param checked_revision: int64
UPDATE repository_entries SET path_key = ?2, parent_key = ?3, revision = revision + 1, updated_at = ?4
    WHERE entry_id = ?1 AND revision = sqlc.arg(checked_revision);

-- name: ForgetFileIdentity :execrows
UPDATE repository_entries SET ctime_ns = NULL, file_id = NULL, revision = revision + 1, updated_at = ?2
    WHERE repository_id = ?1 AND (ctime_ns IS NOT NULL OR file_id IS NOT NULL);

-- name: MediaItemByID :one
SELECT media_item_id, owner_id, repository_id, media_kind, primary_asset_id, group_key FROM media_items WHERE media_item_id = ?1;

-- name: MediaItemForAsset :one
SELECT media_items.media_item_id, media_items.owner_id, media_items.repository_id,
    media_items.media_kind, media_items.primary_asset_id, media_items.group_key
    FROM media_items JOIN media_item_assets member ON member.media_item_id = media_items.media_item_id
    WHERE member.asset_id = ?1;

-- name: MediaItemComponents :many
-- column created_at: int64
SELECT asset_id, media_item_id, relation, position, created_at FROM media_item_assets
    WHERE media_item_id = ?1 ORDER BY position, created_at, asset_id;

-- name: InsertMediaItem :exec
INSERT INTO media_items (media_item_id, owner_id, repository_id, media_kind, primary_asset_id, created_at, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?6);

-- name: InsertOriginalComponent :exec
INSERT INTO media_item_assets (asset_id, media_item_id, relation, position, created_at)
    VALUES (?1, ?2, 'original', 0, ?3);

-- name: UpdateComponent :exec
UPDATE media_item_assets SET relation = ?2, position = ?3 WHERE asset_id = ?1;

-- name: DeleteComponent :exec
-- Attach and Detach.
DELETE FROM media_item_assets WHERE asset_id = ?1;

-- name: InsertComponent :exec
INSERT INTO media_item_assets (asset_id, media_item_id, relation, position, created_at)
    VALUES (?1, ?2, ?3, ?4, ?5);

-- name: SetComponentRelation :execresult
UPDATE media_item_assets SET relation = ?2 WHERE asset_id = ?1;

-- name: ReconcileComponentRelation :exec
-- param relation: string
UPDATE media_item_assets SET relation = sqlc.arg(relation) WHERE asset_id = sqlc.arg(asset_id)
    AND relation NOT IN ('live_photo_still', 'live_photo_video', 'edited_version') AND relation <> sqlc.arg(relation);

-- name: SetMediaItemKind :execresult
UPDATE media_items SET media_kind = ?2, updated_at = ?3 WHERE media_item_id = ?1;

-- name: DeleteMediaItem :exec
DELETE FROM media_items WHERE media_item_id = ?1;

-- name: MediaItemPrimary :one
-- settle and repickAfterLifecycle.
SELECT primary_asset_id FROM media_items WHERE media_item_id = ?1;

-- name: SetMediaItemPrimary :exec
UPDATE media_items SET primary_asset_id = ?2, updated_at = ?3 WHERE media_item_id = ?1;

-- name: MediaItemOfAsset :one
SELECT media_item_id FROM media_item_assets WHERE asset_id = ?1;

-- name: MediaItemMembers :many
-- column created_at: int64
SELECT member.asset_id, member.relation, member.position, member.created_at, component.lifecycle_state
    FROM media_item_assets member JOIN assets component ON component.asset_id = member.asset_id
    WHERE member.media_item_id = ?1;

-- name: RehomeMediaItems :execrows
-- param repository_id: string
UPDATE media_items SET repository_id = (
        SELECT occurrence.repository_id FROM active_asset_occurrences occurrence
        WHERE occurrence.repository_id <> sqlc.arg(repository_id)
          AND (occurrence.asset_id = media_items.primary_asset_id
            OR EXISTS (SELECT 1 FROM media_item_assets member
                WHERE member.media_item_id = media_items.media_item_id AND member.asset_id = occurrence.asset_id))
        ORDER BY occurrence.repository_id LIMIT 1)
    WHERE media_items.repository_id = sqlc.arg(repository_id)
      AND EXISTS (
        SELECT 1 FROM active_asset_occurrences occurrence
        WHERE occurrence.repository_id <> sqlc.arg(repository_id)
          AND (occurrence.asset_id = media_items.primary_asset_id
            OR EXISTS (SELECT 1 FROM media_item_assets member
                WHERE member.media_item_id = media_items.media_item_id AND member.asset_id = occurrence.asset_id)));

-- name: PurgeRepositoryEntryStates :many
-- Purge (D2): the rows a repository purge removes.
SELECT state, asset_id FROM repository_entries WHERE repository_id = ?1;

-- name: PurgeRepositoryEntries :execrows
DELETE FROM repository_entries WHERE repository_id = ?1;

-- name: CountEntriesOfAsset :one
SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1;

-- name: TagByName :one
SELECT tag_id, tag_name, category, is_ai_generated FROM tags WHERE tag_name = ?1;

-- name: InsertTag :execlastid
INSERT INTO tags (tag_name, category, is_ai_generated) VALUES (?1, ?2, ?3);

-- name: InsertExactTag :execlastid
INSERT INTO tags (tag_name, category, is_ai_generated) VALUES (?1, NULL, 0);

-- name: SearchTags :many
-- A pattern of NULL lists every tag.
-- param limit: int64
-- param pattern: *string
SELECT tag_id, tag_name, category, is_ai_generated FROM tags WHERE sqlc.arg(pattern) IS NULL OR tag_name LIKE '%' || sqlc.arg(pattern) || '%' ORDER BY tag_name ASC LIMIT sqlc.arg(limit);

-- name: TagsForAsset :many
SELECT tags.tag_id, tags.tag_name, tags.category, tags.is_ai_generated, asset_tags.confidence, asset_tags.source
    FROM asset_tags JOIN tags ON tags.tag_id = asset_tags.tag_id
    WHERE asset_tags.asset_id = ?1 ORDER BY tags.tag_name, tags.tag_id;

-- name: AddAssetTag :exec
INSERT INTO asset_tags (asset_id, tag_id, confidence, source) VALUES (?1, ?2, ?3, ?4)
    ON CONFLICT (asset_id, tag_id) DO UPDATE SET confidence = ?3, source = ?4;

-- name: AddAssetTagIfMissing :exec
INSERT INTO asset_tags (asset_id, tag_id, confidence, source) VALUES (?1, ?2, ?3, ?4)
    ON CONFLICT (asset_id, tag_id) DO NOTHING;

-- name: RemoveAssetTag :exec
DELETE FROM asset_tags WHERE asset_id = ?1 AND tag_id = ?2;

-- name: CopyUserTags :exec
-- param source_id: string
-- param target_id: string
INSERT INTO asset_tags (asset_id, tag_id, confidence, source)
    SELECT sqlc.arg(target_id), original.tag_id, original.confidence, original.source FROM asset_tags original
    WHERE original.asset_id = sqlc.arg(source_id) AND original.source = 'user'
    ON CONFLICT (asset_id, tag_id) DO NOTHING;

-- name: MergeAssetTags :exec
-- param duplicate_id: string
-- param keeper_id: string
INSERT INTO asset_tags (asset_id, tag_id, confidence, source)
    SELECT sqlc.arg(keeper_id), dup.tag_id, dup.confidence, dup.source FROM asset_tags dup WHERE dup.asset_id = sqlc.arg(duplicate_id)
    ON CONFLICT (asset_id, tag_id) DO UPDATE SET
        confidence = max(asset_tags.confidence, excluded.confidence),
        source = CASE
            WHEN excluded.source = 'user' THEN 'user'
            WHEN asset_tags.source = 'user' THEN asset_tags.source
            ELSE excluded.source
        END;

-- name: DeleteMissingAtKey :execrows
-- C5: only while the Asset keeps another entry (INV-33). The outer columns are
-- qualified: sqlc v1.30.0 reads them as ambiguous with the subquery's.
DELETE FROM repository_entries WHERE repository_entries.asset_id = ?1 AND repository_entries.repository_id = ?2
    AND repository_entries.path_key = ?3 AND repository_entries.state = 'missing'
    AND EXISTS (SELECT 1 FROM repository_entries other WHERE other.asset_id = ?1
        AND NOT (other.repository_id = ?2 AND other.path_key = ?3 AND other.state = 'missing'));

-- name: SetColors :exec
-- The colours of an Asset's picture (Assets.SetColors).
UPDATE assets SET colors = ?2 WHERE asset_id = ?1 AND colors IS NOT ?2;
