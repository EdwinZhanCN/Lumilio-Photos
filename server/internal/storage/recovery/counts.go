package recovery

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// Counts are the catalog facts the administrator storage view shows next to
// a Repository's recovery inventory. Assets counts every non-deleted Asset
// with an active occurrence in it, whatever its processing state, so the
// column agrees with the removal-impact preview; the rest count its missing
// Assets and its trashed files, those held out of automatic expiry included.
type Counts struct {
	Assets         int64
	Missing        int64
	Trash          int64
	TrashBytes     int64
	TrashHeldCount int64
}

// Counts reads the storage view's counts of one Repository from the
// catalog's reader. It touches no file and needs no Repository handle.
func (s *Service) Counts(ctx context.Context, repositoryID uuid.UUID) (Counts, error) {
	assets, err := s.reader.CountActiveAssetsByRepository(ctx, repositoryID)
	if err != nil {
		return Counts{}, fmt.Errorf("count repository assets: %w", err)
	}
	lifecycle, err := s.reader.CountRepositoryLifecycle(ctx, repositoryID)
	if err != nil {
		return Counts{}, fmt.Errorf("count repository lifecycle: %w", err)
	}
	return Counts{
		Assets: assets, Missing: lifecycle.MissingCount, Trash: lifecycle.TrashCount,
		TrashBytes: lifecycle.TrashBytes, TrashHeldCount: lifecycle.TrashHeldCount,
	}, nil
}
