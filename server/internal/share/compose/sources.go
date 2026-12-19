// Package compose is share's own statements: the reads and the write of a share
// that the share-core store does not export, over the tables of several units
// (DESIGN 6.3 rule B, amendment 478). It names no owner.System() and no
// owner.Everyone() of its own: a token read takes the Grant, and the owner
// predicate is either the Asset's own owner or none.
package compose

import (
	"errors"
	"slices"

	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Sources is the read a link's source needs of the Assets: which of the Assets
// a caller named are theirs to share.
type Sources struct{}

// Explicit keeps, of ids, the active Assets the scope sees (legacy:
// GetAssetsByIDs, GetAssetsByIDsForOwner), in the order of their identifiers: the
// old statement had no ORDER BY and SQLite walked its IN list in key order.
// An Of scope sees its own user's Assets; Everyone (an administrator) sees every
// owner's; any other scope sees none.
func (Sources) Explicit(sc owner.Scope, ids []id.ID) db.Read[[]id.ID] {
	return func(q db.Query) ([]id.ID, error) {
		var out []id.ID
		switch user, one := sc.User(); {
		case one:
			got, err := assetstore.Assets{}.AuthorizedActive(q, user, ids)
			if err != nil {
				return nil, err
			}
			out = got
		case sc.IsEveryone():
			for _, aid := range ids {
				_, err := assetstore.Assets{}.OwnerOf(aid, false)(q)
				if errors.Is(err, assetstore.ErrNotFound) {
					continue
				}
				if err != nil {
					return nil, err
				}
				out = append(out, aid)
			}
		}
		slices.SortFunc(out, func(a, b id.ID) int {
			switch x, y := a.String(), b.String(); {
			case x < y:
				return -1
			case x > y:
				return 1
			}
			return 0
		})
		return out, nil
	}
}
