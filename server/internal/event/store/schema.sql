-- The tables of the event unit (DESIGN 5.4, 6.3): events with their members,
-- redirects and the user's corrections, and the revision fence, projection
-- pipeline row and rebuild runs of each owner. Times are INTEGER microseconds
-- UTC; identifiers are lower-case UUID text; a user id is the contract's
-- integer. Event ids are not unique across owners by construction only, so
-- every child reference is the composite (owner_id, event_id) and (owner_id,
-- media_item_id): an event never holds another owner's media (INV-20, INV-24).
--
-- The integrity triggers of the old schema (cover and membership of an active
-- event, direct redirects, an inactive event holding nothing) are not
-- triggers here: event/store.Events runs event.DecideMembership, DecideCover,
-- DecideLeaveActive and DecideRedirect in every write path (followers.tsv,
-- INV-24). The only changes it does not see are the declared cascades: a
-- deleted media item removes its membership and constraint rows and clears
-- its covers (event-status member-media-deleted, which changes no status).
--
-- events.status is the state of the machine event-status;
-- event_projection_pipeline_state of event-projection-pipeline;
-- event_owner_state.automatic_rebuild_paused of event-rebuild-pause;
-- event_rebuild_runs.state of event-rebuild-run. Each is written only by the
-- types of this package along a cell of its table.

CREATE TABLE events (
    event_id TEXT PRIMARY KEY
        CHECK (event_id = lower(event_id) AND length(event_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    status TEXT NOT NULL DEFAULT 'active'
        CHECK (status IN ('active', 'redirected', 'retired')),
    start_at INTEGER NOT NULL,
    end_at INTEGER NOT NULL,
    timezone TEXT,
    generated_title TEXT,
    title_override TEXT,
    generated_cover_media_item_id TEXT
        REFERENCES media_items(media_item_id) ON DELETE SET NULL,
    cover_override_media_item_id TEXT
        REFERENCES media_items(media_item_id) ON DELETE SET NULL,
    is_hidden INTEGER NOT NULL DEFAULT 0 CHECK (is_hidden IN (0, 1)),
    algorithm_version TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    CHECK (start_at <= end_at),
    UNIQUE (event_id, owner_id)
) STRICT;

CREATE INDEX idx_events_owner_list ON events (owner_id, start_at DESC, event_id DESC);

-- A media item is in at most one event (idx_event_media_items_current).
CREATE TABLE event_media_items (
    event_id TEXT NOT NULL,
    owner_id INTEGER NOT NULL,
    media_item_id TEXT NOT NULL,
    position INTEGER NOT NULL CHECK (position >= 0),
    source TEXT NOT NULL DEFAULT 'automatic'
        CHECK (source IN ('automatic', 'user')),
    confidence REAL CHECK (confidence IS NULL OR confidence BETWEEN 0 AND 1),
    evidence TEXT NOT NULL DEFAULT '{}'
        CHECK (json_valid(evidence) AND json_type(evidence) = 'object'),
    derivation_run_id TEXT
        CHECK (derivation_run_id IS NULL OR
               (derivation_run_id = lower(derivation_run_id) AND length(derivation_run_id) = 36)),
    created_at INTEGER NOT NULL,
    PRIMARY KEY (event_id, media_item_id),
    FOREIGN KEY (event_id, owner_id)
        REFERENCES events(event_id, owner_id) ON DELETE CASCADE,
    FOREIGN KEY (media_item_id, owner_id)
        REFERENCES media_items(media_item_id, owner_id) ON DELETE CASCADE
) STRICT;

CREATE INDEX idx_event_media_items_order ON event_media_items (event_id, position, media_item_id);
CREATE UNIQUE INDEX idx_event_media_items_current ON event_media_items (media_item_id);

CREATE TABLE event_redirects (
    old_event_id TEXT PRIMARY KEY
        CHECK (old_event_id = lower(old_event_id) AND length(old_event_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    new_event_id TEXT NOT NULL,
    reason TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    CHECK (old_event_id != new_event_id),
    FOREIGN KEY (old_event_id, owner_id)
        REFERENCES events(event_id, owner_id) ON DELETE CASCADE,
    FOREIGN KEY (new_event_id, owner_id)
        REFERENCES events(event_id, owner_id) ON DELETE CASCADE
) STRICT;

CREATE INDEX idx_event_redirects_target ON event_redirects (owner_id, new_event_id);

-- The corrections the projection keeps: include and exclude pin one media
-- item to or away from an event, must_link and cannot_link join or separate a
-- canonical pair.
CREATE TABLE event_constraints (
    constraint_id TEXT PRIMARY KEY
        CHECK (constraint_id = lower(constraint_id) AND length(constraint_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('include', 'exclude', 'must_link', 'cannot_link')),
    event_id TEXT,
    left_media_item_id TEXT NOT NULL,
    right_media_item_id TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    FOREIGN KEY (event_id, owner_id)
        REFERENCES events(event_id, owner_id) ON DELETE CASCADE,
    FOREIGN KEY (left_media_item_id, owner_id)
        REFERENCES media_items(media_item_id, owner_id) ON DELETE CASCADE,
    FOREIGN KEY (right_media_item_id, owner_id)
        REFERENCES media_items(media_item_id, owner_id) ON DELETE CASCADE,
    CHECK (
        (kind IN ('include', 'exclude') AND event_id IS NOT NULL AND right_media_item_id IS NULL)
        OR
        (kind IN ('must_link', 'cannot_link') AND event_id IS NULL
            AND right_media_item_id IS NOT NULL
            AND left_media_item_id < right_media_item_id)
    )
) STRICT;

CREATE UNIQUE INDEX idx_event_constraints_event_item
    ON event_constraints (owner_id, kind, event_id, left_media_item_id)
    WHERE kind IN ('include', 'exclude');
CREATE UNIQUE INDEX idx_event_constraints_one_include
    ON event_constraints (left_media_item_id)
    WHERE kind = 'include';
CREATE UNIQUE INDEX idx_event_constraints_pair
    ON event_constraints (owner_id, kind, left_media_item_id, right_media_item_id)
    WHERE kind IN ('must_link', 'cannot_link');

-- The ledger of invalidations: one row per owner per transaction that changed
-- an event fact. It is no window and no correctness authority (source_revision
-- is); it makes old installations visible to the scheduler and guards the
-- follower below to one bump per owner per transaction.
CREATE TABLE event_dirty_ranges (
    dirty_range_id TEXT PRIMARY KEY
        CHECK (dirty_range_id = lower(dirty_range_id) AND length(dirty_range_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    range_start INTEGER NOT NULL,
    range_end INTEGER NOT NULL,
    reason TEXT NOT NULL,
    claimed_at INTEGER,
    claim_token TEXT
        CHECK (claim_token IS NULL OR
               (claim_token = lower(claim_token) AND length(claim_token) = 36)),
    created_at INTEGER NOT NULL,
    CHECK (range_start <= range_end),
    CHECK ((claimed_at IS NULL) = (claim_token IS NULL))
) STRICT;

CREATE INDEX idx_event_dirty_ranges_owner_claim ON event_dirty_ranges (owner_id, claimed_at, range_start, range_end);

-- TODO(port): the old row also had rebuild_lease_token and
-- rebuild_lease_expires_at, read by publish and written by no production
-- code (service.go:569-580, 729); they are not carried.
CREATE TABLE event_owner_state (
    owner_id INTEGER PRIMARY KEY REFERENCES users(user_id) ON DELETE CASCADE,
    active_algorithm_version TEXT NOT NULL,
    initialized_at INTEGER NOT NULL,
    last_full_rebuild_at INTEGER,
    automatic_rebuild_paused INTEGER NOT NULL DEFAULT 0
        CHECK (automatic_rebuild_paused IN (0, 1)),
    revision INTEGER NOT NULL DEFAULT 0 CHECK (revision >= 0),
    updated_at INTEGER NOT NULL,
    source_revision INTEGER NOT NULL DEFAULT 0,
    published_revision INTEGER NOT NULL DEFAULT 0
) STRICT;

CREATE TABLE event_projection_pipeline_state (
    owner_id INTEGER PRIMARY KEY REFERENCES users(user_id) ON DELETE CASCADE,
    source_revision INTEGER NOT NULL CHECK (source_revision > 0),
    projection_version INTEGER NOT NULL CHECK (projection_version > 0),
    applied_revision INTEGER NOT NULL DEFAULT 0
        CHECK (applied_revision >= 0 AND applied_revision <= source_revision),
    priority INTEGER NOT NULL CHECK (priority BETWEEN 1 AND 3),
    cursor TEXT,
    terminal_error TEXT,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE event_rebuild_runs (
    run_id TEXT PRIMARY KEY
        CHECK (run_id = lower(run_id) AND length(run_id) = 36),
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    state TEXT NOT NULL CHECK (state IN ('queued', 'running', 'succeeded', 'failed', 'stale')),
    requested_revision INTEGER NOT NULL,
    published_revision INTEGER,
    requested_at INTEGER NOT NULL,
    started_at INTEGER,
    finished_at INTEGER,
    event_count INTEGER NOT NULL DEFAULT 0,
    member_count INTEGER NOT NULL DEFAULT 0,
    error_code TEXT
) STRICT;

CREATE INDEX idx_event_rebuild_runs_active ON event_rebuild_runs (owner_id, state)
    WHERE state IN ('queued', 'running');
CREATE INDEX idx_event_rebuild_runs_owner_time ON event_rebuild_runs (owner_id, requested_at DESC, run_id DESC);

-- Follower of assets (followers.tsv): an Asset that is deleted (a purge,
-- legacy lifecycle/purge.go:243-247) invalidates its owner's events in the
-- statement that deletes it, whichever store issued it: the revisions move,
-- one ledger row is written and the projection is requested (the rows of
-- event.MarkEventFactsChangedTx and pipeline.RequestEventProjectionTx). The
-- ledger row at tx_now() guards it to one bump per owner per transaction.
CREATE TRIGGER event_owner_state_follow_asset_delete
AFTER DELETE ON assets
WHEN NOT EXISTS (
    SELECT 1 FROM event_dirty_ranges
    WHERE owner_id = OLD.owner_id AND reason = 'asset_purged' AND created_at = tx_now()
)
BEGIN
    INSERT INTO event_owner_state (owner_id, active_algorithm_version, initialized_at, revision, source_revision, published_revision, updated_at)
    VALUES (OLD.owner_id, 'events-v1', tx_now(), 0, 1, 0, tx_now())
    ON CONFLICT (owner_id) DO UPDATE SET
        source_revision = event_owner_state.source_revision + 1,
        revision = event_owner_state.revision + 1,
        updated_at = excluded.updated_at;
    INSERT INTO event_dirty_ranges (dirty_range_id, owner_id, range_start, range_end, reason, created_at)
    VALUES (tx_new_id(), OLD.owner_id, tx_now(), tx_now(), 'asset_purged', tx_now());
    INSERT INTO event_projection_pipeline_state (owner_id, source_revision, projection_version, applied_revision, priority, updated_at)
    VALUES (OLD.owner_id, (SELECT source_revision FROM event_owner_state WHERE owner_id = OLD.owner_id), 1, 0, 2, tx_now())
    ON CONFLICT (owner_id) DO UPDATE SET
        source_revision = MAX(event_projection_pipeline_state.source_revision, excluded.source_revision),
        projection_version = event_projection_pipeline_state.projection_version + 1,
        priority = CASE WHEN event_projection_pipeline_state.source_revision > event_projection_pipeline_state.applied_revision
            THEN MIN(event_projection_pipeline_state.priority, excluded.priority) ELSE excluded.priority END,
        terminal_error = NULL,
        updated_at = excluded.updated_at;
END;
