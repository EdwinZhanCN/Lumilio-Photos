package core

import (
	"encoding/json"
	"time"

	"server/internal/catalog/dbtypes"
	"server/internal/catalog/repo"
	"server/internal/media/assetmeta"

	"github.com/google/uuid"
)

// AssetFilter is the metadata filter [AuthorizedLibrary.FilterAssetIDs]
// materializes. A nil pointer, an empty string, or an empty list leaves its
// condition out; the owner is always the library's.
type AssetFilter struct {
	// DateFrom and DateTo bound the capture time, both inclusive.
	DateFrom *time.Time
	DateTo   *time.Time
	// AssetType is PHOTO, VIDEO, or AUDIO.
	AssetType *string
	// FilenameContains matches a substring of the original filename.
	FilenameContains *string
	Composition      string
	StackMembership  string
	StackKinds       []string
	Rating           *int32
	Liked            *bool
	Place            *string
	CameraModel      *string
	LensModel        *string
	AlbumID          *int32
	// TagNames requires every listed tag.
	TagNames []string
	// Limit caps the media items returned.
	Limit int64
}

// mediaItemRefsParams maps f to the query parameters. The query's
// conditions are untyped, so an unset condition stays a nil interface rather
// than a typed nil pointer.
func mediaItemRefsParams(f AssetFilter, ownerID *int32) repo.GetMediaItemRefsUnifiedParams {
	params := repo.GetMediaItemRefsUnifiedParams{
		OwnerID:    ownerID,
		Limit:      f.Limit,
		StackKinds: dbtypes.StringsJSONParam(f.StackKinds),
		TagNames:   dbtypes.StringsJSONParam(f.TagNames),
	}
	if f.DateFrom != nil {
		params.DateFrom = dbtypes.NewTimestamp(*f.DateFrom)
	}
	if f.DateTo != nil {
		params.DateTo = dbtypes.NewTimestamp(*f.DateTo)
	}
	if f.AssetType != nil {
		params.AssetType = f.AssetType
	}
	if f.FilenameContains != nil {
		operator := "contains"
		params.FilenameVal = f.FilenameContains
		params.FilenameOperator = &operator
	}
	if f.Composition != "" {
		params.Composition = f.Composition
	}
	if f.StackMembership != "" {
		params.StackMembership = f.StackMembership
	}
	if f.Rating != nil {
		params.Rating = f.Rating
	}
	if f.Liked != nil {
		params.Liked = f.Liked
	}
	if f.Place != nil {
		params.Place = f.Place
	}
	if f.CameraModel != nil {
		params.CameraModel = f.CameraModel
	}
	if f.LensModel != nil {
		params.LensModel = f.LensModel
	}
	if f.AlbumID != nil {
		params.AlbumID = f.AlbumID
	}
	return params
}

// EventMatch is one Event [AuthorizedLibrary.LookupEvents] found.
type EventMatch struct {
	EventID string
	// StartAt and EndAt are the Event's bounds as the Event resolver stores
	// them.
	StartAt int64
	EndAt   int64
	// TitleOverride is the owner's title, nil when the Event has none.
	TitleOverride *string
	MediaCount    int64
}

func toEventMatches(rows []repo.AgentLookupEventsRow) []EventMatch {
	if rows == nil {
		return nil
	}
	out := make([]EventMatch, len(rows))
	for i, row := range rows {
		out[i] = EventMatch{
			EventID: row.EventID, StartAt: row.StartAt, EndAt: row.EndAt,
			TitleOverride: row.TitleOverride, MediaCount: row.MediaCount,
		}
	}
	return out
}

// PersonMatch is one person [AuthorizedLibrary.LookupPeople] found.
type PersonMatch struct {
	PersonID int32
	// Name is nil for an unnamed person.
	Name       *string
	AssetCount int64
}

func toPersonMatches(rows []repo.AgentLookupPeopleRow) []PersonMatch {
	if rows == nil {
		return nil
	}
	out := make([]PersonMatch, len(rows))
	for i, row := range rows {
		out[i] = PersonMatch{PersonID: row.ClusterID, Name: row.Name, AssetCount: row.AssetCount}
	}
	return out
}

// AlbumMatch is one album [AuthorizedLibrary.LookupAlbums] found.
type AlbumMatch struct {
	AlbumID    int32
	Title      string
	AssetCount int64
}

func toAlbumMatches(rows []repo.AgentLookupAlbumsRow) []AlbumMatch {
	if rows == nil {
		return nil
	}
	out := make([]AlbumMatch, len(rows))
	for i, row := range rows {
		out[i] = AlbumMatch{AlbumID: row.AlbumID, Title: row.Title, AssetCount: row.AssetCount}
	}
	return out
}

// Album is an album the library's owner holds.
type Album struct {
	AlbumID int32
	Name    string
}

func toAlbum(row repo.Album) Album {
	return Album{AlbumID: row.AlbumID, Name: row.AlbumName}
}

// Person is a person in the library's owner's library.
type Person struct {
	PersonID int32
	// Name is nil for an unnamed person.
	Name *string
}

func toPerson(row repo.GetPersonByIDScopedRow) Person {
	return Person{PersonID: row.ClusterID, Name: row.ClusterName}
}

// Asset is an owner-visible Asset as a ref or pin page shows it.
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
	// UploadTime is the zero time when the row has none.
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

func toAssets(rows []repo.Asset) []Asset {
	if rows == nil {
		return nil
	}
	out := make([]Asset, len(rows))
	for i, row := range rows {
		out[i] = Asset{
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
	return out
}

// AestheticScore is an Asset's aesthetic quality score.
type AestheticScore struct {
	AssetID uuid.UUID
	Score   float64
}

func toAestheticScores(rows []repo.AgentAssetAestheticScoresRow) []AestheticScore {
	if rows == nil {
		return nil
	}
	out := make([]AestheticScore, len(rows))
	for i, row := range rows {
		out[i] = AestheticScore{AssetID: row.AssetID, Score: row.Score}
	}
	return out
}

// AssetInspection is the type and type-specific metadata of an Asset.
type AssetInspection struct {
	AssetID          uuid.UUID
	Type             string
	SpecificMetadata assetmeta.SpecificMetadata
}

func toAssetInspections(rows []repo.AgentInspectAssetsRow) []AssetInspection {
	if rows == nil {
		return nil
	}
	out := make([]AssetInspection, len(rows))
	for i, row := range rows {
		out[i] = AssetInspection{AssetID: row.AssetID, Type: row.Type, SpecificMetadata: row.SpecificMetadata}
	}
	return out
}

// OCRText is one stored OCR text region of an Asset, with the Asset's
// facts repeated on every region. An Asset without OCR text has one entry
// with an empty TextContent.
type OCRText struct {
	AssetID          uuid.UUID
	OriginalFilename string
	Type             string
	HasOCRResult     bool
	RegionCount      int64
	TextContent      string
}

func toOCRTexts(rows []repo.AgentReadOCRDocumentsRow) []OCRText {
	if rows == nil {
		return nil
	}
	out := make([]OCRText, len(rows))
	for i, row := range rows {
		out[i] = OCRText{
			AssetID: row.AssetID, OriginalFilename: row.OriginalFilename, Type: row.Type,
			HasOCRResult: row.HasOcrResult != 0, RegionCount: row.RegionCount, TextContent: row.TextContent,
		}
	}
	return out
}

// AssetPeek is the one-line description of an Asset that peek shows.
type AssetPeek struct {
	AssetID          uuid.UUID
	OriginalFilename string
	Type             string
	// CapturedAt is nil when the capture time is unknown.
	CapturedAt *time.Time
	Rating     *int64
	Liked      bool
	// Place is the Asset's place name, empty when it has none.
	Place string
	// People are the names of the people in the Asset.
	People []string
}

func toAssetPeeks(rows []repo.AgentPeekAssetsRow) []AssetPeek {
	if rows == nil {
		return nil
	}
	out := make([]AssetPeek, len(rows))
	for i, row := range rows {
		out[i] = AssetPeek{
			AssetID: row.AssetID, OriginalFilename: row.OriginalFilename, Type: row.Type,
			CapturedAt: timePointer(row.CapturedAt), Rating: row.Rating, Liked: row.Liked,
			Place: sqliteText(row.Place), People: sqliteStringSlice(row.People),
		}
	}
	return out
}

// sqliteText reads a TEXT column the driver returns untyped.
func sqliteText(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []byte:
		return string(typed)
	case *string:
		if typed != nil {
			return *typed
		}
	}
	return ""
}

// sqliteStringSlice reads a JSON array of strings the driver returns
// untyped.
func sqliteStringSlice(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case string:
		var values []string
		if json.Unmarshal([]byte(typed), &values) == nil {
			return values
		}
	case []byte:
		var values []string
		if json.Unmarshal(typed, &values) == nil {
			return values
		}
	}
	return nil
}

// PHashEmbedding is an Asset's perceptual-hash embedding.
type PHashEmbedding struct {
	AssetID uuid.UUID
	// Vector is nil when the Asset has no embedding.
	Vector []float32
}

func toPHashEmbeddings(rows []repo.GetPHashEmbeddingsByAssetIDsRow) []PHashEmbedding {
	if rows == nil {
		return nil
	}
	out := make([]PHashEmbedding, len(rows))
	for i, row := range rows {
		out[i] = PHashEmbedding{AssetID: row.AssetID, Vector: []float32(row.Vector)}
	}
	return out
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
