package species

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/google/uuid"

	"server/internal/catalog/repo"
)

// DeletePredictionsLeavingBioAlbumTx clears, inside a caller-owned catalog
// transaction, the predictions of an album's assets that belong to no other
// bio album. It reads the album's memberships, so it runs after the album
// leaves the bio type or before a bio album is deleted (its memberships
// cascade away with it).
func DeletePredictionsLeavingBioAlbumTx(ctx context.Context, tx *sql.Tx, albumID int32) error {
	if err := repo.New(tx).DeleteSpeciesPredictionsLeavingBioAlbum(ctx, albumID); err != nil {
		return fmt.Errorf("delete species predictions leaving bio album %d: %w", albumID, err)
	}
	return nil
}

// DeletePredictionsOutsideBioAlbumsTx clears, inside a caller-owned catalog
// transaction, an asset's predictions when it belongs to no bio album.
func DeletePredictionsOutsideBioAlbumsTx(ctx context.Context, tx *sql.Tx, assetID uuid.UUID) error {
	if err := repo.New(tx).DeleteSpeciesPredictionsOutsideBioAlbums(ctx, assetID); err != nil {
		return fmt.Errorf("delete species predictions outside bio albums: %w", err)
	}
	return nil
}
