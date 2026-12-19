// Package http is the HTTP edge of the music unit: the twenty-seven operations
// of the signed-in user's music library, playlists and playback sessions,
// registered through huma as the old server registered them (DESIGN 9.1,
// amendment 483; legacy: server/internal/api/music). huma has already checked
// the gates of gates.tsv (User and Initialized), the parameters and the JSON
// bodies against the contract; a handler reads the identifiers the old handler
// read, maps what it is given to the operations of internal/music/ops and the
// answers to the contract's DTOs.
package http

import (
	"errors"
	"fmt"
	nethttp "net/http"
	"strings"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/ops"
	"lumilio.dev/server/internal/music/store"
)

// Reads is what the Read operations ask of the unit: every read is on the
// request's own reader, in the library of the signed-in user. It holds no
// writer (DESIGN 9.3).
type Reads interface {
	Tracks(r *catalog.Reader, dl wait.Deadline, user owner.UserID, q store.TrackQuery) (music.Page[music.Track], error)
	Track(r *catalog.Reader, dl wait.Deadline, user owner.UserID, track id.ID) (music.Track, error)
	Lyrics(r *catalog.Reader, dl wait.Deadline, user owner.UserID, track id.ID) (music.Lyrics, error)
	Albums(r *catalog.Reader, dl wait.Deadline, user owner.UserID, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Album], error)
	Album(r *catalog.Reader, dl wait.Deadline, user owner.UserID, album id.ID) (music.Album, error)
	Artists(r *catalog.Reader, dl wait.Deadline, user owner.UserID, query string, favoritesOnly bool, limit, offset int) (music.Page[music.Artist], error)
	Artist(r *catalog.Reader, dl wait.Deadline, user owner.UserID, artist id.ID) (music.Artist, error)
	Playlists(r *catalog.Reader, dl wait.Deadline, user owner.UserID, limit, offset int) (music.Page[ops.Playlist], error)
	Playlist(r *catalog.Reader, dl wait.Deadline, user owner.UserID, playlist id.ID) (ops.Playlist, error)
	PlaylistEntries(r *catalog.Reader, dl wait.Deadline, user owner.UserID, playlist id.ID) (int64, []music.PlaylistEntry, error)
	PlaybackEntries(r *catalog.Reader, dl wait.Deadline, user owner.UserID, session id.ID, limit, offset int) (music.Page[music.PlaybackEntry], error)
}

// Writes is what the Write operations ask of the unit.
type Writes interface {
	UpdateTrack(dl wait.Deadline, user owner.UserID, track id.ID, p music.TrackPatch, revision int64) (music.Track, error)
	ResetOverrides(dl wait.Deadline, user owner.UserID, track id.ID) (music.Track, error)
	SetDesignation(dl wait.Deadline, user owner.UserID, track id.ID, designation string, revision int64) (music.Track, error)
	AssignAlbum(dl wait.Deadline, user owner.UserID, track, album id.ID, revision int64) error
	SetLyrics(dl wait.Deadline, user owner.UserID, track id.ID, content string, revision int64) (music.Lyrics, error)
	CreateAlbum(dl wait.Deadline, user owner.UserID, n music.NewAlbum) (music.Album, error)
	UpdateAlbum(dl wait.Deadline, user owner.UserID, album id.ID, p music.AlbumPatch, revision int64) (music.Album, error)
	UpdateArtist(dl wait.Deadline, user owner.UserID, artist id.ID, p music.ArtistPatch, revision int64) (music.Artist, error)
	CreatePlaylist(dl wait.Deadline, user owner.UserID, title, description string) (ops.Playlist, error)
	UpdatePlaylist(dl wait.Deadline, user owner.UserID, playlist id.ID, title, description string, revision int64) (ops.Playlist, error)
	DeletePlaylist(dl wait.Deadline, user owner.UserID, playlist id.ID) error
	AddEntry(dl wait.Deadline, user owner.UserID, playlist, track id.ID, key string, savedTitle *string, revision int64) (music.PlaylistEntry, error)
	RemoveEntry(dl wait.Deadline, user owner.UserID, playlist id.ID, entry string, revision int64) error
	Reorder(dl wait.Deadline, user owner.UserID, playlist id.ID, positions []music.EntryPosition, revision int64) error
	CreateSession(dl wait.Deadline, user owner.UserID, src music.PlaybackSource) (music.PlaybackSession, error)
	ExpireSession(dl wait.Deadline, user owner.UserID, session id.ID) error
}

var (
	_ Reads  = (*ops.Reads)(nil)
	_ Writes = (*ops.Service)(nil)
)

var musicTags = []string{"music"}

// operation is a music operation: tagged music, documenting the Problems with
// the given statuses, each described by its status text (legacy:
// music.go:205-217). Its gates are gates.tsv's.
func operation(method, path, summary string, access httpapi.Access, problemStatuses ...int) httpapi.Operation {
	problems := make([]httpapi.Problem, 0, len(problemStatuses))
	for _, status := range problemStatuses {
		problems = append(problems, httpapi.Problem{Status: status, Description: nethttp.StatusText(status)})
	}
	return httpapi.Operation{Method: method, Path: path, Summary: summary, Tags: musicTags, Access: access, Problems: problems}
}

// noContent is a music operation that answers 204 (legacy: music.go:219-225).
func noContent(method, path, summary string, problemStatuses ...int) httpapi.Operation {
	op := operation(method, path, summary, httpapi.Write, problemStatuses...)
	op.Status = nethttp.StatusNoContent
	op.Success = nethttp.StatusText(nethttp.StatusNoContent)
	return op
}

const base = "/api/v1/music"

// Register adds the twenty-seven operations to api, in the old registration
// order: tracks, albums, artists, playlists, playback (legacy: music.go:195-203).
func Register(api *httpapi.API, reads Reads, writes Writes) {
	registerTracks(api, reads, writes)
	registerAlbums(api, reads, writes)
	registerArtists(api, reads, writes)
	registerPlaylists(api, reads, writes)
	registerPlayback(api, reads, writes)
}

func registerTracks(api *httpapi.API, reads Reads, writes Writes) {
	get, patch, put, post := nethttp.MethodGet, nethttp.MethodPatch, nethttp.MethodPut, nethttp.MethodPost
	httpapi.Register(api, operation(get, base+"/tracks", "List music tracks", httpapi.Read, nethttp.StatusUnauthorized), read(reads, listTracks))
	httpapi.Register(api, operation(get, base+"/tracks/{id}", "Get music track", httpapi.Read, nethttp.StatusNotFound), read(reads, getTrack))
	httpapi.Register(api, operation(patch, base+"/tracks/{id}", "Update music track", httpapi.Write, nethttp.StatusConflict), write(writes, updateTrack))
	httpapi.Register(api, operation(post, base+"/tracks/{id}/reset-overrides", "Reset music track overrides", httpapi.Write), write(writes, resetOverrides))
	httpapi.Register(api, operation(put, base+"/tracks/{id}/designation", "Set music track designation", httpapi.Write), write(writes, setDesignation))
	httpapi.Register(api, noContent(put, base+"/tracks/{id}/album", "Assign music album to track"), write(writes, assignAlbum))
	httpapi.Register(api, operation(get, base+"/tracks/{id}/lyrics", "Get local track lyrics", httpapi.Read), read(reads, getLyrics))
	httpapi.Register(api, operation(put, base+"/tracks/{id}/lyrics", "Save local track lyrics", httpapi.Write), write(writes, setLyrics))
}

func registerAlbums(api *httpapi.API, reads Reads, writes Writes) {
	get := nethttp.MethodGet
	httpapi.Register(api, operation(get, base+"/albums", "List music albums", httpapi.Read), read(reads, listAlbums))
	httpapi.Register(api, operation(get, base+"/albums/{id}", "Get music album", httpapi.Read), read(reads, getAlbum))
	httpapi.Register(api, operation(nethttp.MethodPost, base+"/albums", "Create music album", httpapi.Write), write(writes, createAlbum))
	httpapi.Register(api, operation(nethttp.MethodPatch, base+"/albums/{id}", "Update music album", httpapi.Write, nethttp.StatusConflict), write(writes, updateAlbum))
}

func registerArtists(api *httpapi.API, reads Reads, writes Writes) {
	get := nethttp.MethodGet
	httpapi.Register(api, operation(get, base+"/artists", "List music artists", httpapi.Read), read(reads, listArtists))
	httpapi.Register(api, operation(get, base+"/artists/{id}", "Get music artist", httpapi.Read), read(reads, getArtist))
	httpapi.Register(api, operation(nethttp.MethodPatch, base+"/artists/{id}", "Update music artist", httpapi.Write), write(writes, updateArtist))
}

func registerPlaylists(api *httpapi.API, reads Reads, writes Writes) {
	get, del := nethttp.MethodGet, nethttp.MethodDelete
	httpapi.Register(api, operation(get, base+"/playlists", "List music playlists", httpapi.Read), read(reads, listPlaylists))
	httpapi.Register(api, operation(nethttp.MethodPost, base+"/playlists", "Create music playlist", httpapi.Write), write(writes, createPlaylist))
	httpapi.Register(api, operation(get, base+"/playlists/{id}", "Get music playlist", httpapi.Read), read(reads, getPlaylist))
	httpapi.Register(api, operation(nethttp.MethodPatch, base+"/playlists/{id}", "Update music playlist", httpapi.Write), write(writes, updatePlaylist))
	httpapi.Register(api, noContent(del, base+"/playlists/{id}", "Delete music playlist"), write(writes, deletePlaylist))
	httpapi.Register(api, operation(get, base+"/playlists/{id}/entries", "List music playlist entries", httpapi.Read), read(reads, listPlaylistEntries))
	httpapi.Register(api, operation(nethttp.MethodPost, base+"/playlists/{id}/entries", "Add music playlist entry", httpapi.Write, nethttp.StatusConflict), write(writes, addEntry))
	httpapi.Register(api, noContent(del, base+"/playlists/{id}/entries/{entryId}", "Remove music playlist entry"), write(writes, removeEntry))
	httpapi.Register(api, noContent(nethttp.MethodPut, base+"/playlists/{id}/entries/reorder", "Reorder music playlist", nethttp.StatusConflict), write(writes, reorder))
}

func registerPlayback(api *httpapi.API, reads Reads, writes Writes) {
	httpapi.Register(api, operation(nethttp.MethodPost, base+"/playback-sessions", "Create music playback session", httpapi.Write, nethttp.StatusRequestEntityTooLarge), write(writes, createSession))
	httpapi.Register(api, operation(nethttp.MethodGet, base+"/playback-sessions/{id}/entries", "List playback entries", httpapi.Read, nethttp.StatusGone), read(reads, listPlaybackEntries))
	httpapi.Register(api, noContent(nethttp.MethodDelete, base+"/playback-sessions/{id}", "Expire playback session"), write(writes, expireSession))
}

// read is a handler over the request's own read scope.
func read[I, O any](reads Reads, f func(Reads, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(reads, c, in) }
}

// write is a handler of a Write operation.
func write[I, O any](writes Writes, f func(Writes, *httpapi.Call, *I) (*O, error)) func(*httpapi.Call, *I) (*O, error) {
	return func(c *httpapi.Call, in *I) (*O, error) { return f(writes, c, in) }
}

// ---- identifiers and refusals ----

// errNoPrincipal is a music operation reached without a signed-in user, which
// the User gate never lets through (legacy: httpx.RequirePrincipal, 401).
var errNoPrincipal = errors.New("music: no signed-in user")

// userOf is the signed-in user, whose library every operation reads and
// changes; no operation takes an owner from the request (legacy:
// music.go:721-728).
func userOf(c *httpapi.Call) (owner.UserID, error) {
	if c.Principal == nil {
		return 0, problem.Refuse(problem.AboutUnauthorized, errNoPrincipal)
	}
	return c.Principal.User, nil
}

// parseID parses a required identifier, trimmed; the nil UUID is not one, and
// either refusal is 400 (legacy: music.go:742-751).
func parseID(raw, name string) (id.ID, error) {
	v, err := id.Parse(strings.TrimSpace(raw))
	if err == nil && v.IsZero() {
		err = errors.New("invalid " + name)
	}
	if err != nil {
		return id.ID{}, httpapi.BadRequest(err)
	}
	return v, nil
}

// parseOptionalID parses an optional identifier: absent is nil, and an empty
// string is the zero id, which clears the reference (legacy: music.go:753-768).
func parseOptionalID(raw *string, name string) (*id.ID, error) {
	if raw == nil {
		return nil, nil
	}
	trimmed := strings.TrimSpace(*raw)
	if trimmed == "" {
		return &id.ID{}, nil
	}
	v, err := parseID(trimmed, name)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// userAnd is the signed-in user and the identifier raw, named name, in that
// order (legacy: ownerAnd, music.go:730-740).
func userAnd(c *httpapi.Call, raw, name string) (owner.UserID, id.ID, error) {
	user, err := userOf(c)
	if err != nil {
		return 0, id.ID{}, err
	}
	v, err := parseID(raw, name)
	if err != nil {
		return 0, id.ID{}, err
	}
	return user, v, nil
}

// fail answers an error of the operations with its Problem, the old mapping
// (legacy: music.go:770-786): an invalid request 400, a stale revision 409, an
// expired session 410, a session source too large 413, a row the owner does
// not hold 404, and the release precision the old CHECK refused its own row
// (amendment 438). Anything else is returned as it is, the internal error.
func fail(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, music.ErrReleasePrecision):
		return problem.Refuse(problem.MusicTrackReleasePrecisionInvalid, err)
	case errors.Is(err, music.ErrInvalid):
		return problem.Refuse(problem.AboutBadRequest, err)
	case errors.Is(err, music.ErrConflict):
		return problem.Refuse(problem.AboutConflict, err)
	case errors.Is(err, music.ErrPlaybackExpired):
		return problem.Refuse(problem.AboutGone, err)
	case errors.Is(err, music.ErrPlaybackTooLarge):
		return problem.Refuse(problem.AboutRequestEntityTooLarge, err)
	case errors.Is(err, music.ErrNotFound), errors.Is(err, db.ErrNoRows):
		return problem.Refuse(problem.AboutNotFound, err)
	}
	return fmt.Errorf("music: %w", err)
}

func readDeadline(c *httpapi.Call) wait.Deadline  { return c.Deadline(wait.ReadSnapshot) }
func writeDeadline(c *httpapi.Call) wait.Deadline { return c.Deadline(wait.WriteForeground) }

// ---- tracks (legacy: music.go:227-371) ----

func listTracks(reads Reads, c *httpapi.Call, in *ListTracksInput) (*TrackPageOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	page, err := reads.Tracks(c.Read.Reader, readDeadline(c), user, store.TrackQuery{
		Query: in.Query, Sort: in.Sort, Artist: in.ArtistID, LikedOnly: in.LikedOnly, Limit: in.Limit, Offset: in.Offset,
	})
	if err != nil {
		return nil, fail(err)
	}
	out := MusicTrackPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make(httpapi.List[dtoTrack], 0, len(page.Items))}
	for _, t := range page.Items {
		out.Items = append(out.Items, trackDTO(t))
	}
	return &TrackPageOutput{Body: out}, nil
}

func getTrack(reads Reads, c *httpapi.Call, in *TrackInput) (*TrackOutput, error) {
	user, track, err := userAnd(c, in.ID, "track id")
	if err != nil {
		return nil, err
	}
	t, err := reads.Track(c.Read.Reader, readDeadline(c), user, track)
	if err != nil {
		return nil, fail(err)
	}
	return &TrackOutput{Body: trackDTO(t)}, nil
}

// updateTrack reads the track id, then the album id of the body, before the
// operation (legacy: music.go:258-282).
func updateTrack(writes Writes, c *httpapi.Call, in *UpdateTrackInput) (*TrackOutput, error) {
	user, track, err := userAnd(c, in.ID, "track id")
	if err != nil {
		return nil, err
	}
	b := in.Body
	album, err := parseOptionalID(b.AlbumID, "album id")
	if err != nil {
		return nil, err
	}
	t, err := writes.UpdateTrack(writeDeadline(c), user, track, music.TrackPatch{
		Title: b.Title, AlbumTitle: b.AlbumTitle, ArtistName: b.ArtistName, AlbumArtistName: b.AlbumArtistName,
		Genre: b.Genre, ReleaseDate: b.ReleaseDate, ReleasePrecision: b.ReleasePrecision, Edition: b.Edition,
		DiscNumber: b.DiscNumber, DiscTotal: b.DiscTotal, TrackNumber: b.TrackNumber, TrackTotal: b.TrackTotal,
		Compilation: b.Compilation, Designation: b.Designation, Album: album,
		Artists: b.ArtistNames, AlbumArtists: b.AlbumArtistNames,
	}, b.Revision)
	if err != nil {
		return nil, fail(err)
	}
	return &TrackOutput{Body: trackDTO(t)}, nil
}

func resetOverrides(writes Writes, c *httpapi.Call, in *TrackInput) (*TrackOutput, error) {
	user, track, err := userAnd(c, in.ID, "track id")
	if err != nil {
		return nil, err
	}
	t, err := writes.ResetOverrides(writeDeadline(c), user, track)
	if err != nil {
		return nil, fail(err)
	}
	return &TrackOutput{Body: trackDTO(t)}, nil
}

func setDesignation(writes Writes, c *httpapi.Call, in *SetTrackDesignationInput) (*TrackOutput, error) {
	user, track, err := userAnd(c, in.ID, "track id")
	if err != nil {
		return nil, err
	}
	t, err := writes.SetDesignation(writeDeadline(c), user, track, in.Body.Designation, in.Body.Revision)
	if err != nil {
		return nil, fail(err)
	}
	return &TrackOutput{Body: trackDTO(t)}, nil
}

// assignAlbum clears the album when the body names none (legacy:
// music.go:310-330).
func assignAlbum(writes Writes, c *httpapi.Call, in *AssignTrackAlbumInput) (*struct{}, error) {
	user, track, err := userAnd(c, in.ID, "track id")
	if err != nil {
		return nil, err
	}
	album, err := parseOptionalID(in.Body.AlbumID, "album id")
	if err != nil {
		return nil, err
	}
	if album == nil {
		album = &id.ID{}
	}
	if err := writes.AssignAlbum(writeDeadline(c), user, track, *album, in.Body.Revision); err != nil {
		return nil, fail(err)
	}
	return &struct{}{}, nil
}

func getLyrics(reads Reads, c *httpapi.Call, in *TrackInput) (*LyricsOutput, error) {
	user, track, err := userAnd(c, in.ID, "track id")
	if err != nil {
		return nil, err
	}
	l, err := reads.Lyrics(c.Read.Reader, readDeadline(c), user, track)
	if err != nil {
		return nil, fail(err)
	}
	return &LyricsOutput{Body: MusicLyricsDTO{Content: l.Content, Revision: l.Revision}}, nil
}

func setLyrics(writes Writes, c *httpapi.Call, in *UpdateLyricsInput) (*LyricsOutput, error) {
	user, track, err := userAnd(c, in.ID, "track id")
	if err != nil {
		return nil, err
	}
	l, err := writes.SetLyrics(writeDeadline(c), user, track, in.Body.Content, in.Body.Revision)
	if err != nil {
		return nil, fail(err)
	}
	return &LyricsOutput{Body: MusicLyricsDTO{Content: l.Content, Revision: l.Revision}}, nil
}

// ---- albums (legacy: music.go:373-444) ----

func listAlbums(reads Reads, c *httpapi.Call, in *ListAlbumsInput) (*AlbumPageOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	page, err := reads.Albums(c.Read.Reader, readDeadline(c), user, in.Query, in.FavoritesOnly, in.Limit, in.Offset)
	if err != nil {
		return nil, fail(err)
	}
	out := MusicAlbumPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make(httpapi.List[MusicAlbumDTO], 0, len(page.Items))}
	for _, al := range page.Items {
		out.Items = append(out.Items, albumDTO(al))
	}
	return &AlbumPageOutput{Body: out}, nil
}

func getAlbum(reads Reads, c *httpapi.Call, in *AlbumInput) (*AlbumOutput, error) {
	user, album, err := userAnd(c, in.ID, "album id")
	if err != nil {
		return nil, err
	}
	al, err := reads.Album(c.Read.Reader, readDeadline(c), user, album)
	if err != nil {
		return nil, fail(err)
	}
	return &AlbumOutput{Body: albumDTO(al)}, nil
}

// createAlbum reads the cover id before the operation; an empty one is no
// cover (legacy: music.go:404-422).
func createAlbum(writes Writes, c *httpapi.Call, in *CreateAlbumInput) (*AlbumOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	b := in.Body
	cover, err := parseOptionalID(b.CoverAssetID, "cover asset id")
	if err != nil {
		return nil, err
	}
	n := music.NewAlbum{Title: b.Title, ReleaseDate: b.ReleaseDate, ReleasePrecision: b.ReleasePrecision, Edition: b.Edition, ArtistNames: b.ArtistNames}
	if cover != nil {
		n.Cover = *cover
	}
	al, err := writes.CreateAlbum(writeDeadline(c), user, n)
	if err != nil {
		return nil, fail(err)
	}
	return &AlbumOutput{Body: albumDTO(al)}, nil
}

// updateAlbum reads the album id, then the cover id, before the operation
// (legacy: music.go:424-443).
func updateAlbum(writes Writes, c *httpapi.Call, in *UpdateAlbumInput) (*AlbumOutput, error) {
	user, album, err := userAnd(c, in.ID, "album id")
	if err != nil {
		return nil, err
	}
	b := in.Body
	cover, err := parseOptionalID(b.CoverAssetID, "cover asset id")
	if err != nil {
		return nil, err
	}
	al, err := writes.UpdateAlbum(writeDeadline(c), user, album, music.AlbumPatch{
		Favorite: b.Favorite, Title: b.Title, ReleaseDate: b.ReleaseDate, ReleasePrecision: b.ReleasePrecision,
		Edition: b.Edition, Cover: cover, ArtistNames: b.ArtistNames,
	}, b.Revision)
	if err != nil {
		return nil, fail(err)
	}
	return &AlbumOutput{Body: albumDTO(al)}, nil
}

// ---- artists (legacy: music.go:446-489) ----

func listArtists(reads Reads, c *httpapi.Call, in *ListArtistsInput) (*ArtistPageOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	page, err := reads.Artists(c.Read.Reader, readDeadline(c), user, in.Query, in.FavoritesOnly, in.Limit, in.Offset)
	if err != nil {
		return nil, fail(err)
	}
	out := MusicArtistPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make(httpapi.List[MusicArtistDTO], 0, len(page.Items))}
	for _, a := range page.Items {
		out.Items = append(out.Items, artistDTO(a))
	}
	return &ArtistPageOutput{Body: out}, nil
}

func getArtist(reads Reads, c *httpapi.Call, in *ArtistInput) (*ArtistOutput, error) {
	user, artist, err := userAnd(c, in.ID, "artist id")
	if err != nil {
		return nil, err
	}
	a, err := reads.Artist(c.Read.Reader, readDeadline(c), user, artist)
	if err != nil {
		return nil, fail(err)
	}
	return &ArtistOutput{Body: artistDTO(a)}, nil
}

func updateArtist(writes Writes, c *httpapi.Call, in *UpdateArtistInput) (*ArtistOutput, error) {
	user, artist, err := userAnd(c, in.ID, "artist id")
	if err != nil {
		return nil, err
	}
	a, err := writes.UpdateArtist(writeDeadline(c), user, artist, music.ArtistPatch{Favorite: in.Body.Favorite, DisplayName: in.Body.DisplayName}, in.Body.Revision)
	if err != nil {
		return nil, fail(err)
	}
	return &ArtistOutput{Body: artistDTO(a)}, nil
}

// ---- playlists (legacy: music.go:491-628) ----

func listPlaylists(reads Reads, c *httpapi.Call, in *ListPlaylistsInput) (*PlaylistPageOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	page, err := reads.Playlists(c.Read.Reader, readDeadline(c), user, in.Limit, in.Offset)
	if err != nil {
		return nil, fail(err)
	}
	out := MusicPlaylistPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make(httpapi.List[MusicPlaylistDTO], 0, len(page.Items))}
	for _, p := range page.Items {
		out.Items = append(out.Items, playlistDTO(p))
	}
	return &PlaylistPageOutput{Body: out}, nil
}

func createPlaylist(writes Writes, c *httpapi.Call, in *CreatePlaylistInput) (*PlaylistOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	p, err := writes.CreatePlaylist(writeDeadline(c), user, in.Body.Title, in.Body.Description)
	if err != nil {
		return nil, fail(err)
	}
	return &PlaylistOutput{Body: playlistDTO(p)}, nil
}

func getPlaylist(reads Reads, c *httpapi.Call, in *PlaylistInput) (*PlaylistOutput, error) {
	user, playlist, err := userAnd(c, in.ID, "playlist id")
	if err != nil {
		return nil, err
	}
	p, err := reads.Playlist(c.Read.Reader, readDeadline(c), user, playlist)
	if err != nil {
		return nil, fail(err)
	}
	return &PlaylistOutput{Body: playlistDTO(p)}, nil
}

func updatePlaylist(writes Writes, c *httpapi.Call, in *UpdatePlaylistInput) (*PlaylistOutput, error) {
	user, playlist, err := userAnd(c, in.ID, "playlist id")
	if err != nil {
		return nil, err
	}
	p, err := writes.UpdatePlaylist(writeDeadline(c), user, playlist, in.Body.Title, in.Body.Description, in.Body.Revision)
	if err != nil {
		return nil, fail(err)
	}
	return &PlaylistOutput{Body: playlistDTO(p)}, nil
}

func deletePlaylist(writes Writes, c *httpapi.Call, in *PlaylistInput) (*struct{}, error) {
	user, playlist, err := userAnd(c, in.ID, "playlist id")
	if err != nil {
		return nil, err
	}
	if err := writes.DeletePlaylist(writeDeadline(c), user, playlist); err != nil {
		return nil, fail(err)
	}
	return &struct{}{}, nil
}

func listPlaylistEntries(reads Reads, c *httpapi.Call, in *PlaylistInput) (*PlaylistEntriesOutput, error) {
	user, playlist, err := userAnd(c, in.ID, "playlist id")
	if err != nil {
		return nil, err
	}
	revision, entries, err := reads.PlaylistEntries(c.Read.Reader, readDeadline(c), user, playlist)
	if err != nil {
		return nil, fail(err)
	}
	out := MusicPlaylistEntriesResponseDTO{Revision: revision, Items: make(httpapi.List[MusicPlaylistEntryDTO], 0, len(entries))}
	for _, e := range entries {
		out.Items = append(out.Items, entryDTO(e))
	}
	return &PlaylistEntriesOutput{Body: out}, nil
}

// addEntry reads the playlist id, then the track id of the body (legacy:
// music.go:577-598).
func addEntry(writes Writes, c *httpapi.Call, in *AddPlaylistEntryInput) (*PlaylistEntryOutput, error) {
	user, playlist, err := userAnd(c, in.ID, "playlist id")
	if err != nil {
		return nil, err
	}
	b := in.Body
	track, err := parseID(b.TrackID, "track id")
	if err != nil {
		return nil, err
	}
	key := ""
	if b.IdempotencyKey != nil {
		key = *b.IdempotencyKey
	}
	e, err := writes.AddEntry(writeDeadline(c), user, playlist, track, key, b.SavedTitle, b.Revision)
	if err != nil {
		return nil, fail(err)
	}
	return &PlaylistEntryOutput{Body: entryDTO(e)}, nil
}

func removeEntry(writes Writes, c *httpapi.Call, in *RemovePlaylistEntryInput) (*struct{}, error) {
	user, playlist, err := userAnd(c, in.ID, "playlist id")
	if err != nil {
		return nil, err
	}
	if err := writes.RemoveEntry(writeDeadline(c), user, playlist, in.EntryID, in.Revision); err != nil {
		return nil, fail(err)
	}
	return &struct{}{}, nil
}

func reorder(writes Writes, c *httpapi.Call, in *ReorderPlaylistInput) (*struct{}, error) {
	user, playlist, err := userAnd(c, in.ID, "playlist id")
	if err != nil {
		return nil, err
	}
	positions := make([]music.EntryPosition, 0, len(in.Body.Entries))
	for _, p := range in.Body.Entries {
		positions = append(positions, music.EntryPosition{Entry: p.EntryID, Position: p.Position})
	}
	if err := writes.Reorder(writeDeadline(c), user, playlist, positions, in.Body.Revision); err != nil {
		return nil, fail(err)
	}
	return &struct{}{}, nil
}

// ---- playback (legacy: music.go:630-719) ----

// playbackSorts are the sorts a session may name; an empty one is the default
// order (legacy: music.go:193).
var playbackSorts = map[string]bool{"title": true, "artist": true, "album": true, "track": true}

// createSession refuses, in the old order and before any read, a sort that is
// not one of the four and an artist id that is not a UUID (legacy:
// music.go:631-660).
func createSession(writes Writes, c *httpapi.Call, in *CreatePlaybackSessionInput) (*PlaybackSessionOutput, error) {
	user, err := userOf(c)
	if err != nil {
		return nil, err
	}
	b := in.Body
	if b.Sort != "" && !playbackSorts[b.Sort] {
		return nil, httpapi.BadRequest(errors.New("sort must be one of title, artist, album, track"))
	}
	if b.ArtistID != "" {
		if _, err := id.Parse(b.ArtistID); err != nil {
			return nil, httpapi.BadRequest(err)
		}
	}
	s, err := writes.CreateSession(writeDeadline(c), user, music.PlaybackSource{
		Kind: b.Kind, ID: b.ID, Query: b.Query, Sort: b.Sort, Artist: b.ArtistID, LikedOnly: b.LikedOnly,
	})
	if err != nil {
		return nil, fail(err)
	}
	return &PlaybackSessionOutput{Body: MusicPlaybackSessionDTO{
		SessionID: s.ID.String(), OwnerID: int32(s.Owner), SourceKind: s.SourceKind, SourceID: s.SourceID,
		SourceRevision: s.SourceRevision, Status: s.Status, ExpiresAt: s.ExpiresAt.UTC(), TotalEntries: s.TotalEntries,
	}}, nil
}

func listPlaybackEntries(reads Reads, c *httpapi.Call, in *ListPlaybackEntriesInput) (*PlaybackPageOutput, error) {
	user, session, err := userAnd(c, in.ID, "session id")
	if err != nil {
		return nil, err
	}
	page, err := reads.PlaybackEntries(c.Read.Reader, readDeadline(c), user, session, in.Limit, in.Offset)
	if err != nil {
		return nil, fail(err)
	}
	out := MusicPlaybackPageDTO{Total: page.Total, Offset: page.Offset, Limit: page.Limit, Items: make(httpapi.List[MusicPlaybackEntryDTO], 0, len(page.Items))}
	for _, e := range page.Items {
		out.Items = append(out.Items, playbackEntryDTO(e))
	}
	return &PlaybackPageOutput{Body: out}, nil
}

func expireSession(writes Writes, c *httpapi.Call, in *PlaybackSessionInput) (*struct{}, error) {
	user, session, err := userAnd(c, in.ID, "session id")
	if err != nil {
		return nil, err
	}
	if err := writes.ExpireSession(writeDeadline(c), user, session); err != nil {
		return nil, fail(err)
	}
	return &struct{}{}, nil
}
