-- name: CreateReprocessReceipt :exec
-- The pending receipt of a reprocess request; the asset pipeline stages it
-- requests carry its ID, and the commit coordinator settles it.
INSERT INTO catalog_operation_receipts (receipt_id, kind, subject_id, desired_version, state, created_at, updated_at)
VALUES (sqlc.arg('receipt_id'), 'reprocess', sqlc.arg('asset_id'), 1, 'pending', sqlc.arg('now'), sqlc.arg('now'));
