package dto

import (
	"encoding/json"
	"fmt"
	"time"

	"server/internal/api/problem"
	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
)

// UploadAssetRequestDTO represents the request structure for asset upload
type UploadAssetRequestDTO struct {
	RepositoryID string `form:"repository_id" binding:"omitempty,uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// BatchUploadRequestDTO represents the request structure for batch upload
type BatchUploadRequestDTO struct {
	RepositoryID string `form:"repository_id" binding:"omitempty,uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// ReprocessAssetRequestDTO represents the request structure for asset reprocessing
type ReprocessAssetRequestDTO struct {
	Tasks          []string `json:"tasks" binding:"omitempty" example:"analyze,derivatives,enrich"`
	ForceFullRetry bool     `json:"force_full_retry,omitempty" example:"false"`
}

// ReprocessAssetResponseDTO represents the response structure for asset reprocessing
type ReprocessAssetResponseDTO struct {
	AssetID   string `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	ReceiptID string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	Status    string `json:"status" example:"queued"`
	Message   string `json:"message" example:"Reprocessing request accepted"`
}

type RebuildAssetIndexesRequestDTO struct {
	RepositoryID string   `json:"repository_id,omitempty" binding:"omitempty,uuid" example:"550e8400-e29b-41d4-a716-446655440000"`
	Tasks        []string `json:"tasks,omitempty" example:"semantic,ocr"`
	Limit        int      `json:"limit,omitempty" minimum:"1" maximum:"500" example:"200"`
	MissingOnly  *bool    `json:"missing_only,omitempty" example:"true"`
	// ResetSemantic globally wipes all photo and video semantic vectors and
	// rebuilds both lanes from scratch. Use after switching the embedding model
	// (drop+refill) so no two models' vectors are mixed. Repository-scoped resets
	// are rejected; the semantic task must be included.
	ResetSemantic *bool `json:"reset_semantic,omitempty" example:"false"`
}

type RebuildAssetIndexesResponseDTO struct {
	Status         string   `json:"status" example:"queued"`
	Message        string   `json:"message" example:"Index rebuild job queued successfully"`
	ReceiptID      string   `json:"receipt_id,omitempty" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	RequestedTasks []string `json:"requested_tasks"`
	DisabledTasks  []string `json:"disabled_tasks,omitempty"`
	Limit          int      `json:"limit" example:"200"`
	MissingOnly    bool     `json:"missing_only" example:"true"`
	RepositoryID   *string  `json:"repository_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
}

// AssetIndexingRebuildStatusDTO reports one rebuild receipt. "completed" means
// every page was requested and every enrichment stage it requested applied;
// index coverage alone cannot distinguish that from an earlier rebuild.
type AssetIndexingRebuildStatusDTO struct {
	ReceiptID     string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	State         string `json:"state" enums:"pending,completed,failed" enum:"pending,completed,failed" example:"pending"`
	TerminalError string `json:"terminal_error,omitempty" example:"attempts_exhausted"`
}

type AssetIndexingTaskStatsDTO struct {
	IndexedCount int `json:"indexed_count" example:"1200"`
	QueuedJobs   int `json:"queued_jobs" example:"12"`
	TotalCount   int `json:"total_count" example:"2400"`
}

type AssetIndexingTaskSetStatsDTO struct {
	Semantic      AssetIndexingTaskStatsDTO `json:"semantic"`
	BioCLIP       AssetIndexingTaskStatsDTO `json:"bioclip"`
	OCR           AssetIndexingTaskStatsDTO `json:"ocr"`
	Face          AssetIndexingTaskStatsDTO `json:"face"`
	VideoSemantic AssetIndexingTaskStatsDTO `json:"video_semantic"`
}

type AssetIndexingStatsResponseDTO struct {
	PhotoTotal  int                          `json:"photo_total" example:"2400"`
	VideoTotal  int                          `json:"video_total" example:"120"`
	ReindexJobs int                          `json:"reindex_jobs" example:"1"`
	Tasks       AssetIndexingTaskSetStatsDTO `json:"tasks"`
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

func stringPtr(value string) *string {
	return &value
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

type AssetExifResponseDTO struct {
	AssetID string         `json:"asset_id"`
	ExifRaw map[string]any `json:"exif_raw" swaggertype:"object"`
}

type LumilioSidecarSourceDTO struct {
	OriginalFilename string  `json:"original_filename" example:"IMG_0001.jpg"`
	StoragePath      string  `json:"storage_path" example:"inbox/2026/05/IMG_0001.jpg"`
	MimeType         string  `json:"mime_type" example:"image/jpeg"`
	FileSize         int64   `json:"file_size" example:"1048576"`
	Hash             *string `json:"hash,omitempty" example:"abcd1234567890"`
	Width            *int32  `json:"width,omitempty" example:"6000"`
	Height           *int32  `json:"height,omitempty" example:"4000"`
}

type StudioEditCropDTO struct {
	X      float64 `json:"x" example:"0"`
	Y      float64 `json:"y" example:"0"`
	Width  float64 `json:"width" example:"1000"`
	Height float64 `json:"height" example:"800"`
}

type StudioEditAdjustmentsDTO struct {
	Exposure       float64            `json:"exposure" example:"0"`
	Contrast       float64            `json:"contrast" example:"0"`
	Highlights     float64            `json:"highlights" example:"0"`
	Shadows        float64            `json:"shadows" example:"0"`
	Whites         float64            `json:"whites" example:"0"`
	Blacks         float64            `json:"blacks" example:"0"`
	Temperature    float64            `json:"temperature" example:"0"`
	Tint           float64            `json:"tint" example:"0"`
	Vibrance       float64            `json:"vibrance" example:"0"`
	Saturation     float64            `json:"saturation" example:"0"`
	Clarity        float64            `json:"clarity" example:"0"`
	Sharpness      float64            `json:"sharpness" example:"0"`
	NoiseReduction float64            `json:"noiseReduction" example:"0"`
	Rotation       float64            `json:"rotation" example:"0"`
	FlipHorizontal bool               `json:"flipHorizontal" example:"false"`
	FlipVertical   bool               `json:"flipVertical" example:"false"`
	Crop           *StudioEditCropDTO `json:"crop,omitempty"`
}

// StudioCanvasPadDTO is padding around the photo, each side a fraction of the
// photo's SHORT edge so a landscape and a portrait frame carry equal weight.
type StudioCanvasPadDTO struct {
	Top    float64 `json:"top" example:"0"`
	Right  float64 `json:"right" example:"0"`
	Bottom float64 `json:"bottom" example:"0.18"`
	Left   float64 `json:"left" example:"0"`
}

// StudioCanvasBackgroundDTO fills the padded area. Kind selects which fields
// apply: "solid" uses color, "gradient" uses from/to/angle, and "frosted"
// reproduces the photo itself blurred (blur/brightness/overscan).
type StudioCanvasBackgroundDTO struct {
	Kind  string `json:"kind" example:"solid"`
	Color string `json:"color,omitempty" example:"#ffffff"`

	From  string  `json:"from,omitempty" example:"#ffffff"`
	To    string  `json:"to,omitempty" example:"#d4d4d4"`
	Angle float64 `json:"angle,omitempty" example:"180"`

	Blur       float64 `json:"blur,omitempty" example:"0.06"`
	Brightness float64 `json:"brightness,omitempty" example:"-0.16"`
	Overscan   float64 `json:"overscan,omitempty" example:"1.12"`
}

// StudioCanvasScrimDTO is a one-sided gradient wash over the photo that keeps
// overlaid text readable.
type StudioCanvasScrimDTO struct {
	Edge   string  `json:"edge" example:"bottom"`
	From   string  `json:"from" example:"rgba(0,0,0,0)"`
	To     string  `json:"to" example:"rgba(0,0,0,0.5)"`
	Height float64 `json:"height" example:"0.32"`
}

// StudioCanvasDTO is the border layer: how the photo is framed and what fills
// the space around it.
type StudioCanvasDTO struct {
	Pad         StudioCanvasPadDTO        `json:"pad"`
	Background  StudioCanvasBackgroundDTO `json:"background"`
	OuterRadius float64                   `json:"outerRadius" example:"0"`
	InnerRadius float64                   `json:"innerRadius" example:"0"`
	Scrim       *StudioCanvasScrimDTO     `json:"scrim,omitempty"`
	Vignette    float64                   `json:"vignette" example:"0"`
}

// StudioLayerShadowDTO offsets and blur are fractions of the composed output's
// width, like every other layer measurement.
type StudioLayerShadowDTO struct {
	Color   string  `json:"color" example:"#000000"`
	Opacity float64 `json:"opacity" example:"0.6"`
	Blur    float64 `json:"blur" example:"0.006"`
	OffsetX float64 `json:"offsetX" example:"0"`
	OffsetY float64 `json:"offsetY" example:"0.003"`
}

// StudioLayerFillDTO is a solid or gradient paint. Kind selects which fields
// apply.
type StudioLayerFillDTO struct {
	Kind    string  `json:"kind" example:"solid"`
	Color   string  `json:"color,omitempty" example:"#ffffff"`
	Opacity float64 `json:"opacity,omitempty" example:"1"`

	From        string  `json:"from,omitempty" example:"#ffffff"`
	To          string  `json:"to,omitempty" example:"#d2a05a"`
	Angle       float64 `json:"angle,omitempty" example:"90"`
	FromOpacity float64 `json:"fromOpacity,omitempty" example:"1"`
	ToOpacity   float64 `json:"toOpacity,omitempty" example:"1"`
}

// StudioTextFontDTO sizes are fractions of the composed output's width;
// tracking is an em fraction and lineHeight a multiplier.
type StudioTextFontDTO struct {
	Family     string  `json:"family" example:"Plus Jakarta Sans"`
	Weight     int     `json:"weight" example:"400"`
	Italic     bool    `json:"italic" example:"false"`
	Size       float64 `json:"size" example:"0.06"`
	Tracking   float64 `json:"tracking" example:"0"`
	LineHeight float64 `json:"lineHeight" example:"1.2"`
}

// StudioTextStrokeDTO width is a fraction of the composed output's width.
type StudioTextStrokeDTO struct {
	Color string  `json:"color" example:"#000000"`
	Width float64 `json:"width" example:"0.002"`
}

// StudioTextBackgroundPaddingDTO is padding around a text block, as fractions
// of the font size.
type StudioTextBackgroundPaddingDTO struct {
	Top    float64 `json:"top" example:"0.15"`
	Right  float64 `json:"right" example:"0.25"`
	Bottom float64 `json:"bottom" example:"0.15"`
	Left   float64 `json:"left" example:"0.25"`
}

// StudioTextBackgroundDTO is the block drawn behind a text layer.
type StudioTextBackgroundDTO struct {
	Fill    StudioLayerFillDTO             `json:"fill"`
	Padding StudioTextBackgroundPaddingDTO `json:"padding"`
}

// StudioLayerDTO is one composition layer.
//
// Text and logo layers share geometry, opacity, and shadow; `type` selects
// which of the remaining groups applies. They are modeled as one struct with
// optional members because OpenAPI 2 has no discriminated union, and splitting
// them into separate arrays would let a client reorder the two kinds
// independently — but draw order is exactly what the array encodes.
//
// x/y locate the layer's visual CENTER as fractions of the composed output.
type StudioLayerDTO struct {
	ID           string                `json:"id" example:"text-lz4k2p-1"`
	Type         string                `json:"type" example:"text"`
	X            float64               `json:"x" example:"0.5"`
	Y            float64               `json:"y" example:"0.9"`
	Rotation     float64               `json:"rotation" example:"0"`
	Opacity      float64               `json:"opacity" example:"1"`
	Shadow       *StudioLayerShadowDTO `json:"shadow,omitempty"`
	FromTemplate bool                  `json:"fromTemplate" example:"true"`

	// Text layers.
	Text          *string                  `json:"text,omitempty" example:"X-T5"`
	Font          *StudioTextFontDTO       `json:"font,omitempty"`
	TextCase      *string                  `json:"textCase,omitempty" example:"none"`
	Align         *string                  `json:"align,omitempty" example:"center"`
	Fill          *StudioLayerFillDTO      `json:"fill,omitempty"`
	Stroke        *StudioTextStrokeDTO     `json:"stroke,omitempty"`
	Background    *StudioTextBackgroundDTO `json:"background,omitempty"`
	Underline     *bool                    `json:"underline,omitempty" example:"false"`
	Strikethrough *bool                    `json:"strikethrough,omitempty" example:"false"`

	// Logo layers.
	Brand   *string  `json:"brand,omitempty" example:"fujifilm"`
	Variant *string  `json:"variant,omitempty" example:"wordmark"`
	Color   *string  `json:"color,omitempty" example:"#1a1a1a"`
	Size    *float64 `json:"size,omitempty" example:"0.12"`
}

// LumilioSidecarV1DTO is the durable record of a Studio edit.
//
// Adjustments operate on the source pixels. Canvas and Layers are the
// composition rendered around and on top of that result, never baked into it.
// Both composition fields are additive and optional, so a sidecar written
// before they existed is still a valid v1 document with no composition.
type LumilioSidecarV1DTO struct {
	Version     int                      `json:"version" example:"1"`
	AssetID     string                   `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Source      LumilioSidecarSourceDTO  `json:"source"`
	Adjustments StudioEditAdjustmentsDTO `json:"adjustments"`
	Canvas      *StudioCanvasDTO         `json:"canvas,omitempty"`
	Layers      []StudioLayerDTO         `json:"layers,omitempty"`
	UpdatedAt   time.Time                `json:"updated_at" example:"2026-05-26T10:00:00Z"`
}

type AssetSidecarResponseDTO struct {
	AssetID string              `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	Exists  bool                `json:"exists" example:"true"`
	Sidecar LumilioSidecarV1DTO `json:"sidecar"`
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

// AssetThumbnailDTO mirrors one entry of the `thumbnails` aggregate built by
// GetAssetWithRelations.
type AssetThumbnailDTO struct {
	ThumbnailID int64  `json:"thumbnail_id"`
	Size        string `json:"size"`
	MimeType    string `json:"mime_type"`
}

// AssetTagDTO mirrors one entry of the `tags` aggregate built by
// GetAssetWithRelations.
type AssetTagDTO struct {
	TagID      int32    `json:"tag_id"`
	TagName    string   `json:"tag_name"`
	Confidence *float64 `json:"confidence,omitempty"`
	// Source identifies who created the tag link, e.g. "manual" for
	// user-added tags or "zeroshot" for AI-generated ones. Manual tags are
	// the only ones the UI lets the user remove.
	Source *string `json:"source,omitempty"`
}

// AddAssetTagRequestDTO is the body for adding a manual tag to an asset.
type AddAssetTagRequestDTO struct {
	TagName string `json:"tag_name" binding:"required" example:"vacation"`
}

// AssetTagsResponseDTO is the list of tags attached to an asset.
type AssetTagsResponseDTO struct {
	Tags []AssetTagDTO `json:"tags"`
}

// TagDTO is a tag definition used for autocomplete/suggestions.
type TagDTO struct {
	TagID    int32  `json:"tag_id"`
	TagName  string `json:"tag_name"`
	Category string `json:"category,omitempty"`
}

// TagListResponseDTO is a flat list of tag definitions.
type TagListResponseDTO struct {
	Tags []TagDTO `json:"tags"`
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

// AssetAlbumRefDTO mirrors one entry of the `albums` aggregate built by
// GetAssetWithRelations.
type AssetAlbumRefDTO struct {
	AlbumID   int32      `json:"album_id"`
	AlbumName string     `json:"album_name"`
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// AssetOCRTextItemDTO mirrors one OCR text item produced by GetAssetWithRelations.
// BoundingBox is freeform JSON geometry and is left untyped.
type AssetOCRTextItemDTO struct {
	ID          int64           `json:"id"`
	TextContent string          `json:"text_content"`
	Confidence  *float64        `json:"confidence,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty" swaggertype:"object"`
	TextLength  *int32          `json:"text_length,omitempty"`
	AreaPixels  *float64        `json:"area_pixels,omitempty"`
}

// AssetOCRResultDTO mirrors the `ocr_result` object produced by
// GetAssetWithRelations when include_ocr is requested.
type AssetOCRResultDTO struct {
	ModelID          string                `json:"model_id"`
	TotalCount       *int32                `json:"total_count,omitempty"`
	ProcessingTimeMs *int32                `json:"processing_time_ms,omitempty"`
	CreatedAt        *time.Time            `json:"created_at,omitempty"`
	UpdatedAt        *time.Time            `json:"updated_at,omitempty"`
	TextItems        []AssetOCRTextItemDTO `json:"text_items"`
}

// assetOCRResultAggregate is the SQLite JSON-aggregate shape. Timestamps are
// stored as Unix microseconds and must be converted before constructing the
// RFC3339/time-based public DTO.
type assetOCRResultAggregate struct {
	ModelID          string                `json:"model_id"`
	TotalCount       *int32                `json:"total_count,omitempty"`
	ProcessingTimeMs *int32                `json:"processing_time_ms,omitempty"`
	CreatedAt        *int64                `json:"created_at,omitempty"`
	UpdatedAt        *int64                `json:"updated_at,omitempty"`
	TextItems        []AssetOCRTextItemDTO `json:"text_items"`
}

// AssetFaceItemDTO mirrors one detected face produced by GetAssetWithRelations.
// BoundingBox and Expression are freeform JSON and are left untyped.
type AssetFaceItemDTO struct {
	ID          int64           `json:"id"`
	FaceID      *string         `json:"face_id,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty" swaggertype:"object"`
	Confidence  *float64        `json:"confidence,omitempty"`
	AgeGroup    *string         `json:"age_group,omitempty"`
	Gender      *string         `json:"gender,omitempty"`
	Ethnicity   *string         `json:"ethnicity,omitempty"`
	Expression  *string         `json:"expression,omitempty"`
	IsPrimary   *bool           `json:"is_primary,omitempty"`
	ClusterID   *int32          `json:"cluster_id,omitempty"`
	ClusterName *string         `json:"cluster_name,omitempty"`
}

// assetFaceResultAggregate is the raw SQLite JSON shape of `face_result`:
// timestamps are Unix microseconds and `is_primary` is a 0/1 integer, neither
// of which decodes into the public DTO directly.
type assetFaceResultAggregate struct {
	ModelID          string                   `json:"model_id"`
	TotalFaces       *int32                   `json:"total_faces,omitempty"`
	ProcessingTimeMs *int32                   `json:"processing_time_ms,omitempty"`
	CreatedAt        *int64                   `json:"created_at,omitempty"`
	UpdatedAt        *int64                   `json:"updated_at,omitempty"`
	Faces            []assetFaceItemAggregate `json:"faces"`
}

type assetFaceItemAggregate struct {
	AssetFaceItemDTO
	IsPrimary *int64 `json:"is_primary,omitempty"`
}

// AssetFaceResultDTO mirrors the `face_result` object produced by
// GetAssetWithRelations when include_faces is requested.
type AssetFaceResultDTO struct {
	ModelID          string             `json:"model_id"`
	TotalFaces       *int32             `json:"total_faces,omitempty"`
	ProcessingTimeMs *int32             `json:"processing_time_ms,omitempty"`
	CreatedAt        *time.Time         `json:"created_at,omitempty"`
	UpdatedAt        *time.Time         `json:"updated_at,omitempty"`
	Faces            []AssetFaceItemDTO `json:"faces"`
}

// AssetDetailDTO is the typed response for GET /assets/{id}. It embeds the base
// AssetDTO and exposes the optional relations populated by the include_* query
// flags. Replaces the previous untyped map[string]interface{} response so the
// contract is honest and frontend access is type-safe.
type AssetDetailDTO struct {
	AssetDTO
	Thumbnails []AssetThumbnailDTO `json:"thumbnails,omitempty"`
	Tags       []AssetTagDTO       `json:"tags,omitempty"`
	Albums     []AssetAlbumRefDTO  `json:"albums,omitempty"`
	OcrResult  *AssetOCRResultDTO  `json:"ocr_result,omitempty"`
	FaceResult *AssetFaceResultDTO `json:"face_result,omitempty"`
}

// AssetDetailIncludes controls which optional relations ToAssetDetailDTO emits.
type AssetDetailIncludes struct {
	Thumbnails bool
	Tags       bool
	Albums     bool
	Species    bool
	OCR        bool
	Faces      bool
}

// ToAssetDetailDTO converts a GetAssetWithRelations row into a typed
// AssetDetailDTO, honoring the requested includes. Aggregate columns arrive as
// raw JSON ([]byte); malformed or empty blobs degrade to nil rather than erroring.
func ToAssetDetailDTO(r repo.GetAssetWithRelationsRow, inc AssetDetailIncludes) AssetDetailDTO {
	id := r.AssetID.String()
	var uploadTime time.Time
	if r.UploadTime.Valid {
		uploadTime = r.UploadTime.Time
	}
	var takenTime *time.Time
	if r.TakenTime.Valid {
		t := r.TakenTime.Time
		takenTime = &t
	}
	var width *int32
	if r.Width != nil {
		value := int32(*r.Width)
		width = &value
	}
	var height *int32
	if r.Height != nil {
		value := int32(*r.Height)
		height = &value
	}
	var captureOffsetMinutes *int16
	if r.CaptureOffsetMinutes != nil {
		value := int16(*r.CaptureOffsetMinutes)
		captureOffsetMinutes = &value
	}
	var rating *int32
	if r.Rating != nil {
		value := int32(*r.Rating)
		rating = &value
	}
	liked := r.Liked

	base := AssetDTO{
		AssetID:              id,
		OwnerID:              r.OwnerID,
		ContentID:            r.ContentID.String(),
		Type:                 r.Type,
		OriginalFilename:     r.OriginalFilename,
		MimeType:             r.MimeType,
		FileSize:             &r.FileSize,
		Hash:                 stringPtr(r.ContentHash),
		Width:                width,
		Height:               height,
		Duration:             r.Duration,
		UploadTime:           uploadTime,
		TakenTime:            takenTime,
		CaptureOffsetMinutes: captureOffsetMinutes,
		GPSLatitude:          r.GpsLatitude,
		GPSLongitude:         r.GpsLongitude,
		Rating:               rating,
		Liked:                &liked,
		LifecycleState:       r.LifecycleState,
		Metadata:             r.SpecificMetadata,
		Status:               ToAssetStatusDTO(r.Status),
	}

	if inc.Species {
		var preds []dbtypes.SpeciesPredictionMeta
		if unmarshalJSONColumn(r.SpeciesPredictions, &preds) {
			base.SpeciesPredictions = preds
		}
	}

	detail := AssetDetailDTO{AssetDTO: base}

	if inc.Thumbnails {
		var thumbs []AssetThumbnailDTO
		if unmarshalJSONColumn(r.Thumbnails, &thumbs) {
			detail.Thumbnails = thumbs
		}
	}
	if inc.Tags {
		var tags []AssetTagDTO
		if unmarshalJSONColumn(r.Tags, &tags) {
			detail.Tags = tags
		}
	}
	if inc.Albums {
		var albums []AssetAlbumRefDTO
		if unmarshalJSONColumn(r.Albums, &albums) {
			detail.Albums = albums
		}
	}
	if inc.OCR {
		var aggregate assetOCRResultAggregate
		if unmarshalJSONColumn(r.OcrResult, &aggregate) {
			detail.OcrResult = &AssetOCRResultDTO{
				ModelID:          aggregate.ModelID,
				TotalCount:       aggregate.TotalCount,
				ProcessingTimeMs: aggregate.ProcessingTimeMs,
				CreatedAt:        timeFromUnixMicro(aggregate.CreatedAt),
				UpdatedAt:        timeFromUnixMicro(aggregate.UpdatedAt),
				TextItems:        aggregate.TextItems,
			}
		}
	}
	if inc.Faces {
		var aggregate assetFaceResultAggregate
		if unmarshalJSONColumn(r.FaceResult, &aggregate) {
			faces := make([]AssetFaceItemDTO, len(aggregate.Faces))
			for i, item := range aggregate.Faces {
				faces[i] = item.AssetFaceItemDTO
				if item.IsPrimary != nil {
					primary := *item.IsPrimary != 0
					faces[i].IsPrimary = &primary
				}
			}
			detail.FaceResult = &AssetFaceResultDTO{
				ModelID:          aggregate.ModelID,
				TotalFaces:       aggregate.TotalFaces,
				ProcessingTimeMs: aggregate.ProcessingTimeMs,
				CreatedAt:        timeFromUnixMicro(aggregate.CreatedAt),
				UpdatedAt:        timeFromUnixMicro(aggregate.UpdatedAt),
				Faces:            faces,
			}
		}
	}

	return detail
}

func timeFromUnixMicro(value *int64) *time.Time {
	if value == nil {
		return nil
	}
	converted := time.UnixMicro(*value).UTC()
	return &converted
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

// UpdateAssetRequestDTO represents the request structure for updating asset metadata
type UpdateAssetRequestDTO struct {
	Metadata dbtypes.SpecificMetadata `json:"specific_metadata" swaggertype:"object" oneOf:"dbtypes.PhotoSpecificMetadata,dbtypes.VideoSpecificMetadata,dbtypes.AudioSpecificMetadata"`
}

// UpdateRatingRequestDTO represents the request structure for updating asset rating
type UpdateRatingRequestDTO struct {
	Rating int `json:"rating" example:"5" validate:"min=0,max=5"`
}

// UpdateLikeRequestDTO represents the request structure for updating asset like status
type UpdateLikeRequestDTO struct {
	Liked bool `json:"liked" example:"true"`
}

// UpdateRatingAndLikeRequestDTO represents the request structure for updating both rating and like status
type UpdateRatingAndLikeRequestDTO struct {
	Rating int  `json:"rating" example:"5" validate:"min=0,max=5"`
	Liked  bool `json:"liked" example:"true"`
}

// UpdateDescriptionRequestDTO represents the request structure for updating asset description
type UpdateDescriptionRequestDTO struct {
	Description string `json:"description" example:"A beautiful sunset photo"`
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
	Value    string `json:"value" example:"IMG_"`
	Operator string `json:"operator" example:"starts_with" enums:"contains,matches,starts_with,ends_with" enum:"contains,matches,starts_with,ends_with"`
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
	Limit  int `json:"limit" example:"20" minimum:"1" maximum:"100"`
	Offset int `json:"offset" example:"0" minimum:"0"`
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
	Pagination     PaginationDTO  `json:"pagination"` // limit, offset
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
