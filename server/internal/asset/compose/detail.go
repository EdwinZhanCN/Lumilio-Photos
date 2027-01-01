package compose

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/storage"
)

// Detail is the read of one Asset with the relations its detail view can show
// (legacy: GetAssetWithRelations, assets/detail.go).
type Detail struct{}

// Row is the Asset's own columns the detail shows.
type Row struct {
	ID                   id.ID
	Owner                owner.UserID
	Content              id.ID
	Type                 asset.Type
	OriginalFilename     string
	MimeType             string
	Width, Height        *int64
	Duration             *float64
	UploadTime           time.Time
	TakenTime            *time.Time
	CaptureOffsetMinutes *int64
	Lifecycle            asset.LifecycleState
	SpecificMetadata     string // JSON; "" when NULL
	Rating               *int64
	Liked                bool
	Status               string // JSON
	GPSLatitude          *float64
	GPSLongitude         *float64
	Colors               *asset.Colors
}

// Placement is the Repository an Asset's file is in and its path there, from
// the Repository's root.
type Placement struct {
	Repository id.ID
	Name       string
	Role       storage.RoleState
	Path       string
}

// Thumbnail is one stored thumbnail of an Asset.
type Thumbnail struct {
	ID       int64
	Size     string
	MimeType string
}

// Tag is one tag on an Asset.
type Tag struct {
	ID         int64
	Name       string
	Confidence float64
	Source     string
}

// Prediction is one species prediction of an Asset.
type Prediction struct {
	Label string
	Score float64
}

// TextItem is one recognized text item; BoundingBox is JSON.
type TextItem struct {
	ID          int64
	Text        string
	Confidence  float64
	BoundingBox json.RawMessage
	TextLength  int64
	AreaPixels  *float64
}

// OCR is the recognized text of an Asset, its items in the id order.
type OCR struct {
	Model            string
	Total            int64
	ProcessingTimeMs *int64
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Items            []TextItem
}

// Face is one detected face; BoundingBox is JSON.
type Face struct {
	ID          int64
	FaceID      *string
	BoundingBox json.RawMessage
	Confidence  float64
	AgeGroup    *string
	Gender      *string
	Ethnicity   *string
	Expression  *string
	IsPrimary   bool
	ClusterID   *int64
	ClusterName *string
}

// Faces is the detected faces of an Asset, the primary face first, then by
// confidence.
type Faces struct {
	Model            string
	Total            int64
	ProcessingTimeMs *int64
	CreatedAt        time.Time
	UpdatedAt        time.Time
	Items            []Face
}

// Read is an Asset with its content's size and hash and its relations. OCR and
// Faces are nil when the Asset has no such result. Albums are the albums the
// Asset is in that the scope sees, by name. Placement is nil when no file entry
// is the Asset's any more.
type Read struct {
	Row         Row
	FileSize    int64
	Hash        string
	Placement   *Placement
	Thumbnails  []Thumbnail
	Tags        []Tag
	Albums      []album.Membership
	Predictions []Prediction
	OCR         *OCR
	Faces       *Faces
}

// Of reads an Asset the scope sees, in any lifecycle state; ErrNoAsset when
// there is none.
func (Detail) Of(sc owner.Scope, aid id.ID) db.Read[Read] {
	return func(q db.Query) (Read, error) {
		arg, ok := ownerArg(sc)
		if !ok {
			return Read{}, ErrNoAsset
		}
		r, err := row(q, arg, aid)
		if err != nil {
			return Read{}, err
		}
		if r.Placement, err = placement(q, aid); err != nil {
			return Read{}, err
		}
		if r.Thumbnails, err = thumbnails(q, aid); err != nil {
			return Read{}, err
		}
		if r.Tags, err = tags(q, aid); err != nil {
			return Read{}, err
		}
		if r.Albums, err = (albumstore.Albums{}).OfAsset(sc, aid)(q); err != nil {
			return Read{}, fmt.Errorf("read albums: %w", err)
		}
		if r.Predictions, err = predictions(q, aid); err != nil {
			return Read{}, err
		}
		if r.OCR, err = ocr(q, aid); err != nil {
			return Read{}, err
		}
		if r.Faces, err = faces(q, aid); err != nil {
			return Read{}, err
		}
		return r, nil
	}
}

func row(q db.Query, arg *int64, aid id.ID) (Read, error) {
	x, err := assetDetail(q, assetDetailParams{AssetID: aid.String(), OwnerID: arg})
	if errors.Is(err, db.ErrNoRows) {
		return Read{}, ErrNoAsset
	}
	if err != nil {
		return Read{}, fmt.Errorf("read an Asset with its content: %w", err)
	}
	a := Row{
		Owner: owner.UserID(x.OwnerID), Type: asset.Type(x.Type), OriginalFilename: x.OriginalFilename, MimeType: x.MimeType,
		Width: x.Width, Height: x.Height, Duration: x.Duration, UploadTime: x.UploadTime.Time,
		CaptureOffsetMinutes: x.CaptureOffsetMinutes, Lifecycle: asset.LifecycleState(x.LifecycleState),
		Rating: x.Rating, Liked: x.Liked != 0, Status: x.Status, GPSLatitude: x.GPSLatitude, GPSLongitude: x.GPSLongitude,
		Colors: asset.ParseColors(x.Colors),
	}
	if a.ID, err = id.Parse(x.AssetID); err != nil {
		return Read{}, fmt.Errorf("asset compose: bad identifier %q: %w", x.AssetID, err)
	}
	if a.Content, err = id.Parse(x.ContentID); err != nil {
		return Read{}, fmt.Errorf("asset compose: bad identifier %q: %w", x.ContentID, err)
	}
	if x.TakenTime.Valid {
		t := x.TakenTime.Time
		a.TakenTime = &t
	}
	if x.SpecificMetadata != nil {
		a.SpecificMetadata = *x.SpecificMetadata
	}
	return Read{Row: a, Hash: x.FullHash, FileSize: x.FileSize}, nil
}

func placement(q db.Query, aid id.ID) (*Placement, error) {
	r, err := assetPlacement(q, assetPlacementParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read where an Asset's file is: %w", err)
	}
	rid, err := id.Parse(r.RepoID)
	if err != nil {
		return nil, fmt.Errorf("asset compose: bad identifier %q: %w", r.RepoID, err)
	}
	return &Placement{Repository: rid, Name: r.Name, Role: storage.RoleState(r.Role), Path: r.Path}, nil
}

// thumbnails lists the stored thumbnails, small, medium, large; a size of no
// rank (the waveform) sorts first, as the old CASE left it (NULL).
func thumbnails(q db.Query, aid id.ID) ([]Thumbnail, error) {
	rows, err := assetThumbnails(q, assetThumbnailsParams{AssetID: aid.String()})
	if err != nil {
		return nil, fmt.Errorf("read thumbnails: %w", err)
	}
	var out []Thumbnail
	for _, r := range rows {
		out = append(out, Thumbnail{ID: r.ThumbnailID, Size: r.Size, MimeType: r.MimeType})
	}
	return out, nil
}

func tags(q db.Query, aid id.ID) ([]Tag, error) {
	rows, err := assetTagList(q, assetTagListParams{AssetID: aid.String()})
	if err != nil {
		return nil, fmt.Errorf("read tags: %w", err)
	}
	var out []Tag
	for _, r := range rows {
		out = append(out, Tag{ID: r.TagID, Name: r.TagName, Confidence: r.Confidence, Source: r.Source})
	}
	return out, nil
}

func predictions(q db.Query, aid id.ID) ([]Prediction, error) {
	rows, err := assetPredictions(q, assetPredictionsParams{AssetID: aid.String()})
	if err != nil {
		return nil, fmt.Errorf("read species predictions: %w", err)
	}
	var out []Prediction
	for _, r := range rows {
		out = append(out, Prediction(r))
	}
	return out, nil
}

func ocr(q db.Query, aid id.ID) (*OCR, error) {
	r, err := ocrResult(q, ocrResultParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the OCR result: %w", err)
	}
	o := OCR{Model: r.ModelID, Total: r.TotalCount, ProcessingTimeMs: r.ProcessingTimeMs, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
	items, err := ocrItems(q, ocrItemsParams{AssetID: aid.String()})
	if err != nil {
		return nil, fmt.Errorf("read OCR text items: %w", err)
	}
	for _, t := range items {
		o.Items = append(o.Items, TextItem{ID: t.ID, Text: t.TextContent, Confidence: t.Confidence,
			BoundingBox: json.RawMessage(t.BoundingBox), TextLength: t.TextLength, AreaPixels: t.AreaPixels})
	}
	return &o, nil
}

func faces(q db.Query, aid id.ID) (*Faces, error) {
	r, err := faceResult(q, faceResultParams{AssetID: aid.String()})
	if errors.Is(err, db.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the face result: %w", err)
	}
	f := Faces{Model: r.ModelID, Total: r.TotalFaces, ProcessingTimeMs: r.ProcessingTimeMs, CreatedAt: r.CreatedAt.Time, UpdatedAt: r.UpdatedAt.Time}
	items, err := faceItems(q, faceItemsParams{AssetID: aid.String()})
	if err != nil {
		return nil, fmt.Errorf("read faces: %w", err)
	}
	for _, x := range items {
		f.Items = append(f.Items, Face{ID: x.ID, FaceID: x.FaceID, BoundingBox: json.RawMessage(x.BoundingBox), Confidence: x.Confidence,
			AgeGroup: x.AgeGroup, Gender: x.Gender, Ethnicity: x.Ethnicity, Expression: x.Expression,
			IsPrimary: x.IsPrimary != 0, ClusterID: x.ClusterID, ClusterName: x.ClusterName})
	}
	return &f, nil
}
