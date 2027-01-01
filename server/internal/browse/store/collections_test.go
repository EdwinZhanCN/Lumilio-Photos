package store_test

import (
	"strconv"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/place"
	placestore "lumilio.dev/server/internal/place/store"
)

func TestRatedAndLiked(t *testing.T) {
	w := newWorld(t)
	w.library()
	all := owner.Everyone()
	rated := view(w, browser.Rated(all, 5, 20, 0))
	if len(rated) != 2 || rated[0].OriginalFilename != "tokyo.jpg" && rated[0].OriginalFilename != "paris-1.jpg" {
		t.Fatalf("rated 5 = %v", fileNames(rated))
	}
	// Newest upload first: tokyo was uploaded after paris-1.
	if fileNames(rated)[0] != "tokyo.jpg" || fileNames(rated)[1] != "paris-1.jpg" {
		t.Errorf("rated 5 order = %v", fileNames(rated))
	}
	if page := view(w, browser.Rated(all, 5, 1, 1)); len(page) != 1 || page[0].OriginalFilename != "paris-1.jpg" {
		t.Errorf("rated page = %v", fileNames(page))
	}
	// Rating 0 is a stored rating (new files have it), not "unrated": a file whose rating was cleared has none.
	if r := view(w, browser.Rated(all, 0, 20, 0)); !equal(fileNames(r), []string{"pending.jpg", "plain.png", "song.mp3", "clip.mp4"}) {
		t.Errorf("rated 0 = %v", fileNames(r))
	}
	liked := view(w, browser.Liked(all, 20, 0))
	if want := []string{"bob.jpg", "paris-1.jpg"}; !equal(fileNames(liked), want) {
		t.Errorf("liked = %v, want %v", fileNames(liked), want)
	}
	if got := view(w, browser.Liked(owner.Of(w.alice), 20, 0)); !equal(fileNames(got), []string{"paris-1.jpg"}) {
		t.Errorf("alice's liked = %v", fileNames(got))
	}
	// Not listed items are listed here: these reads are of assets, not of the wall.
	w.add(photo{name: "late.jpg", rating: ptr(int64(5)), pending: true})
	if len(view(w, browser.Rated(all, 5, 20, 0))) != 3 {
		t.Error("a pending asset is not rated")
	}
}

func fileNames(as []assetstore.Asset) []string {
	out := []string{}
	for _, a := range as {
		out = append(out, a.OriginalFilename)
	}
	return out
}

func TestMapPoints(t *testing.T) {
	w := newWorld(t)
	w.library()
	w.add(photo{name: "bob-north.jpg", user: w.bob, taken: day(4), lat: ptr(60.0), lon: ptr(-175.0)})
	w.add(photo{name: "video-gps.mp4", typ: asset.Video, taken: day(3), lat: ptr(48.0), lon: ptr(2.0)})
	all := owner.Everyone()
	points := func(sc owner.Scope, q store.MapQuery) store.MapPage {
		if q.Limit == 0 {
			q.Limit = 1000
		}
		return view(w, browser.MapPoints(sc, q))
	}
	page := points(all, store.MapQuery{})
	var got []string
	for _, p := range page.Points {
		got = append(got, p.OriginalFilename)
	}
	if want := []string{"paris-1.jpg", "tokyo.jpg", "bob-north.jpg"}; !equal(got, want) || page.Total != 3 {
		t.Errorf("points = %v of %d, want %v (a video has no point)", got, page.Total, want)
	}
	if p := page.Points[0]; p.Latitude != 48.85 || p.Longitude != 2.35 || p.TakenTime == nil || p.Asset.IsZero() || p.UploadTime.IsZero() {
		t.Errorf("point = %+v", p)
	}
	// A point has the name of its place once that is known.
	named := page.Points[0].Asset
	w.run(func(tx db.Tx) error {
		if _, err := tx.Exec(`INSERT INTO location_clusters (cluster_id, owner_id, repository_id, geohash, centroid_latitude, centroid_longitude, city, geocode_status, created_at, updated_at)
			VALUES (?1, ?2, ?3, 'u09', 48.85, 2.35, 'Paris', 'resolved', 1, 1)`, id.Nth(9001).String(), int64(w.alice), w.r1.String()); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO location_cluster_assets (cluster_id, asset_id, created_at) VALUES (?1, ?2, 1)`, id.Nth(9001).String(), named.String())
		return err
	})
	for _, p := range points(all, store.MapQuery{}).Points {
		if (p.Place != nil && *p.Place == "Paris") != (p.Asset == named) {
			t.Errorf("%s is in %v", p.OriginalFilename, p.Place)
		}
	}
	if page := points(all, store.MapQuery{Limit: 1, Offset: 1}); len(page.Points) != 1 || page.Points[0].OriginalFilename != "tokyo.jpg" || page.Total != 3 {
		t.Errorf("a page = %+v", page)
	}
	f := func(v float64) *float64 { return &v }
	viewport := func(s, n, wst, e float64) browse.Viewport {
		return browse.Viewport{South: f(s), North: f(n), West: f(wst), East: f(e)}
	}
	if page := points(all, store.MapQuery{View: viewport(48, 49, 2, 3)}); page.Total != 1 || page.Points[0].OriginalFilename != "paris-1.jpg" {
		t.Errorf("paris = %+v", page)
	}
	if page := points(all, store.MapQuery{View: viewport(-90, 90, 100, -170)}); page.Total != 2 {
		t.Errorf("across the antimeridian = %+v", page)
	}
	if page := points(all, store.MapQuery{Repository: ptr(w.r2.String())}); page.Total != 0 || page.Points == nil {
		t.Errorf("repository two = %+v", page)
	}
	if page := points(owner.Of(w.bob), store.MapQuery{}); page.Total != 1 || page.Points[0].OriginalFilename != "bob-north.jpg" {
		t.Errorf("bob's = %+v", page)
	}
}

func TestTagSummaries(t *testing.T) {
	w := newWorld(t)
	w.library()
	all := owner.Everyone()
	got := view(w, browser.TagSummaries(all, store.TagQuery{Limit: 50}))
	if len(got) != 2 || got[0].TagName != "paris" || got[0].AssetCount != 3 || got[1].TagName != "holiday" || got[1].AssetCount != 1 {
		t.Fatalf("summaries = %+v", got)
	}
	if got[0].Source != "user" || got[0].Cover == nil || got[0].LastUsedAt == nil {
		t.Errorf("summary = %+v", got[0])
	}
	// The cover is the newest by capture.
	if want := w.assetID("paris-1.jpg"); *got[0].Cover != want {
		t.Errorf("cover = %v, want %v", *got[0].Cover, want)
	}
	if g := view(w, browser.TagSummaries(owner.Of(w.alice), store.TagQuery{Limit: 50})); g[0].AssetCount != 2 {
		t.Errorf("alice's paris = %+v", g)
	}
	if g := view(w, browser.TagSummaries(all, store.TagQuery{Limit: 50, Text: ptr("hol")})); len(g) != 1 || g[0].TagName != "holiday" {
		t.Errorf("text = %+v", g)
	}
	if g := view(w, browser.TagSummaries(all, store.TagQuery{Limit: 50, Source: ptr("zeroshot")})); len(g) != 0 {
		t.Errorf("source = %+v", g)
	}
	if g := view(w, browser.TagSummaries(all, store.TagQuery{Limit: 1, Offset: 1})); len(g) != 1 || g[0].TagName != "holiday" {
		t.Errorf("page = %+v", g)
	}
	if g := view(w, browser.TagSummaries(all, store.TagQuery{Limit: 50, Repository: ptr(w.r2.String())})); len(g) != 0 {
		t.Errorf("repository = %+v", g)
	}
}

func (w *world) assetID(name string) id.ID {
	w.t.Helper()
	var s string
	view(w, db.Read[struct{}](func(q db.Query) (struct{}, error) {
		return struct{}{}, q.Row(`SELECT asset_id FROM assets WHERE original_filename = ?1`, name).Scan(&s)
	}))
	v, _ := id.Parse(s)
	return v
}

func TestFolders(t *testing.T) {
	w := newWorld(t)
	w.add(photo{name: "root.jpg", taken: day(10)})
	w.add(photo{name: "trips/paris/a.jpg", taken: day(9)})
	w.add(photo{name: "trips/paris/b.mp4", typ: asset.Video, taken: day(8)})
	w.add(photo{name: "trips/paris/old/c.jpg", taken: day(2)})
	w.add(photo{name: "trips/tokyo/d.jpg", taken: day(7)})
	w.add(photo{name: "inbox/hidden.jpg", taken: day(7)})
	w.add(photo{name: ".lumilio/cache/x.jpg", taken: day(7)})
	w.add(photo{name: "other/e.jpg", user: w.bob, taken: day(6)})
	all := owner.Everyone()

	root := view(w, browser.Folders(all, nil, ""))
	var paths []string
	for _, f := range root {
		paths = append(paths, f.Path)
	}
	if want := []string{"other", "trips"}; !equal(paths, want) {
		t.Fatalf("root folders = %v, want %v", paths, want)
	}
	trips := root[1]
	if trips.AssetCount != 4 || trips.PhotoCount != 3 || trips.VideoCount != 1 || trips.AudioCount != 0 || trips.Depth != 1 || trips.Name != "trips" ||
		trips.RepositoryName != "One" || trips.Repository != w.r1 {
		t.Errorf("trips = %+v", trips)
	}
	if trips.DateStart == nil || !trips.DateStart.Equal(day(2)) || !trips.DateEnd.Equal(day(9)) || *trips.Cover != w.assetID("a.jpg") {
		t.Errorf("trips dates = %v %v cover %v", trips.DateStart, trips.DateEnd, trips.Cover)
	}
	sub := view(w, browser.Folders(all, nil, "trips"))
	if len(sub) != 2 || sub[0].Path != "trips/paris" || sub[0].AssetCount != 3 || sub[0].Depth != 2 || sub[1].Path != "trips/tokyo" {
		t.Errorf("trips folders = %+v", sub)
	}
	if got := view(w, browser.Folders(owner.Of(w.alice), nil, "")); len(got) != 1 || got[0].Path != "trips" {
		t.Errorf("alice's = %+v", got)
	}
	if got := view(w, browser.Folders(all, ptr(w.r2.String()), "")); len(got) != 0 {
		t.Errorf("repository two = %+v", got)
	}
	if got := view(w, browser.Folders(all, nil, "trips/tokyo")); len(got) != 0 {
		t.Errorf("a leaf has no folders: %+v", got)
	}

	s := view(w, browser.FolderSummary(all, w.r1, "trips"))
	if s.AssetCount != 4 || s.PhotoCount != 3 || s.VideoCount != 1 || s.Name != "trips" || s.RepositoryName != "One" || s.Cover == nil {
		t.Errorf("summary = %+v", s)
	}
	if s := view(w, browser.FolderSummary(all, w.r1, "")); s.AssetCount != 6 {
		t.Errorf("root summary = %+v (the folders of the server are not counted)", s)
	}
	empty := view(w, browser.FolderSummary(all, w.r2, "nothing"))
	if empty.AssetCount != 0 || empty.DateStart != nil || empty.DateEnd != nil || empty.Cover != nil || empty.RepositoryName != "Two" || empty.Depth != 1 {
		t.Errorf("empty = %+v", empty)
	}
	if s := view(w, browser.FolderSummary(all, id.Nth(9), "x")); s.RepositoryName != "" || s.AssetCount != 0 {
		t.Errorf("unknown repository = %+v", s)
	}
}

func TestFilterOptions(t *testing.T) {
	w := newWorld(t)
	w.library()
	w.add(photo{name: "bobs.jpg", user: w.bob, specific: `{"camera_model":"Fuji X100","lens_model":""}`})
	w.add(photo{name: "number.jpg", specific: `{"camera_model":42}`})
	got := view(w, browser.FilterOptions(owner.Everyone()))
	if want := []string{"Canon EOS R5", "Fuji X100", "Sony A7"}; !equal(got.CameraModels, want) {
		t.Errorf("cameras = %v, want %v", got.CameraModels, want)
	}
	if want := []string{"FE 50", "RF 24", "RF 50"}; !equal(got.Lenses, want) {
		t.Errorf("lenses = %v, want %v", got.Lenses, want)
	}
	mine := view(w, browser.FilterOptions(owner.Of(w.bob)))
	if !equal(mine.CameraModels, []string{"Fuji X100"}) || len(mine.Lenses) != 0 || mine.Lenses == nil {
		t.Errorf("bob's = %+v", mine)
	}
}

// resolvePlaces enables geocoding, projects the located Assets of each user into
// clusters through the place unit's own transactions and resolves each cluster
// to the names given by its geohash.
func (w *world) resolvePlaces(names map[string]placeNames, users ...owner.UserID) {
	w.t.Helper()
	g := place.DefaultGeocoding()
	g.Provider = place.ProviderNominatim
	g.NominatimEndpoint = "https://geo.example.org/reverse"
	must(w, placestore.Geocoding{}.Set(owner.System(), g))
	next := uint64(9000)
	newID := func() id.ID { next++; return id.Nth(next) }
	for _, user := range users {
		for turns := 0; ; turns++ {
			row := view(w, placestore.Projection{}.Row(owner.System(), w.r1, user))
			if row == nil || row.Published >= row.Source {
				break
			}
			if turns > 50 {
				w.t.Fatal("the projection did not settle")
			}
			p := view(w, placestore.Projection{}.Prepare(owner.System(), w.r1, user, row.Source, newID))
			if p.Noop {
				break
			}
			must(w, placestore.Projection{}.Commit(owner.System(), p, uint64(row.Source)))
		}
	}
	row := view(w, placestore.Resolution{}.Row())
	var items []placestore.Resolved
	for _, c := range view(w, placestore.Clusters{}.List(owner.System(), placestore.ListQuery{Limit: 100})).Clusters {
		n, ok := names[c.Geohash]
		if !ok {
			continue
		}
		cid, err := id.Parse(c.ID)
		if err != nil {
			w.t.Fatal(err)
		}
		items = append(items, placestore.Resolved{
			Cluster: cid, Geohash: c.Geohash, Latitude: c.Latitude, Longitude: c.Longitude, Event: n.event,
			SourceKey: "sk-" + c.Geohash, Provider: "nominatim", Language: "en", Label: ptr(n.label), City: ptr(n.city), Region: ptr(n.region), Country: ptr(n.country),
			Raw: []byte(`{}`),
		})
	}
	must(w, placestore.Resolution{}.Commit(owner.System(), placestore.PreparedResolution{Revision: int64(row.Source), Items: items, Complete: true}, row.Version))
}

type placeNames struct {
	event                        place.ClusterEvent
	city, region, country, label string
}

func TestPlaceAssets(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	// Paris and Tokyo are alice's; bob's one is near Tokyo.
	bobTokyo := w.add(photo{name: "bob-tokyo.jpg", user: w.bob, taken: day(3), lat: ptr(35.6801), lon: ptr(139.6901)})
	// The geohash of a located Asset is its cluster; the cluster takes the names of its geohash.
	hash := func(lat, lon float64) string { h, _ := asset.Geohash(lat, lon, 7); return h }
	parisHash, tokyoHash := hash(48.85, 2.35), hash(35.68, 139.69)
	w.resolvePlaces(map[string]placeNames{
		parisHash: {event: place.ClusterOnProviderOk, city: "Paris", region: "Ile-de-France", country: "France"},
		tokyoHash: {event: place.ClusterOnProviderOk, label: "Tokyo area", country: "Japan"},
	}, w.alice, w.bob)
	key := func(name, region, country string) place.Key {
		k, err := place.DecodeKey(place.EncodeKey(name, region, country))
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	all := owner.Everyone()
	ids := func(sc owner.Scope, repo *string, k place.Key) map[id.ID]bool {
		out := map[id.ID]bool{}
		for _, a := range view(w, browser.PlaceAssets(sc, repo, k)) {
			out[a] = true
		}
		return out
	}
	// The name is the first of city, region, country and label that is not blank.
	if got := ids(all, nil, key("Paris", "Ile-de-France", "France")); len(got) != 1 || !got[l.paris1.Asset] {
		t.Errorf("paris = %v", got)
	}
	if got := ids(all, nil, key("Japan", "", "Japan")); len(got) != 2 || !got[l.tokyo.Asset] || !got[bobTokyo.Asset] {
		t.Errorf("japan = %v", got)
	}
	if got := ids(owner.Of(w.bob), nil, key("Japan", "", "Japan")); len(got) != 1 || !got[bobTokyo.Asset] {
		t.Errorf("bob's japan = %v", got)
	}
	if got := ids(owner.Of(w.bob), nil, key("Paris", "Ile-de-France", "France")); len(got) != 0 {
		t.Errorf("bob's paris = %v", got)
	}
	if got := ids(all, nil, key("Paris", "", "France")); len(got) != 0 {
		t.Errorf("the region is part of the key: %v", got)
	}
	if got := ids(all, ptr(w.r2.String()), key("Paris", "Ile-de-France", "France")); len(got) != 0 {
		t.Errorf("repository two = %v", got)
	}
	if got := ids(all, ptr(w.r1.String()), key("Paris", "Ile-de-France", "France")); len(got) != 1 {
		t.Errorf("repository one = %v", got)
	}
	// The key limits a list through the asset set; a trashed Asset is not in it.
	w.trash(l.paris1)
	if got := ids(all, nil, key("Paris", "Ile-de-France", "France")); len(got) != 0 {
		t.Errorf("a trashed asset is in a place: %v", got)
	}
}

// The people filter: the media items that have a component with a face of the person.
func TestItemsOfAPerson(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	face := func(a made, x float32) peoplestore.NewFace {
		emb := make(db.Vector, 4)
		emb[0] = 1
		return peoplestore.NewFace{Box: people.Box{X1: x, Y1: 0, X2: x + 0.1, Y2: 0.1}, Confidence: 0.9, Embedding: emb, Crop: people.Crop{Fence: "f", Version: "1", Name: "0-abc.webp"}}
	}
	detect := func(a made, fs ...peoplestore.NewFace) {
		must(w, peoplestore.Faces{}.Replace(owner.System(), a.Asset, peoplestore.FaceResult{Model: "m", Space: "space", Repository: w.r1, Faces: fs}))
	}
	detect(l.paris1, face(l.paris1, 0.1))
	detect(l.tokyo, face(l.tokyo, 0.2))
	detect(l.clip, face(l.clip, 0.3))
	var fids []people.FaceID
	for _, a := range []made{l.paris1, l.tokyo} {
		rows := view(w, peoplestore.Faces{}.OfAsset(owner.System(), a.Asset))
		fids = append(fids, rows[0].ID)
	}
	person := must(w, peoplestore.Clusters{}.Create(owner.System(), w.alice, fids[0], 0.9))
	for _, f := range fids {
		must(w, peoplestore.Members{}.Assign(owner.System(), person, f, 0.9))
	}
	got := w.items(owner.Everyone(), params(func(p *browse.Params) { v := int64(person); p.Person = &v }))
	if want := []string{"paris-1.jpg", "tokyo.jpg"}; !equal(names(got), want) {
		t.Errorf("person = %v, want %v", names(got), want)
	}
	if got := w.items(owner.Everyone(), params(func(p *browse.Params) { v := int64(person) + 99; p.Person = &v })); len(got.Items) != 0 {
		t.Errorf("unknown person = %v", names(got))
	}
}

func TestStats(t *testing.T) {
	w := newWorld(t)
	w.library()
	w.add(photo{name: "bobs.jpg", user: w.bob, taken: time.Date(2024, 12, 31, 23, 30, 0, 0, time.UTC), specific: `{"camera_model":"Canon EOS R5","lens_model":"RF 50","focal_length":50}`})
	all := owner.Everyone()
	focal := view(w, stats.FocalLengths(all, nil))
	if len(focal) != 2 || focal[0].Length != 50 || focal[0].Count != 3 || focal[1].Length != 24 || focal[1].Count != 1 {
		t.Errorf("focal lengths = %+v", focal)
	}
	cl := view(w, stats.CameraLenses(all, nil, 20))
	if len(cl) != 3 || cl[0].Camera != "Canon EOS R5" || cl[0].Lens != "RF 50" || cl[0].Count != 2 {
		t.Errorf("camera lenses = %+v", cl)
	}
	if got := view(w, stats.CameraLenses(all, nil, 1)); len(got) != 1 {
		t.Errorf("limit = %+v", got)
	}
	if got := view(w, stats.CameraLenses(all, nil, 0)); len(got) != 0 {
		t.Errorf("limit zero = %+v", got)
	}
	hours := view(w, stats.Hourly(all, nil))
	total := int64(0)
	for i, h := range hours {
		total += h.Count
		if h.Label != strconv.Itoa(h.Value)+":00" || (i > 0 && hours[i-1].Value >= h.Value) {
			t.Errorf("hour %+v after %+v", h, hours)
		}
	}
	if total != 9 {
		t.Errorf("hours count %d photos", total)
	}
	var noon int64
	for _, h := range hours {
		if h.Value == 12 {
			noon = h.Count
		}
	}
	if noon != 7 {
		t.Errorf("noon = %d, want the seven files taken at noon", noon)
	}
	months := view(w, stats.Monthly(all, nil))
	if len(months) < 3 || months[0].Label < months[1].Label {
		t.Fatalf("months = %+v", months)
	}
	for _, m := range months {
		parsed, err := time.Parse("2006-01", m.Label)
		if err != nil || int(parsed.Unix()) != m.Value {
			t.Errorf("month %+v", m)
		}
	}
	days := view(w, stats.DailyActivity(all, nil, time.Date(2025, 6, 8, 0, 0, 0, 0, time.UTC), time.Date(2025, 6, 10, 23, 59, 59, 0, time.UTC)))
	if len(days) != 3 || days[0].Date != "2025-06-08" || days[2].Date != "2025-06-10" || days[0].Count != 1 {
		t.Errorf("days = %+v", days)
	}
	years := view(w, stats.AvailableYears(all, nil))
	if len(years) != 3 || years[0].Year != 2026 || years[1].Year != 2025 || years[2].Year != 2024 {
		t.Errorf("years = %v", years)
	}
	// A year counts what its days add up to.
	for _, y := range years {
		var n int64
		for _, d := range view(w, stats.DailyActivity(all, nil, time.Date(y.Year, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(y.Year, 12, 31, 23, 59, 59, 0, time.UTC))) {
			n += d.Count
		}
		if n != y.Count || n == 0 {
			t.Errorf("%d has %d photos, its days %d", y.Year, y.Count, n)
		}
	}
	if got := view(w, stats.AvailableYears(all, ptr(w.r2.String()))); len(got) != 0 {
		t.Errorf("repository two = %v", got)
	}
	// A trashed asset is no longer counted.
	if n := len(view(w, stats.AvailableYears(owner.Of(w.bob), nil))); n != 2 {
		t.Errorf("bob's years = %d", n)
	}
}

// A camera or lens model that is not text is read as "", as the old service's
// string assertion read it, and is its own row beside the same text; a real
// focal length is counted at its value.
func TestStatsReadNonTextModelsAsTheOldServiceDid(t *testing.T) {
	w := newWorld(t)
	w.add(photo{name: "number.jpg", specific: `{"camera_model":42,"lens_model":"L","focal_length":35.5}`})
	w.add(photo{name: "text.jpg", specific: `{"camera_model":"42","lens_model":"L","focal_length":35.5}`})
	w.add(photo{name: "text2.jpg", specific: `{"camera_model":"42","lens_model":"L"}`})
	all := owner.Everyone()
	cl := view(w, stats.CameraLenses(all, nil, 20))
	if len(cl) != 2 || cl[0] != (store.CameraLens{Camera: "42", Lens: "L", Count: 2}) || cl[1] != (store.CameraLens{Camera: "", Lens: "L", Count: 1}) {
		t.Errorf("camera lenses = %+v", cl)
	}
	focal := view(w, stats.FocalLengths(all, nil))
	if len(focal) != 1 || focal[0].Length != 35.5 || focal[0].Count != 2 {
		t.Errorf("focal lengths = %+v", focal)
	}
	opts := view(w, browser.FilterOptions(all))
	if !equal(opts.CameraModels, []string{"42"}) || !equal(opts.Lenses, []string{"L"}) {
		t.Errorf("options = %+v", opts)
	}
}

// A camera or lens model stored as a JSON array or object reads as its text, as
// the old driver handed json_extract's TEXT back as a Go string; a text and an
// array of the same text are one group reported as that text, and one filter
// option; a boolean model reads as "" and is no option.
func TestStatsReadArrayAndObjectModelsAsTheirText(t *testing.T) {
	w := newWorld(t)
	w.add(photo{name: "array.jpg", specific: `{"camera_model":["a"],"lens_model":{"m":"X"}}`})
	w.add(photo{name: "array-text.jpg", specific: `{"camera_model":"[\"a\"]","lens_model":{"m":"X"}}`})
	w.add(photo{name: "object.jpg", specific: `{"camera_model":{"b":1},"lens_model":"L"}`})
	w.add(photo{name: "bool.jpg", specific: `{"camera_model":true,"lens_model":"L"}`})
	w.add(photo{name: "bool-lens.jpg", specific: `{"camera_model":"C","lens_model":false}`})
	all := owner.Everyone()
	cl := view(w, stats.CameraLenses(all, nil, 20))
	if len(cl) != 4 || cl[0] != (store.CameraLens{Camera: `["a"]`, Lens: `{"m":"X"}`, Count: 2}) {
		t.Fatalf("camera lenses = %+v", cl)
	}
	rest := map[store.CameraLens]bool{cl[1]: true, cl[2]: true, cl[3]: true}
	if !rest[store.CameraLens{Camera: `{"b":1}`, Lens: "L", Count: 1}] || !rest[store.CameraLens{Camera: "", Lens: "L", Count: 1}] ||
		!rest[store.CameraLens{Camera: "C", Lens: "", Count: 1}] {
		t.Errorf("camera lenses = %+v", cl)
	}
	opts := view(w, browser.FilterOptions(all))
	if !equal(opts.CameraModels, []string{"C", `["a"]`, `{"b":1}`}) || !equal(opts.Lenses, []string{"L", `{"m":"X"}`}) {
		t.Errorf("options = %+v", opts)
	}
}
