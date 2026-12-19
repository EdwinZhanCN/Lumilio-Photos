package store

import (
	"fmt"
	"strings"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
)

// PlaybackSessions is the only writer of music_playback_sessions and
// music_playback_entries: machine music-playback-session. A session is a
// bounded snapshot of a source, valid for 30 minutes; nothing purges it
// afterwards (questions.md E145).
type PlaybackSessions struct{}

type playbackItem struct {
	track       id.ID
	sourceEntry string
	saved       string
}

// queryItems are the tracks a query or liked source snapshots, in the order of
// the track list; more than a session holds is music.ErrPlaybackTooLarge,
// asked of the count before any row is read.
func queryItems(q db.Query, user owner.UserID, src music.PlaybackSource, liked bool) ([]playbackItem, error) {
	count, err := countTracks(q, countTracksParams{OwnerID: int64(user), Query: src.Query, LikedOnly: boolInt(liked), Artist: src.Artist})
	if err != nil {
		return nil, err
	}
	if err := music.CheckPlaybackSize(count.Total); err != nil {
		return nil, err
	}
	rows, err := tracksForQuery(q, sortOf(src.Sort), queryTracksParams{OwnerID: int64(user), Query: src.Query,
		LikedOnly: boolInt(liked), Artist: src.Artist})
	if err != nil {
		return nil, err
	}
	var items []playbackItem
	for _, r := range rows {
		t, err := parseID(r.TrackID)
		if err != nil {
			return nil, err
		}
		items = append(items, playbackItem{track: t, saved: r.Title})
	}
	return items, nil
}

// tracksForQuery runs the QueryTracks statement of the sort: one statement per
// order, since sqlc reports no parameter of an ORDER BY (queries.sql).
func tracksForQuery(q db.Query, sort string, p queryTracksParams) ([]queryTracksRow, error) {
	switch sort {
	case "title":
		rows, err := queryTracksByTitle(q, queryTracksByTitleParams(p))
		return mapRows(rows, err, func(r queryTracksByTitleRow) queryTracksRow { return queryTracksRow(r) })
	case "artist":
		rows, err := queryTracksByArtist(q, queryTracksByArtistParams(p))
		return mapRows(rows, err, func(r queryTracksByArtistRow) queryTracksRow { return queryTracksRow(r) })
	case "album":
		rows, err := queryTracksByAlbum(q, queryTracksByAlbumParams(p))
		return mapRows(rows, err, func(r queryTracksByAlbumRow) queryTracksRow { return queryTracksRow(r) })
	case "track":
		rows, err := queryTracksByTrack(q, queryTracksByTrackParams(p))
		return mapRows(rows, err, func(r queryTracksByTrackRow) queryTracksRow { return queryTracksRow(r) })
	}
	return queryTracks(q, p)
}

func parseSourceID(kind, raw string) (id.ID, error) {
	v, err := id.Parse(strings.TrimSpace(raw))
	if err != nil || v.IsZero() {
		return id.ID{}, fmt.Errorf("%w: %s source id is invalid", music.ErrInvalid, kind)
	}
	return v, nil
}

// Create is POST /music/playback-sessions: the source is read now, once, into
// a session of at most 10000 entries that expires 30 minutes later (event
// CreateAnother; other sessions are untouched). A query or liked source
// snapshots the owner's tracks, an album its active tracks in order, a
// playlist its entries (an entry whose track is gone is kept with its saved
// title). The snapshot's revision is the album's or playlist's, or the instant
// for a query.
func (PlaybackSessions) Create(scope owner.Scope, src music.PlaybackSource) db.Write[music.PlaybackSession] {
	return func(tx db.Tx) (music.PlaybackSession, error) {
		user, err := userOf(scope)
		if err != nil {
			return music.PlaybackSession{}, err
		}
		kind := strings.ToLower(strings.TrimSpace(src.Kind))
		var (
			items    []playbackItem
			revision int64
		)
		switch kind {
		case "query", "liked":
			if items, err = queryItems(tx, user, src, src.LikedOnly || kind == "liked"); err != nil {
				return music.PlaybackSession{}, err
			}
			revision = tx.Now().UnixMicro()
		case "album":
			aid, err := parseSourceID(kind, src.ID)
			if err != nil {
				return music.PlaybackSession{}, err
			}
			al, err := loadAlbum(tx, user, aid)
			if err != nil {
				return music.PlaybackSession{}, err
			}
			revision = al.Revision
			for _, t := range al.Tracks {
				items = append(items, playbackItem{track: t.ID, saved: t.Title})
			}
		case "playlist":
			pid, err := parseSourceID(kind, src.ID)
			if err != nil {
				return music.PlaybackSession{}, err
			}
			pl, err := getPlaylist(tx, user, pid)
			if err != nil {
				return music.PlaybackSession{}, err
			}
			rows, err := listEntryRows(tx, user, pid)
			if err != nil {
				return music.PlaybackSession{}, err
			}
			revision = pl.Revision
			for _, r := range rows {
				items = append(items, playbackItem{track: r.entry.Track, sourceEntry: r.entry.ID, saved: r.entry.SavedTitle})
			}
		default:
			return music.PlaybackSession{}, fmt.Errorf("%w: playback source kind is invalid", music.ErrInvalid)
		}
		if err := music.CheckPlaybackSize(int64(len(items))); err != nil {
			return music.PlaybackSession{}, err
		}
		sourceID := strings.TrimSpace(src.ID)
		if kind == "query" && sourceID == "" {
			sourceID = strings.TrimSpace(src.Query)
		}
		// The POST's own session is stepped from (none) (amendment 537).
		to, err := music.DecideCreate()
		if err != nil {
			return music.PlaybackSession{}, err
		}
		status, err := music.StoredStatus(to)
		if err != nil {
			return music.PlaybackSession{}, err
		}
		s := music.PlaybackSession{ID: tx.NewID(), Owner: user, SourceKind: kind, SourceID: sourceID, SourceRevision: revision,
			Status: status, ExpiresAt: music.ExpiryOf(tx.Now()).UTC().Truncate(time.Microsecond), TotalEntries: int64(len(items))}
		if err := createSession(tx, createSessionParams{SessionID: idParam(s.ID), OwnerID: int64(user), SourceKind: kind,
			SourceID: sourceID, SourceRevision: revision, Status: status, ExpiresAt: micros(s.ExpiresAt), CreatedAt: micros(tx.Now())}); err != nil {
			return music.PlaybackSession{}, fmt.Errorf("create playback session: %w", err)
		}
		for seq, it := range items {
			if err := createPlaybackEntry(tx, createPlaybackEntryParams{EntryID: tx.NewID().String(), SessionID: idParam(s.ID),
				Sequence: int64(seq), TrackID: optID(it.track), SourceEntryID: optText(it.sourceEntry), SavedTitle: it.saved}); err != nil {
				return music.PlaybackSession{}, fmt.Errorf("create playback entry: %w", err)
			}
		}
		return s, nil
	}
}

type sessionRow struct {
	found   bool
	status  string
	expires time.Time
}

// state is the session's state at now; an id with no row of the owner is
// (none) (amendment 537).
func (r sessionRow) state(now time.Time) music.SessionState {
	return music.SessionOf(r.found, r.status, r.expires, now)
}

// getSession reads the owner's session; no row is not an error here but the
// state (none), whose cell answers (amendment 537).
func getSession(q db.Query, user owner.UserID, session id.ID) (sessionRow, error) {
	row, err := selectSession(q, selectSessionParams{SessionID: idParam(session), OwnerID: int64(user)})
	if noRows(err) {
		return sessionRow{}, nil
	}
	if err != nil {
		return sessionRow{}, fmt.Errorf("read playback session: %w", err)
	}
	return sessionRow{found: true, status: row.Status, expires: row.ExpiresAt.Time}, nil
}

// Entries is GET /music/playback-sessions/{id}/entries (event ListEntries): a
// page of the snapshot with each track as it is now. A session that is lapsed,
// expired or deleted is music.ErrPlaybackExpired; an id that names no session
// of the owner is the (none) row's refusal, music.ErrNotFound. now is the instant the answer is for.
func (PlaybackSessions) Entries(scope owner.Scope, session id.ID, limit, offset int, now time.Time) db.Read[music.Page[music.PlaybackEntry]] {
	return func(q db.Query) (music.Page[music.PlaybackEntry], error) {
		user, err := userOf(scope)
		if err != nil {
			return music.Page[music.PlaybackEntry]{}, err
		}
		limit, offset = music.ClampPage(limit, offset)
		cur, err := getSession(q, user, session)
		if err != nil {
			return music.Page[music.PlaybackEntry]{}, err
		}
		if err := music.DecideList(cur.state(now)); err != nil {
			return music.Page[music.PlaybackEntry]{}, err
		}
		rows, err := playbackEntryPage(q, playbackEntryPageParams{SessionID: idParam(session), OwnerID: int64(user),
			Limit: int64(limit), Offset: int64(offset)})
		if err != nil {
			return music.Page[music.PlaybackEntry]{}, err
		}
		deref := func(s *string) string {
			if s == nil {
				return ""
			}
			return *s
		}
		items := []music.PlaybackEntry{}
		for _, r := range rows {
			e := music.PlaybackEntry{ID: r.EntryID, Sequence: r.Sequence, SavedTitle: r.SavedTitle, Duration: r.Duration}
			if e.Track, err = parseOptID(r.TrackID); err != nil {
				return music.Page[music.PlaybackEntry]{}, err
			}
			e.SourceEntry = deref(r.SourceEntryID)
			e.TrackTitle, e.TrackArtist, e.TrackAlbum, e.MimeType = deref(r.Title), deref(r.ArtistName), deref(r.AlbumTitle), deref(r.MimeType)
			e.Available = r.TrackID != nil && e.TrackTitle != "" && r.LifecycleState != nil && *r.LifecycleState == "active"
			items = append(items, e)
		}
		count, err := countPlaybackEntries(q, countPlaybackEntriesParams{SessionID: idParam(session), OwnerID: int64(user)})
		if err != nil {
			return music.Page[music.PlaybackEntry]{}, err
		}
		total := count.Total
		return music.Page[music.PlaybackEntry]{Items: items, Total: total, Offset: offset, Limit: limit}, nil
	}
}

// Expire is DELETE /music/playback-sessions/{id} (event ExpireRequest): the
// session takes the state its cell names (expired whatever it was), and the
// call is repeatable. An id that names no session of the owner is the (none)
// row's refusal, music.ErrNotFound (amendment 537). music.DecideExpire says
// whether a row is written (amendment 442); a target that is not a stored
// status is ErrTarget.
func (PlaybackSessions) Expire(scope owner.Scope, session id.ID) db.Write[struct{}] {
	return func(tx db.Tx) (struct{}, error) {
		user, err := userOf(scope)
		if err != nil {
			return struct{}{}, err
		}
		cur, err := getSession(tx, user, session)
		if err != nil {
			return struct{}{}, err
		}
		to, write, err := music.DecideExpire(cur.state(tx.Now()))
		if err != nil || !write {
			return struct{}{}, err
		}
		status, err := music.StoredStatus(to)
		if err != nil {
			return struct{}{}, err
		}
		if err := expireSession(tx, expireSessionParams{SessionID: idParam(session), OwnerID: int64(user), Status: status, UpdatedAt: micros(tx.Now())}); err != nil {
			return struct{}{}, fmt.Errorf("expire playback session: %w", err)
		}
		return struct{}{}, nil
	}
}
