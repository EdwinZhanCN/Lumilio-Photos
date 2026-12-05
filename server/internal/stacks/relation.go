package stacks

import (
	"path/filepath"
	"strings"

	"server/internal/media/file"
)

// Relation is a component's role in its logical media item, stored as
// media_item_assets.relation and answered as a component's relation.
type Relation string

const (
	RelationOriginal       Relation = "original"
	RelationRawOriginal    Relation = "raw_original"
	RelationJpegOriginal   Relation = "jpeg_original"
	RelationEditedVersion  Relation = "edited_version"
	RelationAlternative    Relation = "alternative"
	RelationLivePhotoStill Relation = "live_photo_still"
	RelationLivePhotoVideo Relation = "live_photo_video"
)

// InitialRelation classifies the media_item_assets relation assigned when
// an asset first becomes a component of a logical media item:
//
//	RAW file    → raw_original
//	JPEG file   → jpeg_original
//	other photo → original
//	video/audio → original
//
// This is the single place where component relations are derived from file
// facts. Activation (assets) and the scan's record of a trashed Asset attach
// a new component as plain original before any file facts are known; the
// metadata processors in ingest/processors then derive the precise relation
// here, and the commit coordinator stores it with the extracted metadata.
// Stack detection reconciles stored relations against this function and its
// structural merge classifies through it. No other code may re-derive the
// RAW/JPEG rules from extensions. Later pipeline stages may reclassify a
// component (edited_version, live_photo_*, alternative) but never back to a
// less precise value.
func InitialRelation(validation *file.ValidationResult, filename string) Relation {
	isRAW := file.IsRAWFile(filename)
	mimeType := ""
	if validation != nil {
		isRAW = isRAW || validation.IsRAW
		mimeType = validation.MimeType
	}
	if isRAW {
		return RelationRawOriginal
	}
	ext := strings.ToLower(filepath.Ext(filename))
	if ext == ".jpg" || ext == ".jpeg" || strings.EqualFold(strings.TrimSpace(mimeType), "image/jpeg") {
		return RelationJpegOriginal
	}
	return RelationOriginal
}
