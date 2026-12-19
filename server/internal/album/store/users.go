package store

import (
	"errors"

	authcompose "lumilio.dev/server/internal/auth/compose"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/owner"
)

// ErrAccessDenied is a read of every user's statistics by a caller whose scope
// is not everyone's.
var ErrAccessDenied = errors.New("album: the user list is read in the scope of every owner")

// UserStats is a user as the administrator's list shows it.
type UserStats struct {
	// View is the users row and the avatar, authcompose.Profiles{}.ViewOf.
	View authcompose.View
	// AssetCount is the user's active Assets.
	AssetCount int64
	// AlbumCount is every album of the user.
	AlbumCount int64
}

// UserListing is a page of UserStats and the total.
type UserListing struct {
	Users []UserStats
	// Total is every user, as authstore.Users{}.List counts them.
	Total int64
}

// ListUsers is the page authstore.Users{}.List(limit, offset) gives
// (created_at DESC, user_id DESC), each user with its avatar and counts, in one
// read (legacy: users.sql ListUsersWithStats, mapped at api/auth/users.go:139-140;
// DESIGN 6.3, amendment 456). The list joins `albums`, a table of this unit, so
// the read is written here and not in auth. Only the scope of every owner reads
// it, the route being the administrator's: another scope is ErrAccessDenied,
// before any statement.
func ListUsers(scope owner.Scope, limit, offset int) db.Read[UserListing] {
	return func(q db.Query) (UserListing, error) {
		if !scope.IsEveryone() {
			return UserListing{}, ErrAccessDenied
		}
		page, err := authstore.Users{}.List(limit, offset)(q)
		if err != nil {
			return UserListing{}, err
		}
		out := UserListing{Total: page.Total, Users: make([]UserStats, 0, len(page.Users))}
		for _, u := range page.Users {
			v, err := authcompose.Profiles{}.ViewOf(u)(q)
			if err != nil {
				return UserListing{}, err
			}
			assets, err := countActiveAssetsOfOwner(q, countActiveAssetsOfOwnerParams{OwnerID: int64(u.ID)})
			if err != nil {
				return UserListing{}, err
			}
			albums, err := countAlbumsOfUser(q, countAlbumsOfUserParams{UserID: int64(u.ID)})
			if err != nil {
				return UserListing{}, err
			}
			out.Users = append(out.Users, UserStats{View: v, AssetCount: assets.Assets, AlbumCount: albums.Albums})
		}
		return out, nil
	}
}
