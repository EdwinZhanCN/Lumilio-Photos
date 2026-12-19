package http

import (
	"errors"
	nethttp "net/http"
	"strings"

	"lumilio.dev/server/internal/auth"
	"lumilio.dev/server/internal/auth/compose"
	"lumilio.dev/server/internal/auth/ops"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
)

// The users of the account pages (legacy: server/internal/api/auth/users.go).
// GET /users is album's.
func registerUsers(api *httpapi.API, writes Writes) {
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPatch,
		Path:        "/api/v1/users/me/profile",
		Summary:     "Update my profile",
		Description: "Update the current user's profile fields such as display name and avatar photo.",
		Tags:        usersTags,
		Access:      httpapi.Write,
		Success:     "Profile updated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, updateMyProfile))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPatch,
		Path:        "/api/v1/users/me/password",
		Summary:     "Change my password",
		Description: "Verify the current password, set a new password, and revoke all refresh tokens for the current user.",
		Tags:        usersTags,
		Access:      httpapi.Write,
		Success:     "Password updated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Current password is incorrect"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, changeMyPassword))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPatch,
		Path:        "/api/v1/users/{id}",
		Summary:     "Update user",
		Description: "Update user identity, role, status, and avatar fields as an administrator.",
		Tags:        usersTags,
		Access:      httpapi.Write,
		Success:     "User updated successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request data"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusNotFound, "User not found"),
			documented(nethttp.StatusConflict, "User already exists"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, updateUser))
	httpapi.Register(api, httpapi.Operation{
		Method:      nethttp.MethodPost,
		Path:        "/api/v1/users/{id}/reset-access",
		Summary:     "Reset user access",
		Description: "Generate a temporary password, require a password change on next login, invalidate existing sessions, and clear passkeys, TOTP, and recovery codes for a user.",
		Tags:        usersTags,
		Access:      httpapi.Write,
		Success:     "User access reset successfully",
		Problems: []httpapi.Problem{
			documented(nethttp.StatusBadRequest, "Invalid request"),
			documented(nethttp.StatusUnauthorized, "Unauthorized"),
			documented(nethttp.StatusForbidden, "Forbidden"),
			documented(nethttp.StatusNotFound, "User not found"),
			documented(nethttp.StatusInternalServerError, "Internal server error"),
		},
	}, write(writes, resetAccess))
}

func updateMyProfile(writes Writes, c *httpapi.Call, in *UpdateMyProfileInput) (*UserOutput, error) {
	v, err := writes.UpdateOwnProfile(c.Deadline(wait.WriteForeground), c.Principal.User, ops.ProfileEdit{
		DisplayName: in.Body.DisplayName, AvatarAssetID: in.Body.AvatarAssetID,
	})
	switch {
	case is(err, auth.ErrInvalidDisplayName, compose.ErrAvatarInvalid, compose.ErrAvatarNotPhoto):
		return nil, problem.Refuse(problem.AboutBadRequest, err)
	case err != nil:
		return nil, err
	}
	return &UserOutput{Body: userDTO(v)}, nil
}

func changeMyPassword(writes Writes, c *httpapi.Call, in *ChangeMyPasswordInput) (*SuccessOutput, error) {
	err := writes.ChangePassword(c.Deadline(wait.WriteForeground), c.Principal.User, in.Body.CurrentPassword, in.Body.NewPassword)
	switch {
	case is(err, auth.ErrWeakPassword):
		return nil, problem.Refuse(problem.AboutBadRequest, err)
	case is(err, auth.ErrInvalidCurrentSecret):
		return nil, problem.Refuse(problem.AboutUnauthorized, err)
	case err != nil:
		return nil, err
	}
	return &SuccessOutput{Body: dto.SuccessResponse{Message: "Password updated successfully"}}, nil
}

func updateUser(writes Writes, c *httpapi.Call, in *UpdateUserInput) (*UserOutput, error) {
	body := in.Body
	edit := ops.UserEdit{Username: body.Username, DisplayName: body.DisplayName, AvatarAssetID: body.AvatarAssetID, IsActive: body.IsActive}
	if body.Role != nil {
		role := auth.Role(strings.ToLower(strings.TrimSpace(*body.Role)))
		if role != auth.RoleAdmin && role != auth.RoleUser {
			return nil, problem.Refuse(problem.AboutBadRequest, errors.New("invalid role"))
		}
		edit.Role = &role
	}
	v, err := writes.AdminUpdateUser(c.Deadline(wait.WriteForeground), c.Principal.User, auth.UserID(in.ID), edit)
	switch {
	case is(err, auth.ErrInvalidUsernameFormat, auth.ErrInvalidDisplayName, auth.ErrCannotDisableLastAdmin):
		return nil, problem.Refuse(problem.AboutBadRequest, err)
	case is(err, auth.ErrUserNotFound):
		return nil, problem.Refuse(problem.AboutNotFound, err)
	case is(err, auth.ErrUserAlreadyExists):
		return nil, problem.Refuse(problem.AboutConflict, err)
	case is(err, auth.ErrInsufficientPermissions):
		return nil, problem.Refuse(problem.AboutForbidden, err)
	case is(err, compose.ErrAvatarInvalid, compose.ErrAvatarNotPhoto):
		// BUG(port): the old server answered a bad avatar of the administrator's
		// PATCH with a 500 (B7).
		return nil, problem.Refuse(problem.UserAvatarInvalid, err)
	case err != nil:
		return nil, err
	}
	return &UserOutput{Body: userDTO(v)}, nil
}

func resetAccess(writes Writes, c *httpapi.Call, in *ResetUserAccessInput) (*ResetUserAccessOutput, error) {
	r, err := writes.ResetAccess(c.Deadline(wait.WriteForeground), c.Principal.User, auth.UserID(in.ID))
	switch {
	case is(err, auth.ErrUserNotFound):
		return nil, problem.Refuse(problem.AboutNotFound, err)
	case is(err, auth.ErrInsufficientPermissions):
		return nil, problem.Refuse(problem.AboutForbidden, err)
	case err != nil:
		return nil, err
	}
	return &ResetUserAccessOutput{Body: ResetAccessResponseDTO{
		TemporaryPassword: r.TemporaryPassword, ClearedPasskeys: r.ClearedPasskeys, ClearedTOTP: r.ClearedTOTP,
	}}, nil
}
