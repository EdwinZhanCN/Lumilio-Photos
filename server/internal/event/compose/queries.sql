-- name: OwnerSourceRevision :one
-- The owner's source revision (Source; no row is revision 0).
SELECT source_revision FROM event_owner_state WHERE owner_id = sqlc.arg(owner_id);

-- name: OwnerStacks :many
-- Each media item of the owner that is in a stack, with the stack (Stacks).
-- asset_stack_members is a table of the stack unit, built before this one.
-- param owner_id: int64
SELECT asm.media_item_id, asm.stack_id FROM asset_stack_members asm
JOIN media_items mi ON mi.media_item_id = asm.media_item_id WHERE mi.owner_id = sqlc.arg(owner_id);

-- name: OwnerCandidates :many
-- One row per eligible media item of the owner: the capture time of its first
-- component with one (else the first upload time, else the item's creation),
-- the offset of that capture, the coordinates of the primary asset or else of
-- the best component (legacy: loadCandidates, service.go:236-282). The kinds
-- are those event.Eligible admits (INV-21; held by TestEligibleKinds).
-- param owner_id: int64
-- column captured_at: db.Time
-- column offset_minutes: *int64
-- column latitude: *float64
-- column longitude: *float64
SELECT mi.media_item_id,
       COALESCE(capture.taken_time, upload.upload_time, mi.created_at) AS captured_at,
       CASE WHEN capture.taken_time IS NOT NULL THEN capture.capture_offset_minutes END AS offset_minutes,
       COALESCE(primary_asset.gps_latitude, component.gps_latitude) AS latitude,
       COALESCE(primary_asset.gps_longitude, component.gps_longitude) AS longitude,
       mi.media_kind
FROM media_items mi
LEFT JOIN assets primary_asset ON primary_asset.asset_id = mi.primary_asset_id
LEFT JOIN assets capture ON capture.asset_id = (
 SELECT mia.asset_id FROM media_item_assets mia JOIN assets a ON a.asset_id = mia.asset_id
 WHERE mia.media_item_id = mi.media_item_id AND a.taken_time IS NOT NULL
 ORDER BY a.taken_time, a.asset_id LIMIT 1)
LEFT JOIN assets upload ON upload.asset_id = (
 SELECT mia.asset_id FROM media_item_assets mia JOIN assets a ON a.asset_id = mia.asset_id
 WHERE mia.media_item_id = mi.media_item_id ORDER BY a.upload_time, a.asset_id LIMIT 1)
LEFT JOIN assets component ON component.asset_id = (
 SELECT mia.asset_id FROM media_item_assets mia JOIN assets a ON a.asset_id = mia.asset_id
 WHERE mia.media_item_id = mi.media_item_id AND a.gps_latitude IS NOT NULL AND a.gps_longitude IS NOT NULL
 ORDER BY CASE mia.relation WHEN 'live_photo_still' THEN 0 WHEN 'jpeg_original' THEN 1
 WHEN 'raw_original' THEN 2 WHEN 'original' THEN 3 WHEN 'edited_version' THEN 4
 WHEN 'alternative' THEN 5 WHEN 'component' THEN 6 WHEN 'live_photo_video' THEN 7 ELSE 8 END,
 mia.position, mia.asset_id LIMIT 1)
WHERE mi.owner_id = sqlc.arg(owner_id) AND mi.media_kind IN ('photo', 'video', 'live_photo')
ORDER BY 2, mi.media_item_id;

-- name: OwnerConstraints :many
-- The owner's corrections whose media items are eligible (Constraints).
SELECT ec.constraint_id, ec.kind, ec.event_id, ec.left_media_item_id, ec.right_media_item_id
FROM event_constraints ec WHERE ec.owner_id = sqlc.arg(owner_id)
  AND EXISTS (SELECT 1 FROM media_items mi WHERE mi.media_item_id = ec.left_media_item_id AND mi.owner_id = ec.owner_id
              AND mi.media_kind IN ('photo', 'video', 'live_photo'))
  AND (ec.right_media_item_id IS NULL OR EXISTS (SELECT 1 FROM media_items mi
       WHERE mi.media_item_id = ec.right_media_item_id AND mi.owner_id = ec.owner_id
         AND mi.media_kind IN ('photo', 'video', 'live_photo')))
ORDER BY ec.kind, ec.event_id, ec.left_media_item_id, ec.right_media_item_id;

-- name: OwnerPrior :many
-- The owner's active events with their eligible members, one row per member
-- (one row with no member for an event that has none) (Prior).
SELECT e.event_id, e.start_at, e.end_at, e.cover_override_media_item_id,
       e.title_override, e.is_hidden, e.created_at, emi.media_item_id
FROM events e
LEFT JOIN event_media_items emi ON emi.event_id = e.event_id AND emi.owner_id = e.owner_id
  AND EXISTS (SELECT 1 FROM media_items mi WHERE mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
              AND mi.media_kind IN ('photo', 'video', 'live_photo'))
WHERE e.owner_id = sqlc.arg(owner_id) AND e.status = 'active'
ORDER BY e.created_at, e.event_id, emi.position, emi.media_item_id;

-- ---- event-svc (relations.go): the reads of the event routes ----

-- name: ActiveEvent :one
-- An active event of the owner with its presentation state (legacy:
-- resolveWith, resolver.go:178-218, whose members and cover are read by
-- OrderedEventAssets); a miss is an event that is not active.
-- column start_at: int64
-- column end_at: int64
SELECT e.event_id, e.start_at, e.end_at, e.timezone, e.title_override, e.is_hidden,
       e.generated_cover_media_item_id, e.cover_override_media_item_id
FROM events e
WHERE e.event_id = sqlc.arg(event_id) AND e.owner_id = sqlc.arg(owner_id) AND e.status = 'active';

-- name: ListEventIDs :many
-- A page of the owner's active events that hold a member of kind photo,
-- video or live_photo (with an active occurrence in the Repository when one is
-- named), newest first, after the cursor's event when one is given (legacy:
-- ListIDs, commands.go:34-69). An empty repository or cursor is none. The CROSS
-- JOINs start each EXISTS at the event's own members: without statistics, which
-- a catalog has only after its first clean stop, SQLite starts at the library.
-- param include_hidden: int64
-- param repository_id: string
-- param after_event_id: string
-- param after_start_at: int64
-- param page_limit: int64
SELECT e.event_id FROM events e
WHERE e.owner_id = sqlc.arg(owner_id) AND e.status = 'active' AND (sqlc.arg(include_hidden) OR e.is_hidden = 0)
  AND EXISTS (
    SELECT 1 FROM event_media_items emi
    CROSS JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
    WHERE emi.event_id = e.event_id AND emi.owner_id = e.owner_id
      AND mi.media_kind IN ('photo', 'video', 'live_photo')
      AND (sqlc.arg(repository_id) = '' OR EXISTS (
        SELECT 1 FROM media_item_assets scoped_membership
        CROSS JOIN active_asset_occurrences occurrence ON occurrence.asset_id = scoped_membership.asset_id
        WHERE scoped_membership.media_item_id = mi.media_item_id AND occurrence.repository_id = sqlc.arg(repository_id))))
  AND (sqlc.arg(after_event_id) = '' OR e.start_at < sqlc.arg(after_start_at)
       OR (e.start_at = sqlc.arg(after_start_at) AND e.event_id < sqlc.arg(after_event_id)))
ORDER BY e.start_at DESC, e.event_id DESC LIMIT sqlc.arg(page_limit);

-- name: CountEvents :one
-- How many events ListEventIDs lists over all its pages.
-- param include_hidden: int64
-- param repository_id: string
-- column total: int64
SELECT COUNT(*) AS total FROM events e
WHERE e.owner_id = sqlc.arg(owner_id) AND e.status = 'active' AND (sqlc.arg(include_hidden) OR e.is_hidden = 0)
  AND EXISTS (
    SELECT 1 FROM event_media_items emi
    CROSS JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
    WHERE emi.event_id = e.event_id AND emi.owner_id = e.owner_id
      AND mi.media_kind IN ('photo', 'video', 'live_photo')
      AND (sqlc.arg(repository_id) = '' OR EXISTS (
        SELECT 1 FROM media_item_assets scoped_membership
        CROSS JOIN active_asset_occurrences occurrence ON occurrence.asset_id = scoped_membership.asset_id
        WHERE scoped_membership.media_item_id = mi.media_item_id AND occurrence.repository_id = sqlc.arg(repository_id))));

-- name: OrderedEventAssets :many
-- The members of kind photo, video or live_photo held under the id as sent, or
-- under its redirect's target, with each one's representative Asset, in
-- position order (legacy: orderedAssetsWith, resolver.go:224-262; the id is
-- not resolved: any id that holds none lists nothing).
-- column asset_id: *string
WITH resolved AS (
  SELECT CASE WHEN e.status = 'redirected' THEN er.new_event_id ELSE e.event_id END AS event_id
  FROM events e
  LEFT JOIN event_redirects er ON er.old_event_id = e.event_id AND er.owner_id = e.owner_id
  WHERE e.event_id = sqlc.arg(event_id) AND e.owner_id = sqlc.arg(owner_id)
)
SELECT emi.position, emi.media_item_id,
       COALESCE(
         CASE WHEN primary_asset.lifecycle_state = 'active' THEN primary_asset.asset_id END,
         (SELECT a.asset_id FROM media_item_assets mia JOIN assets a ON a.asset_id = mia.asset_id
          WHERE mia.media_item_id = emi.media_item_id AND a.owner_id = emi.owner_id AND a.lifecycle_state = 'active'
          ORDER BY mia.position, mia.asset_id LIMIT 1)
       ) AS asset_id
FROM event_media_items emi
JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
LEFT JOIN assets primary_asset ON primary_asset.asset_id = mi.primary_asset_id AND primary_asset.owner_id = emi.owner_id
WHERE emi.event_id = (SELECT r.event_id FROM resolved r) AND emi.owner_id = sqlc.arg(owner_id)
  AND mi.media_kind IN ('photo', 'video', 'live_photo')
ORDER BY emi.position, emi.media_item_id;

-- name: OrderedEventAssetsInRepository :many
-- OrderedEventAssets of the members with an active occurrence in the
-- Repository (legacy: orderedAssetsScopedWith, resolver.go:264-300). The CROSS
-- JOIN is that of ListEventIDs.
-- column asset_id: *string
WITH resolved AS (
  SELECT CASE WHEN e.status = 'redirected' THEN er.new_event_id ELSE e.event_id END AS event_id
  FROM events e
  LEFT JOIN event_redirects er ON er.old_event_id = e.event_id AND er.owner_id = e.owner_id
  WHERE e.event_id = sqlc.arg(event_id) AND e.owner_id = sqlc.arg(owner_id)
)
SELECT emi.position, emi.media_item_id,
       COALESCE(
         CASE WHEN primary_asset.lifecycle_state = 'active' THEN primary_asset.asset_id END,
         (SELECT a.asset_id FROM media_item_assets mia JOIN assets a ON a.asset_id = mia.asset_id
          WHERE mia.media_item_id = emi.media_item_id AND a.owner_id = emi.owner_id AND a.lifecycle_state = 'active'
          ORDER BY mia.position, mia.asset_id LIMIT 1)
       ) AS asset_id
FROM event_media_items emi
JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
LEFT JOIN assets primary_asset ON primary_asset.asset_id = mi.primary_asset_id AND primary_asset.owner_id = emi.owner_id
WHERE emi.event_id = (SELECT r.event_id FROM resolved r) AND emi.owner_id = sqlc.arg(owner_id)
  AND mi.media_kind IN ('photo', 'video', 'live_photo')
  AND EXISTS (SELECT 1 FROM media_item_assets scoped_membership
              CROSS JOIN active_asset_occurrences occurrence ON occurrence.asset_id = scoped_membership.asset_id
              WHERE scoped_membership.media_item_id = mi.media_item_id AND occurrence.repository_id = sqlc.arg(repository_id))
ORDER BY emi.position, emi.media_item_id;

-- name: EventFrames :many
-- What the contact sheet of an event is chosen from (Frames): its span of time
-- is cut into 24 equal parts, and each gives its four best members of kind
-- photo, video or live_photo whose primary Asset is active and has a thumbnail
-- (with an active occurrence in the Repository when one is named): the cover,
-- then the liked, then the highest rated.
-- param repository_id: string
-- param cover_asset_id: string
-- param start_at: int64
-- param end_at: int64
-- column taken: int64
-- column liked: int64
-- column rating: int64
WITH member AS (
  SELECT a.asset_id, COALESCE(a.taken_time, a.upload_time) AS taken, COALESCE(a.liked, 0) AS liked, COALESCE(a.rating, 0) AS rating,
    CAST(a.asset_id = sqlc.arg(cover_asset_id) AS INTEGER) AS cover,
    (MIN(MAX(COALESCE(a.taken_time, a.upload_time), sqlc.arg(start_at)), sqlc.arg(end_at)) - sqlc.arg(start_at)) * 24 / (sqlc.arg(end_at) - sqlc.arg(start_at) + 1) AS part
  FROM event_media_items emi
  CROSS JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
  CROSS JOIN assets a ON a.asset_id = mi.primary_asset_id AND a.lifecycle_state = 'active'
  WHERE emi.event_id = sqlc.arg(event_id) AND emi.owner_id = sqlc.arg(owner_id)
    AND mi.media_kind IN ('photo', 'video', 'live_photo')
    AND EXISTS (SELECT 1 FROM thumbnails th WHERE th.asset_id = a.asset_id AND th.size = 'small')
    AND (sqlc.arg(repository_id) = '' OR EXISTS (
      SELECT 1 FROM media_item_assets scoped_membership
      CROSS JOIN active_asset_occurrences occurrence ON occurrence.asset_id = scoped_membership.asset_id
      WHERE scoped_membership.media_item_id = mi.media_item_id AND occurrence.repository_id = sqlc.arg(repository_id)))
),
ranked AS (
  SELECT asset_id, taken, liked, rating,
    ROW_NUMBER() OVER (PARTITION BY part ORDER BY cover DESC, liked DESC, rating DESC, taken, asset_id) AS rn
  FROM member
)
SELECT asset_id, taken, liked, rating FROM ranked
WHERE rn <= 4
ORDER BY taken, asset_id;

-- name: EventPlaces :many
-- The named places the members of an event were taken at, the one with the
-- most members first (in the Repository when one is named). A place is named as
-- the list of places names it: its city, else its region, country or label,
-- in any case.
-- param repository_id: string
-- param max_places: int64
-- column name: string
-- column members: int64
SELECT CAST(MIN(named.name) AS TEXT) AS name, COUNT(DISTINCT named.media_item_id) AS members
FROM (
  SELECT emi.media_item_id, COALESCE(NULLIF(TRIM(lc.city), ''), NULLIF(TRIM(lc.region), ''), NULLIF(TRIM(lc.country), ''), NULLIF(TRIM(lc.label), '')) AS name
  FROM event_media_items emi
  CROSS JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
  CROSS JOIN assets a ON a.asset_id = mi.primary_asset_id AND a.lifecycle_state = 'active'
  CROSS JOIN location_cluster_assets lca ON lca.asset_id = a.asset_id
  CROSS JOIN location_clusters lc ON lc.cluster_id = lca.cluster_id AND lc.owner_id = emi.owner_id
  WHERE emi.event_id = sqlc.arg(event_id) AND emi.owner_id = sqlc.arg(owner_id)
    AND mi.media_kind IN ('photo', 'video', 'live_photo')
    AND lc.geocode_status IN ('resolved', 'cached')
    AND (sqlc.arg(repository_id) = '' OR lc.repository_id = sqlc.arg(repository_id))
) named
WHERE named.name IS NOT NULL
GROUP BY lower(named.name) ORDER BY members DESC, name LIMIT sqlc.arg(max_places);

-- name: EventRoute :many
-- Where the members held under the id as sent, or under its redirect's target,
-- were taken, in the order they were: of each member the primary Asset, else
-- the first component, that is active and has a position and a capture time.
-- column latitude: float64
-- column longitude: float64
WITH resolved AS (
  SELECT CASE WHEN e.status = 'redirected' THEN er.new_event_id ELSE e.event_id END AS event_id
  FROM events e
  LEFT JOIN event_redirects er ON er.old_event_id = e.event_id AND er.owner_id = e.owner_id
  WHERE e.event_id = sqlc.arg(event_id) AND e.owner_id = sqlc.arg(owner_id)
)
SELECT a.gps_latitude AS latitude, a.gps_longitude AS longitude
FROM event_media_items emi
CROSS JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
CROSS JOIN assets a ON a.asset_id = (
  SELECT c.asset_id FROM media_item_assets mia CROSS JOIN assets c ON c.asset_id = mia.asset_id
  WHERE mia.media_item_id = mi.media_item_id AND c.lifecycle_state = 'active'
    AND c.gps_latitude IS NOT NULL AND c.gps_longitude IS NOT NULL AND c.taken_time IS NOT NULL
  ORDER BY mia.asset_id = mi.primary_asset_id DESC, mia.position, mia.asset_id LIMIT 1)
WHERE emi.event_id = (SELECT r.event_id FROM resolved r) AND emi.owner_id = sqlc.arg(owner_id)
  AND mi.media_kind IN ('photo', 'video', 'live_photo')
ORDER BY a.taken_time, emi.position, emi.media_item_id;

-- name: EventMediaOfAsset :one
-- The media item of kind photo, video or live_photo of the owner that holds the
-- Asset (legacy: AddAssets, service.go:1033-1043); a miss is no such item.
SELECT mi.media_item_id FROM media_items mi
JOIN media_item_assets mia ON mia.media_item_id = mi.media_item_id
WHERE mia.asset_id = sqlc.arg(asset_id) AND mi.owner_id = sqlc.arg(owner_id)
  AND mi.media_kind IN ('photo', 'video', 'live_photo');

-- name: EventPersonRelations :many
-- The people of an event: per face cluster of the owner, the distinct members
-- with a face of it (legacy: ForEvent, relations.go:59-67).
-- column media_count: int64
SELECT fc.cluster_id, count(DISTINCT emi.media_item_id) AS media_count
FROM event_media_items emi
JOIN media_item_assets mia ON mia.media_item_id = emi.media_item_id
JOIN face_items fi ON fi.asset_id = mia.asset_id
JOIN face_cluster_members fcm ON fcm.face_id = fi.id
JOIN face_clusters fc ON fc.cluster_id = fcm.cluster_id AND fc.owner_id = emi.owner_id
WHERE emi.event_id = sqlc.arg(event_id) AND emi.owner_id = sqlc.arg(owner_id)
GROUP BY fc.cluster_id ORDER BY fc.cluster_id;

-- name: EventLocationRelations :many
-- The location cells of an event: per Repository and seven-character geohash
-- of a member's primary Asset with an active occurrence there, the distinct
-- members (legacy: ForEvent, relations.go:77-86).
-- column media_count: int64
SELECT r.repo_id, a.gps_geohash_7, count(DISTINCT emi.media_item_id) AS media_count
FROM event_media_items emi
JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
JOIN assets a ON a.asset_id = mi.primary_asset_id AND a.owner_id = emi.owner_id
JOIN active_asset_occurrences occurrence ON occurrence.asset_id = a.asset_id
JOIN repositories r ON r.repo_id = occurrence.repository_id
WHERE emi.event_id = sqlc.arg(event_id) AND emi.owner_id = sqlc.arg(owner_id) AND a.gps_geohash_7 IS NOT NULL
GROUP BY r.repo_id, a.gps_geohash_7 ORDER BY r.repo_id, a.gps_geohash_7;

-- name: PersonOfOwner :one
-- A face cluster of the owner (legacy: ForPerson, relations.go:110-117).
SELECT 1 AS found FROM face_clusters WHERE cluster_id = sqlc.arg(cluster_id) AND owner_id = sqlc.arg(owner_id);

-- name: PersonEvents :many
-- The active events of the owner with a member that holds a face of the
-- person, newest first (legacy: ForPerson, relations.go:120-130).
-- column media_count: int64
SELECT e.event_id, count(DISTINCT emi.media_item_id) AS media_count
FROM face_clusters fc
JOIN face_cluster_members fcm ON fcm.cluster_id = fc.cluster_id
JOIN face_items fi ON fi.id = fcm.face_id
JOIN media_item_assets mia ON mia.asset_id = fi.asset_id
JOIN event_media_items emi ON emi.media_item_id = mia.media_item_id AND emi.owner_id = fc.owner_id
JOIN events e ON e.event_id = emi.event_id AND e.owner_id = emi.owner_id AND e.status = 'active'
WHERE fc.cluster_id = sqlc.arg(cluster_id) AND fc.owner_id = sqlc.arg(owner_id)
GROUP BY e.event_id ORDER BY e.start_at DESC, e.event_id DESC;

-- name: PersonCoOccurrences :many
-- The other people of the owner who appear in an active event with the
-- person, with the number of such events (legacy: ForPerson,
-- relations.go:149-167).
-- column event_count: int64
SELECT other.cluster_id, count(DISTINCT emi.event_id) AS event_count
FROM face_clusters subject
JOIN face_cluster_members subject_member ON subject_member.cluster_id = subject.cluster_id
JOIN face_items subject_face ON subject_face.id = subject_member.face_id
JOIN media_item_assets subject_mia ON subject_mia.asset_id = subject_face.asset_id
JOIN event_media_items emi ON emi.media_item_id = subject_mia.media_item_id AND emi.owner_id = subject.owner_id
JOIN events e ON e.event_id = emi.event_id AND e.owner_id = emi.owner_id AND e.status = 'active'
JOIN event_media_items peer_emi ON peer_emi.event_id = e.event_id AND peer_emi.owner_id = e.owner_id
JOIN media_item_assets peer_mia ON peer_mia.media_item_id = peer_emi.media_item_id
JOIN face_items peer_face ON peer_face.asset_id = peer_mia.asset_id
JOIN face_cluster_members peer_member ON peer_member.face_id = peer_face.id
JOIN face_clusters other ON other.cluster_id = peer_member.cluster_id AND other.owner_id = subject.owner_id
WHERE subject.cluster_id = sqlc.arg(cluster_id) AND subject.owner_id = sqlc.arg(owner_id) AND other.cluster_id <> subject.cluster_id
GROUP BY other.cluster_id ORDER BY other.cluster_id;
