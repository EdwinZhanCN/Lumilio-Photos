-- The static statements of scan/store (DESIGN 6.2, amendment 482). Scans is the
-- only writer of repository_scans (machine repository-scan); every write of a
-- status binds the state its cell was stepped to, never a constant.

-- name: ScanByID :one
-- load: one scan by id; a miss is db.ErrNoRows, the (none) of repository-scan
-- (legacy: GetRepositoryScan).
SELECT scan_id, repository_id, trigger, scope_path, status, resume_after_path, not_before, requested_by,
	seen, new_entries, changed, hashed, bytes_hashed, missing, restored, moved, deferred, errors, error_code,
	cancellation_requested, created_at, started_at, finished_at, updated_at
	FROM repository_scans WHERE scan_id = ?1;

-- name: LatestScan :one
-- The newest scan of a Repository (legacy: GetLatestRepositoryScan).
SELECT scan_id, repository_id, trigger, scope_path, status, resume_after_path, not_before, requested_by,
	seen, new_entries, changed, hashed, bytes_hashed, missing, restored, moved, deferred, errors, error_code,
	cancellation_requested, created_at, started_at, finished_at, updated_at
	FROM repository_scans WHERE repository_id = ?1
	ORDER BY created_at DESC, scan_id DESC LIMIT 1;

-- name: RunningScan :one
-- The walking or sweeping scan of a Repository; the partial index allows one
-- (legacy: GetRunningRepositoryScan).
SELECT scan_id, repository_id, trigger, scope_path, status, resume_after_path, not_before, requested_by,
	seen, new_entries, changed, hashed, bytes_hashed, missing, restored, moved, deferred, errors, error_code,
	cancellation_requested, created_at, started_at, finished_at, updated_at
	FROM repository_scans WHERE repository_id = ?1 AND status IN ('walking', 'sweeping') LIMIT 1;

-- name: QueuedScan :one
-- The queued scan of a Repository; the partial index allows one (legacy:
-- GetQueuedRepositoryScan).
SELECT scan_id, repository_id, trigger, scope_path, status, resume_after_path, not_before, requested_by,
	seen, new_entries, changed, hashed, bytes_hashed, missing, restored, moved, deferred, errors, error_code,
	cancellation_requested, created_at, started_at, finished_at, updated_at
	FROM repository_scans WHERE repository_id = ?1 AND status = 'queued' LIMIT 1;

-- name: ListScans :many
-- A page of a Repository's scans, newest first (?2 the limit, ?3 the offset).
SELECT scan_id, repository_id, trigger, scope_path, status, resume_after_path, not_before, requested_by,
	seen, new_entries, changed, hashed, bytes_hashed, missing, restored, moved, deferred, errors, error_code,
	cancellation_requested, created_at, started_at, finished_at, updated_at
	FROM repository_scans WHERE repository_id = ?1
	ORDER BY created_at DESC, scan_id DESC LIMIT ?2 OFFSET ?3;

-- name: DerivableScans :many
-- The Repositories with a walking or sweeping scan or a queued scan due at ?1
-- (legacy: scheduler.go:262-269), by id.
SELECT DISTINCT repository_id FROM repository_scans
	WHERE status IN ('walking', 'sweeping') OR (status = 'queued' AND (not_before IS NULL OR not_before <= ?1))
	ORDER BY repository_id;

-- name: NextDeferredScan :one
-- The earliest start of a queued scan not due at ?1 (legacy:
-- GetEarliestDeferredWorkDue); NULL when there is none.
-- column next_at: db.Time
SELECT MIN(not_before) AS next_at FROM repository_scans WHERE status = 'queued' AND not_before > ?1;

-- name: ScanStateOf :one
-- A Repository's monitoring row (the repository_scan_state view); a miss is
-- db.ErrNoRows: no such Repository.
-- column pending: int64
-- column pending_since: db.Time
-- column terminal_error: *string
-- column completed_at: db.Time
-- column updated_at: db.Time
SELECT pending, pending_since, terminal_error, completed_at, updated_at FROM repository_scan_state
	WHERE repository_id = ?1;

-- name: RepositoryCount :one
-- Whether the Repository a request names exists (legacy: GetRepository), the
-- fact (none) x request reads.
SELECT COUNT(*) AS n FROM repositories WHERE repo_id = ?1;

-- name: CoalesceScan :execrows
-- queued x request: the queued scan's scope widens and its start is the
-- earlier; status is the state the cell was stepped to (?5) (legacy:
-- CoalesceQueuedRepositoryScan).
UPDATE repository_scans SET status = ?5, scope_path = ?2, not_before = ?3, updated_at = ?4
	WHERE scan_id = ?1 AND status = 'queued';

-- name: InsertScan :exec
-- (none) x request: the new row's status is the state stepped from (none)
-- (?5, scan.DecideRequest), never a constant (amendment 443); created_at and
-- updated_at are one instant (?8) (legacy: InsertRepositoryScan).
INSERT INTO repository_scans (scan_id, repository_id, trigger, scope_path, status, not_before,
		requested_by, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?8);

-- name: StartScan :execrows
-- queued x start-due: status is the stepped state (?2); started_at and
-- updated_at are one instant (?3) (legacy: StartRepositoryScan).
UPDATE repository_scans SET status = ?2, started_at = ?3, updated_at = ?3
	WHERE scan_id = ?1 AND status = 'queued';

-- name: AdvanceScan :execrows
-- progress or sweep: the stepped status, the cursor (NULL keeps it) and the
-- counters added (legacy: AdvanceRepositoryScan).
UPDATE repository_scans SET status = ?2, resume_after_path = COALESCE(?3, resume_after_path),
		seen = seen + ?4, new_entries = new_entries + ?5, changed = changed + ?6, missing = missing + ?7,
		restored = restored + ?8, moved = moved + ?9, deferred = deferred + ?10, errors = errors + ?11, updated_at = ?12
	WHERE scan_id = ?1 AND status IN ('walking', 'sweeping');

-- name: FinishScan :execrows
-- walk-done, offline-detected, cancel-honoured or turn-error: the stepped
-- status; finished_at and updated_at are one instant (?4) (legacy:
-- FinishRepositoryScan).
UPDATE repository_scans SET status = ?2, error_code = ?3, finished_at = ?4, updated_at = ?4
	WHERE scan_id = ?1 AND status IN ('queued', 'walking', 'sweeping');

-- name: RequestScanCancellation :exec
-- cancel-request: the flag, whatever the status (legacy:
-- RequestRepositoryScanCancellation, which has no status guard).
UPDATE repository_scans SET cancellation_requested = 1, updated_at = ?2 WHERE scan_id = ?1;

-- name: CancelQueuedScan :execrows
-- queued x cancel-request: the stepped status (?2); finished_at and updated_at
-- are one instant (?3) (legacy: FinishRepositoryScan at commands.go:166-170).
UPDATE repository_scans SET status = ?2, finished_at = ?3, updated_at = ?3
	WHERE scan_id = ?1 AND status = 'queued';

-- name: RelocateScan :execrows
-- walking or sweeping x relocate: the stepped status, the flag, and
-- finished_at and updated_at one instant (?3); counters, cursor and error_code
-- kept (legacy: repo_relocate_observation.go:40-46; amendment 477).
UPDATE repository_scans SET status = ?2, cancellation_requested = 1, finished_at = ?3, updated_at = ?3
	WHERE scan_id = ?1 AND status IN ('walking', 'sweeping');

-- name: LatestStartedScanID :one
-- The latest scan of a Repository that has started, whatever its status now
-- (legacy: GetLatestStartedRepositoryScanID).
SELECT scan_id FROM repository_scans WHERE repository_id = ?1 AND status <> 'queued'
	ORDER BY created_at DESC, scan_id DESC LIMIT 1;

-- name: CreditScanHash :exec
-- A hash commit's progress added to a scan; no status is written (legacy:
-- AddRepositoryScanHashProgress).
UPDATE repository_scans SET hashed = hashed + 1, bytes_hashed = bytes_hashed + ?2, moved = moved + ?3,
		restored = restored + ?4, updated_at = ?5 WHERE scan_id = ?1;
