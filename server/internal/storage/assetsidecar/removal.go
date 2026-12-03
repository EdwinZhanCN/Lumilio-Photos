package assetsidecar

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/layout"
)

// removeSidecars runs the removals of one pass: the sidecars the catalog
// queued in asset_sidecar_removals when it deleted a bound entry or rebound
// one to an Asset it never queued. A sidecar another entry holds now, or
// whose entry has been published to again, is that entry's: the removal is
// dropped and the file stays. Which paths are held is read
// before any handle opens; then each Repository's handle is held only for
// its removals. A busy or failing Repository defers its removals.
func (d *Drainer) removeSidecars(ctx context.Context, limit int, repositories map[uuid.UUID]storage.Repository) ([]Removal, bool, error) {
	rows, err := d.queries.ListDueAssetSidecarRemovals(ctx, repo.ListDueAssetSidecarRemovalsParams{Now: time.Now().UnixMicro(), RowLimit: int64(limit) + 1})
	if err != nil {
		return nil, false, fmt.Errorf("list queued asset sidecar removals: %w", err)
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	var done []Removal
	pending := map[uuid.UUID][]Removal{}
	var order []uuid.UUID
	for _, row := range rows {
		removal := Removal{RepositoryID: row.RepositoryID, Path: row.Path, UpdatedAt: row.UpdatedAt}
		if row.Superseded != 0 {
			done = append(done, removal)
			continue
		}
		repository, err := d.repository(ctx, row.RepositoryID, repositories)
		if err != nil {
			return nil, false, err
		}
		holders, err := d.holders(ctx, repository, row.Path, row.EntryID.UUID)
		if err != nil {
			return nil, false, err
		}
		if holders.Held != 0 {
			done = append(done, removal)
			continue
		}
		if _, seen := pending[row.RepositoryID]; !seen {
			order = append(order, row.RepositoryID)
		}
		pending[row.RepositoryID] = append(pending[row.RepositoryID], removal)
	}
	for _, repositoryID := range order {
		removed, err := d.removeInRepository(ctx, repositories[repositoryID], pending[repositoryID])
		if err != nil {
			return nil, false, err
		}
		done = append(done, removed...)
	}
	return done, more, nil
}

// removeInRepository removes the sidecars of one Repository through one
// handle, closed before it returns.
func (d *Drainer) removeInRepository(ctx context.Context, repository storage.Repository, removals []Removal) ([]Removal, error) {
	files, err := d.files.OpenContext(ctx, repository)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, ctxErr
		}
		retry := FailureRetry
		if errors.Is(err, storage.ErrRepositoryBusy) {
			retry = BusyRetry
		}
		d.logger.Info("asset sidecar removals wait for their repository",
			zap.String("repository_id", repository.RepoID.String()), zap.Duration("retry_after", retry), zap.Error(err))
		for index := range removals {
			removals[index].RetryAfter = retry
		}
		return removals, nil
	}
	defer files.Close()
	for index, removal := range removals {
		// A path that is no media path has no sidecar to remove.
		entry, err := layout.ParseMedia(removal.Path)
		if err != nil {
			continue
		}
		if _, err := Delete(files, entry); err != nil {
			d.logger.Warn("asset sidecar not removed",
				zap.String("repository_id", repository.RepoID.String()), zap.String("path", removal.Path), zap.Error(err))
			removals[index].RetryAfter = FailureRetry
		}
	}
	return removals, nil
}

// repository reads a Repository row once per pass.
func (d *Drainer) repository(ctx context.Context, id uuid.UUID, repositories map[uuid.UUID]storage.Repository) (storage.Repository, error) {
	if repository, ok := repositories[id]; ok {
		return repository, nil
	}
	repository, err := storage.ReadRepository(ctx, d.queries, id)
	if err != nil {
		return storage.Repository{}, fmt.Errorf("read repository %s: %w", id, err)
	}
	repositories[id] = repository
	return repository, nil
}

// holders reports which file entries other than except hold path in the
// Repository, compared by the keys of the Repository's volume rule
// (GetAssetSidecarPathHolders). A path the rule cannot key counts as held,
// so the sidecar there stays.
func (d *Drainer) holders(ctx context.Context, repository storage.Repository, path string, except uuid.UUID) (repo.GetAssetSidecarPathHoldersRow, error) {
	unkeyed := repo.GetAssetSidecarPathHoldersRow{Occupied: 1, Held: 1}
	rule := storage.RepositoryVolumeRule(repository)
	key, err := rule.PathKey(path)
	if err != nil {
		return unkeyed, nil
	}
	parent := ""
	if index := strings.LastIndexByte(path, '/'); index >= 0 {
		if parent, err = rule.PathKey(path[:index]); err != nil {
			return unkeyed, nil
		}
	}
	exceptID := ""
	if except != uuid.Nil {
		exceptID = except.String()
	}
	holders, err := d.queries.GetAssetSidecarPathHolders(ctx, repo.GetAssetSidecarPathHoldersParams{
		RepositoryID: repository.RepoID, ParentKey: parent, PathKey: key, ExceptEntryID: exceptID,
	})
	if err != nil {
		return holders, fmt.Errorf("read the entries at %s: %w", path, err)
	}
	return holders, nil
}

// acknowledgeRemovalsTx forgets the removals a pass finished and defers the
// ones whose Repository was busy or failed, in the coordinator's writer
// transaction.
func acknowledgeRemovalsTx(ctx context.Context, queries *repo.Queries, removals []Removal, now time.Time) error {
	for _, removal := range removals {
		if removal.RetryAfter > 0 {
			if err := queries.DeferAssetSidecarRemoval(ctx, repo.DeferAssetSidecarRemovalParams{
				RetryAfter: now.Add(removal.RetryAfter).UnixMicro(), RepositoryID: removal.RepositoryID, Path: removal.Path, UpdatedAt: removal.UpdatedAt,
			}); err != nil {
				return fmt.Errorf("defer the sidecar removal at %s: %w", removal.Path, err)
			}
			continue
		}
		if err := queries.CompleteAssetSidecarRemoval(ctx, repo.CompleteAssetSidecarRemovalParams{
			RepositoryID: removal.RepositoryID, Path: removal.Path, UpdatedAt: removal.UpdatedAt,
		}); err != nil {
			return fmt.Errorf("complete the sidecar removal at %s: %w", removal.Path, err)
		}
	}
	return nil
}
