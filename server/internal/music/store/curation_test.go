package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
)

func TestAlbums(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	photo := w.insert(w.alice, "p.jpg", asset.Photo)
	bobPhoto := w.insert(w.bob, "q.jpg", asset.Photo)
	if _, err := do(w, albums.Create(as, music.NewAlbum{Title: "  "})); !errors.Is(err, music.ErrInvalid) {
		t.Errorf("blank title: %v", err)
	}
	if _, err := do(w, albums.Create(as, music.NewAlbum{Title: "x", ReleasePrecision: "eon"})); !errors.Is(err, music.ErrInvalid) {
		t.Errorf("bad precision: %v", err)
	}
	if _, err := do(w, albums.Create(as, music.NewAlbum{Title: "x", Cover: bobPhoto})); !errors.Is(err, music.ErrInvalid) {
		t.Errorf("another owner's cover: %v", err)
	}
	if _, err := do(w, albums.Create(as, music.NewAlbum{Title: "x", Cover: id.Nth(1234)})); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("unknown cover: %v", err)
	}
	al := must(w, albums.Create(as, music.NewAlbum{Title: " Zeta ", ReleaseDate: str(" 1999 "), ReleasePrecision: "year", Edition: " Deluxe ", Cover: photo, ArtistNames: []string{"B", "", "A"}}))
	if al.Title != "Zeta" || al.ArtistSource != "manual" || al.Cover != photo || al.Edition != "Deluxe" || al.Revision != 1 ||
		len(al.Artists) != 2 || al.Artists[0].DisplayName != "B" || al.Artists[1].Position != 2 || al.ReleaseDate == nil || *al.ReleaseDate != "1999" {
		t.Errorf("album = %+v", al)
	}
	other := must(w, albums.Create(as, music.NewAlbum{Title: "alpha"}))
	if p := view(w, albums.List(as, "", false, 0, 0)); p.Total != 2 || p.Items[0].ID != other.ID || p.Limit != music.DefaultPageSize {
		t.Errorf("list = %+v", p)
	}
	fav := must(w, albums.Update(as, al.ID, music.AlbumPatch{Favorite: func() *bool { b := true; return &b }(), Cover: &id.ID{}}, 1))
	if !fav.Favorite || fav.Revision != 2 || !fav.Cover.IsZero() {
		t.Errorf("favorite = %+v", fav)
	}
	if p := view(w, albums.List(as, "", true, 10, 0)); p.Total != 1 || p.Items[0].ID != al.ID {
		t.Errorf("favorites = %+v", p)
	}
	if p := view(w, albums.List(as, "alp", false, 10, 0)); p.Total != 1 || p.Items[0].ID != other.ID {
		t.Errorf("query = %+v", p)
	}
	if _, err := do(w, albums.Update(as, al.ID, music.AlbumPatch{Title: str("n")}, 1)); !errors.Is(err, music.ErrConflict) {
		t.Errorf("stale: %v", err)
	}
	if _, err := do(w, albums.Update(as, al.ID, music.AlbumPatch{Title: str(" ")}, 0)); !errors.Is(err, music.ErrInvalid) {
		t.Errorf("blank rename: %v", err)
	}
	named := must(w, albums.Update(as, al.ID, music.AlbumPatch{ArtistNames: &[]string{"C"}, Title: str("New")}, 0))
	if named.Title != "New" || len(named.Artists) != 1 || named.Artists[0].DisplayName != "C" || named.ArtistSource != "manual" {
		t.Errorf("renamed = %+v", named)
	}
	if _, err := look(w, albums.Get(as, id.Nth(5))); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("unknown: %v", err)
	}
}

func TestArtists(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	a, b := w.audio(w.alice, "a.mp3"), w.audio(w.alice, "b.mp3")
	w.extract(w.alice, a, doc{"artists": []string{"Ann"}, "album": "X", "release_id": "1", "album_artist": "Ann"})
	w.extract(w.alice, b, doc{"artists": []string{"ann", "Cy"}})
	p := view(w, artists.List(as, "", false, 0, 0))
	if p.Total != 2 || p.Items[0].DisplayName != "Ann" || p.Items[0].TrackCount != 2 || p.Items[0].AlbumCount != 1 || p.Items[1].TrackCount != 1 {
		t.Errorf("artists = %+v", p)
	}
	ann := p.Items[0]
	if _, err := do(w, artists.Update(as, ann.ID, music.ArtistPatch{DisplayName: str(" ")}, 0)); !errors.Is(err, music.ErrInvalid) {
		t.Errorf("blank: %v", err)
	}
	if _, err := do(w, artists.Update(as, ann.ID, music.ArtistPatch{DisplayName: str("Anna")}, 9)); !errors.Is(err, music.ErrConflict) {
		t.Errorf("stale: %v", err)
	}
	up := must(w, artists.Update(as, ann.ID, music.ArtistPatch{DisplayName: str("Anna"), Favorite: func() *bool { v := true; return &v }()}, ann.Revision))
	if up.DisplayName != "Anna" || !up.Favorite || up.Revision != ann.Revision+1 {
		t.Errorf("updated = %+v", up)
	}
	if p := view(w, artists.List(as, "", true, 10, 0)); p.Total != 1 {
		t.Errorf("favorites = %+v", p)
	}
	// A renamed artist is matched by its new name by a later sync.
	c := w.audio(w.alice, "c.mp3")
	w.extract(w.alice, c, doc{"artists": []string{"anna"}})
	if n := w.count(`SELECT COUNT(*) FROM music_artists`); n != 2 {
		t.Errorf("a same-named credit made a new artist: %d", n)
	}
}

// A page binds its limit and its offset each to its own place: with limit 2
// and offset 1 over four rows the page is the second and third rows, where a
// swapped binding (LIMIT 1 OFFSET 2) would give the third alone (DESIGN 6.2 as
// amended by 482).
func TestPagesBindLimitAndOffset(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	var albumIDs []id.ID
	for _, title := range []string{"a", "b", "c", "d"} {
		albumIDs = append(albumIDs, must(w, albums.Create(as, music.NewAlbum{Title: title})).ID)
	}
	if p := view(w, albums.List(as, "", false, 2, 1)); p.Total != 4 || len(p.Items) != 2 ||
		p.Items[0].ID != albumIDs[1] || p.Items[1].ID != albumIDs[2] || p.Limit != 2 || p.Offset != 1 {
		t.Errorf("album page = %+v", p)
	}
	for _, name := range []string{"A", "B", "C", "D"} {
		w.extract(w.alice, w.audio(w.alice, name+".mp3"), doc{"artists": []string{name}})
	}
	p := view(w, artists.List(as, "", false, 2, 1))
	if p.Total != 4 || len(p.Items) != 2 || p.Items[0].DisplayName != "B" || p.Items[1].DisplayName != "C" || p.Limit != 2 || p.Offset != 1 {
		t.Errorf("artist page = %+v", p)
	}
}

func TestPlaylists(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	ia := w.ins(w.alice, "a.mp3", asset.Audio)
	a, b, c := ia.Asset, w.audio(w.alice, "b.mp3"), w.audio(w.alice, "c.mp3")
	photo := w.insert(w.alice, "p.jpg", asset.Photo)
	if _, err := do(w, playlists.Create(as, " ", "")); !errors.Is(err, music.ErrInvalid) {
		t.Errorf("blank title: %v", err)
	}
	pl := must(w, playlists.Create(as, " Mix ", " d "))
	if pl.Title != "Mix" || pl.Description != "d" || pl.Revision != 1 || pl.EntryCount != 0 {
		t.Errorf("playlist = %+v", pl)
	}
	e1 := must(w, playlists.AddEntry(as, pl.ID, a, "k1", nil, 1))
	if e1.Position != 0 || !e1.Available || e1.TrackValue == nil || e1.SavedTitle != "a.mp3" || e1.IdempotencyKey == nil || *e1.IdempotencyKey != "k1" {
		t.Errorf("first entry = %+v", e1)
	}
	if _, err := do(w, playlists.AddEntry(as, pl.ID, b, "", nil, 1)); !errors.Is(err, music.ErrConflict) {
		t.Errorf("stale add: %v", err)
	}
	if _, err := do(w, playlists.AddEntry(as, pl.ID, photo, "", nil, 0)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("a photo: %v", err)
	}
	// The same key answers with the same entry and changes nothing.
	again := must(w, playlists.AddEntry(as, pl.ID, c, "k1", nil, 0))
	if again.ID != e1.ID || view(w, playlists.Get(as, pl.ID)).Revision != 2 {
		t.Errorf("idempotent add = %+v", again)
	}
	e2 := must(w, playlists.AddEntry(as, pl.ID, b, "", str(" saved "), 2))
	e3 := must(w, playlists.AddEntry(as, pl.ID, a, "", nil, 0))
	if e2.Position != 1 || e2.SavedTitle != "saved" || e3.Position != 2 || e3.Track != a {
		t.Errorf("entries = %+v %+v", e2, e3)
	}
	// Reorder: every entry once, positions a permutation of 0..n-1.
	bad := [][]music.EntryPosition{
		{{Entry: e1.ID, Position: 0}},
		{{Entry: e1.ID, Position: 0}, {Entry: e2.ID, Position: 0}, {Entry: e3.ID, Position: 1}},
		{{Entry: e1.ID, Position: 0}, {Entry: e2.ID, Position: 1}, {Entry: e3.ID, Position: 3}},
		{{Entry: e1.ID, Position: 0}, {Entry: e2.ID, Position: 1}, {Entry: "nope", Position: 2}},
		{{Entry: e1.ID, Position: 0}, {Entry: e1.ID, Position: 1}, {Entry: e3.ID, Position: 2}},
	}
	for i, p := range bad {
		if _, err := do(w, playlists.Reorder(as, pl.ID, p, 0)); !errors.Is(err, music.ErrInvalid) {
			t.Errorf("bad reorder %d: %v", i, err)
		}
	}
	rev := view(w, playlists.Get(as, pl.ID)).Revision
	must(w, playlists.Reorder(as, pl.ID, []music.EntryPosition{{Entry: e1.ID, Position: 2}, {Entry: e2.ID, Position: 0}, {Entry: e3.ID, Position: 1}}, rev))
	if _, err := do(w, playlists.Reorder(as, pl.ID, []music.EntryPosition{{Entry: e1.ID, Position: 0}, {Entry: e2.ID, Position: 1}, {Entry: e3.ID, Position: 2}}, rev)); !errors.Is(err, music.ErrConflict) {
		t.Errorf("stale reorder: %v", err)
	}
	order := func() []string {
		var out []string
		for _, e := range view(w, playlists.Entries(as, pl.ID)) {
			out = append(out, e.ID)
		}
		return out
	}
	if got := order(); got[0] != e2.ID || got[1] != e3.ID || got[2] != e1.ID {
		t.Errorf("order = %v", got)
	}
	// Removing closes the gap and moves the revision.
	rev = view(w, playlists.Get(as, pl.ID)).Revision
	if _, err := do(w, playlists.RemoveEntry(as, pl.ID, "nope", rev)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("unknown entry: %v", err)
	}
	must(w, playlists.RemoveEntry(as, pl.ID, e3.ID, rev))
	if got := view(w, playlists.Entries(as, pl.ID)); len(got) != 2 || got[0].Position != 0 || got[1].Position != 1 || got[1].ID != e1.ID {
		t.Errorf("after remove = %+v", got)
	}
	if view(w, playlists.Get(as, pl.ID)).Revision != rev+1 {
		t.Error("remove did not move the revision")
	}
	// Update.
	if _, err := do(w, playlists.Update(as, pl.ID, "T", "", 1)); !errors.Is(err, music.ErrConflict) {
		t.Errorf("stale update: %v", err)
	}
	up := must(w, playlists.Update(as, pl.ID, " T ", "", 0))
	if up.Title != "T" || up.EntryCount != 2 {
		t.Errorf("updated = %+v", up)
	}
	if got := view(w, playlists.Lookup(as, "t")); len(got) != 1 || got[0].ID != pl.ID {
		t.Errorf("lookup = %+v", got)
	}
	// It lasts as long as the tracks that are there to play; one with no
	// duration recorded leaves the sum unknown.
	setDuration := func(track id.ID, seconds any) {
		must(w, func(tx db.Tx) (struct{}, error) {
			_, err := tx.Exec("UPDATE assets SET duration = ?2 WHERE asset_id = ?1", track.String(), seconds)
			return struct{}{}, err
		})
	}
	setDuration(a, 60.5)
	setDuration(b, nil)
	if got := view(w, playlists.Get(as, pl.ID)); got.Duration != nil || got.UpdatedAt.IsZero() {
		t.Errorf("with an unknown duration = %+v", got)
	}
	setDuration(b, 100)
	if got := view(w, playlists.List(as, 10, 0)).Items[0]; got.Duration == nil || *got.Duration != 160.5 || got.EntryCount != 2 {
		t.Errorf("listed = %+v", got)
	}
	// A track that is purged leaves its entries with the title they saved.
	w.purge(ia)
	got := view(w, playlists.Entries(as, pl.ID))
	if len(got) != 2 || got[1].Available || !got[1].Track.IsZero() || got[1].SavedTitle != "a.mp3" || !got[0].Available {
		t.Errorf("after the purge = %+v", got)
	}
	must(w, playlists.Delete(as, pl.ID))
	if n := w.count(`SELECT COUNT(*) FROM music_playlist_entries`); n != 0 {
		t.Errorf("entries after the delete = %d", n)
	}
	if _, err := do(w, playlists.Delete(as, pl.ID)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}

// A refused call changes nothing (DESIGN storage rule): stale revisions,
// invalid input and unknown rows leave every music table as it was.
func TestRefusalsChangeNothing(t *testing.T) {
	w := newWorld(t)
	as := owner.Of(w.alice)
	a := w.audio(w.alice, "a.mp3")
	w.extract(w.alice, a, doc{"title": "A", "artist": "Ann", "album": "Al", "release_id": "r"})
	tr := w.track(w.alice, a)
	pl := must(w, playlists.Create(as, "P", ""))
	entry := must(w, playlists.AddEntry(as, pl.ID, a, "", nil, 0))
	artist := tr.Artists[0].Artist
	unknown := id.Nth(777)
	refusals := map[string]func() error{
		"track stale": func() error {
			_, e := do(w, tracks.Update(as, a, music.TrackPatch{Title: str("x")}, tr.Revision+5))
			return e
		},
		"track designation": func() error { _, e := do(w, tracks.SetDesignation(as, a, "podcast", 0)); return e },
		"designation stale": func() error { _, e := do(w, tracks.SetDesignation(as, a, "other", tr.Revision+5)); return e },
		"track album":       func() error { _, e := do(w, tracks.Update(as, a, music.TrackPatch{Album: &unknown}, 0)); return e },
		"track precision": func() error {
			_, e := do(w, tracks.Update(as, a, music.TrackPatch{Title: str("x"), ReleasePrecision: str("century")}, 0))
			return e
		},
		"lyrics stale": func() error { _, e := do(w, tracks.SetLyrics(as, a, "x", 9)); return e },
		"album create": func() error { _, e := do(w, albums.Create(as, music.NewAlbum{Title: " "})); return e },
		"album update": func() error {
			_, e := do(w, albums.Update(as, tr.Album, music.AlbumPatch{Title: str(" ")}, 0))
			return e
		},
		"album stale": func() error {
			_, e := do(w, albums.Update(as, tr.Album, music.AlbumPatch{Title: str("x")}, 99))
			return e
		},
		"artist update": func() error {
			_, e := do(w, artists.Update(as, artist, music.ArtistPatch{DisplayName: str(" ")}, 0))
			return e
		},
		"artist stale": func() error {
			_, e := do(w, artists.Update(as, artist, music.ArtistPatch{DisplayName: str("x")}, 99))
			return e
		},
		"pl update stale": func() error { _, e := do(w, playlists.Update(as, pl.ID, "x", "", 99)); return e },
		"pl update empty": func() error { _, e := do(w, playlists.Update(as, pl.ID, " ", "", 0)); return e },
		"add stale":       func() error { _, e := do(w, playlists.AddEntry(as, pl.ID, a, "", nil, 99)); return e },
		"remove stale":    func() error { _, e := do(w, playlists.RemoveEntry(as, pl.ID, entry.ID, 99)); return e },
		"remove unknown":  func() error { _, e := do(w, playlists.RemoveEntry(as, pl.ID, id.Nth(888).String(), 0)); return e },
		"reorder stale": func() error {
			_, e := do(w, playlists.Reorder(as, pl.ID, []music.EntryPosition{{Entry: entry.ID, Position: 0}}, 99))
			return e
		},
		"reorder bad":    func() error { _, e := do(w, playlists.Reorder(as, pl.ID, nil, 0)); return e },
		"session expire": func() error { _, e := do(w, sessions.Expire(as, unknown)); return e },
	}
	for name, call := range refusals {
		before := w.snapshot()
		if err := call(); err == nil {
			t.Errorf("%s: was served", name)
		}
		if after := w.snapshot(); after != before {
			t.Errorf("%s: a refused call changed the catalog", name)
		}
	}
}
