package compose_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/compose"
	musicstore "lumilio.dev/server/internal/music/store"
	"lumilio.dev/server/internal/pipeline"
)

var (
	albums    = compose.Albums{}
	playlists = compose.Playlists{}
)

// The automatic cover is the first of the owner's active tracks of the album
// with a medium thumbnail, by COALESCE(disc, 1), COALESCE(track, 0), track id
// (legacy: GetMusicAlbumAutomaticCover, music.sql:552-560): a track with only
// a small, large or waveform thumbnail and a trashed track are skipped; an
// explicit cover is kept; none is the zero id. Another owner's track in the
// album is a state no writer of this catalog makes (Tracks.Update refuses
// another owner's album, and no writer moves an Asset to another owner), so
// rule one-writer leaves it untested here.
func TestAlbumAutomaticCoverOrder(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	al := must(w, musicstore.Albums{}.Create(sc, music.NewAlbum{Title: "A"})).ID
	cover := func(step string, want id.ID) {
		t.Helper()
		got := view(w, albums.Get(sc, al))
		if got.Cover != want {
			t.Errorf("%s: cover %v, want %v", step, got.Cover, want)
		}
		if got.ID != al || got.Title != "A" {
			t.Errorf("%s: album %+v", step, got)
		}
	}
	cover("no tracks", id.ID{})

	noDisc := w.audio(w.alice)  // (disc none = 1, track 2)
	noTrack := w.audio(w.alice) // (disc 1, track none = 0): first of all
	disc2 := w.audio(w.alice)   // (disc 2, track 1): last
	tieA, tieB := w.audio(w.alice), w.audio(w.alice)
	w.place(w.alice, noDisc, al, nil, i64(2))
	w.place(w.alice, noTrack, al, i64(1), nil)
	w.place(w.alice, disc2, al, i64(2), i64(1))
	w.place(w.alice, tieA, al, i64(1), i64(1)) // (1, 1), broken by track id
	w.place(w.alice, tieB, al, i64(1), i64(1))
	if tieB.Asset.String() < tieA.Asset.String() {
		tieA, tieB = tieB, tieA
	}
	cover("no thumbnails", id.ID{})

	w.thumbnail(noTrack, w.alice, pipeline.Small)
	w.thumbnail(noTrack, w.alice, pipeline.Waveform)
	w.thumbnail(noTrack, w.alice, pipeline.Large)
	cover("only non-medium thumbnails", id.ID{})

	w.thumbnail(disc2, w.alice, pipeline.Medium)
	cover("disc 2 alone", disc2.Asset)
	w.thumbnail(noDisc, w.alice, pipeline.Medium)
	cover("a track of no disc is disc 1", noDisc.Asset)
	w.thumbnail(tieB, w.alice, pipeline.Medium)
	cover("track 1 before track 2", tieB.Asset)
	w.thumbnail(tieA, w.alice, pipeline.Medium)
	cover("a tie is broken by the track id", tieA.Asset)
	w.trash(tieA)
	cover("a trashed track is skipped", tieB.Asset)
	w.thumbnail(noTrack, w.alice, pipeline.Medium)
	cover("a track of no number is track 0", noTrack.Asset)

	explicit := disc2.Asset
	must(w, musicstore.Albums{}.Update(sc, al, music.AlbumPatch{Cover: &explicit}, 0))
	cover("an explicit cover is kept", disc2.Asset)
}

// The album list gives each album of the page its own cover, all in one
// snapshot; an album with an explicit cover keeps it, one without a medium
// thumbnail has none, and another owner's albums are not on the page.
func TestAlbumListCovers(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a := must(w, musicstore.Albums{}.Create(sc, music.NewAlbum{Title: "A"})).ID
	b := must(w, musicstore.Albums{}.Create(sc, music.NewAlbum{Title: "B"})).ID
	c := must(w, musicstore.Albums{}.Create(sc, music.NewAlbum{Title: "C"})).ID
	ta, tb, tc := w.audio(w.alice), w.audio(w.alice), w.audio(w.alice)
	w.place(w.alice, ta, a, nil, nil)
	w.place(w.alice, tb, b, nil, nil)
	w.place(w.alice, tc, c, nil, nil)
	w.thumbnail(ta, w.alice, pipeline.Medium)
	w.thumbnail(tb, w.alice, pipeline.Small)
	w.thumbnail(tc, w.alice, pipeline.Medium)
	explicit := ta.Asset
	must(w, musicstore.Albums{}.Update(sc, c, music.AlbumPatch{Cover: &explicit}, 0))
	must(w, musicstore.Albums{}.Create(owner.Of(w.bob), music.NewAlbum{Title: "Bob's"}))

	page := view(w, albums.List(sc, "", false, 50, 0))
	if page.Total != 3 || len(page.Items) != 3 {
		t.Fatalf("page %+v", page)
	}
	want := map[id.ID]id.ID{a: ta.Asset, b: {}, c: ta.Asset}
	for _, al := range page.Items {
		if got, ok := want[al.ID]; !ok || al.Cover != got {
			t.Errorf("album %s: cover %v, want %v", al.Title, al.Cover, got)
		}
		if al.Artists == nil {
			t.Errorf("album %s: nil credits", al.Title)
		}
	}
	window := view(w, albums.List(sc, "", false, 1, 1))
	if window.Total != 3 || len(window.Items) != 1 || window.Items[0].ID != b || !window.Items[0].Cover.IsZero() {
		t.Errorf("window %+v", window)
	}
	empty := view(w, albums.List(sc, "no such title", false, 50, 0))
	if empty.Items == nil || len(empty.Items) != 0 || empty.Total != 0 {
		t.Errorf("an empty page %+v", empty)
	}
}

// A playlist's cover is the first entry by position, then entry id, whose
// track is an active AUDIO Asset of the owner with a medium thumbnail (legacy:
// ListMusicPlaylists and GetMusicPlaylist, music.sql:392-427): an entry whose
// track is gone, trashed or without a medium thumbnail is skipped. entry_count
// counts every entry, gone tracks included. Another owner's track in the
// playlist and two entries at one position are states no writer of this
// catalog makes (AddEntry takes the owner's tracks, Reorder unique positions),
// so rule one-writer leaves them untested here.
func TestPlaylistCover(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	pl := must(w, musicstore.Playlists{}.Create(sc, "P", "")).ID
	entry := func(track id.ID) string {
		t.Helper()
		return must(w, musicstore.Playlists{}.AddEntry(sc, pl, track, "", nil, 0)).ID
	}
	cover := func(step string, want id.ID, count int64) {
		t.Helper()
		got := view(w, playlists.Get(sc, pl))
		if got.Cover != want || got.EntryCount != count {
			t.Errorf("%s: cover %v entries %d, want %v and %d", step, got.Cover, got.EntryCount, want, count)
		}
		if got.ID != pl || got.Title != "P" || got.Owner != w.alice {
			t.Errorf("%s: playlist %+v", step, got)
		}
		page := view(w, playlists.List(sc, 50, 0))
		if len(page.Items) != 1 || page.Items[0].Cover != want || page.Items[0].EntryCount != count {
			t.Errorf("%s: list %+v", step, page.Items)
		}
	}
	cover("empty", id.ID{}, 0)

	gone, trashed, plain, first, second := w.audio(w.alice), w.audio(w.alice), w.audio(w.alice), w.audio(w.alice), w.audio(w.alice)
	for _, in := range []id.ID{gone.Asset, trashed.Asset, plain.Asset, first.Asset, second.Asset} {
		entry(in)
	}
	w.thumbnail(gone, w.alice, pipeline.Medium)
	w.thumbnail(trashed, w.alice, pipeline.Medium)
	w.thumbnail(plain, w.alice, pipeline.Small)
	w.thumbnail(plain, w.alice, pipeline.Waveform)
	cover("the first entry with a medium thumbnail", gone.Asset, 5)
	w.purge(gone)
	w.trash(trashed)
	cover("gone and trashed skipped, none left", id.ID{}, 5)
	w.thumbnail(second, w.alice, pipeline.Medium)
	cover("the one with a medium thumbnail", second.Asset, 5)
	w.thumbnail(first, w.alice, pipeline.Medium)
	cover("position order", first.Asset, 5)

	// Reordered, the later entry comes first: position, not insertion.
	var order []music.EntryPosition
	for _, e := range view(w, musicstore.Playlists{}.Entries(sc, pl)) {
		pos := e.Position
		switch e.Track {
		case first.Asset:
			pos = 4
		case second.Asset:
			pos = 3
		}
		order = append(order, music.EntryPosition{Entry: e.ID, Position: pos})
	}
	must(w, musicstore.Playlists{}.Reorder(sc, pl, order, 0))
	cover("position order after a reorder", second.Asset, 5)
}

// A playlist lasts as long as the tracks that are there to play; one with no
// duration recorded leaves it unknown. It says when it last changed.
func TestPlaylistDurationAndChange(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	pl := must(w, musicstore.Playlists{}.Create(sc, "P", "")).ID
	duration := func(track id.ID, seconds any) {
		w.run(func(tx db.Tx) error {
			_, err := tx.Exec("UPDATE assets SET duration = ?2 WHERE asset_id = ?1", track.String(), seconds)
			return err
		})
	}
	lasts := func(step string, want *float64) {
		t.Helper()
		for _, got := range []compose.Playlist{view(w, playlists.Get(sc, pl)), view(w, playlists.List(sc, 50, 0)).Items[0]} {
			if (got.Duration == nil) != (want == nil) || want != nil && *got.Duration != *want {
				t.Errorf("%s: %v, want %v", step, got.Duration, want)
			}
		}
	}
	f := func(v float64) *float64 { return &v }
	lasts("empty", f(0))
	a, b, c := w.audio(w.alice), w.audio(w.alice), w.audio(w.alice)
	created := view(w, playlists.Get(sc, pl)).UpdatedAt
	w.tick(time.Second)
	for _, in := range []id.ID{a.Asset, a.Asset, b.Asset, c.Asset} {
		must(w, musicstore.Playlists{}.AddEntry(sc, pl, in, "", nil, 0))
	}
	if at := view(w, playlists.Get(sc, pl)).UpdatedAt; created.IsZero() || !at.After(created) {
		t.Errorf("changed at %v, created at %v", at, created)
	}
	duration(a.Asset, 60.5)
	duration(b.Asset, 100)
	duration(c.Asset, nil)
	lasts("a track of unknown length", nil)
	w.trash(c)
	lasts("the unknown one trashed", f(221))
}

// The playlist list is the owner's playlists, newest change first, then by
// id, with the total; a window is applied after the order.
func TestPlaylistListOrderAndTotal(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	older := must(w, musicstore.Playlists{}.Create(sc, "Older", "")).ID
	w.tick(time.Second)
	newer := must(w, musicstore.Playlists{}.Create(sc, "Newer", "")).ID
	w.tick(time.Second)
	must(w, musicstore.Playlists{}.Create(owner.Of(w.bob), "Bob's", ""))
	tr := w.audio(w.alice)
	w.thumbnail(tr, w.alice, pipeline.Medium)
	w.tick(time.Second)
	must(w, musicstore.Playlists{}.AddEntry(sc, older, tr.Asset, "", nil, 0)) // older is now the newest change

	page := view(w, playlists.List(sc, 50, 0))
	if page.Total != 2 || len(page.Items) != 2 || page.Items[0].ID != older || page.Items[1].ID != newer {
		t.Fatalf("page %+v", page)
	}
	if page.Items[0].Cover != tr.Asset || page.Items[0].EntryCount != 1 || !page.Items[1].Cover.IsZero() || page.Items[1].EntryCount != 0 {
		t.Errorf("items %+v", page.Items)
	}
	window := view(w, playlists.List(sc, 1, 1))
	if window.Total != 2 || len(window.Items) != 1 || window.Items[0].ID != newer || window.Limit != 1 || window.Offset != 1 {
		t.Errorf("window %+v", window)
	}
	clamped := view(w, playlists.List(sc, 0, -3))
	if clamped.Limit != music.DefaultPageSize || clamped.Offset != 0 || len(clamped.Items) != 2 {
		t.Errorf("clamped %+v", clamped)
	}
	none := view(w, playlists.List(owner.Of(w.bob), 50, 5))
	if none.Items == nil || len(none.Items) != 0 || none.Total != 1 {
		t.Errorf("past the end %+v", none)
	}
}

// Another owner's album and playlist are music.ErrNotFound and absent from
// the pages; a scope with no user reads nothing (INV-07, amendment 174).
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	alice, bob := owner.Of(w.alice), owner.Of(w.bob)
	al := must(w, musicstore.Albums{}.Create(alice, music.NewAlbum{Title: "A"})).ID
	pl := must(w, musicstore.Playlists{}.Create(alice, "P", "")).ID
	tr := w.audio(w.alice)
	w.place(w.alice, tr, al, nil, nil)
	w.thumbnail(tr, w.alice, pipeline.Medium)
	must(w, musicstore.Playlists{}.AddEntry(alice, pl, tr.Asset, "", nil, 0))

	if _, err := look(w, albums.Get(bob, al)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("bob's album read: %v", err)
	}
	if _, err := look(w, playlists.Get(bob, pl)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("bob's playlist read: %v", err)
	}
	if p := view(w, albums.List(bob, "", false, 50, 0)); len(p.Items) != 0 || p.Total != 0 {
		t.Errorf("bob's albums %+v", p)
	}
	if p := view(w, playlists.List(bob, 50, 0)); len(p.Items) != 0 || p.Total != 0 {
		t.Errorf("bob's playlists %+v", p)
	}
	if got := view(w, albums.Get(alice, al)); got.Cover != tr.Asset {
		t.Errorf("alice's album cover %v", got.Cover)
	}
	if got := view(w, playlists.Get(alice, pl)); got.Cover != tr.Asset {
		t.Errorf("alice's playlist cover %v", got.Cover)
	}
	for name, read := range map[string]func() error{
		"album":     func() error { _, err := look(w, albums.Get(owner.Everyone(), al)); return err },
		"albums":    func() error { _, err := look(w, albums.List(owner.System(), "", false, 1, 0)); return err },
		"playlist":  func() error { _, err := look(w, playlists.Get(owner.Everyone(), pl)); return err },
		"playlists": func() error { _, err := look(w, playlists.List(owner.System(), 1, 0)); return err },
	} {
		if err := read(); !errors.Is(err, music.ErrAccessDenied) {
			t.Errorf("%s without a user: %v", name, err)
		}
	}
	if _, err := look(w, playlists.Get(alice, id.Nth(999))); !errors.Is(err, music.ErrNotFound) || strings.Contains(err.Error(), "no rows") {
		t.Errorf("a playlist that is not there: %v", err)
	}
}
