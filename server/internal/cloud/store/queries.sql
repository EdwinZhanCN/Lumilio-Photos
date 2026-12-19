-- name: CredentialByID :one
SELECT credential_id, provider, display_name, identity_hash, masked_identity, status, artifact_dir, owner_id, created_at, updated_at, public_config, secret_ciphertext
    FROM cloud_credentials WHERE credential_id = ?1;

-- name: CredentialByIdentity :one
-- Whatever its state: a removed credential keeps its identity hash and is
-- found (revival, sync_service.go:977-985).
SELECT credential_id, provider, display_name, identity_hash, masked_identity, status, artifact_dir, owner_id, created_at, updated_at, public_config, secret_ciphertext
    FROM cloud_credentials WHERE provider = ?1 AND identity_hash = ?2;

-- name: CredentialsOfOwner :many
SELECT credential_id, provider, display_name, identity_hash, masked_identity, status, artifact_dir, owner_id, created_at, updated_at, public_config, secret_ciphertext
    FROM cloud_credentials WHERE owner_id = ?1 AND status <> 'removed' ORDER BY created_at DESC, credential_id;

-- name: AllCredentials :many
SELECT credential_id, provider, display_name, identity_hash, masked_identity, status, artifact_dir, owner_id, created_at, updated_at, public_config, secret_ciphertext
    FROM cloud_credentials WHERE status <> 'removed' ORDER BY created_at DESC, credential_id;

-- name: WriteCredentialAuth :exec
-- An authentication result over a row (sync_service.go:1033-1060).
UPDATE cloud_credentials SET status = ?2, public_config = ?3, secret_ciphertext = ?4, artifact_dir = ?5, updated_at = ?6
    WHERE credential_id = ?1;

-- name: SetCredentialStatus :exec
UPDATE cloud_credentials SET status = ?2, updated_at = ?3 WHERE credential_id = ?1;

-- name: InsertCredential :exec
INSERT INTO cloud_credentials (credential_id, provider, display_name, identity_hash, masked_identity, status, public_config, secret_ciphertext, artifact_dir, owner_id, created_at, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?11);

-- name: RetireCredential :exec
-- Event remove: the secret, public config, artifact directory and masked
-- identity cleared, the identity hash kept (cloud_credentials.sql:55-63).
UPDATE cloud_credentials SET status = ?2, secret_ciphertext = NULL, public_config = '{}', artifact_dir = NULL, masked_identity = '', updated_at = ?3
    WHERE credential_id = ?1;

-- name: RunByID :one
SELECT run_id, repository_id, credential_id, owner_id, provider, status, resume_of_run_id, total_seen, downloaded_count, imported_count, skipped_count, failed_count, error, started_at, finished_at, created_at, updated_at
    FROM cloud_import_runs WHERE run_id = ?1;

-- name: ActiveRunWithOwner :one
-- The run that holds a Repository (queued, running or cancelling) and its
-- owner; at most one exists, the single-flight of StartRun.
SELECT status, owner_id FROM cloud_import_runs WHERE repository_id = ?1 AND status IN ('queued', 'running', 'cancelling')
    ORDER BY created_at, run_id LIMIT 1;

-- name: ActiveRunStatus :one
SELECT status FROM cloud_import_runs WHERE repository_id = ?1 AND status IN ('queued', 'running', 'cancelling')
    ORDER BY created_at, run_id LIMIT 1;

-- name: InsertRun :exec
INSERT INTO cloud_import_runs (run_id, repository_id, credential_id, provider, status, owner_id, resume_of_run_id, created_at, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8);

-- name: MarkRunStarted :exec
UPDATE cloud_import_runs SET status = ?2, started_at = ?3, updated_at = ?3 WHERE run_id = ?1 AND status = 'queued';

-- name: AddRunCounts :execrows
-- Whatever the run's state: the final flush of a goroutine lands after a
-- cancel too (sync_service.go:872).
UPDATE cloud_import_runs SET total_seen = total_seen + ?2, downloaded_count = downloaded_count + ?3,
    imported_count = imported_count + ?4, skipped_count = skipped_count + ?5, failed_count = failed_count + ?6, updated_at = ?7
    WHERE run_id = ?1;

-- name: FinishRun :exec
-- Fenced on the state the step read.
UPDATE cloud_import_runs SET status = sqlc.arg(status), error = sqlc.arg(error), finished_at = sqlc.arg(finished_at), updated_at = sqlc.arg(finished_at)
    WHERE run_id = sqlc.arg(run_id) AND status = sqlc.arg(from_status);

-- name: BeginRunCancel :exec
UPDATE cloud_import_runs SET status = sqlc.arg(status), error = NULL, updated_at = sqlc.arg(updated_at)
    WHERE run_id = sqlc.arg(run_id) AND status = sqlc.arg(from_status);

-- name: FinalizeRunCancel :exec
UPDATE cloud_import_runs SET status = sqlc.arg(status), error = NULL, finished_at = sqlc.arg(finished_at), updated_at = sqlc.arg(finished_at)
    WHERE run_id = sqlc.arg(run_id) AND status = sqlc.arg(from_status);

-- name: RecoverRuns :execrows
-- Startup recovery of one active state, for the owners in [owner_lo, owner_hi].
-- The bounds are written as two comparisons, not BETWEEN: sqlc v1.30.0 drops
-- the parameters of a BETWEEN from the query it reports.
-- param from_status: string
UPDATE cloud_import_runs SET status = sqlc.arg(status), error = CASE WHEN sqlc.arg(from_status) = 'cancelling' THEN NULL ELSE error END, finished_at = sqlc.arg(finished_at), updated_at = sqlc.arg(finished_at)
    WHERE status = sqlc.arg(from_status) AND owner_id >= sqlc.arg(owner_lo) AND owner_id <= sqlc.arg(owner_hi);

-- name: CursorOf :one
SELECT cursor_value FROM cloud_sync_cursors WHERE repository_id = ?1 AND credential_id = ?2 AND provider = ?3;

-- name: SaveCursor :exec
INSERT INTO cloud_sync_cursors (repository_id, credential_id, provider, cursor_value, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5)
    ON CONFLICT (repository_id, credential_id, provider) DO UPDATE SET cursor_value = ?4, updated_at = ?5;

-- name: DeleteCursor :exec
DELETE FROM cloud_sync_cursors WHERE repository_id = ?1 AND credential_id = ?2 AND provider = ?3;

-- name: SyncFileOf :one
SELECT remote_key, etag, local_hash, asset_id, synced_at FROM cloud_sync_files
    WHERE repository_id = ?1 AND credential_id = ?2 AND provider = ?3 AND remote_key = ?4;

-- name: MarkSyncFile :exec
-- The upsert overwrites asset_id: NULL when the materializer deduped
-- (cloud_sync.sql:19-23).
INSERT INTO cloud_sync_files (repository_id, credential_id, provider, remote_key, etag, local_hash, asset_id, synced_at)
    VALUES (?1, ?2, ?3, ?4, ?5, '', ?6, ?7)
    ON CONFLICT (repository_id, credential_id, provider, remote_key) DO UPDATE SET etag = ?5, local_hash = '', asset_id = ?6, synced_at = ?7;

-- name: BindingOf :one
SELECT repository_id, credential_id, owner_id, provider, remote_scope, enabled, last_import_run_id, created_at, updated_at
    FROM repository_cloud_bindings WHERE repository_id = ?1 AND credential_id = ?2;

-- name: BindingsOfRepository :many
SELECT repository_id, credential_id, owner_id, provider, remote_scope, enabled, last_import_run_id, created_at, updated_at
    FROM repository_cloud_bindings WHERE repository_id = ?1 ORDER BY created_at DESC, credential_id;

-- name: NewestEnabledBinding :one
SELECT repository_id, credential_id, owner_id, provider, remote_scope, enabled, last_import_run_id, created_at, updated_at
    FROM repository_cloud_bindings WHERE repository_id = ?1 AND enabled = 1 ORDER BY created_at DESC, credential_id LIMIT 1;

-- name: EnabledBinding :one
SELECT repository_id, credential_id, owner_id, provider, remote_scope, enabled, last_import_run_id, created_at, updated_at
    FROM repository_cloud_bindings WHERE repository_id = ?1 AND credential_id = ?2 AND enabled = 1;

-- name: DisableBindings :exec
UPDATE repository_cloud_bindings SET enabled = 0, updated_at = ?2 WHERE credential_id = ?1;

-- name: SetBindingLastRun :exec
UPDATE repository_cloud_bindings SET last_import_run_id = ?3, updated_at = ?4 WHERE repository_id = ?1 AND credential_id = ?2;

-- name: RepositoryExists :one
SELECT 1 AS found FROM repositories WHERE repo_id = ?1;

-- name: UpsertBinding :exec
INSERT INTO repository_cloud_bindings (repository_id, credential_id, provider, owner_id, remote_scope, enabled, last_import_run_id, created_at, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, 1, NULL, ?6, ?6)
    ON CONFLICT (repository_id, credential_id) DO UPDATE SET owner_id = ?4, remote_scope = ?5, enabled = 1, updated_at = ?6;
