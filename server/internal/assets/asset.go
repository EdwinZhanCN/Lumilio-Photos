package assets

import (
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"
	"server/internal/storage/artifact"

	"github.com/google/uuid"
)

// Asset is an Asset as the library shows it: its identity, file facts,
// capture facts, user metadata, and processing status.
type Asset struct {
	AssetID          uuid.UUID
	OwnerID          *int32
	ContentID        uuid.UUID
	Type             string
	OriginalFilename string
	MimeType         string
	Width            *int64
	Height           *int64
	Duration         *float64
	// UploadTime is the zero time when the catalog has none.
	UploadTime time.Time
	// TakenTime is nil when the capture time is unknown.
	TakenTime            *time.Time
	CaptureOffsetMinutes *int64
	GPSLatitude          *float64
	GPSLongitude         *float64
	Rating               *int64
	Liked                bool
	LifecycleState       string
	SpecificMetadata     assetmeta.SpecificMetadata
	// Status is the stored processing status document.
	Status dbtypes.JSON
}

func toAsset(row repo.Asset) Asset {
	return Asset{
		AssetID:              row.AssetID,
		OwnerID:              row.OwnerID,
		ContentID:            row.ContentID,
		Type:                 row.Type,
		OriginalFilename:     row.OriginalFilename,
		MimeType:             row.MimeType,
		Width:                row.Width,
		Height:               row.Height,
		Duration:             row.Duration,
		UploadTime:           timeOrZero(row.UploadTime),
		TakenTime:            timePointer(row.TakenTime),
		CaptureOffsetMinutes: row.CaptureOffsetMinutes,
		GPSLatitude:          row.GpsLatitude,
		GPSLongitude:         row.GpsLongitude,
		Rating:               row.Rating,
		Liked:                row.Liked,
		LifecycleState:       row.LifecycleState,
		SpecificMetadata:     row.SpecificMetadata,
		Status:               row.Status,
	}
}

// toAssets maps rows in order; nil stays nil and empty stays empty.
func toAssets(rows []repo.Asset) []Asset {
	if rows == nil {
		return nil
	}
	out := make([]Asset, len(rows))
	for i, row := range rows {
		out[i] = toAsset(row)
	}
	return out
}

func toAssetPointer(row repo.Asset) *Asset {
	asset := toAsset(row)
	return &asset
}

func timeOrZero(value dbtypes.Timestamp) time.Time {
	if !value.Valid {
		return time.Time{}
	}
	return value.Time
}

func timePointer(value dbtypes.Timestamp) *time.Time {
	if !value.Valid {
		return nil
	}
	t := value.Time
	return &t
}

// Tag is a tag definition: a name an Asset can be tagged with.
type Tag struct {
	TagID   int32
	TagName string
	// Category is nil for an uncategorized tag.
	Category *string
}

func toTag(row repo.Tag) Tag {
	return Tag{TagID: row.TagID, TagName: row.TagName, Category: row.Category}
}

func toTags(rows []repo.Tag) []Tag {
	if rows == nil {
		return nil
	}
	out := make([]Tag, len(rows))
	for i, row := range rows {
		out[i] = toTag(row)
	}
	return out
}

// ThumbnailFile is where one stored thumbnail of an Asset lives: the
// artifact in its Repository's private tree.
type ThumbnailFile struct {
	AssetID      uuid.UUID
	Size         string
	MimeType     string
	RepositoryID uuid.UUID
	// Artifact names the thumbnail's file; Artifact.Name is its file name.
	Artifact artifact.Identity
}

func toThumbnailFile(row repo.Thumbnail) ThumbnailFile {
	return ThumbnailFile{
		AssetID:      row.AssetID,
		Size:         row.Size,
		MimeType:     row.MimeType,
		RepositoryID: row.RepositoryID,
		Artifact:     artifact.ThumbnailIdentity(row.ArtifactFence, row.ArtifactVersion, row.ArtifactName),
	}
}
