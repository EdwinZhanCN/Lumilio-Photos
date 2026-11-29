-- Portable asset sidecars: the outbox the asset_sidecar_* triggers fill, and
-- the per-entry record of the drain that publishes it
-- (server/internal/storage/assetsidecar).

-- name: ListDueAssetSidecarFacts :many
-- Queued Assets the drain can publish now. The revision and the facts come
-- from one statement, so the facts are never older than the revision the
-- drain acknowledges. An Asset is due once its retry time has passed and an
-- entry of it in an active Repository is not up to date, or when it has no
-- entry to publish to at all. An Asset whose remaining entries all sit in
-- Repositories that are not active waits, without a pass, until one is.
SELECT
    outbox.asset_id,
    outbox.revision,
    outbox.updated_at,
    asset.rating,
    asset.liked,
    CAST(COALESCE((
        SELECT json_group_array(tag.tag_name)
        FROM asset_tags assigned
        JOIN tags tag ON tag.tag_id = assigned.tag_id
        WHERE assigned.asset_id = outbox.asset_id AND assigned.source = 'user'
    ), '[]') AS TEXT) AS user_tags
FROM asset_sidecar_outbox outbox
JOIN assets asset ON asset.asset_id = outbox.asset_id
WHERE outbox.applied_revision < outbox.revision
  AND (outbox.retry_after IS NULL OR outbox.retry_after <= CAST(sqlc.arg(now) AS INTEGER))
  AND (
      EXISTS (
          SELECT 1
          FROM repository_entries entry
          JOIN repositories repository ON repository.repo_id = entry.repository_id
          LEFT JOIN asset_sidecar_entries published ON published.entry_id = entry.entry_id
          WHERE entry.asset_id = outbox.asset_id
            AND entry.kind = 'file'
            AND entry.state IN ('present', 'missing')
            AND repository.reachability = 'active'
            AND (published.entry_id IS NULL
                 OR published.asset_id <> outbox.asset_id
                 OR published.revision < outbox.revision
                 OR published.path <> entry.path)
      )
      OR NOT EXISTS (
          SELECT 1
          FROM repository_entries entry
          WHERE entry.asset_id = outbox.asset_id
            AND entry.kind = 'file'
            AND entry.state IN ('present', 'missing')
      )
  )
ORDER BY outbox.asset_id
LIMIT sqlc.arg(row_limit);

-- name: ListAssetSidecarEntries :many
-- The file entries an Asset's facts are published to, with the drain's
-- record of each: a present entry carries the sidecar and a missing one
-- loses it. A trashed entry keeps its sidecar until purge, and an entry
-- waiting for a rehash is left alone until its content is proven.
SELECT
    entry.entry_id,
    entry.repository_id,
    entry.path,
    entry.state,
    CAST(COALESCE(content.hash_algorithm, '') AS TEXT) AS hash_algorithm,
    CAST(COALESCE(content.full_hash, '') AS TEXT) AS full_hash,
    CAST(COALESCE(content.file_size, 0) AS INTEGER) AS file_size,
    CAST(COALESCE(published.asset_id, '') AS TEXT) AS published_asset_id,
    CAST(COALESCE(published.path, '') AS TEXT) AS published_path,
    CAST(COALESCE(published.revision, 0) AS INTEGER) AS published_revision,
    CAST(COALESCE(published.skip, '') AS TEXT) AS published_skip
FROM repository_entries entry
LEFT JOIN content_objects content ON content.content_id = entry.content_id
LEFT JOIN asset_sidecar_entries published ON published.entry_id = entry.entry_id
WHERE entry.asset_id = sqlc.arg(asset_id)
  AND entry.kind = 'file'
  AND entry.state IN ('present', 'missing')
ORDER BY entry.repository_id, entry.path, entry.entry_id;

-- name: RecordAssetSidecarEntry :exec
-- Records that the drain brought an entry up to an Asset's revision, or
-- skipped it. A record never falls back to an older revision of the same
-- Asset. An entry or Asset deleted since the drain read it records nothing.
INSERT INTO asset_sidecar_entries (entry_id, asset_id, path, revision, skip, updated_at)
SELECT
    CAST(sqlc.arg(entry_id) AS TEXT),
    CAST(sqlc.arg(asset_id) AS TEXT),
    CAST(sqlc.arg(path) AS TEXT),
    CAST(sqlc.arg(revision) AS INTEGER),
    CAST(sqlc.narg(skip) AS TEXT),
    CAST(sqlc.arg(recorded_at) AS INTEGER)
WHERE EXISTS (SELECT 1 FROM repository_entries WHERE entry_id = sqlc.arg(entry_id))
  AND EXISTS (SELECT 1 FROM assets WHERE asset_id = sqlc.arg(asset_id))
ON CONFLICT (entry_id) DO UPDATE SET
    asset_id = excluded.asset_id,
    path = excluded.path,
    revision = excluded.revision,
    skip = excluded.skip,
    updated_at = excluded.updated_at
WHERE asset_sidecar_entries.asset_id <> excluded.asset_id
   OR asset_sidecar_entries.revision <= excluded.revision;

-- name: AcknowledgeAssetSidecarOutbox :execrows
-- Marks an Asset's revision published once every entry it is published to
-- holds that revision at its current path. A newer revision, written while
-- the drain ran, does not match and stays queued; so does an Asset with an
-- entry in a Repository the drain could not reach.
UPDATE asset_sidecar_outbox
SET applied_revision = revision,
    retry_after = NULL
WHERE asset_id = sqlc.arg(asset_id)
  AND revision = sqlc.arg(revision)
  AND applied_revision < revision
  AND NOT EXISTS (
      SELECT 1
      FROM repository_entries entry
      LEFT JOIN asset_sidecar_entries published ON published.entry_id = entry.entry_id
      WHERE entry.asset_id = asset_sidecar_outbox.asset_id
        AND entry.kind = 'file'
        AND entry.state IN ('present', 'missing')
        AND (published.entry_id IS NULL
             OR published.asset_id <> asset_sidecar_outbox.asset_id
             OR published.revision < asset_sidecar_outbox.revision
             OR published.path <> entry.path)
  );

-- name: DeferAssetSidecarOutbox :exec
-- Defers an Asset whose Repository was busy or failed. A change written
-- since the drain read the Asset is due at once and is not deferred.
UPDATE asset_sidecar_outbox
SET retry_after = CAST(sqlc.arg(retry_after) AS INTEGER)
WHERE asset_id = sqlc.arg(asset_id)
  AND revision = sqlc.arg(revision)
  AND applied_revision < revision;

-- name: GetAssetSidecarRestoreGate :one
-- What a scan needs, inside the transaction that binds an entry to an Asset,
-- to decide whether the entry's sidecar may restore the Asset's facts:
-- whether the catalog holds any, and, once the Asset has been queued, the
-- time its facts last changed and the revision a restore left. An Asset
-- never queued has never had a fact changed in this catalog.
SELECT
    CAST((COALESCE(asset.rating, 0) <> 0 OR asset.liked <> 0 OR EXISTS (
        SELECT 1 FROM asset_tags assigned
        WHERE assigned.asset_id = asset.asset_id AND assigned.source = 'user'
    )) AS INTEGER) AS has_facts,
    outbox.revision,
    outbox.updated_at,
    outbox.restored_revision
FROM assets asset
LEFT JOIN asset_sidecar_outbox outbox ON outbox.asset_id = asset.asset_id
WHERE asset.asset_id = sqlc.arg(asset_id);

-- name: MarkAssetSidecarRestored :exec
-- Ends a restore: the triggers queued the Asset with updated_at = now, so
-- the restored sidecar's time is carried in and the drain rewrites the same
-- bytes, and the revision the restore left is recorded.
UPDATE asset_sidecar_outbox
SET updated_at = CAST(sqlc.arg(updated_at) AS INTEGER),
    restored_revision = revision
WHERE asset_id = sqlc.arg(asset_id);

-- name: RequeueAssetSidecar :exec
-- Queues an Asset whose catalog facts win over an entry's sidecar, so the
-- next drain overwrites that sidecar. The facts did not change, so
-- updated_at stays, and a restore's mark follows the revision.
UPDATE asset_sidecar_outbox
SET revision = revision + 1,
    restored_revision = CASE
        WHEN restored_revision = revision THEN revision + 1
        ELSE restored_revision
    END
WHERE asset_id = sqlc.arg(asset_id);
