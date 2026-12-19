-- The table of the backup unit (DESIGN 5.4, 6.3): catalog_backup_requests, one
-- row per backup request beside its receipt of kind `backup` (legacy migration
-- 000001, catalog_backup_requests). The state of the machine
-- catalog-backup-request is the receipt's state; the row holds what the job is
-- run with: whether it is forced (POST /api/v1/settings/backups) and the
-- service class of its delivery (1 interactive, 3 maintenance). The receipt
-- takes its request row with it (followers.tsv M:341).

CREATE TABLE catalog_backup_requests (
    receipt_id TEXT PRIMARY KEY REFERENCES catalog_operation_receipts(receipt_id) ON DELETE CASCADE,
    force INTEGER NOT NULL CHECK (force IN (0, 1)),
    priority INTEGER NOT NULL CHECK (priority BETWEEN 1 AND 3)
) STRICT;
