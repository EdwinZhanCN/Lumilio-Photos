-- The tables of the album unit (DESIGN 6.3): albums of one user and the
-- members of an album in order. Times are INTEGER microseconds UTC; asset
-- identifiers are lower-case UUID text; a user id and an album id are the
-- contract's integers.
--
-- The references to users and assets are followers of the earlier units
-- (followers.tsv, DESIGN 6.3 form A): a purged Asset leaves every album it was
-- in (CASCADE) and stops being any album's cover (SET NULL, the album keeps its
-- cover_asset_id column empty), and a user is never deleted.

CREATE TABLE albums (
    album_id INTEGER PRIMARY KEY,
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE NO ACTION,
    album_name TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    description TEXT,
    cover_asset_id TEXT REFERENCES assets(asset_id) ON DELETE SET NULL,
    album_type TEXT NOT NULL DEFAULT 'default' CHECK (album_type IN ('default', 'smart', 'bio'))
) STRICT;

CREATE TABLE album_assets (
    album_id INTEGER NOT NULL REFERENCES albums(album_id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    added_time INTEGER NOT NULL, -- go:db.Time
    PRIMARY KEY (album_id, asset_id)
) STRICT;

CREATE INDEX idx_album_assets_album_order ON album_assets (album_id, position, added_time, asset_id);
CREATE INDEX idx_album_assets_asset ON album_assets (asset_id);
CREATE INDEX idx_albums_type ON albums (album_type);
CREATE INDEX idx_albums_user_created_at ON albums (user_id, created_at DESC, album_id DESC);
CREATE INDEX idx_albums_user_id ON albums (user_id);
