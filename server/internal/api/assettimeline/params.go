package assettimeline

import (
	"fmt"
	"path"
	"strings"
	"time"

	"server/internal/api/dto"
	"server/internal/assets"
	"server/internal/catalog/dbtypes"
)

func normalizeAssetQuerySortBy(sortBy string) string {
	switch strings.ToLower(strings.TrimSpace(sortBy)) {
	case "recently_added":
		return "recently_added"
	case "date_captured":
		return "date_captured"
	default:
		return "date_captured"
	}
}

func normalizeFilenameOperator(operator string) string {
	switch strings.ToLower(strings.TrimSpace(operator)) {
	case "matches":
		return "matches"
	case "starts_with", "startswith":
		return "starts_with"
	case "ends_with", "endswith":
		return "ends_with"
	default:
		return "contains"
	}
}

// normalizeFolderPath normalizes a repository-relative folder path filter:
// it converts platform separators to '/', collapses repeated separators via
// path.Clean, and trims leading/trailing slashes so SQL prefix matching
// against storage_path is consistent regardless of client input.
func NormalizeFolderPath(folderPath string) string {
	cleaned := strings.ReplaceAll(folderPath, "\\", "/")
	cleaned = path.Clean(cleaned)
	cleaned = strings.Trim(cleaned, "/")
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func assetQueryDateLocation(viewerTimeZone string) *time.Location {
	if strings.TrimSpace(viewerTimeZone) == "" {
		return time.UTC
	}
	location, err := time.LoadLocation(strings.TrimSpace(viewerTimeZone))
	if err != nil {
		return time.UTC
	}
	return location
}

// browseFilterFromDTO validates and normalizes the media-item/stack filter
// blocks: unknown enum values are rejected, empty kinds arrays normalize to
// unset, and unstacked+kinds is contradictory (mirrors the service check so
// the request fails fast with a 400).
func browseFilterFromDTO(filter dto.AssetFilterDTO) (assets.MediaComposition, assets.StackMembership, []string, error) {
	var composition assets.MediaComposition
	if filter.MediaItem != nil && filter.MediaItem.Composition != nil {
		switch assets.MediaComposition(*filter.MediaItem.Composition) {
		case assets.MediaCompositionContainsRAW, assets.MediaCompositionJPEGRAW,
			assets.MediaCompositionRAWUnpaired, assets.MediaCompositionNoRAW,
			assets.MediaCompositionLivePhoto:
			composition = assets.MediaComposition(*filter.MediaItem.Composition)
		default:
			return "", "", nil, fmt.Errorf("unknown media_item.composition: %q", string(*filter.MediaItem.Composition))
		}
	}

	var membership assets.StackMembership
	var kinds []string
	if filter.Stack != nil {
		if filter.Stack.Membership != nil {
			switch assets.StackMembership(*filter.Stack.Membership) {
			case assets.StackMembershipStacked, assets.StackMembershipUnstacked:
				membership = assets.StackMembership(*filter.Stack.Membership)
			default:
				return "", "", nil, fmt.Errorf("unknown stack.membership: %q", string(*filter.Stack.Membership))
			}
		}
		for _, kind := range filter.Stack.Kinds {
			kind = strings.ToLower(strings.TrimSpace(kind))
			if kind == "" {
				continue
			}
			if !dbtypes.StackKind(kind).Valid() {
				return "", "", nil, fmt.Errorf("unknown stack.kinds value: %q", kind)
			}
			kinds = append(kinds, kind)
		}
		if membership == assets.StackMembershipUnstacked && len(kinds) > 0 {
			return "", "", nil, fmt.Errorf("stack.membership=unstacked excludes stack.kinds")
		}
	}
	return composition, membership, kinds, nil
}

func Build(query, searchType, sortBy, viewerTimeZone, stackMode string, filter dto.AssetFilterDTO, pagination dto.PaginationDTO) (assets.QueryAssetsParams, error) {
	mediaComposition, stackMembership, stackKinds, err := browseFilterFromDTO(filter)
	if err != nil {
		return assets.QueryAssetsParams{}, err
	}

	var dateFrom, dateTo *time.Time
	if filter.Date != nil {
		dateFrom = filter.Date.From
		dateTo = filter.Date.To

		// Normalize date-only inputs in the viewer's timezone. Exact timestamps
		// remain exact.
		location := assetQueryDateLocation(viewerTimeZone)
		if dateFrom != nil && filter.Date.FromDateOnly {
			start := time.Date(dateFrom.Year(), dateFrom.Month(), dateFrom.Day(), 0, 0, 0, 0, location)
			dateFrom = &start
		}
		if dateFrom != nil && dateTo == nil && filter.Date.FromDateOnly {
			end := time.Date(dateFrom.Year(), dateFrom.Month(), dateFrom.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), location)
			dateTo = &end
		} else if dateTo != nil && filter.Date.ToDateOnly {
			end := time.Date(dateTo.Year(), dateTo.Month(), dateTo.Day(), 23, 59, 59, int(time.Second-time.Nanosecond), location)
			dateTo = &end
		}
	}

	var albumIDPtr *int32
	if filter.AlbumID != nil {
		id := int32(*filter.AlbumID)
		albumIDPtr = &id
	}

	var filenameValue, filenameOperator *string
	if filter.Filename != nil && strings.TrimSpace(filter.Filename.Value) != "" {
		value := strings.TrimSpace(filter.Filename.Value)
		operator := normalizeFilenameOperator(filter.Filename.Operator)
		filenameValue = &value
		filenameOperator = &operator
	}

	var locationNorth, locationSouth, locationEast, locationWest *float64
	if filter.Location != nil {
		locationNorth = &filter.Location.North
		locationSouth = &filter.Location.South
		locationEast = &filter.Location.East
		locationWest = &filter.Location.West
	}

	var folderPath *string
	if filter.FolderPath != nil {
		normalized := NormalizeFolderPath(*filter.FolderPath)
		folderPath = &normalized
	}

	return assets.QueryAssetsParams{
		Query:            query,
		SearchType:       searchType,
		ViewerTimeZone:   viewerTimeZone,
		RepositoryID:     filter.RepositoryID,
		EventID:          filter.EventID,
		AssetType:        filter.Type,
		AssetTypes:       filter.Types,
		OwnerID:          filter.OwnerID,
		AlbumID:          albumIDPtr,
		FilenameValue:    filenameValue,
		FilenameOperator: filenameOperator,
		DateFrom:         dateFrom,
		DateTo:           dateTo,
		MediaComposition: mediaComposition,
		StackMembership:  stackMembership,
		StackKinds:       stackKinds,
		LifecycleState:   filter.LifecycleState,
		Rating:           filter.Rating,
		Liked:            filter.Liked,
		CameraModel:      filter.CameraModel,
		LensModel:        filter.Lens,
		TagName:          filter.TagName,
		TagSource:        filter.TagSource,
		TagNames:         filter.TagNames,
		PersonID:         filter.PersonID,
		FolderPath:       folderPath,
		FolderRecursive:  filter.FolderRecursive,
		LocationNorth:    locationNorth,
		LocationSouth:    locationSouth,
		LocationEast:     locationEast,
		LocationWest:     locationWest,
		PlaceKey:         filter.PlaceKey,
		SortBy:           normalizeAssetQuerySortBy(sortBy),
		StackMode:        strings.ToLower(strings.TrimSpace(stackMode)),
		Limit:            pagination.Limit,
		Offset:           pagination.Offset,
	}, nil
}
