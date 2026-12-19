package http

import (
	"encoding/json"
	"errors"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/httpapi"
	"lumilio.dev/server/internal/httpapi/httpapitest"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/problem"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/ops"
	"lumilio.dev/server/internal/music/store"
)

const admin, alice = owner.UserID(1), owner.UserID(2)

var (
	t1, al1, pl1, s1, ar1 = id.Nth(11), id.Nth(12), id.Nth(13), id.Nth(14), id.Nth(15)
)

// fake scripts what the operations answer and records what each was asked.
type fake struct {
	err error

	reads, writes []string
	readers       []*catalog.Reader
	users         []owner.UserID

	trackQuery store.TrackQuery
	patch      music.TrackPatch
	albumPatch music.AlbumPatch
	newAlbum   music.NewAlbum
	assigned   id.ID
	source     music.PlaybackSource
	positions  []music.EntryPosition
	revision   int64
	key        string
	entry      string
	limit      int
	offset     int

	track    music.Track
	album    music.Album
	entries  []music.PlaylistEntry
	playlist ops.Playlist
}

func (f *fake) read(name string, r *catalog.Reader, user owner.UserID) {
	f.reads, f.readers, f.users = append(f.reads, name), append(f.readers, r), append(f.users, user)
}

func (f *fake) wrote(name string, user owner.UserID) {
	f.writes, f.users = append(f.writes, name), append(f.users, user)
}

func (f *fake) Tracks(r *catalog.Reader, _ wait.Deadline, user owner.UserID, q store.TrackQuery) (music.Page[music.Track], error) {
	f.read("tracks", r, user)
	f.trackQuery = q
	return music.Page[music.Track]{Limit: q.Limit, Offset: q.Offset}, f.err
}

func (f *fake) Track(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ id.ID) (music.Track, error) {
	f.read("track", r, user)
	return f.track, f.err
}

func (f *fake) Lyrics(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ id.ID) (music.Lyrics, error) {
	f.read("lyrics", r, user)
	return music.Lyrics{Content: "la", Revision: 3}, f.err
}

func (f *fake) Albums(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ string, _ bool, limit, offset int) (music.Page[music.Album], error) {
	f.read("albums", r, user)
	f.limit, f.offset = limit, offset
	return music.Page[music.Album]{}, f.err
}

func (f *fake) Album(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ id.ID) (music.Album, error) {
	f.read("album", r, user)
	return f.album, f.err
}

func (f *fake) Artists(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ string, _ bool, _, _ int) (music.Page[music.Artist], error) {
	f.read("artists", r, user)
	return music.Page[music.Artist]{}, f.err
}

func (f *fake) Artist(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ id.ID) (music.Artist, error) {
	f.read("artist", r, user)
	return music.Artist{ID: ar1, Owner: user}, f.err
}

func (f *fake) Playlists(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _, _ int) (music.Page[ops.Playlist], error) {
	f.read("playlists", r, user)
	return music.Page[ops.Playlist]{}, f.err
}

func (f *fake) Playlist(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ id.ID) (ops.Playlist, error) {
	f.read("playlist", r, user)
	return f.playlist, f.err
}

func (f *fake) PlaylistEntries(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ id.ID) (int64, []music.PlaylistEntry, error) {
	f.read("playlist-entries", r, user)
	return 7, f.entries, f.err
}

func (f *fake) PlaybackEntries(r *catalog.Reader, _ wait.Deadline, user owner.UserID, _ id.ID, limit, offset int) (music.Page[music.PlaybackEntry], error) {
	f.read("playback-entries", r, user)
	f.limit, f.offset = limit, offset
	return music.Page[music.PlaybackEntry]{}, f.err
}

func (f *fake) UpdateTrack(_ wait.Deadline, user owner.UserID, _ id.ID, p music.TrackPatch, revision int64) (music.Track, error) {
	f.wrote("update-track", user)
	f.patch, f.revision = p, revision
	return f.track, f.err
}

func (f *fake) ResetOverrides(_ wait.Deadline, user owner.UserID, _ id.ID) (music.Track, error) {
	f.wrote("reset-overrides", user)
	return f.track, f.err
}

func (f *fake) SetDesignation(_ wait.Deadline, user owner.UserID, _ id.ID, _ string, revision int64) (music.Track, error) {
	f.wrote("set-designation", user)
	f.revision = revision
	return f.track, f.err
}

func (f *fake) AssignAlbum(_ wait.Deadline, user owner.UserID, _, album id.ID, revision int64) error {
	f.wrote("assign-album", user)
	f.assigned, f.revision = album, revision
	return f.err
}

func (f *fake) SetLyrics(_ wait.Deadline, user owner.UserID, _ id.ID, content string, revision int64) (music.Lyrics, error) {
	f.wrote("set-lyrics", user)
	return music.Lyrics{Content: content, Revision: revision + 1}, f.err
}

func (f *fake) CreateAlbum(_ wait.Deadline, user owner.UserID, n music.NewAlbum) (music.Album, error) {
	f.wrote("create-album", user)
	f.newAlbum = n
	return f.album, f.err
}

func (f *fake) UpdateAlbum(_ wait.Deadline, user owner.UserID, _ id.ID, p music.AlbumPatch, revision int64) (music.Album, error) {
	f.wrote("update-album", user)
	f.albumPatch, f.revision = p, revision
	return f.album, f.err
}

func (f *fake) UpdateArtist(_ wait.Deadline, user owner.UserID, _ id.ID, _ music.ArtistPatch, revision int64) (music.Artist, error) {
	f.wrote("update-artist", user)
	f.revision = revision
	return music.Artist{ID: ar1, Owner: user}, f.err
}

func (f *fake) CreatePlaylist(_ wait.Deadline, user owner.UserID, _, _ string) (ops.Playlist, error) {
	f.wrote("create-playlist", user)
	return f.playlist, f.err
}

func (f *fake) UpdatePlaylist(_ wait.Deadline, user owner.UserID, _ id.ID, _, _ string, revision int64) (ops.Playlist, error) {
	f.wrote("update-playlist", user)
	f.revision = revision
	return f.playlist, f.err
}

func (f *fake) DeletePlaylist(_ wait.Deadline, user owner.UserID, _ id.ID) error {
	f.wrote("delete-playlist", user)
	return f.err
}

func (f *fake) AddEntry(_ wait.Deadline, user owner.UserID, _, _ id.ID, key string, _ *string, revision int64) (music.PlaylistEntry, error) {
	f.wrote("add-entry", user)
	f.key, f.revision = key, revision
	return music.PlaylistEntry{ID: "e1", Playlist: pl1}, f.err
}

func (f *fake) RemoveEntry(_ wait.Deadline, user owner.UserID, _ id.ID, entry string, revision int64) error {
	f.wrote("remove-entry", user)
	f.entry, f.revision = entry, revision
	return f.err
}

func (f *fake) Reorder(_ wait.Deadline, user owner.UserID, _ id.ID, positions []music.EntryPosition, revision int64) error {
	f.wrote("reorder", user)
	f.positions, f.revision = positions, revision
	return f.err
}

func (f *fake) CreateSession(_ wait.Deadline, user owner.UserID, src music.PlaybackSource) (music.PlaybackSession, error) {
	f.wrote("create-session", user)
	f.source = src
	return music.PlaybackSession{ID: s1, Owner: user, SourceKind: src.Kind, Status: "active"}, f.err
}

func (f *fake) ExpireSession(_ wait.Deadline, user owner.UserID, _ id.ID) error {
	f.wrote("expire-session", user)
	return f.err
}

// testReader is the generation reader the router is bound with; a Read
// operation must pass it on.
var testReader = &catalog.Reader{}

func newHandler(t *testing.T, f *fake) nethttp.Handler {
	t.Helper()
	tokens := map[string]httpapi.Principal{"admin": {User: admin, Admin: true}, "alice": {User: alice}}
	h, err := httpapi.Bind(httpapi.Config{
		Registrations: []httpapi.Registration{func(a *httpapi.API) { Register(a, f, f) }},
		Deps: httpapi.GateDeps{
			Ready: func(wait.Deadline) (bool, error) { return true, nil },
			Authenticate: func(_ wait.Deadline, token string) (httpapi.Principal, error) {
				p, ok := tokens[token]
				if !ok {
					return httpapi.Principal{}, errors.New("bad token")
				}
				return p, nil
			},
			AgentEnabled: func(wait.Deadline) (bool, error) { return false, nil },
		},
		Origin: httpapi.OriginPolicy{
			Resolve: func(f httpapi.Facts) (httpapi.Origin, error) {
				return httpapi.Origin{TargetOrigin: "http://" + f.Host, BrowserOrigin: "http://" + f.Host}, nil
			},
			Trusted:     func(httpapi.Facts, *httpapi.Origin) error { return nil },
			Normalize:   func(s string) (string, error) { return s, nil },
			CORSAllowed: func(string) bool { return false },
		},
		Clock: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), IDs: &id.Sequence{}, Reader: testReader,
	})
	if err != nil {
		t.Fatalf("bind: %v", err)
	}
	return h
}

func do(h nethttp.Handler, method, path, as, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if as != "" {
		r.Header.Set("Authorization", "Bearer "+as)
	}
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

// The twenty-seven operations in the old registration order (legacy:
// music.go:195-719).
var operations = []string{
	"GET " + base + "/tracks",
	"GET " + base + "/tracks/{id}",
	"PATCH " + base + "/tracks/{id}",
	"POST " + base + "/tracks/{id}/reset-overrides",
	"PUT " + base + "/tracks/{id}/designation",
	"PUT " + base + "/tracks/{id}/album",
	"GET " + base + "/tracks/{id}/lyrics",
	"PUT " + base + "/tracks/{id}/lyrics",
	"GET " + base + "/albums",
	"GET " + base + "/albums/{id}",
	"POST " + base + "/albums",
	"PATCH " + base + "/albums/{id}",
	"GET " + base + "/artists",
	"GET " + base + "/artists/{id}",
	"PATCH " + base + "/artists/{id}",
	"GET " + base + "/playlists",
	"POST " + base + "/playlists",
	"GET " + base + "/playlists/{id}",
	"PATCH " + base + "/playlists/{id}",
	"DELETE " + base + "/playlists/{id}",
	"GET " + base + "/playlists/{id}/entries",
	"POST " + base + "/playlists/{id}/entries",
	"DELETE " + base + "/playlists/{id}/entries/{entryId}",
	"PUT " + base + "/playlists/{id}/entries/reorder",
	"POST " + base + "/playback-sessions",
	"GET " + base + "/playback-sessions/{id}/entries",
	"DELETE " + base + "/playback-sessions/{id}",
}

// What Register documents is the contract's fragment of the twenty-seven
// operations, byte for byte.
func TestRegistrationIsTheContractsFragment(t *testing.T) {
	httpapitest.Fragment(t, func(a *httpapi.API) { Register(a, &fake{}, &fake{}) })
}

func TestRegistersTheTwentySevenOperationsInTheOldOrder(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	if got := api.Operations(); !slices.Equal(got, operations) {
		t.Errorf("operations = %v, want %v", got, operations)
	}
}

// The GETs are Read and the others Write (DESIGN 9.3). httpapi.Register
// refuses only a read marked Write, so the access each operation was
// registered with is read back from what huma recorded.
func TestTheGETsAreReadAndTheOthersWrite(t *testing.T) {
	api := httpapi.NewSpecAPI()
	Register(api, &fake{}, &fake{})
	if err := api.Err(); err != nil {
		t.Fatal(err)
	}
	n := 0
	for path, item := range api.OpenAPI().Paths {
		for method, op := range map[string]*huma.Operation{
			nethttp.MethodGet: item.Get, nethttp.MethodHead: item.Head, nethttp.MethodPost: item.Post, nethttp.MethodPut: item.Put,
			nethttp.MethodPatch: item.Patch, nethttp.MethodDelete: item.Delete, nethttp.MethodOptions: item.Options, nethttp.MethodTrace: item.Trace,
		} {
			if op == nil {
				continue
			}
			n++
			want := httpapi.Write
			if method == nethttp.MethodGet {
				want = httpapi.Read
			}
			if got := registeredAccess(t, op); got != want {
				t.Errorf("%s %s has access %v, want %v", method, path, got, want)
			}
		}
	}
	if n != len(operations) {
		t.Errorf("%d operations, want %d", n, len(operations))
	}
}

// registeredAccess is the Access httpapi.Register gave op: the access field of
// the binding it keeps in the operation's metadata for the adapter.
func registeredAccess(t *testing.T, op *huma.Operation) httpapi.Access {
	t.Helper()
	for _, v := range op.Metadata {
		rv := reflect.ValueOf(v)
		if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
			continue
		}
		if f := rv.Elem().FieldByName("access"); f.IsValid() && f.Type() == reflect.TypeFor[httpapi.Access]() {
			return httpapi.Access(f.Uint())
		}
	}
	t.Fatalf("%s %s: no binding with an access in its metadata", op.Method, op.Path)
	return 0
}

// call is one valid request of each operation.
type call struct {
	method, path, body string
	status             int
}

func everyCall() []call {
	tr, al, pl, se := t1.String(), al1.String(), pl1.String(), s1.String()
	return []call{
		{"GET", base + "/tracks", "", 200},
		{"GET", base + "/tracks/" + tr, "", 200},
		{"PATCH", base + "/tracks/" + tr, `{"title":"x"}`, 200},
		{"POST", base + "/tracks/" + tr + "/reset-overrides", "", 200},
		{"PUT", base + "/tracks/" + tr + "/designation", `{"designation":"other"}`, 200},
		{"PUT", base + "/tracks/" + tr + "/album", `{"album_id":"` + al + `"}`, 204},
		{"GET", base + "/tracks/" + tr + "/lyrics", "", 200},
		{"PUT", base + "/tracks/" + tr + "/lyrics", `{"content":"la","revision":0}`, 200},
		{"GET", base + "/albums", "", 200},
		{"GET", base + "/albums/" + al, "", 200},
		{"POST", base + "/albums", `{"title":"A"}`, 200},
		{"PATCH", base + "/albums/" + al, `{"title":"B"}`, 200},
		{"GET", base + "/artists", "", 200},
		{"GET", base + "/artists/" + ar1.String(), "", 200},
		{"PATCH", base + "/artists/" + ar1.String(), `{"favorite":true}`, 200},
		{"GET", base + "/playlists", "", 200},
		{"POST", base + "/playlists", `{"title":"P"}`, 200},
		{"GET", base + "/playlists/" + pl, "", 200},
		{"PATCH", base + "/playlists/" + pl, `{"title":"Q"}`, 200},
		{"DELETE", base + "/playlists/" + pl, "", 204},
		{"GET", base + "/playlists/" + pl + "/entries", "", 200},
		{"POST", base + "/playlists/" + pl + "/entries", `{"track_id":"` + tr + `"}`, 200},
		{"DELETE", base + "/playlists/" + pl + "/entries/e1", "", 204},
		{"PUT", base + "/playlists/" + pl + "/entries/reorder", `{"entries":[]}`, 204},
		{"POST", base + "/playback-sessions", `{"kind":"liked"}`, 200},
		{"GET", base + "/playback-sessions/" + se + "/entries", "", 200},
		{"DELETE", base + "/playback-sessions/" + se, "", 204},
	}
}

// Every operation, called once: a GET asks the read value, once, on the
// request's own reader, and nothing of the writes; any other asks the writes
// and does no read. Every one acts in the signed-in user's own library, an
// administrator's too.
func TestEveryOperationReachesItsSideOnly(t *testing.T) {
	calls := everyCall()
	if len(calls) != len(operations) {
		t.Fatalf("%d calls for %d operations", len(calls), len(operations))
	}
	for _, as := range []struct {
		token string
		user  owner.UserID
	}{{"alice", alice}, {"admin", admin}} {
		for _, c := range calls {
			f := &fake{}
			rec := do(newHandler(t, f), c.method, c.path, as.token, c.body)
			if rec.Code != c.status {
				t.Errorf("%s %s: %d %s", c.method, c.path, rec.Code, rec.Body)
				continue
			}
			if c.method == nethttp.MethodGet {
				if len(f.reads) != 1 || len(f.writes) != 0 {
					t.Errorf("%s %s: reads %v, writes %v", c.method, c.path, f.reads, f.writes)
				}
				for _, rd := range f.readers {
					if rd != testReader {
						t.Errorf("%s %s: a read ran on a reader the request did not carry", c.method, c.path)
					}
				}
			} else if len(f.reads) != 0 || len(f.writes) != 1 {
				t.Errorf("%s %s: reads %v, writes %v", c.method, c.path, f.reads, f.writes)
			}
			for _, u := range f.users {
				if u != as.user {
					t.Errorf("%s %s as %s: acted for user %d", c.method, c.path, as.token, u)
				}
			}
		}
	}
}

// Every operation is behind the User gate: an anonymous call reaches neither
// side.
func TestEveryOperationNeedsASignedInUser(t *testing.T) {
	for _, c := range everyCall() {
		f := &fake{}
		rec := do(newHandler(t, f), c.method, c.path, "", c.body)
		if rec.Code != nethttp.StatusUnauthorized {
			t.Errorf("%s %s: %d", c.method, c.path, rec.Code)
		}
		if len(f.reads)+len(f.writes) != 0 {
			t.Errorf("%s %s: reached %v %v", c.method, c.path, f.reads, f.writes)
		}
	}
}

// An identifier the old parseID refused is 400 before any operation: a nil
// UUID in the path (huma has refused one that is not a UUID), a malformed id
// in a body, in the old order (the path's first).
func TestIdentifiersAreReadBeforeTheOperation(t *testing.T) {
	nilID := "00000000-0000-0000-0000-000000000000"
	for _, c := range []call{
		{"GET", base + "/tracks/" + nilID, "", 400},
		{"GET", base + "/tracks/nope", "", 400},
		{"PATCH", base + "/tracks/" + t1.String(), `{"album_id":"nope"}`, 400},
		{"PATCH", base + "/tracks/" + nilID, `{"album_id":"nope"}`, 400},
		{"PUT", base + "/tracks/" + t1.String() + "/album", `{"album_id":"nope"}`, 400},
		{"PUT", base + "/tracks/" + t1.String() + "/album", `{"album_id":"` + nilID + `"}`, 400},
		{"POST", base + "/albums", `{"title":"A","cover_asset_id":"nope"}`, 400},
		{"PATCH", base + "/albums/" + al1.String(), `{"cover_asset_id":"nope"}`, 400},
		{"GET", base + "/albums/" + nilID, "", 400},
		{"GET", base + "/playback-sessions/" + nilID + "/entries", "", 400},
		{"DELETE", base + "/playback-sessions/" + nilID, "", 400},
		{"POST", base + "/playback-sessions", `{"kind":"query","sort":"year"}`, 400},
		{"POST", base + "/playback-sessions", `{"kind":"query","artist_id":"nope"}`, 400},
		{"POST", base + "/playback-sessions", `{"kind":"song"}`, 400},
	} {
		f := &fake{}
		rec := do(newHandler(t, f), c.method, c.path, "alice", c.body)
		if rec.Code != c.status {
			t.Errorf("%s %s %s: %d %s", c.method, c.path, c.body, rec.Code, rec.Body)
		}
		if len(f.reads)+len(f.writes) != 0 {
			t.Errorf("%s %s %s: reached %v %v", c.method, c.path, c.body, f.reads, f.writes)
		}
	}
}

// The body's optional ids: an empty album or cover id is the zero id (clear),
// an absent one leaves the field; an assignment without an album clears it.
func TestOptionalIdsClearOrLeave(t *testing.T) {
	tr, al := t1.String(), al1.String()
	f := &fake{}
	h := newHandler(t, f)
	if rec := do(h, "PATCH", base+"/tracks/"+tr, "alice", `{"album_id":"  ","revision":4}`); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if f.patch.Album == nil || !f.patch.Album.IsZero() || f.revision != 4 {
		t.Errorf("an empty album id: %v revision %d", f.patch.Album, f.revision)
	}
	if rec := do(h, "PATCH", base+"/tracks/"+tr, "alice", `{"title":"x"}`); rec.Code != 200 || f.patch.Album != nil {
		t.Errorf("an absent album id: %d %v", rec.Code, f.patch.Album)
	}
	if rec := do(h, "PUT", base+"/tracks/"+tr+"/album", "alice", `{}`); rec.Code != 204 || !f.assigned.IsZero() {
		t.Errorf("an assignment without an album: %d %v", rec.Code, f.assigned)
	}
	if rec := do(h, "PUT", base+"/tracks/"+tr+"/album", "alice", `{"album_id":" `+al+` "}`); rec.Code != 204 || f.assigned != al1 {
		t.Errorf("an assignment: %d %v", rec.Code, f.assigned)
	}
	if rec := do(h, "POST", base+"/albums", "alice", `{"title":"A","cover_asset_id":""}`); rec.Code != 200 || !f.newAlbum.Cover.IsZero() {
		t.Errorf("an empty cover: %d %v", rec.Code, f.newAlbum.Cover)
	}
	if rec := do(h, "PATCH", base+"/albums/"+al, "alice", `{"cover_asset_id":""}`); rec.Code != 200 || f.albumPatch.Cover == nil || !f.albumPatch.Cover.IsZero() {
		t.Errorf("a cleared cover: %d %v", rec.Code, f.albumPatch.Cover)
	}
	if rec := do(h, "PATCH", base+"/albums/"+al, "alice", `{"title":"B"}`); rec.Code != 200 || f.albumPatch.Cover != nil {
		t.Errorf("an absent cover: %d %v", rec.Code, f.albumPatch.Cover)
	}
}

// What the request names reaches the operation: the track list's filters, the
// page, the playlist entry's key and revision, the reorder, the session's
// source.
func TestRoutesPassWhatTheRequestNames(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	if rec := do(h, "GET", base+"/tracks?query=q&sort=title&liked_only=true&artist_id=a&limit=7&offset=3", "alice", ""); rec.Code != 200 {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if want := (store.TrackQuery{Query: "q", Sort: "title", Artist: "a", LikedOnly: true, Limit: 7, Offset: 3}); f.trackQuery != want {
		t.Errorf("track query %+v", f.trackQuery)
	}
	if rec := do(h, "GET", base+"/albums", "alice", ""); rec.Code != 200 || f.limit != 50 || f.offset != 0 {
		t.Errorf("the default page: %d %d %d", rec.Code, f.limit, f.offset)
	}
	for _, q := range []string{"limit=0", "limit=201", "offset=-1"} {
		if rec := do(h, "GET", base+"/playlists?"+q, "alice", ""); rec.Code != 400 {
			t.Errorf("%s: %d", q, rec.Code)
		}
	}
	if rec := do(h, "POST", base+"/playlists/"+pl1.String()+"/entries", "alice", `{"track_id":"`+t1.String()+`","idempotency_key":"k","revision":5}`); rec.Code != 200 || f.key != "k" || f.revision != 5 {
		t.Errorf("add entry: %d key %q revision %d", rec.Code, f.key, f.revision)
	}
	if rec := do(h, "DELETE", base+"/playlists/"+pl1.String()+"/entries/e9?revision=6", "alice", ""); rec.Code != 204 || f.entry != "e9" || f.revision != 6 {
		t.Errorf("remove entry: %d %q %d", rec.Code, f.entry, f.revision)
	}
	e2 := id.Nth(2).String()
	if rec := do(h, "PUT", base+"/playlists/"+pl1.String()+"/entries/reorder", "alice", `{"revision":8,"entries":[{"entry_id":"`+e2+`","position":1}]}`); rec.Code != 204 ||
		!slices.Equal(f.positions, []music.EntryPosition{{Entry: e2, Position: 1}}) || f.revision != 8 {
		t.Errorf("reorder: %d %v %d", rec.Code, f.positions, f.revision)
	}
	art := id.Nth(3).String()
	rec := do(h, "POST", base+"/playback-sessions", "alice", `{"kind":"query","query":"q","sort":"album","artist_id":"`+art+`","liked_only":true}`)
	if want := (music.PlaybackSource{Kind: "query", Query: "q", Sort: "album", Artist: art, LikedOnly: true}); rec.Code != 200 || f.source != want {
		t.Errorf("session source: %d %+v", rec.Code, f.source)
	}
	var s MusicPlaybackSessionDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil || s.SessionID != s1.String() || s.OwnerID != int32(alice) || s.Status != "active" {
		t.Errorf("session body %s %v", rec.Body, err)
	}
}

func refusal(t *testing.T, err error) problem.Refusal {
	t.Helper()
	var r problem.Refusal
	if !errors.As(err, &r) {
		t.Fatalf("not a refusal: %v", err)
	}
	return r
}

// The old mapping (legacy: music.go:770-786), and the release precision the old
// CHECK refused its own row (amendment 438).
func TestFailMapsEachErrorToItsProblem(t *testing.T) {
	for _, c := range []struct {
		err  error
		code problem.Code
	}{
		{fmt.Errorf("%w: x", music.ErrInvalid), problem.AboutBadRequest},
		{music.ErrConflict, problem.AboutConflict},
		{fmt.Errorf("%w: %w", music.ErrConflict, errors.New("cell")), problem.AboutConflict},
		{fmt.Errorf("%w: %w", music.ErrPlaybackExpired, errors.New("cell")), problem.AboutGone},
		{music.ErrPlaybackTooLarge, problem.AboutRequestEntityTooLarge},
		{fmt.Errorf("%w: %w", music.ErrNotFound, errors.New("cell")), problem.AboutNotFound},
		{fmt.Errorf("read: %w", db.ErrNoRows), problem.AboutNotFound},
		{music.ErrReleasePrecision, problem.MusicTrackReleasePrecisionInvalid},
	} {
		if got := refusal(t, fail(c.err)); got.Code != c.code {
			t.Errorf("%v: %s, want %s", c.err, got.Code, c.code)
		}
	}
	plain := errors.New("boom")
	if err := fail(plain); !errors.Is(err, plain) || errors.As(err, new(problem.Refusal)) {
		t.Errorf("an error that is no refusal stays the internal error: %v", err)
	}
	if fail(nil) != nil {
		t.Error("nil is nil")
	}
}

// A refusal of the operations reaches the wire with its status.
func TestRefusalsReachTheWire(t *testing.T) {
	for _, c := range []struct {
		err    error
		status int
	}{
		{music.ErrNotFound, 404}, {music.ErrConflict, 409}, {music.ErrPlaybackExpired, 410},
		{music.ErrPlaybackTooLarge, 413}, {music.ErrInvalid, 400}, {music.ErrReleasePrecision, 500},
		{errors.New("boom"), 500},
	} {
		for _, k := range everyCall() {
			f := &fake{err: c.err}
			if rec := do(newHandler(t, f), k.method, k.path, "alice", k.body); rec.Code != c.status {
				t.Errorf("%v %s %s: %d", c.err, k.method, k.path, rec.Code)
			}
		}
	}
}

// INV-73: a list field is [], never null; the omitempty lists of a track and
// an album are left out when empty, as the old DTOs did.
func TestEmptyListsEncodeAsArrays(t *testing.T) {
	f := &fake{}
	h := newHandler(t, f)
	for _, path := range []string{"/tracks", "/albums", "/artists", "/playlists", "/playlists/" + pl1.String() + "/entries", "/playback-sessions/" + s1.String() + "/entries"} {
		rec := do(h, "GET", base+path, "alice", "")
		var m map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
			t.Fatalf("%s: %v %s", path, err, rec.Body)
		}
		if items, ok := m["items"].([]any); !ok || len(items) != 0 {
			t.Errorf("%s: items %v", path, m["items"])
		}
	}
	for name, v := range map[string]any{"track": trackDTO(music.Track{}), "album": albumDTO(music.Album{})} {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range []string{`"artists"`, `"overrides"`, `"tracks"`, "null"} {
			if strings.Contains(string(b), k) {
				t.Errorf("%s: %s in %s", name, k, b)
			}
		}
	}
}

// The answers carry what the operations gave: an album's cover, a playlist's
// derived cover (absent for none), a playlist entry's track and the playlist's
// revision, a track's credits.
func TestAnswersCarryWhatTheOperationsGave(t *testing.T) {
	cover := id.Nth(40)
	taken := time.Date(2020, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))
	tr := music.Track{ID: t1, Owner: alice, Designation: music.Music, TakenAt: &taken,
		Artists: []music.Credit{{Artist: ar1, DisplayName: "A", Role: "track_artist"}}}
	f := &fake{
		track:    tr,
		album:    music.Album{ID: al1, Owner: alice, Title: "Al", Cover: cover, Tracks: []music.Track{tr}},
		playlist: ops.Playlist{Playlist: music.Playlist{ID: pl1, Owner: alice, Title: "P"}},
		entries:  []music.PlaylistEntry{{ID: "e1", Playlist: pl1, Track: t1, Available: true, TrackValue: &tr}, {ID: "e2", Playlist: pl1, SavedTitle: "gone"}},
	}
	h := newHandler(t, f)
	var al MusicAlbumDTO
	if err := json.Unmarshal(do(h, "GET", base+"/albums/"+al1.String(), "alice", "").Body.Bytes(), &al); err != nil {
		t.Fatal(err)
	}
	if al.CoverAssetID == nil || *al.CoverAssetID != cover.String() || len(al.Tracks) != 1 || al.Tracks[0].TrackID != t1.String() {
		t.Errorf("album %+v", al)
	}
	if got := al.Tracks[0].TakenAt; got == nil || got.Location() != time.UTC || !got.Equal(taken) {
		t.Errorf("taken at %v", got)
	}
	rec := do(h, "GET", base+"/playlists/"+pl1.String(), "alice", "")
	if strings.Contains(rec.Body.String(), "cover_asset_id") {
		t.Errorf("a playlist with no cover: %s", rec.Body)
	}
	f.playlist.Cover = cover
	rec = do(h, "GET", base+"/playlists/"+pl1.String(), "alice", "")
	var p MusicPlaylistDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || p.CoverAssetID != cover.String() {
		t.Errorf("a playlist with a cover: %s %v", rec.Body, err)
	}
	var es MusicPlaylistEntriesResponseDTO
	if err := json.Unmarshal(do(h, "GET", base+"/playlists/"+pl1.String()+"/entries", "alice", "").Body.Bytes(), &es); err != nil {
		t.Fatal(err)
	}
	if es.Revision != 7 || len(es.Items) != 2 || es.Items[0].Track == nil || len(es.Items[0].Track.Artists) != 1 ||
		es.Items[1].Track != nil || es.Items[1].TrackID != nil || es.Items[1].SavedTitle != "gone" {
		t.Errorf("entries %+v", es)
	}
}
