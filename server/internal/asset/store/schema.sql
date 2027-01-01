-- The tables of the asset unit (DESIGN 5.4, 6.3): content identity, Assets,
-- the entries that mirror a Repository's tree, logical media items with their
-- components, tags and avatars. Times are INTEGER microseconds UTC;
-- identifiers are lower-case UUID text; a user id is the contract's integer.
--
-- assets.lifecycle_state and media_items.primary_asset_id are derived from
-- the entries and the components by the Go writers of this package in the
-- transaction that changes them (DESIGN 4.2, 5.4): no trigger of this schema
-- writes them, and no other code does. The retention columns of the old
-- repository_entries (trashed_at, trash_hold) are a table of the trash unit.

CREATE TABLE content_objects (
    content_id TEXT PRIMARY KEY
        CHECK (content_id = lower(content_id) AND length(content_id) = 36),
    hash_algorithm TEXT NOT NULL CHECK (hash_algorithm = 'blake3-v1'),
    full_hash TEXT NOT NULL CHECK (full_hash = lower(full_hash) AND length(full_hash) = 64),
    file_size INTEGER NOT NULL CHECK (file_size >= 0),
    created_at INTEGER NOT NULL,
    UNIQUE (hash_algorithm, full_hash, file_size)
) STRICT;

CREATE TABLE assets (
    asset_id TEXT PRIMARY KEY
        CHECK (asset_id = lower(asset_id) AND length(asset_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE NO ACTION,
    content_id TEXT NOT NULL REFERENCES content_objects(content_id) ON DELETE NO ACTION,
    type TEXT NOT NULL CHECK (type IN ('PHOTO', 'VIDEO', 'AUDIO')),
    original_filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    width INTEGER,
    height INTEGER,
    duration REAL,
    upload_time INTEGER NOT NULL, -- go:db.Time
    taken_time INTEGER, -- go:db.Time
    capture_offset_minutes INTEGER
        CHECK (capture_offset_minutes IS NULL OR capture_offset_minutes BETWEEN -840 AND 840),
    lifecycle_state TEXT NOT NULL DEFAULT 'active'
        CHECK (lifecycle_state IN ('active', 'missing', 'trashed')),
    specific_metadata TEXT CHECK (specific_metadata IS NULL OR json_valid(specific_metadata)),
    rating INTEGER,
    liked INTEGER NOT NULL DEFAULT 0 CHECK (liked IN (0, 1)),
    status TEXT NOT NULL DEFAULT '{"state":"processing","message":"Pending processing"}'
        CHECK (json_valid(status)),
    updated_at INTEGER NOT NULL,
    gps_latitude REAL CHECK (gps_latitude IS NULL OR gps_latitude BETWEEN -90 AND 90),
    gps_longitude REAL CHECK (gps_longitude IS NULL OR gps_longitude BETWEEN -180 AND 180),
    gps_geohash_5 TEXT,
    gps_geohash_7 TEXT,
    -- The average colour of the picture, of its top and of its bottom third,
    -- "#rrggbb" each (asset.Colors): written by the analyze stage, and by the
    -- derivatives stage from the thumbnail it made. NULL until then, and for an
    -- audio with no artwork.
    colors TEXT CHECK (colors IS NULL OR length(colors) = 21),
    exif_raw TEXT CHECK (exif_raw IS NULL OR json_valid(exif_raw)),
    UNIQUE (owner_id, content_id)
) STRICT;

CREATE INDEX idx_assets_owner_lifecycle ON assets (owner_id, lifecycle_state, asset_id);
CREATE INDEX idx_assets_taken_time ON assets (taken_time DESC, asset_id);

-- An entry mirrors one file or directory of a Repository's tree. An Asset
-- exists only while it has an entry, so an entry blocks deleting its Asset
-- (ON DELETE RESTRICT) and a purge removes the entries first. Every change of
-- an entry is a compare-and-swap on revision.
CREATE TABLE repository_entries (
    entry_id TEXT PRIMARY KEY
        CHECK (entry_id = lower(entry_id) AND length(entry_id) = 36),
    repository_id TEXT NOT NULL
        REFERENCES repositories(repo_id) ON DELETE CASCADE,
    path TEXT NOT NULL CHECK (length(path) > 0 AND substr(path, 1, 1) <> '/'),
    path_key TEXT NOT NULL CHECK (length(path_key) > 0),
    parent_key TEXT NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('file', 'directory')),
    size INTEGER NOT NULL CHECK (size >= 0),
    mtime_ns INTEGER NOT NULL,
    ctime_ns INTEGER,
    file_id TEXT,
    stat_checked_ns INTEGER NOT NULL,
    state TEXT NOT NULL
        CHECK (state IN ('pending_hash', 'present', 'missing', 'unsupported', 'trashed')),
    content_id TEXT REFERENCES content_objects(content_id) ON DELETE NO ACTION,
    quick_fingerprint TEXT,
    quick_fingerprint_version TEXT,
    asset_id TEXT REFERENCES assets(asset_id) ON DELETE RESTRICT,
    revision INTEGER NOT NULL CHECK (revision > 0),
    missing_since INTEGER, -- go:db.Time
    trash_id TEXT CHECK (trash_id IS NULL OR (trash_id = lower(trash_id) AND length(trash_id) = 36)),
    updated_at INTEGER NOT NULL,
    CHECK (kind = 'file' OR (content_id IS NULL AND asset_id IS NULL)),
    CHECK (kind = 'file' OR state IN ('present', 'missing')),
    CHECK ((content_id IS NULL) = (asset_id IS NULL)),
    CHECK (kind = 'directory' OR state NOT IN ('present', 'trashed') OR asset_id IS NOT NULL),
    CHECK ((state = 'missing') = (missing_since IS NOT NULL)),
    CHECK ((state = 'trashed') = (trash_id IS NOT NULL))
) STRICT;

CREATE UNIQUE INDEX repository_entries_one_live_path
    ON repository_entries (repository_id, path_key)
    WHERE state IN ('pending_hash', 'present');
CREATE INDEX idx_repository_entries_children ON repository_entries (repository_id, parent_key, path_key);
CREATE INDEX idx_repository_entries_path ON repository_entries (repository_id, path);
CREATE INDEX idx_repository_entries_pending_hash ON repository_entries (repository_id, entry_id)
    WHERE state = 'pending_hash';
CREATE INDEX idx_repository_entries_asset ON repository_entries (asset_id)
    WHERE asset_id IS NOT NULL;
CREATE INDEX idx_repository_entries_trash_id ON repository_entries (trash_id)
    WHERE trash_id IS NOT NULL;

-- A logical media item groups the components (Assets) the user sees as one
-- picture; its primary is the component it is listed and served by.
CREATE TABLE media_items (
    media_item_id TEXT PRIMARY KEY CHECK (media_item_id = lower(media_item_id) AND length(media_item_id) = 36),
    owner_id INTEGER REFERENCES users(user_id) ON DELETE NO ACTION,
    repository_id TEXT REFERENCES repositories(repo_id) ON DELETE CASCADE,
    media_kind TEXT NOT NULL DEFAULT 'photo' CHECK (media_kind IN ('photo', 'video', 'audio', 'live_photo')),
    primary_asset_id TEXT REFERENCES assets(asset_id) ON DELETE SET NULL,
    group_key TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_media_items_owner_repository ON media_items (owner_id, repository_id);
CREATE INDEX idx_media_items_primary_asset ON media_items (primary_asset_id);
CREATE INDEX idx_media_items_repository_owner ON media_items (repository_id, owner_id, media_item_id);
CREATE UNIQUE INDEX idx_media_items_id_owner ON media_items (media_item_id, owner_id);

CREATE TABLE media_item_assets (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE,
    media_item_id TEXT NOT NULL REFERENCES media_items(media_item_id) ON DELETE CASCADE,
    relation TEXT NOT NULL DEFAULT 'alternative'
        CHECK (relation IN (
            'original', 'alternative', 'component', 'preview',
            'raw_original', 'jpeg_original', 'edited_version',
            'live_photo_still', 'live_photo_video')),
    position INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_media_item_assets_item ON media_item_assets (media_item_id);
CREATE INDEX idx_media_item_assets_item_relation ON media_item_assets (media_item_id, relation, asset_id);

CREATE TABLE tags (
    tag_id INTEGER PRIMARY KEY,
    tag_name TEXT NOT NULL UNIQUE,
    category TEXT,
    is_ai_generated INTEGER NOT NULL DEFAULT 1 CHECK (is_ai_generated IN (0, 1))
) STRICT;

CREATE TABLE asset_tags (
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    tag_id INTEGER NOT NULL REFERENCES tags(tag_id) ON DELETE CASCADE,
    confidence REAL NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    source TEXT NOT NULL DEFAULT 'system'
        CHECK (source IN ('system', 'user', 'ai', 'bioclip_classify', 'zeroshot')),
    PRIMARY KEY (asset_id, tag_id)
) STRICT;

CREATE INDEX idx_asset_tags_tag_source_asset ON asset_tags (tag_id, source, asset_id);

-- The avatar of a user (amendment 234): a purged avatar Asset removes the row,
-- which reads as no avatar, as the old ON DELETE SET NULL did. user_id names a
-- user of auth-core, which the old schema never deletes.
-- TODO(port): amendment 234 gives user_id a cascading reference to the users table, but
-- followers.tsv has no fk row for it and rule fk-action would refuse the
-- reference; it is left out until the designer adds the row.
CREATE TABLE user_avatars (
    user_id INTEGER PRIMARY KEY,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE
) STRICT;

-- The files that stand for an Asset in the tree: present file entries bound to
-- their content (legacy: active_asset_occurrences). Later units read it.
CREATE VIEW active_asset_occurrences AS
SELECT
    entry.asset_id,
    entry.repository_id,
    entry.entry_id,
    content.full_hash,
    content.file_size,
    entry.quick_fingerprint,
    entry.quick_fingerprint_version
FROM repository_entries entry
JOIN content_objects content ON content.content_id = entry.content_id
WHERE entry.state = 'present'
  AND entry.kind = 'file';

CREATE VIEW active_asset_occurrence_paths AS
SELECT occurrence.*, entry.path AS relative_path
FROM active_asset_occurrences occurrence
JOIN repository_entries entry ON entry.entry_id = occurrence.entry_id;
