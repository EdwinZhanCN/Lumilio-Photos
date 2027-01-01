// Package store is the read side of the browse unit: the lists, the timeline,
// the collections (rated, liked, tags, folders, map points), the filter options
// and the library statistics. It owns no table; every statement reads tables of
// the units built before it (assets, media items, stacks, albums, people,
// places, the pipeline's stage rows) in one snapshot, and a read model that
// joins them lives here (DESIGN 6.3, amendment 301). Every read takes an
// owner.Scope first (INV-07): an Of scope sees only its user's Assets, Everyone
// and System see every owner's, and the invalid scope sees nothing.
//
// The unified media-item queries are the old ones (legacy:
// server/internal/catalog/repo/queries/assets_02.sql to assets_05.sql,
// server/internal/catalog/timeline_buckets.go): one eligible set, built once
// from the media-item facts and every filter, from which the page, the counts
// and the timeline are read.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// ownerArg is the owner filter a run-time statement binds from the scope: NULL
// for Everyone and System, the user's id for an Of scope. The invalid scope
// sees nothing, so ok is false and the caller answers as for an empty library.
func ownerArg(sc owner.Scope) (arg any, ok bool) {
	who, ok := ownerParam(sc)
	if !ok || who == nil {
		return nil, ok
	}
	return *who, true
}

// ownerParam is ownerArg as a generated statement binds it: nil for Everyone
// and System, the user's id for an Of scope; ok is false for the invalid scope.
func ownerParam(sc owner.Scope) (*int64, bool) {
	if u, one := sc.User(); one {
		v := int64(u)
		return &v, true
	}
	if sc.IsEveryone() || sc.IsSystem() {
		return nil, true
	}
	return nil, false
}

// MediaItem is one logical media item as browsed: the primary Asset carries
// the thumbnail and detail payload, the facts describe the component files,
// and Stack locates its presentation stack (zero when unstacked).
type MediaItem struct {
	ID             id.ID
	Kind           string
	Primary        assetstore.Asset
	ComponentCount int64
	HasRAW         bool
	HasJPEG        bool
	HasEdited      bool
	HasLiveMotion  bool
	Stack          id.ID
	StackKind      string
}

// StackMember references one stack member at media-item granularity.
type StackMember struct{ MediaItem, PrimaryAsset id.ID }

// Stack is a collapsed presentation-stack row: the cover, the full visible
// membership in stack order and the members that matched the query.
type Stack struct {
	ID      id.ID
	Kind    string
	Cover   MediaItem
	Members []StackMember
	Matched []StackMember
}

// Item is one gallery row: exactly one of Media and Stack is set.
type Item struct {
	Media *MediaItem
	Stack *Stack
}

// ItemsPage is a browse page: the rows, the number of rows after the stack
// collapse, the number of matching media items and of their component files.
type ItemsPage struct {
	Items           []Item
	TotalVisible    int64
	TotalMediaItems int64
	TotalFiles      int64
}

type scanner interface{ Scan(dest ...any) error }

// assetColumns are the columns of one assets row, qualified by alias, in the
// order scanAsset reads them.
func assetColumns(alias string) string {
	cols := []string{
		"asset_id", "owner_id", "content_id", "type", "original_filename", "mime_type", "width", "height", "duration", "upload_time",
		"taken_time", "capture_offset_minutes", "lifecycle_state", "specific_metadata", "rating", "liked", "status", "updated_at",
		"gps_latitude", "gps_longitude", "gps_geohash_5", "gps_geohash_7", "colors",
	}
	out := ""
	for i, c := range cols {
		if i > 0 {
			out += ", "
		}
		out += alias + "." + c
	}
	return out
}

// assetCols is the row of a generated statement that reads the columns of
// assetColumns in their order (Rated, Liked): each such row converts to it.
type assetCols struct {
	AssetID              string
	OwnerID              int64
	ContentID            string
	Type                 string
	OriginalFilename     string
	MimeType             string
	Width                *int64
	Height               *int64
	Duration             *float64
	UploadTime           db.Time
	TakenTime            db.Time
	CaptureOffsetMinutes *int64
	LifecycleState       string
	SpecificMetadata     *string
	Rating               *int64
	Liked                int64
	Status               string
	UpdatedAt            db.Time
	GPSLatitude          *float64
	GPSLongitude         *float64
	GPSGeohash5          *string
	GPSGeohash7          *string
	Colors               *string
}

// assetOf is the Asset of one such row, as scanAssetWith reads it.
func assetOf(r assetCols) (assetstore.Asset, error) {
	assetID, err := parseID(r.AssetID)
	if err != nil {
		return assetstore.Asset{}, err
	}
	content, err := parseID(r.ContentID)
	if err != nil {
		return assetstore.Asset{}, err
	}
	a := assetstore.Asset{
		ID: assetID, Owner: owner.UserID(r.OwnerID), ContentID: content, Type: asset.Type(r.Type),
		OriginalFilename: r.OriginalFilename, MimeType: r.MimeType, Width: r.Width, Height: r.Height, Duration: r.Duration,
		UploadTime: r.UploadTime.Time, TakenTime: optTime(r.TakenTime), CaptureOffsetMinutes: r.CaptureOffsetMinutes,
		Lifecycle: asset.LifecycleState(r.LifecycleState), Rating: r.Rating, Liked: r.Liked != 0, Status: r.Status,
		UpdatedAt: r.UpdatedAt.Time, GPSLatitude: r.GPSLatitude, GPSLongitude: r.GPSLongitude, Colors: asset.ParseColors(r.Colors),
		GPSGeohash5: r.GPSGeohash5, GPSGeohash7: r.GPSGeohash7,
	}
	if r.SpecificMetadata != nil {
		a.SpecificMetadata = *r.SpecificMetadata
	}
	return a, nil
}

// scanAssetWith scans the columns of assetColumns, preceded by the extra
// destinations.
func scanAssetWith(r scanner, before ...any) (assetstore.Asset, error) {
	var (
		a                      assetstore.Asset
		typ, lc                string
		meta, colors           *string
		liked, owner64         int64
		upload, taken, updated db.Time
	)
	dest := append(before, &a.ID, &owner64, &a.ContentID, &typ, &a.OriginalFilename, &a.MimeType, &a.Width, &a.Height, &a.Duration, &upload,
		&taken, &a.CaptureOffsetMinutes, &lc, &meta, &a.Rating, &liked, &a.Status, &updated,
		&a.GPSLatitude, &a.GPSLongitude, &a.GPSGeohash5, &a.GPSGeohash7, &colors)
	if err := r.Scan(dest...); err != nil {
		return assetstore.Asset{}, err
	}
	a.Owner, a.Type, a.Lifecycle = owner.UserID(owner64), asset.Type(typ), asset.LifecycleState(lc)
	if meta != nil {
		a.SpecificMetadata = *meta
	}
	a.Liked, a.Colors = liked != 0, asset.ParseColors(colors)
	a.UploadTime, a.UpdatedAt = upload.Time, updated.Time
	if taken.Valid {
		t := taken.Time
		a.TakenTime = &t
	}
	return a, nil
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("browse store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

// decodeMembers reads json_group_array(json_object('media_item_id', ...,
// 'primary_asset_id', ...)): a member with either id empty is skipped, one that
// does not parse is an error.
func decodeMembers(raw *string) ([]StackMember, error) {
	if raw == nil || *raw == "" {
		return []StackMember{}, nil
	}
	var decoded []struct {
		MediaItemID    string `json:"media_item_id"`
		PrimaryAssetID string `json:"primary_asset_id"`
	}
	if err := json.Unmarshal([]byte(*raw), &decoded); err != nil {
		return nil, err
	}
	out := make([]StackMember, 0, len(decoded))
	for _, e := range decoded {
		if e.MediaItemID == "" || e.PrimaryAssetID == "" {
			continue
		}
		item, err := parseID(e.MediaItemID)
		if err != nil {
			return nil, err
		}
		primary, err := parseID(e.PrimaryAssetID)
		if err != nil {
			return nil, err
		}
		out = append(out, StackMember{MediaItem: item, PrimaryAsset: primary})
	}
	return out, nil
}

// optID is the identifier of an optional id column, nil for NULL.
func optID(s *string) (*id.ID, error) {
	if s == nil {
		return nil, nil
	}
	v, err := parseID(*s)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func optTime(t db.Time) *time.Time {
	if !t.Valid {
		return nil
	}
	v := t.Time
	return &v
}

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

// optText is the bound form of an optional text: nil for none.
func optText(s *string) any {
	if s == nil {
		return nil
	}
	return *s
}

func optInt(v *int64) any {
	if v == nil {
		return nil
	}
	return *v
}

func optFloat(v *float64) any {
	if v == nil {
		return nil
	}
	return *v
}

// optBool is a boolean bound as 0 or 1, NULL for none.
func optBool(v *bool) any {
	if v == nil {
		return nil
	}
	if *v {
		return int64(1)
	}
	return int64(0)
}

func optMicros(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UTC().UnixMicro()
}

func optList(values []string) any {
	if p := db.StringsParam(values); p != nil {
		return *p
	}
	return nil
}
