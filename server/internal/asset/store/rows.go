package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

var (
	// ErrNotFound is an Asset, entry or media item that does not exist.
	ErrNotFound = errors.New("asset: not found")
	// ErrStale is a compare-and-swap that found the row moved on: the entry's
	// revision or state is no longer the one the caller read (the scan's
	// errStale, legacy: storage/scan/hash.go).
	ErrStale = errors.New("asset: the row changed since it was read")
	// ErrInvalid is a request with a value outside the closed sets.
	ErrInvalid = errors.New("asset: invalid request")
)

// Asset is the facts of one assets row, but for exif_raw (read by ExifRaw).
type Asset struct {
	ID                   id.ID
	Owner                owner.UserID
	ContentID            id.ID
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
	UpdatedAt            time.Time
	GPSLatitude          *float64
	GPSLongitude         *float64
	GPSGeohash5          *string
	GPSGeohash7          *string
	Colors               *asset.Colors // nil until computed
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("asset: stored identifier %q: %w", s, err)
	}
	return v, nil
}

// assetRow is the row of every query that reads an Asset's columns; the
// other queries' rows convert to it.
type assetRow = assetByIDRow

func toAsset(r assetRow) (Asset, error) {
	a := Asset{
		OriginalFilename: r.OriginalFilename, MimeType: r.MimeType, Width: r.Width, Height: r.Height,
		Duration: r.Duration, CaptureOffsetMinutes: r.CaptureOffsetMinutes, Rating: r.Rating, Status: r.Status,
		GPSLatitude: r.GPSLatitude, GPSLongitude: r.GPSLongitude, GPSGeohash5: r.GPSGeohash5, GPSGeohash7: r.GPSGeohash7,
		Colors: asset.ParseColors(r.Colors),
	}
	var err error
	if a.ID, err = parseID(r.AssetID); err != nil {
		return Asset{}, err
	}
	if a.ContentID, err = parseID(r.ContentID); err != nil {
		return Asset{}, err
	}
	a.Owner, a.Type, a.Lifecycle = owner.UserID(r.OwnerID), asset.Type(r.Type), asset.LifecycleState(r.LifecycleState)
	if r.SpecificMetadata != nil {
		a.SpecificMetadata = *r.SpecificMetadata
	}
	a.Liked = r.Liked != 0
	a.UploadTime, a.UpdatedAt = r.UploadTime.Time, r.UpdatedAt.Time
	if r.TakenTime.Valid {
		t := r.TakenTime.Time
		a.TakenTime = &t
	}
	return a, nil
}

// Entry is one repository_entries row.
type Entry struct {
	ID           id.ID
	Repository   id.ID
	Path         string
	PathKey      string
	ParentKey    string
	Kind         asset.EntryKind
	Stat         asset.Stat
	State        asset.EntryState
	ContentID    id.ID // zero when unbound
	AssetID      id.ID // zero when unbound
	Revision     int64
	MissingSince *time.Time
	TrashID      id.ID // zero unless trashed
	UpdatedAt    time.Time
}

func optionalID(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, nil
	}
	return parseID(*s)
}

// entryRow is the row of every query that reads an entry's columns; the
// other queries' rows convert to it.
type entryRow = entryByIDRow

func toEntry(r entryRow) (Entry, error) {
	e := Entry{
		Path: r.Path, PathKey: r.PathKey, ParentKey: r.ParentKey, Kind: asset.EntryKind(r.Kind),
		State: asset.EntryState(r.State), Revision: r.Revision, UpdatedAt: r.UpdatedAt.Time,
		Stat: asset.Stat{
			Size: r.Size, MtimeNS: r.MtimeNs, CtimeNS: r.CtimeNs, FileID: r.FileID, CheckedNS: r.StatCheckedNs,
			QuickFingerprint: r.QuickFingerprint, QuickFingerprintVersion: r.QuickFingerprintVersion,
		},
	}
	var err error
	if e.ID, err = parseID(r.EntryID); err != nil {
		return Entry{}, err
	}
	if e.Repository, err = parseID(r.RepositoryID); err != nil {
		return Entry{}, err
	}
	if e.ContentID, err = optionalID(r.ContentID); err != nil {
		return Entry{}, err
	}
	if e.AssetID, err = optionalID(r.AssetID); err != nil {
		return Entry{}, err
	}
	if e.TrashID, err = optionalID(r.TrashID); err != nil {
		return Entry{}, err
	}
	if r.MissingSince.Valid {
		t := r.MissingSince.Time
		e.MissingSince = &t
	}
	return e, nil
}

// oneEntry converts the row of a :one entry query.
func oneEntry[R any](r R, err error, conv func(R) entryRow) (Entry, error) {
	if err != nil {
		return Entry{}, err
	}
	return toEntry(conv(r))
}

// toEntries converts the rows of a :many entry query.
func toEntries[R any](rows []R, err error, conv func(R) entryRow) ([]Entry, error) {
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, r := range rows {
		e, err := toEntry(conv(r))
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// entries reads the rows of a statement built at run time (or one sqlc
// cannot compile) in entryRow's column order.
func entries(rows db.Rows) ([]Entry, error) {
	defer func() { _ = rows.Close() }()
	var out []Entry
	for rows.Next() {
		var r entryRow
		if err := rows.Scan(&r.EntryID, &r.RepositoryID, &r.Path, &r.PathKey, &r.ParentKey, &r.Kind, &r.Size, &r.MtimeNs,
			&r.CtimeNs, &r.FileID, &r.StatCheckedNs, &r.State, &r.ContentID, &r.QuickFingerprint, &r.QuickFingerprintVersion,
			&r.AssetID, &r.Revision, &r.MissingSince, &r.TrashID, &r.UpdatedAt); err != nil {
			return nil, err
		}
		e, err := toEntry(r)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// optional is the text of an id, nil when it is zero.
func optional(i id.ID) *string {
	if i.IsZero() {
		return nil
	}
	s := i.String()
	return &s
}

func optionalTime(t *time.Time) db.Time {
	if t == nil {
		return db.Time{}
	}
	return db.TimeOf(*t)
}
