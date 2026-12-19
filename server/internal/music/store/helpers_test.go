package store_test

import (
	"encoding/json"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
	"lumilio.dev/server/internal/music/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

var (
	tracks    = store.Tracks{}
	albums    = store.Albums{}
	artists   = store.Artists{}
	playlists = store.Playlists{}
	sessions  = store.PlaybackSessions{}
)

// world is a catalog with two users, each with a Repository.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	now        time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, assetstore.Schema, store.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC), repo: map[owner.UserID]id.ID{}}
	d.SetNow(w.now)
	reg := func(name string) owner.UserID {
		r, err := catalogtest.Write(t, d, authstore.Users{}.Register(authstore.Registration{Username: name, PasswordHash: "h", UserHandle: []byte("handle-" + name)}))
		if err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		return r.User.ID
	}
	w.alice, w.bob = reg("alice"), reg("bob")
	loc, err := catalogtest.Write(t, d, storagestore.Locations{}.EnsureDefault(storagestore.NewLocation{ID: id.Nth(1001), Name: "Default", Path: "/data"}))
	if err != nil {
		t.Fatalf("location: %v", err)
	}
	rules := storage.VolumeRules{Case: "sensitive", Norm: "nfc"}
	if _, err := catalogtest.Write(t, d, storagestore.Repositories{}.CreatePrimary(storagestore.NewRepository{
		ID: id.Nth(2000), Name: "primary", Path: "/data/primary", Location: loc.Location.ID, Rules: rules,
		Event: storage.RoleOnCreatePrimary, Role: storage.RolePrimary,
	})); err != nil {
		t.Fatalf("primary: %v", err)
	}
	for i, u := range []owner.UserID{w.alice, w.bob} {
		path := "/data/r" + string(rune('1'+i))
		r, err := catalogtest.Write(t, d, storagestore.Repositories{}.Create(storagestore.NewRepository{
			ID: id.Nth(uint64(2001 + i)), Name: path, Path: path, Location: loc.Location.ID, Rules: rules,
			Event: storage.RoleOnCreateRegular, Role: storage.RoleRegular,
		}))
		if err != nil {
			t.Fatalf("repository %s: %v", path, err)
		}
		w.repo[u] = r.ID
	}
	return w
}

func (w *world) tick(d time.Duration) time.Time {
	w.now = w.now.Add(d)
	w.d.SetNow(w.now)
	return w.now
}

func do[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := catalogtest.Write(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := catalogtest.Read(w.t, w.d, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func look[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func (w *world) count(query string, args ...any) int64 {
	w.t.Helper()
	return view(w, db.Read[int64](func(q db.Query) (int64, error) {
		var n int64
		err := q.Row(query, args...).Scan(&n)
		return n, err
	}))
}

// doc is a metadata document of an audio file.
type doc map[string]any

func (d doc) raw() json.RawMessage {
	b, _ := json.Marshal(d) // a map of strings and numbers always encodes
	return b
}

// audio inserts an audio Asset of user, which the follower gives a track, and
// returns its id.
func (w *world) audio(user owner.UserID, name string) id.ID {
	w.t.Helper()
	return w.insert(user, name, asset.Audio)
}

func (w *world) insert(user owner.UserID, name string, typ asset.Type) id.ID {
	w.t.Helper()
	return w.ins(user, name, typ).Asset
}

func (w *world) ins(user owner.UserID, name string, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	var in assetstoretest.Inserted
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: name, Type: typ})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("insert %s: %v", name, err)
	}
	return in
}

// extract is the metadata apply of pipeline/compose: the Asset's facts, then
// the music track (INV-59).
func (w *world) extract(user owner.UserID, aid id.ID, d doc) {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		applied, err := assetstoretest.ApplyMetadata(tx, aid, assetstoretest.Metadata{Specific: d.raw()})
		if err != nil {
			return struct{}{}, err
		}
		return store.SyncTrack(owner.Of(user), aid, applied.Specific)(tx)
	}))
	if err != nil {
		w.t.Fatalf("extract: %v", err)
	}
}

func (w *world) track(user owner.UserID, aid id.ID) music.Track {
	w.t.Helper()
	return view(w, tracks.Get(owner.Of(user), aid))
}

// purge deletes an Asset permanently.
func (w *world) purge(in assetstoretest.Inserted) {
	w.t.Helper()
	_, err := catalogtest.Write(w.t, w.d, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		if _, err := assetstoretest.Trash(tx, in); err != nil {
			return struct{}{}, err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{in.Entry}})
		return struct{}{}, err
	}))
	if err != nil {
		w.t.Fatalf("purge: %v", err)
	}
}

func str(s string) *string { return &s }
func i64(n int64) *int64   { return &n }

// digestColumns are the columns whose values a refused call must not change.
var digestColumns = map[string][]string{
	"music_tracks":            {"track_id", "designation", "album_id", "title", "artist_name", "revision", "updated_at"},
	"music_albums":            {"album_id", "title", "favorite", "cover_asset_id", "revision", "updated_at"},
	"music_artists":           {"artist_id", "display_name", "favorite", "revision", "updated_at"},
	"music_album_artists":     {"album_id", "artist_id", "position"},
	"music_track_artists":     {"track_id", "artist_id", "position"},
	"music_track_overrides":   {"track_id", "field", "value", "is_present"},
	"music_track_lyrics":      {"track_id", "content", "revision"},
	"music_playlists":         {"playlist_id", "title", "description", "revision", "updated_at"},
	"music_playlist_entries":  {"entry_id", "track_id", "position", "saved_title", "updated_at"},
	"music_playback_sessions": {"session_id", "status", "updated_at"},
	"music_playback_entries":  {"entry_id", "sequence", "track_id"},
}

// digest is every row of a table, as text, in key order.
func (w *world) digest(table string) string {
	w.t.Helper()
	expr := ""
	for i, c := range digestColumns[table] {
		if i > 0 {
			expr += " || ',' || "
		}
		expr += "quote(" + c + ")"
	}
	return view(w, db.Read[string](func(q db.Query) (string, error) {
		var out *string
		err := q.Row(`SELECT group_concat(r, '|') FROM (SELECT ` + expr + ` AS r FROM ` + table + ` ORDER BY 1)`).Scan(&out)
		if out == nil {
			return "", err
		}
		return *out, err
	}))
}
