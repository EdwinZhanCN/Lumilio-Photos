-- The tables of the agent unit (DESIGN 6.3): threads and their runs, the
-- checkpoint of an interrupted run, the refs a thread holds, the pending
-- effects a user confirms, and the pins of a user's board. Times are INTEGER
-- microseconds UTC; the identifiers of runs, effects and pins are lower-case
-- UUID text; a user id is the contract's integer.
--
-- The references to users and the trigger on assets are followers of the earlier
-- units (followers.tsv, DESIGN 6.3 form A): deleting a user removes their
-- threads (and with them runs, refs and effects) and pins; a purged Asset takes
-- with it every pin whose snapshot names it. Every other reference is inside
-- the unit.

CREATE TABLE agent_checkpoints (
    id TEXT PRIMARY KEY,
    data BLOB NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE agent_threads (
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    thread_id TEXT NOT NULL,
    checkpoint_key TEXT NOT NULL UNIQUE,
    mode TEXT NOT NULL CHECK (mode IN ('free', 'review', 'organize', 'analyze', 'curate')),
    context_bindings TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(context_bindings) AND json_type(context_bindings) = 'array'), -- go:db.JSON
    mention_bindings TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(mention_bindings) AND json_type(mention_bindings) = 'array'), -- go:db.JSON
    policy_version INTEGER NOT NULL,
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'awaiting_confirmation', 'completed', 'cancelled', 'failed')),
    active_run_id TEXT REFERENCES agent_runs(run_id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, thread_id)
) STRICT;

CREATE TABLE agent_runs (
    run_id TEXT PRIMARY KEY CHECK (run_id = lower(run_id) AND length(run_id) = 36),
    user_id INTEGER NOT NULL,
    thread_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'running'
        CHECK (status IN ('running', 'cancel_requested', 'awaiting_confirmation', 'cancelled', 'completed', 'failed')),
    cancel_requested_at INTEGER,
    started_at INTEGER NOT NULL,
    finished_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    activation_state TEXT NOT NULL DEFAULT 'active'
        CHECK (activation_state IN ('prepared_resume', 'active', 'terminal')),
    FOREIGN KEY (user_id, thread_id) REFERENCES agent_threads(user_id, thread_id) ON DELETE CASCADE
) STRICT;

CREATE TABLE agent_pending_effects (
    effect_id TEXT PRIMARY KEY CHECK (effect_id = lower(effect_id) AND length(effect_id) = 36),
    user_id INTEGER NOT NULL,
    thread_id TEXT NOT NULL,
    initiating_run_id TEXT NOT NULL REFERENCES agent_runs(run_id) ON DELETE CASCADE,
    executing_run_id TEXT REFERENCES agent_runs(run_id) ON DELETE SET NULL,
    tool_name TEXT NOT NULL,
    effect_class TEXT NOT NULL,
    policy_version INTEGER NOT NULL,
    membership_snapshot TEXT NOT NULL DEFAULT '[]' -- go:db.IDs
        CHECK (json_valid(membership_snapshot) AND json_type(membership_snapshot) = 'array'),
    payload TEXT NOT NULL CHECK (json_valid(payload)), -- go:db.JSON
    target TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(target)), -- go:db.JSON
    idempotency_key TEXT NOT NULL UNIQUE,
    status TEXT NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending', 'committed', 'rejected', 'cancelled', 'failed')),
    receipt TEXT CHECK (receipt IS NULL OR json_valid(receipt)), -- go:db.JSON
    created_at INTEGER NOT NULL,
    committed_at INTEGER,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (user_id, thread_id) REFERENCES agent_threads(user_id, thread_id) ON DELETE CASCADE
) STRICT;

CREATE TABLE agent_pins (
    pin_id TEXT PRIMARY KEY CHECK (pin_id = lower(pin_id) AND length(pin_id) = 36),
    user_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    title TEXT NOT NULL DEFAULT '',
    widget TEXT NOT NULL DEFAULT 'cover_card',
    mode TEXT NOT NULL DEFAULT 'frozen' CHECK (mode IN ('frozen', 'live')),
    plan TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(plan)), -- go:db.JSON
    summary TEXT NOT NULL DEFAULT '',
    asset_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(asset_ids) AND json_type(asset_ids) = 'array'), -- go:db.IDs
    truncated INTEGER NOT NULL DEFAULT 0 CHECK (truncated IN (0, 1)),
    layout_x INTEGER NOT NULL DEFAULT 0,
    layout_y INTEGER NOT NULL DEFAULT 0,
    layout_w INTEGER NOT NULL DEFAULT 4,
    layout_h INTEGER NOT NULL DEFAULT 4,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    last_successful_refresh_at INTEGER
) STRICT;

CREATE TABLE agent_refs (
    user_id INTEGER NOT NULL,
    thread_id TEXT NOT NULL,
    ref_id TEXT NOT NULL,
    sequence INTEGER NOT NULL,
    plan TEXT NOT NULL CHECK (json_valid(plan)), -- go:db.JSON
    asset_ids TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(asset_ids) AND json_type(asset_ids) = 'array'), -- go:db.IDs
    summary TEXT NOT NULL DEFAULT '',
    truncated INTEGER NOT NULL DEFAULT 0 CHECK (truncated IN (0, 1)),
    created_at INTEGER NOT NULL,
    last_accessed_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    PRIMARY KEY (user_id, thread_id, ref_id),
    FOREIGN KEY (user_id, thread_id) REFERENCES agent_threads(user_id, thread_id) ON DELETE CASCADE
) STRICT;

CREATE INDEX idx_agent_pending_effects_thread ON agent_pending_effects (user_id, thread_id, created_at DESC);
CREATE INDEX idx_agent_pins_user ON agent_pins (user_id, created_at DESC);
CREATE INDEX idx_agent_refs_expiry ON agent_refs (expires_at);
CREATE INDEX idx_agent_runs_thread_created ON agent_runs (user_id, thread_id, created_at DESC);

-- A thread has at most one live run that owns it; a prepared resume run is
-- outside the index until it is activated.
CREATE UNIQUE INDEX idx_agent_runs_one_active_thread ON agent_runs (user_id, thread_id)
    WHERE activation_state = 'active'
      AND status IN ('running', 'cancel_requested', 'awaiting_confirmation');

-- Follower of assets (legacy: lifecycle/purge.go:175-180 "remove agent pins"): a
-- pin whose snapshot named a purged Asset no longer means what its owner pinned.
CREATE TRIGGER agent_pins_follow_asset_delete
AFTER DELETE ON assets
BEGIN
    DELETE FROM agent_pins
    WHERE EXISTS (
        SELECT 1 FROM json_each(agent_pins.asset_ids) selected
        WHERE selected.value = old.asset_id
    );
END;
