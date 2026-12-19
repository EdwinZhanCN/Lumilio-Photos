-- The tables of the place unit (DESIGN 5.4, 6.3): the location clusters of a
-- Repository's located photos and their members, the projection that keeps
-- them (one row per Repository and owner), the one row of the resolution
-- pipeline that names them, the reverse geocode cache, and the geocoding
-- aggregate the old foundation/settings held (place_geocoding, written by the
-- geocoding PATCH of settings through SetGeocoding, amendment 301). Times are
-- INTEGER microseconds UTC; identifiers are lower-case UUID text.
--
-- The references to users, repositories, assets and receipts, and the
-- projection triggers on assets and repository_entries, are followers of the
-- earlier units (followers.tsv, DESIGN 6.3 form A). location_clusters.owner_id
-- is NOT NULL here: the old column was nullable for clusters of ownerless
-- Assets, and an Asset has an owner in this catalog.
--
-- geocode_status is the state of the machine location-cluster-geocode,
-- source_revision and published_revision of location-projection,
-- projection_version and applied_revision of location-resolution-pipeline;
-- each is written only by the type of this package that owns the machine.
-- A catalog that was never configured has no place_geocoding row: reads give
-- the defaults at revision 1, as the old settings row's column defaults did.

CREATE TABLE location_clusters (
    cluster_id TEXT PRIMARY KEY CHECK (cluster_id = lower(cluster_id) AND length(cluster_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    geohash TEXT NOT NULL,
    precision INTEGER NOT NULL DEFAULT 7 CHECK (precision > 0),
    centroid_latitude REAL NOT NULL CHECK (centroid_latitude BETWEEN -90 AND 90),
    centroid_longitude REAL NOT NULL CHECK (centroid_longitude BETWEEN -180 AND 180),
    photo_count INTEGER NOT NULL DEFAULT 0 CHECK (photo_count >= 0),
    label TEXT,
    country TEXT,
    region TEXT,
    city TEXT,
    provider TEXT,
    geocode_status TEXT NOT NULL DEFAULT 'pending'
        CHECK (geocode_status IN ('pending', 'disabled', 'cached', 'resolved', 'failed')),
    geocoded_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    geocode_attempt_count INTEGER NOT NULL DEFAULT 0 CHECK (geocode_attempt_count >= 0),
    geocode_next_attempt_at INTEGER
) STRICT;

CREATE TABLE location_cluster_assets (
    cluster_id TEXT NOT NULL REFERENCES location_clusters(cluster_id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (cluster_id, asset_id)
) STRICT;

CREATE TABLE location_projection_state (
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    source_revision INTEGER NOT NULL DEFAULT 1 CHECK (source_revision > 0),
    published_revision INTEGER NOT NULL DEFAULT 0
        CHECK (published_revision >= 0 AND published_revision <= source_revision),
    updated_at INTEGER NOT NULL,
    terminal_error TEXT,
    PRIMARY KEY (repository_id, owner_id)
) STRICT;

CREATE TABLE location_projection_receipt_scopes (
    receipt_id TEXT NOT NULL REFERENCES catalog_operation_receipts(receipt_id) ON DELETE CASCADE,
    repository_id TEXT NOT NULL,
    owner_id INTEGER NOT NULL,
    desired_revision INTEGER NOT NULL CHECK (desired_revision > 0),
    PRIMARY KEY (receipt_id, repository_id, owner_id),
    FOREIGN KEY (repository_id, owner_id)
        REFERENCES location_projection_state(repository_id, owner_id) ON DELETE CASCADE
) STRICT;

CREATE TABLE location_resolution_pipeline_state (
    scope TEXT PRIMARY KEY CHECK (scope = 'all'),
    source_revision INTEGER NOT NULL CHECK (source_revision > 0),
    projection_version INTEGER NOT NULL CHECK (projection_version > 0),
    applied_revision INTEGER NOT NULL DEFAULT 0
        CHECK (applied_revision >= 0 AND applied_revision <= projection_version),
    terminal_error TEXT,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE reverse_geocode_cache (
    source_key TEXT NOT NULL CHECK (length(trim(source_key)) > 0),
    geohash TEXT NOT NULL CHECK (length(trim(geohash)) > 0),
    provider TEXT NOT NULL,
    language TEXT NOT NULL DEFAULT '',
    latitude REAL NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude REAL NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    label TEXT,
    country TEXT,
    region TEXT,
    city TEXT,
    raw_response TEXT CHECK (raw_response IS NULL OR json_valid(raw_response)), -- go:db.JSON
    queried_at INTEGER NOT NULL,
    expires_at INTEGER,
    PRIMARY KEY (source_key, geohash)
) STRICT;

-- The geocoding aggregate: the old settings columns geocoding_*. The
-- revision starts at 1 and moves on with every change of the aggregate; a
-- result of the provider is published only at the revision it was asked at.
CREATE TABLE place_geocoding (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    provider TEXT NOT NULL DEFAULT 'disabled' CHECK (provider IN ('disabled', 'nominatim')),
    nominatim_endpoint TEXT NOT NULL CHECK (length(CAST(trim(nominatim_endpoint) AS BLOB)) BETWEEN 1 AND 2048),
    language TEXT NOT NULL CHECK (length(CAST(trim(language) AS BLOB)) BETWEEN 1 AND 64),
    user_agent TEXT NOT NULL CHECK (length(CAST(trim(user_agent) AS BLOB)) BETWEEN 1 AND 512),
    revision INTEGER NOT NULL DEFAULT 1 CHECK (revision > 0),
    updated_at INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX location_clusters_scope_key ON location_clusters (owner_id, repository_id, geohash);
CREATE INDEX idx_location_cluster_assets_asset ON location_cluster_assets (asset_id);
CREATE INDEX idx_location_clusters_geocode_due ON location_clusters (geocode_status, geocode_next_attempt_at, updated_at);
CREATE INDEX idx_location_clusters_repository_owner ON location_clusters (repository_id, owner_id);
CREATE INDEX idx_location_clusters_status ON location_clusters (geocode_status);
CREATE INDEX idx_location_projection_state_pending
    ON location_projection_state (updated_at, repository_id, owner_id)
    WHERE source_revision > published_revision;

-- The place channel of search reads this index (legacy: location_search_fts).
CREATE VIRTUAL TABLE location_search_fts USING fts5(
    label,
    country,
    region,
    city,
    geohash,
    content = 'location_clusters',
    content_rowid = 'rowid',
    tokenize = 'trigram'
);

-- Followers (followers.tsv): a located Asset appears in or leaves a
-- repository's location projection only when one of its file entries starts
-- or stops being present, or when the facts the projection reads change.
CREATE TRIGGER location_projection_asset_delete
BEFORE DELETE ON assets
BEGIN
    INSERT INTO location_projection_state (repository_id, owner_id, source_revision, published_revision, updated_at)
    SELECT DISTINCT node.repository_id, old.owner_id, 1, 0, tx_now()
    FROM repository_entries node
    WHERE node.asset_id = old.asset_id
    ON CONFLICT (repository_id, owner_id) DO UPDATE SET
        source_revision = location_projection_state.source_revision + 1,
        updated_at = excluded.updated_at;
END;

CREATE TRIGGER location_projection_asset_facts_update
AFTER UPDATE OF owner_id, type, gps_latitude, gps_longitude, gps_geohash_7 ON assets
WHEN old.owner_id IS NOT new.owner_id
  OR old.type IS NOT new.type
  OR old.gps_latitude IS NOT new.gps_latitude
  OR old.gps_longitude IS NOT new.gps_longitude
  OR old.gps_geohash_7 IS NOT new.gps_geohash_7
BEGIN
    INSERT INTO location_projection_state (repository_id, owner_id, source_revision, published_revision, updated_at)
    SELECT DISTINCT scope.repository_id, scope.owner_id, 1, 0, tx_now()
    FROM (
        SELECT node.repository_id, old.owner_id AS owner_id
        FROM repository_entries node
        WHERE node.asset_id = old.asset_id
        UNION
        SELECT node.repository_id, new.owner_id AS owner_id
        FROM repository_entries node
        WHERE node.asset_id = new.asset_id
    ) scope
    WHERE scope.owner_id IS NOT NULL
    ON CONFLICT (repository_id, owner_id) DO UPDATE SET
        source_revision = location_projection_state.source_revision + 1,
        updated_at = excluded.updated_at;
END;

CREATE TRIGGER location_projection_clear_terminal_on_source_advance
AFTER UPDATE OF source_revision ON location_projection_state
WHEN NEW.source_revision > OLD.source_revision AND OLD.terminal_error IS NOT NULL
BEGIN
    UPDATE location_projection_state
    SET terminal_error = NULL,
        updated_at = tx_now()
    WHERE repository_id = NEW.repository_id
      AND owner_id = NEW.owner_id;
END;

CREATE TRIGGER location_projection_entry_delete
BEFORE DELETE ON repository_entries
WHEN old.state = 'present' AND old.asset_id IS NOT NULL
BEGIN
    INSERT INTO location_projection_state (repository_id, owner_id, source_revision, published_revision, updated_at)
    SELECT old.repository_id, asset.owner_id, 1, 0, tx_now()
    FROM assets asset
    WHERE asset.asset_id = old.asset_id AND asset.owner_id IS NOT NULL
    ON CONFLICT (repository_id, owner_id) DO UPDATE SET
        source_revision = location_projection_state.source_revision + 1,
        updated_at = excluded.updated_at;
END;

CREATE TRIGGER location_projection_entry_insert
AFTER INSERT ON repository_entries
WHEN new.state = 'present' AND new.asset_id IS NOT NULL
BEGIN
    INSERT INTO location_projection_state (repository_id, owner_id, source_revision, published_revision, updated_at)
    SELECT new.repository_id, asset.owner_id, 1, 0, tx_now()
    FROM assets asset
    WHERE asset.asset_id = new.asset_id AND asset.owner_id IS NOT NULL
    ON CONFLICT (repository_id, owner_id) DO UPDATE SET
        source_revision = location_projection_state.source_revision + 1,
        updated_at = excluded.updated_at;
END;

CREATE TRIGGER location_projection_entry_update
AFTER UPDATE OF state, asset_id ON repository_entries
WHEN (old.state = 'present' OR new.state = 'present')
  AND (old.state IS NOT new.state OR old.asset_id IS NOT new.asset_id)
BEGIN
    INSERT INTO location_projection_state (repository_id, owner_id, source_revision, published_revision, updated_at)
    SELECT DISTINCT scope.repository_id, scope.owner_id, 1, 0, tx_now()
    FROM (
        SELECT old.repository_id AS repository_id, asset.owner_id AS owner_id
        FROM assets asset WHERE asset.asset_id = old.asset_id AND old.state = 'present'
        UNION
        SELECT new.repository_id, asset.owner_id
        FROM assets asset WHERE asset.asset_id = new.asset_id AND new.state = 'present'
    ) scope
    WHERE scope.owner_id IS NOT NULL
    ON CONFLICT (repository_id, owner_id) DO UPDATE SET
        source_revision = location_projection_state.source_revision + 1,
        updated_at = excluded.updated_at;
END;

CREATE TRIGGER location_search_fts_delete AFTER DELETE ON location_clusters BEGIN
    INSERT INTO location_search_fts (location_search_fts, rowid, label, country, region, city, geohash)
    VALUES ('delete', old.rowid, old.label, old.country, old.region, old.city, old.geohash);
END;

CREATE TRIGGER location_search_fts_insert AFTER INSERT ON location_clusters BEGIN
    INSERT INTO location_search_fts (rowid, label, country, region, city, geohash)
    VALUES (new.rowid, new.label, new.country, new.region, new.city, new.geohash);
END;

CREATE TRIGGER location_search_fts_update
AFTER UPDATE OF label, country, region, city, geohash ON location_clusters BEGIN
    INSERT INTO location_search_fts (location_search_fts, rowid, label, country, region, city, geohash)
    VALUES ('delete', old.rowid, old.label, old.country, old.region, old.city, old.geohash);
    INSERT INTO location_search_fts (rowid, label, country, region, city, geohash)
    VALUES (new.rowid, new.label, new.country, new.region, new.city, new.geohash);
END;
