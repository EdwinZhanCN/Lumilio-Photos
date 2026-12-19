-- name: LoadEvent :one
SELECT event_id, owner_id, status, start_at, end_at, timezone, generated_title, title_override,
	generated_cover_media_item_id, cover_override_media_item_id, is_hidden, algorithm_version, created_at, updated_at
    FROM events WHERE event_id = ?1 AND owner_id = ?2;

-- name: EventStatus :one
SELECT status FROM events WHERE event_id = ?1 AND owner_id = ?2;

-- name: MemberIDs :many
SELECT media_item_id FROM event_media_items WHERE event_id = ?1 AND owner_id = ?2 ORDER BY position, media_item_id;

-- name: CountMembers :one
SELECT count(*) FROM event_media_items WHERE event_id = ?1 AND owner_id = ?2;

-- name: CountCovers :one
SELECT count(*) FROM events WHERE event_id = ?1 AND owner_id = ?2 AND (generated_cover_media_item_id IS NOT NULL OR cover_override_media_item_id IS NOT NULL);

-- name: LoadOwnerState :one
SELECT automatic_rebuild_paused, revision, source_revision, published_revision FROM event_owner_state WHERE owner_id = ?1;

-- name: InsertOwnerState :exec
-- The row of an owner that has none: the revisions 0 except source, and the
-- algorithm of this build.
INSERT INTO event_owner_state (owner_id, active_algorithm_version, initialized_at, automatic_rebuild_paused, revision, source_revision, published_revision, updated_at)
		VALUES (?1, ?2, ?3, ?4, 0, ?5, 0, ?3);

-- name: AdvanceSourceRevision :exec
-- Event fact-changed on an existing row (service.go:44-68).
UPDATE event_owner_state SET source_revision = source_revision + 1, revision = revision + 1, updated_at = ?2 WHERE owner_id = ?1;

-- name: InsertDirtyRange :exec
INSERT INTO event_dirty_ranges (dirty_range_id, owner_id, range_start, range_end, reason, created_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6);

-- name: SetPaused :exec
UPDATE event_owner_state SET automatic_rebuild_paused = ?2, updated_at = ?3 WHERE owner_id = ?1;

-- name: AllUsers :many
SELECT user_id AS owner_id FROM users ORDER BY user_id;

-- name: OneUser :many
-- AllUsers restricted to one owner. Not written over AllUsers as a derived
-- table: sqlc v1.30.0 does not see its alias owner_id.
SELECT user_id AS owner_id FROM users WHERE user_id = ?1 ORDER BY user_id;

-- name: OwnerCaptureRange :one
-- The capture times of the owner's media items (InitializeBackfill); NULL
-- when the owner has none.
-- column range_start: *int64
-- column range_end: *int64
SELECT min(COALESCE(a.taken_time, a.upload_time, mi.created_at)) AS range_start, max(COALESCE(a.taken_time, a.upload_time, mi.created_at)) AS range_end
				FROM media_items mi LEFT JOIN assets a ON a.asset_id = mi.primary_asset_id WHERE mi.owner_id = ?1;

-- name: RebuildStatus :one
-- The owner_id columns are qualified: sqlc v1.30.0 reads them as ambiguous
-- with the subquery's.
-- column pending_ranges: int64
SELECT active_algorithm_version, automatic_rebuild_paused, revision, source_revision, published_revision,
			(SELECT count(*) FROM event_dirty_ranges WHERE event_dirty_ranges.owner_id = ?1) AS pending_ranges
			FROM event_owner_state WHERE event_owner_state.owner_id = ?1;

-- name: LatestRuns :many
-- column error_code: string
SELECT run_id, state, COALESCE(error_code, '') AS error_code FROM event_rebuild_runs WHERE owner_id = ?1 ORDER BY requested_at DESC, run_id DESC LIMIT 20;

-- name: LoadPipeline :one
SELECT source_revision, projection_version, applied_revision, priority, cursor, terminal_error, updated_at FROM event_projection_pipeline_state WHERE owner_id = ?1;

-- name: WritePipeline :exec
-- The upsert event.Request computed (RequestEventProjectionTx,
-- work/pipeline/catalog.go:150-162).
INSERT INTO event_projection_pipeline_state (owner_id, source_revision, projection_version, applied_revision, priority, cursor, terminal_error, updated_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8)
		ON CONFLICT (owner_id) DO UPDATE SET
			source_revision = excluded.source_revision, projection_version = excluded.projection_version,
			applied_revision = excluded.applied_revision, priority = excluded.priority,
			cursor = excluded.cursor, terminal_error = excluded.terminal_error, updated_at = excluded.updated_at;

-- name: FailedOwners :many
-- The rows that hold a terminal error, of one owner or (owner_id NULL) all.
-- param owner_id: *int64
-- param limit: int64
SELECT owner_id FROM event_projection_pipeline_state
WHERE terminal_error IS NOT NULL AND (sqlc.arg(owner_id) IS NULL OR owner_id = sqlc.arg(owner_id))
ORDER BY owner_id LIMIT sqlc.arg(limit);

-- name: PendingOfOwner :many
SELECT owner_id, source_revision, projection_version, priority FROM event_projection_pipeline_state
				WHERE owner_id = ?1 AND source_revision > applied_revision AND terminal_error IS NULL ORDER BY priority, owner_id;

-- name: PendingAll :many
SELECT owner_id, source_revision, projection_version, priority FROM event_projection_pipeline_state
				WHERE source_revision > applied_revision AND terminal_error IS NULL ORDER BY priority, owner_id;

-- name: ApplyProjection :execrows
-- Events commit-matching, fenced by the delivery's revision and version
-- (catalog_handlers.go:596-617).
UPDATE event_projection_pipeline_state SET applied_revision = ?1, cursor = NULL, terminal_error = NULL, updated_at = ?2
		WHERE owner_id = ?3 AND source_revision = ?1 AND projection_version = ?4;

-- name: RecordTerminalFailure :exec
-- Event terminal-failure, fenced by the delivery's revision and version
-- (catalog_handlers.go:416).
UPDATE event_projection_pipeline_state SET terminal_error = ?1, updated_at = ?2
			WHERE owner_id = ?3 AND source_revision = ?4 AND projection_version = ?5 AND applied_revision < source_revision;

-- name: ActiveRuns :many
SELECT run_id, owner_id, state, requested_revision, published_revision, requested_at, started_at, finished_at, event_count, member_count, error_code
    FROM event_rebuild_runs WHERE owner_id = ?1 AND state IN ('queued', 'running') ORDER BY requested_at, run_id;

-- name: InsertRun :exec
INSERT INTO event_rebuild_runs (run_id, owner_id, state, requested_revision, requested_at) VALUES (?1, ?2, 'queued', ?3, ?4);

-- name: LoadRun :one
SELECT run_id, owner_id, state, requested_revision, published_revision, requested_at, started_at, finished_at, event_count, member_count, error_code
    FROM event_rebuild_runs WHERE run_id = ?1 AND owner_id = ?2;

-- name: AllRunningOwners :many
SELECT DISTINCT owner_id FROM event_rebuild_runs WHERE state = 'running' ORDER BY owner_id;

-- name: OneRunningOwner :many
SELECT owner_id FROM (SELECT DISTINCT owner_id FROM event_rebuild_runs WHERE state = 'running' ORDER BY owner_id) WHERE owner_id = ?1;

-- name: RunningRuns :many
SELECT run_id, owner_id, state, requested_revision, published_revision, requested_at, started_at, finished_at, event_count, member_count, error_code
    FROM event_rebuild_runs WHERE owner_id = ?1 AND state = 'running' ORDER BY requested_at, run_id;

-- name: SettleRun :exec
-- Event restart: a running run returns to queued.
UPDATE event_rebuild_runs SET state = ?2, started_at = NULL WHERE run_id = ?1 AND state = 'running';

-- name: CompleteRun :exec
-- Event publish-success (service.go:739-745).
UPDATE event_rebuild_runs SET state = ?2, published_revision = ?3, finished_at = ?4, event_count = ?5, member_count = ?6, error_code = NULL
			WHERE run_id = ?1 AND state IN ('queued', 'running');

-- name: Members :many
SELECT event_id, media_item_id, position, source, evidence, derivation_run_id, created_at
			FROM event_media_items WHERE event_id = ?1 AND owner_id = ?2 ORDER BY position, media_item_id;

-- name: RedirectTarget :one
SELECT new_event_id FROM event_redirects WHERE old_event_id = ?1 AND owner_id = ?2;

-- name: HasVisibleMember :one
-- A member of an eligible kind (resolver.go:165-167, :202-204).
SELECT 1 AS found FROM event_media_items emi
		JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
		WHERE emi.event_id = ?1 AND emi.owner_id = ?2 AND mi.media_kind IN ('photo', 'video', 'live_photo') LIMIT 1;

-- name: EligibleMemberIDs :many
-- The members of an eligible kind, the resolver's member_assets
-- (resolver.go:160-177): a kept cover override is one of them, else NULL
-- (events.go:398).
SELECT emi.media_item_id FROM event_media_items emi
		JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
		WHERE emi.event_id = ?1 AND emi.owner_id = ?2 AND mi.media_kind IN ('photo', 'video', 'live_photo')
		ORDER BY emi.position, emi.media_item_id;

-- name: HasMemberInRepository :one
-- A member of an eligible kind with an active occurrence in the Repository
-- (legacy ProjectToRepository, resolver.go:52-123: MediaCount > 0).
SELECT 1 AS found FROM event_media_items emi
		JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
		WHERE emi.event_id = ?1 AND emi.owner_id = ?2 AND mi.media_kind IN ('photo', 'video', 'live_photo')
		AND EXISTS (SELECT 1 FROM media_item_assets scoped_membership
			JOIN active_asset_occurrences occurrence ON occurrence.asset_id = scoped_membership.asset_id
			WHERE scoped_membership.media_item_id = mi.media_item_id AND occurrence.repository_id = ?3) LIMIT 1;

-- name: RedirectOf :one
SELECT old_event_id, new_event_id, reason, created_at FROM event_redirects WHERE old_event_id = ?1 AND owner_id = ?2;

-- name: Constraints :many
SELECT constraint_id, kind, event_id, left_media_item_id, right_media_item_id FROM event_constraints WHERE owner_id = ?1 ORDER BY created_at, constraint_id;

-- name: SetEventStatus :exec
UPDATE events SET status = ?3, updated_at = ?4 WHERE event_id = ?1 AND owner_id = ?2;

-- name: IsRedirected :one
SELECT 1 AS found FROM event_redirects WHERE old_event_id = ?1;

-- name: WriteRedirect :exec
INSERT INTO event_redirects (old_event_id, owner_id, new_event_id, reason, created_at) VALUES (?1, ?2, ?3, ?4, ?5)
		ON CONFLICT (old_event_id) DO UPDATE SET new_event_id = excluded.new_event_id, reason = excluded.reason
		WHERE event_redirects.owner_id = excluded.owner_id;

-- name: MediaKind :one
SELECT media_kind FROM media_items WHERE media_item_id = ?1 AND owner_id = ?2;

-- name: InsertMember :exec
INSERT INTO event_media_items (event_id, owner_id, media_item_id, position, source, evidence, derivation_run_id, created_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?8);

-- name: SetCovers :exec
UPDATE events SET generated_cover_media_item_id = ?3, cover_override_media_item_id = ?4, updated_at = ?5 WHERE event_id = ?1 AND owner_id = ?2;

-- name: DropIneligibleConstraints :exec
-- Constraints that name ineligible media cannot take part in a rebuild. The
-- owner_id columns are qualified: sqlc v1.30.0 reads them as ambiguous with
-- the subqueries'.
DELETE FROM event_constraints WHERE event_constraints.owner_id = ?1 AND (
		left_media_item_id IN (SELECT media_item_id FROM media_items WHERE media_items.owner_id = ?1 AND media_kind NOT IN ('photo', 'video', 'live_photo'))
		OR right_media_item_id IN (SELECT media_item_id FROM media_items WHERE media_items.owner_id = ?1 AND media_kind NOT IN ('photo', 'video', 'live_photo')));

-- name: ClearOwnerCovers :exec
UPDATE events SET generated_cover_media_item_id = NULL, cover_override_media_item_id = NULL, updated_at = ?2 WHERE owner_id = ?1 AND status = 'active';

-- name: ClearOwnerMembers :exec
DELETE FROM event_media_items WHERE owner_id = ?1;

-- name: EventExists :one
-- An event of any owner.
SELECT 1 AS found FROM events WHERE event_id = ?1;

-- name: DropRedirect :exec
DELETE FROM event_redirects WHERE old_event_id = ?1 AND owner_id = ?2;

-- name: PublishEvent :exec
INSERT INTO events (event_id, owner_id, status, start_at, end_at, timezone, title_override, is_hidden, algorithm_version, created_at, updated_at)
			VALUES (?1, ?2, 'active', ?3, ?4, ?5, ?6, ?7, ?8, ?9, ?9)
			ON CONFLICT (event_id) DO UPDATE SET status = 'active', start_at = excluded.start_at, end_at = excluded.end_at,
				timezone = excluded.timezone, generated_title = NULL, title_override = excluded.title_override,
				is_hidden = excluded.is_hidden, algorithm_version = excluded.algorithm_version, updated_at = excluded.updated_at
			WHERE events.owner_id = excluded.owner_id;

-- name: PublishRevision :execrows
-- Fenced by the source revision the publication was prepared at (INV-22,
-- service.go:725-737).
UPDATE event_owner_state SET active_algorithm_version = ?2, last_full_rebuild_at = ?3, published_revision = ?4, revision = revision + 1, updated_at = ?3
		WHERE owner_id = ?1 AND source_revision = ?4;

-- name: OwnerStatuses :many
SELECT event_id, status FROM events WHERE owner_id = ?1;

-- name: DropEventMembers :exec
DELETE FROM event_media_items WHERE event_id = ?1 AND owner_id = ?2;

-- name: DropCannotLink :exec
DELETE FROM event_constraints WHERE owner_id = ?1 AND kind = 'cannot_link' AND left_media_item_id = ?2 AND right_media_item_id = ?3;

-- name: MoveConstraints :exec
UPDATE event_constraints SET event_id = sqlc.arg(to_event_id), updated_at = sqlc.arg(updated_at) WHERE owner_id = sqlc.arg(owner_id) AND event_id = sqlc.arg(from_event_id);

-- name: ClearEventCovers :exec
UPDATE events SET generated_cover_media_item_id = NULL, cover_override_media_item_id = NULL, updated_at = ?3 WHERE event_id = ?1 AND owner_id = ?2;

-- name: InsertConstraint :exec
-- An existing correction is kept (legacy: INSERT OR IGNORE).
INSERT OR IGNORE INTO event_constraints (constraint_id, owner_id, kind, event_id, left_media_item_id, right_media_item_id, created_at, updated_at)
		VALUES (?1, ?2, ?3, ?4, ?5, ?6, ?7, ?7);

-- name: InsertSplitEvent :exec
INSERT INTO events (event_id, owner_id, status, start_at, end_at, is_hidden, algorithm_version, created_at, updated_at)
			VALUES (?1, ?2, 'active', ?3, ?4, 0, ?5, ?6, ?6);

-- name: MoveSplitMember :exec
UPDATE event_media_items SET event_id = sqlc.arg(to_event_id), position = sqlc.arg(position), source = 'user' WHERE event_id = sqlc.arg(from_event_id) AND owner_id = sqlc.arg(owner_id) AND media_item_id = sqlc.arg(media_item_id);

-- name: ReorderMember :exec
UPDATE event_media_items SET position = ?1 WHERE event_id = ?2 AND owner_id = ?3 AND media_item_id = ?4;

-- name: InsertCannotLink :exec
INSERT INTO event_constraints (constraint_id, owner_id, kind, left_media_item_id, right_media_item_id, created_at, updated_at)
			VALUES (?1, ?2, 'cannot_link', ?3, ?4, ?5, ?5);

-- name: DropMember :execrows
DELETE FROM event_media_items WHERE event_id = ?1 AND owner_id = ?2 AND media_item_id = ?3;

-- name: DropInclude :exec
DELETE FROM event_constraints WHERE owner_id = ?1 AND kind = 'include' AND left_media_item_id = ?2;

-- name: NextPosition :one
-- column next_position: int64
SELECT COALESCE(max(position) + 1, 0) AS next_position FROM event_media_items WHERE event_id = ?1 AND owner_id = ?2;

-- name: EventOfMedia :one
SELECT event_id FROM event_media_items WHERE media_item_id = ?1 AND owner_id = ?2;

-- name: DropExclude :exec
DELETE FROM event_constraints WHERE owner_id = ?1 AND kind = 'exclude' AND event_id = ?2 AND left_media_item_id = ?3;

-- name: PatchUserState :exec
UPDATE events SET title_override = ?3, cover_override_media_item_id = ?4, is_hidden = ?5, updated_at = ?6 WHERE event_id = ?1 AND owner_id = ?2 AND status = 'active';

-- name: EventCaptureRange :one
-- The capture times of an event's members (repairEventTx,
-- service.go:1101-1137); NULL when it has none.
-- column range_start: db.Time
-- column range_end: db.Time
SELECT min(COALESCE(a.taken_time, a.upload_time, mi.created_at)) AS range_start, max(COALESCE(a.taken_time, a.upload_time, mi.created_at)) AS range_end
		FROM event_media_items emi
		JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
		LEFT JOIN assets a ON a.asset_id = mi.primary_asset_id
		WHERE emi.event_id = ?1 AND emi.owner_id = ?2;

-- name: GeneratedCover :one
-- The first eligible member, else the first member; NULL for none.
-- column cover: *string
SELECT COALESCE(
		(SELECT emi.media_item_id FROM event_media_items emi
			JOIN media_items mi ON mi.media_item_id = emi.media_item_id AND mi.owner_id = emi.owner_id
			WHERE emi.event_id = ?1 AND emi.owner_id = ?2 AND mi.media_kind IN ('photo', 'video', 'live_photo')
			ORDER BY emi.position, emi.media_item_id LIMIT 1),
		(SELECT media_item_id FROM event_media_items WHERE event_id = ?1 AND owner_id = ?2 ORDER BY position, media_item_id LIMIT 1)) AS cover;

-- name: RepairRange :exec
UPDATE events SET start_at = ?3, end_at = ?4, updated_at = ?5 WHERE event_id = ?1 AND owner_id = ?2;
