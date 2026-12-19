-- name: StagingCommitByID :one
-- load: the row of one staging commit; a miss is db.ErrNoRows, the `(no row)`
-- of repository-staging-commit (legacy: GetRepositoryStagingCommit).
SELECT commit_id, repository_id, owner_id, source_kind, staging_path, target_path, original_filename,
	mime_type, full_hash, file_size, quick_fingerprint, quick_fingerprint_version, status, entry_id, asset_id,
	failure_code, failure_detail, created_at, updated_at, completed_at
	FROM repository_staging_commits WHERE commit_id = ?1;

-- name: InsertStagingCommit :exec
-- create: the status is the state stepped from (no row) x create (?13,
-- upload.DecideStagingCreate); created_at and updated_at are one instant (?12)
-- (legacy: CreateRepositoryStagingCommit).
INSERT INTO repository_staging_commits (
		commit_id, repository_id, owner_id, source_kind, staging_path, original_filename, mime_type,
		full_hash, file_size, quick_fingerprint, quick_fingerprint_version, status, created_at, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?10, ?11, ?13, ?12, ?12);

-- name: ClaimStagingCommit :execrows
-- claim: the row goes to committing (legacy: ClaimRepositoryStagingCommit; the
-- state was stepped on upload.StagingTable before the write).
UPDATE repository_staging_commits SET status = 'committing', updated_at = ?2 WHERE commit_id = ?1;

-- name: SetStagingCommitTarget :execrows
-- set-target: the state is unchanged (legacy: SetRepositoryStagingCommitTarget).
UPDATE repository_staging_commits SET target_path = ?2, updated_at = ?3 WHERE commit_id = ?1;

-- name: MarkStagingCommitOnDisk :execrows
-- mark-on-disk (legacy: MarkRepositoryStagingCommitOnDisk).
UPDATE repository_staging_commits SET status = 'committed', target_path = ?2, updated_at = ?3 WHERE commit_id = ?1;

-- name: CompleteStagingCommit :execrows
-- complete: the failure fields cleared; completed_at and updated_at are one
-- instant (?4) (legacy: CompleteRepositoryStagingCommit).
UPDATE repository_staging_commits SET status = 'completed', entry_id = ?2, asset_id = ?3,
	failure_code = NULL, failure_detail = NULL, completed_at = ?4, updated_at = ?4
	WHERE commit_id = ?1;

-- name: QuarantineStagingCommit :execrows
-- quarantine: the bytes are at the failed path (legacy:
-- QuarantineRepositoryStagingCommit).
UPDATE repository_staging_commits SET status = 'quarantined', staging_path = ?2, failure_code = ?3,
	failure_detail = ?4, updated_at = ?5
	WHERE commit_id = ?1;

-- name: PendingStagingPaths :many
-- The staging bytes the work/ recovery and the sweep keep (legacy:
-- ListPendingRepositoryStagingPaths), oldest first.
SELECT staging_path FROM repository_staging_commits
	WHERE repository_id = ?1 AND status IN ('prepared', 'committing', 'committed')
	ORDER BY created_at, commit_id;
