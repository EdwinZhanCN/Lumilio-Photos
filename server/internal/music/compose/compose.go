// Package compose is music-svc's reads over several units' tables (DESIGN 6.3
// rule B, bullet "The music covers", amendment 542): an album with the
// automatic cover the old server derived from its tracks' thumbnails, and a
// playlist with the number of its entries and its cover. Each answer is one
// db.Read, so one snapshot; the album rows, credits and tracks are
// music/store's and are not restated here.
package compose

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
	musicstore "lumilio.dev/server/internal/music/store"
)

// Playlist is a playlist row with the cover the old reads derived for it: the
// zero id for none (legacy: ListMusicPlaylists, GetMusicPlaylist
// cover_asset_id, music.sql:392-427).
type Playlist struct {
	music.Playlist
	Cover id.ID
}

// Albums reads albums with their automatic cover.
type Albums struct{}

// Playlists reads playlists with their entry count and cover.
type Playlists struct{}

// userOf is the user of a scope; a scope with no user reads no music
// (musicstore answers the same refusal).
func userOf(scope owner.Scope) (owner.UserID, error) {
	u, ok := scope.User()
	if !ok {
		return 0, music.ErrAccessDenied
	}
	return u, nil
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("music compose: bad identifier %q: %w", s, err)
	}
	return v, nil
}

// withCover gives an album without an explicit cover the automatic one, read
// by the old statement on q; an explicit cover is kept and no statement runs
// (legacy: resolveAlbumCover, service.go:2013-2026). No row is no cover.
func withCover(q db.Query, user owner.UserID, al music.Album) (music.Album, error) {
	if !al.Cover.IsZero() {
		return al, nil
	}
	r, err := automaticCover(q, automaticCoverParams{AlbumID: al.ID.String(), OwnerID: int64(user)})
	if errors.Is(err, db.ErrNoRows) {
		return al, nil
	}
	if err != nil {
		return music.Album{}, fmt.Errorf("read the automatic cover of album %s: %w", al.ID, err)
	}
	if al.Cover, err = parseID(r.AssetID); err != nil {
		return music.Album{}, err
	}
	return al, nil
}

// Get is musicstore.Albums{}.Get(scope, album) and, when its Cover is zero,
// the automatic cover statement, in the same snapshot (legacy: GetAlbum,
// service.go:1198-1205). Another owner's album is music.ErrNotFound.
func (Albums) Get(scope owner.Scope, album id.ID) db.Read[music.Album] {
	return func(q db.Query) (music.Album, error) {
		al, err := musicstore.Albums{}.Get(scope, album)(q)
		if err != nil {
			return music.Album{}, err
		}
		user, err := userOf(scope)
		if err != nil {
			return music.Album{}, err
		}
		return withCover(q, user, al)
	}
}

// List is musicstore.Albums{}.List(...) and, for each album of the page whose
// Cover is zero, the automatic cover statement, all in the same snapshot
// (legacy: ListAlbums, service.go:1180-1192).
func (Albums) List(scope owner.Scope, query string, favoritesOnly bool, limit, offset int) db.Read[music.Page[music.Album]] {
	return func(q db.Query) (music.Page[music.Album], error) {
		page, err := musicstore.Albums{}.List(scope, query, favoritesOnly, limit, offset)(q)
		if err != nil {
			return music.Page[music.Album]{}, err
		}
		user, err := userOf(scope)
		if err != nil {
			return music.Page[music.Album]{}, err
		}
		items := make([]music.Album, 0, len(page.Items))
		for _, al := range page.Items {
			al, err := withCover(q, user, al)
			if err != nil {
				return music.Page[music.Album]{}, err
			}
			items = append(items, al)
		}
		page.Items = items
		return page, nil
	}
}

// playlistOf is a row of SelectPlaylist or PlaylistPage; a cover of the empty
// text is none.
func playlistOf(r selectPlaylistRow) (Playlist, error) {
	p := Playlist{Playlist: music.Playlist{Owner: owner.UserID(r.OwnerID), Title: r.Title,
		Description: r.Description, Revision: r.Revision, EntryCount: r.EntryCount,
		Duration: r.Duration, UpdatedAt: r.UpdatedAt.Time}}
	var err error
	if p.ID, err = parseID(r.PlaylistID); err != nil {
		return Playlist{}, err
	}
	if r.CoverAssetID != "" {
		if p.Cover, err = parseID(r.CoverAssetID); err != nil {
			return Playlist{}, err
		}
	}
	return p, nil
}

// Get is one statement, the old GetMusicPlaylist (music.sql:412-426). No row,
// another owner's playlist included, is music.ErrNotFound.
func (Playlists) Get(scope owner.Scope, playlist id.ID) db.Read[Playlist] {
	return func(q db.Query) (Playlist, error) {
		user, err := userOf(scope)
		if err != nil {
			return Playlist{}, err
		}
		r, err := selectPlaylist(q, selectPlaylistParams{PlaylistID: playlist.String(), OwnerID: int64(user)})
		if errors.Is(err, db.ErrNoRows) {
			return Playlist{}, music.ErrNotFound
		}
		if err != nil {
			return Playlist{}, fmt.Errorf("read playlist %s: %w", playlist, err)
		}
		return playlistOf(r)
	}
}

// List is the old ListMusicPlaylists and CountMusicPlaylists
// (music.sql:392-410), after music.ClampPage, in one snapshot.
func (Playlists) List(scope owner.Scope, limit, offset int) db.Read[music.Page[Playlist]] {
	return func(q db.Query) (music.Page[Playlist], error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Page[Playlist]{}, err
		}
		limit, offset = music.ClampPage(limit, offset)
		rows, err := playlistPage(q, playlistPageParams{OwnerID: int64(user), Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return music.Page[Playlist]{}, fmt.Errorf("read the playlist page: %w", err)
		}
		items := make([]Playlist, 0, len(rows))
		for _, r := range rows {
			p, err := playlistOf(selectPlaylistRow(r))
			if err != nil {
				return music.Page[Playlist]{}, err
			}
			items = append(items, p)
		}
		count, err := countPlaylists(q, countPlaylistsParams{OwnerID: int64(user)})
		if err != nil {
			return music.Page[Playlist]{}, fmt.Errorf("count the playlists: %w", err)
		}
		return music.Page[Playlist]{Items: items, Total: count.Total, Offset: offset, Limit: limit}, nil
	}
}
