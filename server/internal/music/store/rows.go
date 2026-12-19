package store

import (
	"errors"
	"fmt"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
)

// userOf is the one owner a call of this store acts for. Every row here has an
// owner, so a scope that names none (Everyone, System, the invalid one) sees
// no row: the old queries were all owner-scoped at the query boundary
// (music.sql, "the caller never gets an unscoped music row"), and the owner
// column is bound from the scope, never from an integer of the caller's own
// (DESIGN 6.3, INV-07).
func userOf(scope owner.Scope) (owner.UserID, error) {
	u, ok := scope.User()
	if !ok {
		return 0, music.ErrAccessDenied
	}
	return u, nil
}

func idParam(i id.ID) string { return i.String() }

// optID is a nullable identifier column: NULL for the zero id.
func optID(i id.ID) *string {
	if i.IsZero() {
		return nil
	}
	v := i.String()
	return &v
}

// optText is a nullable text column: NULL for the empty string.
func optText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func parseID(s string) (id.ID, error) {
	v, err := id.Parse(s)
	if err != nil {
		return id.ID{}, fmt.Errorf("music store: bad identifier %q: %w", s, err)
	}
	return v, nil
}

func parseOptID(s *string) (id.ID, error) {
	if s == nil {
		return id.ID{}, nil
	}
	return parseID(*s)
}

func noRows(err error) bool { return errors.Is(err, db.ErrNoRows) }

func micros(t time.Time) db.Time { return db.TimeOf(t) }

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// mapRows converts the rows of a generated :many function, passing its error
// on.
func mapRows[S, D any](rows []S, err error, f func(S) D) ([]D, error) {
	if err != nil {
		return nil, err
	}
	out := make([]D, len(rows))
	for i, r := range rows {
		out[i] = f(r)
	}
	return out, nil
}

// trackOf is a track joined with its Asset, as SelectTrack reads it; every
// statement that reads a whole track (TrackPage*, AlbumTrackRows) has the same
// columns, and its row converts to this one.
func trackOf(r selectTrackRow) (music.Track, error) {
	t := music.Track{
		Owner: owner.UserID(r.OwnerID), Designation: music.Designation(r.Designation), Title: r.Title,
		AlbumTitle: r.AlbumTitle, ArtistName: r.ArtistName, AlbumArtistName: r.AlbumArtistName, Genre: r.Genre,
		ReleaseDate: r.ReleaseDate, ReleasePrecision: r.ReleasePrecision, Edition: r.Edition,
		ReleaseIdentifier: r.ReleaseIdentifier, DiscNumber: r.DiscNumber, DiscTotal: r.DiscTotal,
		TrackNumber: r.TrackNumber, TrackTotal: r.TrackTotal, Compilation: r.IsCompilation != 0,
		ExtractedSourceRevision: r.ExtractedSourceRevision, Revision: r.Revision, OriginalFilename: r.OriginalFilename,
		MimeType: r.MimeType, Duration: r.Duration, Lifecycle: r.LifecycleState, Liked: r.Liked != 0, Rating: r.Rating,
	}
	var err error
	if t.ID, err = parseID(r.TrackID); err != nil {
		return music.Track{}, err
	}
	if t.Album, err = parseOptID(r.AlbumID); err != nil {
		return music.Track{}, err
	}
	if r.TakenTime.Valid {
		v := r.TakenTime.Time
		t.TakenAt = &v
	}
	return t, nil
}

// tracksOf converts and enriches the rows of a statement that reads whole
// tracks.
func tracksOf(q db.Query, user owner.UserID, rows []selectTrackRow) ([]music.Track, error) {
	out := make([]music.Track, 0, len(rows))
	for _, r := range rows {
		t, err := trackOf(r)
		if err != nil {
			return nil, err
		}
		if t, err = enrich(q, user, t); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// enrich adds the credits and the overrides of a track.
func enrich(q db.Query, user owner.UserID, t music.Track) (music.Track, error) {
	credits, err := trackCredits(q, user, t.ID)
	if err != nil {
		return music.Track{}, err
	}
	overrides, err := loadOverrides(q, t.ID)
	if err != nil {
		return music.Track{}, err
	}
	t.Artists, t.Overrides = credits, overrides
	return t, nil
}

type creditRow = trackCreditRowsRow

func trackCredits(q db.Query, user owner.UserID, track id.ID) ([]music.Credit, error) {
	rows, err := trackCreditRows(q, trackCreditRowsParams{TrackID: idParam(track), OwnerID: int64(user)})
	return creditsOf(rows, err)
}

func albumCredits(q db.Query, user owner.UserID, album id.ID) ([]music.Credit, error) {
	rows, err := albumCreditRows(q, albumCreditRowsParams{AlbumID: idParam(album), OwnerID: int64(user)})
	return creditsOf(mapRows(rows, err, func(r albumCreditRowsRow) creditRow { return creditRow(r) }))
}

func creditsOf(rows []creditRow, err error) ([]music.Credit, error) {
	if err != nil {
		return nil, err
	}
	out := []music.Credit{}
	for _, r := range rows {
		v, err := parseID(r.ArtistID)
		if err != nil {
			return nil, err
		}
		out = append(out, music.Credit{Artist: v, DisplayName: r.DisplayName, Position: r.Position, Role: r.Role})
	}
	return out, nil
}

func loadOverrides(q db.Query, track id.ID) ([]music.Override, error) {
	rows, err := overrideRows(q, overrideRowsParams{TrackID: idParam(track)})
	if err != nil {
		return nil, err
	}
	out := []music.Override{}
	for _, r := range rows {
		out = append(out, music.Override{Field: r.Field, Value: r.Value, Present: r.IsPresent != 0})
	}
	return out, nil
}

// getTrack reads one track of the owner joined with its AUDIO Asset in any
// lifecycle state (GetMusicTrack), with credits and overrides.
func getTrack(q db.Query, user owner.UserID, track id.ID) (music.Track, error) {
	r, err := selectTrack(q, selectTrackParams{TrackID: idParam(track), OwnerID: int64(user)})
	if noRows(err) {
		return music.Track{}, music.ErrNotFound
	}
	if err != nil {
		return music.Track{}, err
	}
	t, err := trackOf(r)
	if err != nil {
		return music.Track{}, err
	}
	return enrich(q, user, t)
}

// expect is the optimistic-concurrency check every revisioned row shares: a
// revision of 0 or less names the current one (the old callers did the same).
func expect(current, named int64) int64 {
	if named <= 0 {
		return current
	}
	return named
}
