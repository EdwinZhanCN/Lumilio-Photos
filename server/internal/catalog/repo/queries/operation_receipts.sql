-- name: CreateReprocessReceipt :exec
-- The pending receipt of a reprocess request; the asset pipeline stages it
-- requests carry its ID, and the commit coordinator settles it.
INSERT INTO catalog_operation_receipts (receipt_id, kind, subject_id, desired_version, state, created_at, updated_at)
VALUES (sqlc.arg('receipt_id'), 'reprocess', sqlc.arg('asset_id'), 1, 'pending', sqlc.arg('now'), sqlc.arg('now'));

-- name: GetOwnedIngestReceipt :one
-- The ingest receipt of one upload, found only when its staging commit
-- belongs to owner_id. listed is 0 while the upload's Asset is active but a
-- media item holding it is not yet on the browse wall: its primary asset's
-- first analyze has neither applied, stopped with a terminal error, nor
-- failed once. This is the listable fact of the media_item_browse_facts
-- view, read for one Asset (the view itself would be aggregated over the
-- whole catalog). An Asset that is gone, not active, or in no media item
-- has nothing to wait for and reads as listed.
SELECT receipt.receipt_id, staging_commit.original_filename, receipt.state, receipt.terminal_error,
  CAST(NOT EXISTS (
    SELECT 1
    FROM assets asset
    JOIN media_item_assets member ON member.asset_id = asset.asset_id
    JOIN media_items item ON item.media_item_id = member.media_item_id
    WHERE asset.asset_id = staging_commit.asset_id
      AND asset.lifecycle_state = 'active'
      AND NOT EXISTS (
        SELECT 1 FROM asset_pipeline_state analyzed
        WHERE analyzed.asset_id = item.primary_asset_id
          AND analyzed.stage = 'analyze'
          AND (analyzed.applied_version > 0 OR analyzed.terminal_error IS NOT NULL)
      )
      AND NOT EXISTS (
        SELECT 1 FROM asset_pipeline_failures failed
        WHERE failed.asset_id = item.primary_asset_id
          AND failed.stage = 'analyze'
      )
  ) AS INTEGER) AS listed
FROM catalog_operation_receipts receipt
JOIN repository_staging_commits staging_commit ON staging_commit.commit_id = receipt.subject_id
WHERE receipt.receipt_id = sqlc.arg('receipt_id')
  AND receipt.kind = 'ingest'
  AND staging_commit.owner_id = sqlc.arg('owner_id');
