package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"server/internal/api/httpx"
	"server/internal/api/problem"
	"server/internal/auth"

	"github.com/danielgtaylor/huma/v2"
	"go.uber.org/zap"
)

// UpdateMyProfileInput is the signed-in user's profile change.
type UpdateMyProfileInput struct {
	Body UpdateOwnProfileRequestDTO
}

// UserOutput is one user.
type UserOutput struct {
	Body UserDTO
}

// ChangeMyPasswordInput is the signed-in user's password change.
type ChangeMyPasswordInput struct {
	Body ChangePasswordRequestDTO
}

// SuccessOutput reports that an operation succeeded.
type SuccessOutput struct {
	Body httpx.SuccessResponse
}

// ListUsersInput is one page of users. Values out of range are clamped, as
// the page always was.
type ListUsersInput struct {
	Limit  int `query:"limit" default:"20" doc:"Maximum number of results"`
	Offset int `query:"offset" default:"0" doc:"Number of results to skip"`
}

// ListUsersOutput is one page of users.
type ListUsersOutput struct {
	Body ListUsersResponseDTO
}

// UpdateUserInput is an administrator's change to a user.
type UpdateUserInput struct {
	ID   int `path:"id" doc:"User ID"`
	Body AdminUpdateUserRequestDTO
}

// ResetUserAccessInput names the user whose access is reset.
type ResetUserAccessInput struct {
	ID int `path:"id" doc:"User ID"`
}

// ResetUserAccessOutput is the temporary password and the factors cleared.
type ResetUserAccessOutput struct {
	Body ResetAccessResponseDTO
}

func registerUsers(api huma.API, deps Deps) {
	signedIn := []httpx.Guard{httpx.Auth, httpx.Initialized}
	admin := []httpx.Guard{httpx.Auth, httpx.Initialized, httpx.Admin}

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/users/me/profile",
		Summary:     "Update my profile",
		Description: "Update the current user's profile fields such as display name and avatar photo.",
		Tags:        []string{"users"},
		Guards:      signedIn,
		Success:     "Profile updated successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *UpdateMyProfileInput) (*UserOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		updated, err := deps.Users.UpdateOwnProfile(ctx, user.UserID, auth.UpdateOwnProfileInput{
			DisplayName:   input.Body.DisplayName,
			AvatarAssetID: input.Body.AvatarAssetID,
		})
		if err != nil {
			if errors.Is(err, auth.ErrInvalidDisplayName) ||
				errors.Is(err, auth.ErrInvalidAvatarAsset) ||
				errors.Is(err, auth.ErrAvatarAssetMustBePhoto) {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			}
			return nil, err
		}
		return &UserOutput{Body: ToUserDTO(updated)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/users/me/password",
		Summary:     "Change my password",
		Description: "Verify the current password, set a new password, and revoke all refresh tokens for the current user.",
		Tags:        []string{"users"},
		Guards:      signedIn,
		Success:     "Password updated successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Current password is incorrect"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *ChangeMyPasswordInput) (*SuccessOutput, error) {
		user, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		if err := deps.Users.ChangePassword(ctx, user.UserID, auth.ChangePasswordInput{
			CurrentPassword: input.Body.CurrentPassword,
			NewPassword:     input.Body.NewPassword,
		}); err != nil {
			switch {
			case errors.Is(err, auth.ErrWeakPassword):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			case errors.Is(err, auth.ErrInvalidCurrentSecret):
				return nil, httpx.Fail(ctx, problem.About(http.StatusUnauthorized, err))
			}
			return nil, err
		}
		return &SuccessOutput{Body: httpx.SuccessResponse{Message: "Password updated successfully"}}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodGet,
		Path:        "/api/v1/users",
		Summary:     "List users",
		Description: "List users with ownership statistics for administrator management views.",
		Tags:        []string{"users"},
		Guards:      admin,
		Success:     "Users retrieved successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusForbidden, Description: "Forbidden"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *ListUsersInput) (*ListUsersOutput, error) {
		limit := input.Limit
		if limit <= 0 {
			limit = 20
		}
		limit = min(limit, 100)
		offset := max(input.Offset, 0)
		result, err := deps.Users.ListUsers(ctx, limit, offset)
		if err != nil {
			return nil, err
		}
		return &ListUsersOutput{Body: ToListUsersResponseDTO(result)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPatch,
		Path:        "/api/v1/users/{id}",
		Summary:     "Update user",
		Description: "Update user identity, role, status, and avatar fields as an administrator.",
		Tags:        []string{"users"},
		Guards:      admin,
		Success:     "User updated successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request data"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusForbidden, Description: "Forbidden"},
			{Status: http.StatusNotFound, Description: "User not found"},
			{Status: http.StatusConflict, Description: "User already exists"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *UpdateUserInput) (*UserOutput, error) {
		actor, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		var role *auth.UserRole
		if input.Body.Role != nil {
			normalized := auth.UserRole(strings.ToLower(strings.TrimSpace(*input.Body.Role)))
			if normalized != auth.UserRoleAdmin && normalized != auth.UserRoleUser {
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, errors.New("invalid role")))
			}
			role = &normalized
		}
		updated, err := deps.Users.AdminUpdateUser(ctx, actor.UserID, input.ID, auth.AdminUpdateUserInput{
			Username:      input.Body.Username,
			DisplayName:   input.Body.DisplayName,
			AvatarAssetID: input.Body.AvatarAssetID,
			Role:          role,
			IsActive:      input.Body.IsActive,
		})
		if err != nil {
			switch {
			case errors.Is(err, auth.ErrInvalidUsernameFormat),
				errors.Is(err, auth.ErrInvalidDisplayName),
				errors.Is(err, auth.ErrCannotDisableLastAdmin):
				return nil, httpx.Fail(ctx, problem.About(http.StatusBadRequest, err))
			case errors.Is(err, auth.ErrUserNotFound):
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			case errors.Is(err, auth.ErrUserAlreadyExists):
				return nil, httpx.Fail(ctx, problem.About(http.StatusConflict, err))
			case errors.Is(err, auth.ErrInsufficientPermissions):
				return nil, httpx.Fail(ctx, problem.About(http.StatusForbidden, err))
			}
			return nil, err
		}
		return &UserOutput{Body: ToUserDTO(updated)}, nil
	})

	httpx.Register(api, httpx.Operation{
		Method:      http.MethodPost,
		Path:        "/api/v1/users/{id}/reset-access",
		Summary:     "Reset user access",
		Description: "Generate a temporary password, require a password change on next login, invalidate existing sessions, and clear passkeys, TOTP, and recovery codes for a user.",
		Tags:        []string{"users"},
		Guards:      admin,
		Success:     "User access reset successfully",
		Problems: []httpx.Problem{
			{Status: http.StatusBadRequest, Description: "Invalid request"},
			{Status: http.StatusUnauthorized, Description: "Unauthorized"},
			{Status: http.StatusForbidden, Description: "Forbidden"},
			{Status: http.StatusNotFound, Description: "User not found"},
			{Status: http.StatusInternalServerError, Description: "Internal server error"},
		},
	}, func(ctx context.Context, input *ResetUserAccessInput) (*ResetUserAccessOutput, error) {
		actor, err := httpx.RequirePrincipal(ctx)
		if err != nil {
			return nil, err
		}
		result, err := deps.Users.AdminResetAccess(ctx, actor.UserID, input.ID)
		if err != nil {
			deps.SecurityLog.Error("administrator access reset failed",
				zap.String("operation", "auth.admin_reset_access"),
				zap.String("outcome", "failed"),
				zap.Int("actor_user_id", actor.UserID),
				zap.Int("target_user_id", input.ID),
				zap.Error(err),
			)
			switch {
			case errors.Is(err, auth.ErrUserNotFound):
				return nil, httpx.Fail(ctx, problem.About(http.StatusNotFound, err))
			case errors.Is(err, auth.ErrInsufficientPermissions):
				return nil, httpx.Fail(ctx, problem.About(http.StatusForbidden, err))
			}
			return nil, err
		}
		deps.SecurityLog.Warn("administrator reset user access",
			zap.String("operation", "auth.admin_reset_access"),
			zap.String("outcome", "succeeded"),
			zap.Int("actor_user_id", actor.UserID),
			zap.Int("target_user_id", input.ID),
			zap.Bool("cleared_totp", result.ClearedTOTP),
			zap.Bool("cleared_passkeys", result.ClearedPasskeys),
		)
		return &ResetUserAccessOutput{Body: ToResetAccessResponseDTO(result)}, nil
	})
}
