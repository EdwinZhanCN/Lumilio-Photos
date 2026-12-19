package store

import (
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
)

// Albums is the only writer of music_albums and music_album_artists. Albums
// have no machine (DESIGN 5.4): their rows change by the commands that create
// and edit them, each with a revision check.
type Albums struct{}

type albumRow struct {
	title     string
	date      *string
	precision string
	edition   string
	releaseID string
	source    string
	cover     id.ID
}

func insertAlbum(tx db.Tx, user owner.UserID, album id.ID, r albumRow) error {
	if err := createAlbum(tx, createAlbumParams{AlbumID: idParam(album), OwnerID: int64(user), Title: r.title,
		ReleaseDate: r.date, ReleasePrecision: r.precision, Edition: r.edition, ReleaseIdentifier: r.releaseID,
		ArtistSource: r.source, CoverAssetID: optID(r.cover), CreatedAt: micros(tx.Now())}); err != nil {
		return fmt.Errorf("create music album: %w", err)
	}
	return nil
}

func replaceAlbumArtists(tx db.Tx, user owner.UserID, album id.ID, names, externalIDs []string) error {
	if err := clearAlbumArtists(tx, clearAlbumArtistsParams{AlbumID: idParam(album), OwnerID: int64(user)}); err != nil {
		return fmt.Errorf("clear album credits: %w", err)
	}
	for position, name := range names {
		external := ""
		if position < len(externalIDs) {
			external = strings.TrimSpace(externalIDs[position])
		}
		artist, err := upsertArtist(tx, user, name, external)
		if err != nil {
			return err
		}
		if artist.IsZero() {
			continue
		}
		if err := addAlbumArtist(tx, addAlbumArtistParams{AlbumID: idParam(album), ArtistID: idParam(artist),
			Position: int64(position), OwnerID: int64(user)}); err != nil {
			return fmt.Errorf("add album credit: %w", err)
		}
	}
	return nil
}

// albumOf is an album with the number of its active tracks, as SelectAlbum
// reads it; AlbumPage's rows convert to this one.
func albumOf(r selectAlbumRow) (music.Album, error) {
	al := music.Album{Owner: owner.UserID(r.OwnerID), Title: r.Title, ReleaseDate: r.ReleaseDate,
		ReleasePrecision: r.ReleasePrecision, Edition: r.Edition, ReleaseIdentifier: r.ReleaseIdentifier,
		ArtistSource: r.ArtistSource, Favorite: r.Favorite != 0, Revision: r.Revision, TrackCount: r.TrackCount}
	var err error
	if al.ID, err = parseID(r.AlbumID); err != nil {
		return music.Album{}, err
	}
	if al.Cover, err = parseOptID(r.CoverAssetID); err != nil {
		return music.Album{}, err
	}
	return al, nil
}

// getAlbum reads one album of the owner with its credits, without its tracks.
func getAlbum(q db.Query, user owner.UserID, album id.ID) (music.Album, error) {
	r, err := selectAlbum(q, selectAlbumParams{AlbumID: idParam(album), OwnerID: int64(user)})
	if noRows(err) {
		return music.Album{}, music.ErrNotFound
	}
	if err != nil {
		return music.Album{}, err
	}
	al, err := albumOf(r)
	if err != nil {
		return music.Album{}, err
	}
	if al.Artists, err = albumCredits(q, user, album); err != nil {
		return music.Album{}, err
	}
	return al, nil
}

// albumTracks are the active audio tracks of an album in disc and track
// order, with credits and overrides (ListMusicAlbumTracks).
func albumTracks(q db.Query, user owner.UserID, album id.ID) ([]music.Track, error) {
	aid := idParam(album)
	rows, err := albumTrackRows(q, albumTrackRowsParams{AlbumID: &aid, OwnerID: int64(user)})
	tracks, err := mapRows(rows, err, func(r albumTrackRowsRow) selectTrackRow { return selectTrackRow(r) })
	if err != nil {
		return nil, err
	}
	return tracksOf(q, user, tracks)
}

// List is GET /music/albums: the owner's albums by title, with the number of
// active tracks and the credits. The cover shown for an album without an
// explicit one is derived by the reader from thumbnails, a later unit's table.
//
// TODO(port): the automatic cover (GetMusicAlbumAutomaticCover) joins
// thumbnails of pipeline/store, built after this unit (DESIGN 6.3); music-svc
// composes it, and until it does an album without an explicit cover has none.
func (Albums) List(scope owner.Scope, query string, favoritesOnly bool, limit, offset int) db.Read[music.Page[music.Album]] {
	return func(q db.Query) (music.Page[music.Album], error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Page[music.Album]{}, err
		}
		limit, offset = music.ClampPage(limit, offset)
		query = strings.TrimSpace(query)
		rows, err := albumPage(q, albumPageParams{OwnerID: int64(user), FavoritesOnly: boolInt(favoritesOnly), Query: query,
			Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return music.Page[music.Album]{}, err
		}
		items := make([]music.Album, 0, len(rows))
		for _, r := range rows {
			al, err := albumOf(selectAlbumRow(r))
			if err != nil {
				return music.Page[music.Album]{}, err
			}
			items = append(items, al)
		}
		count, err := countAlbums(q, countAlbumsParams{OwnerID: int64(user), FavoritesOnly: boolInt(favoritesOnly), Query: query})
		if err != nil {
			return music.Page[music.Album]{}, err
		}
		total := count.Total
		out := make([]music.Album, 0, len(items))
		for _, al := range items {
			if al.Artists, err = albumCredits(q, user, al.ID); err != nil {
				return music.Page[music.Album]{}, err
			}
			out = append(out, al)
		}
		return music.Page[music.Album]{Items: out, Total: total, Offset: offset, Limit: limit}, nil
	}
}

// Get is GET /music/albums/{id}: the album with its credits and its active
// tracks.
func (Albums) Get(scope owner.Scope, album id.ID) db.Read[music.Album] {
	return func(q db.Query) (music.Album, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Album{}, err
		}
		return loadAlbum(q, user, album)
	}
}

func loadAlbum(q db.Query, user owner.UserID, album id.ID) (music.Album, error) {
	al, err := getAlbum(q, user, album)
	if err != nil {
		return music.Album{}, err
	}
	if al.Tracks, err = albumTracks(q, user, album); err != nil {
		return music.Album{}, err
	}
	return al, nil
}

// validateCover refuses a cover that is not an active Asset of the owner
// (validateCoverAsset). The zero id is no cover.
func validateCover(q db.Query, user owner.UserID, cover id.ID) error {
	if cover.IsZero() {
		return nil
	}
	r, err := coverAsset(q, coverAssetParams{AssetID: idParam(cover)})
	if noRows(err) {
		return music.ErrNotFound
	}
	if err != nil {
		return err
	}
	if owner.UserID(r.OwnerID) != user || r.LifecycleState != "active" {
		return fmt.Errorf("%w: cover asset is not owned by the current user", music.ErrInvalid)
	}
	return nil
}

// Create is POST /music/albums: a manual album with the credits named.
func (Albums) Create(scope owner.Scope, n music.NewAlbum) db.Write[music.Album] {
	return func(tx db.Tx) (music.Album, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Album{}, err
		}
		title := strings.TrimSpace(n.Title)
		if title == "" {
			return music.Album{}, fmt.Errorf("%w: album title is required", music.ErrInvalid)
		}
		precision, err := music.ReleasePrecision(n.ReleasePrecision)
		if err != nil {
			return music.Album{}, err
		}
		if err := validateCover(tx, user, n.Cover); err != nil {
			return music.Album{}, err
		}
		var date *string
		if n.ReleaseDate != nil {
			if d := strings.TrimSpace(*n.ReleaseDate); d != "" {
				date = &d
			}
		}
		album := tx.NewID()
		if err := insertAlbum(tx, user, album, albumRow{title: title, date: date, precision: precision,
			edition: strings.TrimSpace(n.Edition), source: "manual", cover: n.Cover}); err != nil {
			return music.Album{}, err
		}
		if err := replaceAlbumArtists(tx, user, album, n.ArtistNames, nil); err != nil {
			return music.Album{}, err
		}
		return loadAlbum(tx, user, album)
	}
}

// Update is PATCH /music/albums/{id}: the fields named change with the album's
// revision (0 or less names the current one; a stale one is music.ErrConflict),
// and naming the credits makes them manual.
func (Albums) Update(scope owner.Scope, album id.ID, p music.AlbumPatch, revision int64) db.Write[music.Album] {
	return func(tx db.Tx) (music.Album, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Album{}, err
		}
		cur, err := getAlbum(tx, user, album)
		if err != nil {
			return music.Album{}, err
		}
		revision = expect(cur.Revision, revision)
		u := cur
		if p.Favorite != nil {
			u.Favorite = *p.Favorite
		}
		if p.Title != nil {
			u.Title = strings.TrimSpace(*p.Title)
		}
		if u.Title == "" {
			return music.Album{}, fmt.Errorf("%w: album title is required", music.ErrInvalid)
		}
		if p.ReleaseDate != nil {
			u.ReleaseDate = nil
			if d := strings.TrimSpace(*p.ReleaseDate); d != "" {
				u.ReleaseDate = &d
			}
		}
		if p.ReleasePrecision != nil {
			if u.ReleasePrecision, err = music.ReleasePrecision(*p.ReleasePrecision); err != nil {
				return music.Album{}, err
			}
		}
		if p.Edition != nil {
			u.Edition = strings.TrimSpace(*p.Edition)
		}
		if p.Cover != nil {
			if err := validateCover(tx, user, *p.Cover); err != nil {
				return music.Album{}, err
			}
			u.Cover = *p.Cover
		}
		source := u.ArtistSource
		if source == "" {
			source = "extracted"
		}
		var names []string
		if p.ArtistNames != nil {
			names = music.NormalizeCredits(*p.ArtistNames)
			source = "manual"
		}
		n, err := updateAlbumRow(tx, updateAlbumRowParams{AlbumID: idParam(album), OwnerID: int64(user), Revision: revision,
			Favorite: boolInt(u.Favorite), Title: u.Title, ReleaseDate: u.ReleaseDate, ReleasePrecision: u.ReleasePrecision,
			Edition: u.Edition, ArtistSource: source, CoverAssetID: optID(u.Cover), UpdatedAt: micros(tx.Now())})
		if err != nil {
			return music.Album{}, fmt.Errorf("update music album: %w", err)
		}
		if n == 0 {
			return music.Album{}, music.ErrConflict
		}
		if p.ArtistNames != nil {
			if err := replaceAlbumArtists(tx, user, album, names, nil); err != nil {
				return music.Album{}, err
			}
		}
		return loadAlbum(tx, user, album)
	}
}

// Artists is the only writer of music_artists' user-edited columns; the rows
// themselves are made by the credits of a sync or an edit (upsertArtist).
type Artists struct{}

// artistOf is an artist with its track and album counts, as SelectArtist reads
// it; ArtistPage's rows convert to this one.
func artistOf(r selectArtistRow) (music.Artist, error) {
	a := music.Artist{Owner: owner.UserID(r.OwnerID), DisplayName: r.DisplayName, Favorite: r.Favorite != 0,
		Revision: r.Revision, TrackCount: r.TrackCount, AlbumCount: r.AlbumCount}
	var err error
	if a.ID, err = parseID(r.ArtistID); err != nil {
		return music.Artist{}, err
	}
	return a, nil
}

func getArtist(q db.Query, user owner.UserID, artist id.ID) (music.Artist, error) {
	r, err := selectArtist(q, selectArtistParams{ArtistID: idParam(artist), OwnerID: int64(user)})
	if noRows(err) {
		return music.Artist{}, music.ErrNotFound
	}
	if err != nil {
		return music.Artist{}, err
	}
	return artistOf(r)
}

// List is GET /music/artists: the owner's artists by name with their track and
// album counts.
func (Artists) List(scope owner.Scope, query string, favoritesOnly bool, limit, offset int) db.Read[music.Page[music.Artist]] {
	return func(q db.Query) (music.Page[music.Artist], error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Page[music.Artist]{}, err
		}
		limit, offset = music.ClampPage(limit, offset)
		query = strings.TrimSpace(query)
		rows, err := artistPage(q, artistPageParams{OwnerID: int64(user), FavoritesOnly: boolInt(favoritesOnly), Query: query,
			Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return music.Page[music.Artist]{}, err
		}
		items := []music.Artist{}
		for _, r := range rows {
			a, err := artistOf(selectArtistRow(r))
			if err != nil {
				return music.Page[music.Artist]{}, err
			}
			items = append(items, a)
		}
		count, err := countArtists(q, countArtistsParams{OwnerID: int64(user), FavoritesOnly: boolInt(favoritesOnly), Query: query})
		if err != nil {
			return music.Page[music.Artist]{}, err
		}
		total := count.Total
		return music.Page[music.Artist]{Items: items, Total: total, Offset: offset, Limit: limit}, nil
	}
}

// Get is GET /music/artists/{id}.
func (Artists) Get(scope owner.Scope, artist id.ID) db.Read[music.Artist] {
	return func(q db.Query) (music.Artist, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Artist{}, err
		}
		return getArtist(q, user, artist)
	}
}

// Update is PATCH /music/artists/{id}: the favorite flag and the display name
// change with the artist's revision.
func (Artists) Update(scope owner.Scope, artist id.ID, p music.ArtistPatch, revision int64) db.Write[music.Artist] {
	return func(tx db.Tx) (music.Artist, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Artist{}, err
		}
		cur, err := getArtist(tx, user, artist)
		if err != nil {
			return music.Artist{}, err
		}
		revision = expect(cur.Revision, revision)
		favorite, name := cur.Favorite, cur.DisplayName
		if p.Favorite != nil {
			favorite = *p.Favorite
		}
		if p.DisplayName != nil {
			name = strings.TrimSpace(*p.DisplayName)
		}
		if name == "" {
			return music.Artist{}, fmt.Errorf("%w: artist name is required", music.ErrInvalid)
		}
		n, err := updateArtistRow(tx, updateArtistRowParams{ArtistID: idParam(artist), OwnerID: int64(user), Revision: revision,
			Favorite: boolInt(favorite), DisplayName: name, NormalizedName: music.NormalizeName(name), UpdatedAt: micros(tx.Now())})
		if err != nil {
			return music.Artist{}, fmt.Errorf("update music artist: %w", err)
		}
		if n == 0 {
			return music.Artist{}, music.ErrConflict
		}
		return getArtist(tx, user, artist)
	}
}
