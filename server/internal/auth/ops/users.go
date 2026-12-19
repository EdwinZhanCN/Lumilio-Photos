package ops

import (
	"encoding/base64"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/kernel/wait"
)

// ProfileEdit is a PATCH of a profile: a nil field is left as it is, and a
// blank avatar clears it.
type ProfileEdit struct {
	DisplayName   *string
	AvatarAssetID *string
}

// UserEdit is the administrator's PATCH of a user.
type UserEdit struct {
	Username      *string
	DisplayName   *string
	AvatarAssetID *string
	Role          *auth.Role
	IsActive      *bool
}

// ResetResult is what an administrator's reset gave and cleared.
type ResetResult struct {
	TemporaryPassword string
	ClearedPasskeys   bool
	ClearedTOTP       bool
}

func avatarEdit(raw *string) compose.AvatarEdit {
	if raw == nil {
		return compose.AvatarEdit{}
	}
	return compose.AvatarEdit{Set: true, Raw: *raw}
}

// User is a user as an answer shows it.
func (s *Service) User(dl wait.Deadline, id auth.UserID) (compose.View, error) {
	found, err := s.cfg.Catalog.View(dl, id)
	if err != nil {
		return compose.View{}, fmt.Errorf("get user by id: %w", err)
	}
	if !found.Found {
		return compose.View{}, auth.ErrUserNotFound
	}
	return found.View, nil
}

// UpdateOwnProfile changes the signed-in user's display name and avatar.
func (s *Service) UpdateOwnProfile(dl wait.Deadline, id auth.UserID, e ProfileEdit) (compose.View, error) {
	return s.cfg.Catalog.UpdateOwn(dl, id, e.DisplayName, avatarEdit(e.AvatarAssetID))
}

// AdminUpdateUser is the administrator's PATCH of a user.
func (s *Service) AdminUpdateUser(dl wait.Deadline, actor, target auth.UserID, e UserEdit) (compose.View, error) {
	return s.cfg.Catalog.AdminUpdate(dl, actor, target,
		auth.UserEdit{Username: e.Username, DisplayName: e.DisplayName, Role: e.Role, IsActive: e.IsActive},
		avatarEdit(e.AvatarAssetID))
}

// ChangePassword replaces the signed-in user's password and revokes every
// session of the account (legacy: server/internal/auth/users.go:316-343):
// OwnPasswordChange of user-account. The current password is compared outside
// any transaction, so the cell's refusals (no row, a flagged or disabled
// account, a current password that does not match, amendment 508) are decided
// on the snapshot first, before the new password is checked against the
// policy as the old code did; the store decides them again in its
// transaction, fenced on the hash compared here.
func (s *Service) ChangePassword(dl wait.Deadline, id auth.UserID, current, next string) error {
	found, err := s.cfg.Catalog.UserByID(dl, id)
	if err != nil {
		return fmt.Errorf("get user for password change: %w", err)
	}
	currentOK := found.Found && passwordMatches(found.User.PasswordHash, current)
	if _, err := auth.DecideOwnPasswordChange(found.Found, found.User, currentOK); err != nil {
		return err
	}
	hash, err := hashPassword(next)
	if err != nil {
		return err
	}
	_, err = s.cfg.Catalog.ChangePassword(dl, store.PasswordChange{User: id, VerifiedHash: found.User.PasswordHash, NewHash: hash})
	return err
}

// ResetAccess is the administrator's reset of another account: a temporary
// password, a password change required, every factor and session cleared.
func (s *Service) ResetAccess(dl wait.Deadline, actor, target auth.UserID) (ResetResult, error) {
	temporary, err := temporaryPassword()
	if err != nil {
		return ResetResult{}, fmt.Errorf("generate temporary password: %w", err)
	}
	hash, err := hashPassword(temporary)
	if err != nil {
		return ResetResult{}, err
	}
	res, err := s.cfg.Catalog.ResetAccess(dl, actor, target, hash)
	if err != nil {
		s.log.Error("administrator access reset failed", "operation", "auth.admin_reset_access", "outcome", "failed",
			"actor_user_id", int64(actor), "target_user_id", int64(target), "error", err)
		return ResetResult{}, err
	}
	s.log.Warn("administrator reset user access", "operation", "auth.admin_reset_access", "outcome", "succeeded",
		"actor_user_id", int64(actor), "target_user_id", int64(target),
		"cleared_totp", res.ClearedTOTP, "cleared_passkeys", res.ClearedPasskeys)
	return ResetResult{TemporaryPassword: temporary, ClearedPasskeys: res.ClearedPasskeys, ClearedTOTP: res.ClearedTOTP}, nil
}

// temporaryPassword is 24 characters that satisfy the password policy
// (legacy: server/internal/auth/users.go:497-505).
func temporaryPassword() (string, error) {
	b, err := randomBytes(18)
	if err != nil {
		return "", err
	}
	token := "Lm9" + base64.RawURLEncoding.EncodeToString(b)
	return strings.TrimSpace(token[:24]), nil
}
