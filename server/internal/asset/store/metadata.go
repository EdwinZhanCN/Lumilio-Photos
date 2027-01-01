package store

import (
	"encoding/json"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Extracted is the result of reading an Asset's file metadata.
type Extracted struct {
	Asset            id.ID
	SpecificMetadata json.RawMessage
	ExifRaw          json.RawMessage // nil keeps the column NULL
	TakenTime        *time.Time
	CaptureOffset    *int64
	GPSLatitude      *float64
	GPSLongitude     *float64
	Width, Height    *int64
	Duration         *float64
	Rating           *int64
	Keywords         []string
	// Colors are the colours of the picture, nil when they were not read.
	Colors *asset.Colors
	// ComponentRelation, when set, is the relation the metadata confirmed for
	// the Asset's component of its media item.
	ComponentRelation asset.Relation
}

// Applied is what an extraction wrote, for the composition that follows it
// (the music track, the event invalidation).
type Applied struct {
	Owner           owner.UserID
	Type            asset.Type
	Specific        json.RawMessage // the document stored
	FirstExtraction bool
}

func colorsColumn(c *asset.Colors) *string {
	if c == nil {
		return nil
	}
	column := c.Column()
	return &column
}

// SetColors writes the colours of an Asset's picture, in any lifecycle state.
func (Assets) SetColors(tx db.Tx, aid id.ID, c asset.Colors) error {
	if err := setColors(tx, setColorsParams{AssetID: aid.String(), Colors: colorsColumn(&c)}); err != nil {
		return fmt.Errorf("write the colours of an Asset: %w", err)
	}
	return nil
}

// ApplyExtractedMetadata writes a metadata read into an active Asset: its
// type-specific document (a user's edited description kept), the raw
// metadata, the capture time (the upload time when the file has none), the
// offset, the GPS pair with its geohashes (dropped when outside the globe),
// dimensions, duration and, the first time only, an embedded rating and
// keywords as system tags; then the relation of its media item component.
// Its one caller is pipeline/compose.ApplyMetadata, which adds the music
// track and the event invalidation in the same transaction (INV-22, INV-59;
// followers.tsv, amendment 303).
func ApplyExtractedMetadata(tx db.Tx, x Extracted) (Applied, error) {
	if x.Asset.IsZero() || !json.Valid(x.SpecificMetadata) || (x.ExifRaw != nil && !json.Valid(x.ExifRaw)) {
		return Applied{}, fmt.Errorf("%w: an extraction names its Asset and carries JSON", ErrInvalid)
	}
	a, err := (Assets{}).ActiveByID(tx, x.Asset)
	if err != nil {
		return Applied{}, fmt.Errorf("get asset for metadata update: %w", err)
	}
	raw, err := (Assets{}).ExifRaw(tx, x.Asset)
	if err != nil {
		return Applied{}, err
	}
	first := !asset.HasStoredExif(raw)
	spec, err := asset.PreserveDescription(json.RawMessage(a.SpecificMetadata), x.SpecificMetadata)
	if err != nil {
		return Applied{}, fmt.Errorf("preserve asset description: %w", err)
	}
	imp := asset.PrepareImported(first, a.Rating, asset.Imported{Rating: x.Rating, Keywords: x.Keywords})
	lat, lng := asset.NormalizedGPS(x.GPSLatitude, x.GPSLongitude)
	var g5, g7 *string
	if lat != nil && lng != nil {
		h5, ok5 := asset.Geohash(*lat, *lng, 5)
		h7, ok7 := asset.Geohash(*lat, *lng, 7)
		if ok5 && ok7 {
			g5, g7 = &h5, &h7
		}
	}
	var exif any
	if x.ExifRaw != nil {
		exif = string(x.ExifRaw)
	}
	// sqlc:unsupported confine ApplyExtractedMetadata
	if _, err := tx.Exec(`UPDATE assets SET specific_metadata = ?2, exif_raw = ?3,
			taken_time = CASE WHEN ?4 IS NOT NULL THEN ?4 ELSE COALESCE(taken_time, upload_time) END,
			capture_offset_minutes = COALESCE(?5, capture_offset_minutes),
			gps_latitude = ?6, gps_longitude = ?7, gps_geohash_5 = ?8, gps_geohash_7 = ?9,
			width = COALESCE(?10, width), height = COALESCE(?11, height), duration = COALESCE(?12, duration),
			rating = COALESCE(?13, rating), colors = COALESCE(?14, colors)
		WHERE asset_id = ?1`, x.Asset.String(), string(spec), exif, optionalTime(x.TakenTime), x.CaptureOffset,
		lat, lng, g5, g7, x.Width, x.Height, x.Duration, imp.Rating, colorsColumn(x.Colors)); err != nil {
		return Applied{}, fmt.Errorf("write extracted metadata: %w", err)
	}
	if first {
		if err := (Tags{}).ImportKeywords(tx, x.Asset, imp.Keywords); err != nil {
			return Applied{}, err
		}
	}
	if x.ComponentRelation != "" {
		if err := (MediaItems{}).ReconcileRelation(tx, x.Asset, x.ComponentRelation); err != nil {
			return Applied{}, err
		}
	}
	return Applied{Owner: a.Owner, Type: a.Type, Specific: spec, FirstExtraction: first}, nil
}
