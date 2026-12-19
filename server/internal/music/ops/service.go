// Package ops is the operations of the music unit: the library's tracks,
// albums, artists, playlists and playback sessions of the signed-in user
// (legacy: server/internal/music/service.go, server/internal/api/music). Every
// transaction body and every read is a function of music/store or
// music/compose, and every decision of internal/music; this package decides on
// which side each runs (the request's reader or the foreground writer) and in
// which scope.
package ops

import (
	"log/slog"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/music"
)

// Config is what New needs.
type Config struct {
	Catalog Catalog
	// Reader is the generation's own reader, used by the write operations'
	// re-read of the album or playlist a write answers with: a Write route
	// carries no request reader.
	Reader *catalog.Reader
	Log    *slog.Logger
}

// Service is the write side of the unit. Each method runs its one transaction
// of music/store on the foreground writer; the store decides, in the
// transaction, every refusal of the old service in its order.
type Service struct {
	cfg Config
	log *slog.Logger
}

// New returns the service.
func New(cfg Config) *Service {
	log := cfg.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Service{cfg: cfg, log: log}
}

// UpdateTrack is PATCH /music/tracks/{id} (events patch-track,
// set-designation-music and set-designation-other).
func (s *Service) UpdateTrack(dl wait.Deadline, user owner.UserID, track id.ID, p music.TrackPatch, revision int64) (music.Track, error) {
	return s.cfg.Catalog.UpdateTrack(dl, libraryOf(user), track, p, revision)
}

// SetDesignation is PUT /music/tracks/{id}/designation.
func (s *Service) SetDesignation(dl wait.Deadline, user owner.UserID, track id.ID, designation string, revision int64) (music.Track, error) {
	return s.cfg.Catalog.SetDesignation(dl, libraryOf(user), track, designation, revision)
}

// AssignAlbum is PUT /music/tracks/{id}/album; the zero id clears the album.
func (s *Service) AssignAlbum(dl wait.Deadline, user owner.UserID, track, album id.ID, revision int64) error {
	return s.cfg.Catalog.AssignAlbum(dl, libraryOf(user), track, album, revision)
}

// ResetOverrides is POST /music/tracks/{id}/reset-overrides (event
// reset-overrides).
func (s *Service) ResetOverrides(dl wait.Deadline, user owner.UserID, track id.ID) (music.Track, error) {
	return s.cfg.Catalog.ResetOverrides(dl, libraryOf(user), track)
}

// SetLyrics is PUT /music/tracks/{id}/lyrics.
func (s *Service) SetLyrics(dl wait.Deadline, user owner.UserID, track id.ID, content string, revision int64) (music.Lyrics, error) {
	return s.cfg.Catalog.SetLyrics(dl, libraryOf(user), track, content, revision)
}

// CreateAlbum is POST /music/albums. After the committed write the album is
// read again, with its derived cover, as the old service answered it; an album
// gone by then is music.ErrNotFound (legacy: service.go:1273, GetAlbum;
// amendment 542).
func (s *Service) CreateAlbum(dl wait.Deadline, user owner.UserID, n music.NewAlbum) (music.Album, error) {
	sc := libraryOf(user)
	al, err := s.cfg.Catalog.CreateAlbum(dl, sc, n)
	if err != nil {
		return music.Album{}, err
	}
	return s.cfg.Catalog.Album(s.cfg.Reader, dl, sc, al.ID)
}

// UpdateAlbum is PATCH /music/albums/{id}, answered by the album read again
// after the committed write (legacy: service.go:1345, GetAlbum).
func (s *Service) UpdateAlbum(dl wait.Deadline, user owner.UserID, album id.ID, p music.AlbumPatch, revision int64) (music.Album, error) {
	sc := libraryOf(user)
	if _, err := s.cfg.Catalog.UpdateAlbum(dl, sc, album, p, revision); err != nil {
		return music.Album{}, err
	}
	return s.cfg.Catalog.Album(s.cfg.Reader, dl, sc, album)
}

// UpdateArtist is PATCH /music/artists/{id}.
func (s *Service) UpdateArtist(dl wait.Deadline, user owner.UserID, artist id.ID, p music.ArtistPatch, revision int64) (music.Artist, error) {
	return s.cfg.Catalog.UpdateArtist(dl, libraryOf(user), artist, p, revision)
}

// CreatePlaylist is POST /music/playlists, answered by the playlist read
// again after the committed write, with its derived cover; a playlist gone by
// then is music.ErrNotFound (legacy: service.go:1503, GetPlaylist).
func (s *Service) CreatePlaylist(dl wait.Deadline, user owner.UserID, title, description string) (Playlist, error) {
	sc := libraryOf(user)
	p, err := s.cfg.Catalog.CreatePlaylist(dl, sc, title, description)
	if err != nil {
		return Playlist{}, err
	}
	return s.cfg.Catalog.Playlist(s.cfg.Reader, dl, sc, p.ID)
}

// UpdatePlaylist is PATCH /music/playlists/{id}, answered by the playlist read
// again after the committed write (legacy: service.go:1531, GetPlaylist).
func (s *Service) UpdatePlaylist(dl wait.Deadline, user owner.UserID, playlist id.ID, title, description string, revision int64) (Playlist, error) {
	sc := libraryOf(user)
	if _, err := s.cfg.Catalog.UpdatePlaylist(dl, sc, playlist, title, description, revision); err != nil {
		return Playlist{}, err
	}
	return s.cfg.Catalog.Playlist(s.cfg.Reader, dl, sc, playlist)
}

// DeletePlaylist is DELETE /music/playlists/{id}.
func (s *Service) DeletePlaylist(dl wait.Deadline, user owner.UserID, playlist id.ID) error {
	return s.cfg.Catalog.DeletePlaylist(dl, libraryOf(user), playlist)
}

// AddEntry is POST /music/playlists/{id}/entries.
func (s *Service) AddEntry(dl wait.Deadline, user owner.UserID, playlist, track id.ID, key string, savedTitle *string, revision int64) (music.PlaylistEntry, error) {
	return s.cfg.Catalog.AddEntry(dl, libraryOf(user), playlist, track, key, savedTitle, revision)
}

// RemoveEntry is DELETE /music/playlists/{id}/entries/{entryId}.
func (s *Service) RemoveEntry(dl wait.Deadline, user owner.UserID, playlist id.ID, entry string, revision int64) error {
	return s.cfg.Catalog.RemoveEntry(dl, libraryOf(user), playlist, entry, revision)
}

// Reorder is PUT /music/playlists/{id}/entries/reorder.
func (s *Service) Reorder(dl wait.Deadline, user owner.UserID, playlist id.ID, positions []music.EntryPosition, revision int64) error {
	return s.cfg.Catalog.Reorder(dl, libraryOf(user), playlist, positions, revision)
}

// CreateSession is POST /music/playback-sessions: the store steps the new
// session from (none) by the cell CreateAnother (amendment 537); this package
// adds no step of its own.
func (s *Service) CreateSession(dl wait.Deadline, user owner.UserID, src music.PlaybackSource) (music.PlaybackSession, error) {
	return s.cfg.Catalog.CreateSession(dl, libraryOf(user), src)
}

// ExpireSession is DELETE /music/playback-sessions/{id} (event ExpireRequest).
func (s *Service) ExpireSession(dl wait.Deadline, user owner.UserID, session id.ID) error {
	return s.cfg.Catalog.ExpireSession(dl, libraryOf(user), session)
}
