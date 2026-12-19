-- The tables of the people unit (DESIGN 5.4, 6.3): the faces detected in an
-- Asset, the people (face clusters) they are grouped into, and the fence a
-- people rebuild holds against applies of face results. Times are INTEGER
-- microseconds UTC; identifiers of Assets and Repositories are lower-case
-- UUID text; face and cluster ids are the contract's integers. The references
-- to users, repositories and assets are followers of the earlier units
-- (followers.tsv, DESIGN 6.3 form A): a user's removal removes the people, a
-- purge of an Asset removes its face result, its faces and, with them, their
-- memberships.
--
-- face_clusters.owner_id is NOT NULL here: the old column was nullable for
-- clusters of ownerless Assets, and an Asset has an owner in this catalog.
-- is_confirmed, is_hidden and hidden_at are the state of the machine
-- person-cluster, is_manual of face-cluster-membership; both are written only
-- by the types of this package along a cell of their tables. The triggers
-- face_* keep the counters that a cascade changes (followers.tsv, intra-unit
-- derived state).

CREATE TABLE face_results (
    asset_id TEXT PRIMARY KEY REFERENCES assets(asset_id) ON DELETE CASCADE,
    model_id TEXT NOT NULL,
    total_faces INTEGER NOT NULL DEFAULT 0 CHECK (total_faces >= 0),
    processing_time_ms INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE face_clusters (
    cluster_id INTEGER PRIMARY KEY,
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE CASCADE,
    cluster_name TEXT,
    representative_face_id INTEGER REFERENCES face_items(id) ON DELETE SET NULL,
    confidence_score REAL NOT NULL DEFAULT 0,
    member_count INTEGER NOT NULL DEFAULT 0 CHECK (member_count >= 0),
    is_confirmed INTEGER NOT NULL DEFAULT 0 CHECK (is_confirmed IN (0, 1)),
    is_hidden INTEGER NOT NULL DEFAULT 0 CHECK (is_hidden IN (0, 1)),
    hidden_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

-- A face id is never reused: a recognition plan's high-water id must bound
-- every face inserted after it, and a deleted face's id never names another.
CREATE TABLE face_items (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    asset_id TEXT NOT NULL REFERENCES face_results(asset_id) ON DELETE CASCADE,
    face_id TEXT,
    bounding_box TEXT NOT NULL CHECK (json_valid(bounding_box)), -- go:db.JSON
    confidence REAL NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    age_group TEXT,
    gender TEXT,
    ethnicity TEXT,
    expression TEXT,
    face_size INTEGER,
    crop_fence TEXT,
    crop_version TEXT,
    crop_name TEXT,
    embedding BLOB, -- go:db.Vector
    embedding_model TEXT,
    is_primary INTEGER NOT NULL DEFAULT 0 CHECK (is_primary IN (0, 1)),
    quality_score REAL CHECK (quality_score IS NULL OR quality_score BETWEEN 0 AND 1),
    blur_score REAL CHECK (blur_score IS NULL OR blur_score BETWEEN 0 AND 1),
    pose_angles TEXT CHECK (pose_angles IS NULL OR json_valid(pose_angles)), -- go:db.JSON
    created_at INTEGER NOT NULL,
    repository_id TEXT REFERENCES repositories(repo_id) ON DELETE CASCADE,
    CHECK ((crop_name IS NULL) = (crop_fence IS NULL) AND (crop_name IS NULL) = (crop_version IS NULL))
) STRICT;

CREATE TABLE face_cluster_members (
    id INTEGER PRIMARY KEY,
    cluster_id INTEGER NOT NULL REFERENCES face_clusters(cluster_id) ON DELETE CASCADE,
    face_id INTEGER NOT NULL REFERENCES face_items(id) ON DELETE CASCADE,
    similarity_score REAL NOT NULL CHECK (similarity_score BETWEEN 0 AND 1),
    confidence REAL NOT NULL CHECK (confidence BETWEEN 0 AND 1),
    is_manual INTEGER NOT NULL DEFAULT 0 CHECK (is_manual IN (0, 1)),
    created_at INTEGER NOT NULL,
    UNIQUE (cluster_id, face_id),
    UNIQUE (face_id)
) STRICT;

-- The rebuild fence (DESIGN 6.6, amendments 004, 012, 013, 564): at most one
-- row, naming the rebuild that set it by its id alone. A rebuild's first
-- transaction replaces whatever row there is; a clear deletes the row only
-- while it still names the clearing rebuild.
CREATE TABLE people_rebuild_fence (
    slot INTEGER PRIMARY KEY CHECK (slot = 1),
    rebuild_id TEXT NOT NULL CHECK (rebuild_id = lower(rebuild_id) AND length(rebuild_id) = 36),
    set_at INTEGER NOT NULL
) STRICT;

CREATE INDEX face_cluster_members_cluster_idx ON face_cluster_members (cluster_id);
CREATE INDEX face_cluster_members_similarity_idx ON face_cluster_members (similarity_score);
CREATE INDEX face_clusters_confirmed_idx ON face_clusters (is_confirmed) WHERE is_confirmed = 1;
CREATE INDEX face_clusters_hidden_idx ON face_clusters (is_hidden, updated_at DESC);
CREATE INDEX face_clusters_owner_idx ON face_clusters (owner_id);
CREATE INDEX face_clusters_representative_idx ON face_clusters (representative_face_id);
CREATE INDEX face_items_age_group_idx ON face_items (age_group);
CREATE INDEX face_items_asset_id_idx ON face_items (asset_id);
CREATE INDEX face_items_cluster_candidate_idx ON face_items (confidence, face_size) WHERE embedding IS NOT NULL;
CREATE INDEX face_items_confidence_idx ON face_items (confidence);
CREATE INDEX face_items_embedding_model_idx ON face_items (embedding_model) WHERE embedding IS NOT NULL;
CREATE INDEX face_items_ethnicity_idx ON face_items (ethnicity);
CREATE INDEX face_items_expression_idx ON face_items (expression);
CREATE INDEX face_items_face_id_idx ON face_items (face_id) WHERE face_id IS NOT NULL;
CREATE INDEX face_items_gender_idx ON face_items (gender);
CREATE INDEX face_items_is_primary_idx ON face_items (is_primary) WHERE is_primary = 1;
CREATE INDEX face_items_repository_idx ON face_items (repository_id);
CREATE INDEX face_results_created_at_idx ON face_results (created_at);
CREATE INDEX face_results_model_id_idx ON face_results (model_id);

CREATE TRIGGER face_cluster_members_count_delete AFTER DELETE ON face_cluster_members BEGIN
    UPDATE face_clusters
    SET member_count = max(member_count - 1, 0)
    WHERE cluster_id = old.cluster_id;
END;

CREATE TRIGGER face_cluster_members_count_insert AFTER INSERT ON face_cluster_members BEGIN
    UPDATE face_clusters
    SET member_count = member_count + 1
    WHERE cluster_id = new.cluster_id;
END;

CREATE TRIGGER face_items_count_delete AFTER DELETE ON face_items BEGIN
    UPDATE face_results
    SET total_faces = (SELECT count(*) FROM face_items WHERE asset_id = old.asset_id)
    WHERE asset_id = old.asset_id;
END;

CREATE TRIGGER face_items_count_insert AFTER INSERT ON face_items BEGIN
    UPDATE face_results
    SET total_faces = (SELECT count(*) FROM face_items WHERE asset_id = new.asset_id)
    WHERE asset_id = new.asset_id;
END;
