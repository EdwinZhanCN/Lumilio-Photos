package assetmeta

import (
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// 资产类型枚举（与数据库中的 type 文本值对应）
type AssetType string

const (
	AssetTypePhoto AssetType = "PHOTO"
	AssetTypeVideo AssetType = "VIDEO"
	AssetTypeAudio AssetType = "AUDIO"
)

func (at AssetType) String() *string {
	str := string(at)
	return &str
}

func (at AssetType) Valid() bool {
	switch at {
	case AssetTypePhoto, AssetTypeVideo, AssetTypeAudio:
		return true
	}
	return false
}

// SpecificMetadata is the assets.specific_metadata column: validated JSON
// stored as SQLite TEXT, decoded by asset type.
type SpecificMetadata json.RawMessage

// Scan implements sql.Scanner.
func (s *SpecificMetadata) Scan(src any) error {
	if s == nil {
		return fmt.Errorf("assetmeta.SpecificMetadata: nil receiver")
	}
	if src == nil {
		*s = nil
		return nil
	}

	var value []byte
	switch source := src.(type) {
	case string:
		value = []byte(source)
	case []byte:
		value = source
	default:
		return fmt.Errorf("assetmeta.SpecificMetadata: unsupported source %T", src)
	}
	if !json.Valid(value) {
		return fmt.Errorf("assetmeta.SpecificMetadata: invalid JSON")
	}
	*s = append(SpecificMetadata(nil), value...)
	return nil
}

// Value implements driver.Valuer and returns a string so the STRICT TEXT
// column never receives a BLOB.
func (s SpecificMetadata) Value() (driver.Value, error) {
	if s == nil {
		return nil, nil
	}
	if !json.Valid(s) {
		return nil, fmt.Errorf("assetmeta.SpecificMetadata: invalid JSON")
	}
	return string(s), nil
}

func (s *SpecificMetadata) UnmarshalJSON(b []byte) error {
	if s == nil {
		return errors.New("SpecificMetadata: nil receiver")
	}
	*s = SpecificMetadata(append([]byte(nil), b...))
	return nil
}

func (s SpecificMetadata) MarshalJSON() ([]byte, error) {
	if s == nil {
		return []byte("null"), nil
	}
	return []byte(s), nil
}

// PhotoSpecificMetadata ----- 各类具体的 metadata 结构（仅用于 JSON 编解码；与持久化解耦）-----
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

type VideoSpecificMetadata struct {
	Codec             string  `json:"codec,omitempty" example:"H.264"`
	Bitrate           int     `json:"bitrate,omitempty" example:"1000000"`
	FrameRate         float64 `json:"frame_rate,omitempty" example:"30.0"`
	CameraMake        string  `json:"camera_make,omitempty" example:"Canon"`
	CameraModel       string  `json:"camera_model,omitempty" example:"Canon EOS 5D Mark IV"`
	Description       string  `json:"description,omitempty" example:"A beautiful sunset over the ocean"`
	ContentIdentifier string  `json:"content_identifier,omitempty"`
}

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

// CommonMetadata is the normalized, non-JSON projection produced alongside
// media-specific metadata. These fields belong to indexed asset columns or
// normalized relations rather than specific_metadata.
type CommonMetadata struct {
	TakenTime            *time.Time
	CaptureOffsetMinutes *int16
	GPSLatitude          *float64
	GPSLongitude         *float64
	Width                *int32
	Height               *int32
	Duration             *float64
	Rating               *int32
	Keywords             []string
}

// ----- 便捷（反）序列化函数 -----
// 建议优先使用 MarshalMeta 返回 SpecificMetadata（避免到处手动转换）

// MarshalMeta 把任意 metadata struct 编为 SpecificMetadata（json.RawMessage）
func MarshalMeta(v any) (SpecificMetadata, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	return SpecificMetadata(b), err
}

// 如果你已有 []byte -> 可以直接转：SpecificMetadata(b)

// UnmarshalTo 解码到指定类型
func (s SpecificMetadata) UnmarshalTo(v any) error {
	if len(s) == 0 {
		return nil
	}
	return json.Unmarshal(s, v)
}

// UnmarshalPhoto 按照 Photo 类型解码
func (s SpecificMetadata) UnmarshalPhoto() (PhotoSpecificMetadata, error) {
	var m PhotoSpecificMetadata
	err := s.UnmarshalTo(&m)
	return m, err
}

// UnmarshalVideo 按照 Video 类型解码
func (s SpecificMetadata) UnmarshalVideo() (VideoSpecificMetadata, error) {
	var m VideoSpecificMetadata
	err := s.UnmarshalTo(&m)
	return m, err
}

// UnmarshalAudio 按照 Audio 类型解码
func (s SpecificMetadata) UnmarshalAudio() (AudioSpecificMetadata, error) {
	var m AudioSpecificMetadata
	err := s.UnmarshalTo(&m)
	return m, err
}

// UnmarshalByType 按资产类型分发解码（返回 any，调用方断言或使用类型开关）
func (s SpecificMetadata) UnmarshalByType(t AssetType) (any, error) {
	switch t {
	case AssetTypePhoto:
		return s.UnmarshalPhoto()
	case AssetTypeVideo:
		return s.UnmarshalVideo()
	case AssetTypeAudio:
		return s.UnmarshalAudio()
	default:
		return nil, errors.New("unknown asset type")
	}
}
