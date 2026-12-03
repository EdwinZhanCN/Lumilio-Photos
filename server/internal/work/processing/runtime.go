package processing

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"server/internal/catalog/catalogtx"
)

// The runtime diagnostic the Server writes to its private log directory
// (sqlite-runtime.json) reads pipeline and queue truth here, beside the
// Processing read model, so the composition root runs no SQL.

// CatalogPipeline is the operator diagnostic of catalog pipeline work: a
// fixed-size view derived from catalog truth.
// Backlog and lag include terminal rows so operators can distinguish work that
// is waiting from work that requires intervention; runnable_backlog excludes
// those terminal rows. Throughput counts durable applied/completed catalog
// transitions in the current telemetry interval.
type CatalogPipeline struct {
	Backlog                     int64   `json:"backlog"`
	RunnableBacklog             int64   `json:"runnable_backlog"`
	TerminalBacklog             int64   `json:"terminal_backlog"`
	DesiredAppliedLag           int64   `json:"desired_applied_lag"`
	AppliedTransitions          int64   `json:"applied_transitions"`
	AppliedTransitionsPerSecond float64 `json:"applied_transitions_per_second"`
}

// MacroQueue is the operator diagnostic of the catalog_macro River queue in
// the QueueDB: its deliveries by state, throughput, and latency.
type MacroQueue struct {
	Available          int64         `json:"available"`
	Scheduled          int64         `json:"scheduled"`
	Running            int64         `json:"running"`
	Retryable          int64         `json:"retryable"`
	Remaining          int64         `json:"remaining"`
	Completed          int64         `json:"completed"`
	CompletedInterval  int64         `json:"completed_interval"`
	CompletedPerSecond float64       `json:"completed_per_second"`
	AverageLatency     time.Duration `json:"average_latency_ns"`
	AverageRuntime     time.Duration `json:"average_runtime_ns"`
	OldestRemainingAge time.Duration `json:"oldest_remaining_age_ns"`
}

// ReadCatalogPipeline reads the catalog pipeline backlog through the Catalog
// query-only reader, counting the transitions applied in [startedAt, endedAt).
func ReadCatalogPipeline(ctx context.Context, reader *catalogtx.Reader, startedAt, endedAt time.Time) (CatalogPipeline, error) {
	var snapshot CatalogPipeline
	if reader == nil {
		return snapshot, errors.New("catalog diagnostics reader is nil")
	}
	startedMicros := startedAt.UTC().UnixMicro()
	endedMicros := endedAt.UTC().UnixMicro()
	err := reader.Statements().QueryRowContext(ctx, `
WITH pipeline_state(pending, runnable, terminal, lag, applied_in_interval) AS (
  SELECT desired_version > applied_version,
         desired_version > applied_version AND terminal_error IS NULL,
         desired_version > applied_version AND terminal_error IS NOT NULL,
         max(desired_version - applied_version, 0),
         applied_version >= desired_version AND updated_at >= ?1 AND updated_at < ?2
  FROM asset_pipeline_state
  UNION ALL
  SELECT pending,
         pending,
         0,
         pending,
         NOT pending AND completed_at >= ?1 AND completed_at < ?2
  FROM repository_scan_state
  UNION ALL
  SELECT source_revision > applied_revision,
         source_revision > applied_revision AND terminal_error IS NULL,
         source_revision > applied_revision AND terminal_error IS NOT NULL,
         max(source_revision - applied_revision, 0),
         applied_revision >= source_revision AND updated_at >= ?1 AND updated_at < ?2
  FROM event_projection_pipeline_state
  UNION ALL
  SELECT source_revision > published_revision,
         source_revision > published_revision AND terminal_error IS NULL,
         source_revision > published_revision AND terminal_error IS NOT NULL,
         max(source_revision - published_revision, 0),
         published_revision >= source_revision AND updated_at >= ?1 AND updated_at < ?2
  FROM location_projection_state
  UNION ALL
  SELECT projection_version > applied_revision,
         projection_version > applied_revision AND terminal_error IS NULL,
         projection_version > applied_revision AND terminal_error IS NOT NULL,
         max(projection_version - applied_revision, 0),
         applied_revision >= projection_version AND updated_at >= ?1 AND updated_at < ?2
  FROM location_resolution_pipeline_state
  UNION ALL
  SELECT projection_version > applied_revision,
         projection_version > applied_revision AND terminal_error IS NULL,
         projection_version > applied_revision AND terminal_error IS NOT NULL,
         max(projection_version - applied_revision, 0),
         applied_revision >= projection_version AND updated_at >= ?1 AND updated_at < ?2
  FROM ocr_projection_pipeline_state
  UNION ALL
  SELECT requested_revision > applied_revision,
         requested_revision > applied_revision,
         0,
         max(requested_revision - applied_revision, 0),
         applied_revision >= requested_revision AND updated_at >= ?1 AND updated_at < ?2
  FROM asset_reindex_requests
  UNION ALL
  SELECT state != 'completed',
         state = 'pending',
         state = 'failed',
         max(desired_version - applied_version, 0),
         state = 'completed' AND updated_at >= ?1 AND updated_at < ?2
  FROM catalog_operation_receipts
)
SELECT
  coalesce(sum(pending), 0),
  coalesce(sum(runnable), 0),
  coalesce(sum(terminal), 0),
  coalesce(sum(lag), 0),
  coalesce(sum(applied_in_interval), 0)
FROM pipeline_state`, startedMicros, endedMicros).Scan(
		&snapshot.Backlog,
		&snapshot.RunnableBacklog,
		&snapshot.TerminalBacklog,
		&snapshot.DesiredAppliedLag,
		&snapshot.AppliedTransitions,
	)
	if err != nil {
		return CatalogPipeline{}, fmt.Errorf("read catalog pipeline diagnostics: %w", err)
	}
	interval := endedAt.Sub(startedAt)
	if interval > 0 {
		snapshot.AppliedTransitionsPerSecond = float64(snapshot.AppliedTransitions) / interval.Seconds()
	}
	return snapshot, nil
}

// ReadMacroQueue reads the catalog_macro queue through the QueueDB
// query-only reader, counting the deliveries finalized in [startedAt, endedAt).
func ReadMacroQueue(ctx context.Context, reader *catalogtx.Reader, startedAt, endedAt time.Time) (MacroQueue, error) {
	var snapshot MacroQueue
	if reader == nil {
		return snapshot, errors.New("macro queue diagnostics reader is nil")
	}
	var averageLatency, averageRuntime sql.NullFloat64
	var oldestRemaining sql.NullInt64
	err := reader.Statements().QueryRowContext(ctx, `
SELECT
  count(*) FILTER (WHERE state = 'available'),
  count(*) FILTER (WHERE state = 'scheduled'),
  count(*) FILTER (WHERE state = 'running'),
  count(*) FILTER (WHERE state = 'retryable'),
  count(*) FILTER (WHERE state IN ('available','scheduled','running','retryable')),
  count(*) FILTER (WHERE state = 'completed'),
  count(*) FILTER (WHERE state = 'completed' AND finalized_at >= ?1 AND finalized_at < ?2),
  avg((julianday(finalized_at) - julianday(created_at)) * 86400000000000.0)
    FILTER (WHERE finalized_at IS NOT NULL),
  avg((julianday(finalized_at) - julianday(attempted_at)) * 86400000000000.0)
    FILTER (WHERE finalized_at IS NOT NULL AND attempted_at IS NOT NULL),
  CAST(unixepoch(min(created_at) FILTER (WHERE state IN ('available','scheduled','running','retryable')), 'subsec') * 1000000 AS INTEGER)
FROM river_job
WHERE queue = 'catalog_macro'`, startedAt.UTC(), endedAt.UTC()).Scan(
		&snapshot.Available,
		&snapshot.Scheduled,
		&snapshot.Running,
		&snapshot.Retryable,
		&snapshot.Remaining,
		&snapshot.Completed,
		&snapshot.CompletedInterval,
		&averageLatency,
		&averageRuntime,
		&oldestRemaining,
	)
	if err != nil {
		return MacroQueue{}, fmt.Errorf("read macro queue diagnostics: %w", err)
	}
	interval := endedAt.Sub(startedAt)
	if interval > 0 {
		snapshot.CompletedPerSecond = float64(snapshot.CompletedInterval) / interval.Seconds()
	}
	if averageLatency.Valid && averageLatency.Float64 > 0 {
		snapshot.AverageLatency = time.Duration(averageLatency.Float64)
	}
	if averageRuntime.Valid && averageRuntime.Float64 > 0 {
		snapshot.AverageRuntime = time.Duration(averageRuntime.Float64)
	}
	if oldestRemaining.Valid {
		snapshot.OldestRemainingAge = endedAt.Sub(time.UnixMicro(oldestRemaining.Int64))
		if snapshot.OldestRemainingAge < 0 {
			snapshot.OldestRemainingAge = 0
		}
	}
	return snapshot, nil
}
