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

-- name: LapsedNames :many
-- The names of regions that are words the owner does not use any more: a tag, an
-- album or a person that is renamed, gone or hidden (Regions).
SELECT r.region_id FROM meaning_regions r
WHERE r.owner_id = ?1 AND CASE r.name_kind
    WHEN 'tag' THEN NOT EXISTS (SELECT 1 FROM tags t WHERE t.tag_name = r.name_key)
    WHEN 'album' THEN NOT EXISTS (SELECT 1 FROM albums b WHERE b.user_id = r.owner_id AND b.album_name = r.name_key)
    WHEN 'person' THEN NOT EXISTS (SELECT 1 FROM face_clusters c
        WHERE c.owner_id = r.owner_id AND c.cluster_name = r.name_key AND c.is_hidden = 0)
    ELSE 0 END;

-- name: OwnerRegions :many
-- The regions of an owner's map, parents first (Regions).
SELECT region_id, parent_id, level, x, y, min_x, min_y, max_x, max_y, size, name_kind, name_key, name_second, custom_name, hidden
FROM meaning_regions WHERE owner_id = ?1 ORDER BY level, region_id;

-- name: OwnedRegion :one
-- One region of the owner (Correct).
SELECT region_id, parent_id, level, x, y, min_x, min_y, max_x, max_y, size, name_kind, name_key, name_second, custom_name, hidden
FROM meaning_regions WHERE owner_id = ?1 AND region_id = ?2;

-- name: SaveMap :exec
-- A computed map's row, which begins its next revision (Publish).
INSERT INTO meaning_maps (owner_id, space_id, revision, computed_count, last_seq, computed_at)
VALUES (?1, ?2, 1, ?3, 0, ?4)
ON CONFLICT (owner_id) DO UPDATE SET
    space_id = excluded.space_id, revision = meaning_maps.revision + 1,
    computed_count = excluded.computed_count, last_seq = 0, computed_at = excluded.computed_at, named_with = NULL;

-- name: SaveRegion :exec
-- One region of a computed map (Publish). Its name and the person's corrections
-- stay.
INSERT INTO meaning_regions (region_id, owner_id, parent_id, level, x, y, min_x, min_y, max_x, max_y, centroid, size)
VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12)
ON CONFLICT (region_id) DO UPDATE SET
    parent_id = excluded.parent_id, level = excluded.level, x = excluded.x, y = excluded.y,
    min_x = excluded.min_x, min_y = excluded.min_y, max_x = excluded.max_x, max_y = excluded.max_y,
    centroid = excluded.centroid, size = excluded.size;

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

-- name: DividedMaps :many
-- The maps of a space that have regions to name (Divided).
SELECT m.owner_id, m.named_with FROM meaning_maps m
WHERE m.space_id = ?1
    AND EXISTS (SELECT 1 FROM meaning_regions r WHERE r.owner_id = m.owner_id)
ORDER BY m.owner_id;

-- name: OwnerCentroids :many
-- The mean vector of each region of an owner's map (Subjects).
SELECT region_id, centroid FROM meaning_regions WHERE owner_id = ?1;

-- name: ShownByRegion :many
-- How many Assets of each deepest region can be seen (Subjects).
SELECT p.region_id, count(*) AS shown FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active'
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
GROUP BY p.region_id;

-- name: TagsByRegion :many
-- On how many Assets of each deepest region the person put each tag (Subjects).
SELECT p.region_id, t.tag_name AS term, count(*) AS assets
FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
JOIN asset_tags l ON l.asset_id = p.asset_id AND l.source = 'user' JOIN tags t ON t.tag_id = l.tag_id
WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active'
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
GROUP BY p.region_id, t.tag_name;

-- name: AlbumsByRegion :many
-- How many Assets of each deepest region are in albums of a name (Subjects).
SELECT p.region_id, b.album_name AS term, count(DISTINCT p.asset_id) AS assets
FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
JOIN album_assets l ON l.asset_id = p.asset_id JOIN albums b ON b.album_id = l.album_id AND b.user_id = p.owner_id
WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active'
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
GROUP BY p.region_id, b.album_name;

-- name: PeopleByRegion :many
-- In how many Assets of each deepest region a person with a name is (Subjects).
SELECT p.region_id, c.cluster_name AS term, count(DISTINCT p.asset_id) AS assets
FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
JOIN face_items f ON f.asset_id = p.asset_id JOIN face_cluster_members l ON l.face_id = f.id
JOIN face_clusters c ON c.cluster_id = l.cluster_id AND c.owner_id = p.owner_id AND c.is_hidden = 0
WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active' AND c.cluster_name IS NOT NULL
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
GROUP BY p.region_id, c.cluster_name;

-- name: PlacesByRegion :many
-- How many Assets of each deepest region were taken in a place: its city, else
-- its region or country (Subjects).
-- column term: *string
SELECT p.region_id, COALESCE(NULLIF(trim(c.city), ''), NULLIF(trim(c.region), ''), NULLIF(trim(c.country), '')) AS term,
    count(DISTINCT p.asset_id) AS assets
FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
JOIN location_cluster_assets l ON l.asset_id = p.asset_id
JOIN location_clusters c ON c.cluster_id = l.cluster_id AND c.owner_id = p.owner_id
WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active'
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
GROUP BY p.region_id, term;

-- name: SpeciesByRegion :many
-- In how many Assets of each deepest region a species was recognized (Subjects).
SELECT p.region_id, s.label AS term, count(*) AS assets
FROM meaning_points p JOIN assets a ON a.asset_id = p.asset_id
JOIN species_predictions s ON s.asset_id = p.asset_id AND s.score >= 0.5
WHERE p.owner_id = ?1 AND a.lifecycle_state = 'active'
    AND EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
GROUP BY p.region_id, s.label;

-- name: MoveInside :exec
-- The regions inside one that became part of another (SaveNames).
UPDATE meaning_regions SET parent_id = sqlc.arg(into_id) WHERE owner_id = sqlc.arg(owner_id) AND parent_id = sqlc.arg(gone_id);

-- name: MovePoints :exec
-- The points of a region that became part of another (SaveNames).
UPDATE meaning_points SET region_id = sqlc.arg(into_id) WHERE owner_id = sqlc.arg(owner_id) AND region_id = sqlc.arg(gone_id);

-- name: NameRegion :exec
-- The name the Server gives a region (SaveNames).
UPDATE meaning_regions SET name_kind = ?3, name_key = ?4, name_second = ?5 WHERE owner_id = ?1 AND region_id = ?2;

-- name: SaveNamedWith :exec
-- What a map was named with; new names are a new revision (SaveNames).
UPDATE meaning_maps SET named_with = ?2, revision = revision + ?3 WHERE owner_id = ?1;

-- name: LearnedWords :many
-- The concepts learned in a space (Words).
SELECT slug, digest, vector FROM meaning_words WHERE space_id = ?1;

-- name: SaveWord :exec
-- A concept learned in a space (SaveWords).
INSERT INTO meaning_words (space_id, slug, digest, vector) VALUES (?1, ?2, ?3, ?4)
ON CONFLICT (space_id, slug) DO UPDATE SET digest = excluded.digest, vector = excluded.vector;

-- name: RegionAssets :many
-- The Assets of a region and of those inside it, for one owner's reads or, with
-- owner 0, for anybody's: as the map shows them, only the face of a media item,
-- which may be in another region than its other files (RegionAssets).
-- param owner_id: int64
WITH RECURSIVE inside (region_id) AS (
    SELECT r.region_id FROM meaning_regions r
    WHERE r.region_id = sqlc.arg(region_id) AND (sqlc.arg(owner_id) = 0 OR r.owner_id = sqlc.arg(owner_id))
    UNION ALL
    SELECT r.region_id FROM meaning_regions r JOIN inside i ON r.parent_id = i.region_id
)
SELECT p.asset_id FROM meaning_points p JOIN inside i ON p.region_id = i.region_id
WHERE EXISTS (SELECT 1 FROM media_items m WHERE m.primary_asset_id = p.asset_id)
ORDER BY p.asset_id;
