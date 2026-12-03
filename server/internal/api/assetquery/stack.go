package assetquery

import (
	"github.com/google/uuid"

	"server/internal/media/assetmeta"
)

// StackPreviewDTO is a lightweight stack info suitable for asset list responses.
type StackPreviewDTO struct {
	StackID    string `json:"stack_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	StackKind  string `json:"stack_kind,omitempty" example:"burst" enum:"burst,manual"`
	StackCover bool   `json:"stack_cover,omitempty" example:"true"` // Whether this asset is the cover of its stack
	StackSize  *int   `json:"stack_size,omitempty" example:"3"`     // Number of members in the stack
}

// ToStackPreviewDTO converts stack info to a preview DTO.
func ToStackPreviewDTO(stackID *uuid.UUID, stackKind assetmeta.StackKind, isCover bool, size *int) StackPreviewDTO {
	preview := StackPreviewDTO{
		StackKind:  string(stackKind),
		StackCover: isCover,
	}
	if stackID != nil {
		preview.StackID = stackID.String()
	}
	if size != nil {
		preview.StackSize = size
	}
	return preview
}
