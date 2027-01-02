-- The tables of the duplicate unit (DESIGN 5.4, 6.3): a duplicate group, its
-- members and the evidence edges that join them. Times are INTEGER microseconds
-- UTC; identifiers are lower-case UUID text; a user id is the contract's
-- integer.
--
-- duplicate_groups is the state of duplicate-group: the row's existence is
-- Absent against pending, merged and dismissed; the status moves from pending,
-- and back to it when a merge is undone (store.Groups). merge_changes is what
-- the merge changed of the keeper (duplicate.Changes), for that undo. The references to users, repositories and assets
-- are followers of the earlier units (followers.tsv, DESIGN 6.3 form A): a
-- removed Repository or user takes its groups, a purged Asset leaves its group
-- as a member and an edge and takes the keeper columns with SET NULL.

CREATE TABLE duplicate_groups (
    group_id TEXT PRIMARY KEY CHECK (group_id = lower(group_id) AND length(group_id) = 36),
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    owner_id INTEGER REFERENCES users(user_id) ON DELETE CASCADE,
    method TEXT NOT NULL CHECK (method IN ('exact', 'phash', 'mixed')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'merged', 'dismissed')),
    asset_count INTEGER NOT NULL DEFAULT 0,
    total_size INTEGER NOT NULL DEFAULT 0,
    recommended_keeper_asset_id TEXT REFERENCES assets(asset_id) ON DELETE SET NULL,
    keeper_asset_id TEXT REFERENCES assets(asset_id) ON DELETE SET NULL,
    detection_version TEXT NOT NULL DEFAULT 'duplicates-v1',
    detected_at INTEGER NOT NULL,
    resolved_at INTEGER,
    merge_changes TEXT CHECK (json_valid(merge_changes)),
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    CHECK ((status = 'merged') = (merge_changes IS NOT NULL))
) STRICT;

CREATE TABLE duplicate_group_assets (
    group_id TEXT NOT NULL REFERENCES duplicate_groups(group_id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    role TEXT NOT NULL DEFAULT 'candidate' CHECK (role IN ('candidate', 'keeper', 'duplicate')),
    file_size INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (group_id, asset_id)
) STRICT;

CREATE TABLE duplicate_group_edges (
    group_id TEXT NOT NULL REFERENCES duplicate_groups(group_id) ON DELETE CASCADE,
    asset_id_a TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    asset_id_b TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    method TEXT NOT NULL CHECK (method IN ('exact', 'phash')),
    distance REAL NOT NULL DEFAULT 0,
    confidence REAL NOT NULL DEFAULT 1 CHECK (confidence BETWEEN 0 AND 1),
    PRIMARY KEY (group_id, asset_id_a, asset_id_b, method),
    CHECK (asset_id_a < asset_id_b)
) STRICT;

CREATE INDEX idx_duplicate_group_assets_asset ON duplicate_group_assets (asset_id);
CREATE INDEX idx_duplicate_group_edges_assets ON duplicate_group_edges (asset_id_a, asset_id_b);
CREATE INDEX idx_duplicate_groups_owner_repo ON duplicate_groups (owner_id, repository_id);
CREATE INDEX idx_duplicate_groups_repo_status ON duplicate_groups (repository_id, status, detected_at DESC);
CREATE INDEX idx_duplicate_groups_status ON duplicate_groups (status);
