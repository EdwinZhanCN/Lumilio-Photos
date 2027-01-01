-- The tables of the storage unit (DESIGN 6.3): Storage Locations,
-- Repositories, the journal of storage commands, the lifecycle audit and the
-- native host actions. Times are INTEGER microseconds UTC; identifiers are
-- lower-case UUID text; a user id is the contract's integer and references
-- users, a table of auth-core (built earlier), with the old ON DELETE action.

CREATE TABLE storage_locations (
    storage_location_id TEXT PRIMARY KEY CHECK (storage_location_id = lower(storage_location_id) AND length(storage_location_id) = 36),
    name TEXT NOT NULL,
    path TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('default', 'external')),
    status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'offline', 'error', 'maintenance')),
    mount_fingerprint TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE UNIQUE INDEX storage_locations_one_default_idx ON storage_locations (kind) WHERE kind = 'default';

-- activity_holder is the token of the holder of a held activity (importing,
-- processing): a release or a stale clear writes only while the row still
-- carries it (repository-activity, amendments 091, 092).
-- There is no default for path_case and path_normalization on purpose: a
-- Repository whose volume rules were never measured cannot be registered.
CREATE TABLE repositories (
    repo_id TEXT PRIMARY KEY CHECK (repo_id = lower(repo_id) AND length(repo_id) = 36),
    name TEXT NOT NULL,
    path TEXT NOT NULL UNIQUE,
    config TEXT CHECK (config IS NULL OR json_valid(config)), -- go:db.JSON
    reachability TEXT NOT NULL DEFAULT 'active'
        CHECK (reachability IN ('active', 'offline', 'identity_error', 'recovery_required', 'maintenance')),
    activity TEXT NOT NULL DEFAULT 'idle'
        CHECK (activity IN ('idle', 'scanning', 'importing', 'processing', 'paused')),
    pause_reason TEXT NOT NULL DEFAULT '' CHECK (pause_reason IN ('', 'low_space', 'maintenance', 'manual')),
    activity_holder TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    default_owner_id INTEGER REFERENCES users(user_id) ON DELETE NO ACTION,
    role TEXT NOT NULL DEFAULT 'regular' CHECK (role IN ('primary', 'regular')),
    storage_location_id TEXT NOT NULL REFERENCES storage_locations(storage_location_id) ON DELETE RESTRICT,
    path_case TEXT NOT NULL CHECK (path_case IN ('sensitive', 'insensitive')),
    path_normalization TEXT NOT NULL CHECK (path_normalization IN ('none', 'nfc', 'nfd')),
    CHECK ((activity = 'paused') = (pause_reason <> '')),
    CHECK (activity IN ('importing', 'processing') OR activity_holder = '')
) STRICT;

CREATE INDEX idx_repositories_activity ON repositories (activity);
CREATE INDEX idx_repositories_default_owner ON repositories (default_owner_id);
CREATE INDEX idx_repositories_reachability ON repositories (reachability);
CREATE INDEX idx_repositories_role ON repositories (role);
CREATE INDEX repositories_storage_location_id_idx ON repositories (storage_location_id);
CREATE UNIQUE INDEX repositories_one_primary_idx ON repositories (role) WHERE role = 'primary';

-- The Host Owner follower (DESIGN 6.3 form A, amendment 425): a new user
-- gives every Repository still unowned to the Host Owner, in the registering
-- transaction. The Host Owner is the primary Repository's owner when set,
-- else the earliest user by created_at, then user_id (the new user is already
-- a candidate), as the old GetHostOwnerID query reads it.
CREATE TRIGGER repositories_host_owner_on_user_insert AFTER INSERT ON users
BEGIN
    UPDATE repositories
    SET default_owner_id = (
            SELECT candidate.host_user
            FROM (
                SELECT default_owner_id AS host_user, 0 AS priority, created_at, repo_id AS tie_breaker
                FROM repositories
                WHERE role = 'primary' AND default_owner_id IS NOT NULL
                UNION ALL
                SELECT user_id AS host_user, 1 AS priority, created_at, user_id AS tie_breaker
                FROM users
            ) candidate
            ORDER BY candidate.priority ASC, candidate.created_at ASC, candidate.tie_breaker ASC
            LIMIT 1),
        updated_at = tx_now()
    WHERE default_owner_id IS NULL;
END;

-- The journal of storage commands (legacy lifecycle_operations, the storage
-- kinds; trash and restore have trash_operations). `state` is the step list's
-- state as JSON (the old rollback_data); undo_step names the step whose Undo
-- failed while the row is failed / rollback_required (amendment 427).
CREATE TABLE storage_operations (
    operation_id TEXT PRIMARY KEY CHECK (operation_id = lower(operation_id) AND length(operation_id) = 36),
    request_id TEXT NOT NULL UNIQUE CHECK (length(request_id) BETWEEN 1 AND 200),
    kind TEXT NOT NULL CHECK (kind IN (
        'create_repository', 'create_storage_location', 'open_repository', 'register_repository_copy',
        'switch_default_storage_location', 'reconnect_storage_location', 'reconnect_repository',
        'rename_repository', 'detach_repository', 'adopt_primary_repository')),
    payload_hash TEXT NOT NULL CHECK (length(payload_hash) = 64),
    payload TEXT NOT NULL CHECK (json_valid(payload)), -- go:db.JSON
    actor TEXT NOT NULL CHECK (length(actor) BETWEEN 1 AND 200),
    actor_user_id INTEGER REFERENCES users(user_id) ON DELETE SET NULL,
    host_instance_id TEXT NOT NULL DEFAULT '',
    target_type TEXT NOT NULL CHECK (target_type IN ('repository', 'storage_location', 'runtime_config', 'asset')),
    target_id TEXT,
    phase TEXT NOT NULL CHECK (phase IN ('prepared', 'filesystem_applied', 'catalog_committed', 'rollback_required', 'completed', 'failed')),
    status TEXT NOT NULL CHECK (status IN ('running', 'completed', 'failed', 'rolled_back')),
    result TEXT CHECK (result IS NULL OR json_valid(result)), -- go:db.JSON
    state TEXT CHECK (state IS NULL OR json_valid(state)), -- go:db.JSON
    undo_step TEXT NOT NULL DEFAULT '',
    error TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    completed_at INTEGER,
    CHECK ((status = 'running' AND phase IN ('prepared', 'filesystem_applied', 'catalog_committed'))
        OR (status = 'completed' AND phase = 'completed')
        OR (status = 'rolled_back' AND phase = 'failed')
        OR (status = 'failed' AND phase = 'rollback_required'))
) STRICT;

CREATE INDEX storage_operations_status_idx ON storage_operations (status, updated_at);
CREATE INDEX storage_operations_target_idx ON storage_operations (target_type, target_id, status);

-- The lifecycle audit: append only, no code path updates or deletes a row.
-- target_name is the target's name when the event was written, so an event
-- still names a Repository or Storage Location that has been removed.
CREATE TABLE lifecycle_audit_events (
    event_id TEXT PRIMARY KEY CHECK (event_id = lower(event_id) AND length(event_id) = 36),
    occurred_at INTEGER NOT NULL,
    actor TEXT NOT NULL CHECK (length(actor) BETWEEN 1 AND 200),
    actor_user_id INTEGER REFERENCES users(user_id) ON DELETE SET NULL,
    host_instance_id TEXT NOT NULL DEFAULT '',
    request_id TEXT NOT NULL DEFAULT '',
    operation_id TEXT,
    action TEXT NOT NULL CHECK (length(action) BETWEEN 1 AND 100),
    target_type TEXT NOT NULL CHECK (target_type IN ('repository', 'storage_location', 'runtime_config', 'asset')),
    target_id TEXT,
    target_name TEXT NOT NULL DEFAULT '',
    source TEXT NOT NULL CHECK (source IN ('web', 'desktop_host', 'server', 'recovery', 'test')),
    confirmation_type TEXT NOT NULL DEFAULT 'none',
    old_path TEXT,
    new_path TEXT,
    result TEXT NOT NULL CHECK (result IN ('succeeded', 'failed', 'rejected', 'recovered')),
    failure_stage TEXT,
    details TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details))
) STRICT;

CREATE INDEX lifecycle_audit_events_target_idx ON lifecycle_audit_events (target_type, target_id, occurred_at DESC);
CREATE INDEX lifecycle_audit_events_time_idx ON lifecycle_audit_events (occurred_at DESC, event_id DESC);

CREATE TABLE host_actions (
    action_id TEXT PRIMARY KEY CHECK (action_id = lower(action_id) AND length(action_id) = 36),
    request_id TEXT NOT NULL UNIQUE CHECK (length(request_id) BETWEEN 1 AND 200),
    request_hash TEXT NOT NULL CHECK (length(request_hash) = 64),
    kind TEXT NOT NULL CHECK (kind IN ('authorize_storage_location', 'open_repository', 'locate_storage_location', 'locate_repository')),
    actor TEXT NOT NULL CHECK (length(actor) BETWEEN 1 AND 200),
    actor_user_id INTEGER REFERENCES users(user_id) ON DELETE SET NULL,
    host_instance_id TEXT NOT NULL DEFAULT '',
    session_id TEXT NOT NULL DEFAULT '',
    request_summary TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(request_summary)),
    expected_version INTEGER NOT NULL DEFAULT 0 CHECK (expected_version >= 0),
    nonce TEXT NOT NULL CHECK (length(nonce) >= 32),
    status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'needs_decision', 'succeeded', 'failed', 'cancelled', 'expired')),
    selected_path TEXT,
    result TEXT CHECK (result IS NULL OR json_valid(result)), -- go:db.JSON
    error_code TEXT,
    error_message TEXT,
    expires_at INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    completed_at INTEGER
) STRICT;

CREATE INDEX host_actions_actor_idx ON host_actions (actor_user_id, created_at DESC);
CREATE INDEX host_actions_pending_idx ON host_actions (status, expires_at, created_at);
