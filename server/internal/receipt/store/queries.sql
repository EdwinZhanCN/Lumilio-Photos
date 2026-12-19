-- name: ReceiptByID :one
-- load: the row of one receipt; a miss is db.ErrNoRows.
SELECT receipt_id, kind, subject_id, desired_version, applied_version, state, terminal_error FROM catalog_operation_receipts WHERE receipt_id = ?1;

-- name: PendingIngestReceipts :many
-- Oldest update first: the scheduler pass derives jobs from them.
SELECT receipt_id, kind, subject_id, desired_version, applied_version, state, terminal_error FROM catalog_operation_receipts
    WHERE kind = 'ingest' AND state = 'pending' ORDER BY updated_at, receipt_id LIMIT ?1;

-- name: InsertReceipt :exec
-- E1 to E6: a pending receipt with desired version 1.
INSERT INTO catalog_operation_receipts (receipt_id, kind, subject_id, desired_version, applied_version, state, created_at, updated_at)
    VALUES (?1, ?2, ?3, 1, 0, 'pending', ?4, ?4);

-- name: SettleReceipt :execrows
-- The one write of a settle (Settle and SettleLastPage): fenced on pending, so
-- a settled row is matched by none.
UPDATE catalog_operation_receipts SET state = ?1, applied_version = ?2, terminal_error = ?3, updated_at = ?4
    WHERE receipt_id = ?5 AND state = 'pending';
