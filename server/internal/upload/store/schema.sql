-- The table of the upload unit (DESIGN 5.4): repository_staging_commits, the
-- state of the machine repository-staging-commit (legacy migration 000001,
-- :1233-1258, 1894-1896). Times are INTEGER microseconds UTC; identifiers are
-- lower-case UUID text.
--
-- The foreign keys are the old schema's (followers.tsv M:1237, 1238, 1251,
-- 1252): the row goes with its Repository; the owner is never deleted
-- (ON DELETE NO ACTION); a purged entry or Asset leaves the completed row with
-- NULL.

CREATE TABLE repository_staging_commits (
    commit_id TEXT PRIMARY KEY
        CHECK (commit_id = lower(commit_id) AND length(commit_id) = 36),
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE NO ACTION,
    source_kind TEXT NOT NULL CHECK (source_kind IN ('upload', 'cloud')),
    staging_path TEXT NOT NULL,
    target_path TEXT,
    original_filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    full_hash TEXT NOT NULL
        CHECK (full_hash = lower(full_hash) AND length(full_hash) = 64),
    file_size INTEGER NOT NULL CHECK (file_size >= 0),
    quick_fingerprint TEXT,
    quick_fingerprint_version TEXT,
    status TEXT NOT NULL DEFAULT 'prepared'
        CHECK (status IN ('prepared', 'committing', 'committed', 'quarantined', 'completed')),
    entry_id TEXT REFERENCES repository_entries(entry_id) ON DELETE SET NULL,
    asset_id TEXT REFERENCES assets(asset_id) ON DELETE SET NULL,
    failure_code TEXT,
    failure_detail TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    completed_at INTEGER
) STRICT;

-- The recovery listing: the rows whose staging bytes must be kept.
CREATE INDEX idx_repository_staging_commits_recovery
    ON repository_staging_commits (status, updated_at, commit_id)
    WHERE status IN ('prepared', 'committing', 'committed');
