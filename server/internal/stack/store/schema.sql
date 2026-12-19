-- The tables of the stack unit (DESIGN 5.4, 6.3): presentation stacks of
-- logical media items, and the membership of an item in at most one stack.
-- Times are INTEGER microseconds UTC; identifiers are lower-case UUID text;
-- a user id is the contract's integer.
--
-- asset_stacks is the state of asset-stack: the row's existence is Absent
-- against manual and burst, and stack_kind never changes after the insert.
-- The references to users, repositories and media_items are followers of the
-- earlier units (followers.tsv, DESIGN 6.3 form A): a removed Repository takes
-- its stacks (the compose of its removal re-homes first, RehomeStacks), a
-- purged media item leaves its stack and takes the cover with SET NULL, and a
-- user is never deleted.

CREATE TABLE asset_stacks (
    stack_id TEXT PRIMARY KEY CHECK (stack_id = lower(stack_id) AND length(stack_id) = 36),
    owner_id INTEGER REFERENCES users(user_id) ON DELETE NO ACTION,
    repository_id TEXT REFERENCES repositories(repo_id) ON DELETE CASCADE,
    stack_kind TEXT NOT NULL DEFAULT 'manual' CHECK (stack_kind IN ('manual', 'burst')),
    cover_media_item_id TEXT REFERENCES media_items(media_item_id) ON DELETE SET NULL,
    group_key TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

-- A media item is in at most one stack (the primary key).
CREATE TABLE asset_stack_members (
    media_item_id TEXT PRIMARY KEY REFERENCES media_items(media_item_id) ON DELETE CASCADE,
    stack_id TEXT NOT NULL REFERENCES asset_stacks(stack_id) ON DELETE CASCADE,
    position INTEGER NOT NULL DEFAULT 0,
    created_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_asset_stack_members_stack ON asset_stack_members (stack_id);
CREATE INDEX idx_asset_stack_members_stack_position ON asset_stack_members (stack_id, position, media_item_id);
CREATE INDEX idx_asset_stacks_kind ON asset_stacks (stack_kind, stack_id);

-- One burst stack per key.
CREATE UNIQUE INDEX idx_asset_stacks_burst_group_key ON asset_stacks (group_key)
    WHERE stack_kind = 'burst' AND group_key IS NOT NULL;

-- A purged Asset takes its media item and, through the cascade of
-- asset_stack_members.media_item_id, its membership: a stack left with fewer
-- than two members goes with it (event member-purged; legacy
-- lifecycle/purge.go:226-236). A membership removed while its media item
-- still exists is the stack unit's own change, which normalizes itself.
CREATE TRIGGER asset_stacks_follow_member_delete
AFTER DELETE ON asset_stack_members
WHEN NOT EXISTS (SELECT 1 FROM media_items WHERE media_item_id = OLD.media_item_id)
BEGIN
    DELETE FROM asset_stacks
    WHERE stack_id = OLD.stack_id
      AND (SELECT count(*) FROM asset_stack_members WHERE stack_id = OLD.stack_id) < 2;
END;
