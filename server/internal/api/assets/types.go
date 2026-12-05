package assets

import (
	"encoding/json"
	"time"

	"server/internal/api/assetquery"
	"server/internal/media/assetmeta"

	"github.com/danielgtaylor/huma/v2"
)

// AssetDetailDTO is the response of GET /assets/{id}: the Asset and the
// relations its include_* flags asked for.
type AssetDetailDTO struct {
	assetquery.AssetDTO
	Thumbnails []AssetThumbnailDTO `json:"thumbnails,omitempty"`
	Tags       []AssetTagDTO       `json:"tags,omitempty"`
	Albums     []AssetAlbumRefDTO  `json:"albums,omitempty"`
	OcrResult  *AssetOCRResultDTO  `json:"ocr_result,omitempty"`
	FaceResult *AssetFaceResultDTO `json:"face_result,omitempty"`
}

// AssetThumbnailDTO is one stored thumbnail of an Asset.
type AssetThumbnailDTO struct {
	ThumbnailID int64  `json:"thumbnail_id"`
	Size        string `json:"size"`
	MimeType    string `json:"mime_type"`
}

// AssetTagDTO is one tag on an Asset.
type AssetTagDTO struct {
	TagID      int32    `json:"tag_id"`
	TagName    string   `json:"tag_name"`
	Confidence *float64 `json:"confidence,omitempty"`
	// Source identifies who created the tag link, e.g. "manual" for
	// user-added tags or "zeroshot" for AI-generated ones. Manual tags are
	// the only ones the UI lets the user remove.
	Source *string `json:"source,omitempty"`
}

// AssetAlbumRefDTO is one album an Asset belongs to.
type AssetAlbumRefDTO struct {
	AlbumID   int32      `json:"album_id"`
	AlbumName string     `json:"album_name"`
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// AssetOCRTextItemDTO is one recognized text item. BoundingBox is freeform
// JSON geometry.
type AssetOCRTextItemDTO struct {
	ID          int64           `json:"id"`
	TextContent string          `json:"text_content"`
	Confidence  *float64        `json:"confidence,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty"`
	TextLength  *int32          `json:"text_length,omitempty"`
	AreaPixels  *float64        `json:"area_pixels,omitempty"`
}

// TransformSchema documents bounding_box as an object, as before; its Go
// type is raw JSON, which Huma would render as a base64 string.
func (AssetOCRTextItemDTO) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["bounding_box"] = &huma.Schema{Type: huma.TypeObject}
	return s
}

// AssetOCRResultDTO is the recognized text of an Asset, when include_ocr is
// requested.
type AssetOCRResultDTO struct {
	ModelID          string                `json:"model_id"`
	TotalCount       *int32                `json:"total_count,omitempty"`
	ProcessingTimeMs *int32                `json:"processing_time_ms,omitempty"`
	CreatedAt        *time.Time            `json:"created_at,omitempty"`
	UpdatedAt        *time.Time            `json:"updated_at,omitempty"`
	TextItems        []AssetOCRTextItemDTO `json:"text_items"`
}

// AssetFaceItemDTO is one detected face. BoundingBox is freeform JSON.
type AssetFaceItemDTO struct {
	ID          int64           `json:"id"`
	FaceID      *string         `json:"face_id,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty"`
	Confidence  *float64        `json:"confidence,omitempty"`
	AgeGroup    *string         `json:"age_group,omitempty"`
	Gender      *string         `json:"gender,omitempty"`
	Ethnicity   *string         `json:"ethnicity,omitempty"`
	Expression  *string         `json:"expression,omitempty"`
	IsPrimary   *bool           `json:"is_primary,omitempty"`
	ClusterID   *int32          `json:"cluster_id,omitempty"`
	ClusterName *string         `json:"cluster_name,omitempty"`
}

// TransformSchema documents bounding_box as an object, as before.
func (AssetFaceItemDTO) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["bounding_box"] = &huma.Schema{Type: huma.TypeObject}
	return s
}

// AssetFaceResultDTO is the detected faces of an Asset, when include_faces
// is requested.
type AssetFaceResultDTO struct {
	ModelID          string             `json:"model_id"`
	TotalFaces       *int32             `json:"total_faces,omitempty"`
	ProcessingTimeMs *int32             `json:"processing_time_ms,omitempty"`
	CreatedAt        *time.Time         `json:"created_at,omitempty"`
	UpdatedAt        *time.Time         `json:"updated_at,omitempty"`
	Faces            []AssetFaceItemDTO `json:"faces"`
}

// AssetExifResponseDTO is the full exiftool object stored for an Asset.
type AssetExifResponseDTO struct {
	AssetID string         `json:"asset_id"`
	ExifRaw map[string]any `json:"exif_raw"`
}

// UpdateAssetRequestDTO replaces an Asset's specific metadata.
type UpdateAssetRequestDTO struct {
	Metadata assetmeta.SpecificMetadata `json:"specific_metadata" required:"false"`
}

// TransformSchema documents specific_metadata as the photo, video, or audio
// metadata object it holds.
func (UpdateAssetRequestDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["specific_metadata"] = assetquery.SpecificMetadataSchema(r)
	return s
}

// UpdateRatingRequestDTO sets an Asset's rating; an absent rating is 0.
type UpdateRatingRequestDTO struct {
	Rating int `json:"rating" required:"false" minimum:"0" maximum:"5" example:"5"`
}

// UpdateLikeRequestDTO sets whether an Asset is liked; absent is false.
type UpdateLikeRequestDTO struct {
	Liked bool `json:"liked" required:"false" example:"true"`
}

// UpdateRatingAndLikeRequestDTO sets an Asset's rating and like together.
type UpdateRatingAndLikeRequestDTO struct {
	Rating int  `json:"rating" required:"false" minimum:"0" maximum:"5" example:"5"`
	Liked  bool `json:"liked" required:"false" example:"true"`
}

// UpdateDescriptionRequestDTO sets an Asset's description; absent is empty.
type UpdateDescriptionRequestDTO struct {
	Description string `json:"description" required:"false" example:"A beautiful sunset photo"`
}

// AddAssetTagRequestDTO is the body for adding a manual tag to an asset.
type AddAssetTagRequestDTO struct {
	TagName string `json:"tag_name" minLength:"1" example:"vacation"`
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

// ReprocessAssetRequestDTO names the pipeline stages to request; none, or
// force_full_retry, requests every stage of the Asset's type.
type ReprocessAssetRequestDTO struct {
	Tasks          []string `json:"tasks" required:"false" example:"analyze,derivatives,enrich"`
	ForceFullRetry bool     `json:"force_full_retry,omitempty" example:"false"`
}

// ReprocessAssetResponseDTO is the receipt of a reprocess request.
type ReprocessAssetResponseDTO struct {
	AssetID   string `json:"asset_id" example:"550e8400-e29b-41d4-a716-446655440000"`
	ReceiptID string `json:"receipt_id" example:"21a0a629-7329-4623-9f0c-a53b99878edc"`
	Status    string `json:"status" example:"queued"`
	Message   string `json:"message" example:"Reprocessing request accepted"`
}

// TransformSchema documents specific_metadata as the photo, video, or audio
// metadata object it holds; the transform of the embedded AssetDTO does not
// reach an embedding type.
func (AssetDetailDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["specific_metadata"] = assetquery.SpecificMetadataSchema(r)
	return s
}

// AssetSelectionDTO identifies one complete lifecycle operation.
type AssetSelectionDTO struct {
	AssetIDs []string `json:"asset_ids" minItems:"1" maxItems:"10000"`
}

// AssetPurgeRequestDTO names a selection or one Repository for an
// irreversible action, which confirm must be true to run.
type AssetPurgeRequestDTO struct {
	AssetIDs     []string `json:"asset_ids,omitempty" maxItems:"10000"`
	RepositoryID *string  `json:"repository_id,omitempty"`
	Confirm      bool     `json:"confirm" doc:"Must be true"`
}

// AssetDeleteImpactDTO is what deleting a selection would move into the
// repository trash, and how long the trash keeps it.
type AssetDeleteImpactDTO struct {
	Assets        int                        `json:"assets"`
	Files         int                        `json:"files"`
	Bytes         int64                      `json:"bytes"`
	Repositories  []AssetImpactRepositoryDTO `json:"repositories"`
	RetentionDays int                        `json:"retention_days"`
}

// AssetImpactRepositoryDTO names a repository a deletion touches.
type AssetImpactRepositoryDTO struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AssetLifecycleResultDTO reports what a lifecycle action did.
type AssetLifecycleResultDTO struct {
	Files   int                    `json:"files"`
	Assets  int                    `json:"assets"`
	Entries int64                  `json:"entries"`
	Bytes   int64                  `json:"bytes"`
	Renamed []AssetRestoredPathDTO `json:"renamed"`
}

// AssetRestoredPathDTO is a restored file that took a free sibling name
// because its original path was taken.
type AssetRestoredPathDTO struct {
	AssetID      string `json:"asset_id"`
	OriginalPath string `json:"original_path"`
	RestoredPath string `json:"restored_path"`
}

// AssetTrashHoldsDTO lists the Assets whose trashed files are held out of
// automatic expiry because the Trash inherited them from a Repository that
// was opened, copied, or restored into this catalog.
type AssetTrashHoldsDTO struct {
	AssetIDs []string `json:"asset_ids"`
	Count    int      `json:"count" example:"3"`
}

// AssetRetentionAcceptedDTO reports how many held trashed files now follow
// the ordinary retention, counted from the acceptance.
type AssetRetentionAcceptedDTO struct {
	Entries int64 `json:"entries" example:"3"`
}

// CreateAlbumRequestDTO describes a new album. An empty cover_asset_id is no
// cover; album_type is default or bio.
type CreateAlbumRequestDTO struct {
	AlbumName    string  `json:"album_name" minLength:"1"`
	Description  *string `json:"description" required:"false"`
	CoverAssetID *string `json:"cover_asset_id" required:"false"`
	AlbumType    *string `json:"album_type,omitempty" doc:"default or bio"`
}

// UpdateAlbumRequestDTO changes an album; an absent field keeps its value.
type UpdateAlbumRequestDTO struct {
	AlbumName    *string `json:"album_name" required:"false"`
	Description  *string `json:"description" required:"false"`
	CoverAssetID *string `json:"cover_asset_id" required:"false"`
	AlbumType    *string `json:"album_type,omitempty" doc:"default or bio"`
}

// AlbumDTO is an album.
type AlbumDTO struct {
	AlbumID      int32     `json:"album_id"`
	UserID       int32     `json:"user_id"`
	AlbumName    string    `json:"album_name"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	Description  *string   `json:"description"`
	CoverAssetID *string   `json:"cover_asset_id"`
	AlbumType    string    `json:"album_type"`
}

// GetAlbumResponseDTO is an album with its asset count and the Asset its
// cover shows.
type GetAlbumResponseDTO struct {
	AlbumDTO
	AssetCount          int64   `json:"asset_count"`
	DisplayCoverAssetID *string `json:"display_cover_asset_id,omitempty"`
}

// ListAlbumsResponseDTO is one page of the caller's albums.
type ListAlbumsResponseDTO struct {
	Albums []GetAlbumResponseDTO `json:"albums"`
	Total  int                   `json:"total"`
	Limit  int                   `json:"limit"`
	Offset int                   `json:"offset"`
}

// AlbumAssetDTO is an Asset of an album, with its place in it.
type AlbumAssetDTO struct {
	assetquery.AssetDTO
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// TransformSchema documents specific_metadata as AssetDTO does.
func (AlbumAssetDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["specific_metadata"] = assetquery.SpecificMetadataSchema(r)
	return s
}

// AlbumAssetsResponseDTO is the Assets of an album.
type AlbumAssetsResponseDTO struct {
	AlbumID int64           `json:"album_id"`
	Assets  []AlbumAssetDTO `json:"assets"`
	Count   int             `json:"count"`
}

// AssetAlbumDTO is an album an Asset belongs to, with the Asset's place in
// it.
type AssetAlbumDTO struct {
	GetAlbumResponseDTO
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// AssetAlbumsResponseDTO is the albums an Asset belongs to.
type AssetAlbumsResponseDTO struct {
	AssetID string          `json:"asset_id"`
	Albums  []AssetAlbumDTO `json:"albums"`
	Count   int             `json:"count"`
}

// AddAssetToAlbumRequestDTO places an Asset in an album; no position is 0.
type AddAssetToAlbumRequestDTO struct {
	Position *int32 `json:"position" required:"false"`
}

// UpdateAssetPositionRequestDTO moves an Asset within an album.
type UpdateAssetPositionRequestDTO struct {
	Position int32 `json:"position"`
}

// RebuildAlbumBioClipResponseDTO reports the BioCLIP jobs a rebuild queued.
type RebuildAlbumBioClipResponseDTO struct {
	Status       string `json:"status" example:"queued"`
	Message      string `json:"message" example:"BioCLIP processing queued successfully"`
	QueuedAssets int    `json:"queued_assets" example:"12"`
}

// FocalLengthBucket represents a focal length distribution data point
type FocalLengthBucket struct {
	FocalLength float64 `json:"focal_length"`
	Count       int64   `json:"count"`
}

// FocalLengthDistributionResponse represents the focal length distribution response
type FocalLengthDistributionResponse struct {
	Data  []FocalLengthBucket `json:"data"`
	Total int64               `json:"total"`
}

// CameraLensCombination represents a camera+lens combination data point
type CameraLensCombination struct {
	CameraModel string `json:"camera_model"`
	LensModel   string `json:"lens_model"`
	Count       int64  `json:"count"`
}

// CameraLensStatsResponse represents the camera lens stats response
type CameraLensStatsResponse struct {
	Data  []CameraLensCombination `json:"data"`
	Total int64                   `json:"total"`
}

// TimeBucket represents a time distribution data point
type TimeBucket struct {
	Label string `json:"label"`
	Value int    `json:"value"`
	Count int64  `json:"count"`
}

// TimeDistributionResponse represents the time distribution response
type TimeDistributionResponse struct {
	Data []TimeBucket `json:"data"`
	Type string       `json:"type"`
}

// HeatmapValue represents a single day's activity data
type HeatmapValue struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

// HeatmapResponse represents the heatmap data response
type HeatmapResponse struct {
	Data []HeatmapValue `json:"data"`
}

// AvailableYearsResponse represents the available years response
type AvailableYearsResponse struct {
	Years []int `json:"years"`
}
