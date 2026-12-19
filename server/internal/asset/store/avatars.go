package store

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

var (
	// ErrAvatarInvalid is an avatar Asset that does not exist or is not active.
	ErrAvatarInvalid = errors.New("asset: invalid avatar asset")
	// ErrAvatarNotPhoto is an avatar Asset that is not a photo.
	ErrAvatarNotPhoto = errors.New("asset: avatar asset must be a photo")
)

// Avatars is the only writer of user_avatars (amendment 234): the avatar
// Asset of a user. The profile and admin user PATCH write it together with
// the user row in internal/auth/compose.
type Avatars struct{}

// Of reads the avatar Asset of a user; ok is false when the user has none.
func (Avatars) Of(q db.Query, user owner.UserID) (id.ID, bool, error) {
	r, err := avatarOf(q, avatarOfParams{UserID: int64(user)})
	if errors.Is(err, db.ErrNoRows) {
		return id.ID{}, false, nil
	}
	if err != nil {
		return id.ID{}, false, err
	}
	aid, err := parseID(r.AssetID)
	return aid, err == nil, err
}

// Set makes an Asset the avatar of a user. As the old PATCH, the Asset must
// exist and be active (ErrAvatarInvalid) and be a photo (ErrAvatarNotPhoto);
// whose it is, is not looked at (legacy: auth/users.go normalizeAvatarAssetID).
func (Avatars) Set(tx db.Tx, user owner.UserID, aid id.ID) error {
	r, err := activeAssetType(tx, activeAssetTypeParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return ErrAvatarInvalid
	}
	if err != nil {
		return err
	}
	if asset.Type(r.Type) != asset.Photo {
		return ErrAvatarNotPhoto
	}
	if err := setAvatar(tx, setAvatarParams{UserID: int64(user), AssetID: aid.String()}); err != nil {
		return fmt.Errorf("set avatar: %w", err)
	}
	return nil
}

// Clear removes the avatar of a user.
func (Avatars) Clear(tx db.Tx, user owner.UserID) error {
	if err := clearAvatar(tx, clearAvatarParams{UserID: int64(user)}); err != nil {
		return fmt.Errorf("clear avatar: %w", err)
	}
	return nil
}
