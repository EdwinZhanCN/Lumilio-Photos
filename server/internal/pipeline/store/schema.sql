-- The tables of the pipeline unit (DESIGN 5.4, 6.3): the state of each stage of
-- each Asset, the failure of the generation being retried, the links that bind a
-- reprocess, retry or reindex receipt to the stage generations it asked for, and
-- the thumbnails (derivatives) the stages published. Times are INTEGER
-- microseconds UTC; identifiers are lower-case UUID text.
--
-- The references to assets, content_objects, repositories and receipts are
-- followers of the earlier units (followers.tsv, DESIGN 6.3 form A): a purged
-- Asset takes its stage rows, its failure and its thumbnails with it (E7 of
-- asset-pipeline-stage), a removed Repository takes the thumbnails it holds,
-- and a deleted receipt takes its links. A content object is never deleted
-- while a stage row names it as its source.
--
-- asset_pipeline_state is the state of asset-pipeline-stage: one row per
-- (Asset, stage), whose state is derived from the row, the failure row of the
-- same generation and the clock, never stored.

CREATE TABLE asset_pipeline_state (
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    source_content_id TEXT NOT NULL REFERENCES content_objects(content_id) ON DELETE NO ACTION,
    stage TEXT NOT NULL CHECK (stage IN ('analyze', 'derivatives', 'transcode', 'enrich')),
    pipeline_version TEXT NOT NULL CHECK (length(pipeline_version) > 0),
    desired_version INTEGER NOT NULL CHECK (desired_version > 0),
    applied_version INTEGER NOT NULL DEFAULT 0
        CHECK (applied_version >= 0 AND applied_version <= desired_version),
    priority INTEGER NOT NULL CHECK (priority BETWEEN 1 AND 3),
    terminal_error TEXT,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (asset_id, stage)
) STRICT;

CREATE INDEX idx_asset_pipeline_pending
    ON asset_pipeline_state (stage, updated_at, asset_id)
    WHERE desired_version > applied_version;

-- The failure of one generation of a stage: current only while its source,
-- version and desired version are the state row's. A later request moves the
-- state row on, so the failure stops matching; it is never deleted but with
-- its Asset.
CREATE TABLE asset_pipeline_failures (
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    stage TEXT NOT NULL CHECK (stage IN ('analyze', 'derivatives', 'transcode', 'enrich')),
    source_content_id TEXT NOT NULL,
    pipeline_version TEXT NOT NULL,
    desired_version INTEGER NOT NULL CHECK (desired_version > 0),
    failure_count INTEGER NOT NULL CHECK (failure_count > 0),
    retry_after INTEGER NOT NULL, -- go:db.Time
    failure_code TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (asset_id, stage)
) STRICT;

-- The stage generation a receipt waits for: written by a request whose
-- correlation id is the receipt, settled by the acknowledgement of the stage.
CREATE TABLE asset_pipeline_receipt_stages (
    receipt_id TEXT NOT NULL REFERENCES catalog_operation_receipts(receipt_id) ON DELETE CASCADE,
    asset_id TEXT NOT NULL,
    stage TEXT NOT NULL,
    desired_version INTEGER NOT NULL CHECK (desired_version > 0),
    PRIMARY KEY (receipt_id, asset_id, stage),
    FOREIGN KEY (asset_id, stage) REFERENCES asset_pipeline_state(asset_id, stage) ON DELETE CASCADE
) STRICT;

-- The derivative an Asset shows at each size: the artifact the derivatives
-- stage published under the source fence (contract/repository-format.md).
CREATE TABLE thumbnails (
    thumbnail_id INTEGER PRIMARY KEY,
    asset_id TEXT NOT NULL REFERENCES assets(asset_id) ON DELETE CASCADE,
    size TEXT NOT NULL CHECK (size IN ('small', 'medium', 'large', 'waveform')),
    artifact_fence TEXT NOT NULL,
    artifact_version TEXT NOT NULL,
    artifact_name TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    repository_id TEXT REFERENCES repositories(repo_id) ON DELETE CASCADE,
    UNIQUE (asset_id, size)
) STRICT;

CREATE INDEX idx_thumbnails_asset_id ON thumbnails (asset_id);

-- A Repository whose stack detection is owed: written by a first read that
-- ends while others of its Repository are outstanding, cleared when the
-- detection runs (amendment 462). No reference: a request of a removed
-- Repository is cleared by the stack-detection repair.
CREATE TABLE pipeline_stack_requests (
    repository_id TEXT PRIMARY KEY,
    requested_at INTEGER NOT NULL
) STRICT;
