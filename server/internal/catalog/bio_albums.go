package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"server/internal/catalog/catalogtx"
	"server/internal/catalog/repo"
)

// Species predictions exist only for photos in a bio album. These statements
// are constants here rather than sqlc queries because catalog/repo is at its
// package-size ceiling.

const queryIsAssetInBioAlbum = `SELECT EXISTS (
  SELECT 1
  FROM album_assets aa
  JOIN albums al ON al.album_id = aa.album_id
  WHERE aa.asset_id = ?1
    AND al.album_type = 'bio'
)`

// execDeleteSpeciesPredictionsLeavingBioAlbum clears the predictions of one
// album's assets that belong to no other bio album. It is scoped to that
// album's memberships, so it runs after the album leaves the bio type or
// before a bio album is deleted (its memberships cascade away with it).
const execDeleteSpeciesPredictionsLeavingBioAlbum = `DELETE FROM species_predictions
WHERE asset_id IN (
    SELECT aa.asset_id
    FROM album_assets aa
    WHERE aa.album_id = ?1
  )
  AND NOT EXISTS (
    SELECT 1
    FROM album_assets other
    JOIN albums al ON al.album_id = other.album_id
    WHERE other.asset_id = species_predictions.asset_id
      AND other.album_id <> ?1
      AND al.album_type = 'bio'
  )`

const execDeleteSpeciesPredictionsForAssetIfNotInBioAlbum = `DELETE FROM species_predictions
WHERE asset_id = ?1
  AND NOT EXISTS (
    SELECT 1
    FROM album_assets aa
    JOIN albums al ON al.album_id = aa.album_id
    WHERE aa.asset_id = species_predictions.asset_id
      AND al.album_type = 'bio'
  )`

// IsAssetInBioAlbum reports whether an asset currently belongs to at least one bio album.
func (d *DB) IsAssetInBioAlbum(ctx context.Context, assetID uuid.UUID) (bool, error) {
	if d == nil || d.Reader == nil {
		return false, errors.New("catalog reader is not configured")
	}
	var present int64
	if err := d.Reader.Statements().QueryRowContext(ctx, queryIsAssetInBioAlbum, assetID).Scan(&present); err != nil {
		return false, fmt.Errorf("check bio album membership: %w", err)
	}
	return present != 0, nil
}

// UpdateAlbumWithBioCleanup updates an album and, when it leaves the bio type,
// removes the species predictions of its assets that are in no other bio album.
func UpdateAlbumWithBioCleanup(
	ctx context.Context,
	writer *catalogtx.Writer,
	queries *repo.Queries,
	params repo.UpdateAlbumParams,
	demotedFromBio bool,
) (repo.Album, error) {
	if writer == nil {
		if demotedFromBio {
			return repo.Album{}, errors.New("catalog writer is not configured")
		}
		return queries.UpdateAlbum(ctx, params)
	}
	var updated repo.Album
	err := writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) error {
		var txErr error
		updated, txErr = repo.New(tx).UpdateAlbum(ctx, params)
		if txErr != nil || !demotedFromBio {
			return txErr
		}
		_, txErr = tx.ExecContext(ctx, execDeleteSpeciesPredictionsLeavingBioAlbum, params.AlbumID)
		return txErr
	})
	return updated, err
}

// DeleteAlbumWithBioCleanup deletes an album and, when it was a bio album,
// first clears the species predictions of its assets that are in no other bio
// album.
func DeleteAlbumWithBioCleanup(
	ctx context.Context,
	writer *catalogtx.Writer,
	albumID int32,
	wasBio bool,
) error {
	if writer == nil {
		return errors.New("catalog writer is not configured")
	}
	return writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) error {
		if wasBio {
			if _, err := tx.ExecContext(ctx, execDeleteSpeciesPredictionsLeavingBioAlbum, albumID); err != nil {
				return err
			}
		}
		return repo.New(tx).DeleteAlbum(ctx, albumID)
	})
}

// RemoveAssetFromAlbumWithBioCleanup removes an asset from an album and clears
// its species predictions if it no longer belongs to any bio album.
func RemoveAssetFromAlbumWithBioCleanup(
	ctx context.Context,
	writer *catalogtx.Writer,
	queries *repo.Queries,
	params repo.RemoveAssetFromAlbumParams,
	wasBio bool,
) error {
	if writer == nil {
		if wasBio {
			return errors.New("catalog writer is not configured")
		}
		return queries.RemoveAssetFromAlbum(ctx, params)
	}
	return writer.Transact(ctx, catalogtx.OperationAlbumMutation, nil, func(tx *sql.Tx) error {
		if err := repo.New(tx).RemoveAssetFromAlbum(ctx, params); err != nil || !wasBio {
			return err
		}
		_, err := tx.ExecContext(ctx, execDeleteSpeciesPredictionsForAssetIfNotInBioAlbum, params.AssetID)
		return err
	})
}
