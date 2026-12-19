package ops

import (
	"encoding/json"
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/pipeline"
)

// The type-specific documents the public API replaces, with the members the old
// server's decode kept (legacy: media/assetmeta/asset_types.go:91-160). The
// decode and re-encode is destructive on purpose: unknown and retired members
// are discarded, a member of the wrong JSON type is an error.

type photoMeta struct {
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

type videoMeta struct {
	Codec             string  `json:"codec,omitempty"`
	Bitrate           int     `json:"bitrate,omitempty"`
	FrameRate         float64 `json:"frame_rate,omitempty"`
	CameraMake        string  `json:"camera_make,omitempty"`
	CameraModel       string  `json:"camera_model,omitempty"`
	Description       string  `json:"description,omitempty"`
	ContentIdentifier string  `json:"content_identifier,omitempty"`
}

type audioMeta struct {
	Codec            string   `json:"codec,omitempty"`
	Bitrate          int      `json:"bitrate,omitempty"`
	SampleRate       int      `json:"sample_rate,omitempty"`
	Channels         int      `json:"channels,omitempty"`
	Artist           string   `json:"artist,omitempty"`
	AlbumArtist      string   `json:"album_artist,omitempty"`
	Album            string   `json:"album,omitempty"`
	Title            string   `json:"title,omitempty"`
	Genre            string   `json:"genre,omitempty"`
	Year             int      `json:"year,omitempty"`
	Description      string   `json:"description,omitempty"`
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

// ErrSpecificMetadata is a type-specific document the Asset's type cannot
// decode. The old server answered it as an internal error (legacy:
// assets/service.go:414-432, the PUT of an Asset), and so does the caller.
var ErrSpecificMetadata = errors.New("asset: the specific metadata does not decode")

// NormalizeSpecific is the document stored for a PUT of an Asset of type t:
// the request's raw document decoded into the type's own members and encoded
// again. An absent or null document, like an empty one, stores the empty
// object. A type outside the closed set is an error.
func NormalizeSpecific(t asset.Type, raw json.RawMessage) (json.RawMessage, error) {
	var typed any
	switch t {
	case asset.Photo:
		typed = new(photoMeta)
	case asset.Video:
		typed = new(videoMeta)
	case asset.Audio:
		typed = new(audioMeta)
	default:
		return nil, fmt.Errorf("%w: unknown asset type %q", ErrSpecificMetadata, string(t))
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, typed); err != nil {
			return nil, fmt.Errorf("%w: decode %s specific metadata: %w", ErrSpecificMetadata, t, err)
		}
	}
	out, err := json.Marshal(typed)
	if err != nil {
		return nil, fmt.Errorf("encode %s specific metadata: %w", t, err)
	}
	return out, nil
}

// ErrInvalidStage is a requested stage outside the four asset stages.
var ErrInvalidStage = errors.New("invalid pipeline stage")

// ValidateStages refuses the first requested stage that is not one a caller may
// request, in the order given (legacy: ValidReprocessStage, assets.go:414-418).
// The error names the stage as the old one did.
func ValidateStages(tasks []string) error {
	for _, s := range tasks {
		if !pipeline.Stage(s).Valid() {
			return fmt.Errorf("%w: %s", ErrInvalidStage, s)
		}
	}
	return nil
}

// RequestedStages are the stages a reprocess of an Asset of type t requests
// (legacy: requestedAssetStages, assets/reprocess.go:122-137). No tasks, or a
// full retry, is every stage the type has, in the old order: analyze, enrich,
// then derivatives for a photo, derivatives and transcode for a video, and
// transcode for an audio. Otherwise the tasks as given, which the request
// layer dedups.
func RequestedStages(t asset.Type, tasks []string, full bool) []pipeline.Stage {
	if len(tasks) > 0 && !full {
		out := make([]pipeline.Stage, 0, len(tasks))
		for _, s := range tasks {
			out = append(out, pipeline.Stage(s))
		}
		return out
	}
	out := []pipeline.Stage{pipeline.Analyze, pipeline.Enrich}
	switch t {
	case asset.Photo:
		out = append(out, pipeline.Derivatives)
	case asset.Video:
		out = append(out, pipeline.Derivatives, pipeline.Transcode)
	case asset.Audio:
		out = append(out, pipeline.Transcode)
	}
	return out
}
