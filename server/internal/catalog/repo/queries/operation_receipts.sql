-- name: CreateReprocessReceipt :exec
-- The pending receipt of a reprocess request; the asset pipeline stages it
-- requests carry its ID, and the commit coordinator settles it.
INSERT INTO catalog_operation_receipts (receipt_id, kind, subject_id, desired_version, state, created_at, updated_at)
VALUES (sqlc.arg('receipt_id'), 'reprocess', sqlc.arg('asset_id'), 1, 'pending', sqlc.arg('now'), sqlc.arg('now'));

-- name: GetOwnedIngestReceipt :one
-- The ingest receipt of one upload, found only when its staging commit
-- belongs to owner_id.
SELECT receipt.receipt_id, staging_commit.original_filename, receipt.state, receipt.terminal_error
FROM catalog_operation_receipts receipt
JOIN repository_staging_commits staging_commit ON staging_commit.commit_id = receipt.subject_id
WHERE receipt.receipt_id = sqlc.arg('receipt_id')
  AND receipt.kind = 'ingest'
  AND staging_commit.owner_id = sqlc.arg('owner_id');
