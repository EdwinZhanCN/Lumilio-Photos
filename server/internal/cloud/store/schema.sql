-- The tables of the cloud unit (DESIGN 5.4, 6.3): provider credentials, import
-- runs, the pagination cursor and the per-file etag of each source, and the
-- bindings of a credential to a Repository. Times are INTEGER microseconds
-- UTC; identifiers are lower-case UUID text; a user id is the contract's
-- integer. The references to users, repositories and assets are followers of
-- the earlier units (followers.tsv, DESIGN 6.3 form A): a Repository's
-- removal removes its runs, cursors, synced files and bindings; an Asset's
-- purge only clears the file rows' asset_id, which keeps their etag, so a
-- file the user deleted is not downloaded again (questions.md E82).
--
-- cloud_credentials.status is the state of the machine cloud-credential and
-- cloud_import_runs.status of cloud-import-run; both are written only by the
-- types of this package along a cell of their tables. A retired credential is
-- never deleted: its runs, cursors and files keep a reference to it.

CREATE TABLE cloud_credentials (
    credential_id TEXT PRIMARY KEY
        CHECK (credential_id = lower(credential_id) AND length(credential_id) = 36),
    provider TEXT NOT NULL,
    display_name TEXT NOT NULL,
    identity_hash TEXT NOT NULL,
    masked_identity TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'connected'
        CHECK (status IN ('connected', 'pending_challenge', 'disabled', 'error', 'removed')),
    artifact_dir TEXT,
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE NO ACTION,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    public_config TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(public_config)),
    secret_ciphertext BLOB,
    UNIQUE (provider, identity_hash)
) STRICT;

CREATE TABLE cloud_import_runs (
    run_id TEXT PRIMARY KEY CHECK (run_id = lower(run_id) AND length(run_id) = 36),
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    credential_id TEXT NOT NULL REFERENCES cloud_credentials(credential_id) ON DELETE RESTRICT,
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE NO ACTION,
    provider TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'queued'
        CHECK (status IN ('queued', 'running', 'cancelling', 'completed', 'failed', 'interrupted', 'cancelled')),
    resume_of_run_id TEXT REFERENCES cloud_import_runs(run_id) ON DELETE SET NULL,
    total_seen INTEGER NOT NULL DEFAULT 0 CHECK (total_seen >= 0),
    downloaded_count INTEGER NOT NULL DEFAULT 0 CHECK (downloaded_count >= 0),
    imported_count INTEGER NOT NULL DEFAULT 0 CHECK (imported_count >= 0),
    skipped_count INTEGER NOT NULL DEFAULT 0 CHECK (skipped_count >= 0),
    failed_count INTEGER NOT NULL DEFAULT 0 CHECK (failed_count >= 0),
    error TEXT,
    started_at INTEGER,
    finished_at INTEGER,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE cloud_sync_cursors (
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    cursor_value TEXT NOT NULL DEFAULT '',
    updated_at INTEGER NOT NULL,
    credential_id TEXT NOT NULL REFERENCES cloud_credentials(credential_id) ON DELETE CASCADE,
    PRIMARY KEY (repository_id, credential_id, provider)
) STRICT;

CREATE TABLE cloud_sync_files (
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    provider TEXT NOT NULL,
    remote_key TEXT NOT NULL,
    etag TEXT NOT NULL DEFAULT '',
    local_hash TEXT NOT NULL DEFAULT '',
    asset_id TEXT REFERENCES assets(asset_id) ON DELETE SET NULL,
    synced_at INTEGER NOT NULL,
    credential_id TEXT NOT NULL REFERENCES cloud_credentials(credential_id) ON DELETE CASCADE,
    PRIMARY KEY (repository_id, credential_id, provider, remote_key)
) STRICT;

CREATE TABLE repository_cloud_bindings (
    repository_id TEXT NOT NULL REFERENCES repositories(repo_id) ON DELETE CASCADE,
    credential_id TEXT NOT NULL REFERENCES cloud_credentials(credential_id) ON DELETE RESTRICT,
    owner_id INTEGER NOT NULL REFERENCES users(user_id) ON DELETE NO ACTION,
    provider TEXT NOT NULL,
    remote_scope TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(remote_scope)),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    last_import_run_id TEXT REFERENCES cloud_import_runs(run_id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (repository_id, credential_id)
) STRICT;

CREATE INDEX idx_cloud_credentials_owner_created ON cloud_credentials (owner_id, created_at DESC);
CREATE INDEX idx_cloud_credentials_provider_status ON cloud_credentials (provider, status);
CREATE INDEX idx_cloud_import_runs_credential_created ON cloud_import_runs (credential_id, created_at DESC);
CREATE INDEX idx_cloud_import_runs_owner_created ON cloud_import_runs (owner_id, created_at DESC);
CREATE INDEX idx_cloud_import_runs_repository_created ON cloud_import_runs (repository_id, created_at DESC);
CREATE INDEX idx_cloud_import_runs_status ON cloud_import_runs (status);
CREATE INDEX idx_cloud_sync_files_asset ON cloud_sync_files (asset_id);
CREATE INDEX idx_repository_cloud_bindings_credential ON repository_cloud_bindings (credential_id);
CREATE INDEX idx_repository_cloud_bindings_owner ON repository_cloud_bindings (owner_id, created_at DESC);
