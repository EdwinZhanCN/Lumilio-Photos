-- The tables of the trash unit (DESIGN 5.4, 6.3): the journal of a Delete or a
-- Restore, and the retention of each trashed entry. Times are INTEGER
-- microseconds UTC; identifiers are lower-case UUID text.
--
-- trash_operations is the state of trash-assets-operation and
-- restore-assets-operation (legacy lifecycle_operations, kinds trash_assets and
-- restore_assets; the storage commands are storage_operations, amendment 238).
-- The state is the pair (status, phase) and nothing else: a Delete is never at
-- catalog_committed (its commit completes the row in one transaction).
--
-- trash_retention is the state of trash-retention (legacy trashed_at and
-- trash_hold of repository_entries, amendment 064): one row per trashed entry.
-- A hold of NULL is ordinary retention counted from trashed_at; 'inherited' is
-- an entry the trash rebuild adopted from a record this catalog did not write,
-- which never expires until the user accepts retention, restores it or deletes
-- it. `expired` is derived (trash.RetentionStateOf), never stored.

-- actor_user_id -> users ON DELETE SET NULL: a deleted user leaves the journal
-- and its audit (the old schema, M:760; followers.tsv).
CREATE TABLE trash_operations (
    operation_id TEXT PRIMARY KEY CHECK (operation_id = lower(operation_id) AND length(operation_id) = 36),
    request_id TEXT NOT NULL UNIQUE CHECK (length(request_id) BETWEEN 1 AND 200),
    kind TEXT NOT NULL CHECK (kind IN ('trash_assets', 'restore_assets')),
    payload_hash TEXT NOT NULL CHECK (length(payload_hash) = 64),
    payload TEXT NOT NULL CHECK (json_valid(payload)), -- go:db.JSON
    actor TEXT NOT NULL CHECK (length(actor) BETWEEN 1 AND 200),
    actor_user_id INTEGER REFERENCES users(user_id) ON DELETE SET NULL,
    target_id TEXT NOT NULL,
    phase TEXT NOT NULL CHECK (phase IN ('prepared', 'filesystem_applied', 'catalog_committed', 'completed', 'failed')),
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'rolled_back')),
    result TEXT CHECK (result IS NULL OR json_valid(result)), -- go:db.JSON
    error TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    completed_at INTEGER,
    CHECK ((status = 'running' AND phase IN ('prepared', 'filesystem_applied', 'catalog_committed'))
        OR (status = 'completed' AND phase = 'completed')
        OR (status = 'rolled_back' AND phase = 'failed')),
    CHECK (kind = 'restore_assets' OR NOT (status = 'running' AND phase = 'catalog_committed'))
) STRICT;

CREATE INDEX trash_operations_status_idx ON trash_operations (status, created_at, operation_id);

-- entry_id -> repository_entries ON DELETE CASCADE: a purge, a drop of a
-- restored path's trashed row and the removal of a Repository take the row with
-- the entry (trash-retention H9; followers.tsv, amendment 240).
CREATE TABLE trash_retention (
    entry_id TEXT PRIMARY KEY REFERENCES repository_entries(entry_id) ON DELETE CASCADE,
    trashed_at INTEGER NOT NULL,
    trash_hold TEXT CHECK (trash_hold IS NULL OR trash_hold = 'inherited')
) STRICT;

-- The expiry listing: unheld rows by (trashed_at, entry_id), the keyset of
-- amendment 035.
CREATE INDEX trash_retention_expiry_idx ON trash_retention (trashed_at, entry_id) WHERE trash_hold IS NULL;
