package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/store"
)

func TestPlaybackSessions(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	ia := w.ins(w.alice, "a.mp3", asset.Audio)
	b, c := w.audio(w.alice, "b.mp3"), w.audio(w.alice, "c.mp3")
	w.extract(w.alice, ia.Asset, doc{"title": "A", "album": "Al", "release_id": "r", "track_number": 1, "disc_number": 1})
	w.extract(w.alice, b, doc{"title": "B", "album": "Al", "release_id": "r", "track_number": 2, "disc_number": 1})
	w.extract(w.alice, c, doc{"title": "C"})
	album := w.track(w.alice, b).Album
	pl := must(w, playlists.Create(as, "P", ""))
	must(w, playlists.AddEntry(as, pl.ID, c, "", nil, 0))
	must(w, playlists.AddEntry(as, pl.ID, ia.Asset, "", nil, 0))

	// An album source snapshots its active tracks in order, and its revision is the album's.
	s := must(w, sessions.Create(as, music.PlaybackSource{Kind: " Album ", ID: album.String()}))
	if s.TotalEntries != 2 || s.SourceKind != "album" || s.Status != "active" || s.SourceID != album.String() ||
		!s.ExpiresAt.Equal(w.now.Add(30*time.Minute)) || s.SourceRevision != view(w, albums.Get(as, album)).Revision {
		t.Errorf("album session = %+v", s)
	}
	page := view(w, sessions.Entries(as, s.ID, 0, 0, w.now))
	if page.Total != 2 || page.Limit != music.DefaultPageSize || len(page.Items) != 2 || page.Items[0].Track != ia.Asset ||
		page.Items[0].TrackTitle != "A" || !page.Items[0].Available || page.Items[1].Sequence != 1 || page.Items[0].MimeType != "audio/mpeg" {
		t.Errorf("entries = %+v", page)
	}
	// A query source takes the owner's tracks in list order; the id is the query text.
	q := must(w, sessions.Create(as, music.PlaybackSource{Kind: "query", Query: "mp3", Sort: "title"}))
	if q.TotalEntries != 3 || q.SourceID != "mp3" {
		t.Errorf("query session = %+v", q)
	}
	qp := view(w, sessions.Entries(as, q.ID, 2, 2, w.now))
	if qp.Total != 3 || len(qp.Items) != 1 || qp.Items[0].Sequence != 2 || qp.Items[0].TrackTitle != "C" {
		t.Errorf("second page = %+v", qp)
	}
	if l := must(w, sessions.Create(as, music.PlaybackSource{Kind: "liked"})); l.TotalEntries != 0 {
		t.Errorf("liked = %+v", l)
	}
	// A playlist source keeps an entry whose track is gone, with its saved title, unavailable.
	pls := must(w, sessions.Create(as, music.PlaybackSource{Kind: "playlist", ID: pl.ID.String()}))
	w.purge(ia)
	pp := view(w, sessions.Entries(as, pls.ID, 10, 0, w.now))
	if pp.Total != 2 || pp.Items[0].SourceEntry == "" || pp.Items[1].Available || !pp.Items[1].Track.IsZero() || pp.Items[1].SavedTitle != "A" || !pp.Items[0].Available {
		t.Errorf("playlist entries = %+v", pp)
	}
	// A refused source writes nothing.
	before := w.count(`SELECT COUNT(*) FROM music_playback_sessions`)
	for name, src := range map[string]music.PlaybackSource{
		"kind":     {Kind: "radio"},
		"album id": {Kind: "album", ID: "nope"},
		"nil id":   {Kind: "album", ID: id.ID{}.String()},
		"playlist": {Kind: "playlist", ID: ""},
	} {
		if _, err := do(w, sessions.Create(as, src)); !errors.Is(err, music.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := do(w, sessions.Create(as, music.PlaybackSource{Kind: "album", ID: id.Nth(4321).String()})); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("unknown album: %v", err)
	}
	if after := w.count(`SELECT COUNT(*) FROM music_playback_sessions`); after != before {
		t.Errorf("refused sources wrote %d sessions", after-before)
	}

	// Expiry: lapsed exactly at the TTL (no write), expired by the delete, and the delete repeats.
	if _, err := look(w, sessions.Entries(as, s.ID, 10, 0, w.now.Add(30*time.Minute-time.Microsecond))); err != nil {
		t.Errorf("just before the TTL: %v", err)
	}
	if _, err := look(w, sessions.Entries(as, s.ID, 10, 0, w.now.Add(30*time.Minute))); !errors.Is(err, music.ErrPlaybackExpired) {
		t.Errorf("at the TTL: %v", err)
	}
	if st := w.count(`SELECT COUNT(*) FROM music_playback_sessions WHERE status = 'active'`); st != before {
		t.Errorf("a lapse was written back: %d active of %d", st, before)
	}
	if _, err := do(w, sessions.Expire(as, q.ID)); err != nil {
		t.Fatal(err)
	}
	if _, err := look(w, sessions.Entries(as, q.ID, 10, 0, w.now)); !errors.Is(err, music.ErrPlaybackExpired) {
		t.Errorf("after the delete: %v", err)
	}
	if _, err := do(w, sessions.Expire(as, q.ID)); err != nil {
		t.Errorf("second delete: %v", err)
	}
	// The other sessions are untouched, and an unknown one is not found.
	if _, err := look(w, sessions.Entries(as, pls.ID, 10, 0, w.now)); err != nil {
		t.Errorf("another session: %v", err)
	}
	if _, err := do(w, sessions.Expire(as, id.Nth(777))); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
	// A lapsed session may still be deleted.
	w.tick(time.Hour)
	if _, err := do(w, sessions.Expire(as, s.ID)); err != nil {
		t.Errorf("expire of a lapsed session: %v", err)
	}
}

func TestApplyAgentPlaylist(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	a, b, c := w.audio(w.alice, "a.mp3"), w.audio(w.alice, "b.mp3"), w.audio(w.alice, "c.mp3")
	eff := id.Nth(88)
	bad := map[string]store.AgentPlaylist{
		"none":      {Effect: eff, Title: "T"},
		"duplicate": {Effect: eff, Title: "T", Tracks: []id.ID{a, a}},
		"title":     {Effect: eff, Title: " ", Tracks: []id.ID{a}},
	}
	for name, ap := range bad {
		if _, err := do(w, playlists.ApplyAgent(as, ap)); !errors.Is(err, music.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := do(w, playlists.ApplyAgent(as, store.AgentPlaylist{Effect: eff, Title: "T", Tracks: []id.ID{a, id.Nth(5)}})); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("unknown track: %v", err)
	}
	if _, err := do(w, playlists.ApplyAgent(owner.Of(w.bob), store.AgentPlaylist{Effect: eff, Title: "T", Tracks: []id.ID{a}})); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("another owner's track: %v", err)
	}
	if n := w.count(`SELECT COUNT(*) FROM music_playlists`); n != 0 {
		t.Fatalf("a refused effect wrote %d playlists", n)
	}
	r := must(w, playlists.ApplyAgent(as, store.AgentPlaylist{Effect: eff, Title: " Picks ", Tracks: []id.ID{b, a}}))
	if r.Added != 2 || r.Playlist != music.DeriveID(eff, "music-playlist") {
		t.Errorf("applied = %+v", r)
	}
	pl := view(w, playlists.Get(as, r.Playlist))
	entries := view(w, playlists.Entries(as, r.Playlist))
	if pl.Title != "Picks" || pl.Revision != 2 || len(entries) != 2 || entries[0].Track != b || entries[1].Track != a || entries[0].ID != music.DeriveID(eff, "entry:0").String() {
		t.Errorf("playlist = %+v, entries = %+v", pl, entries)
	}
	// The same effect cannot make its playlist twice.
	if _, err := do(w, playlists.ApplyAgent(as, store.AgentPlaylist{Effect: eff, Title: "Picks", Tracks: []id.ID{b}})); !errors.Is(err, music.ErrConflict) {
		t.Errorf("replayed effect: %v", err)
	}
	// Adding to a target needs its revision; skipping existing leaves the entries alone.
	eff2 := id.Nth(89)
	if _, err := do(w, playlists.ApplyAgent(as, store.AgentPlaylist{Effect: eff2, Target: r.Playlist, Revision: 1, Tracks: []id.ID{c}})); !errors.Is(err, music.ErrConflict) {
		t.Errorf("stale target: %v", err)
	}
	add := must(w, playlists.ApplyAgent(as, store.AgentPlaylist{Effect: eff2, Target: r.Playlist, Revision: 2, SkipExisting: true, Tracks: []id.ID{a, c}}))
	if add.Added != 1 || add.Playlist != r.Playlist {
		t.Errorf("add = %+v", add)
	}
	entries = view(w, playlists.Entries(as, r.Playlist))
	if len(entries) != 3 || entries[2].Track != c || entries[2].Position != 3 || view(w, playlists.Get(as, r.Playlist)).Revision != 3 {
		t.Errorf("entries = %+v", entries)
	}
	none := must(w, playlists.ApplyAgent(as, store.AgentPlaylist{Effect: id.Nth(90), Target: r.Playlist, Revision: 3, SkipExisting: true, Tracks: []id.ID{a}}))
	if none.Added != 0 || view(w, playlists.Get(as, r.Playlist)).Revision != 3 {
		t.Errorf("nothing to add moved the revision: %+v", none)
	}
}
