package trash

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/internal/storage"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
	"server/internal/storage/scan"
	"server/internal/storage/storagestate"
)

// RebuildAll rebuilds the Trash of every reachable repository from its info
// sidecars; see Rebuild.
func (s *Service) RebuildAll(ctx context.Context) (int, error) {
	repositories, err := s.reader.ListRepositories(ctx)
	if err != nil {
		return 0, fmt.Errorf("list repositories for trash rebuild: %w", err)
	}
	total := 0
	var failures []error
	for _, repository := range repositories {
		if repository.Reachability != storagestate.RepositoryReachabilityActive {
			continue
		}
		adopted, err := s.Rebuild(ctx, repository.RepoID)
		total += adopted
		if err != nil {
			failures = append(failures, err)
		}
	}
	return total, errors.Join(failures...)
}

// Rebuild records every trashed file of a repository that the catalog does
// not know, from the info sidecars in its trash. The trash is
// self-describing, so a catalog rebuilt from disk, or a repository opened into
// a new catalog, lists the same Trash. Every adopted file is held: it never
// expires automatically until the user acts on it (AcceptRetention, Restore,
// or DeletePermanently). A sidecar in a format this build does not read is
// reported and left alone; a sidecar whose file is gone is ignored. The
// sidecars are read in one handle window; the adoption commits after it.
// A rebuild of the same repository already running makes this one a no-op.
func (s *Service) Rebuild(ctx context.Context, repositoryID uuid.UUID) (int, error) {
	release, err := s.claims.claim(rebuildKey(repositoryID))
	if err != nil {
		return 0, nil
	}
	defer release()
	// A move a crash interrupted has a sidecar before its catalog commit;
	// recovery owns it, so the rebuild waits until no journal is open.
	operations, err := s.reader.ListIncompleteLifecycleOperations(ctx)
	if err != nil {
		return 0, err
	}
	for _, operation := range operations {
		if operation.Kind == storage.LifecycleKindTrashAssets || operation.Kind == storage.LifecycleKindRestoreAssets {
			return 0, nil
		}
	}
	repository, err := s.reader.GetRepository(ctx, repositoryID)
	if err != nil {
		return 0, err
	}
	if repository.DefaultOwnerID == nil || *repository.DefaultOwnerID <= 0 {
		return 0, fmt.Errorf("repository %s has no owner for trashed files", repositoryID)
	}
	var records []scan.TrashRecord
	if err := s.withRepositories(ctx, []uuid.UUID{repositoryID}, func(opened repositories) error {
		records, err = s.readSidecars(ctx, opened[repositoryID], repositoryID)
		return err
	}); err != nil {
		return 0, err
	}
	adopted := 0
	for start := 0; start < len(records); start += purgeBatch {
		count, err := s.scanner.AdoptTrash(ctx, repositoryID, *repository.DefaultOwnerID, records[start:min(start+purgeBatch, len(records))])
		adopted += count
		if err != nil {
			return adopted, err
		}
	}
	return adopted, nil
}

// readSidecars lists the trash records a repository's sidecars describe. A
// record whose trash ID an in-flight Delete or Restore holds is that action's
// own, and is left to it; the claim is checked before the file, because the
// action removes a rolled-back file before it releases the claim.
func (s *Service) readSidecars(ctx context.Context, files *storage.RepositoryFS, repositoryID uuid.UUID) ([]scan.TrashRecord, error) {
	if exists, err := files.Exists(storage.TrashInfoDirectory()); err != nil || !exists {
		return nil, err
	}
	sidecars, err := files.ListPrivateFiles(ctx, storage.TrashInfoDirectory())
	if err != nil {
		return nil, fmt.Errorf("list trash sidecars: %w", err)
	}
	var records []scan.TrashRecord
	for _, file := range sidecars {
		if path.Dir(file.Path.String()) != storage.TrashInfoDirectory().String() || !strings.HasSuffix(file.Path.String(), ".json") {
			continue
		}
		data, err := files.ReadPrivateFile(file.Path)
		if err != nil {
			return nil, err
		}
		sidecar, err := ParseSidecar(data)
		if err != nil {
			s.logger.Warn("trash sidecar is not readable by this build; left as is",
				zap.String("repository_id", repositoryID.String()), zap.String("path", file.Path.String()), zap.Error(err))
			continue
		}
		trashID := uuid.MustParse(sidecar.TrashID)
		if s.claims.holds(trashKey(trashID)) {
			continue
		}
		trashed, err := storage.TrashFilePath(trashID, sidecar.Name())
		if err != nil {
			continue
		}
		if exists, err := files.Exists(trashed); err != nil || !exists {
			continue
		}
		// A sidecar the catalog does not know was written by a Delete this
		// catalog never saw: a Repository opened or copied into a new catalog,
		// or a catalog restored from before the Delete. The adopted file is
		// held out of automatic expiry until the user restores it, deletes it
		// permanently, or accepts ordinary retention.
		record := scan.TrashRecord{
			TrashID: trashID, OriginalPath: sidecar.OriginalPath, HashAlgorithm: sidecar.HashAlgorithm,
			ContentHash: sidecar.ContentHash, Size: sidecar.Size, MtimeNs: sidecar.MtimeNs, DeletedAt: sidecar.DeletedAt,
			Held: true,
		}
		// The trashed entry keeps its original path, and with it the asset
		// sidecar there, so the adopted Asset restores its facts in the same
		// handle window as the trash sidecars.
		if original, err := layout.ParseMedia(sidecar.OriginalPath); err == nil {
			record.Facts = scan.ReadSidecar(files, original, assetsidecar.Content{
				HashAlgorithm: sidecar.HashAlgorithm, ContentHash: sidecar.ContentHash, Size: sidecar.Size,
			}, s.logger)
		}
		records = append(records, record)
	}
	return records, nil
}
