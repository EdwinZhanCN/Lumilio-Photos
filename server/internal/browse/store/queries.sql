-- The static statements of the browse store (DESIGN 6.2, amendment 482). Each
-- block is named after the store function that runs it. An owner_id parameter
-- is the owner filter a scope binds (ownerParam): NULL for every owner, the
-- user's id for one; a repository_id parameter is the Repository a read is
-- narrowed to, NULL for none. The gallery's statements (the eligible set, its
-- page, counts and timeline) are composed at run time and stay in query.go.

-- name: Rated :many
-- The active Assets with one rating, newest upload first (Rated; legacy:
-- assets_00.sql GetAssetsByRating).
-- param rating: int64
-- param owner_id: *int64
SELECT a.asset_id, a.owner_id, a.content_id, a.type, a.original_filename, a.mime_type, a.width, a.height, a.duration, a.upload_time,
  a.taken_time, a.capture_offset_minutes, a.lifecycle_state, a.specific_metadata, a.rating, a.liked, a.status, a.updated_at,
  a.gps_latitude, a.gps_longitude, a.gps_geohash_5, a.gps_geohash_7, a.colors
FROM assets a
WHERE a.lifecycle_state = 'active' AND a.rating = sqlc.arg(rating) AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
ORDER BY a.upload_time DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: Liked :many
-- The active liked Assets, newest upload first (Liked; legacy: assets_00.sql
-- GetLikedAssets).
-- param owner_id: *int64
SELECT a.asset_id, a.owner_id, a.content_id, a.type, a.original_filename, a.mime_type, a.width, a.height, a.duration, a.upload_time,
  a.taken_time, a.capture_offset_minutes, a.lifecycle_state, a.specific_metadata, a.rating, a.liked, a.status, a.updated_at,
  a.gps_latitude, a.gps_longitude, a.gps_geohash_5, a.gps_geohash_7, a.colors
FROM assets a
WHERE a.lifecycle_state = 'active' AND a.liked = 1 AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
ORDER BY a.upload_time DESC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: MapPointsCount :one
-- How many located active photos there are in the viewport (MapPoints;
-- legacy: assets_06.sql CountPhotoMapPoints). The viewport's bounds are all
-- four or none; west greater than east crosses the antimeridian.
-- param repository_id: *string
-- param owner_id: *int64
-- param south: *float64
-- param north: *float64
-- param west: *float64
-- param east: *float64
-- column total: int64
SELECT COUNT(*) AS total FROM assets a
WHERE a.lifecycle_state = 'active'
  AND a.type = 'PHOTO'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
  ))
  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND a.gps_latitude IS NOT NULL
  AND a.gps_longitude IS NOT NULL
  AND (sqlc.arg(south) IS NULL OR sqlc.arg(north) IS NULL OR (a.gps_latitude >= sqlc.arg(south) AND a.gps_latitude <= sqlc.arg(north)))
  AND (
    sqlc.arg(west) IS NULL OR sqlc.arg(east) IS NULL
    OR CASE WHEN sqlc.arg(west) <= sqlc.arg(east)
      THEN a.gps_longitude >= sqlc.arg(west) AND a.gps_longitude <= sqlc.arg(east)
      ELSE a.gps_longitude >= sqlc.arg(west) OR a.gps_longitude <= sqlc.arg(east)
    END
  );

-- name: MapPoints :many
-- One page of the located active photos in the viewport, newest first
-- (MapPoints; legacy: assets_07.sql GetPhotoMapPoints), each with the name of
-- its place once the place has one, as the list of places names it.
-- param repository_id: *string
-- param owner_id: *int64
-- param south: *float64
-- param north: *float64
-- param west: *float64
-- param east: *float64
-- column upload_time: db.Time
-- column taken_time: db.Time
-- column place_name: *string
WITH page AS (
  SELECT a.asset_id, a.original_filename, a.upload_time, a.taken_time, a.gps_latitude, a.gps_longitude
  FROM assets a
  WHERE a.lifecycle_state = 'active'
    AND a.type = 'PHOTO'
    AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
      SELECT 1 FROM active_asset_occurrences occurrence
      WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
    ))
    AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
    AND a.gps_latitude IS NOT NULL
    AND a.gps_longitude IS NOT NULL
    AND (sqlc.arg(south) IS NULL OR sqlc.arg(north) IS NULL OR (a.gps_latitude >= sqlc.arg(south) AND a.gps_latitude <= sqlc.arg(north)))
    AND (
      sqlc.arg(west) IS NULL OR sqlc.arg(east) IS NULL
      OR CASE WHEN sqlc.arg(west) <= sqlc.arg(east)
        THEN a.gps_longitude >= sqlc.arg(west) AND a.gps_longitude <= sqlc.arg(east)
        ELSE a.gps_longitude >= sqlc.arg(west) OR a.gps_longitude <= sqlc.arg(east)
      END
    )
  ORDER BY COALESCE(a.taken_time, a.upload_time) DESC
  LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset)
)
SELECT page.asset_id, page.original_filename, page.upload_time, page.taken_time, page.gps_latitude, page.gps_longitude,
       (SELECT COALESCE(NULLIF(TRIM(lc.city), ''), NULLIF(TRIM(lc.region), ''), NULLIF(TRIM(lc.country), ''), NULLIF(TRIM(lc.label), ''))
        FROM location_cluster_assets lca CROSS JOIN location_clusters lc ON lc.cluster_id = lca.cluster_id
        WHERE lca.asset_id = page.asset_id AND lc.geocode_status IN ('resolved', 'cached')
        ORDER BY lc.cluster_id LIMIT 1) AS place_name
FROM page
ORDER BY COALESCE(page.taken_time, page.upload_time) DESC;

-- name: TagSummaries :many
-- The tag vocabulary with usage counts and covers, most used first; the same
-- tag is a row for each source (TagSummaries; legacy: tags.sql
-- GetTagSummaries).
-- param owner_id: *int64
-- param repository_id: *string
-- param source: *string
-- param text: *string
-- column asset_count: int64
-- column cover_asset_id: *string
-- column last_used_at: db.Time
WITH ranked AS (
  SELECT
    t.tag_id, t.tag_name, at.source, a.asset_id, a.taken_time, a.upload_time,
    ROW_NUMBER() OVER (
      PARTITION BY t.tag_id, at.source
      ORDER BY COALESCE(a.taken_time, a.upload_time) DESC, a.asset_id DESC
    ) AS cover_rank
  FROM asset_tags at
  JOIN tags t ON t.tag_id = at.tag_id
  JOIN assets a ON a.asset_id = at.asset_id
  WHERE a.lifecycle_state = 'active'
    AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
    AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
      SELECT 1 FROM active_asset_occurrences occurrence
      WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
    ))
    AND (sqlc.arg(source) IS NULL OR at.source = sqlc.arg(source))
    AND (sqlc.arg(text) IS NULL OR t.tag_name LIKE '%' || sqlc.arg(text) || '%')
)
SELECT
  t.tag_id, t.tag_name, t.source,
  COUNT(DISTINCT a.asset_id) AS asset_count,
  MAX(CASE WHEN t.cover_rank = 1 THEN a.asset_id END) AS cover_asset_id,
  MAX(COALESCE(a.taken_time, a.upload_time)) AS last_used_at
FROM ranked AS t
JOIN assets a ON a.asset_id = t.asset_id
GROUP BY t.tag_id, t.tag_name, t.source
ORDER BY asset_count DESC, t.tag_name ASC
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: RepositoryName :one
-- The name of a Repository (repositoryName); an absolute host path is never
-- read here.
SELECT name FROM repositories WHERE repo_id = sqlc.arg(repo_id);

-- name: Folders :many
-- The immediate child folders of parent with the counts of their
-- descendants, from the present files of the active Assets; .lumilio and
-- inbox are not folders (Folders; legacy: folders.sql
-- GetFolderChildSummaries).
-- param parent: string
-- param owner_id: *int64
-- param repository_id: *string
-- column child_name: string
-- column asset_count: int64
-- column photo_count: int64
-- column video_count: int64
-- column audio_count: int64
-- column date_start: db.Time
-- column date_end: db.Time
-- column cover_asset_id: *string
WITH scoped AS (
  SELECT
    asset.asset_id, asset.type, asset.taken_time, asset.upload_time, node_path.repository_id,
    CASE
      WHEN sqlc.arg(parent) = '' THEN node_path.relative_path
      ELSE substr(node_path.relative_path, length(sqlc.arg(parent)) + 2)
    END AS remainder
  FROM assets asset
  JOIN active_asset_occurrence_paths node_path ON node_path.asset_id = asset.asset_id
  WHERE asset.lifecycle_state = 'active'
    AND (sqlc.arg(owner_id) IS NULL OR asset.owner_id = sqlc.arg(owner_id))
    AND (sqlc.arg(repository_id) IS NULL OR node_path.repository_id = sqlc.arg(repository_id))
    AND node_path.relative_path NOT LIKE '.lumilio/%'
    AND node_path.relative_path NOT LIKE 'inbox/%'
    AND (sqlc.arg(parent) = '' OR node_path.relative_path LIKE sqlc.arg(parent) || '/%')
),
child_folders AS (
  SELECT asset_id, type, taken_time, upload_time, repository_id, substr(remainder, 1, instr(remainder, '/') - 1) AS child_name
  FROM scoped
  WHERE remainder LIKE '%/%'
),
ranked AS (
  SELECT child_folders.*,
    ROW_NUMBER() OVER (
      PARTITION BY repository_id, child_name
      ORDER BY COALESCE(taken_time, upload_time) DESC, asset_id DESC
    ) AS cover_rank
  FROM child_folders
)
SELECT
  repository_id, child_name,
  COUNT(DISTINCT asset_id) AS asset_count,
  COUNT(DISTINCT asset_id) FILTER (WHERE type = 'PHOTO') AS photo_count,
  COUNT(DISTINCT asset_id) FILTER (WHERE type = 'VIDEO') AS video_count,
  COUNT(DISTINCT asset_id) FILTER (WHERE type = 'AUDIO') AS audio_count,
  MIN(COALESCE(taken_time, upload_time)) AS date_start,
  MAX(COALESCE(taken_time, upload_time)) AS date_end,
  MAX(CASE WHEN cover_rank = 1 THEN asset_id END) AS cover_asset_id
FROM ranked
GROUP BY repository_id, child_name
ORDER BY child_name ASC;

-- name: FolderSummary :one
-- The aggregate of one folder and all its descendants in one Repository
-- (FolderSummary; legacy: folders.sql GetFolderSummary). A folder with
-- nothing in it has zero counts.
-- param owner_id: *int64
-- param folder: string
-- column asset_count: int64
-- column photo_count: int64
-- column video_count: int64
-- column audio_count: int64
-- column date_start: db.Time
-- column date_end: db.Time
-- column cover_asset_id: *string
WITH scoped AS (
  SELECT
    asset.asset_id, asset.type, asset.taken_time, asset.upload_time,
    ROW_NUMBER() OVER (ORDER BY COALESCE(asset.taken_time, asset.upload_time) DESC, asset.asset_id DESC) AS cover_rank
  FROM assets asset
  JOIN active_asset_occurrence_paths node_path
    ON node_path.asset_id = asset.asset_id AND node_path.repository_id = sqlc.arg(repository_id)
  WHERE asset.lifecycle_state = 'active'
    AND (sqlc.arg(owner_id) IS NULL OR asset.owner_id = sqlc.arg(owner_id))
    AND node_path.relative_path NOT LIKE '.lumilio/%'
    AND node_path.relative_path NOT LIKE 'inbox/%'
    AND (sqlc.arg(folder) = '' OR node_path.relative_path LIKE sqlc.arg(folder) || '/%')
)
SELECT
  COUNT(DISTINCT asset_id) AS asset_count,
  COUNT(DISTINCT asset_id) FILTER (WHERE type = 'PHOTO') AS photo_count,
  COUNT(DISTINCT asset_id) FILTER (WHERE type = 'VIDEO') AS video_count,
  COUNT(DISTINCT asset_id) FILTER (WHERE type = 'AUDIO') AS audio_count,
  MIN(COALESCE(taken_time, upload_time)) AS date_start,
  MAX(COALESCE(taken_time, upload_time)) AS date_end,
  MAX(CASE WHEN cover_rank = 1 THEN asset_id END) AS cover_asset_id
FROM scoped;

-- name: CameraModels :many
-- The distinct camera models of the active Assets that SQLite gives as TEXT,
-- sorted (FilterOptions; legacy: assets_00.sql GetDistinctCameraModels, whose
-- service kept the values its driver handed back as a Go string: a JSON text,
-- and an array or object, which json_extract gives as its JSON text; a number
-- or boolean is dropped).
-- param owner_id: *int64
-- column camera_model: string
SELECT DISTINCT json_extract(a.specific_metadata, char(36) || '.camera_model') AS camera_model FROM assets a
WHERE a.lifecycle_state = 'active' AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND typeof(json_extract(a.specific_metadata, char(36) || '.camera_model')) = 'text'
  AND json_extract(a.specific_metadata, char(36) || '.camera_model') != ''
ORDER BY camera_model;

-- name: LensModels :many
-- The distinct lens models of the active Assets that SQLite gives as TEXT,
-- sorted (FilterOptions; legacy: assets_00.sql GetDistinctLenses, whose service
-- kept the values its driver handed back as a Go string, as CameraModels).
-- param owner_id: *int64
-- column lens_model: string
SELECT DISTINCT json_extract(a.specific_metadata, char(36) || '.lens_model') AS lens_model FROM assets a
WHERE a.lifecycle_state = 'active' AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND typeof(json_extract(a.specific_metadata, char(36) || '.lens_model')) = 'text'
  AND json_extract(a.specific_metadata, char(36) || '.lens_model') != ''
ORDER BY lens_model;

-- name: PlaceAssets :many
-- The active Assets of the resolved location clusters a place names: its name
-- is the first non-blank of city, region, country and label, compared with its
-- region and country in lower case (PlaceAssets; legacy: locations.sql
-- ListAssetIDsByPlaceKey).
-- param repository_id: *string
-- param owner_id: *int64
-- param name: string
-- param region: string
-- param country: string
SELECT DISTINCT a.asset_id
FROM location_clusters lc
JOIN location_cluster_assets lca ON lca.cluster_id = lc.cluster_id
JOIN assets a ON a.asset_id = lca.asset_id
WHERE lc.geocode_status IN ('resolved', 'cached')
  AND a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR lc.repository_id = sqlc.arg(repository_id))
  AND (sqlc.arg(owner_id) IS NULL OR lc.owner_id = sqlc.arg(owner_id))
  AND lower(COALESCE(NULLIF(TRIM(lc.city), ''), NULLIF(TRIM(lc.region), ''), NULLIF(TRIM(lc.country), ''), NULLIF(TRIM(lc.label), ''))) = sqlc.arg(name)
  AND lower(COALESCE(NULLIF(TRIM(lc.region), ''), '')) = sqlc.arg(region)
  AND lower(COALESCE(NULLIF(TRIM(lc.country), ''), '')) = sqlc.arg(country);

-- name: EventAssets :many
-- The Assets of an Event, one for each media item of an eligible kind: the
-- primary Asset when it is active, else the first active component; a
-- redirected Event is followed one hop, with no check of its target
-- (EventAssets; legacy: event/resolver.go orderedAssetsWith).
-- param event_id: string
-- param owner_id: int64
-- column asset_id: *string
WITH resolved AS (
  SELECT CASE WHEN e.status = 'redirected' THEN er.new_event_id ELSE e.event_id END AS event_id
  FROM events e
  LEFT JOIN event_redirects er
    ON er.old_event_id = e.event_id AND er.owner_id = e.owner_id
  WHERE e.event_id = sqlc.arg(event_id) AND e.owner_id = sqlc.arg(owner_id)
)
SELECT emi.position, emi.media_item_id,
       COALESCE(
         CASE WHEN primary_asset.lifecycle_state = 'active' THEN primary_asset.asset_id END,
         (
           SELECT a.asset_id
           FROM media_item_assets mia
           JOIN assets a ON a.asset_id = mia.asset_id
           WHERE mia.media_item_id = emi.media_item_id
             AND a.owner_id = emi.owner_id AND a.lifecycle_state = 'active'
           ORDER BY mia.position, mia.asset_id
           LIMIT 1
         )
       ) AS asset_id
FROM event_media_items emi
JOIN media_items mi
  ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
LEFT JOIN assets primary_asset
  ON primary_asset.asset_id = mi.primary_asset_id AND primary_asset.owner_id = emi.owner_id
WHERE emi.event_id = (SELECT event_id FROM resolved)
  AND emi.owner_id = sqlc.arg(owner_id)
  AND mi.media_kind IN ('photo', 'video', 'live_photo')
ORDER BY emi.position, emi.media_item_id;

-- name: FocalLengths :many
-- Photos by focal length, the most used first, at most 50 (Stats.FocalLengths;
-- legacy: stats_00.sql GetFocalLengthDistribution). Only numeric lengths are
-- counted. The statistics are read in the caller's scope: owner_id is the
-- user's for a user, NULL for an administrator (DESIGN 6.3, amendment 567).
-- param repository_id: *string
-- param owner_id: *int64
-- column focal_length: float64
-- column count: int64
SELECT json_extract(a.specific_metadata, char(36) || '.focal_length') AS focal_length, COUNT(*) AS count
FROM assets a
WHERE a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
  ))
  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND json_type(a.specific_metadata, char(36) || '.focal_length') IN ('integer', 'real')
  AND json_extract(a.specific_metadata, char(36) || '.focal_length') > 0
GROUP BY focal_length
ORDER BY count DESC
LIMIT 50;

-- name: CameraLenses :many
-- Photos by camera and lens, the most used first, at most limit
-- (Stats.CameraLenses; legacy: stats_01.sql GetCameraLensStats). The old
-- service read a model its driver did not hand back as a Go string as "".
-- camera_type and lens_type are the SQLite types of the grouped values:
-- json_extract gives a JSON text, array or object as TEXT and a number or
-- boolean as INTEGER or REAL, and GROUP BY never puts a TEXT value with a
-- number, so a group has one SQLite type, though it may join a JSON text with
-- an array or object of the same text (the old service reported that text).
-- param repository_id: *string
-- param owner_id: *int64
-- column camera_model: string
-- column lens_model: string
-- column camera_type: string
-- column lens_type: string
-- column count: int64
SELECT json_extract(a.specific_metadata, char(36) || '.camera_model') AS camera_model,
  json_extract(a.specific_metadata, char(36) || '.lens_model') AS lens_model,
  MIN(typeof(json_extract(a.specific_metadata, char(36) || '.camera_model'))) AS camera_type,
  MIN(typeof(json_extract(a.specific_metadata, char(36) || '.lens_model'))) AS lens_type,
  COUNT(*) AS count
FROM assets a
WHERE a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
  ))
  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND json_extract(a.specific_metadata, char(36) || '.camera_model') IS NOT NULL
  AND json_extract(a.specific_metadata, char(36) || '.camera_model') != ''
  AND json_extract(a.specific_metadata, char(36) || '.lens_model') IS NOT NULL
  AND json_extract(a.specific_metadata, char(36) || '.lens_model') != ''
GROUP BY camera_model, lens_model
ORDER BY count DESC
LIMIT sqlc.arg(limit);

-- name: Hourly :many
-- Photos by hour of the day, UTC (Stats.Hourly; legacy: stats_02.sql
-- GetTimeDistributionHourly).
-- param repository_id: *string
-- param owner_id: *int64
-- column hour: int64
-- column count: int64
SELECT CAST(strftime('%H', COALESCE(a.taken_time, a.upload_time) / 1000000, 'unixepoch') AS INTEGER) AS hour, COUNT(*) AS count
FROM assets a
WHERE a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
  ))
  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND (a.taken_time IS NOT NULL OR a.upload_time IS NOT NULL)
GROUP BY hour
ORDER BY hour;

-- name: Monthly :many
-- Photos by month, the latest 24 months, newest first (Stats.Monthly; legacy:
-- stats_03.sql GetTimeDistributionMonthly).
-- param repository_id: *string
-- param owner_id: *int64
-- column month: *string
-- column count: int64
SELECT strftime('%Y-%m', COALESCE(a.taken_time, a.upload_time) / 1000000, 'unixepoch') AS month, COUNT(*) AS count
FROM assets a
WHERE a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
  ))
  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND (a.taken_time IS NOT NULL OR a.upload_time IS NOT NULL)
GROUP BY month
ORDER BY month DESC
LIMIT 24;

-- name: DailyActivity :many
-- Photos per day between two instants in microseconds, both included
-- (Stats.DailyActivity; legacy: stats_04.sql GetDailyActivityHeatmap).
-- param repository_id: *string
-- param owner_id: *int64
-- param start_micros: int64
-- param end_micros: int64
-- column date: *string
-- column count: int64
SELECT strftime('%Y-%m-%d', COALESCE(a.taken_time, a.upload_time) / 1000000, 'unixepoch') AS date, COUNT(*) AS count
FROM assets a
WHERE a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
  ))
  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND (a.taken_time IS NOT NULL OR a.upload_time IS NOT NULL)
  AND COALESCE(a.taken_time, a.upload_time) >= sqlc.arg(start_micros)
  AND COALESCE(a.taken_time, a.upload_time) <= sqlc.arg(end_micros)
GROUP BY date
ORDER BY date;

-- name: AvailableYears :many
-- The years that have photos and how many, newest first (Stats.AvailableYears; legacy:
-- stats_05.sql GetAvailableYears).
-- param repository_id: *string
-- param owner_id: *int64
-- column year: int64
-- column count: int64
SELECT CAST(strftime('%Y', COALESCE(a.taken_time, a.upload_time) / 1000000, 'unixepoch') AS INTEGER) AS year, COUNT(*) AS count
FROM assets a
WHERE a.lifecycle_state = 'active'
  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (
    SELECT 1 FROM active_asset_occurrences occurrence
    WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)
  ))
  AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
  AND (a.taken_time IS NOT NULL OR a.upload_time IS NOT NULL)
GROUP BY year
ORDER BY year DESC;
