-- name: InsertBackupRequest :exec
-- Event E1 or E2: the request row beside its receipt (Requests.Request;
-- legacy: RequestBackupWithQoSTx, work/pipeline/catalog.go:256-271).
INSERT INTO catalog_backup_requests (receipt_id, force, priority) VALUES (?1, ?2, ?3);

-- name: BackupRequest :one
-- The request of a receipt and the receipt's state (Requests.Get).
SELECT b.receipt_id, b.force, b.priority, r.state
	FROM catalog_backup_requests b
	JOIN catalog_operation_receipts r ON r.receipt_id = b.receipt_id
	WHERE b.receipt_id = ?1 AND r.kind = 'backup';

-- name: PendingBackupRequests :many
-- The pending requests the deriver makes deliveries of, oldest update first
-- (Requests.Pending; legacy: ingest/queue/scheduler.go:430).
SELECT r.receipt_id, b.force, b.priority
	FROM catalog_operation_receipts r
	JOIN catalog_backup_requests b ON b.receipt_id = r.receipt_id
	WHERE r.kind = 'backup' AND r.state = 'pending'
	ORDER BY r.updated_at, r.receipt_id LIMIT ?1;
