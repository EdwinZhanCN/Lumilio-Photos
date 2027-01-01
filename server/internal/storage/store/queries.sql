-- name: RepositoryByID :one
SELECT repo_id, name, path, config, reachability, activity, pause_reason, role, default_owner_id, storage_location_id, path_case, path_normalization, created_at, updated_at, activity_holder FROM repositories WHERE repo_id = ?1;

-- name: RepositoryByPath :one
SELECT repo_id, name, path, config, reachability, activity, pause_reason, role, default_owner_id, storage_location_id, path_case, path_normalization, created_at, updated_at, activity_holder FROM repositories WHERE path = ?1;

-- name: PrimaryRepository :one
SELECT repo_id, name, path, config, reachability, activity, pause_reason, role, default_owner_id, storage_location_id, path_case, path_normalization, created_at, updated_at, activity_holder FROM repositories WHERE role = 'primary';

-- name: ListRepositories :many
-- Newest first.
SELECT repo_id, name, path, config, reachability, activity, pause_reason, role, default_owner_id, storage_location_id, path_case, path_normalization, created_at, updated_at, activity_holder FROM repositories ORDER BY created_at DESC, rowid ASC;

-- name: RepositoriesByLocation :many
SELECT repo_id, name, path, config, reachability, activity, pause_reason, role, default_owner_id, storage_location_id, path_case, path_normalization, created_at, updated_at, activity_holder FROM repositories WHERE storage_location_id = ?1 ORDER BY created_at DESC, rowid ASC;

-- name: HostOwner :one
-- The primary Repository's owner when set, else the earliest user (the old
-- GetHostOwnerID); both branches select a non-NULL user id.
-- column host_user: int64
SELECT candidate.host_user
FROM (
    SELECT default_owner_id AS host_user, 0 AS priority, created_at, repo_id AS tie_breaker
    FROM repositories WHERE role = 'primary' AND default_owner_id IS NOT NULL
    UNION ALL
    SELECT user_id AS host_user, 1 AS priority, created_at, user_id AS tie_breaker FROM users
) candidate
ORDER BY candidate.priority ASC, candidate.created_at ASC, candidate.tie_breaker ASC
LIMIT 1;

-- name: CountDefaultLocations :one
SELECT COUNT(*) FROM storage_locations WHERE kind = 'default';

-- name: CountPrimaries :one
-- RuntimeFacts and freshFacts.
SELECT COUNT(*) FROM repositories WHERE role = 'primary';

-- name: InsertRepository :exec
-- The reachability is (none) x create's outcome, the activity the machine's Initial `idle`.
INSERT INTO repositories (repo_id, name, path, config, reachability, activity, pause_reason, role,
    default_owner_id, storage_location_id, path_case, path_normalization, created_at, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14);

-- name: UpdateRepository :execresult
-- The settings no machine owns.
UPDATE repositories SET name = ?2, config = ?3, default_owner_id = ?4, updated_at = ?5 WHERE repo_id = ?1;

-- name: WriteReachIdle :exec
-- The reachability, and the pause of the maintenance the row leaves cleared.
UPDATE repositories SET reachability = ?2, activity = 'idle', pause_reason = '', activity_holder = '', updated_at = ?3 WHERE repo_id = ?1;

-- name: WriteReach :exec
UPDATE repositories SET reachability = ?2, updated_at = ?3 WHERE repo_id = ?1;

-- name: BeginMaintenance :exec
UPDATE repositories SET reachability = 'maintenance', activity = 'paused', pause_reason = 'maintenance', activity_holder = '', updated_at = ?2 WHERE repo_id = ?1;

-- name: CutOver :exec
UPDATE repositories SET path = ?2, storage_location_id = ?3, path_case = ?4, path_normalization = ?5, updated_at = ?6 WHERE repo_id = ?1;

-- name: BeginActivity :exec
UPDATE repositories SET activity = ?2, pause_reason = '', activity_holder = ?3, updated_at = ?4 WHERE repo_id = ?1;

-- name: ClearActivity :exec
UPDATE repositories SET activity = 'idle', pause_reason = '', activity_holder = '', updated_at = ?2 WHERE repo_id = ?1;

-- name: ResetHeld :execresult
UPDATE repositories SET activity = 'idle', pause_reason = '', activity_holder = '', updated_at = ?1 WHERE activity IN ('scanning', 'importing', 'processing');

-- name: PauseLowSpace :exec
UPDATE repositories SET activity = 'paused', pause_reason = 'low_space', activity_holder = '', updated_at = ?2 WHERE repo_id = ?1;

-- name: LocationByID :one
SELECT storage_location_id, name, path, kind, status, mount_fingerprint, created_at, updated_at FROM storage_locations WHERE storage_location_id = ?1;

-- name: LocationByPath :one
SELECT storage_location_id, name, path, kind, status, mount_fingerprint, created_at, updated_at FROM storage_locations WHERE path = ?1;

-- name: DefaultLocation :one
SELECT storage_location_id, name, path, kind, status, mount_fingerprint, created_at, updated_at FROM storage_locations WHERE kind = 'default';

-- name: ListLocations :many
-- The default first, then by registration.
SELECT storage_location_id, name, path, kind, status, mount_fingerprint, created_at, updated_at FROM storage_locations ORDER BY kind ASC, created_at ASC, storage_location_id ASC;

-- name: ChildCount :one
-- childCount and freshFacts.
SELECT COUNT(*) FROM repositories WHERE storage_location_id = ?1;

-- name: PendingLocationCommands :one
SELECT COUNT(*) FROM storage_operations
    WHERE target_type = 'storage_location' AND target_id = ?1
    AND (status = 'running' OR (status = 'failed' AND phase = 'rollback_required'));

-- name: InsertLocation :exec
-- The kind and the status are the (none) row's outcomes of the creating events.
INSERT INTO storage_locations (storage_location_id, name, path, kind, status, mount_fingerprint, created_at, updated_at) VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8);

-- name: CommitReconnect :exec
-- The status is maintenance x reconnect-commit's outcome. The fingerprint is
-- kept once set (the old upsert), set when empty.
-- param mount_fingerprint: string
UPDATE storage_locations SET name = sqlc.arg(name), path = sqlc.arg(path), status = sqlc.arg(status),
    mount_fingerprint = CASE WHEN mount_fingerprint = '' THEN sqlc.arg(mount_fingerprint) ELSE mount_fingerprint END, updated_at = sqlc.arg(updated_at)
    WHERE storage_location_id = sqlc.arg(storage_location_id);

-- name: ReconcileLocation :exec
UPDATE storage_locations SET name = ?2, status = ?3, updated_at = ?4 WHERE storage_location_id = ?1;

-- name: SetMountFingerprint :execresult
UPDATE storage_locations SET mount_fingerprint = ?2, updated_at = ?3 WHERE storage_location_id = ?1;

-- name: DeleteLocation :exec
-- Delete and ReplaceUnusedDefault.
DELETE FROM storage_locations WHERE storage_location_id = ?1;

-- name: SetLocationStatus :exec
UPDATE storage_locations SET status = ?2, updated_at = ?3 WHERE storage_location_id = ?1;

-- name: OperationByID :one
SELECT operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id, host_instance_id,
    target_type, target_id, phase, status, result, state, undo_step, error FROM storage_operations WHERE operation_id = ?1;

-- name: OperationByRequestID :one
SELECT operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id, host_instance_id,
    target_type, target_id, phase, status, result, state, undo_step, error FROM storage_operations WHERE request_id = ?1;

-- name: IncompleteOperations :many
-- Every `running` row and every `failed / rollback_required` row, oldest first.
SELECT operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id, host_instance_id,
    target_type, target_id, phase, status, result, state, undo_step, error FROM storage_operations
    WHERE status = 'running' OR (status = 'failed' AND phase = 'rollback_required') ORDER BY created_at ASC, operation_id ASC;

-- name: InsertOperation :exec
-- The row starts `running / prepared`.
INSERT INTO storage_operations (operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id,
    host_instance_id, target_type, target_id, phase, status, state, created_at, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, 'prepared', 'running', ?11, ?12, ?12);

-- name: SaveOperationState :exec
UPDATE storage_operations SET state = ?2, updated_at = ?3 WHERE operation_id = ?1;

-- name: AdvanceOperation :exec
UPDATE storage_operations SET phase = ?2, state = ?3, updated_at = ?4 WHERE operation_id = ?1;

-- name: CompleteOperation :exec
UPDATE storage_operations SET phase = 'completed', status = 'completed', result = ?2, error = NULL, undo_step = '', updated_at = ?3, completed_at = ?3 WHERE operation_id = ?1;

-- name: UndoFailed :exec
-- The row becomes `failed / rollback_required`, the failed step's name beside the phase.
UPDATE storage_operations SET phase = 'rollback_required', status = 'failed', undo_step = ?2, state = ?3, error = ?4, updated_at = ?5, completed_at = ?5 WHERE operation_id = ?1;

-- name: SettleFailed :exec
-- The row becomes `failed / rolled_back`.
UPDATE storage_operations SET phase = 'failed', status = 'rolled_back', undo_step = '', state = ?2, error = ?3, updated_at = ?4, completed_at = ?4 WHERE operation_id = ?1;

-- name: PatchInitialScanQueued :exec
UPDATE storage_operations SET result = json_set(coalesce(result, '{}'), '$.initial_scan_queued', json('true')), updated_at = ?2 WHERE operation_id = ?1;

-- name: PendingInitialScans :many
-- Completed open, copy and adoption rows whose initial scan was never queued, oldest first.
SELECT operation_id, request_id, kind, payload_hash, payload, actor, actor_user_id, host_instance_id,
    target_type, target_id, phase, status, result, state, undo_step, error FROM storage_operations
    WHERE status = 'completed' AND kind IN ('open_repository', 'register_repository_copy', 'adopt_primary_repository')
    AND target_id IS NOT NULL AND EXISTS (SELECT 1 FROM repositories WHERE repo_id = target_id)
    AND coalesce(json_extract(result, '$.initial_scan_queued'), 0) = 0
    ORDER BY created_at ASC, operation_id ASC;

-- name: AuditRepositoryName :one
SELECT name FROM repositories WHERE repo_id = ?1;

-- name: AuditLocationName :one
SELECT name FROM storage_locations WHERE storage_location_id = ?1;

-- name: InsertAuditEvent :exec
INSERT INTO lifecycle_audit_events (event_id, occurred_at, actor, actor_user_id, host_instance_id, request_id,
    operation_id, action, target_type, target_id, target_name, source, confirmation_type, old_path, new_path, result, failure_stage, details)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?14, ?15, ?16, ?17, ?18);

-- name: AuditOfTarget :many
-- Newest first, a page, each with its actor's name now, empty without one.
-- column actor_name: string
-- param limit: int64
-- param offset: int64
SELECT e.event_id, e.occurred_at, e.actor, e.actor_user_id, COALESCE(NULLIF(u.display_name, ''), u.username, '') AS actor_name,
    e.host_instance_id, e.request_id, e.operation_id, e.action, e.target_type, e.target_id, e.target_name, e.source,
    e.confirmation_type, e.old_path, e.new_path, e.result, e.failure_stage, e.details
    FROM lifecycle_audit_events e LEFT JOIN users u ON u.user_id = e.actor_user_id
    WHERE e.target_type = ?1 AND e.target_id = ?2 ORDER BY e.occurred_at DESC, e.event_id DESC LIMIT ?3 OFFSET ?4;

-- name: AuditPage :many
-- Newest first, a page, each with its actor's name now, empty without one.
-- column actor_name: string
-- param limit: int64
-- param offset: int64
SELECT e.event_id, e.occurred_at, e.actor, e.actor_user_id, COALESCE(NULLIF(u.display_name, ''), u.username, '') AS actor_name,
    e.host_instance_id, e.request_id, e.operation_id, e.action, e.target_type, e.target_id, e.target_name, e.source,
    e.confirmation_type, e.old_path, e.new_path, e.result, e.failure_stage, e.details
    FROM lifecycle_audit_events e LEFT JOIN users u ON u.user_id = e.actor_user_id
    ORDER BY e.occurred_at DESC, e.event_id DESC LIMIT ?1 OFFSET ?2;

-- name: HostActionByID :one
SELECT action_id, request_id, request_hash, kind, actor, actor_user_id, host_instance_id, session_id,
    request_summary, expected_version, nonce, status, selected_path, result, error_code, error_message,
    expires_at, created_at, updated_at, completed_at FROM host_actions WHERE action_id = ?1;

-- name: HostActionByRequestID :one
SELECT action_id, request_id, request_hash, kind, actor, actor_user_id, host_instance_id, session_id,
    request_summary, expected_version, nonce, status, selected_path, result, error_code, error_message,
    expires_at, created_at, updated_at, completed_at FROM host_actions WHERE request_id = ?1;

-- name: ListPendingHostActions :many
-- Pending or deciding, oldest first.
SELECT action_id, request_id, request_hash, kind, actor, actor_user_id, host_instance_id, session_id,
    request_summary, expected_version, nonce, status, selected_path, result, error_code, error_message,
    expires_at, created_at, updated_at, completed_at FROM host_actions WHERE status IN ('pending', 'needs_decision') ORDER BY created_at, action_id;

-- name: ListHostActionsForActor :many
-- One web actor's unfinished tasks, newest first.
SELECT action_id, request_id, request_hash, kind, actor, actor_user_id, host_instance_id, session_id,
    request_summary, expected_version, nonce, status, selected_path, result, error_code, error_message,
    expires_at, created_at, updated_at, completed_at FROM host_actions WHERE actor_user_id = ?1 AND status IN ('pending', 'running', 'needs_decision') ORDER BY created_at DESC, action_id;

-- name: InsertHostAction :exec
INSERT INTO host_actions (action_id, request_id, request_hash, kind, actor, actor_user_id, session_id,
    request_summary, expected_version, nonce, status, expires_at, created_at, updated_at)
    VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?12, ?13, ?13);

-- name: BindVersion :exec
UPDATE host_actions SET expected_version = ?2, updated_at = ?3 WHERE action_id = ?1 AND status IN ('pending', 'needs_decision');

-- name: ClaimHostAction :execresult
-- Only from the status read, and only before the expiry.
UPDATE host_actions SET status = 'running', host_instance_id = ?2, selected_path = ?3, updated_at = ?4 WHERE action_id = ?1 AND status = ?5 AND expires_at > ?4;

-- name: ResolveHostAction :exec
UPDATE host_actions SET status = 'running', updated_at = ?2 WHERE action_id = ?1 AND status = 'needs_decision' AND expires_at > ?2;

-- name: StopForDecision :exec
UPDATE host_actions SET status = 'needs_decision', selected_path = ?2, result = ?3, error_code = ?4, error_message = ?5, updated_at = ?6 WHERE action_id = ?1;

-- name: FinishHostAction :exec
-- An empty code or message is stored NULL.
-- param error_code: string
-- param error_message: string
UPDATE host_actions SET status = sqlc.arg(status), result = sqlc.arg(result), error_code = NULLIF(sqlc.arg(error_code), ''), error_message = NULLIF(sqlc.arg(error_message), ''),
    updated_at = sqlc.arg(updated_at), completed_at = sqlc.arg(updated_at) WHERE action_id = sqlc.arg(action_id);

-- name: CancelHostAction :exec
UPDATE host_actions SET status = 'cancelled', error_code = 'cancelled', error_message = 'Cancelled by administrator', updated_at = ?2, completed_at = ?2 WHERE action_id = ?1 AND status IN ('pending', 'needs_decision') AND expires_at > ?2;

-- name: StoreExpired :exec
UPDATE host_actions SET status = 'expired', error_code = 'expired', error_message = 'Native host approval expired', updated_at = ?2, completed_at = ?2 WHERE action_id = ?1 AND status IN ('pending', 'needs_decision');

-- name: ExpirePending :execresult
UPDATE host_actions SET status = 'expired', error_code = 'expired', error_message = 'Native host approval expired', updated_at = ?1, completed_at = ?1 WHERE status IN ('pending', 'needs_decision') AND expires_at <= ?1;

-- name: RecoverInterrupted :execresult
-- A task left `running` goes back to `pending`.
UPDATE host_actions SET status = 'pending', host_instance_id = '', selected_path = NULL, error_code = 'interrupted',
    error_message = 'The previous Desktop execution was interrupted; approve the task again', updated_at = ?1 WHERE status = 'running';
