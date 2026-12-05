package assetbrowse

import (
	"time"

	"server/internal/api/assetquery"
	"server/internal/media/assetmeta"
)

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

// AssetListResponseDTO represents the response structure for asset listing
type AssetListResponseDTO struct {
	Assets []assetquery.AssetDTO `json:"assets"`
	Total  *int                  `json:"total,omitempty" example:"150"`
	Limit  int                   `json:"limit" example:"20"`
	Offset int                   `json:"offset" example:"0"`
}

// FeaturedAssetsResponseDTO represents curated featured photos for home/gallery use.
type FeaturedAssetsResponseDTO struct {
	Assets          []assetquery.AssetDTO `json:"assets"`
	Count           int                   `json:"count" example:"8"`
	CandidateCount  int                   `json:"candidate_count" example:"240"`
	Seed            string                `json:"seed" example:"2026-02-10"`
	Strategy        string                `json:"strategy" example:"weighted_aes_v1"`
	GeneratedAtTime time.Time             `json:"generated_at_time" example:"2026-02-10T12:00:00Z"`
}

// AssetMapPointDTO is one located photo: only what the map clusters and
// renders, so a page of points stays proportional to the visible area.
type AssetMapPointDTO struct {
	AssetID          string     `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	OriginalFilename string     `json:"original_filename" example:"IMG_1234.HEIC"`
	UploadTime       time.Time  `json:"upload_time" example:"2026-02-10T12:00:00Z"`
	TakenTime        *time.Time `json:"taken_time,omitempty" example:"2026-02-09T08:30:00Z"`
	GPSLatitude      float64    `json:"gps_latitude" example:"37.7749"`
	GPSLongitude     float64    `json:"gps_longitude" example:"-122.4194"`
}

// AssetMapPointListResponseDTO is one page of the located photos, newest
// first. Every point is an active photo whose gps_latitude and
// gps_longitude are set.
type AssetMapPointListResponseDTO struct {
	Points []AssetMapPointDTO `json:"points"`
	Total  *int               `json:"total,omitempty" example:"1500"`
	Limit  int                `json:"limit" example:"1000"`
	Offset int                `json:"offset" example:"0"`
}

// AssetTypesResponseDTO represents the response structure for asset types
type AssetTypesResponseDTO struct {
	Types []assetmeta.AssetType `json:"types" enum:"PHOTO,VIDEO,AUDIO"`
}

// OptionsResponseDTO represents the response for filter options
type OptionsResponseDTO struct {
	CameraModels []string `json:"camera_models"`
	Lenses       []string `json:"lenses"`
}

// AssetTimelineRequestDTO requests monthly timeline buckets and offsets for the
// current browse filter, sort order, stack mode, and viewer timezone.
type AssetTimelineRequestDTO struct {
	Query          string                    `json:"query,omitempty" example:"sunset photo"`
	SearchType     string                    `json:"search_type,omitempty" example:"filename" enum:"filename,semantic"`
	Filter         assetquery.AssetFilterDTO `json:"filter,omitempty"`
	SortBy         string                    `json:"sort_by,omitempty" example:"date_captured" enum:"recently_added,date_captured"`
	ViewerTimezone string                    `json:"viewer_timezone,omitempty" example:"America/New_York"`
	StackMode      string                    `json:"stack_mode,omitempty" example:"collapsed" enum:"collapsed,expanded"`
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
