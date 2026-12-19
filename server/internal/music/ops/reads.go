package ops

import (
	"log/slog"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/store"
)

// ReadsConfig is what NewReads needs.
type ReadsConfig struct {
	Catalog ReadCatalog
	// Clock is the instant a playback session's expiry is judged at.
	Clock clock.Clock
	Log   *slog.Logger
}

// Reads is the unit's read operations: every read is on the request's own
// reader, in the library of the signed-in user. It holds no writer (DESIGN
// 9.3, amendment 468).
type Reads struct {
	cfg ReadsConfig
	log *slog.Logger
}

// NewReads returns the read operations.
func NewReads(cfg ReadsConfig) *Reads {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Reads{cfg: cfg, log: log}
}

// libraryOf is the scope every music read and write is in: the signed-in
// user's own library, an administrator's too. The old operations took the
// owner from the principal and from nothing else (legacy: api/music/music.go:723-730,
// "no operation takes an owner from the request"), so an administrator's
// Everyone scope is never one of them.
func libraryOf(user owner.UserID) owner.Scope { return owner.Of(user) }

// Tracks is GET /music/tracks.
func (s *Reads) Tracks(r *catalog.Reader, dl wait.Deadline, user owner.UserID, q store.TrackQuery) (music.Page[music.Track], error) {
	return s.cfg.Catalog.Tracks(r, dl, libraryOf(user), q)
}

// Track is GET /music/tracks/{id}.
func (s *Reads) Track(r *catalog.Reader, dl wait.Deadline, user owner.UserID, track id.ID) (music.Track, error) {
	return s.cfg.Catalog.Track(r, dl, libraryOf(user), track)
}

// Lyrics is GET /music/tracks/{id}/lyrics.
func (s *Reads) Lyrics(r *catalog.Reader, dl wait.Deadline, user owner.UserID, track id.ID) (music.Lyrics, error) {
	return s.cfg.Catalog.Lyrics(r, dl, libraryOf(user), track)
}

// Albums is GET /music/albums: each album without an explicit cover shows the
// one derived from its tracks' thumbnails, in the page's one snapshot (legacy:
// service.go:1169-1196; amendment 542).
func (s *Reads) Albums(r *catalog.Reader, dl wait.Deadline, user owner.UserID, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Album], error) {
	return s.cfg.Catalog.Albums(r, dl, libraryOf(user), query, favoritesOnly, limit, offset)
}

// Album is GET /music/albums/{id}, with its derived cover when it has no
// explicit one (legacy: service.go:1198-1225).
func (s *Reads) Album(r *catalog.Reader, dl wait.Deadline, user owner.UserID, album id.ID) (music.Album, error) {
	return s.cfg.Catalog.Album(r, dl, libraryOf(user), album)
}

// Artists is GET /music/artists.
func (s *Reads) Artists(r *catalog.Reader, dl wait.Deadline, user owner.UserID, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Artist], error) {
	return s.cfg.Catalog.Artists(r, dl, libraryOf(user), query, favoritesOnly, limit, offset)
}

// Artist is GET /music/artists/{id}.
func (s *Reads) Artist(r *catalog.Reader, dl wait.Deadline, user owner.UserID, artist id.ID) (music.Artist, error) {
	return s.cfg.Catalog.Artist(r, dl, libraryOf(user), artist)
}

// Playlists is GET /music/playlists, each with its derived cover.
func (s *Reads) Playlists(r *catalog.Reader, dl wait.Deadline, user owner.UserID, limit, offset int) (music.Page[Playlist], error) {
	return s.cfg.Catalog.Playlists(r, dl, libraryOf(user), limit, offset)
}

// Playlist is GET /music/playlists/{id}, with its derived cover.
func (s *Reads) Playlist(r *catalog.Reader, dl wait.Deadline, user owner.UserID, playlist id.ID) (Playlist, error) {
	return s.cfg.Catalog.Playlist(r, dl, libraryOf(user), playlist)
}

// PlaylistEntries is GET /music/playlists/{id}/entries: the playlist is read
// for its revision, then its entries, as two reads (legacy: music.go:540-560,
// GetPlaylist then ListPlaylistEntries).
func (s *Reads) PlaylistEntries(r *catalog.Reader, dl wait.Deadline, user owner.UserID, playlist id.ID) (int64, []music.PlaylistEntry, error) {
	sc := libraryOf(user)
	p, err := s.cfg.Catalog.Playlist(r, dl, sc, playlist)
	if err != nil {
		return 0, nil, err
	}
	entries, err := s.cfg.Catalog.PlaylistEntries(r, dl, sc, playlist)
	if err != nil {
		return 0, nil, err
	}
	return p.Revision, entries, nil
}

// PlaybackEntries is GET /music/playback-sessions/{id}/entries (event
// ListEntries), judged at the clock's instant.
func (s *Reads) PlaybackEntries(r *catalog.Reader, dl wait.Deadline, user owner.UserID, session id.ID, limit, offset int) (music.Page[music.PlaybackEntry], error) {
	return s.cfg.Catalog.PlaybackEntries(r, dl, libraryOf(user), session, limit, offset, s.cfg.Clock.Now())
}
