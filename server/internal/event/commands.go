package event

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"server/internal/catalog/catalogtx"
	"server/internal/work/pipeline"

	"github.com/google/uuid"
)

// The owner-facing reads and commands of the Events API: the visible list,
// user presentation state, the rebuild request, pause, and status, and the
// share snapshot.

// ListFilter selects an owner's active Events for [Service.ListIDs].
type ListFilter struct {
	// RepositoryID, when set, keeps only Events with photo or video
	// members that have an active occurrence in that Repository.
	RepositoryID string
	// IncludeHidden also lists Events hidden from the default grid.
	IncludeHidden bool
	// AfterEventID and AfterStartAt continue a page after that Event.
	AfterEventID string
	AfterStartAt int64
}

// ListIDs returns up to limit IDs of the owner's active Events that have a
// photo or video member, newest first.
func (s *Service) ListIDs(ctx context.Context, ownerID int32, filter ListFilter, limit int) ([]string, error) {
	rows, err := s.snapshot.Statements().QueryContext(ctx, `
SELECT e.event_id FROM events e
WHERE e.owner_id=? AND e.status='active' AND (? OR e.is_hidden=0)
AND EXISTS (
  SELECT 1
  FROM event_media_items emi
  JOIN media_items mi
    ON mi.media_item_id=emi.media_item_id AND mi.owner_id=emi.owner_id
  WHERE emi.event_id=e.event_id AND emi.owner_id=e.owner_id
    AND mi.media_kind IN ('photo','video','live_photo')
    AND (?='' OR EXISTS (
      SELECT 1
      FROM media_item_assets scoped_membership
      JOIN active_asset_occurrences occurrence
        ON occurrence.asset_id=scoped_membership.asset_id
      WHERE scoped_membership.media_item_id=mi.media_item_id
        AND occurrence.repository_id=?
    ))
)
AND (?='' OR e.start_at<? OR (e.start_at=? AND e.event_id<?))
ORDER BY e.start_at DESC,e.event_id DESC LIMIT ?`,
		ownerID, filter.IncludeHidden, filter.RepositoryID, filter.RepositoryID,
		filter.AfterEventID, filter.AfterStartAt, filter.AfterStartAt, filter.AfterEventID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// UpdateUserState writes an active Event's title override, cover override,
// and hidden flag, and advances the owner's source revision in the same
// transaction. A write the membership constraints refuse is
// [ErrConstraintConflict]; an Event that is gone is [ErrNotFound].
func (s *Service) UpdateUserState(ctx context.Context, ownerID int32, eventID string, title, cover *string, hidden bool) error {
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationEventPatch, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `
UPDATE events SET title_override=?,cover_override_media_item_id=?,is_hidden=?,updated_at=?
WHERE event_id=? AND owner_id=? AND status='active'`,
		title, cover, hidden, time.Now().UTC().UnixMicro(), eventID, ownerID)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrConstraintConflict, err)
	}
	if affected, _ := result.RowsAffected(); affected != 1 {
		return ErrNotFound
	}
	// Title, cover, and hidden state are reconciliation inputs that every
	// projection snapshot copies and republishes. Advancing the source
	// revision in this transaction fences out a projection prepared before
	// the edit, which would otherwise silently revert it on publish.
	if err := MarkEventFactsChangedTx(ctx, tx.Raw(), ownerID, "event_user_state_changed"); err != nil {
		return err
	}
	return tx.Commit()
}

// RebuildRequest is an accepted owner-wide rebuild.
type RebuildRequest struct {
	RunID             string
	RequestedRevision int64
}

// RequestRebuild records one owner-wide deterministic rebuild, reusing a
// queued or running one, and requests its projection; the rebuild itself
// runs in the background.
func (s *Service) RequestRebuild(ctx context.Context, ownerID int32) (RebuildRequest, error) {
	now := time.Now().UTC().UnixMicro()
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationEventRebuildRequest, nil)
	if err != nil {
		return RebuildRequest{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO event_owner_state(owner_id,active_algorithm_version,initialized_at,revision,source_revision,published_revision,updated_at)
VALUES(?,?,?,0,1,0,?) ON CONFLICT(owner_id) DO NOTHING`, ownerID, AlgorithmVersion, now, now); err != nil {
		return RebuildRequest{}, err
	}
	var requestedRevision int64
	if err := tx.QueryRowContext(ctx, `SELECT source_revision FROM event_owner_state WHERE owner_id=?`, ownerID).Scan(&requestedRevision); err != nil {
		return RebuildRequest{}, err
	}
	runID := ""
	lookupErr := tx.QueryRowContext(ctx, `
SELECT run_id FROM event_rebuild_runs
WHERE owner_id=? AND state IN ('queued','running')
	ORDER BY requested_at,run_id LIMIT 1`, ownerID).Scan(&runID)
	if lookupErr != nil && !errors.Is(lookupErr, sql.ErrNoRows) {
		return RebuildRequest{}, lookupErr
	}
	if runID == "" {
		runID = uuid.NewString()
		if _, err := tx.ExecContext(ctx, `
INSERT INTO event_rebuild_runs(run_id,owner_id,state,requested_revision,requested_at)
VALUES(?,?, 'queued',?,?)`, runID, ownerID, requestedRevision, now); err != nil {
			return RebuildRequest{}, err
		}
	}
	if err := pipeline.RequestEventProjectionTx(ctx, tx.Raw(), ownerID, uint64(requestedRevision), true); err != nil {
		return RebuildRequest{}, err
	}
	if err := tx.Commit(); err != nil {
		return RebuildRequest{}, err
	}
	return RebuildRequest{RunID: runID, RequestedRevision: requestedRevision}, nil
}

// RebuildStatus is an owner's Event revisions and its latest rebuild runs.
// An owner whose Events were never initialized has only AlgorithmVersion.
type RebuildStatus struct {
	Initialized       bool
	AlgorithmVersion  string
	Paused            bool
	Revision          int64
	SourceRevision    int64
	PublishedRevision int64
	PendingRanges     int
	Pending           bool
	QueuedRunID       string
	RunningRunID      string
	LastSuccessRunID  string
	LastFailureRunID  string
	LastErrorCode     string
}

// RebuildStatus reads the owner's source and published revisions and the
// most recent of each kind of rebuild run among the latest 20.
func (s *Service) RebuildStatus(ctx context.Context, ownerID int32) (RebuildStatus, error) {
	var status RebuildStatus
	var paused int
	err := s.snapshot.Statements().QueryRowContext(ctx, `
SELECT active_algorithm_version,automatic_rebuild_paused,revision,source_revision,published_revision,
 (SELECT count(*) FROM event_dirty_ranges WHERE owner_id=?)
FROM event_owner_state WHERE owner_id=?`, ownerID, ownerID).
		Scan(&status.AlgorithmVersion, &paused, &status.Revision, &status.SourceRevision,
			&status.PublishedRevision, &status.PendingRanges)
	if errors.Is(err, sql.ErrNoRows) {
		return RebuildStatus{AlgorithmVersion: AlgorithmVersion}, nil
	}
	if err != nil {
		return RebuildStatus{}, err
	}
	status.Initialized, status.Paused = true, paused != 0
	status.Pending = status.SourceRevision > status.PublishedRevision
	rows, err := s.snapshot.Statements().QueryContext(ctx, `
SELECT run_id,state,COALESCE(error_code,'') FROM event_rebuild_runs
WHERE owner_id=? ORDER BY requested_at DESC,run_id DESC LIMIT 20`, ownerID)
	if err != nil {
		return RebuildStatus{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var runID, state, errorCode string
		if err := rows.Scan(&runID, &state, &errorCode); err != nil {
			return RebuildStatus{}, err
		}
		switch state {
		case "queued":
			if status.QueuedRunID == "" {
				status.QueuedRunID = runID
			}
		case "running":
			if status.RunningRunID == "" {
				status.RunningRunID = runID
			}
		case "succeeded":
			if status.LastSuccessRunID == "" {
				status.LastSuccessRunID = runID
			}
		case "failed":
			if status.LastFailureRunID == "" {
				status.LastFailureRunID, status.LastErrorCode = runID, errorCode
			}
		}
	}
	if err := rows.Err(); err != nil {
		return RebuildStatus{}, err
	}
	return status, nil
}

// SetRebuildPaused pauses or resumes the owner's automatic rebuilds. Resuming
// with pending work queues a rebuild run, unless one is queued or running,
// and requests its projection.
func (s *Service) SetRebuildPaused(ctx context.Context, ownerID int32, paused bool) error {
	now := time.Now().UTC().UnixMicro()
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationEventRebuildState, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO event_owner_state(owner_id,active_algorithm_version,initialized_at,automatic_rebuild_paused,revision,source_revision,published_revision,updated_at)
VALUES(?,?,?, ?,0,0,0,?)
ON CONFLICT(owner_id) DO UPDATE SET automatic_rebuild_paused=excluded.automatic_rebuild_paused,
updated_at=excluded.updated_at`, ownerID, AlgorithmVersion, now, paused, now); err != nil {
		return err
	}
	if !paused {
		var sourceRevision, publishedRevision int64
		if err := tx.QueryRowContext(ctx, `SELECT source_revision,published_revision FROM event_owner_state WHERE owner_id=?`, ownerID).
			Scan(&sourceRevision, &publishedRevision); err != nil {
			return err
		}
		if sourceRevision > publishedRevision {
			var queued int
			_ = tx.QueryRowContext(ctx, `SELECT count(*) FROM event_rebuild_runs WHERE owner_id=? AND state IN ('queued','running')`, ownerID).Scan(&queued)
			if queued == 0 {
				if _, err := tx.ExecContext(ctx, `INSERT INTO event_rebuild_runs(run_id,owner_id,state,requested_revision,requested_at) VALUES(?,?, 'queued',?,?)`, uuid.NewString(), ownerID, sourceRevision, now); err != nil {
					return err
				}
			}
			if err := pipeline.RequestEventProjectionTx(ctx, tx.Raw(), ownerID, uint64(sourceRevision), false); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// PendingRebuild reports whether the owner has Event source changes not yet
// published. An unreadable state is not pending.
func (s *Service) PendingRebuild(ctx context.Context, ownerID int32) bool {
	var pending bool
	_ = s.snapshot.Statements().QueryRowContext(ctx, `
SELECT source_revision>published_revision FROM event_owner_state WHERE owner_id=?`, ownerID).Scan(&pending)
	return pending
}

// ShareSnapshot resolves an Event and up to limit of its displayable Assets,
// in Event order, inside one writer transaction, and hands their IDs and
// the share source reference ("event:<id>") to create, which records the
// share in the same transaction before it commits. An Event with more than
// limit Assets passes limit+1 IDs, for create to refuse.
func (s *Service) ShareSnapshot(ctx context.Context, ownerID int32, eventID string, limit int, create func(ctx context.Context, tx *sql.Tx, assetIDs []uuid.UUID, sourceRef string) error) error {
	tx, err := s.writer.BeginTx(ctx, catalogtx.OperationEventShare, &sql.TxOptions{ReadOnly: false})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	summary, err := ResolveTx(ctx, tx.Raw(), ownerID, eventID)
	if err != nil {
		return err
	}
	assets, _, err := OrderedAssetsTx(ctx, tx.Raw(), ownerID, summary.EventID, limit+1)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, 0, len(assets))
	for _, asset := range assets {
		id, err := uuid.Parse(asset.AssetID)
		if err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := create(ctx, tx.Raw(), ids, "event:"+summary.EventID); err != nil {
		return err
	}
	return tx.Commit()
}
