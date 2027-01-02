-- The static statements of the sidecar store (DESIGN 6.2, amendment 482).
-- Each block is named after the store function that runs it.

-- name: OutboxRow :one
-- The outbox row of an Asset (loadOutbox).
SELECT revision, applied_revision, updated_at, retry_after, restored_revision
	FROM asset_sidecar_outbox WHERE asset_id = ?1;

-- name: OutboxEntries :one
-- What the outbox row's state is derived from (loadOutbox): whether the Asset
-- has no present or missing file entry; whether one in an active, or in a not
-- active, Repository is not up to date against the row (no record, another
-- Asset, an older revision or another path); and whether one sits in an
-- active, or a not active, Repository whatever its record (amendment 493).
-- column no_entries: int64
SELECT
	NOT EXISTS (SELECT 1 FROM repository_entries entry
		WHERE entry.asset_id = ?1 AND entry.kind = 'file' AND entry.state IN ('present', 'missing')) AS no_entries,
	EXISTS (SELECT 1 FROM asset_sidecar_outbox o
		JOIN repository_entries entry ON entry.asset_id = o.asset_id
		JOIN repositories repository ON repository.repo_id = entry.repository_id
		LEFT JOIN asset_sidecar_entries published ON published.entry_id = entry.entry_id
		WHERE o.asset_id = ?1 AND entry.kind = 'file' AND entry.state IN ('present', 'missing')
		  AND repository.reachability = 'active' AND (published.entry_id IS NULL
	OR published.asset_id <> o.asset_id
	OR published.revision < o.revision
	OR published.path <> entry.path)) AS stale_active,
	EXISTS (SELECT 1 FROM asset_sidecar_outbox o
		JOIN repository_entries entry ON entry.asset_id = o.asset_id
		JOIN repositories repository ON repository.repo_id = entry.repository_id
		LEFT JOIN asset_sidecar_entries published ON published.entry_id = entry.entry_id
		WHERE o.asset_id = ?1 AND entry.kind = 'file' AND entry.state IN ('present', 'missing')
		  AND repository.reachability <> 'active' AND (published.entry_id IS NULL
	OR published.asset_id <> o.asset_id
	OR published.revision < o.revision
	OR published.path <> entry.path)) AS stale_inactive,
	EXISTS (SELECT 1 FROM asset_sidecar_outbox o
		JOIN repository_entries entry ON entry.asset_id = o.asset_id
		JOIN repositories repository ON repository.repo_id = entry.repository_id
		WHERE o.asset_id = ?1 AND entry.kind = 'file' AND entry.state IN ('present', 'missing')
		  AND repository.reachability = 'active') AS entries_active,
	EXISTS (SELECT 1 FROM asset_sidecar_outbox o
		JOIN repository_entries entry ON entry.asset_id = o.asset_id
		JOIN repositories repository ON repository.repo_id = entry.repository_id
		WHERE o.asset_id = ?1 AND entry.kind = 'file' AND entry.state IN ('present', 'missing')
		  AND repository.reachability <> 'active') AS entries_inactive;

-- name: DueOutbox :many
-- One page of the Assets the drain publishes now, with their facts (Outbox.Due;
-- legacy: ListDueAssetSidecarFacts).
-- column tags: db.Strings
SELECT o.asset_id, o.revision, o.updated_at, a.rating, a.liked,
		CAST(COALESCE((
			SELECT json_group_array(t.tag_name)
			FROM asset_tags assigned JOIN tags t ON t.tag_id = assigned.tag_id
			WHERE assigned.asset_id = o.asset_id AND assigned.source = 'user'
		), '[]') AS TEXT) AS tags
	FROM asset_sidecar_outbox o
	JOIN assets a ON a.asset_id = o.asset_id
	WHERE o.applied_revision < o.revision
	  AND (o.retry_after IS NULL OR o.retry_after <= sqlc.arg(now))
	  AND (
		EXISTS (SELECT 1 FROM repository_entries entry
			JOIN repositories repository ON repository.repo_id = entry.repository_id
			LEFT JOIN asset_sidecar_entries published ON published.entry_id = entry.entry_id
			WHERE entry.asset_id = o.asset_id AND entry.kind = 'file' AND entry.state IN ('present', 'missing')
			  AND repository.reachability = 'active' AND (published.entry_id IS NULL
	OR published.asset_id <> o.asset_id
	OR published.revision < o.revision
	OR published.path <> entry.path))
		OR NOT EXISTS (SELECT 1 FROM repository_entries entry
			WHERE entry.asset_id = o.asset_id AND entry.kind = 'file' AND entry.state IN ('present', 'missing'))
	  )
	ORDER BY o.asset_id LIMIT sqlc.arg(limit);

-- name: AckOutbox :execrows
-- Event E3 (Outbox.Ack; legacy: AcknowledgeAssetSidecarOutbox).
UPDATE asset_sidecar_outbox SET applied_revision = revision, retry_after = NULL
	WHERE asset_id = ?1 AND revision = ?2 AND applied_revision < revision;

-- name: DeferOutbox :execrows
-- Event E4 (Outbox.Defer; legacy: DeferAssetSidecarOutbox).
UPDATE asset_sidecar_outbox SET retry_after = ?3
	WHERE asset_id = ?1 AND revision = ?2 AND applied_revision < revision;

-- name: RestoreGate :one
-- What a scan's restore reads of an Asset (Outbox.RestoreGate; legacy:
-- GetAssetSidecarRestoreGate). The outbox columns are NULL for an Asset never
-- queued.
-- column revision: *int64
-- column restored_revision: *int64
SELECT CAST((COALESCE(a.rating, 0) <> 0 OR a.liked <> 0 OR EXISTS (
		SELECT 1 FROM asset_tags assigned WHERE assigned.asset_id = a.asset_id AND assigned.source = 'user')) AS INTEGER) AS has_facts,
		o.revision, o.updated_at, o.restored_revision
	FROM assets a LEFT JOIN asset_sidecar_outbox o ON o.asset_id = a.asset_id
	WHERE a.asset_id = ?1;

-- name: RequeueRestored :execrows
-- Event E6 on a published row: the restore re-queues it (Outbox.MarkRestored;
-- QUESTIONS E46, amendment 493).
UPDATE asset_sidecar_outbox SET revision = revision + 1, updated_at = ?2, restored_revision = revision + 1
	WHERE asset_id = ?1;

-- name: MarkRestored :execrows
-- Event E6 on a queued row (Outbox.MarkRestored; legacy: MarkAssetSidecarRestored).
UPDATE asset_sidecar_outbox SET updated_at = ?2, restored_revision = revision
	WHERE asset_id = ?1;

-- name: Requeue :execrows
-- Event E7 (Outbox.Requeue; legacy: RequeueAssetSidecar).
UPDATE asset_sidecar_outbox
	SET revision = revision + 1,
		restored_revision = CASE WHEN restored_revision = revision THEN revision + 1 ELSE restored_revision END
	WHERE asset_id = ?1;

-- name: EntryRecord :one
-- The drain's record of an entry (loadEntry).
SELECT asset_id, path, revision, skip, updated_at FROM asset_sidecar_entries WHERE entry_id = ?1;

-- name: EntryBinding :one
-- An entry's current Asset and path and its Asset's outbox revision (binding).
-- column revision: *int64
SELECT COALESCE(e.asset_id, '') AS asset_id, e.path, o.revision
	FROM repository_entries e LEFT JOIN asset_sidecar_outbox o ON o.asset_id = e.asset_id
	WHERE e.entry_id = ?1;

-- name: EntryTargets :many
-- The file entries an Asset's facts are published to, with the drain's record
-- of each (Entries.ForAsset; legacy: ListAssetSidecarEntries).
-- column record_asset_id: *string
-- column record_path: *string
-- column record_revision: *int64
-- column record_skip: *string
-- column record_updated_at: db.Time
SELECT e.entry_id, e.repository_id, e.path, e.state,
		COALESCE(c.hash_algorithm, '') AS hash_algorithm, COALESCE(c.full_hash, '') AS full_hash, COALESCE(c.file_size, 0) AS file_size,
		p.asset_id AS record_asset_id, p.path AS record_path, p.revision AS record_revision, p.skip AS record_skip, p.updated_at AS record_updated_at
	FROM repository_entries e
	LEFT JOIN content_objects c ON c.content_id = e.content_id
	LEFT JOIN asset_sidecar_entries p ON p.entry_id = e.entry_id
	WHERE e.asset_id = ?1 AND e.kind = 'file' AND e.state IN ('present', 'missing')
	ORDER BY e.repository_id, e.path, e.entry_id;

-- name: AssetExists :one
-- Whether the Asset of a record still exists (Entries.Record).
SELECT EXISTS (SELECT 1 FROM assets WHERE asset_id = ?1) AS found;

-- name: RecordEntry :execrows
-- Events E1, E2 and E7 (Entries.Record; legacy: RecordAssetSidecarEntry): a
-- record never falls back to an older revision of the same Asset.
INSERT INTO asset_sidecar_entries (entry_id, asset_id, path, revision, skip, updated_at)
	VALUES (?1, ?2, ?3, ?4, ?5, ?6)
	ON CONFLICT (entry_id) DO UPDATE SET
		asset_id = excluded.asset_id,
		path = excluded.path,
		revision = excluded.revision,
		skip = excluded.skip,
		updated_at = excluded.updated_at
	WHERE asset_sidecar_entries.asset_id <> excluded.asset_id
	   OR asset_sidecar_entries.revision <= excluded.revision;

-- name: RemovalRow :one
-- A queued removal and whether its Repository is active (loadRemoval).
-- column active: int64
SELECT r.entry_id, r.updated_at, r.retry_after, (p.reachability = 'active') AS active
	FROM asset_sidecar_removals r JOIN repositories p ON p.repo_id = r.repository_id
	WHERE r.repository_id = ?1 AND r.path = ?2;

-- name: DueRemovals :many
-- One page of the removals the drain may do now (Removals.Due; legacy:
-- ListDueAssetSidecarRemovals).
-- column superseded: int64
SELECT r.repository_id, r.path, r.entry_id, r.updated_at,
		(r.entry_id IS NOT NULL AND EXISTS (SELECT 1 FROM asset_sidecar_entries p WHERE p.entry_id = r.entry_id)) AS superseded
	FROM asset_sidecar_removals r JOIN repositories p ON p.repo_id = r.repository_id
	WHERE p.reachability = 'active' AND (r.retry_after IS NULL OR r.retry_after <= sqlc.arg(now))
	ORDER BY r.repository_id, r.path LIMIT sqlc.arg(limit);

-- name: PathHolders :one
-- The entries other than one holding a path (Removals.Holders; legacy:
-- GetAssetSidecarPathHolders).
WITH holders AS (
		SELECT e.state, e.asset_id FROM repository_entries e
		WHERE e.repository_id = ?1 AND e.parent_key = ?2 AND e.path_key = ?3
		  AND e.kind = 'file' AND e.state IN ('pending_hash', 'present', 'trashed')
		  AND e.entry_id <> ?4
	)
	SELECT EXISTS (SELECT 1 FROM holders) AS occupied,
		EXISTS (SELECT 1 FROM holders WHERE holders.state IN ('pending_hash', 'trashed')
			OR EXISTS (SELECT 1 FROM asset_sidecar_outbox o WHERE o.asset_id = holders.asset_id)) AS held;

-- name: CompleteRemoval :execrows
-- Event E3 (Removals.Complete; legacy: CompleteAssetSidecarRemoval).
DELETE FROM asset_sidecar_removals
	WHERE repository_id = ?1 AND path = ?2 AND updated_at = ?3;

-- name: DeferRemoval :execrows
-- Event E4 (Removals.Defer; legacy: DeferAssetSidecarRemoval).
UPDATE asset_sidecar_removals SET retry_after = ?4
	WHERE repository_id = ?1 AND path = ?2 AND updated_at = ?3;

-- name: SaveStudioEdit :exec
-- What the record of an Asset says (Studio.Save, Studio.Mirror).
INSERT INTO studio_edits (asset_id, repository_id, edited, edited_at, written_at)
	SELECT a.asset_id, sqlc.arg(repository_id), sqlc.arg(edited), sqlc.arg(edited_at), sqlc.arg(now) FROM assets a WHERE a.asset_id = sqlc.arg(asset_id)
	ON CONFLICT (asset_id) DO UPDATE SET repository_id = excluded.repository_id, edited = excluded.edited,
		edited_at = excluded.edited_at, written_at = excluded.written_at;

-- name: StudioEditOf :one
-- The row of an Asset (Studio.Mirror).
SELECT repository_id, edited, edited_at, written_at FROM studio_edits WHERE asset_id = sqlc.arg(asset_id);

-- name: DropStudioEdit :exec
-- A row whose Repository has no such edit, unless it was written since the
-- instant asked (Studio.Mirror).
DELETE FROM studio_edits WHERE asset_id = sqlc.arg(asset_id) AND written_at < sqlc.arg(asked);

-- name: StudioEditsIn :many
-- The Assets with a row of a Repository (Studio.Mirror).
SELECT asset_id FROM studio_edits WHERE repository_id = sqlc.arg(repository_id) ORDER BY asset_id;

-- name: CountStudioEdits :one
-- How many edited Assets a list holds (Studio.List). A NULL owner_id or
-- repository_id filters nothing. The CROSS JOIN keeps SQLite on the few edits.
-- param owner_id: *int64
-- param repository_id: *string
SELECT COUNT(*) AS total FROM studio_edits s CROSS JOIN assets a ON a.asset_id = s.asset_id
	WHERE s.edited = 1 AND a.lifecycle_state = 'active' AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
	       WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)));

-- name: ListStudioEdits :many
-- One page of the edited Assets, the last edited first (Studio.List).
-- param owner_id: *int64
-- param repository_id: *string
SELECT s.asset_id, a.original_filename, s.edited_at FROM studio_edits s CROSS JOIN assets a ON a.asset_id = s.asset_id
	WHERE s.edited = 1 AND a.lifecycle_state = 'active' AND (sqlc.arg(owner_id) IS NULL OR a.owner_id = sqlc.arg(owner_id))
	  AND (sqlc.arg(repository_id) IS NULL OR EXISTS (SELECT 1 FROM active_asset_occurrences occurrence
	       WHERE occurrence.asset_id = a.asset_id AND occurrence.repository_id = sqlc.arg(repository_id)))
	ORDER BY s.edited_at DESC, s.asset_id LIMIT sqlc.arg(limit) OFFSET sqlc.arg(offset);
