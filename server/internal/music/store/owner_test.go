package store_test

import (
	"errors"
	"maps"
	"slices"
	"testing"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/store"
)

// TestOwnerScope reads and writes as two owners (INV-07): every function of
// the store, called with the other owner's scope, with the invalid scope, with
// Everyone or with System, finds nothing of the owner's and changes nothing.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	a := w.audio(w.alice, "a.mp3")
	w.extract(w.alice, a, doc{"title": "A", "artist": "Ann", "album": "Al", "release_id": "r"})
	tr := w.track(w.alice, a)
	pl := must(w, playlists.Create(as, "P", ""))
	entry := must(w, playlists.AddEntry(as, pl.ID, a, "", nil, 0))
	sess := must(w, sessions.Create(as, music.PlaybackSource{Kind: "query"}))
	artist := tr.Artists[0].Artist
	before := w.snapshot()

	for _, sc := range []owner.Scope{owner.Of(w.bob), {}, owner.Everyone(), owner.System()} {
		denied := map[string]error{
			"track get":    func() error { _, e := look(w, tracks.Get(sc, a)); return e }(),
			"track list":   func() error { p, e := look(w, tracks.List(sc, store.TrackQuery{})); return emptyOr(e, p.Total) }(),
			"update":       func() error { _, e := do(w, tracks.Update(sc, a, music.TrackPatch{Title: str("x")}, 0)); return e }(),
			"designation":  func() error { _, e := do(w, tracks.SetDesignation(sc, a, "other", 0)); return e }(),
			"assign album": func() error { _, e := do(w, tracks.AssignAlbum(sc, a, tr.Album, 0)); return e }(),
			"reset":        func() error { _, e := do(w, tracks.ResetOverrides(sc, a)); return e }(),
			"lyrics get":   func() error { _, e := look(w, tracks.Lyrics(sc, a)); return e }(),
			"lyrics set":   func() error { _, e := do(w, tracks.SetLyrics(sc, a, "x", 0)); return e }(),
			"album get":    func() error { _, e := look(w, albums.Get(sc, tr.Album)); return e }(),
			"album list":   func() error { p, e := look(w, albums.List(sc, "", false, 10, 0)); return emptyOr(e, p.Total) }(),
			"album update": func() error {
				_, e := do(w, albums.Update(sc, tr.Album, music.AlbumPatch{Title: str("x")}, 0))
				return e
			}(),
			"artist get":  func() error { _, e := look(w, artists.Get(sc, artist)); return e }(),
			"artist list": func() error { p, e := look(w, artists.List(sc, "", false, 10, 0)); return emptyOr(e, p.Total) }(),
			"artist upd": func() error {
				_, e := do(w, artists.Update(sc, artist, music.ArtistPatch{DisplayName: str("x")}, 0))
				return e
			}(),
			"pl get":    func() error { _, e := look(w, playlists.Get(sc, pl.ID)); return e }(),
			"pl list":   func() error { p, e := look(w, playlists.List(sc, 10, 0)); return emptyOr(e, p.Total) }(),
			"pl lookup": func() error { p, e := look(w, playlists.Lookup(sc, "")); return emptyOr(e, int64(len(p))) }(),
			"pl update": func() error { _, e := do(w, playlists.Update(sc, pl.ID, "x", "", 0)); return e }(),
			"pl delete": func() error { _, e := do(w, playlists.Delete(sc, pl.ID)); return e }(),
			"entries":   func() error { _, e := look(w, playlists.Entries(sc, pl.ID)); return e }(),
			"add":       func() error { _, e := do(w, playlists.AddEntry(sc, pl.ID, a, "", nil, 0)); return e }(),
			"remove":    func() error { _, e := do(w, playlists.RemoveEntry(sc, pl.ID, entry.ID, 0)); return e }(),
			"reorder": func() error {
				_, e := do(w, playlists.Reorder(sc, pl.ID, []music.EntryPosition{{Entry: entry.ID, Position: 0}}, 0))
				return e
			}(),
			"agent": func() error {
				_, e := do(w, playlists.ApplyAgent(sc, store.AgentPlaylist{Effect: id.Nth(5), Title: "x", Tracks: []id.ID{a}}))
				return e
			}(),
			"session create": func() error {
				_, e := do(w, sessions.Create(sc, music.PlaybackSource{Kind: "album", ID: tr.Album.String()}))
				return e
			}(),
			"session entries": func() error { _, e := look(w, sessions.Entries(sc, sess.ID, 10, 0, w.now)); return e }(),
			"session expire":  func() error { _, e := do(w, sessions.Expire(sc, sess.ID)); return e }(),
		}
		if _, user := sc.User(); !user {
			// Creating a row needs a user to own it.
			denied["album create"] = func() error { _, e := do(w, albums.Create(sc, music.NewAlbum{Title: "x"})); return e }()
			denied["pl create"] = func() error { _, e := do(w, playlists.Create(sc, "x", "")); return e }()
		}
		if !sc.IsEveryone() && !sc.IsSystem() {
			// Everyone and System see every owner, which is what a sync composed
			// by the pipeline runs under.
			denied["sync"] = func() error { _, e := do(w, store.SyncTrack(sc, a, nil)); return e }()
		}
		for name, err := range denied {
			if err == nil {
				t.Errorf("scope %v: %s was served", sc, name)
			} else if !errors.Is(err, music.ErrNotFound) && !errors.Is(err, music.ErrAccessDenied) {
				t.Errorf("scope %v: %s: %v", sc, name, err)
			}
		}
	}
	if after := w.snapshot(); after != before {
		t.Errorf("a refused call changed the catalog:\n%s\n%s", before, after)
	}
	// The owner still sees everything, and Bob's own rows are his alone.
	if w.track(w.alice, a).Revision != tr.Revision {
		t.Error("the owner's track changed")
	}
	bt := w.audio(w.bob, "b.mp3")
	if _, err := look(w, tracks.Get(as, bt)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("alice read bob's track: %v", err)
	}
	bobAlbum := must(w, albums.Create(owner.Of(w.bob), music.NewAlbum{Title: "Bob's"}))
	if p := view(w, albums.List(as, "", false, 10, 0)); p.Total != 1 {
		t.Errorf("alice sees %d albums", p.Total)
	}
	if _, err := do(w, tracks.Update(as, a, music.TrackPatch{Album: &bobAlbum.ID}, 0)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("alice assigned bob's album: %v", err)
	}
	if _, err := do(w, playlists.AddEntry(as, pl.ID, bt, "", nil, 0)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("alice added bob's track: %v", err)
	}
	if _, err := do(w, sessions.Create(as, music.PlaybackSource{Kind: "album", ID: bobAlbum.ID.String()})); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("alice played bob's album: %v", err)
	}
}

// emptyOr is the answer of a list under a scope that sees nothing: no error is
// fine as long as nothing is listed.
func emptyOr(err error, total int64) error {
	if err != nil {
		return err
	}
	if total != 0 {
		return nil
	}
	return music.ErrNotFound
}

// snapshot is the digest of every music table.
func (w *world) snapshot() string {
	w.t.Helper()
	out := ""
	for _, table := range slices.Sorted(maps.Keys(digestColumns)) {
		out += table + "=" + w.digest(table) + ";"
	}
	return out
}
