package store

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
)

// Tracks is the only writer of music_tracks, music_track_overrides,
// music_track_lyrics and music_track_artists: machine music-track-designation.
// A track row is made and removed by the followers music_asset_*; this type
// changes the row that exists (legacy: music/service.go).
type Tracks struct{}

// TrackQuery is a list of tracks: the owner's active audio, filtered and
// sorted (ListMusicTracks).
type TrackQuery struct {
	Query     string
	Sort      string // title, artist, album, track; anything else is the default order
	Artist    string // an artist id; "" for no filter
	LikedOnly bool
	Limit     int
	Offset    int
}

func sortOf(s string) string {
	switch s {
	case "title", "artist", "album", "track":
		return s
	}
	return ""
}

// pageOfTracks runs the TrackPage statement of the sort: one statement per
// order, since sqlc reports no parameter of an ORDER BY (queries.sql).
func pageOfTracks(q db.Query, sort string, p trackPageParams) ([]selectTrackRow, error) {
	switch sort {
	case "title":
		rows, err := trackPageByTitle(q, trackPageByTitleParams(p))
		return mapRows(rows, err, func(r trackPageByTitleRow) selectTrackRow { return selectTrackRow(r) })
	case "artist":
		rows, err := trackPageByArtist(q, trackPageByArtistParams(p))
		return mapRows(rows, err, func(r trackPageByArtistRow) selectTrackRow { return selectTrackRow(r) })
	case "album":
		rows, err := trackPageByAlbum(q, trackPageByAlbumParams(p))
		return mapRows(rows, err, func(r trackPageByAlbumRow) selectTrackRow { return selectTrackRow(r) })
	case "track":
		rows, err := trackPageByTrack(q, trackPageByTrackParams(p))
		return mapRows(rows, err, func(r trackPageByTrackRow) selectTrackRow { return selectTrackRow(r) })
	}
	rows, err := trackPage(q, p)
	return mapRows(rows, err, func(r trackPageRow) selectTrackRow { return selectTrackRow(r) })
}

// List is GET /music/tracks: a page of the owner's active audio tracks with
// their credits and overrides.
func (Tracks) List(scope owner.Scope, tq TrackQuery) db.Read[music.Page[music.Track]] {
	return func(q db.Query) (music.Page[music.Track], error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Page[music.Track]{}, err
		}
		limit, offset := music.ClampPage(tq.Limit, tq.Offset)
		rows, err := pageOfTracks(q, sortOf(tq.Sort), trackPageParams{OwnerID: int64(user), Query: tq.Query,
			LikedOnly: boolInt(tq.LikedOnly), Artist: tq.Artist, Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return music.Page[music.Track]{}, err
		}
		count, err := countTracks(q, countTracksParams{OwnerID: int64(user), Query: tq.Query, LikedOnly: boolInt(tq.LikedOnly), Artist: tq.Artist})
		if err != nil {
			return music.Page[music.Track]{}, err
		}
		items, err := tracksOf(q, user, rows)
		if err != nil {
			return music.Page[music.Track]{}, err
		}
		total := count.Total
		return music.Page[music.Track]{Items: items, Total: total, Offset: offset, Limit: limit}, nil
	}
}

// Get is GET /music/tracks/{id}. A track of another owner, or an Asset that is
// not audio, is music.ErrNotFound.
func (Tracks) Get(scope owner.Scope, track id.ID) db.Read[music.Track] {
	return func(q db.Query) (music.Track, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Track{}, err
		}
		return getTrack(q, user, track)
	}
}

// SyncTrack is event sync, the music half of the extracted-metadata command:
// it brings the effective values of an AUDIO Asset's track, its album and its
// credits to what the document says, with the user's overrides on top and the
// stored album and designation kept (INV-59). specific is the document the
// extraction wrote; nil reads the one the Asset stores. An Asset that is not
// audio has no track and is left alone. Its one caller is
// pipeline/compose.ApplyMetadata (followers.tsv, amendment 303), in the
// transaction that wrote the Asset's facts.
func SyncTrack(scope owner.Scope, track id.ID, specific json.RawMessage) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		return struct{}{}, syncTrack(tx, scope, track, specific, false)
	}
}

type assetFactsView struct {
	owner     owner.UserID
	typ       string
	filename  string
	updatedAt db.Time
	specific  *string
}

func syncTrack(tx db.Tx, scope owner.Scope, track id.ID, specific json.RawMessage, forgetDesignation bool) error {
	if track.IsZero() {
		return fmt.Errorf("%w: a sync names its Asset", music.ErrInvalid)
	}
	r, err := assetFacts(tx, assetFactsParams{AssetID: idParam(track)})
	if noRows(err) {
		return music.ErrNotFound
	}
	if err != nil {
		return err
	}
	f := assetFactsView{owner: owner.UserID(r.OwnerID), typ: r.Type, filename: r.OriginalFilename, updatedAt: r.UpdatedAt, specific: r.SpecificMetadata}
	if !scope.Sees(f.owner) {
		return music.ErrAccessDenied
	}
	if f.typ != "AUDIO" {
		return nil
	}
	if specific == nil && f.specific != nil {
		specific = json.RawMessage(*f.specific)
	}
	ex, err := music.ExtractAudio(specific, f.filename)
	if err != nil {
		return err
	}
	row, err := trackDesignationAlbum(tx, trackDesignationAlbumParams{TrackID: idParam(track), OwnerID: int64(f.owner)})
	found := !noRows(err)
	if err != nil && found {
		return err
	}
	stored := music.Stored{}
	if found {
		stored.Designation = music.Designation(row.Designation)
		if stored.Album, err = parseOptID(row.AlbumID); err != nil {
			return err
		}
	}
	from := music.DesignationOf(found, stored.Designation)
	if !found {
		// The follower music_asset_insert gives every audio Asset its row; the
		// cell of an absent track leaves it absent (music-track-designation).
		// TODO(port): the old UpsertMusicTrack inserted the row here; the cell
		// says Absent and the follower makes the insert unreachable.
		_, err := music.DecideSync(from, music.Music)
		return err
	}
	overrides, err := loadOverrides(tx, track)
	if err != nil {
		return err
	}
	values := music.Effective(ex, &stored, overrides, forgetDesignation)
	if !forgetDesignation {
		to, err := music.DecideSync(from, values.Designation)
		if err != nil {
			return err
		}
		values.Designation = music.Designation(to)
	}
	user := f.owner
	albumManual := false
	if !music.HasOverride(overrides, music.FieldAlbumID) && values.Album.IsZero() && ex.ReleaseID != "" && values.AlbumTitle != "" {
		al, err := albumByRelease(tx, albumByReleaseParams{OwnerID: int64(user), Title: values.AlbumTitle, ReleaseIdentifier: ex.ReleaseID})
		switch {
		case err == nil:
			if values.Album, err = parseID(al.AlbumID); err != nil {
				return err
			}
			albumManual = al.ArtistSource == "manual"
		case noRows(err):
			created := tx.NewID()
			if err := insertAlbum(tx, user, created, albumRow{
				title: values.AlbumTitle, date: values.ReleaseDate, precision: values.ReleasePrecision,
				edition: values.Edition, releaseID: ex.ReleaseID, source: "extracted",
			}); err != nil {
				return err
			}
			values.Album = created
			if err := replaceAlbumArtists(tx, user, created, ex.AlbumArtists, ex.AlbumArtistIDs); err != nil {
				return err
			}
		default:
			return err
		}
	}
	revision := f.updatedAt.UnixMicro()
	if !f.updatedAt.Valid || revision <= 0 {
		revision = tx.Now().UnixMicro()
	}
	if err := syncTrackRow(tx, syncTrackRowParams{
		TrackID: idParam(track), OwnerID: int64(user), Designation: string(values.Designation), AlbumID: optID(values.Album),
		Title: values.Title, AlbumTitle: values.AlbumTitle, ArtistName: values.ArtistName, AlbumArtistName: values.AlbumArtistName,
		Genre: values.Genre, ReleaseDate: values.ReleaseDate, ReleasePrecision: values.ReleasePrecision, Edition: values.Edition,
		ReleaseIdentifier: ex.ReleaseID, DiscNumber: values.DiscNumber, DiscTotal: values.DiscTotal,
		TrackNumber: values.TrackNumber, TrackTotal: values.TrackTotal, IsCompilation: boolInt(values.Compilation),
		ExtractedArtists: db.Strings(ex.Artists), ExtractedAlbumArtists: db.Strings(ex.AlbumArtists),
		ExtractedArtistIDs: db.Strings(ex.ArtistIDs), ExtractedAlbumArtistIDs: db.Strings(ex.AlbumArtistIDs),
		ExtractedSourceRevision: revision, UpdatedAt: micros(tx.Now()),
	}); err != nil {
		return fmt.Errorf("sync music track: %w", err)
	}
	if !music.HasOverride(overrides, music.FieldAlbumArtistName) && !values.Album.IsZero() && len(ex.AlbumArtists) > 0 {
		src, err := albumArtistSource(tx, albumArtistSourceParams{AlbumID: idParam(values.Album), OwnerID: int64(user)})
		if err != nil {
			if noRows(err) {
				return music.ErrNotFound
			}
			return err
		}
		albumManual = src.ArtistSource == "manual"
	}
	if !music.HasOverride(overrides, music.FieldArtistName) {
		if err := replaceTrackArtists(tx, user, track, ex.Artists, ex.ArtistIDs); err != nil {
			return err
		}
	}
	if !music.HasOverride(overrides, music.FieldAlbumArtistName) && !albumManual && !values.Album.IsZero() && len(ex.AlbumArtists) > 0 {
		return replaceAlbumArtists(tx, user, values.Album, ex.AlbumArtists, ex.AlbumArtistIDs)
	}
	return nil
}

// upsertArtist finds or makes the artist a credit names (upsertMusicArtistTx):
// an embedded identifier that disagrees with a same-named artist is a distinct
// identity and is never merged through the name; without one a single
// same-named artist is reused. The zero id is a blank name.
func upsertArtist(tx db.Tx, user owner.UserID, name, externalID string) (id.ID, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return id.ID{}, nil
	}
	normalized := music.NormalizeName(name)
	found, err := artistsByName(tx, artistsByNameParams{OwnerID: int64(user), NormalizedName: normalized})
	if err != nil {
		return id.ID{}, err
	}
	if externalID != "" {
		for _, c := range found {
			if c.ExternalID == externalID {
				return parseID(c.ArtistID)
			}
		}
	} else if len(found) == 1 {
		return parseID(found[0].ArtistID)
	}
	created := tx.NewID()
	if err := createArtist(tx, createArtistParams{ArtistID: idParam(created), OwnerID: int64(user), DisplayName: name,
		NormalizedName: normalized, ExternalID: externalID, CreatedAt: micros(tx.Now())}); err != nil {
		return id.ID{}, fmt.Errorf("create music artist: %w", err)
	}
	return created, nil
}

func replaceTrackArtists(tx db.Tx, user owner.UserID, track id.ID, names, externalIDs []string) error {
	if err := clearTrackArtists(tx, clearTrackArtistsParams{TrackID: idParam(track), OwnerID: int64(user)}); err != nil {
		return fmt.Errorf("clear track credits: %w", err)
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
		if err := addTrackArtist(tx, addTrackArtistParams{TrackID: idParam(track), ArtistID: idParam(artist),
			Position: int64(position), OwnerID: int64(user)}); err != nil {
			return fmt.Errorf("add track credit: %w", err)
		}
	}
	return nil
}

// overrideWrite is one text field a PATCH writes as an override.
type overrideWrite struct {
	field string
	value *string
}

func upsertOverride(tx db.Tx, track id.ID, field string, value *string, present bool) error {
	if err := putOverride(tx, putOverrideParams{TrackID: idParam(track), Field: field, Value: value,
		IsPresent: boolInt(present), UpdatedAt: micros(tx.Now())}); err != nil {
		return fmt.Errorf("write track override: %w", err)
	}
	return nil
}

// Update is PATCH /music/tracks/{id}, PUT .../designation and PUT .../album:
// the named fields change with the track's revision, each is kept as an
// override so the next extraction does not undo it, and the credits and the
// album's credits are replaced when named (UpdateTrack). A revision of 0 or
// less names the current one; a stale revision is music.ErrConflict. The
// designation takes its cell of music-track-designation.
func (Tracks) Update(scope owner.Scope, track id.ID, patch music.TrackPatch, revision int64) db.Write[music.Track] {
	return func(tx db.Tx) (music.Track, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Track{}, err
		}
		cur, err := getTrack(tx, user, track)
		if err != nil {
			return music.Track{}, err
		}
		revision = expect(cur.Revision, revision)
		u := cur
		trim := func(p *string, dst *string) {
			if p != nil {
				*dst = strings.TrimSpace(*p)
			}
		}
		trim(patch.Title, &u.Title)
		trim(patch.AlbumTitle, &u.AlbumTitle)
		trim(patch.ArtistName, &u.ArtistName)
		trim(patch.AlbumArtistName, &u.AlbumArtistName)
		trim(patch.Genre, &u.Genre)
		trim(patch.Edition, &u.Edition)
		if patch.ReleaseDate != nil {
			d := strings.TrimSpace(*patch.ReleaseDate)
			u.ReleaseDate = nil
			if d != "" {
				u.ReleaseDate = &d
			}
		}
		if patch.ReleasePrecision != nil {
			// Legacy validates and discards the result (service.go:910, 1122-1133),
			// so an unknown value is 400 before anything else.
			if _, err := music.ReleasePrecision(*patch.ReleasePrecision); err != nil {
				return music.Track{}, err
			}
			// BUG(port): legacy then stores the trimmed value as sent and the CHECK
			// refuses a non-stored spelling at the write (service.go:908-913); the
			// refusal is taken after the album check below, row
			// music/track-release-precision-invalid (amendment 438).
			u.ReleasePrecision = strings.TrimSpace(*patch.ReleasePrecision)
		}
		if patch.DiscNumber != nil {
			u.DiscNumber = music.PositiveOrNil(*patch.DiscNumber)
		}
		if patch.DiscTotal != nil {
			u.DiscTotal = music.PositiveOrNil(*patch.DiscTotal)
		}
		if patch.TrackNumber != nil {
			u.TrackNumber = music.PositiveOrNil(*patch.TrackNumber)
		}
		if patch.TrackTotal != nil {
			u.TrackTotal = music.PositiveOrNil(*patch.TrackTotal)
		}
		if patch.Compilation != nil {
			u.Compilation = *patch.Compilation
		}
		if patch.Designation != nil && !music.Designation(*patch.Designation).Valid() {
			return music.Track{}, fmt.Errorf("%w: designation must be music or other", music.ErrInvalid)
		}
		if patch.Album != nil {
			if !patch.Album.IsZero() {
				if _, err := getAlbum(tx, user, *patch.Album); err != nil {
					return music.Track{}, err
				}
			}
			u.Album = *patch.Album
		}
		// The revision fence [G1] (amendment 496), after the old order of
		// answers: ErrInvalid, then the album's error, then the conflict.
		stale := revision != cur.Revision
		if patch.Designation != nil {
			to, err := music.DecideSetDesignation(music.DesignationOf(true, cur.Designation), music.Designation(*patch.Designation), stale)
			if err != nil {
				return music.Track{}, err // ErrConflict wrapping the cell's refusal when stale
			}
			u.Designation = music.Designation(to)
		} else if stale {
			return music.Track{}, music.ErrConflict // no designation event: no cell of this machine
		}
		if patch.ReleasePrecision != nil {
			// BUG(port): the CHECK of music_tracks.release_precision fails on the
			// write when a matched revision carries a non-stored spelling; nothing
			// is written (row music/track-release-precision-invalid, amendment 438).
			switch u.ReleasePrecision {
			case "unknown", "year", "month", "day":
			default:
				return music.Track{}, music.ErrReleasePrecision
			}
		}
		var artistNames, albumArtistNames []string
		if patch.Artists != nil {
			artistNames = music.NormalizeCredits(*patch.Artists)
			u.ArtistName = music.First(artistNames)
		}
		if patch.AlbumArtists != nil {
			albumArtistNames = music.NormalizeCredits(*patch.AlbumArtists)
			u.AlbumArtistName = music.First(albumArtistNames)
		}
		n, err := updateTrackRow(tx, updateTrackRowParams{
			TrackID: idParam(track), OwnerID: int64(user), Revision: revision, Designation: string(u.Designation),
			AlbumID: optID(u.Album), Title: u.Title, AlbumTitle: u.AlbumTitle, ArtistName: u.ArtistName,
			AlbumArtistName: u.AlbumArtistName, Genre: u.Genre, ReleaseDate: u.ReleaseDate, ReleasePrecision: u.ReleasePrecision,
			Edition: u.Edition, DiscNumber: u.DiscNumber, DiscTotal: u.DiscTotal, TrackNumber: u.TrackNumber,
			TrackTotal: u.TrackTotal, IsCompilation: boolInt(u.Compilation), UpdatedAt: micros(tx.Now()),
		})
		if err != nil {
			return music.Track{}, fmt.Errorf("update music track: %w", err)
		}
		if n == 0 {
			// Unreachable after the compare above: the read and the write are one
			// transaction (amendment 496, Decision, item 2 rejected).
			return music.Track{}, music.ErrConflict
		}
		text := []overrideWrite{
			{music.FieldTitle, patch.Title}, {music.FieldAlbumTitle, patch.AlbumTitle}, {music.FieldArtistName, patch.ArtistName},
			{music.FieldAlbumArtistName, patch.AlbumArtistName}, {music.FieldGenre, patch.Genre},
			{music.FieldReleaseDate, patch.ReleaseDate}, {music.FieldReleasePrec, patch.ReleasePrecision},
			{music.FieldEdition, patch.Edition}, {music.FieldDesignation, patch.Designation},
		}
		if patch.Artists != nil && patch.ArtistName == nil {
			name := u.ArtistName
			text[2].value = &name
		}
		if patch.AlbumArtists != nil && patch.AlbumArtistName == nil {
			name := u.AlbumArtistName
			text[3].value = &name
		}
		if patch.Album != nil {
			v := ""
			if !patch.Album.IsZero() {
				v = patch.Album.String()
			}
			text = append(text, overrideWrite{music.FieldAlbumID, &v})
		}
		for _, w := range text {
			if w.value == nil {
				continue
			}
			v := strings.TrimSpace(*w.value)
			var stored *string
			if v != "" {
				stored = &v
			}
			if err := upsertOverride(tx, track, w.field, stored, v != ""); err != nil {
				return music.Track{}, err
			}
		}
		for _, n := range []struct {
			field string
			value *int64
		}{{music.FieldDiscNumber, patch.DiscNumber}, {music.FieldDiscTotal, patch.DiscTotal},
			{music.FieldTrackNumber, patch.TrackNumber}, {music.FieldTrackTotal, patch.TrackTotal}} {
			if n.value == nil {
				continue
			}
			var stored *string
			if *n.value > 0 {
				s := strconv.FormatInt(*n.value, 10)
				stored = &s
			}
			if err := upsertOverride(tx, track, n.field, stored, stored != nil); err != nil {
				return music.Track{}, err
			}
		}
		if patch.Compilation != nil {
			v := "0"
			if *patch.Compilation {
				v = "1"
			}
			if err := upsertOverride(tx, track, music.FieldCompilation, &v, true); err != nil {
				return music.Track{}, err
			}
		}
		if patch.ArtistName != nil {
			if err := replaceTrackArtists(tx, user, track, []string{u.ArtistName}, nil); err != nil {
				return music.Track{}, err
			}
		}
		if patch.Artists != nil {
			if err := replaceTrackArtists(tx, user, track, artistNames, nil); err != nil {
				return music.Track{}, err
			}
		}
		if !u.Album.IsZero() {
			if patch.AlbumArtistName != nil {
				if err := replaceAlbumArtists(tx, user, u.Album, []string{u.AlbumArtistName}, nil); err != nil {
					return music.Track{}, err
				}
			}
			if patch.AlbumArtists != nil {
				if err := replaceAlbumArtists(tx, user, u.Album, albumArtistNames, nil); err != nil {
					return music.Track{}, err
				}
			}
			if patch.AlbumArtistName != nil || patch.AlbumArtists != nil {
				if err := markAlbumCreditsManual(tx, markAlbumCreditsManualParams{AlbumID: idParam(u.Album), OwnerID: int64(user),
					UpdatedAt: micros(tx.Now())}); err != nil {
					return music.Track{}, fmt.Errorf("mark album credits manual: %w", err)
				}
			}
		}
		return getTrack(tx, user, track)
	}
}

// SetDesignation is PUT /music/tracks/{id}/designation (events
// set-designation-music and set-designation-other).
func (t Tracks) SetDesignation(scope owner.Scope, track id.ID, designation string, revision int64) db.Write[music.Track] {
	return t.Update(scope, track, music.TrackPatch{Designation: &designation}, revision)
}

// AssignAlbum is PUT /music/tracks/{id}/album; the zero id clears the album.
func (t Tracks) AssignAlbum(scope owner.Scope, track, album id.ID, revision int64) db.Write[struct{}] {
	up := t.Update(scope, track, music.TrackPatch{Album: &album}, revision)
	return func(tx db.Tx) (struct{}, error) {
		_, err := up(tx)
		return struct{}{}, err
	}
}

// ResetOverrides is POST /music/tracks/{id}/reset-overrides (event
// reset-overrides): the overrides are deleted and the track is synced from its
// Asset's stored document, its designation back to music (questions.md E152).
func (Tracks) ResetOverrides(scope owner.Scope, track id.ID) db.Write[music.Track] {
	return func(tx db.Tx) (music.Track, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Track{}, err
		}
		cur, err := getTrack(tx, user, track)
		if err != nil {
			return music.Track{}, err
		}
		if _, err := music.DecideReset(music.DesignationOf(true, cur.Designation)); err != nil {
			return music.Track{}, err
		}
		if err := deleteOverrides(tx, deleteOverridesParams{TrackID: idParam(track)}); err != nil {
			return music.Track{}, fmt.Errorf("delete track overrides: %w", err)
		}
		if err := syncTrack(tx, scope, track, nil, true); err != nil {
			return music.Track{}, err
		}
		return getTrack(tx, user, track)
	}
}

// Lyrics is GET /music/tracks/{id}/lyrics: the track's lyrics, empty with
// revision 0 until one is written. The Asset must be active.
func (Tracks) Lyrics(scope owner.Scope, track id.ID) db.Read[music.Lyrics] {
	return func(q db.Query) (music.Lyrics, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Lyrics{}, err
		}
		return readLyrics(q, user, track)
	}
}

func readLyrics(q db.Query, user owner.UserID, track id.ID) (music.Lyrics, error) {
	r, err := lyricsOf(q, lyricsOfParams{TrackID: idParam(track), OwnerID: int64(user)})
	if noRows(err) {
		return music.Lyrics{}, music.ErrNotFound
	}
	return music.Lyrics{Content: r.Content, Revision: r.Revision}, err
}

// SetLyrics is PUT /music/tracks/{id}/lyrics: the content is stored when the
// revision named is the current one (0 for a track with none), which then
// advances. Content over 64 KiB or a negative revision is music.ErrInvalid,
// asked before the track is looked up.
func (Tracks) SetLyrics(scope owner.Scope, track id.ID, content string, revision int64) db.Write[music.Lyrics] {
	return func(tx db.Tx) (music.Lyrics, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Lyrics{}, err
		}
		if len(content) > music.MaxLyricsBytes || revision < 0 {
			return music.Lyrics{}, music.ErrInvalid
		}
		cur, err := readLyrics(tx, user, track)
		if err != nil {
			return music.Lyrics{}, err
		}
		if cur.Revision != revision {
			return music.Lyrics{}, music.ErrConflict
		}
		if err := writeLyrics(tx, writeLyricsParams{TrackID: idParam(track), Content: content}); err != nil {
			return music.Lyrics{}, fmt.Errorf("write track lyrics: %w", err)
		}
		return readLyrics(tx, user, track)
	}
}
