package http

import (
	"time"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
)

// The contract schemas that only the browse unit's operations reach, each the
// old struct with its tags verbatim; a list field is httpapi.List, which huma
// documents as the old slice (DESIGN 9.1). The shared ones (AssetDTO, the
// browse rows, the query request and its filters) are internal/httpapi/dto's.

// TagSummaryDTO summarizes one tag's usage across the caller's accessible
// asset set (legacy: server/internal/api/assetbrowse/types.go:10-20).
type TagSummaryDTO struct {
	TagID        int32      `json:"tag_id" example:"42"`
	TagName      string     `json:"tag_name" example:"document"`
	Source       string     `json:"source,omitempty" example:"manual"`
	AssetCount   int64      `json:"asset_count" example:"37"`
	CoverAssetID *string    `json:"cover_asset_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
}

// TagSummaryListResponseDTO is a browsable, count/cover-enriched tag list
// (legacy: server/internal/api/assetbrowse/types.go:22-26).
type TagSummaryListResponseDTO struct {
	Tags httpapi.List[TagSummaryDTO] `json:"tags"`
}

// FolderSummaryDTO summarizes assets grouped under one folder; FolderPath and
// DisplayName are repository-relative (legacy:
// server/internal/api/assetbrowse/types.go:28-44).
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

// FolderListResponseDTO is a browsable folder listing scoped to one parent
// path (legacy: server/internal/api/assetbrowse/types.go:46-50).
type FolderListResponseDTO struct {
	Folders    httpapi.List[FolderSummaryDTO] `json:"folders"`
	ParentPath string                         `json:"parent_path"`
}

// AssetListResponseDTO is a page of Assets (legacy:
// server/internal/api/assetbrowse/types.go:52-58).
type AssetListResponseDTO struct {
	Assets httpapi.List[dto.AssetDTO] `json:"assets"`
	Total  *int                       `json:"total,omitempty" example:"150"`
	Limit  int                        `json:"limit" example:"20"`
	Offset int                        `json:"offset" example:"0"`
}

// FeaturedAssetsResponseDTO is the curated featured photos (legacy:
// server/internal/api/assetbrowse/types.go:60-68).
type FeaturedAssetsResponseDTO struct {
	Assets          httpapi.List[dto.AssetDTO] `json:"assets"`
	Count           int                        `json:"count" example:"8"`
	CandidateCount  int                        `json:"candidate_count" example:"240"`
	Seed            string                     `json:"seed" example:"2026-02-10"`
	Strategy        string                     `json:"strategy" example:"weighted_aes_v1"`
	GeneratedAtTime time.Time                  `json:"generated_at_time" example:"2026-02-10T12:00:00Z"`
}

// AssetMapPointDTO is one located photo (legacy:
// server/internal/api/assetbrowse/types.go:70-79).
type AssetMapPointDTO struct {
	AssetID          string     `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OriginalFilename string     `json:"original_filename" example:"IMG_1234.HEIC"`
	UploadTime       time.Time  `json:"upload_time" example:"2026-02-10T12:00:00Z"`
	TakenTime        *time.Time `json:"taken_time,omitempty" example:"2026-02-09T08:30:00Z"`
	GPSLatitude      float64    `json:"gps_latitude" example:"37.7749"`
	GPSLongitude     float64    `json:"gps_longitude" example:"-122.4194"`
	// PlaceName is where it was taken; absent until the place has a name.
	PlaceName *string `json:"place_name,omitempty" example:"San Francisco"`
}

// AssetMapPointListResponseDTO is one page of the located photos, newest
// first (legacy: server/internal/api/assetbrowse/types.go:81-89).
type AssetMapPointListResponseDTO struct {
	Points httpapi.List[AssetMapPointDTO] `json:"points"`
	Total  *int                           `json:"total,omitempty" example:"1500"`
	Limit  int                            `json:"limit" example:"1000"`
	Offset int                            `json:"offset" example:"0"`
}

// AssetTypesResponseDTO is the asset types (legacy:
// server/internal/api/assetbrowse/types.go:91-94). The old element type was
// the named string assetmeta.AssetType; its schema is a string's.
type AssetTypesResponseDTO struct {
	Types httpapi.List[string] `json:"types" enum:"PHOTO,VIDEO,AUDIO"`
}

// OptionsResponseDTO is the filter options (legacy:
// server/internal/api/assetbrowse/types.go:96-100).
type OptionsResponseDTO struct {
	CameraModels httpapi.List[string] `json:"camera_models"`
	Lenses       httpapi.List[string] `json:"lenses"`
}

// AssetTimelineRequestDTO requests the monthly timeline buckets of a browse
// request (legacy: server/internal/api/assetbrowse/types.go:102-111).
type AssetTimelineRequestDTO struct {
	Query          string             `json:"query,omitempty" example:"sunset photo"`
	SearchType     string             `json:"search_type,omitempty" example:"filename" enum:"filename,semantic"`
	Filter         dto.AssetFilterDTO `json:"filter,omitempty"`
	SortBy         string             `json:"sort_by,omitempty" example:"date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone string             `json:"viewer_timezone,omitempty" example:"America/New_York"`
	StackMode      string             `json:"stack_mode,omitempty" example:"collapsed" enum:"collapsed,expanded"`
}

// AssetTimelineBucketDTO summarizes one calendar month (legacy:
// server/internal/api/assetbrowse/types.go:113-118).
type AssetTimelineBucketDTO struct {
	Month  string `json:"month" example:"2025-11"`
	Count  int    `json:"count" example:"142"`
	Offset int    `json:"offset" example:"0"`
}

// AssetTimelineResponseDTO is the monthly buckets, newest first (legacy:
// server/internal/api/assetbrowse/types.go:120-124).
type AssetTimelineResponseDTO struct {
	Buckets      httpapi.List[AssetTimelineBucketDTO] `json:"buckets"`
	TotalVisible int                                  `json:"total_visible" example:"1240"`
}

// FocalLengthBucket is one focal length's count (legacy:
// server/internal/api/assets/types.go:352-356).
type FocalLengthBucket struct {
	FocalLength float64 `json:"focal_length"`
	Count       int64   `json:"count"`
}

// FocalLengthDistributionResponse is the focal length distribution (legacy:
// server/internal/api/assets/types.go:358-362).
type FocalLengthDistributionResponse struct {
	Data  httpapi.List[FocalLengthBucket] `json:"data"`
	Total int64                           `json:"total"`
}

// CameraLensCombination is one camera and lens pair's count (legacy:
// server/internal/api/assets/types.go:364-369).
type CameraLensCombination struct {
	CameraModel string `json:"camera_model"`
	LensModel   string `json:"lens_model"`
	Count       int64  `json:"count"`
}

// CameraLensStatsResponse is the camera and lens pairs (legacy:
// server/internal/api/assets/types.go:371-375).
type CameraLensStatsResponse struct {
	Data  httpapi.List[CameraLensCombination] `json:"data"`
	Total int64                               `json:"total"`
}

// TimeBucket is one hour's or month's count (legacy:
// server/internal/api/assets/types.go:377-382).
type TimeBucket struct {
	Label string `json:"label"`
	Value int    `json:"value"`
	Count int64  `json:"count"`
}

// TimeDistributionResponse is the shooting time distribution (legacy:
// server/internal/api/assets/types.go:384-388).
type TimeDistributionResponse struct {
	Data httpapi.List[TimeBucket] `json:"data"`
	Type string                   `json:"type"`
}

// HeatmapValue is one day's count (legacy:
// server/internal/api/assets/types.go:390-394).
type HeatmapValue struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

// HeatmapResponse is the daily activity (legacy:
// server/internal/api/assets/types.go:396-399).
type HeatmapResponse struct {
	Data httpapi.List[HeatmapValue] `json:"data"`
}

// AvailableYearsResponse is the years with photos (legacy:
// server/internal/api/assets/types.go:401-404).
type AvailableYearsResponse struct {
	Years httpapi.List[int] `json:"years"`
	// Counts is how many photos each of the years has, in the same order.
	Counts httpapi.List[YearCountDTO] `json:"counts"`
}

// YearCountDTO is how many photos one year has.
type YearCountDTO struct {
	Year  int   `json:"year" example:"2025"`
	Count int64 `json:"count" example:"1240"`
}
