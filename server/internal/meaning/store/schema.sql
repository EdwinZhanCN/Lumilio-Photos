-- The tables of the meaning unit: the map of meaning of each owner. Everything
-- here but a region's custom_name and hidden is derived from the stored Image
-- Semantic Analysis vectors (search_embeddings) and can be computed again.
-- Coordinates are millionths of the unit square. Times are INTEGER microseconds
-- UTC; identifiers are lower-case UUID text.
--
-- A map is computed as a whole, which begins a new revision, and between two
-- computations an Asset that was read joins it: its point has the next seq of
-- the revision, which is the cursor a client reads new arrivals by. A computed
-- point has seq 0. Every Asset with a vector has a point, whatever its lifecycle
-- state; the reads leave out what the gallery does not show.

CREATE TABLE meaning_maps (
    owner_id INTEGER PRIMARY KEY REFERENCES users(user_id) ON DELETE CASCADE,
    space_id INTEGER NOT NULL REFERENCES embedding_spaces(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision > 0),
    computed_count INTEGER NOT NULL CHECK (computed_count >= 0),
    last_seq INTEGER NOT NULL DEFAULT 0 CHECK (last_seq >= 0),
    computed_at INTEGER NOT NULL -- go:db.Time
) STRICT;

-- custom_name and hidden are the person's corrections. A computation that finds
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

-- The Assets whose vectors were written since the map last looked.
CREATE TABLE meaning_arrivals (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE
) STRICT;

CREATE TRIGGER meaning_arrivals_follow_embedding AFTER INSERT ON search_embeddings BEGIN
    INSERT INTO meaning_arrivals (asset_id) VALUES (new.asset_id) ON CONFLICT (asset_id) DO NOTHING;
END;
