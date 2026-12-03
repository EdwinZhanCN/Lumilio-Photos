package scan

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
)

// Receipt acknowledges a scan request: a new queued scan, or the queued scan
// the request joined.
type Receipt struct {
	ScanID       uuid.UUID
	RepositoryID uuid.UUID
	Trigger      string
	Status       string
	Inserted     bool
	Coalesced    bool
}

// Run is one repository scan (a verification) as the catalog records it.
// StartedAt and FinishedAt are nil until the scan starts and ends.
type Run struct {
	ScanID                uuid.UUID
	RepositoryID          uuid.UUID
	Trigger               string
	ScopePath             string
	Status                string
	RequestedBy           *string
	Seen                  int64
	NewEntries            int64
	Changed               int64
	Hashed                int64
	BytesHashed           int64
	Missing               int64
	Restored              int64
	Moved                 int64
	Deferred              int64
	Errors                int64
	CancellationRequested bool
	CreatedAt             time.Time
	StartedAt             *time.Time
	FinishedAt            *time.Time
}

func toRun(row repo.RepositoryScan) Run {
	return Run{
		ScanID: row.ScanID, RepositoryID: row.RepositoryID, Trigger: row.Trigger, ScopePath: row.ScopePath,
		Status: row.Status, RequestedBy: row.RequestedBy,
		Seen: row.Seen, NewEntries: row.NewEntries, Changed: row.Changed, Hashed: row.Hashed,
		BytesHashed: row.BytesHashed, Missing: row.Missing, Restored: row.Restored, Moved: row.Moved,
		Deferred: row.Deferred, Errors: row.Errors, CancellationRequested: row.CancellationRequested != 0,
		CreatedAt: row.CreatedAt.Time, StartedAt: timePointer(row.StartedAt), FinishedAt: timePointer(row.FinishedAt),
	}
}

// timePointer is nil for a NULL timestamp.
func timePointer(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

// RequestScan queues a full scan of a repository and returns its receipt.
func (s *Scanner) RequestScan(ctx context.Context, repositoryID, trigger, requestedBy string) (Receipt, error) {
	id, err := uuid.Parse(repositoryID)
	if err != nil {
		return Receipt{}, err
	}
	if _, err := s.reader.GetRepository(ctx, id); err != nil {
		return Receipt{}, err
	}
	queued, coalesced, err := s.Request(ctx, id, trigger, "", requestedBy, time.Time{})
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{
		ScanID: queued.ScanID, RepositoryID: id, Trigger: queued.Trigger, Status: queued.Status,
		Inserted: !coalesced, Coalesced: coalesced,
	}, nil
}

// RequestAllPeriodic queues a periodic full scan of every repository.
func (s *Scanner) RequestAllPeriodic(ctx context.Context) error {
	repositories, err := s.reader.ListRepositories(ctx)
	if err != nil {
		return err
	}
	var errs error
	for _, repository := range repositories {
		if _, _, err := s.Request(ctx, repository.RepoID, TriggerPeriodic, "", "", time.Time{}); err != nil {
			errs = errors.Join(errs, err)
		}
	}
	return errs
}

func (s *Scanner) GetScan(ctx context.Context, repositoryID, scanID string) (Run, error) {
	repositoryUUID, scanUUID, err := parseScanIDs(repositoryID, scanID)
	if err != nil {
		return Run{}, err
	}
	scan, err := s.reader.GetRepositoryScan(ctx, scanUUID)
	if err == nil && scan.RepositoryID != repositoryUUID {
		return Run{}, sql.ErrNoRows
	}
	return toRun(scan), err
}

func (s *Scanner) GetLatestScan(ctx context.Context, repositoryID string) (Run, error) {
	id, err := uuid.Parse(repositoryID)
	if err != nil {
		return Run{}, err
	}
	scan, err := s.reader.GetLatestRepositoryScan(ctx, id)
	return toRun(scan), err
}

func (s *Scanner) ListScans(ctx context.Context, repositoryID string, limit, offset int32) ([]Run, error) {
	id, err := uuid.Parse(repositoryID)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	scans, err := s.reader.ListRepositoryScans(ctx, repo.ListRepositoryScansParams{
		RepositoryID: id, Limit: int64(limit), Offset: int64(max(offset, 0)),
	})
	if scans == nil {
		return nil, err
	}
	runs := make([]Run, len(scans))
	for i, scan := range scans {
		runs[i] = toRun(scan)
	}
	return runs, err
}

// CancelScan asks a scan to stop at its next turn; a queued scan ends at
// once. Entries the scan already committed stay, and a cancelled scan marks
// nothing further missing.
func (s *Scanner) CancelScan(ctx context.Context, repositoryID, scanID string) (Run, error) {
	repositoryUUID, scanUUID, err := parseScanIDs(repositoryID, scanID)
	if err != nil {
		return Run{}, err
	}
	var scan repo.RepositoryScan
	err = s.writer.WithTx(ctx, catalogtx.OperationRepositoryScanFinish, func(_ *sql.Tx, queries *repo.Queries) error {
		now := dbtypes.NewTimestamp(s.config.Now())
		var err error
		scan, err = queries.RequestRepositoryScanCancellation(ctx, repo.RequestRepositoryScanCancellationParams{
			UpdatedAt: now, ScanID: scanUUID, RepositoryID: repositoryUUID,
		})
		if err != nil || scan.Status != StatusQueued {
			return err
		}
		if _, err := queries.FinishRepositoryScan(ctx, repo.FinishRepositoryScanParams{
			Status: StatusCancelled, FinishedAt: now, ScanID: scanUUID,
		}); err != nil {
			return err
		}
		scan, err = queries.GetRepositoryScan(ctx, scanUUID)
		return err
	})
	return toRun(scan), err
}

func parseScanIDs(repositoryID, scanID string) (uuid.UUID, uuid.UUID, error) {
	repositoryUUID, err := uuid.Parse(repositoryID)
	if err != nil {
		return uuid.Nil, uuid.Nil, err
	}
	scanUUID, err := uuid.Parse(scanID)
	return repositoryUUID, scanUUID, err
}
