package queue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/riverqueue/river"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/storage/assetsidecar"
	"server/internal/work/jobs"
	"server/internal/work/pipeline"
	"server/internal/work/qos"
)

type derivedWork struct {
	args river.JobArgs
	qos  qos.Class
}

// Scheduler derives disposable River work directly from Catalog state. A
// missing or rebuilt QueueDB only removes delivery rows; the next pass derives
// the same work again from desired/applied state. A pass runs after each wake,
// when deferred work falls due, and at least once per interval.
type Scheduler struct {
	reader    *catalogtx.Reader
	writer    *catalogtx.Writer
	queries   *repo.Queries
	client    *river.Client[*sql.Tx]
	batchSize int
	interval  time.Duration
	wake      <-chan struct{}
}

// NewScheduler builds the scheduler; queries are the catalog's reader-side
// queries.
func NewScheduler(reader *catalogtx.Reader, writer *catalogtx.Writer, queries *repo.Queries, client *river.Client[*sql.Tx], wake <-chan struct{}, batchSize int, interval time.Duration) (*Scheduler, error) {
	if reader == nil || writer == nil || queries == nil || client == nil || wake == nil || batchSize < 1 || interval <= 0 {
		return nil, errors.New("catalog scheduler requires catalog capabilities, River client, and positive bounds")
	}
	return &Scheduler{reader: reader, writer: writer, queries: queries, client: client, wake: wake, batchSize: batchSize, interval: interval}, nil
}

func (s *Scheduler) Run(ctx context.Context) error {
	if s == nil || s.reader == nil || s.writer == nil || s.client == nil {
		return errors.New("catalog scheduler is not configured")
	}
	if ctx == nil {
		return errors.New("catalog scheduler context is nil")
	}
	timer := time.NewTimer(s.interval)
	defer timer.Stop()
	for {
		if _, err := s.ScheduleOnce(ctx); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			// Catalog remains authoritative after a transient QueueDB or catalog
			// error. The next bounded pass retries derivation.
		}
		// A commit wakes the next pass, but nothing commits when deferred
		// work falls due, so the pass runs at that time or after the
		// interval, whichever comes first.
		timer.Reset(s.nextPassDelay(ctx))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
		case <-s.wake:
		}
	}
}

// nextPassDelay is how long the next pass may wait: the interval, or less
// when deferred work derive skipped (a queued scan's not_before, an asset
// stage's or an asset sidecar's retry_after) falls due sooner. A failed read
// keeps the interval.
func (s *Scheduler) nextPassDelay(ctx context.Context) time.Duration {
	now := time.Now().UTC()
	due, err := s.queries.GetEarliestDeferredWorkDue(ctx, dbtypes.NewTimestamp(now))
	if err != nil {
		return s.interval
	}
	delay := s.interval
	for _, at := range []int64{due.ScanDue, due.RetryDue, due.SidecarDue} {
		if at > 0 {
			delay = min(delay, max(time.UnixMicro(at).Sub(now), 0))
		}
	}
	return delay
}

func (s *Scheduler) ScheduleOnce(ctx context.Context) (int, error) {
	if s == nil || s.reader == nil || s.writer == nil || s.client == nil {
		return 0, errors.New("catalog scheduler is not configured")
	}
	if ctx == nil {
		return 0, errors.New("catalog scheduling context is nil")
	}
	if err := s.ensureOCRState(ctx); err != nil {
		return 0, err
	}
	work, err := s.derive(ctx)
	if err != nil {
		return 0, err
	}
	inserted := 0
	for start := 0; start < len(work); start += s.batchSize {
		end := start + s.batchSize
		if end > len(work) {
			end = len(work)
		}
		params := make([]river.InsertManyParams, 0, end-start)
		for _, item := range work[start:end] {
			priority, err := item.qos.Priority()
			if err != nil {
				return inserted, err
			}
			params = append(params, river.InsertManyParams{Args: item.args, InsertOpts: &river.InsertOpts{Priority: priority}})
		}
		results, err := s.client.InsertMany(ctx, params)
		if err != nil {
			return inserted, fmt.Errorf("insert derived catalog work: %w", err)
		}
		for _, result := range results {
			if result != nil && !result.UniqueSkippedAsDuplicate {
				inserted++
			}
		}
	}
	return inserted, nil
}

// ensureOCRState starts a new OCR index pass whenever the outbox holds rows
// and the last pass has completed. The pass number is the pipeline state's own
// counter, never an outbox revision: those count per Asset (every Asset's
// first save is revision 1), so they cannot say whether a pass has seen a row.
// A pass still running (applied < version) is left alone, so its batches stay
// current, and rows added after its last read start the next pass once it
// completes. A version bump makes any older in-flight apply stale before it
// acknowledges a row, and the rows stay queued for the new pass.
func (s *Scheduler) ensureOCRState(ctx context.Context) error {
	return s.writer.Transact(ctx, catalogtx.OperationCatalogWorkStateRepair, nil, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO ocr_projection_pipeline_state(scope,source_revision,projection_version,applied_revision,updated_at)
 SELECT 'all',1,1,0,? WHERE EXISTS(SELECT 1 FROM ocr_index_outbox)
 ON CONFLICT(scope) DO UPDATE SET source_revision=ocr_projection_pipeline_state.projection_version+1,projection_version=ocr_projection_pipeline_state.projection_version+1,updated_at=excluded.updated_at
 WHERE ocr_projection_pipeline_state.applied_revision>=ocr_projection_pipeline_state.projection_version`, time.Now().UTC().UnixMicro())
		return err
	})
}

func (s *Scheduler) derive(ctx context.Context) ([]derivedWork, error) {
	db := s.reader.Statements()
	work := make([]derivedWork, 0, s.batchSize)

	ingestRows, err := db.QueryContext(ctx, `SELECT receipt_id,subject_id FROM catalog_operation_receipts WHERE kind='ingest' AND state='pending' ORDER BY updated_at,receipt_id LIMIT ?`, s.batchSize)
	if err != nil {
		return nil, err
	}
	for ingestRows.Next() {
		var receiptRaw, commitRaw string
		if err := ingestRows.Scan(&receiptRaw, &commitRaw); err != nil {
			_ = ingestRows.Close()
			return nil, err
		}
		receiptID, err := uuid.Parse(receiptRaw)
		if err != nil {
			_ = ingestRows.Close()
			return nil, err
		}
		commitID, err := uuid.Parse(commitRaw)
		if err != nil {
			_ = ingestRows.Close()
			return nil, err
		}
		work = append(work, derivedWork{args: jobs.IngestAssetArgs{CommitID: commitID, ReceiptID: receiptID}, qos: qos.Interactive})
	}
	if err := ingestRows.Err(); err != nil {
		_ = ingestRows.Close()
		return nil, err
	}
	if err := ingestRows.Close(); err != nil {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	// An asset joins the wall once its first analyze lands, so first analyzes
	// are derived ahead of every other stage: inserted first, they run first
	// within their QoS class, and a large upload arrives at the pace of
	// metadata reads instead of behind thumbnails and enrichment.
	assetRows, err := db.QueryContext(ctx, `SELECT asset_id,source_content_id,stage,pipeline_version,desired_version,priority FROM asset_pipeline_state s WHERE desired_version>applied_version AND terminal_error IS NULL
 AND EXISTS(SELECT 1 FROM assets a WHERE a.asset_id=s.asset_id AND a.content_id=s.source_content_id AND a.lifecycle_state = 'active')
 AND NOT EXISTS(SELECT 1 FROM asset_pipeline_failures f WHERE f.asset_id=s.asset_id AND f.stage=s.stage AND f.source_content_id=s.source_content_id AND f.pipeline_version=s.pipeline_version AND f.desired_version=s.desired_version AND f.retry_after>?)
 ORDER BY (stage='analyze' AND applied_version=0) DESC,updated_at,asset_id,stage LIMIT ?`, time.Now().UTC().UnixMicro(), s.batchSize-len(work))
	if err != nil {
		return nil, err
	}
	for assetRows.Next() {
		var assetRaw, fenceRaw, stageRaw, version string
		var desired uint64
		var priority int
		if err := assetRows.Scan(&assetRaw, &fenceRaw, &stageRaw, &version, &desired, &priority); err != nil {
			_ = assetRows.Close()
			return nil, err
		}
		assetID, err := uuid.Parse(assetRaw)
		if err != nil {
			_ = assetRows.Close()
			return nil, err
		}
		fence, err := uuid.Parse(fenceRaw)
		if err != nil {
			_ = assetRows.Close()
			return nil, err
		}
		ready, err := pipeline.AssetStageReady(ctx, db, assetID, fence, pipeline.Stage(stageRaw), desired, version)
		if err != nil {
			_ = assetRows.Close()
			return nil, err
		}
		if !ready {
			continue
		}
		assetArgs, err := assetJobArgs(assetID, fence, desired, version, pipeline.Stage(stageRaw))
		if err != nil {
			_ = assetRows.Close()
			return nil, err
		}
		qos, err := qos.FromPriority(priority)
		if err != nil {
			_ = assetRows.Close()
			return nil, err
		}
		work = append(work, derivedWork{args: assetArgs, qos: qos})
	}
	if err := assetRows.Err(); err != nil {
		_ = assetRows.Close()
		return nil, err
	}
	if err := assetRows.Close(); err != nil {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	// A repository has scan work while it has a running scan, a due queued
	// scan, or entries waiting for a hash (the scan index is the authority).
	repositoryRows, err := db.QueryContext(ctx, `
		SELECT repository.repo_id,
		       COALESCE((SELECT scan.trigger FROM repository_scans scan
		                 WHERE scan.repository_id = repository.repo_id
		                   AND scan.status IN ('queued','walking','sweeping')
		                 ORDER BY scan.created_at LIMIT 1), 'periodic')
		FROM repositories repository
		WHERE EXISTS (SELECT 1 FROM repository_scans scan
		              WHERE scan.repository_id = repository.repo_id
		                AND (scan.status IN ('walking','sweeping')
		                     OR (scan.status = 'queued' AND (scan.not_before IS NULL OR scan.not_before <= ?))))
		   OR (repository.reachability = 'active' AND EXISTS (
		              SELECT 1 FROM repository_entries entry
		              WHERE entry.repository_id = repository.repo_id AND entry.state = 'pending_hash'))
		ORDER BY repository.repo_id
		LIMIT ?`, time.Now().UTC().UnixMicro(), s.batchSize-len(work))
	if err != nil {
		return nil, err
	}
	for repositoryRows.Next() {
		var repositoryRaw, trigger string
		if err := repositoryRows.Scan(&repositoryRaw, &trigger); err != nil {
			_ = repositoryRows.Close()
			return nil, err
		}
		repositoryID, err := uuid.Parse(repositoryRaw)
		if err != nil {
			_ = repositoryRows.Close()
			return nil, err
		}
		class := qos.Background
		if trigger == "manual" {
			class = qos.Interactive
		}
		work = append(work, derivedWork{args: jobs.ScanRepositoryBatchArgs{RepositoryID: repositoryID}, qos: class})
	}
	if err := repositoryRows.Err(); err != nil {
		_ = repositoryRows.Close()
		return nil, err
	}
	if err := repositoryRows.Close(); err != nil {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	var eventRows *sql.Rows
	eventRows, err = db.QueryContext(ctx, `SELECT owner_id,source_revision,projection_version,cursor,priority FROM event_projection_pipeline_state WHERE source_revision>applied_revision AND terminal_error IS NULL ORDER BY updated_at,owner_id LIMIT ?`, s.batchSize-len(work))
	if err != nil {
		return nil, err
	}
	for eventRows.Next() {
		var owner int32
		var source, version uint64
		var cursor sql.NullString
		var priority int
		if err := eventRows.Scan(&owner, &source, &version, &cursor, &priority); err != nil {
			_ = eventRows.Close()
			return nil, err
		}
		qos, err := qos.FromPriority(priority)
		if err != nil {
			_ = eventRows.Close()
			return nil, err
		}
		work = append(work, derivedWork{args: jobs.RebuildProjectionBatchArgs{ProjectionKind: "event", Scope: strconv.FormatInt(int64(owner), 10), SourceRevision: source, ProjectionVersion: version, Cursor: cursor.String}, qos: qos})
	}
	if err := eventRows.Err(); err != nil {
		_ = eventRows.Close()
		return nil, err
	}
	if err := eventRows.Close(); err != nil {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	locationRows, err := db.QueryContext(ctx, `SELECT repository_id,owner_id,source_revision FROM location_projection_state WHERE source_revision>published_revision AND terminal_error IS NULL ORDER BY updated_at,repository_id,owner_id LIMIT ?`, s.batchSize-len(work))
	if err != nil {
		return nil, err
	}
	for locationRows.Next() {
		var repositoryRaw string
		var owner int32
		var revision uint64
		if err := locationRows.Scan(&repositoryRaw, &owner, &revision); err != nil {
			_ = locationRows.Close()
			return nil, err
		}
		work = append(work, derivedWork{args: jobs.RebuildProjectionBatchArgs{ProjectionKind: "location", Scope: repositoryRaw + ":" + strconv.FormatInt(int64(owner), 10), SourceRevision: revision, ProjectionVersion: revision}, qos: qos.Background})
	}
	if err := locationRows.Err(); err != nil {
		_ = locationRows.Close()
		return nil, err
	}
	if err := locationRows.Close(); err != nil {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	var resolutionSource, resolutionVersion uint64
	if err := db.QueryRowContext(ctx, `SELECT source_revision,projection_version FROM location_resolution_pipeline_state WHERE scope='all' AND projection_version>applied_revision AND terminal_error IS NULL`).Scan(&resolutionSource, &resolutionVersion); err == nil {
		work = append(work, derivedWork{args: jobs.RebuildProjectionBatchArgs{ProjectionKind: "location_resolution", Scope: "all", SourceRevision: resolutionSource, ProjectionVersion: resolutionVersion}, qos: qos.Background})
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	var ocrSource, ocrVersion uint64
	if err := db.QueryRowContext(ctx, `SELECT source_revision,projection_version FROM ocr_projection_pipeline_state WHERE scope='all' AND projection_version>applied_revision AND terminal_error IS NULL`).Scan(&ocrSource, &ocrVersion); err == nil {
		work = append(work, derivedWork{args: jobs.RebuildProjectionBatchArgs{ProjectionKind: "ocr", Scope: "all", SourceRevision: ocrSource, ProjectionVersion: ocrVersion}, qos: qos.Background})
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	// One delivery drains every due asset sidecar; the per-Asset outbox
	// revisions are the fences, so the arguments only name the drain.
	sidecarsDue, err := assetsidecar.Due(ctx, s.queries, time.Now().UTC())
	if err != nil {
		return nil, err
	}
	if sidecarsDue {
		work = append(work, derivedWork{args: jobs.RebuildProjectionBatchArgs{ProjectionKind: "asset_sidecar", Scope: "all", SourceRevision: 1, ProjectionVersion: 1}, qos: qos.Background})
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	reindexRows, err := db.QueryContext(ctx, `SELECT r.receipt_id,q.requested_revision,q.cursor,q.priority FROM catalog_operation_receipts r JOIN asset_reindex_requests q USING(receipt_id) WHERE r.state='pending' AND q.requested_revision>q.applied_revision ORDER BY r.updated_at,r.receipt_id LIMIT ?`, s.batchSize-len(work))
	if err != nil {
		return nil, err
	}
	for reindexRows.Next() {
		var receiptRaw string
		var revision uint64
		var cursor sql.NullString
		var priority int
		if err := reindexRows.Scan(&receiptRaw, &revision, &cursor, &priority); err != nil {
			_ = reindexRows.Close()
			return nil, err
		}
		receiptID, err := uuid.Parse(receiptRaw)
		if err != nil {
			_ = reindexRows.Close()
			return nil, err
		}
		qos, err := qos.FromPriority(priority)
		if err != nil {
			_ = reindexRows.Close()
			return nil, err
		}
		work = append(work, derivedWork{args: jobs.RebuildProjectionBatchArgs{ProjectionKind: "asset_reindex", Scope: receiptID.String(), SourceRevision: revision, ProjectionVersion: revision, Cursor: cursor.String}, qos: qos})
	}
	if err := reindexRows.Err(); err != nil {
		_ = reindexRows.Close()
		return nil, err
	}
	if err := reindexRows.Close(); err != nil {
		return nil, err
	}
	if len(work) >= s.batchSize {
		return work, nil
	}

	backupRows, err := db.QueryContext(ctx, `SELECT r.receipt_id,b.force,b.priority FROM catalog_operation_receipts r JOIN catalog_backup_requests b USING(receipt_id) WHERE r.kind='backup' AND r.state='pending' ORDER BY r.updated_at,r.receipt_id LIMIT ?`, s.batchSize-len(work))
	if err != nil {
		return nil, err
	}
	for backupRows.Next() {
		var receiptRaw string
		var force bool
		var priority int
		if err := backupRows.Scan(&receiptRaw, &force, &priority); err != nil {
			_ = backupRows.Close()
			return nil, err
		}
		receiptID, err := uuid.Parse(receiptRaw)
		if err != nil {
			_ = backupRows.Close()
			return nil, err
		}
		qos, err := qos.FromPriority(priority)
		if err != nil {
			_ = backupRows.Close()
			return nil, err
		}
		work = append(work, derivedWork{args: jobs.BackupCatalogArgs{RequestID: receiptID, Force: force}, qos: qos})
	}
	if err := backupRows.Err(); err != nil {
		_ = backupRows.Close()
		return nil, err
	}
	if err := backupRows.Close(); err != nil {
		return nil, err
	}
	return work, nil
}

func assetJobArgs(assetID, sourceFence uuid.UUID, desired uint64, version string, stage pipeline.Stage) (river.JobArgs, error) {
	switch stage {
	case pipeline.StageAnalyze:
		return jobs.AnalyzeAssetArgs{AssetID: assetID, SourceFence: sourceFence, DesiredVersion: desired, PipelineVersion: version}, nil
	case pipeline.StageDerivatives:
		return jobs.GenerateAssetDerivativesArgs{AssetID: assetID, SourceFence: sourceFence, DesiredVersion: desired, PipelineVersion: version}, nil
	case pipeline.StageTranscode:
		return jobs.TranscodeMediaArgs{AssetID: assetID, SourceFence: sourceFence, DesiredVersion: desired, PipelineVersion: version}, nil
	case pipeline.StageEnrich:
		return jobs.EnrichAssetArgs{AssetID: assetID, SourceFence: sourceFence, DesiredVersion: desired, PipelineVersion: version}, nil
	default:
		return nil, fmt.Errorf("unsupported Catalog asset stage %q", stage)
	}
}

// BackupScheduler owns the periodic creation of a Catalog backup receipt.
// The Scheduler above then derives its disposable River work from that row.
type BackupScheduler struct {
	writer   *catalogtx.Writer
	interval time.Duration
}

func NewBackupScheduler(writer *catalogtx.Writer, interval time.Duration) (*BackupScheduler, error) {
	if writer == nil || interval <= 0 {
		return nil, errors.New("backup scheduler requires a catalog writer and positive interval")
	}
	return &BackupScheduler{writer: writer, interval: interval}, nil
}

func (s *BackupScheduler) Request(ctx context.Context, force bool) (uuid.UUID, error) {
	if s == nil || s.writer == nil {
		return uuid.Nil, errors.New("backup scheduler is not configured")
	}
	if ctx == nil {
		return uuid.Nil, errors.New("backup scheduler context is nil")
	}
	receiptID := uuid.New()
	err := s.writer.Transact(ctx, catalogtx.OperationBackupRequest, nil, func(tx *sql.Tx) error {
		return pipeline.RequestBackupWithQoSTx(ctx, tx, receiptID, force, qos.Maintenance)
	})
	return receiptID, err
}

func (s *BackupScheduler) Run(ctx context.Context) error {
	if s == nil || s.writer == nil {
		return errors.New("backup scheduler is not configured")
	}
	if ctx == nil {
		return errors.New("backup scheduler context is nil")
	}
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		if _, err := s.Request(ctx, false); err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}
