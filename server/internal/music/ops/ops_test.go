package ops

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/store"
)

const alice = owner.UserID(2)

// fakeCatalog answers from what a test set and records the scope and reader of
// every call.
type fakeCatalog struct {
	albums    map[id.ID]music.Album
	playlists map[id.ID]Playlist
	entries   map[id.ID][]music.PlaylistEntry
	// vanish removes an album or playlist when its write commits: a row gone
	// between the write and the answer's re-read.
	vanish bool

	scopes  []owner.Scope
	readers []*catalog.Reader
	calls   []string // the methods called, in order
	now     time.Time
}

func (f *fakeCatalog) saw(r *catalog.Reader, sc owner.Scope) {
	f.readers, f.scopes = append(f.readers, r), append(f.scopes, sc)
}

func (f *fakeCatalog) call(name string, r *catalog.Reader, sc owner.Scope) {
	f.calls = append(f.calls, name)
	f.saw(r, sc)
}

func (f *fakeCatalog) Tracks(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ store.TrackQuery) (music.Page[music.Track], error) {
	f.saw(r, sc)
	return music.Page[music.Track]{}, nil
}

func (f *fakeCatalog) Track(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (music.Track, error) {
	f.saw(r, sc)
	return music.Track{}, nil
}

func (f *fakeCatalog) Lyrics(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (music.Lyrics, error) {
	f.saw(r, sc)
	return music.Lyrics{}, nil
}

func (f *fakeCatalog) Albums(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ string, _ bool, _, _ int) (music.Page[music.Album], error) {
	f.call("Albums", r, sc)
	var items []music.Album
	for _, al := range f.albums {
		al.Tracks = nil // a listed album carries no tracks
		items = append(items, al)
	}
	slices.SortFunc(items, func(a, b music.Album) int { return strings.Compare(a.ID.String(), b.ID.String()) })
	return music.Page[music.Album]{Items: items, Total: int64(len(items))}, nil
}

func (f *fakeCatalog) Album(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, album id.ID) (music.Album, error) {
	f.call("Album", r, sc)
	al, ok := f.albums[album]
	if !ok {
		return music.Album{}, music.ErrNotFound
	}
	return al, nil
}

func (f *fakeCatalog) Artists(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ string, _ bool, _, _ int) (music.Page[music.Artist], error) {
	f.saw(r, sc)
	return music.Page[music.Artist]{}, nil
}

func (f *fakeCatalog) Artist(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID) (music.Artist, error) {
	f.saw(r, sc)
	return music.Artist{}, nil
}

func (f *fakeCatalog) Playlists(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, limit, offset int) (music.Page[Playlist], error) {
	f.call("Playlists", r, sc)
	var items []Playlist
	for _, p := range f.playlists {
		items = append(items, p)
	}
	slices.SortFunc(items, func(a, b Playlist) int { return strings.Compare(a.ID.String(), b.ID.String()) })
	return music.Page[Playlist]{Items: items, Total: 9, Limit: limit, Offset: offset}, nil
}

func (f *fakeCatalog) Playlist(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, playlist id.ID) (Playlist, error) {
	f.call("Playlist", r, sc)
	p, ok := f.playlists[playlist]
	if !ok {
		return Playlist{}, music.ErrNotFound
	}
	return p, nil
}

func (f *fakeCatalog) PlaylistEntries(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, playlist id.ID) ([]music.PlaylistEntry, error) {
	f.saw(r, sc)
	e, ok := f.entries[playlist]
	if !ok {
		return nil, music.ErrNotFound
	}
	return e, nil
}

func (f *fakeCatalog) PlaybackEntries(r *catalog.Reader, _ wait.Deadline, sc owner.Scope, _ id.ID, _, _ int, now time.Time) (music.Page[music.PlaybackEntry], error) {
	f.saw(r, sc)
	f.now = now
	return music.Page[music.PlaybackEntry]{}, nil
}

func (f *fakeCatalog) UpdateTrack(_ wait.Deadline, sc owner.Scope, _ id.ID, _ music.TrackPatch, _ int64) (music.Track, error) {
	f.saw(nil, sc)
	return music.Track{}, nil
}

func (f *fakeCatalog) SetDesignation(_ wait.Deadline, sc owner.Scope, _ id.ID, _ string, _ int64) (music.Track, error) {
	f.saw(nil, sc)
	return music.Track{}, nil
}

func (f *fakeCatalog) AssignAlbum(_ wait.Deadline, sc owner.Scope, _, _ id.ID, _ int64) error {
	f.saw(nil, sc)
	return nil
}

func (f *fakeCatalog) ResetOverrides(_ wait.Deadline, sc owner.Scope, _ id.ID) (music.Track, error) {
	f.saw(nil, sc)
	return music.Track{}, nil
}

func (f *fakeCatalog) SetLyrics(_ wait.Deadline, sc owner.Scope, _ id.ID, _ string, _ int64) (music.Lyrics, error) {
	f.saw(nil, sc)
	return music.Lyrics{}, nil
}

// CreateAlbum stores the new album with a derived cover the write itself
// does not know: the answer is the re-read's.
func (f *fakeCatalog) CreateAlbum(_ wait.Deadline, sc owner.Scope, n music.NewAlbum) (music.Album, error) {
	f.call("CreateAlbum", nil, sc)
	al := music.Album{ID: id.Nth(90), Title: n.Title}
	if !f.vanish {
		f.albums[al.ID] = music.Album{ID: al.ID, Title: n.Title, Cover: id.Nth(77)}
	}
	return al, nil
}

func (f *fakeCatalog) UpdateAlbum(_ wait.Deadline, sc owner.Scope, album id.ID, _ music.AlbumPatch, _ int64) (music.Album, error) {
	f.call("UpdateAlbum", nil, sc)
	al := f.albums[album]
	if f.vanish {
		delete(f.albums, album)
	}
	al.Cover = id.ID{} // the write's own row: not the answer
	return al, nil
}

func (f *fakeCatalog) UpdateArtist(_ wait.Deadline, sc owner.Scope, _ id.ID, _ music.ArtistPatch, _ int64) (music.Artist, error) {
	f.saw(nil, sc)
	return music.Artist{}, nil
}

func (f *fakeCatalog) CreatePlaylist(_ wait.Deadline, sc owner.Scope, title, _ string) (music.Playlist, error) {
	f.call("CreatePlaylist", nil, sc)
	p := music.Playlist{ID: id.Nth(91), Title: title}
	if !f.vanish {
		f.playlists[p.ID] = Playlist{Playlist: p, Cover: id.Nth(78)}
	}
	return p, nil
}

func (f *fakeCatalog) UpdatePlaylist(_ wait.Deadline, sc owner.Scope, playlist id.ID, _, _ string, _ int64) (music.Playlist, error) {
	f.call("UpdatePlaylist", nil, sc)
	p := f.playlists[playlist]
	if f.vanish {
		delete(f.playlists, playlist)
	}
	return p.Playlist, nil
}

func (f *fakeCatalog) DeletePlaylist(_ wait.Deadline, sc owner.Scope, _ id.ID) error {
	f.saw(nil, sc)
	return nil
}

func (f *fakeCatalog) AddEntry(_ wait.Deadline, sc owner.Scope, _, _ id.ID, _ string, _ *string, _ int64) (music.PlaylistEntry, error) {
	f.saw(nil, sc)
	return music.PlaylistEntry{}, nil
}

func (f *fakeCatalog) RemoveEntry(_ wait.Deadline, sc owner.Scope, _ id.ID, _ string, _ int64) error {
	f.saw(nil, sc)
	return nil
}

func (f *fakeCatalog) Reorder(_ wait.Deadline, sc owner.Scope, _ id.ID, _ []music.EntryPosition, _ int64) error {
	f.saw(nil, sc)
	return nil
}

func (f *fakeCatalog) CreateSession(_ wait.Deadline, sc owner.Scope, _ music.PlaybackSource) (music.PlaybackSession, error) {
	f.saw(nil, sc)
	return music.PlaybackSession{}, nil
}

func (f *fakeCatalog) ExpireSession(_ wait.Deadline, sc owner.Scope, _ id.ID) error {
	f.saw(nil, sc)
	return nil
}

var (
	requestReader, generationReader = &catalog.Reader{}, &catalog.Reader{}
	at                              = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	dl                              = wait.ReadSnapshot.Start(clock.NewFake(at))
)

func reads(f *fakeCatalog) *Reads {
	return NewReads(ReadsConfig{Catalog: f, Clock: clock.NewFake(at)})
}

func service(f *fakeCatalog) *Service {
	return New(Config{Catalog: f, Reader: generationReader})
}

// The album and playlist reads are each one call of the catalog on the
// request's reader: the covers are the catalog's, read in the same snapshot
// as the rows (amendment 542), and the operations add no read of their own.
func TestCoverReadsAreOneCatalogReadOnTheRequestReader(t *testing.T) {
	al, p := id.Nth(20), id.Nth(40)
	f := &fakeCatalog{
		albums:    map[id.ID]music.Album{al: {ID: al, Cover: id.Nth(7)}},
		playlists: map[id.ID]Playlist{p: {Playlist: music.Playlist{ID: p, Revision: 6}, Cover: id.Nth(3)}},
		entries:   map[id.ID][]music.PlaylistEntry{p: {{ID: "a"}, {ID: "b"}}},
	}
	r := reads(f)
	if got, err := r.Album(requestReader, dl, alice, al); err != nil || got.Cover != id.Nth(7) {
		t.Errorf("album %v %v", got.Cover, err)
	}
	if page, err := r.Albums(requestReader, dl, alice, "", false, 50, 0); err != nil || len(page.Items) != 1 || page.Items[0].Cover != id.Nth(7) {
		t.Errorf("albums %+v %v", page, err)
	}
	if got, err := r.Playlist(requestReader, dl, alice, p); err != nil || got.Cover != id.Nth(3) || got.Revision != 6 {
		t.Errorf("playlist %+v %v", got, err)
	}
	page, err := r.Playlists(requestReader, dl, alice, 5, 1)
	if err != nil || len(page.Items) != 1 || page.Items[0].Cover != id.Nth(3) || page.Total != 9 || page.Limit != 5 || page.Offset != 1 {
		t.Errorf("playlists %+v %v", page, err)
	}
	if want := []string{"Album", "Albums", "Playlist", "Playlists"}; !slices.Equal(f.calls, want) {
		t.Errorf("calls %v, want %v", f.calls, want)
	}
	for _, rd := range f.readers {
		if rd != requestReader {
			t.Error("a read ran on another reader")
		}
	}
	rev, entries, err := r.PlaylistEntries(requestReader, dl, alice, p)
	if err != nil || rev != 6 || len(entries) != 2 {
		t.Errorf("entries %d %d %v", rev, len(entries), err)
	}
	if _, _, err := r.PlaylistEntries(requestReader, dl, alice, id.Nth(41)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("a playlist that is not there: %v", err)
	}
	if _, err := r.Album(requestReader, dl, alice, id.Nth(29)); !errors.Is(err, music.ErrNotFound) {
		t.Errorf("an album that is not there: %v", err)
	}
}

// A committed album or playlist write answers the row read again on the
// generation's reader, with the cover the write itself did not know; a row
// gone between the write and the re-read is music.ErrNotFound, as the old
// GetAlbum and GetPlaylist after the write answered (legacy:
// service.go:1273, 1345, 1503, 1531).
func TestWritesAnswerTheRowReadAgain(t *testing.T) {
	al, p := id.Nth(20), id.Nth(40)
	fresh := func(vanish bool) *fakeCatalog {
		return &fakeCatalog{
			albums:    map[id.ID]music.Album{al: {ID: al, Cover: id.Nth(70)}},
			playlists: map[id.ID]Playlist{p: {Playlist: music.Playlist{ID: p}, Cover: id.Nth(71)}},
			vanish:    vanish,
		}
	}
	type write struct {
		name  string
		run   func(s *Service) (id.ID, error)
		cover id.ID
		calls []string
	}
	writes := []write{
		{"create album", func(s *Service) (id.ID, error) {
			got, err := s.CreateAlbum(dl, alice, music.NewAlbum{Title: "A"})
			return got.Cover, err
		}, id.Nth(77), []string{"CreateAlbum", "Album"}},
		{"update album", func(s *Service) (id.ID, error) {
			got, err := s.UpdateAlbum(dl, alice, al, music.AlbumPatch{}, 1)
			return got.Cover, err
		}, id.Nth(70), []string{"UpdateAlbum", "Album"}},
		{"create playlist", func(s *Service) (id.ID, error) {
			got, err := s.CreatePlaylist(dl, alice, "P", "")
			return got.Cover, err
		}, id.Nth(78), []string{"CreatePlaylist", "Playlist"}},
		{"update playlist", func(s *Service) (id.ID, error) {
			got, err := s.UpdatePlaylist(dl, alice, p, "P", "", 1)
			return got.Cover, err
		}, id.Nth(71), []string{"UpdatePlaylist", "Playlist"}},
	}
	for _, w := range writes {
		f := fresh(false)
		cover, err := w.run(service(f))
		if err != nil || cover != w.cover {
			t.Errorf("%s: cover %v %v, want %v", w.name, cover, err, w.cover)
		}
		if !slices.Equal(f.calls, w.calls) {
			t.Errorf("%s: calls %v, want %v", w.name, f.calls, w.calls)
		}
		if rd := f.readers[len(f.readers)-1]; rd != generationReader {
			t.Errorf("%s: the re-read ran on another reader", w.name)
		}
		f = fresh(true)
		if _, err := w.run(service(f)); !errors.Is(err, music.ErrNotFound) {
			t.Errorf("%s: a row gone after the write answered %v, want ErrNotFound", w.name, err)
		}
	}
}

// Every read and write is in the signed-in user's own library; a session's
// entries are judged at the clock's instant.
func TestEveryOperationIsInTheUsersOwnLibrary(t *testing.T) {
	al, p := id.Nth(20), id.Nth(40)
	f := &fakeCatalog{
		albums:    map[id.ID]music.Album{al: {ID: al}},
		playlists: map[id.ID]Playlist{p: {Playlist: music.Playlist{ID: p}, Cover: id.Nth(1)}},
		entries:   map[id.ID][]music.PlaylistEntry{p: {{ID: "a", Track: id.Nth(1), Available: true}}},
	}
	r, s := reads(f), service(f)
	calls := []func() error{
		func() error { _, err := r.Tracks(requestReader, dl, alice, store.TrackQuery{}); return err },
		func() error { _, err := r.Track(requestReader, dl, alice, id.Nth(1)); return err },
		func() error { _, err := r.Lyrics(requestReader, dl, alice, id.Nth(1)); return err },
		func() error { _, err := r.Artists(requestReader, dl, alice, "", false, 1, 0); return err },
		func() error { _, err := r.Artist(requestReader, dl, alice, id.Nth(1)); return err },
		func() error { _, err := r.PlaybackEntries(requestReader, dl, alice, id.Nth(1), 1, 0); return err },
		func() error { _, err := s.UpdateTrack(dl, alice, id.Nth(1), music.TrackPatch{}, 0); return err },
		func() error { _, err := s.SetDesignation(dl, alice, id.Nth(1), "music", 0); return err },
		func() error { return s.AssignAlbum(dl, alice, id.Nth(1), al, 0) },
		func() error { _, err := s.ResetOverrides(dl, alice, id.Nth(1)); return err },
		func() error { _, err := s.SetLyrics(dl, alice, id.Nth(1), "", 0); return err },
		func() error { _, err := s.CreateAlbum(dl, alice, music.NewAlbum{Title: "A"}); return err },
		func() error { _, err := s.UpdateAlbum(dl, alice, al, music.AlbumPatch{}, 0); return err },
		func() error { _, err := s.UpdateArtist(dl, alice, id.Nth(1), music.ArtistPatch{}, 0); return err },
		func() error { _, err := s.CreatePlaylist(dl, alice, "P", ""); return err },
		func() error { _, err := s.UpdatePlaylist(dl, alice, p, "P", "", 0); return err },
		func() error { return s.DeletePlaylist(dl, alice, p) },
		func() error { _, err := s.AddEntry(dl, alice, p, id.Nth(1), "", nil, 0); return err },
		func() error { return s.RemoveEntry(dl, alice, p, "a", 0) },
		func() error { return s.Reorder(dl, alice, p, nil, 0) },
		func() error { _, err := s.CreateSession(dl, alice, music.PlaybackSource{Kind: "liked"}); return err },
		func() error { return s.ExpireSession(dl, alice, id.Nth(1)) },
	}
	for i, c := range calls {
		if err := c(); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if len(f.scopes) < len(calls) {
		t.Fatalf("%d scopes for %d calls", len(f.scopes), len(calls))
	}
	for i, sc := range f.scopes {
		if sc != owner.Of(alice) {
			t.Errorf("call %d in scope %v", i, sc)
		}
	}
	if !f.now.Equal(at) {
		t.Errorf("a session judged at %v", f.now)
	}
}

// A write that fails answers its error and reads nothing again.
func TestAFailedWriteReadsNoCover(t *testing.T) {
	boom := errors.New("boom")
	f := &failingCatalog{fakeCatalog: &fakeCatalog{}, err: boom}
	s := New(Config{Catalog: f, Reader: generationReader})
	if _, err := s.CreateAlbum(dl, alice, music.NewAlbum{}); !errors.Is(err, boom) {
		t.Errorf("create album: %v", err)
	}
	if _, err := s.CreatePlaylist(dl, alice, "", ""); !errors.Is(err, boom) {
		t.Errorf("create playlist: %v", err)
	}
	if len(f.calls) != 0 || len(f.readers) != 0 {
		t.Errorf("read after a failed write: %v", f.calls)
	}
}

type failingCatalog struct {
	*fakeCatalog
	err error
}

func (f *failingCatalog) CreateAlbum(wait.Deadline, owner.Scope, music.NewAlbum) (music.Album, error) {
	return music.Album{}, f.err
}

func (f *failingCatalog) CreatePlaylist(wait.Deadline, owner.Scope, string, string) (music.Playlist, error) {
	return music.Playlist{}, f.err
}
