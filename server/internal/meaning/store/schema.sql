-- The tables of the meaning unit: the map of meaning of each owner. Everything
-- here but a region's custom_name and hidden is derived from the stored Image
-- Semantic Analysis vectors (search_embeddings) and can be computed again.
-- Coordinates are millionths of the unit square. Times are INTEGER microseconds
-- UTC; identifiers are lower-case UUID text.
--
-- A map is computed as a whole, which begins a new revision, and between two
-- computations an Asset that was read joins it: its point has the next seq of
-- the revision, which is the cursor a client reads new arrivals by. A computed
-- point has seq 0. A computation takes in what the gallery shows. An Asset that
-- leaves the gallery keeps its point, which the reads leave out, until the next
-- computation; when it comes back it arrives again.

CREATE TABLE meaning_maps (
    owner_id INTEGER PRIMARY KEY REFERENCES users(user_id) ON DELETE CASCADE,
    space_id INTEGER NOT NULL REFERENCES embedding_spaces(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision > 0),
    computed_count INTEGER NOT NULL CHECK (computed_count >= 0),
    last_seq INTEGER NOT NULL DEFAULT 0 CHECK (last_seq >= 0),
    computed_at INTEGER NOT NULL, -- go:db.Time
    -- What the regions were named with: the vocabulary's digest, 'terms' while
    -- its vectors are not known, NULL for not named yet.
    named_with TEXT
) STRICT;

-- centroid is the mean of its pictures' vectors and size how many there were.
-- name_kind, name_key and name_second are the name the Server gives it
-- (meaning.Title); a word of the person's own is read only while it is still
-- theirs. custom_name and hidden are the person's corrections. A computation that finds
-- the region again updates its row, so they stay.
CREATE TABLE meaning_regions (
    region_id TEXT PRIMARY KEY CHECK (region_id = lower(region_id) AND length(region_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    parent_id TEXT REFERENCES meaning_regions(region_id) ON DELETE CASCADE,
    level INTEGER NOT NULL CHECK (level BETWEEN 0 AND 2),
    x INTEGER NOT NULL,
    y INTEGER NOT NULL,
    min_x INTEGER NOT NULL,
    min_y INTEGER NOT NULL,
    max_x INTEGER NOT NULL,
    max_y INTEGER NOT NULL,
    centroid BLOB NOT NULL, -- go:db.Vector
    size INTEGER NOT NULL CHECK (size > 0),
    name_kind TEXT NOT NULL DEFAULT '' CHECK (name_kind IN ('', 'tag', 'album', 'person', 'place', 'species', 'concept')),
    name_key TEXT NOT NULL DEFAULT '',
    name_second TEXT NOT NULL DEFAULT '',
    custom_name TEXT CHECK (custom_name IS NULL OR length(custom_name) BETWEEN 1 AND 60),
    hidden INTEGER NOT NULL DEFAULT 0 CHECK (hidden IN (0, 1)),
    CHECK ((level = 0) = (parent_id IS NULL))
) STRICT;

CREATE INDEX idx_meaning_regions_owner ON meaning_regions (owner_id, level, region_id);
CREATE INDEX idx_meaning_regions_parent ON meaning_regions (parent_id);

CREATE TABLE meaning_points (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE,
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    x INTEGER NOT NULL CHECK (x BETWEEN 0 AND 1000000),
    y INTEGER NOT NULL CHECK (y BETWEEN 0 AND 1000000),
    region_id TEXT REFERENCES meaning_regions(region_id) ON DELETE SET NULL,
    seq INTEGER NOT NULL DEFAULT 0 CHECK (seq >= 0)
) STRICT;

CREATE INDEX idx_meaning_points_owner ON meaning_points (owner_id, seq, asset_id);
CREATE INDEX idx_meaning_points_region ON meaning_points (region_id);

-- The Assets that were read, or that came back to the gallery with a vector,
-- since the map last looked.
CREATE TABLE meaning_arrivals (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE
) STRICT;

CREATE TRIGGER meaning_arrivals_follow_embedding AFTER INSERT ON search_embeddings BEGIN
    INSERT INTO meaning_arrivals (asset_id) VALUES (new.asset_id) ON CONFLICT (asset_id) DO NOTHING;
END;

CREATE TRIGGER meaning_arrivals_follow_restore AFTER UPDATE OF lifecycle_state ON assets
WHEN new.lifecycle_state = 'active' AND old.lifecycle_state <> 'active' BEGIN
    INSERT INTO meaning_arrivals (asset_id)
    SELECT new.asset_id WHERE EXISTS (SELECT 1 FROM search_embeddings e WHERE e.asset_id = new.asset_id)
    ON CONFLICT (asset_id) DO NOTHING;
END;

CREATE TRIGGER meaning_arrivals_follow_primary AFTER UPDATE OF primary_asset_id ON media_items
WHEN new.primary_asset_id IS NOT old.primary_asset_id BEGIN
    INSERT INTO meaning_arrivals (asset_id)
    SELECT e.asset_id FROM search_embeddings e WHERE e.asset_id = new.primary_asset_id LIMIT 1
    ON CONFLICT (asset_id) DO NOTHING;
END;

CREATE TRIGGER meaning_arrivals_follow_media_item AFTER INSERT ON media_items
WHEN new.primary_asset_id IS NOT NULL BEGIN
    INSERT INTO meaning_arrivals (asset_id)
    SELECT e.asset_id FROM search_embeddings e WHERE e.asset_id = new.primary_asset_id LIMIT 1
    ON CONFLICT (asset_id) DO NOTHING;
END;

-- The vector of each concept of the vocabulary in a vector space: the mean of its
-- prompts' vectors. digest is the prompts' (words.Concept.Digest): a concept that
-- is looked for by other phrases is learned again.
CREATE TABLE meaning_words (
    space_id INTEGER NOT NULL REFERENCES embedding_spaces(id) ON DELETE CASCADE,
    slug TEXT NOT NULL,
    digest TEXT NOT NULL,
    vector BLOB NOT NULL, -- go:db.Vector
    PRIMARY KEY (space_id, slug)
) STRICT;
