package assets

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/species"

	"github.com/google/uuid"
)

// AssetDetail is an Asset with everything its detail view can show: its
// content's size and hash and the relations the catalog aggregates for it.
// A relation the catalog has none of, or cannot decode, is nil.
type AssetDetail struct {
	Asset              repo.Asset
	FileSize           int64
	ContentHash        string
	SpeciesPredictions []species.SpeciesPredictionMeta
	Thumbnails         []AssetThumbnail
	Tags               []AssetTag
	Albums             []AssetAlbumRef
	OCR                *AssetOCRResult
	Faces              *AssetFaceResult
}

// AssetThumbnail is one stored thumbnail of an Asset.
type AssetThumbnail struct {
	ThumbnailID int64  `json:"thumbnail_id"`
	Size        string `json:"size"`
	MimeType    string `json:"mime_type"`
}

// AssetTag is one tag on an Asset. Source names who linked it: "manual" for
// a user, a classifier for an AI tag.
type AssetTag struct {
	TagID      int32    `json:"tag_id"`
	TagName    string   `json:"tag_name"`
	Confidence *float64 `json:"confidence,omitempty"`
	Source     *string  `json:"source,omitempty"`
}

// AssetAlbumRef is one album an Asset belongs to.
type AssetAlbumRef struct {
	AlbumID   int32      `json:"album_id"`
	AlbumName string     `json:"album_name"`
	Position  *int32     `json:"position,omitempty"`
	AddedTime *time.Time `json:"added_time,omitempty"`
}

// AssetOCRResult is the recognized text of an Asset, its items in the
// order the provider returned them.
type AssetOCRResult struct {
	ModelID          string
	TotalCount       *int32
	ProcessingTimeMs *int32
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
	TextItems        []AssetOCRTextItem
}

// AssetOCRTextItem is one recognized text item; BoundingBox is freeform
// JSON geometry.
type AssetOCRTextItem struct {
	ID          int64           `json:"id"`
	TextContent string          `json:"text_content"`
	Confidence  *float64        `json:"confidence,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty"`
	TextLength  *int32          `json:"text_length,omitempty"`
	AreaPixels  *float64        `json:"area_pixels,omitempty"`
}

// AssetFaceResult is the detected faces of an Asset, the primary face
// first, then by confidence.
type AssetFaceResult struct {
	ModelID          string
	TotalFaces       *int32
	ProcessingTimeMs *int32
	CreatedAt        *time.Time
	UpdatedAt        *time.Time
	Faces            []AssetFace
}

// AssetFace is one detected face; BoundingBox is freeform JSON.
type AssetFace struct {
	ID          int64           `json:"id"`
	FaceID      *string         `json:"face_id,omitempty"`
	BoundingBox json.RawMessage `json:"bounding_box,omitempty"`
	Confidence  *float64        `json:"confidence,omitempty"`
	AgeGroup    *string         `json:"age_group,omitempty"`
	Gender      *string         `json:"gender,omitempty"`
	Ethnicity   *string         `json:"ethnicity,omitempty"`
	Expression  *string         `json:"expression,omitempty"`
	IsPrimary   *bool           `json:"-"`
	ClusterID   *int32          `json:"cluster_id,omitempty"`
	ClusterName *string         `json:"cluster_name,omitempty"`
}

// GetAssetDetail reads an Asset with its relations, in any lifecycle state;
// the caller decides access.
func (s *assetService) GetAssetDetail(ctx context.Context, id uuid.UUID) (AssetDetail, error) {
	row, err := s.readQueries.GetAssetWithRelations(ctx, id)
	if err != nil {
		return AssetDetail{}, fmt.Errorf("failed to get asset with relations: %w", err)
	}
	return assetDetailFromRow(row), nil
}

// The SQLite JSON aggregates of GetAssetWithRelations: timestamps are Unix
// microseconds and is_primary is a 0/1 integer, which the detail converts.
type ocrResultAggregate struct {
	ModelID          string             `json:"model_id"`
	TotalCount       *int32             `json:"total_count,omitempty"`
	ProcessingTimeMs *int32             `json:"processing_time_ms,omitempty"`
	CreatedAt        *int64             `json:"created_at,omitempty"`
	UpdatedAt        *int64             `json:"updated_at,omitempty"`
	TextItems        []AssetOCRTextItem `json:"text_items"`
}

type faceResultAggregate struct {
	ModelID          string              `json:"model_id"`
	TotalFaces       *int32              `json:"total_faces,omitempty"`
	ProcessingTimeMs *int32              `json:"processing_time_ms,omitempty"`
	CreatedAt        *int64              `json:"created_at,omitempty"`
	UpdatedAt        *int64              `json:"updated_at,omitempty"`
	Faces            []faceItemAggregate `json:"faces"`
}

type faceItemAggregate struct {
	AssetFace
	IsPrimary *int64 `json:"is_primary,omitempty"`
}

// assetDetailFromRow decodes the relation aggregates of row; a malformed or
// empty aggregate is no relation rather than an error.
func assetDetailFromRow(r repo.GetAssetWithRelationsRow) AssetDetail {
	detail := AssetDetail{
		Asset: repo.Asset{
			AssetID:              r.AssetID,
			OwnerID:              r.OwnerID,
			ContentID:            r.ContentID,
			Type:                 r.Type,
			OriginalFilename:     r.OriginalFilename,
			MimeType:             r.MimeType,
			Width:                r.Width,
			Height:               r.Height,
			Duration:             r.Duration,
			UploadTime:           r.UploadTime,
			TakenTime:            r.TakenTime,
			CaptureOffsetMinutes: r.CaptureOffsetMinutes,
			LifecycleState:       r.LifecycleState,
			SpecificMetadata:     r.SpecificMetadata,
			Rating:               r.Rating,
			Liked:                r.Liked,
			Status:               r.Status,
			UpdatedAt:            r.UpdatedAt,
			GpsLatitude:          r.GpsLatitude,
			GpsLongitude:         r.GpsLongitude,
			GpsGeohash5:          r.GpsGeohash5,
			GpsGeohash7:          r.GpsGeohash7,
			ExifRaw:              r.ExifRaw,
		},
		FileSize:    r.FileSize,
		ContentHash: r.ContentHash,
	}

	var predictions []species.SpeciesPredictionMeta
	if unmarshalJSONColumn(r.SpeciesPredictions, &predictions) {
		detail.SpeciesPredictions = predictions
	}
	var thumbnails []AssetThumbnail
	if unmarshalJSONColumn(r.Thumbnails, &thumbnails) {
		detail.Thumbnails = thumbnails
	}
	var tags []AssetTag
	if unmarshalJSONColumn(r.Tags, &tags) {
		detail.Tags = tags
	}
	var albums []AssetAlbumRef
	if unmarshalJSONColumn(r.Albums, &albums) {
		detail.Albums = albums
	}
	var ocr ocrResultAggregate
	if unmarshalJSONColumn(r.OcrResult, &ocr) {
		detail.OCR = &AssetOCRResult{
			ModelID:          ocr.ModelID,
			TotalCount:       ocr.TotalCount,
			ProcessingTimeMs: ocr.ProcessingTimeMs,
			CreatedAt:        timeFromUnixMicro(ocr.CreatedAt),
			UpdatedAt:        timeFromUnixMicro(ocr.UpdatedAt),
			TextItems:        ocr.TextItems,
		}
	}
	var faces faceResultAggregate
	if unmarshalJSONColumn(r.FaceResult, &faces) {
		items := make([]AssetFace, len(faces.Faces))
		for i, item := range faces.Faces {
			items[i] = item.AssetFace
			if item.IsPrimary != nil {
				primary := *item.IsPrimary != 0
				items[i].IsPrimary = &primary
			}
		}
		detail.Faces = &AssetFaceResult{
			ModelID:          faces.ModelID,
			TotalFaces:       faces.TotalFaces,
			ProcessingTimeMs: faces.ProcessingTimeMs,
			CreatedAt:        timeFromUnixMicro(faces.CreatedAt),
			UpdatedAt:        timeFromUnixMicro(faces.UpdatedAt),
			Faces:            items,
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
