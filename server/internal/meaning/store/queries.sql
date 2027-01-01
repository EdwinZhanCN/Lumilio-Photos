-- The static statements of the meaning store. Each block is named after the
-- store function that runs it. The statements that take a list of Assets
-- through json_each stay in the Go of this package.

-- name: DueMaps :many
-- The owners with Assets read since their map last looked, and how many (Due).
SELECT a.owner_id, count(*) AS waiting
FROM meaning_arrivals q JOIN assets a ON a.asset_id = q.asset_id
GROUP BY a.owner_id ORDER BY a.owner_id;

-- name: MapOf :one
-- An owner's map (Head).
SELECT space_id, revision, computed_count, last_seq, computed_at FROM meaning_maps WHERE owner_id = ?1;

-- name: ReadAssets :many
-- The Assets of an owner with a vector in the space, of those the gallery shows:
-- active, and the face of their media item (Assets).
SELECT a.asset_id FROM assets a
WHERE a.owner_id = ?1 AND a.lifecycle_state = 'active'
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = a.asset_id)
    AND EXISTS (SELECT 1 FROM search_embeddings e WHERE e.asset_id = a.asset_id AND e.space_id = ?2)
ORDER BY a.asset_id;

-- name: ArrivedAssets :many
-- Some of the owner's Assets read since the map last looked (Arrived).
SELECT q.asset_id FROM meaning_arrivals q JOIN assets a ON a.asset_id = q.asset_id
WHERE a.owner_id = ?1 ORDER BY q.asset_id LIMIT ?2;

-- name: OwnerPoints :many
-- Every point of an owner's map (Points).
SELECT asset_id, x, y, region_id, seq FROM meaning_points WHERE owner_id = ?1 ORDER BY asset_id;

-- name: RereadPoints :one
-- How many active Assets the owner's map has, and how many of them have a vector
-- in the space (Reread).
SELECT count(DISTINCT p.asset_id) AS total, count(DISTINCT e.asset_id) AS reread
FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
LEFT JOIN search_embeddings e ON e.asset_id = p.asset_id AND e.space_id = ?2
WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active';

-- name: OwnerRegions :many
-- The regions of an owner's map, parents first (Regions).
SELECT region_id, parent_id, level, x, y, min_x, min_y, max_x, max_y, custom_name, hidden
FROM meaning_regions WHERE owner_id = ?1 ORDER BY level, region_id;

-- name: OwnedRegion :one
-- One region of the owner (Correct).
SELECT region_id, parent_id, level, x, y, min_x, min_y, max_x, max_y, custom_name, hidden
FROM meaning_regions WHERE owner_id = ?1 AND region_id = ?2;

-- name: SaveMap :exec
-- A computed map's row, which begins its next revision (Publish).
INSERT INTO meaning_maps (owner_id, space_id, revision, computed_count, last_seq, computed_at)
VALUES (?1, ?2, 1, ?3, 0, ?4)
ON CONFLICT (owner_id) DO UPDATE SET
    space_id = excluded.space_id, revision = meaning_maps.revision + 1,
    computed_count = excluded.computed_count, last_seq = 0, computed_at = excluded.computed_at;

-- name: SaveRegion :exec
-- One region of a computed map (Publish). The person's corrections stay.
INSERT INTO meaning_regions (region_id, owner_id, parent_id, level, x, y, min_x, min_y, max_x, max_y)
VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10)
ON CONFLICT (region_id) DO UPDATE SET
    parent_id = excluded.parent_id, level = excluded.level, x = excluded.x, y = excluded.y,
    min_x = excluded.min_x, min_y = excluded.min_y, max_x = excluded.max_x, max_y = excluded.max_y;

-- name: ClearPoints :exec
-- The points of the map before (Publish).
DELETE FROM meaning_points WHERE owner_id = ?1;

-- name: AdvanceMap :exec
-- The last seq of a map that Assets joined (Join).
UPDATE meaning_maps SET last_seq = ?2 WHERE owner_id = ?1;

-- name: DropRegion :exec
-- A region the computed map no longer has (Publish).
DELETE FROM meaning_regions WHERE region_id = ?1;

-- name: RenameRegion :exec
-- The person's name for a region, NULL for none (Correct).
UPDATE meaning_regions SET custom_name = ?3 WHERE owner_id = ?1 AND region_id = ?2;

-- name: HideRegion :exec
-- Whether a region's name is hidden (Correct).
UPDATE meaning_regions SET hidden = ?3 WHERE owner_id = ?1 AND region_id = ?2;

-- name: ShownPoints :many
-- What the owner's map shows after a seq: the points of active Assets that are
-- the face of their media item and still have a vector (Shown).
SELECT p.asset_id, p.x, p.y, p.region_id, p.seq, a.colors
FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
WHERE p.owner_id = ?1 AND p.seq > ?2 AND a.lifecycle_state = 'active'
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
    AND EXISTS (SELECT 1 FROM search_embeddings e WHERE e.asset_id = p.asset_id)
ORDER BY p.seq, p.asset_id;

-- name: UnreadAssets :many
-- The owner's active photos and videos without a vector, in the order they came
-- in (Unread).
SELECT a.asset_id, a.colors FROM assets a
WHERE a.owner_id = ?1 AND a.lifecycle_state = 'active' AND a.type IN ('PHOTO', 'VIDEO')
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = a.asset_id)
    AND NOT EXISTS (SELECT 1 FROM search_embeddings e WHERE e.asset_id = a.asset_id)
ORDER BY a.upload_time, a.asset_id LIMIT ?2;

-- name: CountUnread :one
-- How many such Assets there are (Unread).
SELECT count(*) AS total FROM assets a
WHERE a.owner_id = ?1 AND a.lifecycle_state = 'active' AND a.type IN ('PHOTO', 'VIDEO')
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = a.asset_id)
    AND NOT EXISTS (SELECT 1 FROM search_embeddings e WHERE e.asset_id = a.asset_id);

-- name: FoundIn :one
-- What was found in an active Asset of the owner (Found).
SELECT a.original_filename, p.region_id,
    (SELECT count(*) FROM face_items f WHERE f.asset_id = a.asset_id) AS faces
FROM assets a LEFT JOIN meaning_points p ON p.asset_id = a.asset_id
WHERE a.asset_id = ?1 AND a.owner_id = ?2 AND a.lifecycle_state = 'active';

-- name: TextIn :many
-- The text read in an Asset, the largest first (Found).
SELECT text_content FROM ocr_text_items WHERE asset_id = ?1
ORDER BY COALESCE(area_pixels, 0) DESC, id LIMIT 12;

-- name: SpeciesIn :many
-- The species recognized in an Asset, the surest first (Found).
SELECT label FROM species_predictions WHERE asset_id = ?1 AND score >= 0.5 ORDER BY score DESC, label LIMIT 3;
