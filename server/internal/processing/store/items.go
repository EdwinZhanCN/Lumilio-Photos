package store

import (
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/processing"
)

// itemSource is the rows of one stage's list as (subject, asset, label,
// terminal, attempts, updated), for the failed list and for the queued list.
type itemSource struct {
	failed, queued string
	// cutoff is set for the failed import list: only failures newer than the
	// window are listed, bound as ?1.
	cutoff bool
}

const assetFailedItems = `SELECT s.asset_id AS subject, s.asset_id AS asset, a.original_filename AS label, s.terminal_error AS terminal, f.failure_count AS attempts, s.updated_at AS updated
 FROM asset_pipeline_state s JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
 LEFT JOIN asset_pipeline_failures f ON f.asset_id = s.asset_id AND f.stage = s.stage
  AND f.source_content_id = s.source_content_id AND f.pipeline_version = s.pipeline_version AND f.desired_version = s.desired_version
 WHERE s.stage = ?1 AND s.terminal_error IS NOT NULL`

const assetQueuedItems = `SELECT s.asset_id AS subject, s.asset_id AS asset, a.original_filename AS label, s.terminal_error AS terminal, f.failure_count AS attempts, s.updated_at AS updated
 FROM asset_pipeline_state s JOIN assets a ON a.asset_id = s.asset_id AND a.lifecycle_state = 'active'
 LEFT JOIN asset_pipeline_failures f ON f.asset_id = s.asset_id AND f.stage = s.stage
  AND f.source_content_id = s.source_content_id AND f.pipeline_version = s.pipeline_version AND f.desired_version = s.desired_version
 WHERE s.stage = ?1 AND s.desired_version > s.applied_version AND s.terminal_error IS NULL`

var itemSources = map[processing.StageID]itemSource{
	processing.StageImport: {
		failed: `SELECT receipt_id AS subject, NULL AS asset, subject_id AS label, terminal_error AS terminal, NULL AS attempts, updated_at AS updated
 FROM catalog_operation_receipts WHERE kind = 'ingest' AND state = 'failed' AND updated_at > ?1`,
		queued: `SELECT receipt_id AS subject, NULL AS asset, subject_id AS label, terminal_error AS terminal, NULL AS attempts, updated_at AS updated
 FROM catalog_operation_receipts WHERE kind = 'ingest' AND state = 'pending'`,
		cutoff: true,
	},
	processing.StageScan: {
		failed: `SELECT o.repository_id AS subject, NULL AS asset, COALESCE(r.name, o.repository_id) AS label, o.terminal_error AS terminal, NULL AS attempts, o.updated_at AS updated
 FROM repository_scan_state o LEFT JOIN repositories r ON r.repo_id = o.repository_id
 WHERE o.terminal_error IS NOT NULL AND NOT o.pending`,
		queued: `SELECT o.repository_id AS subject, NULL AS asset, COALESCE(r.name, o.repository_id) AS label, o.terminal_error AS terminal, NULL AS attempts, o.updated_at AS updated
 FROM repository_scan_state o LEFT JOIN repositories r ON r.repo_id = o.repository_id
 WHERE o.pending`,
	},
	processing.StageEvents: {
		failed: `SELECT CAST(e.owner_id AS TEXT) AS subject, NULL AS asset, COALESCE(u.username, CAST(e.owner_id AS TEXT)) AS label, e.terminal_error AS terminal, NULL AS attempts, e.updated_at AS updated
 FROM event_projection_pipeline_state e LEFT JOIN users u ON u.user_id = e.owner_id
 WHERE e.terminal_error IS NOT NULL`,
		queued: `SELECT CAST(e.owner_id AS TEXT) AS subject, NULL AS asset, COALESCE(u.username, CAST(e.owner_id AS TEXT)) AS label, e.terminal_error AS terminal, NULL AS attempts, e.updated_at AS updated
 FROM event_projection_pipeline_state e LEFT JOIN users u ON u.user_id = e.owner_id
 WHERE e.source_revision > e.applied_revision AND e.terminal_error IS NULL`,
	},
	processing.StagePlaces: {
		failed: `SELECT l.repository_id || ':' || l.owner_id AS subject, NULL AS asset, COALESCE(r.name, l.repository_id) AS label, l.terminal_error AS terminal, NULL AS attempts, l.updated_at AS updated
 FROM location_projection_state l LEFT JOIN repositories r ON r.repo_id = l.repository_id
 WHERE l.terminal_error IS NOT NULL
 UNION ALL SELECT 'resolution', NULL, 'resolution', terminal_error, NULL, updated_at FROM location_resolution_pipeline_state
 WHERE terminal_error IS NOT NULL`,
		queued: `SELECT l.repository_id || ':' || l.owner_id AS subject, NULL AS asset, COALESCE(r.name, l.repository_id) AS label, l.terminal_error AS terminal, NULL AS attempts, l.updated_at AS updated
 FROM location_projection_state l LEFT JOIN repositories r ON r.repo_id = l.repository_id
 WHERE l.source_revision > l.published_revision AND l.terminal_error IS NULL
 UNION ALL SELECT 'resolution', NULL, 'resolution', terminal_error, NULL, updated_at FROM location_resolution_pipeline_state
 WHERE projection_version > applied_revision AND terminal_error IS NULL`,
	},
	processing.StageTextSearch: {
		failed: `SELECT scope AS subject, NULL AS asset, scope AS label, terminal_error AS terminal, NULL AS attempts, updated_at AS updated
 FROM ocr_projection_pipeline_state WHERE terminal_error IS NOT NULL`,
		queued: `SELECT scope AS subject, NULL AS asset, scope AS label, terminal_error AS terminal, NULL AS attempts, updated_at AS updated
 FROM ocr_projection_pipeline_state WHERE projection_version > applied_revision AND terminal_error IS NULL`,
	},
	processing.StageBackup: {
		failed: `SELECT receipt_id AS subject, NULL AS asset, subject_id AS label, terminal_error AS terminal, NULL AS attempts, updated_at AS updated FROM (
 SELECT *, ROW_NUMBER() OVER (PARTITION BY subject_id ORDER BY created_at DESC, receipt_id DESC) AS position
 FROM catalog_operation_receipts WHERE kind = 'backup') WHERE position = 1 AND state = 'failed'`,
		queued: `SELECT receipt_id AS subject, NULL AS asset, subject_id AS label, terminal_error AS terminal, NULL AS attempts, updated_at AS updated FROM (
 SELECT *, ROW_NUMBER() OVER (PARTITION BY subject_id ORDER BY created_at DESC, receipt_id DESC) AS position
 FROM catalog_operation_receipts WHERE kind = 'backup') WHERE position = 1 AND state = 'pending'`,
	},
}

// The wrapper of a list: the cursor condition and the order of each list,
// failed pages newest first and queued pages oldest first.
const (
	failedFirst = `SELECT subject, asset, label, terminal, attempts, updated FROM (%s)
 ORDER BY updated DESC, subject DESC LIMIT %s`
	failedAfter = `SELECT subject, asset, label, terminal, attempts, updated FROM (%s)
 WHERE (updated < %s OR (updated = %s AND subject < %s))
 ORDER BY updated DESC, subject DESC LIMIT %s`
	queuedFirst = `SELECT subject, asset, label, terminal, attempts, updated FROM (%s)
 ORDER BY updated ASC, subject ASC LIMIT %s`
	queuedAfter = `SELECT subject, asset, label, terminal, attempts, updated FROM (%s)
 WHERE (updated > %s OR (updated = %s AND subject > %s))
 ORDER BY updated ASC, subject ASC LIMIT %s`
)

// Items reads at most limit+1 rows of a stage's failed or queued list after
// the cursor, in the order of the list; processing.PageOf cuts them into a
// page. A stage outside the catalog is processing.ErrUnknownStage. now bounds
// the failed import list to the failure window.
func (Monitor) Items(id processing.StageID, state processing.ItemState, limit int, cursor *processing.Cursor, now time.Time) db.Read[[]processing.Item] {
	return func(q db.Query) ([]processing.Item, error) {
		spec, ok := processing.Lookup(id)
		if !ok || !state.Valid() {
			return nil, processing.ErrUnknownStage
		}
		var source string
		var args []any
		switch {
		case spec.AssetStage != "":
			source, args = assetQueuedItems, []any{string(spec.AssetStage)}
			if state == processing.ItemsFailed {
				source = assetFailedItems
			}
		default:
			src, ok := itemSources[id]
			if !ok {
				return nil, processing.ErrUnknownStage
			}
			source = src.queued
			if state == processing.ItemsFailed {
				source = src.failed
				if src.cutoff {
					args = append(args, db.TimeOf(now.Add(-processing.ImportFailureWindow)))
				}
			}
		}
		n := len(args)
		ph := func(i int) string { return fmt.Sprintf("?%d", n+i) }
		var query string
		switch {
		case cursor != nil && state == processing.ItemsFailed:
			query = fmt.Sprintf(failedAfter, source, ph(1), ph(1), ph(2), ph(3))
		case cursor != nil:
			query = fmt.Sprintf(queuedAfter, source, ph(1), ph(1), ph(2), ph(3))
		case state == processing.ItemsFailed:
			query = fmt.Sprintf(failedFirst, source, ph(1))
		default:
			query = fmt.Sprintf(queuedFirst, source, ph(1))
		}
		if cursor != nil {
			args = append(args, cursor.Micros, cursor.Subject)
		}
		args = append(args, int64(limit+1))

		rows := q.Rows(query, args...)
		defer func() { _ = rows.Close() }()
		items := make([]processing.Item, 0, limit+1)
		for rows.Next() {
			var subject, label string
			var asset, terminal *string
			var attempts *int64
			var updated db.Time
			if err := rows.Scan(&subject, &asset, &label, &terminal, &attempts, &updated); err != nil {
				return nil, fmt.Errorf("read %s items: %w", id, err)
			}
			items = append(items, processing.Item{
				SubjectID: subject, AssetID: asset, Label: label, ReasonCode: processing.ReasonOf(terminal),
				Attempts: attempts, UpdatedAt: updated.Time,
			})
		}
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read %s items: %w", id, err)
		}
		return items, nil
	}
}
