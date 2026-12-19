package compose

import (
	"errors"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	mediastore "lumilio.dev/server/internal/media/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/share"
	sharestore "lumilio.dev/server/internal/share/store"
)

// Public is the per-Asset reads of a public share (legacy: public.go
// resolveAsset, GetAssetAny; amendment 478). Each answers share.ErrNotFound with
// no statement for a zero grant or an Asset the grant's link does not name; the
// grant is the authority, standing where asset.Authorize stands. Otherwise the
// Asset's owner is read (any lifecycle state) and the media read runs in
// owner.Of that owner, in the same snapshot (the pattern of amendment 445).
type Public struct{}

// named is the owner's scope of an Asset the grant names.
func named(q db.Query, g sharestore.Grant, aid id.ID) (owner.Scope, error) {
	l := g.Link()
	if l.ID.IsZero() || !l.Has(aid) {
		return owner.Scope{}, share.ErrNotFound
	}
	user, err := assetstore.Assets{}.OwnerOf(aid, true)(q)
	if errors.Is(err, assetstore.ErrNotFound) {
		return owner.Scope{}, mediastore.ErrNoAsset
	}
	if err != nil {
		return owner.Scope{}, err
	}
	return owner.Of(user), nil
}

// Locate is the Asset a grant names, with its copies and present files.
func (Public) Locate(g sharestore.Grant, aid id.ID) db.Read[mediastore.Located] {
	return func(q db.Query) (mediastore.Located, error) {
		sc, err := named(q, g, aid)
		if err != nil {
			return mediastore.Located{}, err
		}
		return mediastore.Media{}.Locate(sc, aid)(q)
	}
}

// Thumbnail is the artifact of a thumbnail of an Asset a grant names, and the
// Repository it is in.
func (Public) Thumbnail(g sharestore.Grant, aid id.ID, size pipeline.ThumbnailSize) db.Read[mediastore.ThumbnailPlace] {
	return func(q db.Query) (mediastore.ThumbnailPlace, error) {
		sc, err := named(q, g, aid)
		if err != nil {
			return mediastore.ThumbnailPlace{}, err
		}
		return mediastore.Media{}.Thumbnail(sc, aid, size)(q)
	}
}
