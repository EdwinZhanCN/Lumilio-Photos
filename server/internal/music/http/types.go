package http

import (
	"time"

	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/dto"
)

// ---- inputs and outputs, the old ones (legacy: api/music/music.go:18-230) ----

// Page is the paging of a music list. A value out of range is the
// about:blank 400, as it always was.
type Page struct {
	Limit  int `query:"limit" default:"50" minimum:"1" maximum:"200" doc:"Maximum number of results"`
	Offset int `query:"offset" default:"0" minimum:"0" doc:"Number of results to skip"`
}

// ListTracksInput filters and pages the tracks.
type ListTracksInput struct {
	Query     string `query:"query" doc:"Search title, artist, album, or filename"`
	Sort      string `query:"sort" doc:"Sort by title, artist, album, or track"`
	LikedOnly bool   `query:"liked_only" doc:"Only liked tracks"`
	ArtistID  string `query:"artist_id" doc:"Filter by artist identity"`
	Page
}

// ListAlbumsInput filters and pages the albums.
type ListAlbumsInput struct {
	Query         string `query:"query" doc:"Search album title"`
	FavoritesOnly bool   `query:"favorites_only" doc:"Only favorite albums"`
	Page
}

// ListArtistsInput filters and pages the artists.
type ListArtistsInput struct {
	FavoritesOnly bool   `query:"favorites_only" doc:"Only favorite artists"`
	Query         string `query:"query" doc:"Search artist name"`
	Page
}

// ListPlaylistsInput pages the playlists.
type ListPlaylistsInput struct {
	Page
}

// TrackInput names a track.
type TrackInput struct {
	ID string `path:"id" format:"uuid" doc:"Track UUID"`
}

// UpdateTrackInput is a change to a track.
type UpdateTrackInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicTrackPatchRequestDTO
}

// SetTrackDesignationInput changes a track's designation.
type SetTrackDesignationInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicDesignationRequestDTO
}

// AssignTrackAlbumInput assigns or clears a track's album.
type AssignTrackAlbumInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicAlbumAssignmentRequestDTO
}

// UpdateLyricsInput stores a track's lyrics.
type UpdateLyricsInput struct {
	ID   string `path:"id" format:"uuid" doc:"Track UUID"`
	Body MusicLyricsDTO
}

// AlbumInput names an album.
type AlbumInput struct {
	ID string `path:"id" format:"uuid" doc:"Album UUID"`
}

// CreateAlbumInput is a new album.
type CreateAlbumInput struct {
	Body MusicAlbumCreateRequestDTO
}

// UpdateAlbumInput is a change to an album.
type UpdateAlbumInput struct {
	ID   string `path:"id" format:"uuid" doc:"Album UUID"`
	Body MusicAlbumPatchRequestDTO
}

// ArtistInput names an artist.
type ArtistInput struct {
	ID string `path:"id" format:"uuid" doc:"Artist UUID"`
}

// UpdateArtistInput is a change to an artist.
type UpdateArtistInput struct {
	ID   string `path:"id" format:"uuid" doc:"Artist UUID"`
	Body MusicArtistPatchRequestDTO
}

// PlaylistInput names a playlist.
type PlaylistInput struct {
	ID string `path:"id" format:"uuid" doc:"Playlist UUID"`
}

// CreatePlaylistInput is a new playlist.
type CreatePlaylistInput struct {
	Body MusicPlaylistCreateRequestDTO
}

// UpdatePlaylistInput is a change to a playlist.
type UpdatePlaylistInput struct {
	ID   string `path:"id" format:"uuid" doc:"Playlist UUID"`
	Body MusicPlaylistPatchRequestDTO
}

// AddPlaylistEntryInput appends an entry.
type AddPlaylistEntryInput struct {
	ID   string `path:"id" format:"uuid" doc:"Playlist UUID"`
	Body MusicPlaylistEntryCreateRequestDTO
}

// RemovePlaylistEntryInput names the entry to remove.
type RemovePlaylistEntryInput struct {
	ID       string `path:"id" format:"uuid" doc:"Playlist UUID"`
	EntryID  string `path:"entryId" doc:"Entry UUID"`
	Revision int64  `query:"revision" doc:"Expected playlist revision"`
}

// ReorderPlaylistInput is the complete new order.
type ReorderPlaylistInput struct {
	ID   string `path:"id" format:"uuid" doc:"Playlist UUID"`
	Body MusicPlaylistReorderRequestDTO
}

// CreatePlaybackSessionInput is the source to snapshot.
type CreatePlaybackSessionInput struct {
	Body MusicPlaybackSourceRequestDTO
}

// PlaybackSessionInput names a playback session.
type PlaybackSessionInput struct {
	ID string `path:"id" format:"uuid" doc:"Session UUID"`
}

// ListPlaybackEntriesInput pages a playback session.
type ListPlaybackEntriesInput struct {
	ID string `path:"id" format:"uuid" doc:"Session UUID"`
	Page
}

// TrackOutput is one track.
type TrackOutput struct {
	Body dto.MusicTrackDTO
}

// TrackPageOutput is one page of tracks.
type TrackPageOutput struct {
	Body MusicTrackPageDTO
}

// LyricsOutput is a track's lyrics.
type LyricsOutput struct {
	Body MusicLyricsDTO
}

// AlbumOutput is one album.
type AlbumOutput struct {
	Body MusicAlbumDTO
}

// AlbumPageOutput is one page of albums.
type AlbumPageOutput struct {
	Body MusicAlbumPageDTO
}

// ArtistOutput is one artist.
type ArtistOutput struct {
	Body MusicArtistDTO
}

// ArtistPageOutput is one page of artists.
type ArtistPageOutput struct {
	Body MusicArtistPageDTO
}

// PlaylistOutput is one playlist.
type PlaylistOutput struct {
	Body MusicPlaylistDTO
}

// PlaylistPageOutput is one page of playlists.
type PlaylistPageOutput struct {
	Body MusicPlaylistPageDTO
}

// PlaylistEntriesOutput is a playlist's ordered entries.
type PlaylistEntriesOutput struct {
	Body MusicPlaylistEntriesResponseDTO
}

// PlaylistEntryOutput is one playlist entry.
type PlaylistEntryOutput struct {
	Body MusicPlaylistEntryDTO
}

// PlaybackSessionOutput is a playback session.
type PlaybackSessionOutput struct {
	Body MusicPlaybackSessionDTO
}

// PlaybackPageOutput is one page of a playback session.
type PlaybackPageOutput struct {
	Body MusicPlaybackPageDTO
}

// ---- the DTOs, field for field and tag for tag the old server's (legacy:
// api/music/types.go:7-224); MusicCreditDTO, MusicOverrideDTO and
// MusicTrackDTO are shared with agent-svc and declared in httpapi/dto ----

// MusicTrackPageDTO is one page of tracks.
type MusicTrackPageDTO struct {
	Items  httpapi.List[dto.MusicTrackDTO] `json:"items"`
	Total  int64                           `json:"total"`
	Offset int                             `json:"offset"`
	Limit  int                             `json:"limit"`
}

// MusicTrackPatchRequestDTO changes a track; an absent field keeps its value.
type MusicTrackPatchRequestDTO struct {
	Title            *string   `json:"title,omitempty"`
	AlbumTitle       *string   `json:"album_title,omitempty"`
	ArtistName       *string   `json:"artist_name,omitempty"`
	AlbumArtistName  *string   `json:"album_artist_name,omitempty"`
	Genre            *string   `json:"genre,omitempty"`
	ReleaseDate      *string   `json:"release_date,omitempty"`
	ReleasePrecision *string   `json:"release_precision,omitempty"`
	Edition          *string   `json:"edition,omitempty"`
	DiscNumber       *int64    `json:"disc_number,omitempty"`
	DiscTotal        *int64    `json:"disc_total,omitempty"`
	TrackNumber      *int64    `json:"track_number,omitempty"`
	TrackTotal       *int64    `json:"track_total,omitempty"`
	Compilation      *bool     `json:"compilation,omitempty"`
	Designation      *string   `json:"designation,omitempty"`
	AlbumID          *string   `json:"album_id,omitempty" doc:"Album UUID; an empty string clears the album"`
	ArtistNames      *[]string `json:"artist_names,omitempty"`
	AlbumArtistNames *[]string `json:"album_artist_names,omitempty"`
	Revision         int64     `json:"revision" required:"false"`
}

// MusicDesignationRequestDTO sets a track's designation.
type MusicDesignationRequestDTO struct {
	Designation string `json:"designation" enum:"music,other"`
	Revision    int64  `json:"revision" required:"false"`
}

// MusicAlbumDTO is an album with its credits and, read alone, its tracks.
type MusicAlbumDTO struct {
	Favorite          bool                             `json:"favorite"`
	AlbumID           string                           `json:"album_id" format:"uuid"`
	OwnerID           int32                            `json:"owner_id"`
	Title             string                           `json:"title"`
	ReleaseDate       *string                          `json:"release_date,omitempty"`
	ReleasePrecision  string                           `json:"release_precision" enum:"unknown,year,month,day"`
	Edition           string                           `json:"edition"`
	ReleaseIdentifier string                           `json:"release_identifier"`
	CoverAssetID      *string                          `json:"cover_asset_id,omitempty" format:"uuid"`
	Revision          int64                            `json:"revision"`
	TrackCount        int64                            `json:"track_count"`
	Artists           httpapi.List[dto.MusicCreditDTO] `json:"artists,omitempty"`
	Tracks            httpapi.List[dto.MusicTrackDTO]  `json:"tracks,omitempty"`
}

// MusicAlbumPageDTO is one page of albums.
type MusicAlbumPageDTO struct {
	Items  httpapi.List[MusicAlbumDTO] `json:"items"`
	Total  int64                       `json:"total"`
	Offset int                         `json:"offset"`
	Limit  int                         `json:"limit"`
}

// MusicAlbumCreateRequestDTO is a new album.
type MusicAlbumCreateRequestDTO struct {
	Title            string   `json:"title" minLength:"1"`
	ReleaseDate      *string  `json:"release_date,omitempty"`
	ReleasePrecision string   `json:"release_precision,omitempty"`
	Edition          string   `json:"edition,omitempty"`
	CoverAssetID     *string  `json:"cover_asset_id,omitempty" doc:"Cover asset UUID; an empty string sets none"`
	ArtistNames      []string `json:"artist_names,omitempty"`
}

// MusicAlbumPatchRequestDTO changes an album; an absent field keeps its value.
type MusicAlbumPatchRequestDTO struct {
	Favorite         *bool     `json:"favorite,omitempty"`
	Title            *string   `json:"title,omitempty"`
	ReleaseDate      *string   `json:"release_date,omitempty"`
	ReleasePrecision *string   `json:"release_precision,omitempty"`
	Edition          *string   `json:"edition,omitempty"`
	CoverAssetID     *string   `json:"cover_asset_id,omitempty" doc:"Cover asset UUID; an empty string clears the cover"`
	ArtistNames      *[]string `json:"artist_names,omitempty"`
	Revision         int64     `json:"revision" required:"false"`
}

// MusicAlbumAssignmentRequestDTO assigns or clears a track's album.
type MusicAlbumAssignmentRequestDTO struct {
	AlbumID  *string `json:"album_id,omitempty" doc:"Album UUID; absent or an empty string clears the album"`
	Revision int64   `json:"revision" required:"false"`
}

// MusicArtistDTO is an artist with its counts.
type MusicArtistDTO struct {
	Favorite    bool   `json:"favorite"`
	ArtistID    string `json:"artist_id" format:"uuid"`
	OwnerID     int32  `json:"owner_id"`
	DisplayName string `json:"display_name"`
	Revision    int64  `json:"revision"`
	TrackCount  int64  `json:"track_count"`
	AlbumCount  int64  `json:"album_count"`
}

// MusicArtistPageDTO is one page of artists.
type MusicArtistPageDTO struct {
	Items  httpapi.List[MusicArtistDTO] `json:"items"`
	Total  int64                        `json:"total"`
	Offset int                          `json:"offset"`
	Limit  int                          `json:"limit"`
}

// MusicArtistPatchRequestDTO changes an artist.
type MusicArtistPatchRequestDTO struct {
	Favorite    *bool   `json:"favorite,omitempty"`
	DisplayName *string `json:"display_name,omitempty" minLength:"1"`
	Revision    int64   `json:"revision" required:"false"`
}

// MusicPlaylistDTO is a playlist with its entry count and derived cover.
type MusicPlaylistDTO struct {
	CoverAssetID string `json:"cover_asset_id,omitempty"`
	PlaylistID   string `json:"playlist_id" format:"uuid"`
	OwnerID      int32  `json:"owner_id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	Revision     int64  `json:"revision"`
	EntryCount   int64  `json:"entry_count"`
	// DurationSeconds is how long the tracks that are there to play last,
	// absent while one of them has no duration recorded.
	DurationSeconds *float64 `json:"duration_seconds,omitempty" example:"5400.5"`
	// UpdatedAt is when the title, the description or the entries last changed.
	UpdatedAt time.Time `json:"updated_at"`
}

// MusicPlaylistPageDTO is one page of playlists.
type MusicPlaylistPageDTO struct {
	Items  httpapi.List[MusicPlaylistDTO] `json:"items"`
	Total  int64                          `json:"total"`
	Offset int                            `json:"offset"`
	Limit  int                            `json:"limit"`
}

// MusicPlaylistCreateRequestDTO is a new playlist.
type MusicPlaylistCreateRequestDTO struct {
	Title       string `json:"title" minLength:"1"`
	Description string `json:"description,omitempty"`
}

// MusicPlaylistPatchRequestDTO changes a playlist.
type MusicPlaylistPatchRequestDTO struct {
	Title       string `json:"title" minLength:"1"`
	Description string `json:"description,omitempty"`
	Revision    int64  `json:"revision" required:"false"`
}

// MusicPlaylistEntryDTO is one place of a playlist.
type MusicPlaylistEntryDTO struct {
	EntryID        string             `json:"entry_id" format:"uuid"`
	PlaylistID     string             `json:"playlist_id" format:"uuid"`
	TrackID        *string            `json:"track_id,omitempty" format:"uuid"`
	SavedTitle     string             `json:"saved_title"`
	Position       int64              `json:"position"`
	IdempotencyKey *string            `json:"idempotency_key,omitempty"`
	Available      bool               `json:"available"`
	Track          *dto.MusicTrackDTO `json:"track,omitempty"`
}

// MusicPlaylistEntriesResponseDTO is a playlist's entries in order, with the
// playlist's revision.
type MusicPlaylistEntriesResponseDTO struct {
	Items    httpapi.List[MusicPlaylistEntryDTO] `json:"items"`
	Revision int64                               `json:"revision"`
}

// MusicPlaylistEntryCreateRequestDTO appends a track.
type MusicPlaylistEntryCreateRequestDTO struct {
	TrackID        string  `json:"track_id" minLength:"1" format:"uuid"`
	SavedTitle     *string `json:"saved_title,omitempty"`
	IdempotencyKey *string `json:"idempotency_key,omitempty"`
	Revision       int64   `json:"revision" required:"false"`
}

// MusicPlaylistEntryPositionDTO places one entry in a reorder.
type MusicPlaylistEntryPositionDTO struct {
	EntryID  string `json:"entry_id" minLength:"1" format:"uuid"`
	Position int64  `json:"position" required:"false"`
}

// MusicPlaylistReorderRequestDTO is the complete new order.
type MusicPlaylistReorderRequestDTO struct {
	Revision int64                           `json:"revision" required:"false"`
	Entries  []MusicPlaylistEntryPositionDTO `json:"entries"`
}

// MusicPlaybackSourceRequestDTO names the source a playback session
// snapshots. Sort and ArtistID are checked by the operation only when they
// are not empty, as the binding rules did; ID, an album or playlist UUID, is
// checked by the music service.
type MusicPlaybackSourceRequestDTO struct {
	Sort      string `json:"sort,omitempty"`
	ArtistID  string `json:"artist_id,omitempty"`
	Kind      string `json:"kind" enum:"query,album,playlist,liked"`
	ID        string `json:"id,omitempty"`
	Query     string `json:"query,omitempty"`
	LikedOnly bool   `json:"liked_only,omitempty"`
}

// MusicPlaybackSessionDTO is a created playback session.
type MusicPlaybackSessionDTO struct {
	SessionID      string    `json:"session_id" format:"uuid"`
	OwnerID        int32     `json:"owner_id"`
	SourceKind     string    `json:"source_kind"`
	SourceID       string    `json:"source_id,omitempty"`
	SourceRevision int64     `json:"source_revision"`
	Status         string    `json:"status"`
	ExpiresAt      time.Time `json:"expires_at"`
	TotalEntries   int64     `json:"total_entries"`
}

// MusicPlaybackEntryDTO is one snapshotted place of a session with its track
// as it is now.
type MusicPlaybackEntryDTO struct {
	EntryID       string   `json:"entry_id" format:"uuid"`
	Sequence      int64    `json:"sequence"`
	TrackID       *string  `json:"track_id,omitempty" format:"uuid"`
	SourceEntryID *string  `json:"source_entry_id,omitempty" format:"uuid"`
	SavedTitle    string   `json:"saved_title"`
	Available     bool     `json:"available"`
	TrackTitle    string   `json:"track_title,omitempty"`
	TrackArtist   string   `json:"track_artist,omitempty"`
	TrackAlbum    string   `json:"track_album,omitempty"`
	MimeType      string   `json:"mime_type,omitempty"`
	Duration      *float64 `json:"duration,omitempty"`
}

// MusicPlaybackPageDTO is one page of a playback session.
type MusicPlaybackPageDTO struct {
	Items  httpapi.List[MusicPlaybackEntryDTO] `json:"items"`
	Total  int64                               `json:"total"`
	Offset int                                 `json:"offset"`
	Limit  int                                 `json:"limit"`
}

// MusicLyricsDTO is both the stored lyrics and a change to them; either field
// may be absent from a change.
type MusicLyricsDTO struct {
	Content  string `json:"content" maxLength:"65536" required:"false"`
	Revision int64  `json:"revision" minimum:"0" required:"false"`
}
