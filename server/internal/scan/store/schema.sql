-- The table of the scan unit (DESIGN 5.4): the scans of a Repository. Times
-- are INTEGER microseconds UTC; identifiers are lower-case UUID text.
--
-- repository_scans is the state of repository-scan (legacy
-- repository_scans, M:1195). A Repository's removal takes its scans with it:
-- the reference is a follower of storage-core's repositories (followers.tsv,
-- DESIGN 6.3 form A). status is the state and nothing else; the cancellation
-- flag is not a state (cancel-request leaves a running scan's status as it
-- is).

CREATE TABLE repository_scans (
    scan_id TEXT PRIMARY KEY CHECK (scan_id = lower(scan_id) AND length(scan_id) = 36),
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    trigger TEXT NOT NULL CHECK (trigger IN ('manual', 'periodic', 'watcher', 'startup', 'settle')),
    -- '' means the whole Repository; otherwise a relative directory path.
    scope_path TEXT NOT NULL CHECK (substr(scope_path, 1, 1) <> '/'),
    status TEXT NOT NULL CHECK (status IN ('queued', 'walking', 'sweeping', 'completed', 'offline', 'failed', 'cancelled')),
    -- The last directory whose diff is committed; the walk resumes after it.
    resume_after_path TEXT,
    -- A settle follow-up is not runnable before this time; NULL is now.
    not_before INTEGER, -- go:db.Time
    requested_by TEXT,
    seen INTEGER NOT NULL DEFAULT 0 CHECK (seen >= 0),
    new_entries INTEGER NOT NULL DEFAULT 0 CHECK (new_entries >= 0),
    changed INTEGER NOT NULL DEFAULT 0 CHECK (changed >= 0),
    hashed INTEGER NOT NULL DEFAULT 0 CHECK (hashed >= 0),
    bytes_hashed INTEGER NOT NULL DEFAULT 0 CHECK (bytes_hashed >= 0),
    missing INTEGER NOT NULL DEFAULT 0 CHECK (missing >= 0),
    restored INTEGER NOT NULL DEFAULT 0 CHECK (restored >= 0),
    moved INTEGER NOT NULL DEFAULT 0 CHECK (moved >= 0),
    deferred INTEGER NOT NULL DEFAULT 0 CHECK (deferred >= 0),
    errors INTEGER NOT NULL DEFAULT 0 CHECK (errors >= 0),
    error_code TEXT,
    cancellation_requested INTEGER NOT NULL DEFAULT 0 CHECK (cancellation_requested IN (0, 1)),
    created_at INTEGER NOT NULL,
    started_at INTEGER,
    finished_at INTEGER,
    updated_at INTEGER NOT NULL
) STRICT;

-- At most one queued scan, and one walking or sweeping, per Repository.
CREATE UNIQUE INDEX repository_scans_one_queued
    ON repository_scans(repository_id) WHERE status = 'queued';
CREATE UNIQUE INDEX repository_scans_one_running
    ON repository_scans(repository_id) WHERE status IN ('walking', 'sweeping');
CREATE INDEX idx_repository_scans_history ON repository_scans(repository_id, created_at DESC);

-- One row per Repository summarizing its scans for monitoring: whether a scan
-- is queued or running, and the error of the latest finished scan when it
-- failed (legacy repository_scan_state, M:1563-1590).
CREATE VIEW repository_scan_state AS
SELECT
    repository.repo_id AS repository_id,
    EXISTS (
        SELECT 1 FROM repository_scans scan
        WHERE scan.repository_id = repository.repo_id AND scan.status IN ('queued', 'walking', 'sweeping')
    ) AS pending,
    (
        SELECT min(scan.created_at) FROM repository_scans scan
        WHERE scan.repository_id = repository.repo_id AND scan.status IN ('queued', 'walking', 'sweeping')
    ) AS pending_since,
    (
        SELECT CASE WHEN scan.status = 'failed' THEN COALESCE(scan.error_code, 'repository_scan_failed') END
        FROM repository_scans scan
        WHERE scan.repository_id = repository.repo_id AND scan.status NOT IN ('queued', 'walking', 'sweeping')
        ORDER BY scan.created_at DESC, scan.scan_id DESC
        LIMIT 1
    ) AS terminal_error,
    (
        SELECT max(scan.finished_at) FROM repository_scans scan
        WHERE scan.repository_id = repository.repo_id AND scan.status = 'completed'
    ) AS completed_at,
    COALESCE((
        SELECT max(scan.updated_at) FROM repository_scans scan WHERE scan.repository_id = repository.repo_id
    ), repository.updated_at) AS updated_at
FROM repositories repository;
