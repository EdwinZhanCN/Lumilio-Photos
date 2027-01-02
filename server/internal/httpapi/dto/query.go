package dto

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/httpapi"
)

// QueryAssetsResponseDTO is the answer of an asset query (legacy:
// server/internal/api/assetquery/types.go:177-185).
type QueryAssetsResponseDTO struct {
	Items           httpapi.List[BrowseItemDTO] `json:"items,omitempty"`
	TotalVisible    *int                        `json:"total_visible,omitempty" example:"120"`
	TotalMediaItems *int                        `json:"total_media_items,omitempty" example:"150"`
	TotalFiles      *int                        `json:"total_files,omitempty" example:"213"`
	StackMode       string                      `json:"stack_mode,omitempty" example:"collapsed" enum:"collapsed,expanded"`
	Limit           int                         `json:"limit" example:"20"`
	Offset          int                         `json:"offset" example:"0"`
}

// SearchAssetsResponseDTO represents the response structure for searching
// assets (legacy: server/internal/api/assetquery/types.go:187-196).
type SearchAssetsResponseDTO struct {
	TopItems               httpapi.List[BrowseItemDTO] `json:"top_items,omitempty"`
	TopResultsMeta         SearchTopResultsMetaDTO     `json:"top_results_meta"`
	ResultItems            httpapi.List[BrowseItemDTO] `json:"result_items,omitempty"`
	ResultsTotalVisible    *int                        `json:"results_total_visible,omitempty" example:"120"`
	ResultsTotalMediaItems *int                        `json:"results_total_media_items,omitempty" example:"150"`
	Limit                  int                         `json:"limit" example:"20"`
	Offset                 int                         `json:"offset" example:"0"`
}

// MessageResponseDTO represents a simple message response (legacy:
// server/internal/api/assetquery/types.go:198-201).
type MessageResponseDTO struct {
	Message string `json:"message" example:"Operation completed successfully"`
}

// FilenameFilterDTO represents filename filtering options (legacy:
// server/internal/api/assetquery/types.go:203-207).
type FilenameFilterDTO struct {
	Value    string `json:"value" required:"false" example:"IMG_"`
	Operator string `json:"operator" required:"false" example:"starts_with" enum:"contains,matches,starts_with,ends_with"`
}

// UnmarshalJSON accepts the current operator field and the legacy mode field
// (legacy: server/internal/api/assetquery/types.go:209-228).
func (f *FilenameFilterDTO) UnmarshalJSON(data []byte) error {
	type alias struct {
		Value    string `json:"value"`
		Operator string `json:"operator"`
		Mode     string `json:"mode"`
	}

	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}

	f.Value = a.Value
	f.Operator = a.Operator
	if f.Operator == "" {
		f.Operator = a.Mode
	}
	return nil
}

// DateRangeDTO represents a date range filter (legacy:
// server/internal/api/assetquery/types.go:230-236). FromDateOnly and
// ToDateOnly say a bound was a date without a time.
type DateRangeDTO struct {
	From         *time.Time `json:"from,omitempty"`
	To           *time.Time `json:"to,omitempty"`
	FromDateOnly bool       `json:"-"`
	ToDateOnly   bool       `json:"-"`
}

// UnmarshalJSON supports parsing both date-only (YYYY-MM-DD) and RFC3339
// timestamps (legacy: server/internal/api/assetquery/types.go:238-273).
func (d *DateRangeDTO) UnmarshalJSON(data []byte) error {
	type alias struct {
		From *string `json:"from"`
		To   *string `json:"to"`
	}

	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}

	parse := func(val *string) (*time.Time, bool, error) {
		if val == nil || *val == "" {
			return nil, false, nil
		}
		layouts := []string{
			"2006-01-02",
			time.RFC3339,
			"2006-01-02T15:04:05Z07:00",
		}
		for _, layout := range layouts {
			if t, err := time.Parse(layout, *val); err == nil {
				return &t, layout == "2006-01-02", nil
			}
		}
		return nil, false, fmt.Errorf("invalid date format: %s", *val)
	}

	var err error
	if d.From, d.FromDateOnly, err = parse(a.From); err != nil {
		return err
	}
	if d.To, d.ToDateOnly, err = parse(a.To); err != nil {
		return err
	}
	return nil
}

// LocationBBoxDTO represents a GPS bounding-box filter (legacy:
// server/internal/api/assetquery/types.go:275-281).
type LocationBBoxDTO struct {
	North float64 `json:"north" example:"37.9"`
	South float64 `json:"south" example:"37.7"`
	East  float64 `json:"east" example:"-122.3"`
	West  float64 `json:"west" example:"-122.5"`
}

// MediaItemFilterDTO filters on logical media-item facts (legacy:
// server/internal/api/assetquery/types.go:302-305). The old Composition was
// the named string MediaComposition; its schema is a string's.
type MediaItemFilterDTO struct {
	Composition *string `json:"composition,omitempty" example:"jpeg_raw" enum:"contains_raw,jpeg_raw,raw_unpaired,no_raw,live_photo"`
}

// StackFilterDTO filters on presentation-stack membership (legacy:
// server/internal/api/assetquery/types.go:307-312). The old Membership was
// the named string StackMembership; its schema is a string's.
type StackFilterDTO struct {
	Membership *string  `json:"membership,omitempty" example:"stacked" enum:"stacked,unstacked"`
	Kinds      []string `json:"kinds,omitempty" enum:"burst,manual"`
}

// AssetFilterDTO represents comprehensive filtering options (legacy:
// server/internal/api/assetquery/types.go:314-343).
type AssetFilterDTO struct {
	RepositoryID *string             `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	EventID      *string             `json:"event_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	AlbumID      *int                `json:"album_id,omitempty" example:"123"`
	Type         *string             `json:"type,omitempty" example:"PHOTO" enum:"PHOTO,VIDEO,AUDIO"`
	Types        []string            `json:"types,omitempty" example:"PHOTO,VIDEO"` // Multiple asset types
	OwnerID      *int32              `json:"owner_id,omitempty" example:"123"`
	MediaItem    *MediaItemFilterDTO `json:"media_item,omitempty"`
	Stack        *StackFilterDTO     `json:"stack,omitempty"`
	Rating       *int                `json:"rating,omitempty" example:"5" minimum:"0" maximum:"5"`
	Liked        *bool               `json:"liked,omitempty" example:"true"`
	Filename     *FilenameFilterDTO  `json:"filename,omitempty"`
	Date         *DateRangeDTO       `json:"date,omitempty"`
	// LifecycleState selects Assets in one lifecycle state; omitted means
	// active. The Trash lists "trashed" and the Missing view "missing".
	LifecycleState *string          `json:"lifecycle_state,omitempty" enum:"active,missing,trashed" example:"active"`
	CameraModel    *string          `json:"camera_model,omitempty" example:"Canon EOS R5"`
	Lens           *string          `json:"lens,omitempty" example:"EF 50mm f/1.8"`
	Location       *LocationBBoxDTO `json:"location,omitempty"`
	PlaceKey       *string          `json:"place_key,omitempty" example:"eyJuIjoia3lvdG8iLCJyIjoia3lvdG8iLCJjIjoiamFwYW4ifQ"`
	// RegionID selects the Assets of a region of the map of meaning.
	RegionID   *string  `json:"region_id,omitempty" doc:"A region of the map of meaning (/lumen/map), those inside it included" example:"550e8400-e29b-41d4-a716-446655440000"`
	TagName    *string  `json:"tag_name,omitempty" example:"document"`
	TagSource  *string  `json:"tag_source,omitempty" example:"zeroshot"`
	TagNames   []string `json:"tag_names,omitempty"`
	PersonID   *int32   `json:"person_id,omitempty" example:"42"`
	FolderPath *string  `json:"folder_path,omitempty" example:"inbox/2026/05"`
	// FolderRecursive controls whether FolderPath matches descendants (default true) or direct contents only.
	FolderRecursive *bool `json:"folder_recursive,omitempty" example:"true"`
}

// Personal is whether the filter names an Event or a region of a map of
// meaning. Both are one person's: a listing by either reads the caller's own
// Assets, an administrator's included.
func (f AssetFilterDTO) Personal() bool {
	named := func(v *string) bool { return v != nil && strings.TrimSpace(*v) != "" }
	return named(f.EventID) || named(f.RegionID)
}

// SearchAssetsRequestDTO represents the request structure for searching
// assets (legacy: server/internal/api/assetquery/types.go:345-361).
type SearchAssetsRequestDTO struct {
	Query            string         `json:"query,omitempty" example:"red bird on branch"`
	SimilarToAssetID *string        `json:"similar_to_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Filter           AssetFilterDTO `json:"filter,omitempty"`
	SortBy           string         `json:"sort_by,omitempty" example:"date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone   string         `json:"viewer_timezone,omitempty" example:"America/New_York"`
	Pagination       PaginationDTO  `json:"pagination"`
	EnhancementMode  string         `json:"enhancement_mode,omitempty" example:"auto" enum:"auto,off,only"`
	TopResultsLimit  int            `json:"top_results_limit,omitempty" example:"200" minimum:"1" maximum:"200"`
	// StackMode is no longer part of the search contract: search results are
	// always flat by media item. The field only remains bindable so handlers
	// can reject requests that still send it.
	StackMode string `json:"stack_mode,omitempty" hidden:"true"`
	Debug     bool   `json:"debug,omitempty"`
}

// SearchTopResultsMetaDTO describes the top results of a search (legacy:
// server/internal/api/assetquery/types.go:363-372).
type SearchTopResultsMetaDTO struct {
	Enabled           bool                              `json:"enabled"`
	Degraded          bool                              `json:"degraded"`
	Reason            string                            `json:"reason,omitempty" example:"runtime_unavailable"`
	SourceTypes       httpapi.List[string]              `json:"source_types" example:"embedding,ocr,place"`
	CandidateCount    int                               `json:"candidate_count,omitempty"`
	CandidatePoolSize int                               `json:"candidate_pool_size,omitempty"`
	Sources           httpapi.List[SearchSourceMetaDTO] `json:"sources,omitempty"`
	Debug             httpapi.List[SearchDebugItemDTO]  `json:"debug,omitempty"`
}

// SearchSourceMetaDTO is one source of the top results (legacy:
// server/internal/api/assetquery/types.go:374-380).
type SearchSourceMetaDTO struct {
	Type           string  `json:"type"`
	Weight         float64 `json:"weight"`
	CandidateCount int     `json:"candidate_count"`
	DurationMs     int64   `json:"duration_ms"`
	Error          string  `json:"error,omitempty"`
}

// SearchDebugContributionDTO is one source's contribution to a debugged
// item's score (legacy: server/internal/api/assetquery/types.go:382-387).
type SearchDebugContributionDTO struct {
	Rank     int     `json:"rank"`
	Weight   float64 `json:"weight"`
	RRFScore float64 `json:"rrf_score"`
	RawScore float64 `json:"raw_score"`
}

// SearchDebugItemDTO is one debugged item of the top results (legacy:
// server/internal/api/assetquery/types.go:389-393).
type SearchDebugItemDTO struct {
	AssetID       string                                `json:"asset_id"`
	Score         float64                               `json:"score"`
	Contributions map[string]SearchDebugContributionDTO `json:"contributions"`
}

// PaginationDTO represents pagination options for list queries (legacy:
// server/internal/api/assetquery/types.go:395-399).
type PaginationDTO struct {
	Limit  int `json:"limit" required:"false" example:"20" minimum:"1" maximum:"100"`
	Offset int `json:"offset" required:"false" example:"0" minimum:"0"`
}

// AssetQueryRequestDTO is the unified request for listing, searching and
// filtering assets (legacy: server/internal/api/assetquery/types.go:401-410).
type AssetQueryRequestDTO struct {
	Query          string         `json:"query,omitempty" example:"sunset photo"`                            // Search keyword (optional)
	SearchType     string         `json:"search_type,omitempty" example:"filename" enum:"filename,semantic"` // "filename" (default) | "semantic"
	Filter         AssetFilterDTO `json:"filter,omitempty"`                                                  // Unified filter options
	SortBy         string         `json:"sort_by,omitempty" example:"date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone string         `json:"viewer_timezone,omitempty" example:"America/New_York"`
	StackMode      string         `json:"stack_mode,omitempty" example:"collapsed" enum:"collapsed,expanded"`
	Pagination     PaginationDTO  `json:"pagination" required:"false"` // limit, offset; absent is the first page of 20
}

// MediaCompositionDTO summarizes a media item's component files for badges
// (legacy: server/internal/api/assetquery/types.go:412-419).
type MediaCompositionDTO struct {
	ComponentCount int  `json:"component_count" example:"2"`
	HasRAW         bool `json:"has_raw" example:"true"`
	HasJPEG        bool `json:"has_jpeg" example:"true"`
	HasEdited      bool `json:"has_edited" example:"false"`
	HasLiveMotion  bool `json:"has_live_motion" example:"false"`
}

// BrowseMediaItemDTO is one logical media item in a browse response (legacy:
// server/internal/api/assetquery/types.go:421-430).
type BrowseMediaItemDTO struct {
	MediaItemID  string              `json:"media_item_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	MediaKind    string              `json:"media_kind" example:"photo" enum:"photo,video,audio"`
	PrimaryAsset AssetDTO            `json:"primary_asset"`
	Composition  MediaCompositionDTO `json:"composition"`
	Stack        *StackPreviewDTO    `json:"stack,omitempty"`
}

// BrowseStackMemberDTO references one stack member at media-item granularity
// (legacy: server/internal/api/assetquery/types.go:432-436).
type BrowseStackMemberDTO struct {
	MediaItemID    string `json:"media_item_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	PrimaryAssetID string `json:"primary_asset_id" example:"550e8400-e29b-41d4-a716-446655440001"`
}

// BrowseStackDTO is a collapsed presentation-stack row (legacy:
// server/internal/api/assetquery/types.go:438-447).
type BrowseStackDTO struct {
	StackID        string                             `json:"stack_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	StackKind      string                             `json:"stack_kind" example:"burst" enum:"burst,manual"`
	Cover          BrowseMediaItemDTO                 `json:"cover"`
	Members        httpapi.List[BrowseStackMemberDTO] `json:"members"`
	MatchedMembers httpapi.List[BrowseStackMemberDTO] `json:"matched_members,omitempty"`
}

// BrowseItemDTO is one gallery row (legacy:
// server/internal/api/assetquery/types.go:449-457).
type BrowseItemDTO struct {
	Type      string              `json:"type" example:"media_item" enum:"media_item,stack"`
	ID        string              `json:"id" example:"media:550e8400-e29b-41d4-a716-446655440000"`
	MediaItem *BrowseMediaItemDTO `json:"media_item,omitempty"`
	Stack     *BrowseStackDTO     `json:"stack,omitempty"`
	BestTsMs  *int32              `json:"best_ts_ms,omitempty" example:"12500"`
}
