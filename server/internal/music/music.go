// Package music is the pure side of the music unit: the state tables of the
// machines music-track-designation and music-playback-session (DESIGN 5), the
// values the rows hold, and the decisions that choose among the outcomes of a
// cell. A track is the music view of an AUDIO Asset (INV-59), an album, artist,
// playlist and playback session are owner-scoped curation of tracks. The rows
// live in the tables of music/store and are written only by its types
// (DESIGN 6.3). The behaviour is the old server's (legacy:
// server/internal/music/service.go).
package music

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/table"
)

// Page bounds and limits of the old service (service.go:21-26).
const (
	DefaultPageSize    = 50
	MaxPageSize        = 200
	MaxPlaybackEntries = 10000
	PlaybackSessionTTL = 30 * time.Minute
	MaxLyricsBytes     = 65536
	// MaxAgentPlaylist is the most tracks an agent effect puts in a playlist
	// (service.go: "1–100 tracks").
	MaxAgentPlaylist = 100
)

// Refusals of the unit that are not cells of a table. A store returns them
// (or a *table.Refusal of a table) and writes nothing.
var (
	// ErrNotFound is a row that does not exist for the owner, which is the
	// same answer for another owner's row (legacy: sql.ErrNoRows and
	// ErrNotFound, both 404; the recordings of music-owner-scope).
	ErrNotFound = errors.New("music: music item not found")
	// ErrConflict is a stale revision (service.go ErrConflict, 409).
	ErrConflict = errors.New("music: music item changed; refresh and retry")
	// ErrInvalid is a value outside what the request may carry (400).
	ErrInvalid = errors.New("music: invalid music request")
	// ErrPlaybackExpired is the refusal of an entry list of a session that is
	// lapsed, expired or deleted (410).
	ErrPlaybackExpired = errors.New("music: playback session expired")
	// ErrPlaybackTooLarge is a session source of more than MaxPlaybackEntries.
	ErrPlaybackTooLarge = errors.New("music: playback result exceeds the session limit")
	// ErrAccessDenied is a call whose scope does not see the owner it needs.
	ErrAccessDenied = errors.New("music: the scope does not see that owner")
	// ErrTarget is a decision asked for a state the cell does not take; it is
	// a programming error of the caller, never a user's refusal.
	ErrTarget = errors.New("music: the cell does not take that state")
)

// Designation is what a track is for: it appears in music views when it is
// "music" and is kept out of them when it is "other".
type Designation string

// The two designations the catalog accepts.
const (
	Music Designation = "music"
	Other Designation = "other"
)

// Valid reports one of the two designations.
func (d Designation) Valid() bool { return d == Music || d == Other }

// State is the state of the machine music-track-designation the designation
// names.
func (d Designation) State() DesignationState {
	if d == Other {
		return DesignationOther
	}
	return DesignationMusic
}

// Override is one field a user fixed on a track; it survives every later
// extraction until the overrides are reset (INV-59).
type Override struct {
	Field   string
	Value   *string // nil is NULL
	Present bool
}

// Credit is an ordered, owner-scoped credit. A display name is never split on
// punctuation: one embedded credit remains one credit.
type Credit struct {
	Artist      id.ID
	DisplayName string
	Position    int64
	Role        string
}

// Track is the music view of an AUDIO Asset joined with the asset's own facts.
type Track struct {
	ID                      id.ID
	Owner                   owner.UserID
	Designation             Designation
	Album                   id.ID // the zero id for none
	Title                   string
	AlbumTitle              string
	ArtistName              string
	AlbumArtistName         string
	Genre                   string
	ReleaseDate             *string
	ReleasePrecision        string
	Edition                 string
	ReleaseIdentifier       string
	DiscNumber              *int64
	DiscTotal               *int64
	TrackNumber             *int64
	TrackTotal              *int64
	Compilation             bool
	ExtractedSourceRevision int64
	Revision                int64
	OriginalFilename        string
	MimeType                string
	Duration                *float64
	TakenAt                 *time.Time
	Lifecycle               string
	Rating                  *int64
	Liked                   bool
	Artists                 []Credit
	Overrides               []Override
}

// Album is a release of one owner.
type Album struct {
	ID                id.ID
	Owner             owner.UserID
	Title             string
	ReleaseDate       *string
	ReleasePrecision  string
	Edition           string
	ReleaseIdentifier string
	// Cover is the explicit cover asset; the zero id when none. An embedded
	// cover is derived by the reader from the thumbnails of the tracks, a table
	// of a later unit (DESIGN 6.3).
	Cover        id.ID
	Revision     int64
	Favorite     bool
	TrackCount   int64
	ArtistSource string // "extracted" or "manual"
	Artists      []Credit
	Tracks       []Track
}

// Artist is a credited name of one owner.
type Artist struct {
	ID          id.ID
	Owner       owner.UserID
	DisplayName string
	Revision    int64
	Favorite    bool
	TrackCount  int64
	AlbumCount  int64
}

// Playlist is an owner's ordered list of tracks.
type Playlist struct {
	ID          id.ID
	Owner       owner.UserID
	Title       string
	Description string
	Revision    int64
	EntryCount  int64
}

// PlaylistEntry is one place of a playlist; it keeps the saved title when its
// track is gone.
type PlaylistEntry struct {
	ID             string
	Playlist       id.ID
	Track          id.ID // the zero id once the track is gone
	SavedTitle     string
	Position       int64
	IdempotencyKey *string
	Available      bool
	TrackValue     *Track
}

// EntryPosition places one entry in a reorder.
type EntryPosition struct {
	Entry    string
	Position int64
}

// PlaybackSession is a bounded snapshot of what to play (INV-60).
type PlaybackSession struct {
	ID             id.ID
	Owner          owner.UserID
	SourceKind     string
	SourceID       string
	SourceRevision int64
	Status         string
	ExpiresAt      time.Time
	TotalEntries   int64
}

// PlaybackEntry is one snapshotted place of a session with the track as it is
// now.
type PlaybackEntry struct {
	ID          string
	Sequence    int64
	Track       id.ID
	SourceEntry string // "" for none
	SavedTitle  string
	Available   bool
	TrackTitle  string
	TrackArtist string
	TrackAlbum  string
	MimeType    string
	Duration    *float64
}

// PlaybackSource says what a session snapshots.
type PlaybackSource struct {
	Kind      string // query, liked, album or playlist
	ID        string // an album or playlist id; the query text for kind query when empty
	Query     string
	Sort      string
	Artist    string // artist id filter of a query
	LikedOnly bool
}

// Lyrics is a track's lyrics with the revision a writer must name.
type Lyrics struct {
	Content  string
	Revision int64
}

// Page is a window of a list with the total it was cut from.
type Page[T any] struct {
	Items  []T
	Total  int64
	Offset int
	Limit  int
}

// TrackPatch is a PATCH of a track: nil leaves a field, a value overrides it.
type TrackPatch struct {
	Title, AlbumTitle, ArtistName, AlbumArtistName, Genre *string
	ReleaseDate, ReleasePrecision, Edition                *string
	DiscNumber, DiscTotal, TrackNumber, TrackTotal        *int64
	Compilation                                           *bool
	Designation                                           *string
	// Album assigns an album; the zero id clears it.
	Album        *id.ID
	Artists      *[]string
	AlbumArtists *[]string
}

// AlbumPatch is a PATCH of an album.
type AlbumPatch struct {
	Favorite                                      *bool
	Title, ReleaseDate, ReleasePrecision, Edition *string
	// Cover sets the explicit cover; the zero id clears it.
	Cover       *id.ID
	ArtistNames *[]string
}

// ArtistPatch is a PATCH of an artist.
type ArtistPatch struct {
	Favorite    *bool
	DisplayName *string
}

// NewAlbum is the request that creates an album.
type NewAlbum struct {
	Title            string
	ReleaseDate      *string
	ReleasePrecision string
	Edition          string
	Cover            id.ID
	ArtistNames      []string
}

// ClampPage is the page window of every list: a limit of 0 or less is the
// default, more than the maximum is the maximum, and a negative offset is 0
// (service.go clampMusicPage).
func ClampPage(limit, offset int) (int, int) {
	if limit <= 0 {
		limit = DefaultPageSize
	}
	if limit > MaxPageSize {
		limit = MaxPageSize
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// ErrReleasePrecision is a track PATCH naming a release precision outside the
// CHECK of music_tracks. It does not wrap ErrInvalid.
//
// BUG(port): legacy stores the trimmed value raw (service.go:908-913), the
// CHECK (migration 000001:988-989) fails and the unmapped error answers 500
// with nothing written. music-svc maps it to the row
// music/track-release-precision-invalid (amendment 438).
var ErrReleasePrecision = errors.New("music: release precision is not unknown, year, month, or day")

// ReleasePrecision normalizes a release precision: empty is unknown, and a
// value outside the four is ErrInvalid (validateMusicReleasePrecision).
func ReleasePrecision(v string) (string, error) {
	v = strings.TrimSpace(strings.ToLower(v))
	switch v {
	case "":
		return "unknown", nil
	case "unknown", "year", "month", "day":
		return v, nil
	}
	return "", fmt.Errorf("%w: release precision must be unknown, year, month, or day", ErrInvalid)
}

// NormalizeName is the key artists of one owner are matched by: trimmed, lower
// case, inner whitespace collapsed.
func NormalizeName(v string) string {
	return strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(v)), " "))
}

// NormalizeCredits drops the credits that are blank and trims the others.
func NormalizeCredits(names []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		if t := strings.TrimSpace(n); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// First is the first credit trimmed, "" for none.
func First(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

// take is the one way a Decide function reads a cell: the caller's facts have
// chosen the state want among the outcomes of the cell (DESIGN 5.1), and take
// checks the choice.
//
//   - want is an outcome: the event is taken.
//   - the cell refuses and want is not an outcome: the cell's refusal.
//   - the cell takes the event and leaves the state as it is and want is not an
//     outcome: the event is ignored, (from, nil).
//   - otherwise the caller asked for a state the cell does not take: ErrTarget.
func take[S, E comparable](t *table.Table[S, E], from S, ev E, want S) (S, error) {
	outs, refusal := t.Step(from, ev)
	stays := false
	for _, o := range outs {
		if o.Kind == table.To {
			if o.State == want {
				return want, nil
			}
			stays = stays || o.State == from
		}
	}
	if refusal != nil {
		return from, refusal
	}
	if stays {
		return from, nil
	}
	return from, fmt.Errorf("%w: %s x %v, wanted %v", ErrTarget, fmt.Sprint(from), ev, want)
}

// DeriveID is the identifier an effect gives a row it makes, from the effect
// and a label: the same effect and label always give the same id, so a retry of
// a commit never makes a second playlist or entry. It is the first 128 bits of
// the SHA-256 of the two, set to the version 5 layout.
func DeriveID(effect id.ID, label string) id.ID {
	sum := sha256.Sum256([]byte(effect.String() + "/" + label))
	b := sum[:16]
	b[6] = b[6]&0x0f | 0x50
	b[8] = b[8]&0x3f | 0x80
	v, _ := id.Parse(hex.EncodeToString(b)) // 32 hex digits always parse
	return v
}
