-- name: GetLocationProjectionState :one
SELECT *
FROM location_projection_state
WHERE repository_id = sqlc.arg('repository_id')
  AND owner_id = sqlc.arg('owner_id');

-- name: ListLocationProjectionScopes :many
SELECT repository_id, owner_id
FROM location_projection_state
WHERE sqlc.narg('repository_id') IS NULL
   OR repository_id = sqlc.narg('repository_id')
ORDER BY repository_id, owner_id;

-- name: ListPendingLocationProjectionScopes :many
SELECT repository_id, owner_id
FROM location_projection_state
WHERE source_revision > published_revision
  AND terminal_error IS NULL
ORDER BY updated_at, repository_id, owner_id
LIMIT sqlc.arg('limit');

-- name: LocationProjectionWorkPending :one
SELECT EXISTS (
  SELECT 1
  FROM location_projection_state
  WHERE source_revision > published_revision
    AND terminal_error IS NULL
) AS pending;

-- name: MarkLocationProjectionScopeDirty :execrows
UPDATE location_projection_state
SET source_revision = source_revision + 1,
    terminal_error = NULL,
    updated_at = sqlc.arg('updated_at')
WHERE repository_id = sqlc.arg('repository_id')
  AND owner_id = sqlc.arg('owner_id');

-- name: PublishLocationProjectionRevision :execrows
UPDATE location_projection_state
SET published_revision = sqlc.arg('source_revision'),
    updated_at = sqlc.arg('updated_at')
WHERE repository_id = sqlc.arg('repository_id')
  AND owner_id = sqlc.arg('owner_id')
  AND source_revision = sqlc.arg('source_revision');

-- name: ListDesiredLocationClusterMembersForScope :many
SELECT
  a.asset_id,
  a.gps_geohash_7 AS geohash,
  a.gps_latitude AS latitude,
  a.gps_longitude AS longitude
FROM assets a
JOIN (
  SELECT DISTINCT asset_id
  FROM active_asset_occurrences
  WHERE repository_id = sqlc.arg('repository_id')
) active_occurrence ON active_occurrence.asset_id = a.asset_id
WHERE a.owner_id = sqlc.arg('owner_id')
  AND a.lifecycle_state = 'active'
  AND a.type = 'PHOTO'
  AND a.gps_latitude IS NOT NULL
  AND a.gps_longitude IS NOT NULL
  AND a.gps_geohash_7 IS NOT NULL
ORDER BY a.gps_geohash_7, a.asset_id;

-- name: ListStoredLocationClustersForScope :many
SELECT *
FROM location_clusters
WHERE repository_id = sqlc.arg('repository_id')
  AND owner_id = sqlc.arg('owner_id')
ORDER BY geohash, cluster_id;

-- name: ListStoredLocationClusterAssetsForScope :many
SELECT cluster.cluster_id, membership.asset_id
FROM location_clusters cluster
JOIN location_cluster_assets membership
  ON membership.cluster_id = cluster.cluster_id
WHERE cluster.repository_id = sqlc.arg('repository_id')
  AND cluster.owner_id = sqlc.arg('owner_id')
ORDER BY cluster.geohash, membership.asset_id;

-- name: InsertLocationClusterAsset :execrows
INSERT INTO location_cluster_assets (cluster_id, asset_id, created_at)
VALUES (
  sqlc.arg('cluster_id'),
  sqlc.arg('asset_id'),
  sqlc.arg('created_at')
)
ON CONFLICT (cluster_id, asset_id) DO NOTHING;

-- name: DeleteLocationClusterAsset :execrows
DELETE FROM location_cluster_assets
WHERE cluster_id = sqlc.arg('cluster_id')
  AND asset_id = sqlc.arg('asset_id');

-- name: UpdateLocationClusterTopology :execrows
UPDATE location_clusters
SET centroid_latitude = sqlc.arg('centroid_latitude'),
    centroid_longitude = sqlc.arg('centroid_longitude'),
    photo_count = sqlc.arg('photo_count'),
    label = NULL,
    country = NULL,
    region = NULL,
    city = NULL,
    provider = sqlc.narg('provider'),
    geocode_status = sqlc.arg('geocode_status'),
    geocoded_at = NULL,
    geocode_attempt_count = 0,
    geocode_next_attempt_at = NULL,
    updated_at = sqlc.arg('updated_at')
WHERE cluster_id = sqlc.arg('cluster_id');

-- name: DeleteLocationClusterIfEmpty :execrows
DELETE FROM location_clusters
WHERE cluster_id = sqlc.arg('cluster_id')
  AND NOT EXISTS (
    SELECT 1
    FROM location_cluster_assets membership
    WHERE membership.cluster_id = location_clusters.cluster_id
  );

-- name: CreateLocationCluster :one
INSERT INTO location_clusters (
  cluster_id,
  owner_id,
  repository_id,
  geohash,
  precision,
  centroid_latitude,
  centroid_longitude,
  photo_count,
  provider,
  geocode_status,
  created_at,
  updated_at
)
VALUES (
  sqlc.arg('cluster_id'),
  sqlc.narg('owner_id'),
  sqlc.arg('repository_id'),
  sqlc.arg('geohash'),
  sqlc.arg('precision'),
  sqlc.arg('centroid_latitude'),
  sqlc.arg('centroid_longitude'),
  sqlc.arg('photo_count'),
  sqlc.narg('provider'),
  sqlc.arg('geocode_status'),
  sqlc.arg('created_at'),
  sqlc.arg('updated_at')
)
RETURNING *;

-- name: ListLocationClusters :many
SELECT *
FROM location_clusters
WHERE (sqlc.narg('repository_id') IS NULL OR repository_id = sqlc.narg('repository_id'))
  AND (sqlc.narg('owner_id') IS NULL OR owner_id = sqlc.narg('owner_id'))
  AND (sqlc.narg('geohash') IS NULL OR geohash = sqlc.narg('geohash'))
ORDER BY photo_count DESC, updated_at DESC, cluster_id DESC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: CountLocationClusters :one
SELECT COUNT(*) AS count
FROM location_clusters
WHERE (sqlc.narg('repository_id') IS NULL OR repository_id = sqlc.narg('repository_id'))
  AND (sqlc.narg('owner_id') IS NULL OR owner_id = sqlc.narg('owner_id'))
  AND (sqlc.narg('geohash') IS NULL OR geohash = sqlc.narg('geohash'));

-- name: ListPendingLocationClusters :many
SELECT *
FROM location_clusters
WHERE geocode_status = 'pending'
  AND (geocode_next_attempt_at IS NULL OR geocode_next_attempt_at <= sqlc.arg('now'))
  AND (sqlc.narg('repository_id') IS NULL OR repository_id = sqlc.narg('repository_id'))
  AND (sqlc.narg('owner_id') IS NULL OR owner_id = sqlc.narg('owner_id'))
ORDER BY photo_count DESC, updated_at DESC
LIMIT sqlc.arg('limit');

-- name: DisableUnresolvedLocationClusters :exec
UPDATE location_clusters
SET geocode_status = 'disabled',
    provider = 'disabled',
    geocode_attempt_count = 0,
    geocode_next_attempt_at = NULL
WHERE geocode_status IN ('pending', 'failed');

-- name: ResetLocationClustersForGeocodingSource :exec
UPDATE location_clusters
SET label = NULL,
    country = NULL,
    region = NULL,
    city = NULL,
    provider = NULL,
    geocode_status = 'pending',
    geocoded_at = NULL,
    geocode_attempt_count = 0,
    geocode_next_attempt_at = NULL
WHERE 1 = 1;

-- name: ResetLocationClustersForGeocodingUserAgent :exec
UPDATE location_clusters
SET geocode_status = CASE
        WHEN geocode_status IN ('disabled', 'failed') THEN 'pending'
        ELSE geocode_status
    END,
    geocode_attempt_count = 0,
    geocode_next_attempt_at = NULL
WHERE geocode_status IN ('pending', 'disabled', 'failed');

-- name: GetPendingLocationClusterSchedule :one
SELECT COUNT(*) AS pending_count,
       CASE WHEN EXISTS (
           SELECT 1
           FROM location_clusters
           WHERE geocode_status = 'pending'
             AND geocode_next_attempt_at IS NULL
       ) THEN 0 ELSE COALESCE(MIN(geocode_next_attempt_at), 0) END AS next_attempt_at
FROM location_clusters
WHERE geocode_status = 'pending';

-- name: GetReverseGeocodeCache :one
SELECT *
FROM reverse_geocode_cache
WHERE source_key = sqlc.arg('source_key')
  AND geohash = sqlc.arg('geohash')
  AND provider = sqlc.arg('provider')
  AND language = sqlc.arg('language')
  AND (expires_at IS NULL OR expires_at > sqlc.arg('now'));

-- name: UpsertReverseGeocodeCache :one
INSERT INTO reverse_geocode_cache (
  source_key,
  geohash,
  provider,
  language,
  latitude,
  longitude,
  label,
  country,
  region,
  city,
  raw_response,
  queried_at,
  expires_at
) VALUES (
  sqlc.arg('source_key'),
  sqlc.arg('geohash'),
  sqlc.arg('provider'),
  sqlc.arg('language'),
  sqlc.arg('latitude'),
  sqlc.arg('longitude'),
  sqlc.narg('label'),
  sqlc.narg('country'),
  sqlc.narg('region'),
  sqlc.narg('city'),
  sqlc.narg('raw_response'),
  sqlc.arg('queried_at'),
  sqlc.narg('expires_at')
)
ON CONFLICT (source_key, geohash) DO UPDATE
SET
  provider = EXCLUDED.provider,
  language = EXCLUDED.language,
  latitude = EXCLUDED.latitude,
  longitude = EXCLUDED.longitude,
  label = EXCLUDED.label,
  country = EXCLUDED.country,
  region = EXCLUDED.region,
  city = EXCLUDED.city,
  raw_response = EXCLUDED.raw_response,
  queried_at = EXCLUDED.queried_at,
  expires_at = EXCLUDED.expires_at
RETURNING *;

-- name: UpdateLocationClusterGeocodeIfRevision :execrows
UPDATE location_clusters
SET label = sqlc.narg('label'),
    country = sqlc.narg('country'),
    region = sqlc.narg('region'),
    city = sqlc.narg('city'),
    provider = sqlc.narg('provider'),
    geocode_status = sqlc.arg('geocode_status'),
    geocoded_at = sqlc.arg('geocoded_at'),
    geocode_attempt_count = sqlc.arg('geocode_attempt_count'),
    geocode_next_attempt_at = sqlc.narg('geocode_next_attempt_at')
WHERE cluster_id = sqlc.arg('cluster_id')
  AND EXISTS (
      SELECT 1 FROM settings
      WHERE id = 1 AND geocoding_revision = sqlc.arg('geocoding_revision')
  );

-- name: UpdateLocationClusterRetryIfRevision :execrows
UPDATE location_clusters
SET geocode_status = sqlc.arg('geocode_status'),
    geocode_attempt_count = sqlc.arg('geocode_attempt_count'),
    geocode_next_attempt_at = sqlc.narg('geocode_next_attempt_at'),
    geocoded_at = sqlc.arg('geocoded_at')
WHERE cluster_id = sqlc.arg('cluster_id')
  AND EXISTS (
      SELECT 1 FROM settings
      WHERE id = 1 AND geocoding_revision = sqlc.arg('geocoding_revision')
  );

-- name: ListNamedPlaces :many
WITH named_assets AS (
  SELECT
    a.asset_id,
    COALESCE(a.taken_time, a.upload_time) AS sort_time,
    lc.centroid_latitude,
    lc.centroid_longitude,
    COALESCE(NULLIF(TRIM(lc.city), ''), NULLIF(TRIM(lc.region), ''), NULLIF(TRIM(lc.country), ''), NULLIF(TRIM(lc.label), '')) AS place_name,
    COALESCE(NULLIF(TRIM(lc.region), ''), '') AS place_region,
    COALESCE(NULLIF(TRIM(lc.country), ''), '') AS place_country
  FROM location_clusters lc
  JOIN location_cluster_assets lca ON lca.cluster_id = lc.cluster_id
  JOIN assets a ON a.asset_id = lca.asset_id
  WHERE lc.geocode_status IN ('resolved', 'cached')
    AND a.lifecycle_state = 'active'
    AND (sqlc.narg('repository_id') IS NULL OR lc.repository_id = sqlc.narg('repository_id'))
    AND (sqlc.narg('owner_id') IS NULL OR lc.owner_id = sqlc.narg('owner_id'))
),
filtered AS (
  SELECT
    asset_id,
    sort_time,
    centroid_latitude,
    centroid_longitude,
    place_name,
    place_region,
    place_country,
    lower(place_name) AS name_key,
    lower(place_region) AS region_key,
    lower(place_country) AS country_key
  FROM named_assets
  WHERE place_name IS NOT NULL
    AND (
      sqlc.narg('query_pattern') IS NULL
      OR lower(place_name) LIKE sqlc.narg('query_pattern')
      OR lower(place_region) LIKE sqlc.narg('query_pattern')
      OR lower(place_country) LIKE sqlc.narg('query_pattern')
    )
),
dedup_assets AS (
  SELECT
    asset_id,
    MAX(sort_time) AS sort_time,
    AVG(centroid_latitude) AS lat,
    AVG(centroid_longitude) AS lng,
    MIN(place_name) AS place_name,
    MIN(place_region) AS place_region,
    MIN(place_country) AS place_country,
    name_key,
    region_key,
    country_key
  FROM filtered
  GROUP BY asset_id, name_key, region_key, country_key
),
ranked AS (
  SELECT
    *,
    ROW_NUMBER() OVER (
      PARTITION BY name_key, region_key, country_key
      ORDER BY sort_time DESC, asset_id DESC
    ) AS rn
  FROM dedup_assets
),
agg AS (
  SELECT
    name_key,
    region_key,
    country_key,
    MIN(place_name) AS name,
    MIN(place_region) AS region,
    MIN(place_country) AS country,
    COUNT(*) AS asset_count,
    AVG(lat) AS centroid_latitude,
    AVG(lng) AS centroid_longitude,
    MAX(sort_time) AS latest_taken_at
  FROM dedup_assets
  GROUP BY name_key, region_key, country_key
)
SELECT
  CAST(agg.name AS TEXT) AS name,
  CAST(agg.region AS TEXT) AS region,
  CAST(agg.country AS TEXT) AS country,
  CAST(agg.asset_count AS INTEGER) AS asset_count,
  cover.asset_id AS cover_asset_id,
  CAST(agg.centroid_latitude AS REAL) AS centroid_latitude,
  CAST(agg.centroid_longitude AS REAL) AS centroid_longitude,
  agg.latest_taken_at,
  CAST(COUNT(*) OVER() AS INTEGER) AS total_count
FROM agg
LEFT JOIN ranked cover
  ON cover.name_key = agg.name_key
  AND cover.region_key = agg.region_key
  AND cover.country_key = agg.country_key
  AND cover.rn = 1
ORDER BY agg.asset_count DESC, agg.latest_taken_at DESC, agg.name ASC
LIMIT sqlc.arg('limit') OFFSET sqlc.arg('offset');

-- name: ListAssetIDsByPlaceKey :many
SELECT DISTINCT a.asset_id
FROM location_clusters lc
JOIN location_cluster_assets lca ON lca.cluster_id = lc.cluster_id
JOIN assets a ON a.asset_id = lca.asset_id
WHERE lc.geocode_status IN ('resolved', 'cached')
  AND a.lifecycle_state = 'active'
  AND (sqlc.narg('repository_id') IS NULL OR lc.repository_id = sqlc.narg('repository_id'))
  AND (sqlc.narg('owner_id') IS NULL OR lc.owner_id = sqlc.narg('owner_id'))
  AND lower(COALESCE(NULLIF(TRIM(lc.city), ''), NULLIF(TRIM(lc.region), ''), NULLIF(TRIM(lc.country), ''), NULLIF(TRIM(lc.label), ''))) = sqlc.arg('name_key')
  AND lower(COALESCE(NULLIF(TRIM(lc.region), ''), '')) = sqlc.arg('region_key')
  AND lower(COALESCE(NULLIF(TRIM(lc.country), ''), '')) = sqlc.arg('country_key');
