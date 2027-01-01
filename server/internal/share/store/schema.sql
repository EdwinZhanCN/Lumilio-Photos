-- The table of the share unit (DESIGN 5.4, 6.3): the share links of the owners.
-- Times are INTEGER microseconds UTC; identifiers are lower-case UUID text.
--
-- share_links is the state of share-link. Only status is stored: a link whose
-- status is 'active' and whose expires_at is not after now is expired, which
-- nothing writes (derived, share.StateOf). The token itself is never stored,
-- only the hash it is looked up by and the random seed it is derived from under a
-- key outside the catalog (share/ops.Keys). password_hash is the bcrypt hash of
-- the password a link asks for, NULL when it asks for none.
--
-- The references to users and assets are followers of the earlier units
-- (followers.tsv, DESIGN 6.3 form A).

-- A link names the Assets it shows in asset_ids, a snapshot taken when it was
-- made; the Assets are not rows of this table's, so the follower below keeps
-- the names honest.
--
-- owner_id ... ON DELETE CASCADE deletes a removed user's links (the old
-- schema, M:1386): event OwnerRemoved of the machine share-link, every stored
-- state -> deleted (amendment 443). No operation deletes a user, so no Go code
-- raises it.
CREATE TABLE share_links (
    share_id TEXT PRIMARY KEY CHECK (share_id = lower(share_id) AND length(share_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    token_hash BLOB NOT NULL UNIQUE,
    token_seed BLOB NOT NULL,
    password_hash TEXT,
    title TEXT NOT NULL,
    description TEXT,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('asset_snapshot', 'album', 'person', 'utility_query', 'pin')),
    source_ref TEXT,
    asset_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(asset_ids) AND json_type(asset_ids) = 'array'), -- go:db.IDs
    asset_count INTEGER NOT NULL DEFAULT 0,
    allow_download INTEGER NOT NULL DEFAULT 0 CHECK (allow_download IN (0, 1)),
    include_originals INTEGER NOT NULL DEFAULT 0 CHECK (include_originals IN (0, 1)),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'revoked')),
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    revoked_at INTEGER,
    last_viewed_at INTEGER,
    view_count INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE INDEX idx_share_links_owner ON share_links (owner_id, created_at DESC);
CREATE INDEX idx_share_links_status_expires ON share_links (status, expires_at);

-- A purged Asset takes every link whose snapshot names it, whatever the link's
-- status: a selection that named a purged Asset no longer means what its owner
-- shared. Event AssetPurged of share-link (amendment 332).
CREATE TRIGGER share_links_follow_asset_delete
AFTER DELETE ON assets
BEGIN
    DELETE FROM share_links
    WHERE EXISTS (
        SELECT 1 FROM json_each(share_links.asset_ids) selected
        WHERE selected.value = old.asset_id
    );
END;
