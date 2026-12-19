package compose

import (
	"fmt"

	"lumilio.dev/server/internal/agent"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// MusicSearchLimit is the old statement's LIMIT 2001: one more than the
// tracks a search keeps, so a cut is seen (core/music.go SearchMusic).
const MusicSearchLimit = 2001

// MusicFilter is the conditions of search_music the statement reads (the old
// core.MusicSearch without its selection fields).
type MusicFilter struct {
	Query, Artist, ExcludeArtist, Genre string
	LikedOnly                           bool
	MinRating                           int
	MissingCover, MissingLyrics         bool
}

// MusicTrack is an owner-visible music track as the agent selects and shows
// it (the old core.MusicTrack).
type MusicTrack struct {
	ID               id.ID
	Title            string
	ArtistName       string
	AlbumTitle       string
	Genre            string
	Duration         *float64 // nil when unknown
	Rating           *int64
	Liked            bool
	OriginalFilename string
	MimeType         string
}

// SearchMusic is the block SearchAgentMusic (music.sql:574): the user's live
// tracks that match f, by lower-cased title then track id, at most
// MusicSearchLimit. A non-nil scope is authorized as a whole first and limits
// the tracks to its members (core/music.go:66-74).
func SearchMusic(sc owner.Scope, f MusicFilter, scope []id.ID) db.Read[[]MusicTrack] {
	return func(q db.Query) ([]MusicTrack, error) {
		user, err := userOf(sc)
		if err != nil {
			return nil, err
		}
		if scope != nil {
			if _, err := (agentstore.Membership{}).Authorized(sc, scope)(q); err != nil {
				return nil, err
			}
		}
		return searchAgentMusic(q, user, f, scope)
	}
}

func flag(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func searchAgentMusic(q db.Query, user owner.UserID, f MusicFilter, scope []id.ID) ([]MusicTrack, error) {
	// sqlc:unsupported json_each the scope is a json_each table of the ids
	rows := q.Rows(`WITH scope_params AS (SELECT CAST(?1 AS TEXT) AS ids)
SELECT mt.track_id, mt.title, mt.artist_name, mt.album_title, mt.genre,
       a.duration, a.rating, a.liked, a.original_filename, a.mime_type
FROM music_tracks mt JOIN assets a ON a.asset_id = mt.track_id
WHERE mt.owner_id = ?2 AND a.owner_id = ?2
 AND a.type = 'AUDIO' AND a.lifecycle_state = 'active'
 AND (?3 = '' OR mt.title LIKE '%' || ?3 || '%'
      OR mt.artist_name LIKE '%' || ?3 || '%' OR mt.album_title LIKE '%' || ?3 || '%')
 AND (?4 = '' OR mt.artist_name LIKE '%' || ?4 || '%')
 AND (?5 = '' OR mt.artist_name NOT LIKE '%' || ?5 || '%')
 AND (?6 = '' OR mt.genre LIKE '%' || ?6 || '%')
 AND (?7 = 0 OR a.liked = 1)
 AND (?8 = 0 OR a.rating >= ?8)
 AND (?9 = 0 OR NOT EXISTS (SELECT 1 FROM thumbnails t WHERE t.asset_id = mt.track_id AND t.size = 'medium'))
 AND (?10 = 0 OR NOT EXISTS (SELECT 1 FROM music_track_lyrics l WHERE l.track_id = mt.track_id AND trim(l.content) <> ''))
 AND (?11 = 0 OR mt.track_id IN (SELECT CAST(value AS TEXT) FROM json_each((SELECT ids FROM scope_params))))
ORDER BY lower(mt.title), mt.track_id
LIMIT 2001`, db.IDsParam(scope), int64(user), f.Query, f.Artist, f.ExcludeArtist, f.Genre, flag(f.LikedOnly),
		int64(f.MinRating), flag(f.MissingCover), flag(f.MissingLyrics), flag(scope != nil))
	out := []MusicTrack{}
	err := each(rows, func() error {
		var t MusicTrack
		var s string
		var title, artist, album, genre *string
		var liked int64
		if err := rows.Scan(&s, &title, &artist, &album, &genre, &t.Duration, &t.Rating, &liked, &t.OriginalFilename, &t.MimeType); err != nil {
			return err
		}
		v, err := parseID(s)
		if err != nil {
			return err
		}
		t.ID, t.Liked = v, liked == 1
		t.Title, t.ArtistName, t.AlbumTitle, t.Genre = deref(title), deref(artist), deref(album), deref(genre)
		out = append(out, t)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("search music: %w", err)
	}
	return out, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// MusicTracks is the old MusicTracks (core/music.go:146-158): a selection of
// at most agent.MaxMusicSelection members, authorized as a whole, every one a
// live track of the user, in the selection's order; a member that is not is
// agent.ErrNotFound.
func MusicTracks(sc owner.Scope, ids []id.ID) db.Read[[]MusicTrack] {
	return func(q db.Query) ([]MusicTrack, error) {
		if len(ids) > agent.MaxMusicSelection {
			return nil, fmt.Errorf("%w: music snapshot too large", agent.ErrInvalid)
		}
		scope := append([]id.ID{}, ids...)
		rows, err := SearchMusic(sc, MusicFilter{}, scope)(q)
		if err != nil {
			return nil, err
		}
		byID := make(map[id.ID]MusicTrack, len(rows))
		for _, t := range rows {
			byID[t.ID] = t
		}
		out := make([]MusicTrack, 0, len(ids))
		for _, a := range ids {
			if t, ok := byID[a]; ok {
				out = append(out, t)
			}
		}
		if len(out) != len(ids) {
			return nil, fmt.Errorf("%w: a selection member is not a live track", agent.ErrNotFound)
		}
		return out, nil
	}
}
