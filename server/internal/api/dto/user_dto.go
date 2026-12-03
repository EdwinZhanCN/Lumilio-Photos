package dto

import (
	"strings"

	"server/internal/auth"
)

type UpdateOwnProfileRequestDTO struct {
	DisplayName   *string `json:"display_name,omitempty" example:"Alex Chen"`
	AvatarAssetID *string `json:"avatar_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

type AdminUpdateUserRequestDTO struct {
	Username      *string `json:"username,omitempty" example:"alex"`
	DisplayName   *string `json:"display_name,omitempty" example:"Alex Chen"`
	AvatarAssetID *string `json:"avatar_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Role          *string `json:"role,omitempty" enums:"admin,user" enum:"admin,user" example:"admin"`
	IsActive      *bool   `json:"is_active,omitempty" example:"true"`
}

type ChangePasswordRequestDTO struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required,min=6"`
}

type ResetAccessResponseDTO struct {
	TemporaryPassword string `json:"temporary_password"`
	ClearedPasskeys   bool   `json:"cleared_passkeys"`
	ClearedTOTP       bool   `json:"cleared_totp"`
}

type ManagedUserDTO struct {
	UserDTO
	AssetCount int64 `json:"asset_count"`
	AlbumCount int64 `json:"album_count"`
}

type ListUsersResponseDTO struct {
	Users  []ManagedUserDTO `json:"users"`
	Total  int              `json:"total"`
	Limit  int              `json:"limit"`
	Offset int              `json:"offset"`
}

func ToUserDTO(user auth.UserResponse) UserDTO {
	displayName := strings.TrimSpace(user.DisplayName)
	if displayName == "" {
		displayName = user.Username
	}

	return UserDTO{
		UserID:        user.UserID,
		Username:      user.Username,
		DisplayName:   displayName,
		AvatarAssetID: user.AvatarAssetID,
		CreatedAt:     user.CreatedAt,
		UpdatedAt:     user.UpdatedAt,
		IsActive:      user.IsActive,
		LastLogin:     user.LastLogin,
		Role:          user.Role,
		Permissions:   append([]string(nil), user.Permissions...),
	}
}

func ToManagedUserDTO(user auth.ManagedUser) ManagedUserDTO {
	return ManagedUserDTO{
		UserDTO:    ToUserDTO(user.UserResponse),
		AssetCount: user.AssetCount,
		AlbumCount: user.AlbumCount,
	}
}

func ToListUsersResponseDTO(result auth.UserListResult) ListUsersResponseDTO {
	items := make([]ManagedUserDTO, 0, len(result.Users))
	for _, user := range result.Users {
		items = append(items, ToManagedUserDTO(user))
	}

	return ListUsersResponseDTO{
		Users:  items,
		Total:  int(result.Total),
		Limit:  result.Limit,
		Offset: result.Offset,
	}
}

func ToResetAccessResponseDTO(result auth.ResetAccessResult) ResetAccessResponseDTO {
	return ResetAccessResponseDTO{
		TemporaryPassword: result.TemporaryPassword,
		ClearedPasskeys:   result.ClearedPasskeys,
		ClearedTOTP:       result.ClearedTOTP,
	}
}
