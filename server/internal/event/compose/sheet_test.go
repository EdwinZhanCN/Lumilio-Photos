package compose_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/event/compose"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// A sheet is the cover and the best three that are well apart from it and from each other.
func TestFrames(t *testing.T) {
	at := func(name string, minute int) compose.Frame {
		return compose.Frame{Asset: name, Taken: day.Add(time.Duration(minute) * time.Minute)}
	}
	with := func(f compose.Frame, liked bool, rating int64) compose.Frame {
		f.Liked, f.Rating = liked, rating
		return f
	}
	for _, c := range []struct {
		name, cover string
		members     []compose.Frame
		want        string
	}{
		{"no cover", "", nil, ""},
		{"only the cover", "a", []compose.Frame{at("a", 0)}, "a"},
		{"a cover with no thumbnail", "z", []compose.Frame{at("a", 0)}, "z a"},
		{"fewer than a sheet", "b", []compose.Frame{at("a", 0), at("b", 1), at("c", 2)}, "b a c"},
		// One of each burst before a second of any.
		{"bursts", "a", []compose.Frame{at("a", 0), at("b", 1), at("c", 2), at("d", 600), at("e", 601), at("f", 1200), at("g", 1201)}, "a c d g"},
		{"a long burst at the end", "breakfast", []compose.Frame{at("breakfast", 0), at("hike", 120), at("lunch", 240), at("x", 480), at("y", 481), at("z", 482)}, "breakfast hike lunch z"},
		{"out of order", "b", []compose.Frame{at("d", 90), at("b", 30), at("a", 0), at("c", 60)}, "b a c d"},
		{"two liked at once", "a", []compose.Frame{at("a", 0), with(at("b", 30), true, 0), with(at("c", 31), true, 0), at("d", 60), at("e", 90)}, "a c d e"},
		{"all at once", "b", []compose.Frame{at("a", 0), at("b", 0), at("c", 0), at("d", 0), at("e", 0)}, "b a c d"},
		{"rated and liked", "a", []compose.Frame{at("a", 0), with(at("b", 1), false, 3), at("c", 2), with(at("d", 3), true, 0), with(at("e", 4), false, 5), at("f", 5), at("g", 6)}, "a b d e"},
	} {
		if got := strings.Join(compose.Frames(c.cover, c.members), " "); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

func (r *routes) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := write(t, r, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := tx.Exec(sql, args...)
		return struct{}{}, err
	})); err != nil {
		t.Fatal(err)
	}
}

func (r *routes) thumbnail(t *testing.T, a assetstoretest.Inserted) {
	t.Helper()
	r.exec(t, `INSERT INTO thumbnails (asset_id, size, artifact_fence, artifact_version, artifact_name, mime_type, created_at)
		VALUES (?1, 'small', 'f', 'v', 'n', 'image/webp', 1)`, a.Asset.String())
}

// place puts Assets in a location cluster of their owner with a city and a
// geocode state.
func (r *routes) place(t *testing.T, n uint64, user owner.UserID, city, status string, assets ...assetstoretest.Inserted) {
	t.Helper()
	c := id.Nth(n).String()
	r.exec(t, `INSERT INTO location_clusters (cluster_id, owner_id, repository_id, geohash, centroid_latitude, centroid_longitude, city, country, geocode_status, created_at, updated_at)
		VALUES (?1, ?2, ?3, ?4, 0, 0, ?5, 'Japan', ?6, 1, 1)`, c, int64(user), r.p.w.repo[user].String(), fmt.Sprint(n), city, status)
	for _, a := range assets {
		r.exec(t, `INSERT INTO location_cluster_assets (cluster_id, asset_id, created_at) VALUES (?1, ?2, 1)`, c, a.Asset.String())
	}
}

// The reads of an Event carry its sheet and the names of its places; the
// route is its located members in capture order.
func TestSheetAndRoute(t *testing.T) {
	p := newDelivery(routeWorld(t))
	w := p.w
	r := &routes{p: p, scope: owner.Of(w.alice)}
	var in []assetstoretest.Inserted
	for i := range 6 {
		in = append(in, w.add(w.alice, fmt.Sprintf("%d.jpg", i), asset.Photo, day.Add(time.Duration(i)*time.Minute)))
	}
	w.locate(in[0], 35, 135)
	w.locate(in[1], 35, 135)
	w.locate(in[3], 35.001, 135.001)
	w.locate(in[4], 35, 135)
	p.changed()
	p.mustRun()
	evs := p.events()
	if len(evs) != 1 {
		t.Fatalf("events = %+v", evs)
	}
	ev := evs[0].ID
	detail := func() compose.Detail {
		t.Helper()
		d, err := read(t, r, compose.Read(r.scope, w.alice, ev, ""))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	// Before any thumbnail is made the sheet is the cover, and no place has a name.
	if d := detail(); !slices.Equal(d.Frames, []string{d.CoverAsset}) || d.Places == nil || len(d.Places) != 0 {
		t.Errorf("before the thumbnails: %v at %v", d.Frames, d.Places)
	}
	for _, a := range in[:5] { // 5 has none yet
		r.thumbnail(t, a)
	}
	r.place(t, 9001, w.alice, "Nara", "resolved", in[3])
	r.place(t, 9002, w.alice, " Kyoto ", "cached", in[0], in[1])
	r.place(t, 9003, w.alice, "", "resolved", in[4]) // its country names it
	r.place(t, 9004, w.alice, "Osaka", "pending", in[2])
	d := detail()
	if want := []string{in[0].Asset.String(), in[1].Asset.String(), in[2].Asset.String(), in[4].Asset.String()}; d.CoverAsset != want[0] || !slices.Equal(d.Frames, want) {
		t.Errorf("frames = %v, want %v", d.Frames, want)
	}
	if want := []string{"Kyoto", "Japan", "Nara"}; !slices.Equal(d.Places, want) {
		t.Errorf("places = %v, want %v", d.Places, want)
	}
	page, err := read(t, r, compose.List(r.scope, w.alice, compose.ListQuery{Limit: 5, Repository: w.repo[w.alice].String()}))
	if err != nil || len(page.Events) != 1 || !slices.Equal(page.Events[0].Frames, d.Frames) || !slices.Equal(page.Events[0].Places, d.Places) {
		t.Errorf("list of her repository = %+v, %v", page, err)
	}
	// 0 and 1 are one stay; 4 is a return.
	route, err := read(t, r, compose.Route(r.scope, w.alice, ev))
	if want := []compose.Point{{Latitude: 35, Longitude: 135}, {Latitude: 35.001, Longitude: 135.001}, {Latitude: 35, Longitude: 135}}; err != nil || !slices.Equal(route, want) {
		t.Errorf("route = %v, %v", route, err)
	}
	// A trashed member leaves the frames, the places and the route.
	if _, err := write(t, r, db.Write[assetstore.TrashOutcome](func(tx db.Tx) (assetstore.TrashOutcome, error) { return assetstoretest.Trash(tx, in[3]) })); err != nil {
		t.Fatal(err)
	}
	if d := detail(); !slices.Equal(d.Places, []string{"Kyoto", "Japan"}) {
		t.Errorf("places without the trashed = %v", d.Places)
	}
	if route, err := read(t, r, compose.Route(r.scope, w.alice, ev)); err != nil || len(route) != 1 {
		t.Errorf("route without the trashed = %v, %v", route, err)
	}
	if route, err := read(t, r, compose.Route(owner.Of(w.bob), w.bob, ev)); err != nil || route == nil || len(route) != 0 {
		t.Errorf("bob's route of her event = %v, %v", route, err)
	}
}

// Narrowed to a Repository, an Event shows the frames and places of its members
// there, however the id is written; a merged Event's id has its survivor's route.
func TestSheetInARepositoryAndRouteOfAMergedEvent(t *testing.T) {
	r := newRoutes(t)
	w := r.p.w
	other := w.repo[w.bob] // a Repository belongs to nobody
	elsewhere, err := write(t, r, db.Write[assetstoretest.Inserted](func(tx db.Tx) (assetstoretest.Inserted, error) {
		return assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: other, Name: "d.jpg", Type: asset.Photo, Taken: day.Add(2 * time.Minute)})
	}))
	if err != nil {
		t.Fatal(err)
	}
	w.locate(r.a, 35, 135)
	w.locate(r.c, 35.001, 135.001)
	r.p.changed()
	r.p.mustRun()
	for _, a := range []assetstoretest.Inserted{r.a, r.b, r.c, elsewhere} {
		r.thumbnail(t, a)
	}
	r.place(t, 9001, w.alice, "Kyoto", "resolved", r.a)
	r.place(t, 9002, w.alice, "KYOTO", "resolved", r.b)
	r.exec(t, `INSERT INTO location_clusters (cluster_id, owner_id, repository_id, geohash, centroid_latitude, centroid_longitude, city, geocode_status, created_at, updated_at)
		VALUES (?1, ?2, ?3, 'x', 0, 0, 'Nara', 'resolved', 1, 1)`, id.Nth(9003).String(), int64(w.alice), other.String())
	r.exec(t, `INSERT INTO location_cluster_assets (cluster_id, asset_id, created_at) VALUES (?1, ?2, 1)`, id.Nth(9003).String(), elsewhere.Asset.String())
	at := func(repository string) compose.Detail {
		t.Helper()
		d, err := read(t, r, compose.Read(r.scope, w.alice, r.first, repository))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	a, b, d := r.a.Asset.String(), r.b.Asset.String(), elsewhere.Asset.String()
	for repository, want := range map[string][2][]string{
		"":                       {{a, b, d}, {"KYOTO", "Nara"}},
		w.repo[w.alice].String(): {{a, b}, {"KYOTO"}},
		other.String():           {{d}, {"Nara"}},
		" " + strings.ToUpper(other.String()) + " ": {{d}, {"Nara"}},
	} {
		if got := at(repository); !slices.Equal(got.Frames, want[0]) || !slices.Equal(got.Places, want[1]) {
			t.Errorf("in %q: %v at %v, want %v", repository, got.Frames, got.Places, want)
		}
	}
	if _, err := write(t, r, compose.Merge(r.scope, w.alice, []string{r.first.String(), r.second.String()}, r.first.String())); err != nil {
		t.Fatal(err)
	}
	route, err := read(t, r, compose.Route(r.scope, w.alice, r.second))
	if want := []compose.Point{{Latitude: 35, Longitude: 135}, {Latitude: 35.001, Longitude: 135.001}}; err != nil || !slices.Equal(route, want) {
		t.Errorf("route of the merged = %v, %v", route, err)
	}
}
