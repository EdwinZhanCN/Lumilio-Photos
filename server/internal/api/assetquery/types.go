package assetquery

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"server/internal/assets"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"
	"server/internal/species"

	"github.com/danielgtaylor/huma/v2"
)

// AssetDTO represents an asset
type AssetDTO struct {
	AssetID              string     `json:"asset_id"`
	OwnerID              *int32     `json:"owner_id"`
	ContentID            string     `json:"content_id"`
	Type                 string     `json:"type"`
	OriginalFilename     string     `json:"original_filename"`
	MimeType             string     `json:"mime_type"`
	FileSize             *int64     `json:"file_size,omitempty"`
	Hash                 *string    `json:"hash,omitempty"`
	Width                *int32     `json:"width"`
	Height               *int32     `json:"height"`
	Duration             *float64   `json:"duration"`
	UploadTime           time.Time  `json:"upload_time"`
	TakenTime            *time.Time `json:"taken_time,omitempty"`
	CaptureOffsetMinutes *int16     `json:"capture_offset_minutes,omitempty"`
	GPSLatitude          *float64   `json:"gps_latitude,omitempty"`
	GPSLongitude         *float64   `json:"gps_longitude,omitempty"`
	Rating               *int32     `json:"rating,omitempty"`
	Liked                *bool      `json:"liked,omitempty"`
	// LifecycleState is derived from the Asset's files: active while any is
	// present, missing while any is missing, trashed when all are in the
	// repository trash.
	LifecycleState     string                          `json:"lifecycle_state" enum:"active,missing,trashed"`
	Metadata           assetmeta.SpecificMetadata      `json:"specific_metadata"`
	Status             AssetStatusDTO                  `json:"status"`
	SpeciesPredictions []species.SpeciesPredictionMeta `json:"species_predictions,omitempty"`
	// Stack fields (populated when stack mode is enabled)
	Stack *StackPreviewDTO `json:"stack,omitempty"`
}

// TransformSchema documents specific_metadata as the photo, video, or audio
// metadata object it holds ([SpecificMetadataSchema]).
func (AssetDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["specific_metadata"] = SpecificMetadataSchema(r)
	return s
}

// SpecificMetadataSchema is the schema of a specific_metadata field: one of
// the photo, video, or audio metadata objects. Its Go type is raw JSON,
// which Huma would otherwise render as a base64 string.
func SpecificMetadataSchema(r huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeObject,
		OneOf: []*huma.Schema{
			r.Schema(reflect.TypeFor[assetmeta.PhotoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[assetmeta.VideoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[assetmeta.AudioSpecificMetadata](), true, ""),
		},
	}
}

// AssetStatusDTO is an asset's processing state as the product shows it:
// processing while any pipeline stage is outstanding, failed once a stage has
// stopped with a terminal error, completed when every stage is done. A tile
// waits for the picture of a processing asset and marks a failed one.
type AssetStatusDTO struct {
	State string `json:"state" enum:"processing,completed,failed" example:"processing"`
}

const (
	AssetStateProcessing = "processing"
	AssetStateCompleted  = "completed"
	AssetStateFailed     = "failed"
)

// ToAssetStatusDTO reads the catalog's status column. Any value it cannot
// read as one of the three states counts as processing, so a tile keeps
// waiting rather than showing a failure the catalog never recorded.
func ToAssetStatusDTO(raw dbtypes.JSON) AssetStatusDTO {
	var stored struct {
		State string `json:"state"`
	}
	if unmarshalJSONColumn(raw, &stored) {
		switch stored.State {
		case AssetStateCompleted, AssetStateFailed, AssetStateProcessing:
			return AssetStatusDTO{State: stored.State}
		}
	}
	return AssetStatusDTO{State: AssetStateProcessing}
}

type AssetGroupDTO struct {
	Key    string     `json:"key" example:"date:today"`
	Assets []AssetDTO `json:"assets"`
}

// ToAssetDTO maps an Asset to its wire shape. The file size and hash are
// left out: only the detail view sets them.
func ToAssetDTO(a assets.Asset) AssetDTO {
	var takenTime *time.Time
	if a.TakenTime != nil {
		t := *a.TakenTime
		takenTime = &t
	}
	var width *int32
	if a.Width != nil {
		value := int32(*a.Width)
		width = &value
	}
	var height *int32
	if a.Height != nil {
		value := int32(*a.Height)
		height = &value
	}
	var captureOffsetMinutes *int16
	if a.CaptureOffsetMinutes != nil {
		value := int16(*a.CaptureOffsetMinutes)
		captureOffsetMinutes = &value
	}
	var rating *int32
	if a.Rating != nil {
		value := int32(*a.Rating)
		rating = &value
	}
	liked := a.Liked
	return AssetDTO{
		AssetID:              a.AssetID.String(),
		OwnerID:              a.OwnerID,
		ContentID:            a.ContentID.String(),
		Type:                 a.Type,
		OriginalFilename:     a.OriginalFilename,
		MimeType:             a.MimeType,
		Width:                width,
		Height:               height,
		Duration:             a.Duration,
		UploadTime:           a.UploadTime,
		TakenTime:            takenTime,
		CaptureOffsetMinutes: captureOffsetMinutes,
		GPSLatitude:          a.GPSLatitude,
		GPSLongitude:         a.GPSLongitude,
		Rating:               rating,
		Liked:                &liked,
		LifecycleState:       a.LifecycleState,
		Metadata:             a.SpecificMetadata,
		Status:               ToAssetStatusDTO(a.Status),
	}
}

// RowToAssetDTO maps a catalog Asset row that a capability without an Asset
// type of its own still answers
// ([server/internal/duplicates.Service.MemberAssets]) through [ToAssetDTO].
// It goes once that capability speaks its own types (B13i).
func RowToAssetDTO(row repo.Asset) AssetDTO {
	asset := assets.Asset{
		AssetID:              row.AssetID,
		OwnerID:              row.OwnerID,
		ContentID:            row.ContentID,
		Type:                 row.Type,
		OriginalFilename:     row.OriginalFilename,
		MimeType:             row.MimeType,
		Width:                row.Width,
		Height:               row.Height,
		Duration:             row.Duration,
		CaptureOffsetMinutes: row.CaptureOffsetMinutes,
		GPSLatitude:          row.GpsLatitude,
		GPSLongitude:         row.GpsLongitude,
		Rating:               row.Rating,
		Liked:                row.Liked,
		LifecycleState:       row.LifecycleState,
		SpecificMetadata:     row.SpecificMetadata,
		Status:               row.Status,
	}
	if row.UploadTime.Valid {
		asset.UploadTime = row.UploadTime.Time
	}
	if row.TakenTime.Valid {
		taken := row.TakenTime.Time
		asset.TakenTime = &taken
	}
	return ToAssetDTO(asset)
}

func unmarshalJSONColumn(value any, target any) bool {
	var raw []byte
	switch typed := value.(type) {
	case nil:
		return false
	case []byte:
		raw = typed
	case string:
		raw = []byte(typed)
	case dbtypes.JSON:
		raw = []byte(typed)
	default:
		return false
	}
	return len(raw) > 0 && json.Unmarshal(raw, target) == nil
}

type QueryAssetsResponseDTO struct {
	Items           []BrowseItemDTO `json:"items,omitempty"`
	TotalVisible    *int            `json:"total_visible,omitempty" example:"120"`
	TotalMediaItems *int            `json:"total_media_items,omitempty" example:"150"`
	TotalFiles      *int            `json:"total_files,omitempty" example:"213"`
	StackMode       string          `json:"stack_mode,omitempty" example:"collapsed" enum:"collapsed,expanded"`
	Limit           int             `json:"limit" example:"20"`
	Offset          int             `json:"offset" example:"0"`
}

// SearchAssetsResponseDTO represents the response structure for searching assets
type SearchAssetsResponseDTO struct {
	TopItems               []BrowseItemDTO         `json:"top_items,omitempty"`
	TopResultsMeta         SearchTopResultsMetaDTO `json:"top_results_meta"`
	ResultItems            []BrowseItemDTO         `json:"result_items,omitempty"`
	ResultsTotalVisible    *int                    `json:"results_total_visible,omitempty" example:"120"`
	ResultsTotalMediaItems *int                    `json:"results_total_media_items,omitempty" example:"150"`
	Limit                  int                     `json:"limit" example:"20"`
	Offset                 int                     `json:"offset" example:"0"`
}

// MessageResponseDTO represents a simple message response
type MessageResponseDTO struct {
	Message string `json:"message" example:"Operation completed successfully"`
}

// FilenameFilterDTO represents filename filtering options
type FilenameFilterDTO struct {
	Value    string `json:"value" required:"false" example:"IMG_"`
	Operator string `json:"operator" required:"false" example:"starts_with" enum:"contains,matches,starts_with,ends_with"`
}

// UnmarshalJSON accepts the current operator field and the legacy mode field.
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

// DateRangeDTO represents a date range filter
type DateRangeDTO struct {
	From         *time.Time `json:"from,omitempty"`
	To           *time.Time `json:"to,omitempty"`
	FromDateOnly bool       `json:"-"`
	ToDateOnly   bool       `json:"-"`
}

// UnmarshalJSON supports parsing both date-only (YYYY-MM-DD) and RFC3339 timestamps.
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

// LocationBBoxDTO represents a GPS bounding-box filter.
type LocationBBoxDTO struct {
	North float64 `json:"north" example:"37.9"`
	South float64 `json:"south" example:"37.7"`
	East  float64 `json:"east" example:"-122.3"`
	West  float64 `json:"west" example:"-122.5"`
}

// MediaComposition filters media items by their component-file makeup
// (derived from the media_item_browse_facts view, never from single files).
type MediaComposition string

const (
	MediaCompositionContainsRAW MediaComposition = "contains_raw"
	MediaCompositionJPEGRAW     MediaComposition = "jpeg_raw"
	MediaCompositionRAWUnpaired MediaComposition = "raw_unpaired"
	MediaCompositionNoRAW       MediaComposition = "no_raw"
	MediaCompositionLivePhoto   MediaComposition = "live_photo"
)

// StackMembership filters media items by presentation-stack membership.
type StackMembership string

const (
	StackMembershipStacked   StackMembership = "stacked"
	StackMembershipUnstacked StackMembership = "unstacked"
)

// MediaItemFilterDTO filters on logical media-item facts.
type MediaItemFilterDTO struct {
	Composition *MediaComposition `json:"composition,omitempty" example:"jpeg_raw" enum:"contains_raw,jpeg_raw,raw_unpaired,no_raw,live_photo"`
}

// StackFilterDTO filters on presentation-stack membership. Non-empty Kinds
// implies stacked; membership=unstacked with non-empty Kinds is rejected.
type StackFilterDTO struct {
	Membership *StackMembership `json:"membership,omitempty" example:"stacked" enum:"stacked,unstacked"`
	Kinds      []string         `json:"kinds,omitempty" enum:"burst,manual"`
}

// AssetFilterDTO represents comprehensive filtering options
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
	TagName        *string          `json:"tag_name,omitempty" example:"document"`
	TagSource      *string          `json:"tag_source,omitempty" example:"zeroshot"`
	TagNames       []string         `json:"tag_names,omitempty"`
	PersonID       *int32           `json:"person_id,omitempty" example:"42"`
	FolderPath     *string          `json:"folder_path,omitempty" example:"inbox/2026/05"`
	// FolderRecursive controls whether FolderPath matches descendants (default true) or direct contents only.
	FolderRecursive *bool `json:"folder_recursive,omitempty" example:"true"`
}

// SearchAssetsRequestDTO represents the request structure for searching assets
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

type SearchTopResultsMetaDTO struct {
	Enabled           bool                  `json:"enabled"`
	Degraded          bool                  `json:"degraded"`
	Reason            string                `json:"reason,omitempty" example:"runtime_unavailable"`
	SourceTypes       []string              `json:"source_types" example:"embedding,ocr,place"`
	CandidateCount    int                   `json:"candidate_count,omitempty"`
	CandidatePoolSize int                   `json:"candidate_pool_size,omitempty"`
	Sources           []SearchSourceMetaDTO `json:"sources,omitempty"`
	Debug             []SearchDebugItemDTO  `json:"debug,omitempty"`
}

type SearchSourceMetaDTO struct {
	Type           string  `json:"type"`
	Weight         float64 `json:"weight"`
	CandidateCount int     `json:"candidate_count"`
	DurationMs     int64   `json:"duration_ms"`
	Error          string  `json:"error,omitempty"`
}

type SearchDebugContributionDTO struct {
	Rank     int     `json:"rank"`
	Weight   float64 `json:"weight"`
	RRFScore float64 `json:"rrf_score"`
	RawScore float64 `json:"raw_score"`
}

type SearchDebugItemDTO struct {
	AssetID       string                                `json:"asset_id"`
	Score         float64                               `json:"score"`
	Contributions map[string]SearchDebugContributionDTO `json:"contributions"`
}

// PaginationDTO represents pagination options for list queries
type PaginationDTO struct {
	Limit  int `json:"limit" required:"false" example:"20" minimum:"1" maximum:"100"`
	Offset int `json:"offset" required:"false" example:"0" minimum:"0"`
}

// AssetQueryRequestDTO is the unified request for listing/searching/filtering assets
// This replaces the separate ListAssets, FilterAssets, and SearchAssets endpoints
type AssetQueryRequestDTO struct {
	Query          string         `json:"query,omitempty" example:"sunset photo"`                            // Search keyword (optional)
	SearchType     string         `json:"search_type,omitempty" example:"filename" enum:"filename,semantic"` // "filename" (default) | "semantic"
	Filter         AssetFilterDTO `json:"filter,omitempty"`                                                  // Unified filter options
	SortBy         string         `json:"sort_by,omitempty" example:"date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone string         `json:"viewer_timezone,omitempty" example:"America/New_York"`
	StackMode      string         `json:"stack_mode,omitempty" example:"collapsed" enum:"collapsed,expanded"`
	Pagination     PaginationDTO  `json:"pagination" required:"false"` // limit, offset; absent is the first page of 20
}

// MediaCompositionDTO summarizes a media item's component files for badges.
type MediaCompositionDTO struct {
	ComponentCount int  `json:"component_count" example:"2"`
	HasRAW         bool `json:"has_raw" example:"true"`
	HasJPEG        bool `json:"has_jpeg" example:"true"`
	HasEdited      bool `json:"has_edited" example:"false"`
	HasLiveMotion  bool `json:"has_live_motion" example:"false"`
}

// BrowseMediaItemDTO is one logical media item in a browse response: the
// primary asset carries the render payload, Composition describes the
// component files, Stack locates the item's presentation stack (nil when
// unstacked).
type BrowseMediaItemDTO struct {
	MediaItemID  string              `json:"media_item_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	MediaKind    string              `json:"media_kind" example:"photo" enum:"photo,video,audio"`
	PrimaryAsset AssetDTO            `json:"primary_asset"`
	Composition  MediaCompositionDTO `json:"composition"`
	Stack        *StackPreviewDTO    `json:"stack,omitempty"`
}

// BrowseStackMemberDTO references one stack member at media-item granularity.
type BrowseStackMemberDTO struct {
	MediaItemID    string `json:"media_item_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	PrimaryAssetID string `json:"primary_asset_id" example:"550e8400-e29b-41d4-a716-446655440001"`
}

// BrowseStackDTO is a collapsed presentation-stack row. Members is the full
// visible membership in stack order; MatchedMembers lists members matching
// the current query.
type BrowseStackDTO struct {
	StackID        string                 `json:"stack_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	StackKind      string                 `json:"stack_kind" example:"burst" enum:"burst,manual"`
	Cover          BrowseMediaItemDTO     `json:"cover"`
	Members        []BrowseStackMemberDTO `json:"members"`
	MatchedMembers []BrowseStackMemberDTO `json:"matched_members,omitempty"`
}

// BrowseItemDTO is one gallery row. Exactly one of MediaItem and Stack is
// set, matching Type. ID is "media:<media_item_id>" or "stack:<stack_id>".
type BrowseItemDTO struct {
	Type      string              `json:"type" example:"media_item" enum:"media_item,stack"`
	ID        string              `json:"id" example:"media:550e8400-e29b-41d4-a716-446655440000"`
	MediaItem *BrowseMediaItemDTO `json:"media_item,omitempty"`
	Stack     *BrowseStackDTO     `json:"stack,omitempty"`
	BestTsMs  *int32              `json:"best_ts_ms,omitempty" example:"12500"`
}
