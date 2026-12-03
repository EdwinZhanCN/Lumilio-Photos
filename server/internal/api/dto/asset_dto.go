package dto

import (
	"encoding/json"
	"fmt"
	"reflect"
	"time"

	"server/internal/api/problem"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"

	"github.com/danielgtaylor/huma/v2"
)

// UploadAssetRequestDTO represents the request structure for asset upload
type UploadAssetRequestDTO struct {
	RepositoryID string `form:"repository_id" binding:"omitempty,uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// BatchUploadRequestDTO represents the request structure for batch upload
type BatchUploadRequestDTO struct {
	RepositoryID string `form:"repository_id" binding:"omitempty,uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// UploadResponseDTO represents the response structure for file upload
type UploadResponseDTO struct {
	ReceiptID   string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	Status      string `json:"status" example:"processing"`
	FileName    string `json:"file_name" example:"photo.jpg"`
	Size        int64  `json:"size" example:"1048576"`
	ContentHash string `json:"content_hash" example:"abcd1234567890"`
	Message     string `json:"message" example:"File received and queued for processing"`
}

// BatchUploadResponseDTO represents the response structure for batch upload
type BatchUploadResponseDTO struct {
	Results []BatchUploadResultDTO `json:"results"`
}

// BatchUploadResultDTO represents a single result in a batch upload
type BatchUploadResultDTO struct {
	Success     bool               `json:"success"`
	SessionID   string             `json:"session_id,omitempty"`
	FileName    string             `json:"file_name,omitempty"`
	ContentHash string             `json:"content_hash"`
	ReceiptID   *string            `json:"receipt_id,omitempty"`
	Status      *string            `json:"status,omitempty"`
	Size        *int64             `json:"size,omitempty"`
	Message     *string            `json:"message,omitempty"`
	Problem     *problem.Reference `json:"problem,omitempty"`
}

// UploadPrecheckFileDTO is one candidate file in an upload precheck request.
// Hash is the client-computed BLAKE3 fingerprint, which for files over 100 MiB
// is the quick hash (little-endian size plus the first and last 1 MiB chunk).
// Size is matched alongside the hash so a quick-hash fingerprint cannot alias a
// file of a different length.
type UploadPrecheckFileDTO struct {
	Hash               string  `json:"hash" binding:"required" example:"abcd1234567890"`
	Size               int64   `json:"size" binding:"required" example:"1048576"`
	IsQuick            bool    `json:"is_quick" example:"true"`
	FingerprintVersion *string `json:"fingerprint_version,omitempty" example:"blake3-size-first-last-1m-v1"`
}

// UploadPrecheckRequestDTO is the body for POST /assets/precheck.
type UploadPrecheckRequestDTO struct {
	// RepositoryID is optional; the primary repository is used when it is empty,
	// mirroring the upload endpoints.
	RepositoryID string                  `json:"repository_id,omitempty" binding:"omitempty,uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
	Files        []UploadPrecheckFileDTO `json:"files" binding:"required,min=1,dive"`
}

// UploadPrecheckResultDTO reports possible existing content. Candidate is only
// a preflight hint; Duplicate remains false until server-side full-file
// verification and must never cause the client to skip transport.
type UploadPrecheckResultDTO struct {
	Hash      string  `json:"hash" example:"abcd1234567890"`
	Duplicate bool    `json:"duplicate" example:"true"`
	Candidate bool    `json:"candidate" example:"true"`
	AssetID   *string `json:"asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	FileName  *string `json:"file_name,omitempty" example:"photo.jpg"`
}

// UploadPrecheckResponseDTO is the response for POST /assets/precheck.
type UploadPrecheckResponseDTO struct {
	Results        []UploadPrecheckResultDTO `json:"results"`
	DuplicateCount int                       `json:"duplicate_count" example:"3"`
}

// UploadConfigResponseDTO represents the response structure for upload configuration
type UploadConfigResponseDTO struct {
	ChunkSize           int64 `json:"chunk_size"`
	MaxConcurrent       int   `json:"max_concurrent"`
	MemoryBuffer        int64 `json:"memory_buffer"`
	MergeConcurrency    int   `json:"merge_concurrency"`
	MaxInFlightRequests int   `json:"max_in_flight_requests"`
}

type CreateUploadSessionRequestDTO struct {
	SessionID         string `json:"session_id,omitempty" binding:"omitempty,uuid"`
	Filename          string `json:"filename" binding:"required"`
	TotalSize         int64  `json:"total_size" binding:"required,gte=1"`
	TotalChunks       int    `json:"total_chunks" binding:"required,gte=1"`
	ContentType       string `json:"content_type,omitempty"`
	RepositoryID      string `json:"repository_id,omitempty" binding:"omitempty,uuid"`
	ClientFingerprint string `json:"client_fingerprint,omitempty"`
}

type UploadSessionResponseDTO struct {
	SessionID      string  `json:"session_id"`
	Status         string  `json:"status"`
	TotalChunks    int     `json:"total_chunks"`
	ReceivedChunks []int   `json:"received_chunks"`
	BytesReceived  int64   `json:"bytes_received"`
	ReceiptID      *string `json:"receipt_id,omitempty"`
}

// SessionProgressDTO represents progress information for an upload session
type SessionProgressDTO struct {
	SessionID       string    `json:"session_id"`
	Filename        string    `json:"filename"`
	Status          string    `json:"status"`
	Progress        float64   `json:"progress"`
	Received        int       `json:"received_chunks"`
	Total           int       `json:"total_chunks"`
	BytesDone       int64     `json:"bytes_done"`
	BytesTotal      int64     `json:"bytes_total"`
	LastActivity    time.Time `json:"last_activity"`
	CompletedChunks []int     `json:"completed_chunks"`
}

// ProgressSummaryDTO represents summary information for all upload sessions
type ProgressSummaryDTO struct {
	TotalSessions   int     `json:"total_sessions"`
	ActiveSessions  int     `json:"active_sessions"`
	CompletedFiles  int     `json:"completed_files"`
	FailedSessions  int     `json:"failed_sessions"`
	OverallProgress float64 `json:"overall_progress"`
}

// UploadProgressResponseDTO represents the response structure for upload progress
type UploadProgressResponseDTO struct {
	Sessions []SessionProgressDTO `json:"sessions"`
	Summary  ProgressSummaryDTO   `json:"summary"`
}

// UploadOperationStatusDTO reports catalog-owned ingest receipt state. It is
// independent of the disposable queue database.
type UploadOperationStatusDTO struct {
	ReceiptID string             `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	FileName  string             `json:"file_name" example:"photo.jpg"`
	Status    string             `json:"status" example:"completed"`
	Terminal  bool               `json:"terminal" example:"true"`
	Success   bool               `json:"success" example:"true"`
	Problem   *problem.Reference `json:"problem,omitempty"`
}

type UploadOperationStatusResponseDTO struct {
	Operations []UploadOperationStatusDTO `json:"operations"`
}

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
	LifecycleState     string                          `json:"lifecycle_state" enums:"active,missing,trashed" enum:"active,missing,trashed"`
	Metadata           dbtypes.SpecificMetadata        `json:"specific_metadata" swaggertype:"object" oneOf:"dbtypes.PhotoSpecificMetadata,dbtypes.VideoSpecificMetadata,dbtypes.AudioSpecificMetadata"`
	Status             AssetStatusDTO                  `json:"status"`
	SpeciesPredictions []dbtypes.SpeciesPredictionMeta `json:"species_predictions,omitempty"`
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
			r.Schema(reflect.TypeFor[dbtypes.PhotoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[dbtypes.VideoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[dbtypes.AudioSpecificMetadata](), true, ""),
		},
	}
}

// AssetStatusDTO is an asset's processing state as the product shows it:
// processing while any pipeline stage is outstanding, failed once a stage has
// stopped with a terminal error, completed when every stage is done. A tile
// waits for the picture of a processing asset and marks a failed one.
type AssetStatusDTO struct {
	State string `json:"state" enums:"processing,completed,failed" enum:"processing,completed,failed" example:"processing"`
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

// ToAssetDTO converts a repo.Asset to AssetDTO
func ToAssetDTO(a repo.Asset) AssetDTO {
	id := a.AssetID.String()
	var uploadTime time.Time
	if a.UploadTime.Valid {
		uploadTime = a.UploadTime.Time
	}
	var takenTime *time.Time
	if a.TakenTime.Valid {
		t := a.TakenTime.Time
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
		AssetID:              id,
		OwnerID:              a.OwnerID,
		ContentID:            a.ContentID.String(),
		Type:                 a.Type,
		OriginalFilename:     a.OriginalFilename,
		MimeType:             a.MimeType,
		Width:                width,
		Height:               height,
		Duration:             a.Duration,
		UploadTime:           uploadTime,
		TakenTime:            takenTime,
		CaptureOffsetMinutes: captureOffsetMinutes,
		GPSLatitude:          a.GpsLatitude,
		GPSLongitude:         a.GpsLongitude,
		Rating:               rating,
		Liked:                &liked,
		LifecycleState:       a.LifecycleState,
		Metadata:             a.SpecificMetadata,
		Status:               ToAssetStatusDTO(a.Status),
	}
}

// TagSummaryDTO summarizes one tag's usage across the caller's accessible
// asset set. Distinct (tag_id, source) pairs are reported separately since a
// tag name can carry both manual and AI/system assignments.
type TagSummaryDTO struct {
	TagID        int32      `json:"tag_id" example:"42"`
	TagName      string     `json:"tag_name" example:"document"`
	Source       string     `json:"source,omitempty" example:"manual"`
	AssetCount   int64      `json:"asset_count" example:"37"`
	CoverAssetID *string    `json:"cover_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
}

// TagSummaryListResponseDTO is a browsable, count/cover-enriched tag list,
// distinct from the autocomplete-oriented TagListResponseDTO.
type TagSummaryListResponseDTO struct {
	Tags []TagSummaryDTO `json:"tags"`
}

// FolderSummaryDTO summarizes assets grouped under one immediate child
// folder of the requested parent path. FolderPath and DisplayName are
// repository-relative; absolute host paths are never exposed here.
type FolderSummaryDTO struct {
	RepositoryID   string     `json:"repository_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	RepositoryName string     `json:"repository_name" example:"Primary Repository"`
	FolderPath     string     `json:"folder_path" example:"inbox/2026/05"`
	DisplayName    string     `json:"display_name" example:"05"`
	Depth          int        `json:"depth" example:"3"`
	AssetCount     int64      `json:"asset_count" example:"128"`
	PhotoCount     int64      `json:"photo_count" example:"110"`
	VideoCount     int64      `json:"video_count" example:"18"`
	AudioCount     int64      `json:"audio_count" example:"0"`
	DateStart      *time.Time `json:"date_start,omitempty"`
	DateEnd        *time.Time `json:"date_end,omitempty"`
	CoverAssetID   *string    `json:"cover_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// FolderListResponseDTO is a browsable folder listing scoped to one parent path.
type FolderListResponseDTO struct {
	Folders    []FolderSummaryDTO `json:"folders"`
	ParentPath string             `json:"parent_path"`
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

// AssetListResponseDTO represents the response structure for asset listing
type AssetListResponseDTO struct {
	Assets []AssetDTO `json:"assets"`
	Total  *int       `json:"total,omitempty" example:"150"`
	Limit  int        `json:"limit" example:"20"`
	Offset int        `json:"offset" example:"0"`
}

type QueryAssetsResponseDTO struct {
	Items           []BrowseItemDTO `json:"items,omitempty"`
	TotalVisible    *int            `json:"total_visible,omitempty" example:"120"`
	TotalMediaItems *int            `json:"total_media_items,omitempty" example:"150"`
	TotalFiles      *int            `json:"total_files,omitempty" example:"213"`
	StackMode       string          `json:"stack_mode,omitempty" example:"collapsed" enums:"collapsed,expanded" enum:"collapsed,expanded"`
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

// DownloadAssetsRequestDTO represents a bulk original-file download request.
type DownloadAssetsRequestDTO struct {
	AssetIDs []string `json:"asset_ids" binding:"required" example:"550e8400-e29b-41d4-a716-446655440000,550e8400-e29b-41d4-a716-446655440001"`
}

// FeaturedAssetsResponseDTO represents curated featured photos for home/gallery use.
type FeaturedAssetsResponseDTO struct {
	Assets          []AssetDTO `json:"assets"`
	Count           int        `json:"count" example:"8"`
	CandidateCount  int        `json:"candidate_count" example:"240"`
	Seed            string     `json:"seed" example:"2026-02-10"`
	Strategy        string     `json:"strategy" example:"weighted_aes_v1"`
	GeneratedAtTime time.Time  `json:"generated_at_time" example:"2026-02-10T12:00:00Z"`
}

// AssetMapPointDTO represents a lightweight map point for photo location rendering.
type AssetMapPointDTO struct {
	AssetID          string     `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OriginalFilename string     `json:"original_filename" example:"IMG_1234.HEIC"`
	UploadTime       time.Time  `json:"upload_time" example:"2026-02-10T12:00:00Z"`
	TakenTime        *time.Time `json:"taken_time,omitempty" example:"2026-02-09T08:30:00Z"`
	GPSLatitude      float64    `json:"gps_latitude" example:"37.7749"`
	GPSLongitude     float64    `json:"gps_longitude" example:"-122.4194"`
}

// AssetMapPointListResponseDTO represents paginated lightweight photo map points.
type AssetMapPointListResponseDTO struct {
	Points []AssetMapPointDTO `json:"points"`
	Total  *int               `json:"total,omitempty" example:"1500"`
	Limit  int                `json:"limit" example:"1000"`
	Offset int                `json:"offset" example:"0"`
}

// MessageResponseDTO represents a simple message response
type MessageResponseDTO struct {
	Message string `json:"message" example:"Operation completed successfully"`
}

// AssetTypesResponseDTO represents the response structure for asset types
type AssetTypesResponseDTO struct {
	Types []dbtypes.AssetType `json:"types"`
}

// FilenameFilterDTO represents filename filtering options
type FilenameFilterDTO struct {
	Value    string `json:"value" required:"false" example:"IMG_"`
	Operator string `json:"operator" required:"false" example:"starts_with" enums:"contains,matches,starts_with,ends_with" enum:"contains,matches,starts_with,ends_with"`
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
	Composition *MediaComposition `json:"composition,omitempty" example:"jpeg_raw" enums:"contains_raw,jpeg_raw,raw_unpaired,no_raw,live_photo" enum:"contains_raw,jpeg_raw,raw_unpaired,no_raw,live_photo"`
}

// StackFilterDTO filters on presentation-stack membership. Non-empty Kinds
// implies stacked; membership=unstacked with non-empty Kinds is rejected.
type StackFilterDTO struct {
	Membership *StackMembership `json:"membership,omitempty" example:"stacked" enums:"stacked,unstacked" enum:"stacked,unstacked"`
	Kinds      []string         `json:"kinds,omitempty" enums:"burst,manual" enum:"burst,manual"`
}

// AssetFilterDTO represents comprehensive filtering options
type AssetFilterDTO struct {
	RepositoryID *string             `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	EventID      *string             `json:"event_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	AlbumID      *int                `json:"album_id,omitempty" example:"123"`
	Type         *string             `json:"type,omitempty" example:"PHOTO" enums:"PHOTO,VIDEO,AUDIO" enum:"PHOTO,VIDEO,AUDIO"`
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
	LifecycleState *string          `json:"lifecycle_state,omitempty" enums:"active,missing,trashed" enum:"active,missing,trashed" example:"active"`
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

// FilterAssetsRequestDTO represents the request structure for filtering assets
type FilterAssetsRequestDTO struct {
	Filter AssetFilterDTO `json:"filter"`
	Limit  int            `json:"limit" example:"20" minimum:"1" maximum:"100"`
	Offset int            `json:"offset" example:"0" minimum:"0"`
}

// SearchAssetsRequestDTO represents the request structure for searching assets
type SearchAssetsRequestDTO struct {
	Query            string         `json:"query,omitempty" example:"red bird on branch"`
	SimilarToAssetID *string        `json:"similar_to_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	Filter           AssetFilterDTO `json:"filter,omitempty"`
	SortBy           string         `json:"sort_by,omitempty" example:"date_captured" enums:"recently_added,date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone   string         `json:"viewer_timezone,omitempty" example:"America/New_York"`
	Pagination       PaginationDTO  `json:"pagination"`
	EnhancementMode  string         `json:"enhancement_mode,omitempty" example:"auto" enums:"auto,off,only" enum:"auto,off,only"`
	TopResultsLimit  int            `json:"top_results_limit,omitempty" example:"200" minimum:"1" maximum:"200"`
	// StackMode is no longer part of the search contract: search results are
	// always flat by media item. The field only remains bindable so handlers
	// can reject requests that still send it.
	StackMode string `json:"stack_mode,omitempty" swaggerignore:"true"`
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

// OptionsResponseDTO represents the response for filter options
type OptionsResponseDTO struct {
	CameraModels []string `json:"camera_models"`
	Lenses       []string `json:"lenses"`
}

// BulkLikeUpdateDTO represents the result of a bulk like/unlike operation
// This DTO is returned by the bulk_like_assets tool and contains the summary
// of the operation, including success/failure counts and affected asset IDs.
type BulkLikeUpdateDTO struct {
	// Total number of assets in the batch
	Total int `json:"total" example:"100" minimum:"0"`

	// Number of successfully updated assets
	Success int `json:"success" example:"98" minimum:"0"`

	// Number of failed updates
	Failed int `json:"failed" example:"2" minimum:"0"`

	// List of asset IDs that failed to update (only present when Failed > 0)
	FailedAssetIDs []string `json:"failed_asset_ids,omitempty" example:"550e8400-e29b-41d4-a716-446655440000,660e8400-e29b-41d4-a716-446655440001"`

	// The like status that was applied (true = liked, false = unliked)
	Liked bool `json:"liked" example:"true"`

	// Action performed: "like" or "unlike"
	Action string `json:"action" example:"like" enums:"like,unlike" enum:"like,unlike"`

	// Reference ID for this result (can be used in subsequent tool calls)
	RefID string `json:"ref_id,omitempty" example:"ref_1234567890"`

	// Human-readable description
	Description string `json:"description" example:"Bulk like: 98/100 successful"`

	// Timestamp when the operation completed
	Timestamp string `json:"timestamp" example:"2026-01-18T19:34:00Z"`
}

// PaginationDTO represents pagination options for list queries
type PaginationDTO struct {
	Limit  int `json:"limit" required:"false" example:"20" minimum:"1" maximum:"100"`
	Offset int `json:"offset" required:"false" example:"0" minimum:"0"`
}

// AssetQueryRequestDTO is the unified request for listing/searching/filtering assets
// This replaces the separate ListAssets, FilterAssets, and SearchAssets endpoints
type AssetQueryRequestDTO struct {
	Query          string         `json:"query,omitempty" example:"sunset photo"`                                                      // Search keyword (optional)
	SearchType     string         `json:"search_type,omitempty" example:"filename" enums:"filename,semantic" enum:"filename,semantic"` // "filename" (default) | "semantic"
	Filter         AssetFilterDTO `json:"filter,omitempty"`                                                                            // Unified filter options
	SortBy         string         `json:"sort_by,omitempty" example:"date_captured" enums:"recently_added,date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone string         `json:"viewer_timezone,omitempty" example:"America/New_York"`
	StackMode      string         `json:"stack_mode,omitempty" example:"collapsed" enums:"collapsed,expanded" enum:"collapsed,expanded"`
	Pagination     PaginationDTO  `json:"pagination" required:"false"` // limit, offset; absent is the first page of 20
}

// AssetTimelineRequestDTO requests monthly timeline buckets and offsets for the
// current browse filter, sort order, stack mode, and viewer timezone.
type AssetTimelineRequestDTO struct {
	Query          string         `json:"query,omitempty" example:"sunset photo"`
	SearchType     string         `json:"search_type,omitempty" example:"filename" enums:"filename,semantic" enum:"filename,semantic"`
	Filter         AssetFilterDTO `json:"filter,omitempty"`
	SortBy         string         `json:"sort_by,omitempty" example:"date_captured" enums:"recently_added,date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone string         `json:"viewer_timezone,omitempty" example:"America/New_York"`
	StackMode      string         `json:"stack_mode,omitempty" example:"collapsed" enums:"collapsed,expanded" enum:"collapsed,expanded"`
}

// AssetTimelineBucketDTO summarizes one calendar month in the browse timeline.
type AssetTimelineBucketDTO struct {
	Month  string `json:"month" example:"2025-11"`
	Count  int    `json:"count" example:"142"`
	Offset int    `json:"offset" example:"0"`
}

// AssetTimelineResponseDTO returns monthly timeline buckets ordered newest-first.
type AssetTimelineResponseDTO struct {
	Buckets      []AssetTimelineBucketDTO `json:"buckets"`
	TotalVisible int                      `json:"total_visible" example:"1240"`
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
	MediaKind    string              `json:"media_kind" example:"photo" enums:"photo,video,audio" enum:"photo,video,audio"`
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
	StackKind      string                 `json:"stack_kind" example:"burst" enums:"burst,manual" enum:"burst,manual"`
	Cover          BrowseMediaItemDTO     `json:"cover"`
	Members        []BrowseStackMemberDTO `json:"members"`
	MatchedMembers []BrowseStackMemberDTO `json:"matched_members,omitempty"`
}

// BrowseItemDTO is one gallery row. Exactly one of MediaItem and Stack is
// set, matching Type. ID is "media:<media_item_id>" or "stack:<stack_id>".
type BrowseItemDTO struct {
	Type      string              `json:"type" example:"media_item" enums:"media_item,stack" enum:"media_item,stack"`
	ID        string              `json:"id" example:"media:550e8400-e29b-41d4-a716-446655440000"`
	MediaItem *BrowseMediaItemDTO `json:"media_item,omitempty"`
	Stack     *BrowseStackDTO     `json:"stack,omitempty"`
	BestTsMs  *int32              `json:"best_ts_ms,omitempty" example:"12500"`
}
