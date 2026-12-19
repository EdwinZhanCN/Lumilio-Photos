-- name: ProjectionRow :one
-- The projection state of one scope (loadProjection).
SELECT source_revision, published_revision, terminal_error FROM location_projection_state WHERE repository_id = ?1 AND owner_id = ?2;

-- name: PublishProjection :execrows
-- The publish of a complete turn, fenced on the source revision it was
-- planned at (Projection.Commit; legacy: locations.sql:22-28).
UPDATE location_projection_state SET published_revision = sqlc.arg(source_revision), updated_at = sqlc.arg(updated_at)
	WHERE repository_id = sqlc.arg(repository_id) AND owner_id = sqlc.arg(owner_id) AND source_revision = sqlc.arg(source_revision);

-- name: ScopeReceipts :many
-- The rebuild receipts that name one scope (settleReceipts).
SELECT DISTINCT receipt_id FROM location_projection_receipt_scopes WHERE repository_id = ?1 AND owner_id = ?2 ORDER BY receipt_id;

-- name: ReceiptScopeLinks :many
-- The revision each scope of a receipt waits for and the one it published
-- (scopeLinks).
SELECT link.desired_revision, state.published_revision
	FROM location_projection_receipt_scopes link
	JOIN location_projection_state state ON state.repository_id = link.repository_id AND state.owner_id = link.owner_id
	WHERE link.receipt_id = ?1;

-- name: RebuildScopes :many
-- The scopes a rebuild request moves on (Projection.RequestRebuild).
-- param repository_id: *string
-- param owner_id: *int64
SELECT repository_id, owner_id FROM location_projection_state
	WHERE (sqlc.arg(repository_id) IS NULL OR repository_id = sqlc.arg(repository_id)) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id)) ORDER BY repository_id, owner_id;

-- name: LinkReceiptScope :exec
-- The link from a rebuild receipt to the revision a scope waits for.
INSERT INTO location_projection_receipt_scopes (receipt_id, repository_id, owner_id, desired_revision) VALUES (?1, ?2, ?3, ?4);

-- name: BumpProjection :exec
-- Source revision + 1 with the terminal error cleared (bump: rebuild-request
-- and mark-dirty).
UPDATE location_projection_state SET source_revision = source_revision + 1, terminal_error = NULL, updated_at = ?3
	WHERE repository_id = ?1 AND owner_id = ?2;

-- name: ProjectionSource :one
-- The source revision of one scope after a bump.
SELECT source_revision FROM location_projection_state WHERE repository_id = ?1 AND owner_id = ?2;

-- name: FailProjection :exec
-- The terminal failure of a scope at the delivery's source revision
-- (Projection.Fail; legacy: catalog_handlers.go:428).
UPDATE location_projection_state SET terminal_error = ?1, updated_at = ?2
	WHERE repository_id = ?3 AND owner_id = ?4 AND source_revision = ?5 AND published_revision < source_revision;

-- name: FailedProjections :many
-- At most limit scopes holding a terminal error (Projection.RetryTerminal).
-- param owner_id: *int64
SELECT repository_id, owner_id FROM location_projection_state
	WHERE terminal_error IS NOT NULL AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id)) LIMIT sqlc.arg(limit);

-- name: ClearProjectionFailure :exec
-- The retry of one scope: its terminal error cleared.
UPDATE location_projection_state SET terminal_error = NULL WHERE repository_id = ?1 AND owner_id = ?2;

-- name: DueProjections :many
-- The deriver's read (Projection.Derive; legacy: scheduler.go:337).
-- param owner_id: *int64
SELECT repository_id, owner_id, source_revision FROM location_projection_state
	WHERE source_revision > published_revision AND terminal_error IS NULL AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id))
	ORDER BY updated_at, repository_id, owner_id LIMIT sqlc.arg(limit);

-- name: ResolutionRow :one
-- The one row of the resolution pipeline (loadResolution).
SELECT source_revision, projection_version, applied_revision, terminal_error FROM location_resolution_pipeline_state WHERE scope = 'all';

-- name: RequestResolution :exec
-- The event request (Resolution.Request; legacy: RequestLocationResolutionTx).
INSERT INTO location_resolution_pipeline_state (scope, source_revision, projection_version, applied_revision, updated_at)
	VALUES ('all', ?1, 1, 0, ?2)
	ON CONFLICT (scope) DO UPDATE SET
		source_revision = MAX(location_resolution_pipeline_state.source_revision, excluded.source_revision),
		projection_version = location_resolution_pipeline_state.projection_version + 1,
		terminal_error = NULL,
		updated_at = excluded.updated_at;

-- name: FailResolution :exec
-- The terminal failure at the delivery's revision and version
-- (Resolution.Fail; legacy: catalog_handlers.go:418).
UPDATE location_resolution_pipeline_state SET terminal_error = ?1, updated_at = ?2
	WHERE scope = 'all' AND source_revision = ?3 AND projection_version = ?4 AND applied_revision < projection_version;

-- name: AdvanceResolution :exec
-- The applied revision moved to the version (Resolution.Commit).
UPDATE location_resolution_pipeline_state SET applied_revision = projection_version, terminal_error = NULL, updated_at = ?1
	WHERE scope = 'all' AND source_revision = ?2 AND projection_version = ?3 AND applied_revision < projection_version;

-- name: CountClusters :one
-- The count of the cluster list (Clusters.List; legacy: CountLocationClusters).
-- param repository_id: *string
-- param owner_id: *int64
-- param geohash: *string
SELECT COUNT(*) AS total FROM location_clusters
	WHERE (sqlc.arg(repository_id) IS NULL OR repository_id = sqlc.arg(repository_id)) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id)) AND (sqlc.arg(geohash) IS NULL OR geohash = sqlc.arg(geohash));

-- name: ClusterPage :many
-- A page of clusters, the biggest first (Clusters.List; legacy:
-- ListLocationClusters).
-- param repository_id: *string
-- param owner_id: *int64
-- param geohash: *string
SELECT cluster_id, owner_id, repository_id, geohash, precision, centroid_latitude, centroid_longitude, photo_count,
		label, country, region, city, provider, geocode_status, geocoded_at
	FROM location_clusters
	WHERE (sqlc.arg(repository_id) IS NULL OR repository_id = sqlc.arg(repository_id)) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id)) AND (sqlc.arg(geohash) IS NULL OR geohash = sqlc.arg(geohash))
	ORDER BY photo_count DESC, updated_at DESC, cluster_id DESC
	LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: NamedPlaces :many
-- The resolved and cached clusters grouped by the folded name, region and
-- country of their city (else region, country or label), each group's active
-- Assets counted once, the newest its cover, the centroids averaged
-- (Clusters.Places; legacy: ListNamedPlaces, places.go:75-153).
-- param repository_id: *string
-- param owner_id: *int64
-- param pattern: *string
-- column latest_taken_at: db.Time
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
    AND (sqlc.arg(repository_id) IS NULL OR lc.repository_id = sqlc.arg(repository_id))
    AND (sqlc.arg(owner_id) IS NULL OR lc.owner_id = sqlc.arg(owner_id))
),
filtered AS (
  SELECT
    asset_id, sort_time, centroid_latitude, centroid_longitude, place_name, place_region, place_country,
    lower(place_name) AS name_key,
    lower(place_region) AS region_key,
    lower(place_country) AS country_key
  FROM named_assets
  WHERE place_name IS NOT NULL
    AND (
      sqlc.arg(pattern) IS NULL
      OR lower(place_name) LIKE sqlc.arg(pattern)
      OR lower(place_region) LIKE sqlc.arg(pattern)
      OR lower(place_country) LIKE sqlc.arg(pattern)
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
    name_key, region_key, country_key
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
    name_key, region_key, country_key,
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
LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);

-- name: DesiredMembers :many
-- The active located PHOTOs of the owner with a present file in the
-- Repository (Clusters.Snapshot; legacy: loadLocationRebuildPlan).
SELECT a.asset_id, a.gps_geohash_7, a.gps_latitude, a.gps_longitude
	FROM assets a
	JOIN (SELECT DISTINCT asset_id FROM active_asset_occurrences WHERE repository_id = ?1) occurrence ON occurrence.asset_id = a.asset_id
	WHERE a.owner_id = ?2 AND a.lifecycle_state = 'active' AND a.type = 'PHOTO'
		AND a.gps_latitude IS NOT NULL AND a.gps_longitude IS NOT NULL AND a.gps_geohash_7 IS NOT NULL
	ORDER BY a.gps_geohash_7, a.asset_id;

-- name: StoredClusters :many
-- The stored clusters of a scope (Clusters.Snapshot).
SELECT cluster_id, geohash, photo_count, centroid_latitude, centroid_longitude
	FROM location_clusters WHERE repository_id = ?1 AND owner_id = ?2 ORDER BY geohash, cluster_id;

-- name: StoredMembers :many
-- The members of the stored clusters of a scope (Clusters.Snapshot).
SELECT cluster.cluster_id, membership.asset_id
	FROM location_clusters cluster
	JOIN location_cluster_assets membership ON membership.cluster_id = cluster.cluster_id
	WHERE cluster.repository_id = ?1 AND cluster.owner_id = ?2
	ORDER BY cluster.geohash, membership.asset_id;

-- name: PendingClusters :many
-- The pending clusters whose backoff has passed, the biggest first
-- (Clusters.Pending; legacy: ListPendingLocationClusters).
-- param owner_id: *int64
SELECT cluster_id, geohash, centroid_latitude, centroid_longitude, geocode_attempt_count
	FROM location_clusters
	WHERE geocode_status = 'pending' AND (geocode_next_attempt_at IS NULL OR geocode_next_attempt_at <= sqlc.arg(now))
		AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id))
	ORDER BY photo_count DESC, updated_at DESC LIMIT sqlc.arg(limit);

-- name: PendingSchedule :one
-- The pending clusters' count and the earliest next attempt, 0 when one is
-- eligible now or none waits (Clusters.Schedule; legacy:
-- GetPendingLocationClusterSchedule).
-- param owner_id: *int64
-- column next_attempt: int64
SELECT COUNT(*) AS pending,
		CASE WHEN EXISTS (SELECT 1 FROM location_clusters WHERE geocode_status = 'pending' AND geocode_next_attempt_at IS NULL AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id)))
			THEN 0 ELSE COALESCE(MIN(geocode_next_attempt_at), 0) END AS next_attempt
	FROM location_clusters WHERE geocode_status = 'pending' AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id));

-- name: ClusterState :one
-- The state and owner of one cluster (Clusters.load).
SELECT geocode_status, owner_id FROM location_clusters WHERE cluster_id = ?1;

-- name: ClusterStateByGeohash :one
-- The state of the scope's cluster of a geohash (applyMutations).
SELECT geocode_status FROM location_clusters WHERE owner_id = ?1 AND repository_id = ?2 AND geohash = ?3;

-- name: CreateCluster :exec
-- The event cluster-create (applyMutations).
-- param provider: *string
INSERT INTO location_clusters (cluster_id, owner_id, repository_id, geohash, precision, centroid_latitude, centroid_longitude,
		photo_count, provider, geocode_status, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?11);

-- name: DeleteClusterMember :exec
DELETE FROM location_cluster_assets WHERE cluster_id = ?1 AND asset_id = ?2;

-- name: InsertClusterMember :exec
INSERT INTO location_cluster_assets (cluster_id, asset_id, created_at) VALUES (?1, ?2, ?3)
	ON CONFLICT (cluster_id, asset_id) DO NOTHING;

-- name: DeleteEmptyCluster :execrows
-- The event cluster-emptied: the cluster goes only when it has no member.
DELETE FROM location_clusters WHERE cluster_id = ?1
	AND NOT EXISTS (SELECT 1 FROM location_cluster_assets membership WHERE membership.cluster_id = location_clusters.cluster_id);

-- name: UpdateClusterTopology :execrows
-- The event topology-update: new centroid and count, names cleared.
-- param provider: *string
UPDATE location_clusters SET centroid_latitude = ?1, centroid_longitude = ?2, photo_count = ?3,
		label = NULL, country = NULL, region = NULL, city = NULL, provider = ?4, geocode_status = ?5,
		geocoded_at = NULL, geocode_attempt_count = 0, geocode_next_attempt_at = NULL, updated_at = ?6
	WHERE cluster_id = ?7;

-- name: NameCluster :exec
-- The events cache-hit and provider-ok (applyResolved).
UPDATE location_clusters SET label = ?1, country = ?2, region = ?3, city = ?4, provider = ?5, geocode_status = ?6,
		geocoded_at = ?7, geocode_attempt_count = 0, geocode_next_attempt_at = NULL
	WHERE cluster_id = ?8;

-- name: AttemptCluster :exec
-- The events provider-retryable and provider-fatal (applyResolved).
UPDATE location_clusters SET geocode_status = ?1, geocode_attempt_count = ?2, geocode_next_attempt_at = ?3, geocoded_at = ?4
	WHERE cluster_id = ?5;

-- name: DisableClusters :exec
-- The event geocoding-disabled on the clusters of one state (legacy:
-- DisableUnresolvedLocationClusters).
-- param owner_id: *int64
UPDATE location_clusters SET geocode_status = sqlc.arg(to_status), provider = 'disabled', geocode_attempt_count = 0, geocode_next_attempt_at = NULL
	WHERE geocode_status = sqlc.arg(from_status) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id));

-- name: ResetClustersForSource :exec
-- The event source-changed on the clusters of one state (legacy:
-- ResetLocationClustersForGeocodingSource).
-- param owner_id: *int64
UPDATE location_clusters SET label = NULL, country = NULL, region = NULL, city = NULL, provider = NULL, geocode_status = sqlc.arg(to_status),
		geocoded_at = NULL, geocode_attempt_count = 0, geocode_next_attempt_at = NULL
	WHERE geocode_status = sqlc.arg(from_status) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id));

-- name: ResetClustersForUserAgent :exec
-- The event user-agent-changed on the clusters of one state (legacy:
-- ResetLocationClustersForGeocodingUserAgent).
-- param owner_id: *int64
UPDATE location_clusters SET geocode_status = sqlc.arg(to_status), geocode_attempt_count = 0, geocode_next_attempt_at = NULL
	WHERE geocode_status = sqlc.arg(from_status) AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id));

-- name: GeocodingRow :one
-- The geocoding aggregate (loadGeocoding).
SELECT provider, nominatim_endpoint, language, user_agent, revision FROM place_geocoding WHERE id = 1;

-- name: WriteGeocoding :exec
-- The upsert of the aggregate at a revision (Geocoding.write).
INSERT INTO place_geocoding (id, provider, nominatim_endpoint, language, user_agent, revision, updated_at)
	VALUES (1, ?1, ?2, ?3, ?4, ?5, ?6)
	ON CONFLICT (id) DO UPDATE SET provider = excluded.provider, nominatim_endpoint = excluded.nominatim_endpoint,
		language = excluded.language, user_agent = excluded.user_agent, revision = excluded.revision, updated_at = excluded.updated_at;

-- name: CacheEntryRow :one
-- The live cache entry of a source and geohash (Cache.Get; legacy:
-- GetReverseGeocodeCache).
SELECT source_key, geohash, provider, language, latitude, longitude, label, country, region, city, raw_response, queried_at, expires_at
	FROM reverse_geocode_cache
	WHERE source_key = ?1 AND geohash = ?2 AND provider = ?3 AND language = ?4 AND (expires_at IS NULL OR expires_at > ?5);

-- name: UpsertCacheEntry :exec
-- One provider answer under (source key, geohash), replacing the earlier one
-- (Cache.upsert; legacy: UpsertReverseGeocodeCache).
INSERT INTO reverse_geocode_cache (source_key, geohash, provider, language, latitude, longitude, label, country, region, city, raw_response, queried_at, expires_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13)
	ON CONFLICT (source_key, geohash) DO UPDATE SET provider = excluded.provider, language = excluded.language,
		latitude = excluded.latitude, longitude = excluded.longitude, label = excluded.label, country = excluded.country,
		region = excluded.region, city = excluded.city, raw_response = excluded.raw_response,
		queried_at = excluded.queried_at, expires_at = excluded.expires_at;
