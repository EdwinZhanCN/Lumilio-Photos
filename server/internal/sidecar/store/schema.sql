-- The tables of the sidecar unit (DESIGN 5.4, 6.3): the outbox of Assets whose
-- user facts are to be published as portable sidecars, the drain's record of
-- each file entry it published to, the sidecars no entry owns any more, and the
-- list of the Studio records that hold an edit.
-- Times are INTEGER microseconds UTC; identifiers are lower-case UUID text.
-- The references to assets, repository_entries and repositories are followers
-- of the earlier units (followers.tsv, DESIGN 6.3 form A): a purged Asset
-- takes its outbox row and its entry records with it, a deleted entry takes
-- its record, and a removed Repository takes its removals, so the tree keeps
-- its sidecars.
--
-- asset_sidecar_outbox is the state of asset-sidecar-outbox, asset_sidecar_entries
-- of asset-sidecar-entry and asset_sidecar_removals of asset-sidecar-removal;
-- studio_edits has no state of its own, it mirrors files.

-- The drain's record of each file entry it published an Asset's facts to. An
-- entry is up to date while its row names the entry's current Asset and path
-- and the Asset's outbox revision; a row whose path differs names the sidecar
-- a rename left behind. skip is the typed reason the sidecar was left alone: a
-- name over the portable limit holds until the path changes, an obstruction is
-- tried again on the Asset's next drain.
CREATE TABLE asset_sidecar_entries (
    entry_id TEXT PRIMARY KEY REFERENCES repository_entries(entry_id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    path TEXT NOT NULL CHECK (length(path) > 0),
    revision INTEGER NOT NULL CHECK (revision > 0),
    skip TEXT CHECK (skip IS NULL OR skip IN ('sidecar_name_too_long', 'sidecar_path_obstructed')),
    updated_at INTEGER NOT NULL
) STRICT;

-- An Asset whose rating, liked flag or user tags changed. The followers below
-- bump revision and stamp updated_at, the time the facts changed and the
-- sidecar's updated_at, in the transaction of the change; the drain sets
-- applied_revision once every entry holds that revision. The row outlives the
-- drain, so a later pass rewrites the same bytes. retry_after defers an Asset
-- whose Repository was busy or failed; a new change clears it. restored_revision
-- is the revision a scan's restore from a sidecar left, with updated_at carried
-- from that sidecar: while revision still equals it, the facts are that
-- sidecar's and no one has changed them in this catalog, so a duplicate
-- entry's newer sidecar may replace them.
CREATE TABLE asset_sidecar_outbox (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision > 0),
    applied_revision INTEGER NOT NULL DEFAULT 0
        CHECK (applied_revision >= 0 AND applied_revision <= revision),
    updated_at INTEGER NOT NULL,
    retry_after INTEGER, -- go:db.Time
    restored_revision INTEGER
        CHECK (restored_revision IS NULL OR (restored_revision > 0 AND restored_revision <= revision))
) STRICT;

-- A path whose sidecar no entry owns any more. The entry followers record it
-- when the catalog deletes a bound file entry (a purge, a move, Remove missing
-- items), at the entry's path and at the path the drain last published it to,
-- and when an entry is rebound to an Asset this catalog never queued (entry_id
-- names it). The drain removes the sidecar unless another live or trashed entry
-- now holds the path, or the named entry has been published to again.
CREATE TABLE asset_sidecar_removals (
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    path TEXT NOT NULL CHECK (length(path) > 0),
    entry_id TEXT,
    updated_at INTEGER NOT NULL,
    retry_after INTEGER, -- go:db.Time
    PRIMARY KEY (repository_id, path)
) STRICT;

-- Whether the Studio record of an Asset (user/studio/ in the Repository) holds an
-- edit, and when it was saved. The files are the truth: a save writes the row
-- after the file, and a complete scan of the Repository makes the rows say what
-- its files do. edited is 0 after a save that took every edit back, until the
-- next scan removes the row. written_at is when the row was written: a scan that
-- read the files before then leaves it alone. Of the records of an Asset in two
-- Repositories, the last edited is kept.
CREATE TABLE studio_edits (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE,
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    edited INTEGER NOT NULL CHECK (edited IN (0, 1)),
    edited_at INTEGER NOT NULL,
    written_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_studio_edits_repository ON studio_edits (repository_id);
CREATE INDEX idx_studio_edits_edited_at ON studio_edits (edited_at DESC, asset_id) WHERE edited = 1;

CREATE INDEX idx_asset_sidecar_entries_asset ON asset_sidecar_entries (asset_id);

-- A change to an Asset's rating, liked flag or user tags queues the Asset in
-- the transaction of the change, so every write path (single and bulk
-- updates, the liked toggle, the scan's carry-over, duplicate merges, the
-- Agent, tag renames and deletes) is captured without enqueueing by hand. AI,
-- system, BioCLIP and zero-shot tags are derived data and queue nothing.
-- Event E1 of asset-sidecar-outbox.
CREATE TRIGGER asset_sidecar_facts_update
AFTER UPDATE OF rating, liked ON assets
WHEN old.rating IS NOT new.rating OR old.liked IS NOT new.liked
BEGIN
    INSERT INTO asset_sidecar_outbox (asset_id, revision, updated_at)
    VALUES (new.asset_id, 1, tx_now())
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = asset_sidecar_outbox.revision + 1,
        updated_at = excluded.updated_at,
        retry_after = NULL;
END;

-- Renaming a tag changes the name every user-tagged Asset carries.
CREATE TRIGGER asset_sidecar_tag_rename
AFTER UPDATE OF tag_name ON tags
WHEN old.tag_name IS NOT new.tag_name
BEGIN
    INSERT INTO asset_sidecar_outbox (asset_id, revision, updated_at)
    SELECT asset_id, 1, tx_now()
    FROM asset_tags
    WHERE tag_id = new.tag_id AND source = 'user'
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = asset_sidecar_outbox.revision + 1,
        updated_at = excluded.updated_at,
        retry_after = NULL;
END;

-- A user tag removed directly, by its tag's delete (the cascade fires this
-- trigger), or by the Asset's purge. The purge deletes the Asset row before
-- the cascade reaches its tags; the EXISTS keeps a purged Asset unqueued.
CREATE TRIGGER asset_sidecar_user_tag_delete
AFTER DELETE ON asset_tags
WHEN old.source = 'user'
BEGIN
    INSERT INTO asset_sidecar_outbox (asset_id, revision, updated_at)
    SELECT old.asset_id, 1, tx_now()
    WHERE EXISTS (SELECT 1 FROM assets WHERE asset_id = old.asset_id)
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = asset_sidecar_outbox.revision + 1,
        updated_at = excluded.updated_at,
        retry_after = NULL;
END;

CREATE TRIGGER asset_sidecar_user_tag_insert
AFTER INSERT ON asset_tags
WHEN new.source = 'user'
BEGIN
    INSERT INTO asset_sidecar_outbox (asset_id, revision, updated_at)
    VALUES (new.asset_id, 1, tx_now())
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = asset_sidecar_outbox.revision + 1,
        updated_at = excluded.updated_at,
        retry_after = NULL;
END;

-- An upsert that turns a tag into a user tag or out of one, such as a
-- duplicate merge that prefers the user's tag, queues each Asset whose user
-- tags changed.
CREATE TRIGGER asset_sidecar_user_tag_update
AFTER UPDATE ON asset_tags
WHEN (old.source = 'user' OR new.source = 'user')
 AND (old.source IS NOT new.source OR old.tag_id IS NOT new.tag_id OR old.asset_id IS NOT new.asset_id)
BEGIN
    INSERT INTO asset_sidecar_outbox (asset_id, revision, updated_at)
    SELECT changed.asset_id, 1, tx_now()
    FROM (
        SELECT old.asset_id AS asset_id WHERE old.source = 'user'
        UNION
        SELECT new.asset_id WHERE new.source = 'user'
    ) AS changed
    WHERE EXISTS (SELECT 1 FROM assets WHERE asset_id = changed.asset_id)
    ON CONFLICT (asset_id) DO UPDATE SET
        revision = asset_sidecar_outbox.revision + 1,
        updated_at = excluded.updated_at,
        retry_after = NULL;
END;

-- A file entry that starts to carry its Asset's facts, or to stop carrying
-- them: a new path bound to an Asset (a duplicate, a move's new path, a
-- missing file that returns, a restore from Trash), a rename, a file that goes
-- missing, or new content in place. The Asset's existing outbox row is bumped
-- so the drain rewrites, moves or removes the entry's sidecar. The facts did
-- not change, so updated_at stays, and a restore's mark follows the revision,
-- as RequeueAssetSidecar does: a move does not end the duplicate window. An
-- Asset never queued has no facts to publish. Event E2 of asset-sidecar-outbox.
CREATE TRIGGER asset_sidecar_entry_insert
AFTER INSERT ON repository_entries
WHEN new.kind = 'file' AND new.asset_id IS NOT NULL AND new.state IN ('present', 'missing')
BEGIN
    UPDATE asset_sidecar_outbox
    SET revision = revision + 1,
        restored_revision = CASE
            WHEN restored_revision = revision THEN revision + 1
            ELSE restored_revision
        END
    WHERE asset_id = new.asset_id;
END;

-- The same for an entry that changes. An entry rebound to an Asset this
-- catalog never queued gives up the sidecar it was published for its previous
-- Asset: the record goes, and the drain removes the file (E2 of
-- asset-sidecar-removal, E5 of asset-sidecar-entry).
CREATE TRIGGER asset_sidecar_entry_update
AFTER UPDATE OF path, state, asset_id, content_id ON repository_entries
WHEN new.kind = 'file' AND new.asset_id IS NOT NULL AND new.state IN ('present', 'missing')
 AND (old.state IS NOT new.state OR old.path IS NOT new.path
      OR old.asset_id IS NOT new.asset_id OR old.content_id IS NOT new.content_id)
BEGIN
    INSERT INTO asset_sidecar_removals (repository_id, path, entry_id, updated_at)
    SELECT new.repository_id, published.path, new.entry_id, tx_now()
    FROM asset_sidecar_entries published
    WHERE published.entry_id = new.entry_id
      AND published.asset_id IS NOT new.asset_id
      AND NOT EXISTS (SELECT 1 FROM asset_sidecar_outbox WHERE asset_id = new.asset_id)
    ON CONFLICT (repository_id, path) DO UPDATE SET
        entry_id = excluded.entry_id,
        updated_at = excluded.updated_at,
        retry_after = NULL;
    DELETE FROM asset_sidecar_entries
    WHERE entry_id = new.entry_id
      AND asset_id IS NOT new.asset_id
      AND NOT EXISTS (SELECT 1 FROM asset_sidecar_outbox WHERE asset_id = new.asset_id);
    UPDATE asset_sidecar_outbox
    SET revision = revision + 1,
        restored_revision = CASE
            WHEN restored_revision = revision THEN revision + 1
            ELSE restored_revision
        END
    WHERE asset_id = new.asset_id;
END;

-- A bound file entry the catalog deletes (a purge, a move whose new path is
-- bound, Remove missing items) takes its drain record with it, so its sidecar
-- is queued for removal first: at the entry's path, and at the path the drain
-- last published it to when that differs. Event E1 of asset-sidecar-removal.
CREATE TRIGGER asset_sidecar_entry_delete
BEFORE DELETE ON repository_entries
WHEN old.kind = 'file' AND old.asset_id IS NOT NULL
BEGIN
    INSERT INTO asset_sidecar_removals (repository_id, path, entry_id, updated_at)
    SELECT old.repository_id, gone.path, NULL, tx_now()
    FROM (
        SELECT old.path AS path
        UNION
        SELECT published.path FROM asset_sidecar_entries published WHERE published.entry_id = old.entry_id
    ) AS gone
    WHERE true
    ON CONFLICT (repository_id, path) DO UPDATE SET
        entry_id = NULL,
        updated_at = excluded.updated_at,
        retry_after = NULL;
END;
