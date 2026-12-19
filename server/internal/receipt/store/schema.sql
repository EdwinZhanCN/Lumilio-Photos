-- The table of the receipt unit (DESIGN 6.3): catalog_operation_receipts, the
-- state of the machine operation-receipt. Times are INTEGER microseconds UTC;
-- identifiers are lower-case UUID text. Later units reference receipt_id
-- (stage links, reindex and backup requests, location scopes) with ON DELETE
-- CASCADE.

CREATE TABLE catalog_operation_receipts (
    receipt_id TEXT PRIMARY KEY
        CHECK (receipt_id = lower(receipt_id) AND length(receipt_id) = 36),
    kind TEXT NOT NULL CHECK (kind IN ('ingest','reprocess','retry','reindex','rebuild','backup')),
    subject_id TEXT NOT NULL,
    desired_version INTEGER NOT NULL CHECK (desired_version > 0),
    applied_version INTEGER NOT NULL DEFAULT 0
        CHECK (applied_version >= 0 AND applied_version <= desired_version),
    state TEXT NOT NULL DEFAULT 'pending'
        CHECK (state IN ('pending','completed','failed')),
    terminal_error TEXT,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE INDEX idx_catalog_operation_receipts_subject
    ON catalog_operation_receipts (kind, subject_id, created_at DESC);
