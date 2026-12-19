package music

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/id"
)

// Override field names (the CHECK of music_track_overrides).
const (
	FieldTitle           = "title"
	FieldAlbumTitle      = "album_title"
	FieldArtistName      = "artist_name"
	FieldAlbumArtistName = "album_artist_name"
	FieldGenre           = "genre"
	FieldReleaseDate     = "release_date"
	FieldReleasePrec     = "release_precision"
	FieldEdition         = "edition"
	FieldDiscNumber      = "disc_number"
	FieldDiscTotal       = "disc_total"
	FieldTrackNumber     = "track_number"
	FieldTrackTotal      = "track_total"
	FieldCompilation     = "compilation"
	FieldDesignation     = "designation"
	FieldAlbumID         = "album_id"
)

// Values are the effective fields of a track: what the file says, with the
// overrides of the user on top.
type Values struct {
	Designation      Designation
	Album            id.ID
	Title            string
	AlbumTitle       string
	ArtistName       string
	AlbumArtistName  string
	Genre            string
	ReleaseDate      *string
	ReleasePrecision string
	Edition          string
	DiscNumber       *int64
	DiscTotal        *int64
	TrackNumber      *int64
	TrackTotal       *int64
	Compilation      bool
}

// Extract is what an AUDIO Asset's metadata document says: the values, the
// ordered credits and their identifiers, and the release identifier. It is
// kept as evidence on the track row and never inferred by splitting a display
// name (service.go effectiveAudioMetadata).
type Extract struct {
	Values         Values
	Artists        []string
	AlbumArtists   []string
	ArtistIDs      []string
	AlbumArtistIDs []string
	ReleaseID      string
}

// audioDoc is the audio part of an Asset's specific_metadata.
type audioDoc struct {
	Artist           string   `json:"artist"`
	AlbumArtist      string   `json:"album_artist"`
	Album            string   `json:"album"`
	Title            string   `json:"title"`
	Genre            string   `json:"genre"`
	Year             int      `json:"year"`
	Artists          []string `json:"artists"`
	AlbumArtists     []string `json:"album_artists"`
	ArtistIDs        []string `json:"artist_ids"`
	AlbumArtistIDs   []string `json:"album_artist_ids"`
	ReleaseID        string   `json:"release_id"`
	ReleaseDate      string   `json:"release_date"`
	ReleasePrecision string   `json:"release_precision"`
	Edition          string   `json:"edition"`
	DiscNumber       *int     `json:"disc_number"`
	DiscTotal        *int     `json:"disc_total"`
	TrackNumber      *int     `json:"track_number"`
	TrackTotal       *int     `json:"track_total"`
	Compilation      *bool    `json:"compilation"`
}

// ExtractAudio reads the metadata document of an AUDIO Asset. An empty
// document is an Asset with nothing extracted yet: its title is the file name.
func ExtractAudio(specific json.RawMessage, filename string) (Extract, error) {
	var d audioDoc
	if len(specific) > 0 && string(specific) != "null" {
		if err := json.Unmarshal(specific, &d); err != nil {
			return Extract{}, fmt.Errorf("%w: decode audio metadata: %w", ErrInvalid, err)
		}
	}
	title := strings.TrimSpace(d.Title)
	if title == "" {
		title = strings.TrimSpace(filename)
	}
	artists := append([]string(nil), d.Artists...)
	if len(artists) == 0 && strings.TrimSpace(d.Artist) != "" {
		artists = []string{strings.TrimSpace(d.Artist)}
	}
	albumArtists := append([]string(nil), d.AlbumArtists...)
	if len(albumArtists) == 0 && strings.TrimSpace(d.AlbumArtist) != "" {
		albumArtists = []string{strings.TrimSpace(d.AlbumArtist)}
	}
	date := strings.TrimSpace(d.ReleaseDate)
	precision := d.ReleasePrecision
	if date == "" && d.Year > 0 {
		date = fmt.Sprintf("%04d", d.Year)
		precision = "year"
	}
	if precision == "" {
		precision = "unknown"
	}
	v := Values{
		Designation: Music, Title: title, AlbumTitle: strings.TrimSpace(d.Album),
		ArtistName: First(artists), AlbumArtistName: First(albumArtists),
		Genre: strings.TrimSpace(d.Genre), ReleaseDate: optional(date), ReleasePrecision: precision,
		Edition:    strings.TrimSpace(d.Edition),
		DiscNumber: widen(d.DiscNumber), DiscTotal: widen(d.DiscTotal),
		TrackNumber: widen(d.TrackNumber), TrackTotal: widen(d.TrackTotal),
		Compilation: d.Compilation != nil && *d.Compilation,
	}
	return Extract{Values: v, Artists: artists, AlbumArtists: albumArtists, ArtistIDs: d.ArtistIDs,
		AlbumArtistIDs: d.AlbumArtistIDs, ReleaseID: strings.TrimSpace(d.ReleaseID)}, nil
}

func optional(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func widen(v *int) *int64 {
	if v == nil {
		return nil
	}
	w := int64(*v)
	return &w
}

// HasOverride reports whether a row of field exists, present or not: a field
// the user cleared is still the user's.
func HasOverride(overrides []Override, field string) bool {
	for _, o := range overrides {
		if o.Field == field {
			return true
		}
	}
	return false
}

// ApplyOverrides writes the overrides of the user over values, in the order
// of the rows. A text field takes the override's value (empty for NULL) even
// when it is not present; the nullable fields take NULL when it is not
// (service.go applyOverrides).
func ApplyOverrides(v *Values, overrides []Override) {
	for _, o := range overrides {
		val := ""
		if o.Value != nil {
			val = *o.Value
		}
		switch o.Field {
		case FieldTitle:
			v.Title = val
		case FieldAlbumTitle:
			v.AlbumTitle = val
		case FieldArtistName:
			v.ArtistName = val
		case FieldAlbumArtistName:
			v.AlbumArtistName = val
		case FieldGenre:
			v.Genre = val
		case FieldReleaseDate:
			if !o.Present {
				v.ReleaseDate = nil
			} else {
				v.ReleaseDate = &val
			}
		case FieldReleasePrec:
			if o.Present {
				if p, err := ReleasePrecision(val); err == nil {
					v.ReleasePrecision = p
				}
			}
		case FieldEdition:
			v.Edition = val
		case FieldDesignation:
			if Designation(val).Valid() {
				v.Designation = Designation(val)
			}
		case FieldAlbumID:
			if !o.Present {
				v.Album = id.ID{}
			} else if a, err := id.Parse(val); err == nil && !a.IsZero() {
				v.Album = a
			}
		case FieldDiscNumber:
			v.DiscNumber = overrideInt(val, o.Present)
		case FieldDiscTotal:
			v.DiscTotal = overrideInt(val, o.Present)
		case FieldTrackNumber:
			v.TrackNumber = overrideInt(val, o.Present)
		case FieldTrackTotal:
			v.TrackTotal = overrideInt(val, o.Present)
		case FieldCompilation:
			v.Compilation = o.Present && val == "1"
		}
	}
}

func overrideInt(val string, present bool) *int64 {
	if !present || val == "" {
		return nil
	}
	n, err := strconv.ParseInt(val, 10, 64)
	if err != nil || n <= 0 {
		return nil
	}
	return &n
}

// Stored is what a track row already holds that a sync keeps.
type Stored struct {
	Designation Designation
	Album       id.ID
}

// Effective is the values a sync writes (INV-59): the extraction, then the
// stored album and designation (a sync never reassigns them), the first credit
// of the file unless the user fixed it, and the overrides over all of it. A
// reset passes forgetDesignation, which returns the designation to the
// extraction's music (questions.md E152).
func Effective(ex Extract, stored *Stored, overrides []Override, forgetDesignation bool) Values {
	v := ex.Values
	if stored != nil {
		v.Album = stored.Album
		if stored.Designation.Valid() && !forgetDesignation {
			v.Designation = stored.Designation
		}
	}
	if !HasOverride(overrides, FieldArtistName) {
		v.ArtistName = First(ex.Artists)
	}
	if !HasOverride(overrides, FieldAlbumArtistName) {
		v.AlbumArtistName = First(ex.AlbumArtists)
	}
	ApplyOverrides(&v, overrides)
	return v
}

// PositiveOrNil is a number a patch may clear: zero and below are NULL.
func PositiveOrNil(v int64) *int64 {
	if v <= 0 {
		return nil
	}
	return &v
}
