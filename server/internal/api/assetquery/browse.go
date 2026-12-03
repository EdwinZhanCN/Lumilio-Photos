package assetquery

import (
	"errors"
	"strings"

	"server/internal/api/dto"
	"server/internal/assets"
	"server/internal/auth"

	"github.com/google/uuid"
)

// NormalizePagination answers an out-of-range page with the first 20 items:
// a limit outside 1–100 becomes 20 and a negative offset 0.
func NormalizePagination(pagination *dto.PaginationDTO) {
	if pagination.Limit <= 0 || pagination.Limit > 100 {
		pagination.Limit = 20
	}
	if pagination.Offset < 0 {
		pagination.Offset = 0
	}
}

// ValidateSearchType accepts an empty, filename, or semantic search type.
func ValidateSearchType(searchType string) error {
	if searchType == "" || searchType == "filename" || searchType == "semantic" {
		return nil
	}
	return errors.New("invalid search type")
}

// ValidateSortBy accepts an empty, recently_added, or date_captured order,
// in any case.
func ValidateSortBy(sortBy string) error {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "", "recently_added", "date_captured":
		return nil
	default:
		return errors.New("invalid sort_by")
	}
}

// ValidateStackMode accepts an empty, collapsed, or expanded stack mode, in
// any case.
func ValidateStackMode(mode string) error {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", assets.StackModeCollapsed, assets.StackModeExpanded:
		return nil
	default:
		return errors.New("invalid stack mode")
	}
}

// ScopeToOwner limits a browse query to the signed-in user's Assets. An
// anonymous query is unchanged, and so is an administrator's, which is
// global, unless it filters by an Event: Event membership is owner-scoped, so
// an Event-filtered query carries the administrator's own ID instead of
// treating nil as every owner.
func ScopeToOwner(params assets.QueryAssetsParams, user *auth.UserResponse) assets.QueryAssetsParams {
	if user == nil {
		return params
	}
	if auth.IsAdminRole(user.Role) && (params.EventID == nil || strings.TrimSpace(*params.EventID) == "") {
		return params
	}
	ownerID := int32(user.UserID)
	params.OwnerID = &ownerID
	return params
}

// BrowseResponse is a browse page as the asset wall renders it.
func BrowseResponse(result assets.BrowseQueryResult, limit, offset int) dto.QueryAssetsResponseDTO {
	totalVisible := int(result.TotalVisible)
	totalMediaItems := int(result.TotalMediaItems)
	totalFiles := int(result.TotalFiles)
	return dto.QueryAssetsResponseDTO{
		Items:           BrowseItems(result.Items),
		TotalVisible:    &totalVisible,
		TotalMediaItems: &totalMediaItems,
		TotalFiles:      &totalFiles,
		StackMode:       result.StackMode,
		Limit:           limit,
		Offset:          offset,
	}
}

// BrowseItems converts browse rows: a collapsed stack with its cover and
// members, or one media item. A row with neither is dropped.
func BrowseItems(items []assets.BrowseItem) []dto.BrowseItemDTO {
	dtos := make([]dto.BrowseItemDTO, 0, len(items))
	for _, item := range items {
		if item.Type == assets.BrowseItemTypeStack && item.Stack != nil {
			cover := browseMediaItem(item.Stack.Cover)
			stackSize := len(item.Stack.Members)
			cover.Stack = &dto.StackPreviewDTO{
				StackID:    item.Stack.StackID.String(),
				StackKind:  string(item.Stack.Kind),
				StackCover: true,
				StackSize:  &stackSize,
			}
			dtos = append(dtos, dto.BrowseItemDTO{
				Type:     assets.BrowseItemTypeStack,
				ID:       item.ID,
				BestTsMs: item.BestTsMs,
				Stack: &dto.BrowseStackDTO{
					StackID:        item.Stack.StackID.String(),
					StackKind:      string(item.Stack.Kind),
					Cover:          cover,
					Members:        browseStackMembers(item.Stack.Members),
					MatchedMembers: browseStackMembers(item.Stack.MatchedMembers),
				},
			})
			continue
		}

		if item.MediaItem == nil {
			continue
		}
		media := browseMediaItem(*item.MediaItem)
		dtos = append(dtos, dto.BrowseItemDTO{
			Type:      assets.BrowseItemTypeMediaItem,
			ID:        item.ID,
			MediaItem: &media,
			BestTsMs:  item.BestTsMs,
		})
	}
	return dtos
}

func browseMediaItem(media assets.BrowseMediaItem) dto.BrowseMediaItemDTO {
	item := dto.BrowseMediaItemDTO{
		MediaItemID:  media.MediaItemID.String(),
		MediaKind:    media.MediaKind,
		PrimaryAsset: dto.ToAssetDTO(media.PrimaryAsset),
		Composition: dto.MediaCompositionDTO{
			ComponentCount: media.ComponentCount,
			HasRAW:         media.HasRAW,
			HasJPEG:        media.HasJPEG,
			HasEdited:      media.HasEdited,
			HasLiveMotion:  media.HasLiveMotion,
		},
	}
	if media.StackID != uuid.Nil {
		item.Stack = &dto.StackPreviewDTO{
			StackID:   media.StackID.String(),
			StackKind: string(media.StackKind),
		}
	}
	return item
}

func browseStackMembers(members []assets.BrowseStackMember) []dto.BrowseStackMemberDTO {
	items := make([]dto.BrowseStackMemberDTO, 0, len(members))
	for _, member := range members {
		items = append(items, dto.BrowseStackMemberDTO{
			MediaItemID:    member.MediaItemID.String(),
			PrimaryAssetID: member.PrimaryAssetID.String(),
		})
	}
	return items
}
