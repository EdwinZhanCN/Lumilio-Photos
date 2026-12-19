package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Assets is the writer of the user and extracted facts of an Asset that no
// machine decides: rating, like, description, dimensions. The row is
// inserted only by Bind, deleted only by Purge, its status written only by
// SetStatus, its extracted facts only by ApplyExtractedMetadata, and its
// lifecycle state only by the entry writes (asset-lifecycle L7: no direct
// write).
type Assets struct{}

// ByID reads an Asset in any lifecycle state; ErrNotFound when there is none.
func (Assets) ByID(q db.Query, aid id.ID) (Asset, error) {
	return oneAsset(assetByID(q, assetByIDParams{AssetID: aid.String()}))
}

func oneAsset(r assetRow, err error) (Asset, error) {
	if errors.Is(err, db.ErrNoRows) {
		return Asset{}, ErrNotFound
	}
	if err != nil {
		return Asset{}, err
	}
	return toAsset(r)
}

// ActiveByID reads an Asset that is active; ErrNotFound otherwise (legacy:
// GetAssetByID).
func (Assets) ActiveByID(q db.Query, aid id.ID) (Asset, error) {
	r, err := activeAssetByID(q, activeAssetByIDParams{AssetID: aid.String()})
	return oneAsset(assetRow(r), err)
}

// OwnerOf is the request path's one unscoped read of assets: the owner of an
// active Asset (anyState false; legacy GetAsset) or of an Asset in any
// lifecycle state (true; legacy GetAssetAny), and nothing else. ErrNotFound
// when there is none. A request reads the Asset's facts only with the scope
// asset.Authorize returns for this owner (DESIGN 6.3, amendment 445).
func (Assets) OwnerOf(aid id.ID, anyState bool) db.Read[owner.UserID] {
	return func(q db.Query) (owner.UserID, error) {
		sql := "SELECT owner_id FROM assets WHERE asset_id = ?1"
		if !anyState {
			sql += " AND lifecycle_state = 'active'"
		}
		var user int64
		if err := q.Row(sql, aid.String()).Scan(&user); err != nil {
			if errors.Is(err, db.ErrNoRows) {
				return 0, ErrNotFound
			}
			return 0, err
		}
		return owner.UserID(user), nil
	}
}

// ByOwnerContent reads the Asset an owner has for a content; ok is false when
// there is none (UNIQUE (owner_id, content_id)).
func (Assets) ByOwnerContent(q db.Query, user owner.UserID, content id.ID) (Asset, bool, error) {
	r, err := assetByOwnerContent(q, assetByOwnerContentParams{OwnerID: int64(user), ContentID: content.String()})
	if errors.Is(err, db.ErrNoRows) {
		return Asset{}, false, nil
	}
	a, err := oneAsset(assetRow(r), err)
	return a, err == nil, err
}

// ExifRaw reads the raw metadata document of an Asset, "" when none.
func (Assets) ExifRaw(q db.Query, aid id.ID) (string, error) {
	r, err := assetExifRaw(q, assetExifRawParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil || r.EXIFRaw == nil {
		return "", err
	}
	return *r.EXIFRaw, nil
}

// AuthorizedActive returns, of the given ids, those that are active Assets of
// the owner (legacy: GetAuthorizedAssetIDs), in the order given.
func (Assets) AuthorizedActive(q db.Query, user owner.UserID, ids []id.ID) ([]id.ID, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// sqlc:unsupported json_each the id list is a json_each table
	rows := q.Rows(`SELECT asset_id FROM assets
		WHERE asset_id IN (SELECT value FROM json_each(?1)) AND owner_id = ?2 AND lifecycle_state = 'active'`,
		db.IDsParam(ids), int64(user))
	defer func() { _ = rows.Close() }()
	have := map[string]bool{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		have[s] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []id.ID
	for _, i := range ids {
		if have[i.String()] {
			out = append(out, i)
		}
	}
	return out, nil
}

func touched(res db.Result, err error, what string) error {
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetRating writes the rating of an Asset; nil clears it.
func (Assets) SetRating(tx db.Tx, aid id.ID, rating *int64) error {
	if rating != nil && (*rating < 0 || *rating > 5) {
		return fmt.Errorf("%w: rating %d", ErrInvalid, *rating)
	}
	res, err := setAssetRating(tx, setAssetRatingParams{AssetID: aid.String(), Rating: rating})
	return touched(res, err, "set rating")
}

// SetLiked writes the like of an Asset.
func (Assets) SetLiked(tx db.Tx, aid id.ID, liked bool) error {
	res, err := setAssetLiked(tx, setAssetLikedParams{AssetID: aid.String(), Liked: boolInt(liked)})
	return touched(res, err, "set like")
}

// SetRatingAndLiked writes both in one statement.
func (Assets) SetRatingAndLiked(tx db.Tx, aid id.ID, rating *int64, liked bool) error {
	if rating != nil && (*rating < 0 || *rating > 5) {
		return fmt.Errorf("%w: rating %d", ErrInvalid, *rating)
	}
	res, err := setAssetRatingAndLiked(tx, setAssetRatingAndLikedParams{AssetID: aid.String(), Rating: rating, Liked: boolInt(liked)})
	return touched(res, err, "set rating and like")
}

// BulkSetLiked writes the like of every active Asset of the list (legacy:
// BulkUpdateAssetLiked); it returns how many rows it wrote.
func (Assets) BulkSetLiked(tx db.Tx, ids []id.ID, liked bool) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	// sqlc:unsupported json_each the id list is a json_each table
	res, err := tx.Exec(`UPDATE assets SET liked = ?2
		WHERE asset_id IN (SELECT value FROM json_each(?1)) AND lifecycle_state = 'active'`, db.IDsParam(ids), boolInt(liked))
	if err != nil {
		return 0, fmt.Errorf("bulk set like: %w", err)
	}
	return res.RowsAffected()
}

// SetDescription writes the user's description and marks it edited, so a
// re-extraction never overwrites it (legacy: UpdateAssetDescription).
func (Assets) SetDescription(tx db.Tx, aid id.ID, description string) error {
	res, err := setAssetDescription(tx, setAssetDescriptionParams{AssetID: aid.String(), Description: description})
	return touched(res, err, "set description")
}

// SetSpecificMetadata replaces the type-specific metadata document.
func (Assets) SetSpecificMetadata(tx db.Tx, aid id.ID, doc json.RawMessage) error {
	if !json.Valid(doc) {
		return fmt.Errorf("%w: specific metadata is not JSON", ErrInvalid)
	}
	meta := string(doc)
	res, err := setAssetSpecificMetadata(tx, setAssetSpecificMetadataParams{AssetID: aid.String(), SpecificMetadata: &meta})
	return touched(res, err, "set specific metadata")
}

// SetDuration writes the duration of an Asset in seconds.
func (Assets) SetDuration(tx db.Tx, aid id.ID, seconds float64) error {
	res, err := setAssetDuration(tx, setAssetDurationParams{AssetID: aid.String(), Duration: &seconds})
	return touched(res, err, "set duration")
}

// SetDimensions writes the pixel size of an Asset.
func (Assets) SetDimensions(tx db.Tx, aid id.ID, width, height int64) error {
	res, err := setAssetDimensions(tx, setAssetDimensionsParams{AssetID: aid.String(), Width: &width, Height: &height})
	return touched(res, err, "set dimensions")
}

// CopyUserMetadata gives target the rating, like and, when the user edited it,
// the description of source: the new Asset of a re-hashed copy inherits the
// user's facts (legacy: CopyAssetUserMetadata). Tags and albums are copied by
// their own writers.
func (Assets) CopyUserMetadata(tx db.Tx, source, target id.ID) error {
	res, err := copyAssetUserMetadata(tx, copyAssetUserMetadataParams{SourceID: source.String(), TargetID: target.String()})
	return touched(res, err, "copy user metadata")
}

// CountActiveInRepository counts the active Assets with a present file entry
// in a Repository, whatever their processing state: legacy counts through
// active_asset_occurrences, state 'present' and kind 'file'
// (catalog/repo/queries/assets_00.sql:122-132).
func (Assets) CountActiveInRepository(q db.Query, repository id.ID) (int64, error) {
	r, err := countActiveInRepository(q, countActiveInRepositoryParams{RepositoryID: repository.String()})
	return r.Count, err
}

// Lifecycle reads the lifecycle state of an Asset.
func (Assets) Lifecycle(q db.Query, aid id.ID) (asset.LifecycleState, error) {
	r, err := assetLifecycle(q, assetLifecycleParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return "", ErrNotFound
	}
	return asset.LifecycleState(r.LifecycleState), err
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func clean(s string) string { return strings.TrimSpace(s) }
