package ops

import (
	"errors"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/music"
	musiccompose "lumilio.dev/server/internal/music/compose"
	"lumilio.dev/server/internal/music/store"
)

// Playlist is a playlist with the cover the old reads derived for it, as
// music/compose reads it (amendment 542).
type Playlist = musiccompose.Playlist

// ReadCatalog is what the operations ask of the catalog on a read: one method
// for each read of music/store or music/compose (the albums and playlists with
// their covers, amendment 542), each on the reader it is given and in one
// snapshot of it. A test gives the operations a fake.
type ReadCatalog interface {
	Tracks(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.TrackQuery) (music.Page[music.Track], error)
	Track(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, track id.ID) (music.Track, error)
	Lyrics(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, track id.ID) (music.Lyrics, error)
	Albums(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Album], error)
	Album(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, album id.ID) (music.Album, error)
	Artists(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Artist], error)
	Artist(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, artist id.ID) (music.Artist, error)
	Playlists(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) (music.Page[Playlist], error)
	Playlist(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, playlist id.ID) (Playlist, error)
	PlaylistEntries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, playlist id.ID) ([]music.PlaylistEntry, error)
	PlaybackEntries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, session id.ID, limit, offset int, now time.Time) (music.Page[music.PlaybackEntry], error)
}

// Catalog is ReadCatalog and the writes of music/store, each on the foreground
// lane under its budget (DESIGN 6.1).
type Catalog interface {
	ReadCatalog
	UpdateTrack(dl wait.Deadline, sc owner.Scope, track id.ID, p music.TrackPatch, revision int64) (music.Track, error)
	SetDesignation(dl wait.Deadline, sc owner.Scope, track id.ID, designation string, revision int64) (music.Track, error)
	AssignAlbum(dl wait.Deadline, sc owner.Scope, track, album id.ID, revision int64) error
	ResetOverrides(dl wait.Deadline, sc owner.Scope, track id.ID) (music.Track, error)
	SetLyrics(dl wait.Deadline, sc owner.Scope, track id.ID, content string, revision int64) (music.Lyrics, error)
	CreateAlbum(dl wait.Deadline, sc owner.Scope, n music.NewAlbum) (music.Album, error)
	UpdateAlbum(dl wait.Deadline, sc owner.Scope, album id.ID, p music.AlbumPatch, revision int64) (music.Album, error)
	UpdateArtist(dl wait.Deadline, sc owner.Scope, artist id.ID, p music.ArtistPatch, revision int64) (music.Artist, error)
	CreatePlaylist(dl wait.Deadline, sc owner.Scope, title, description string) (music.Playlist, error)
	UpdatePlaylist(dl wait.Deadline, sc owner.Scope, playlist id.ID, title, description string, revision int64) (music.Playlist, error)
	DeletePlaylist(dl wait.Deadline, sc owner.Scope, playlist id.ID) error
	AddEntry(dl wait.Deadline, sc owner.Scope, playlist, track id.ID, key string, savedTitle *string, revision int64) (music.PlaylistEntry, error)
	RemoveEntry(dl wait.Deadline, sc owner.Scope, playlist id.ID, entry string, revision int64) error
	Reorder(dl wait.Deadline, sc owner.Scope, playlist id.ID, positions []music.EntryPosition, revision int64) error
	CreateSession(dl wait.Deadline, sc owner.Scope, src music.PlaybackSource) (music.PlaybackSession, error)
	ExpireSession(dl wait.Deadline, sc owner.Scope, session id.ID) error
}

// errNoReader refuses a read that was given no reader: the wiring's own is
// never a silent substitute for the request's (DESIGN 9.3).
var errNoReader = errors.New("music: read without a reader")

var (
	tracks    = store.Tracks{}
	albums    = store.Albums{}
	artists   = store.Artists{}
	playlists = store.Playlists{}
	sessions  = store.PlaybackSessions{}

	composedAlbums    = musiccompose.Albums{}
	composedPlaylists = musiccompose.Playlists{}
)

func read[T any](r *catalog.Reader, dl wait.Deadline, x db.Read[T]) (T, error) {
	if r == nil {
		var zero T
		return zero, errNoReader
	}
	return catalog.View(r, dl.Within(wait.ReadSnapshot), x)
}

// NewReadCatalog is the ReadCatalog of a read value: it holds nothing and has
// no writer (DESIGN 9.3, amendment 468).
func NewReadCatalog() ReadCatalog { return liveReads{} }

// NewCatalog is the Catalog over the generation's foreground writer.
func NewCatalog(foreground *catalog.Writer) Catalog { return liveCatalog{fg: foreground} }

type liveReads struct{}

func (liveReads) Tracks(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, q store.TrackQuery) (music.Page[music.Track], error) {
	return read(r, dl, tracks.List(sc, q))
}

func (liveReads) Track(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, track id.ID) (music.Track, error) {
	return read(r, dl, tracks.Get(sc, track))
}

func (liveReads) Lyrics(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, track id.ID) (music.Lyrics, error) {
	return read(r, dl, tracks.Lyrics(sc, track))
}

func (liveReads) Albums(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Album], error) {
	return read(r, dl, composedAlbums.List(sc, query, favoritesOnly, limit, offset))
}

func (liveReads) Album(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, album id.ID) (music.Album, error) {
	return read(r, dl, composedAlbums.Get(sc, album))
}

func (liveReads) Artists(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Artist], error) {
	return read(r, dl, artists.List(sc, query, favoritesOnly, limit, offset))
}

func (liveReads) Artist(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, artist id.ID) (music.Artist, error) {
	return read(r, dl, artists.Get(sc, artist))
}

func (liveReads) Playlists(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, limit, offset int) (music.Page[Playlist], error) {
	return read(r, dl, composedPlaylists.List(sc, limit, offset))
}

func (liveReads) Playlist(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, playlist id.ID) (Playlist, error) {
	return read(r, dl, composedPlaylists.Get(sc, playlist))
}

func (liveReads) PlaylistEntries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, playlist id.ID) ([]music.PlaylistEntry, error) {
	return read(r, dl, playlists.Entries(sc, playlist))
}

func (liveReads) PlaybackEntries(r *catalog.Reader, dl wait.Deadline, sc owner.Scope, session id.ID, limit, offset int, now time.Time) (music.Page[music.PlaybackEntry], error) {
	return read(r, dl, sessions.Entries(sc, session, limit, offset, now))
}

type liveCatalog struct {
	liveReads
	fg *catalog.Writer
}

func write[T any](w *catalog.Writer, dl wait.Deadline, x db.Write[T]) (T, error) {
	return catalog.Transact(w, dl.Within(wait.WriteForeground), x)
}

func (c liveCatalog) UpdateTrack(dl wait.Deadline, sc owner.Scope, track id.ID, p music.TrackPatch, revision int64) (music.Track, error) {
	return write(c.fg, dl, tracks.Update(sc, track, p, revision))
}

func (c liveCatalog) SetDesignation(dl wait.Deadline, sc owner.Scope, track id.ID, designation string, revision int64) (music.Track, error) {
	return write(c.fg, dl, tracks.SetDesignation(sc, track, designation, revision))
}

func (c liveCatalog) AssignAlbum(dl wait.Deadline, sc owner.Scope, track, album id.ID, revision int64) error {
	_, err := write(c.fg, dl, tracks.AssignAlbum(sc, track, album, revision))
	return err
}

func (c liveCatalog) ResetOverrides(dl wait.Deadline, sc owner.Scope, track id.ID) (music.Track, error) {
	return write(c.fg, dl, tracks.ResetOverrides(sc, track))
}

func (c liveCatalog) SetLyrics(dl wait.Deadline, sc owner.Scope, track id.ID, content string, revision int64) (music.Lyrics, error) {
	return write(c.fg, dl, tracks.SetLyrics(sc, track, content, revision))
}

func (c liveCatalog) CreateAlbum(dl wait.Deadline, sc owner.Scope, n music.NewAlbum) (music.Album, error) {
	return write(c.fg, dl, albums.Create(sc, n))
}

func (c liveCatalog) UpdateAlbum(dl wait.Deadline, sc owner.Scope, album id.ID, p music.AlbumPatch, revision int64) (music.Album, error) {
	return write(c.fg, dl, albums.Update(sc, album, p, revision))
}

func (c liveCatalog) UpdateArtist(dl wait.Deadline, sc owner.Scope, artist id.ID, p music.ArtistPatch, revision int64) (music.Artist, error) {
	return write(c.fg, dl, artists.Update(sc, artist, p, revision))
}

func (c liveCatalog) CreatePlaylist(dl wait.Deadline, sc owner.Scope, title, description string) (music.Playlist, error) {
	return write(c.fg, dl, playlists.Create(sc, title, description))
}

func (c liveCatalog) UpdatePlaylist(dl wait.Deadline, sc owner.Scope, playlist id.ID, title, description string, revision int64) (music.Playlist, error) {
	return write(c.fg, dl, playlists.Update(sc, playlist, title, description, revision))
}

func (c liveCatalog) DeletePlaylist(dl wait.Deadline, sc owner.Scope, playlist id.ID) error {
	_, err := write(c.fg, dl, playlists.Delete(sc, playlist))
	return err
}

func (c liveCatalog) AddEntry(dl wait.Deadline, sc owner.Scope, playlist, track id.ID, key string, savedTitle *string, revision int64) (music.PlaylistEntry, error) {
	return write(c.fg, dl, playlists.AddEntry(sc, playlist, track, key, savedTitle, revision))
}

func (c liveCatalog) RemoveEntry(dl wait.Deadline, sc owner.Scope, playlist id.ID, entry string, revision int64) error {
	_, err := write(c.fg, dl, playlists.RemoveEntry(sc, playlist, entry, revision))
	return err
}

func (c liveCatalog) Reorder(dl wait.Deadline, sc owner.Scope, playlist id.ID, positions []music.EntryPosition, revision int64) error {
	_, err := write(c.fg, dl, playlists.Reorder(sc, playlist, positions, revision))
	return err
}

func (c liveCatalog) CreateSession(dl wait.Deadline, sc owner.Scope, src music.PlaybackSource) (music.PlaybackSession, error) {
	return write(c.fg, dl, sessions.Create(sc, src))
}

func (c liveCatalog) ExpireSession(dl wait.Deadline, sc owner.Scope, session id.ID) error {
	_, err := write(c.fg, dl, sessions.Expire(sc, session))
	return err
}
