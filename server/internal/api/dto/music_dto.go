package dto

import "time"

// The track responses are shared by the music operations (api/music) and
// the Agent's music ref, a gin handler until B11g.

// MusicCreditDTO is an ordered artist credit attached to a track or album.
type MusicCreditDTO struct {
	ArtistID    string `json:"artist_id" format:"uuid"`
	DisplayName string `json:"display_name"`
	Position    int64  `json:"position"`
	Role        string `json:"role"`
}

type MusicOverrideDTO struct {
	Field   string  `json:"field"`
	Value   *string `json:"value,omitempty"`
	Present bool    `json:"present"`
}

type MusicTrackDTO struct {
	Rating                  *int64             `json:"rating,omitempty"`
	TrackID                 string             `json:"track_id" format:"uuid"`
	OwnerID                 int32              `json:"owner_id"`
	Designation             string             `json:"designation" enums:"music,other" enum:"music,other"`
	AlbumID                 *string            `json:"album_id,omitempty" format:"uuid"`
	Title                   string             `json:"title"`
	AlbumTitle              string             `json:"album_title"`
	ArtistName              string             `json:"artist_name"`
	AlbumArtistName         string             `json:"album_artist_name"`
	Genre                   string             `json:"genre"`
	ReleaseDate             *string            `json:"release_date,omitempty"`
	ReleasePrecision        string             `json:"release_precision" enums:"unknown,year,month,day" enum:"unknown,year,month,day"`
	Edition                 string             `json:"edition"`
	ReleaseIdentifier       string             `json:"release_identifier"`
	DiscNumber              *int64             `json:"disc_number,omitempty"`
	DiscTotal               *int64             `json:"disc_total,omitempty"`
	TrackNumber             *int64             `json:"track_number,omitempty"`
	TrackTotal              *int64             `json:"track_total,omitempty"`
	Compilation             bool               `json:"compilation"`
	ExtractedSourceRevision int64              `json:"extracted_source_revision"`
	Revision                int64              `json:"revision"`
	OriginalFilename        string             `json:"original_filename"`
	MimeType                string             `json:"mime_type"`
	Duration                *float64           `json:"duration,omitempty"`
	TakenAt                 *time.Time         `json:"taken_at,omitempty"`
	LifecycleState          string             `json:"lifecycle_state" enums:"active,missing,trashed" enum:"active,missing,trashed"`
	Liked                   bool               `json:"liked"`
	Artists                 []MusicCreditDTO   `json:"artists,omitempty"`
	Overrides               []MusicOverrideDTO `json:"overrides,omitempty"`
}

// AgentMusicRefDTO hydrates a bounded selection in its immutable ref order.
type AgentMusicRefDTO struct {
	Tracks    []MusicTrackDTO `json:"tracks"`
	Total     int             `json:"total"`
	Truncated bool            `json:"truncated"`
}
