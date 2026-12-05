package scan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"server/internal/catalog/repo"
	"server/internal/storage"
	"server/internal/storage/assetsidecar"
	"server/internal/storage/layout"
)

// Restore is what a hash commit did with the proven sidecar of the entry it
// bound.
type Restore string

const (
	// RestoreNone: the entry carried no proven sidecar.
	RestoreNone Restore = ""
	// RestoreApplied: the sidecar's facts became the Asset's.
	RestoreApplied Restore = "applied"
	// RestoreCatalogWins: the Asset's facts in the catalog stand, and the
	// Asset is queued so the next drain overwrites the sidecar.
	RestoreCatalogWins Restore = "catalog_wins"
)

// ReadSidecar reads the sidecar of a file entry for the content just proven
// for it, through a handle the caller holds for its disk work. Only a sidecar
// written for exactly that content is returned. A missing sidecar, one
// written for other bytes, one this build cannot read, and a read that fails
// all return nil, logged at debug: a sidecar never fails the scan.
func ReadSidecar(files *storage.RepositoryFS, entry layout.Path, content assetsidecar.Content, logger *zap.Logger) *assetsidecar.Record {
	record, err := assetsidecar.Read(files, entry, content)
	if err != nil {
		if logger != nil {
			logger.Debug("asset sidecar not applied", zap.String("path", entry.String()), zap.Error(err))
		}
		return nil
	}
	return &record
}

// readSidecarAt opens its own short handle for one sidecar read, for a
// caller that holds none; a Repository that cannot be opened restores
// nothing.
func (s *Scanner) readSidecarAt(ctx context.Context, repository storage.Repository, entry layout.Path, content assetsidecar.Content) *assetsidecar.Record {
	files, err := s.files.OpenContext(ctx, repository)
	if err != nil {
		s.config.Logger.Debug("asset sidecar not read", zap.String("repository_id", repository.RepoID.String()), zap.String("path", entry.String()), zap.Error(err))
		return nil
	}
	defer files.Close()
	return ReadSidecar(files, entry, content, s.config.Logger)
}

// logRestore records what a committed hash did with the entry's sidecar.
func (s *Scanner) logRestore(path string, assetID uuid.UUID, restore Restore) {
	if restore != RestoreNone {
		s.config.Logger.Debug("asset sidecar read", zap.String("path", path), zap.String("asset_id", assetID.String()), zap.String("outcome", string(restore)))
	}
}

// observedContent is the content identity a hashed file proves for its
// sidecar.
func observedContent(observation storage.FileObservation) assetsidecar.Content {
	return assetsidecar.Content{HashAlgorithm: assetsidecar.HashAlgorithm, ContentHash: *observation.ContentHash, Size: observation.Size}
}

// restoreFactsTx applies an entry's proven sidecar to the Asset the entry
// was just bound to, inside that binding's transaction. It reads nothing
// from disk: the record was read before the transaction began.
//
// The sidecar restores the facts only while the catalog holds none of its
// own for the Asset:
//   - an Asset never queued in asset_sidecar_outbox has never had a fact
//     changed in this catalog; with no facts, the sidecar's become its own;
//   - an Asset whose facts are still those a restore left (restored_revision
//     equals revision) takes a duplicate entry's sidecar whose updated_at is
//     newer, which replaces them: the newer change wins.
//
// Otherwise the catalog wins. The Asset is queued without changing its
// facts or their time, so the next drain overwrites this entry's sidecar
// unless the sidecar already carries the catalog's current time. A restore
// writes through the ordinary queries, so the triggers queue the Asset; its
// updated_at is then set to the sidecar's, so the first drain rewrites the
// same bytes.
func restoreFactsTx(ctx context.Context, queries *repo.Queries, assetID uuid.UUID, record assetsidecar.Record) (Restore, error) {
	gate, err := queries.GetAssetSidecarRestoreGate(ctx, assetID)
	if err != nil {
		return RestoreNone, fmt.Errorf("read the facts of asset %s: %w", assetID, err)
	}
	updatedAt := record.UpdatedAt.UTC().UnixMicro()
	replace := false
	switch {
	case gate.Revision == nil && gate.HasFacts == 0:
		if record.Facts.Empty() {
			return RestoreNone, nil
		}
	case gate.Revision == nil:
		// Facts no trigger saw: nothing to queue, and the catalog's stand.
		return RestoreCatalogWins, nil
	case gate.RestoredRevision != nil && *gate.RestoredRevision == *gate.Revision && updatedAt > gate.UpdatedAt.UnixMicro():
		replace = true
	default:
		if updatedAt != gate.UpdatedAt.UnixMicro() {
			if err := queries.RequeueAssetSidecar(ctx, assetID); err != nil {
				return RestoreNone, fmt.Errorf("queue the sidecars of asset %s: %w", assetID, err)
			}
		}
		return RestoreCatalogWins, nil
	}

	var rating *int64
	if record.Rating != nil {
		value := int64(*record.Rating)
		rating = &value
	}
	if err := queries.UpdateAssetRatingAndLike(ctx, repo.UpdateAssetRatingAndLikeParams{Rating: rating, Liked: record.Liked, AssetID: assetID}); err != nil {
		return RestoreNone, fmt.Errorf("restore rating and liked of asset %s: %w", assetID, err)
	}
	if replace {
		sources := `["user"]`
		if err := queries.RemoveAssetTagsBySources(ctx, repo.RemoveAssetTagsBySourcesParams{AssetID: assetID, Sources: &sources}); err != nil {
			return RestoreNone, fmt.Errorf("replace user tags of asset %s: %w", assetID, err)
		}
	}
	for _, name := range record.Tags {
		tag, err := queries.GetTagByName(ctx, name)
		if errors.Is(err, sql.ErrNoRows) {
			tag, err = queries.CreateTag(ctx, repo.CreateTagParams{TagName: name, IsAiGenerated: false})
		}
		if err != nil {
			return RestoreNone, fmt.Errorf("resolve tag %q: %w", name, err)
		}
		if err := queries.AddTagToAsset(ctx, repo.AddTagToAssetParams{AssetID: assetID, TagID: tag.TagID, Confidence: 1, Source: "user"}); err != nil {
			return RestoreNone, fmt.Errorf("restore tag %q on asset %s: %w", name, assetID, err)
		}
	}
	if err := queries.MarkAssetSidecarRestored(ctx, repo.MarkAssetSidecarRestoredParams{UpdatedAt: updatedAt, AssetID: assetID}); err != nil {
		return RestoreNone, fmt.Errorf("carry the sidecar time of asset %s: %w", assetID, err)
	}
	return RestoreApplied, nil
}
