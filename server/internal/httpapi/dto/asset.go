// Package dto declares the contract schemas that the operations of two or
// more units reach (migration/design/shared-schemas.tsv, DESIGN 9.1): one
// huma registry refuses two Go types of one name, so each is declared here
// once and imported. Every struct is the old one with its tags verbatim and
// cites it; a list field of a response is httpapi.List, which huma documents
// as the old slice.
package dto

import (
	"encoding/json"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/httpapi"
)

// AssetDTO is an asset (legacy: server/internal/api/assetquery/types.go:17-43).
// FileSize and Hash are set by the detail view only.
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
	LifecycleState string `json:"lifecycle_state" enum:"active,missing,trashed"`
	// Metadata is the stored specific metadata, raw; nil is null (legacy:
	// server/internal/media/assetmeta/asset_types.go:83-88).
	Metadata           json.RawMessage                     `json:"specific_metadata"`
	Status             AssetStatusDTO                      `json:"status"`
	SpeciesPredictions httpapi.List[SpeciesPredictionMeta] `json:"species_predictions,omitempty"`
	// Colors draw the asset before its thumbnail exists; absent until the
	// Server has read the picture, and for one with no picture.
	Colors *AssetColorsDTO `json:"colors,omitempty"`
	// Stack fields (populated when stack mode is enabled)
	Stack *StackPreviewDTO `json:"stack,omitempty"`
}

// TransformSchema documents specific_metadata as the photo, video, or audio
// metadata object it holds (legacy: server/internal/api/assetquery/types.go:45-50).
func (AssetDTO) TransformSchema(r huma.Registry, s *huma.Schema) *huma.Schema {
	s.Properties["specific_metadata"] = specificMetadataSchema(r)
	return s
}

// specificMetadataSchema is the schema of a specific_metadata field: one of
// the photo, video, or audio metadata objects. Its Go type is raw JSON,
// which huma would otherwise render as a base64 string (legacy:
// server/internal/api/assetquery/types.go:52-65).
func specificMetadataSchema(r huma.Registry) *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeObject,
		OneOf: []*huma.Schema{
			r.Schema(reflect.TypeFor[PhotoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[VideoSpecificMetadata](), true, ""),
			r.Schema(reflect.TypeFor[AudioSpecificMetadata](), true, ""),
		},
	}
}

// AssetColorsDTO is the average colour of an asset's picture, and of its top
// and its bottom third, as sRGB.
type AssetColorsDTO struct {
	Average string `json:"average" example:"#8a7f6b"`
	Top     string `json:"top" example:"#9db4c8"`
	Bottom  string `json:"bottom" example:"#4c4a33"`
}

// ColorsOf is the contract's form of an Asset's colours; nil for none.
func ColorsOf(c *asset.Colors) *AssetColorsDTO {
	if c == nil {
		return nil
	}
	return &AssetColorsDTO{Average: c.Average, Top: c.Top, Bottom: c.Bottom}
}

// AssetStatusDTO is an asset's processing state as the product shows it
// (legacy: server/internal/api/assetquery/types.go:67-73).
type AssetStatusDTO struct {
	State string `json:"state" enum:"processing,completed,failed" example:"processing"`
}

// SpeciesPredictionMeta is one species prediction of an asset (legacy:
// server/internal/species/prediction.go:5-8).
type SpeciesPredictionMeta struct {
	Label string  `json:"label"`
	Score float32 `json:"score"`
}

// StackPreviewDTO is a lightweight stack info suitable for asset list
// responses (legacy: server/internal/api/assetquery/stack.go:9-15).
type StackPreviewDTO struct {
	StackID    string `json:"stack_id,omitempty" example:"550e8400-e29b-41d4-a716-446655440000"`
	StackKind  string `json:"stack_kind,omitempty" example:"burst" enum:"burst,manual"`
	StackCover bool   `json:"stack_cover,omitempty" example:"true"` // Whether this asset is the cover of its stack
	StackSize  *int   `json:"stack_size,omitempty" example:"3"`     // Number of members in the stack
}

// PhotoSpecificMetadata is the specific metadata of a photo (legacy:
// server/internal/media/assetmeta/asset_types.go:90-103).
type PhotoSpecificMetadata struct {
	CameraMake           string   `json:"camera_make,omitempty"`
	CameraModel          string   `json:"camera_model,omitempty"`
	LensModel            string   `json:"lens_model,omitempty"`
	ExposureTime         string   `json:"exposure_time,omitempty"`
	FNumber              float32  `json:"f_number,omitempty"`
	FocalLength          float32  `json:"focal_length,omitempty"`
	IsoSpeed             int      `json:"iso_speed,omitempty"`
	ExposureCompensation *float32 `json:"exposure_compensation,omitempty"`
	Description          string   `json:"description,omitempty"`
	IsRAW                bool     `json:"is_raw,omitempty"`
	ContentIdentifier    string   `json:"content_identifier,omitempty"`
}

// VideoSpecificMetadata is the specific metadata of a video (legacy:
// server/internal/media/assetmeta/asset_types.go:105-113).
type VideoSpecificMetadata struct {
	Codec             string  `json:"codec,omitempty" example:"H.264"`
	Bitrate           int     `json:"bitrate,omitempty" example:"1000000"`
	FrameRate         float64 `json:"frame_rate,omitempty" example:"30.0"`
	CameraMake        string  `json:"camera_make,omitempty" example:"Canon"`
	CameraModel       string  `json:"camera_model,omitempty" example:"Canon EOS 5D Mark IV"`
	Description       string  `json:"description,omitempty" example:"A beautiful sunset over the ocean"`
	ContentIdentifier string  `json:"content_identifier,omitempty"`
}

// AudioSpecificMetadata is the specific metadata of an audio file (legacy:
// server/internal/media/assetmeta/asset_types.go:115-143).
type AudioSpecificMetadata struct {
	Codec       string `json:"codec,omitempty" example:"AAC"`
	Bitrate     int    `json:"bitrate,omitempty" example:"128000"`
	SampleRate  int    `json:"sample_rate,omitempty" example:"44100"`
	Channels    int    `json:"channels,omitempty" example:"2"`
	Artist      string `json:"artist,omitempty" example:"John Doe"`
	AlbumArtist string `json:"album_artist,omitempty" example:"John Doe"`
	Album       string `json:"album,omitempty" example:"Album Title"`
	Title       string `json:"title,omitempty" example:"Song Title"`
	Genre       string `json:"genre,omitempty" example:"Pop"`
	Year        int    `json:"year,omitempty" example:"2023"`
	Description string `json:"description,omitempty" example:"Song Description"`

	// Ordered credits and identifiers are kept as extracted evidence. They are
	// deliberately not inferred by splitting punctuation in a display name.
	Artists          []string `json:"artists,omitempty"`
	AlbumArtists     []string `json:"album_artists,omitempty"`
	ArtistIDs        []string `json:"artist_ids,omitempty"`
	AlbumArtistIDs   []string `json:"album_artist_ids,omitempty"`
	ReleaseID        string   `json:"release_id,omitempty"`
	ReleaseDate      string   `json:"release_date,omitempty"`
	ReleasePrecision string   `json:"release_precision,omitempty"`
	Edition          string   `json:"edition,omitempty"`
	DiscNumber       *int     `json:"disc_number,omitempty"`
	DiscTotal        *int     `json:"disc_total,omitempty"`
	TrackNumber      *int     `json:"track_number,omitempty"`
	TrackTotal       *int     `json:"track_total,omitempty"`
	Compilation      *bool    `json:"compilation,omitempty"`
}
