package compose_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/agent/compose"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/music"
	musicstore "lumilio.dev/server/internal/music/store"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/place"
	placestore "lumilio.dev/server/internal/place/store"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

// The storage tests of the blocks of DESIGN 6.3, "The library reads": each
// block against the old statement's cells (its owner scope, its lifecycle
// filter, its order and its limits).

// insAt inserts an Asset of user taken at the given instant (zero: none).
func (w *world) insAt(user owner.UserID, typ asset.Type, taken time.Time) assetstoretest.Inserted {
	w.t.Helper()
	w.n++
	var in assetstoretest.Inserted
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user],
			Name: fmt.Sprintf("f%d.jpg", w.n), Type: typ, Taken: taken})
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, analyze(tx, in)
	}))
	return in
}

func (w *world) rate(a id.ID, rating int64, liked bool) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, assetstore.Assets{}.SetRatingAndLiked(tx, a, &rating, liked)
	}))
}

func (w *world) meta(a id.ID, m assetstoretest.Metadata) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.ApplyMetadata(tx, a, m)
		return struct{}{}, err
	}))
}

// faces detects n faces on an Asset of user, through people/store.
func (w *world) faces(user owner.UserID, a id.ID, n int) []people.FaceID {
	w.t.Helper()
	fs := make([]peoplestore.NewFace, n)
	for i := range fs {
		x := 0.1 + 0.2*float32(i)
		fs[i] = peoplestore.NewFace{Box: people.Box{X1: x, Y1: 0.1, X2: x + 0.1, Y2: 0.3}, Confidence: 0.9, Embedding: db.Vector{1, 0, 0, 0},
			Crop: people.Crop{Fence: "fence", Version: "1", Name: "0-abc.webp"}}
	}
	res := must(w, peoplestore.Faces{}.Replace(owner.System(), a, peoplestore.FaceResult{
		Model: "m", Space: "space", Repository: w.repo[user], Faces: fs}))
	return res.Faces
}

// person makes a person of user from the faces, named when name is not nil.
func (w *world) person(user owner.UserID, name *string, fs ...people.FaceID) people.ClusterID {
	w.t.Helper()
	c := must(w, peoplestore.Clusters{}.Create(owner.System(), user, fs[0], 0.9))
	for _, f := range fs {
		must(w, peoplestore.Members{}.Assign(owner.System(), c, f, 0.9))
	}
	if name != nil {
		must(w, peoplestore.Clusters{}.Rename(owner.System(), c, *name))
	}
	return c
}

// located is where an Asset is and what its place is called ("" for a
// place the provider did not name).
type located struct {
	lat, lon float64
	city     string
}

// resolvePlaces projects the located Assets of each user into clusters and
// names each cluster by its geohash, through the place unit's transactions.
func (w *world) resolvePlaces(where []located, users ...owner.UserID) {
	w.t.Helper()
	g := place.DefaultGeocoding()
	g.Provider = place.ProviderNominatim
	g.NominatimEndpoint = "https://geo.example.org/reverse"
	must(w, placestore.Geocoding{}.Set(owner.System(), g))
	next := uint64(9000)
	newID := func() id.ID { next++; return id.Nth(next) }
	for _, user := range users {
		for turns := 0; ; turns++ {
			row := view(w, placestore.Projection{}.Row(owner.System(), w.repo[user], user))
			if row == nil || row.Published >= row.Source {
				break
			}
			if turns > 50 {
				w.t.Fatal("the projection did not settle")
			}
			p := view(w, placestore.Projection{}.Prepare(owner.System(), w.repo[user], user, row.Source, newID))
			if p.Noop {
				break
			}
			must(w, placestore.Projection{}.Commit(owner.System(), p, uint64(row.Source)))
		}
	}
	names := map[string]string{}
	for _, l := range where {
		h, _ := asset.Geohash(l.lat, l.lon, 7)
		names[h] = l.city
	}
	row := view(w, placestore.Resolution{}.Row())
	var items []placestore.Resolved
	for _, c := range view(w, placestore.Clusters{}.List(owner.System(), placestore.ListQuery{Limit: 100})).Clusters {
		city, ok := names[c.Geohash]
		if !ok || city == "" {
			continue
		}
		cid, err := id.Parse(c.ID)
		if err != nil {
			w.t.Fatal(err)
		}
		items = append(items, placestore.Resolved{Cluster: cid, Geohash: c.Geohash, Latitude: c.Latitude, Longitude: c.Longitude,
			Event: place.ClusterOnProviderOk, SourceKey: "sk-" + c.Geohash, Provider: "nominatim", Language: "en", City: str(city), Raw: []byte(`{}`)})
	}
	must(w, placestore.Resolution{}.Commit(owner.System(), placestore.PreparedResolution{Revision: int64(row.Source), Items: items, Complete: true}, row.Version))
}

func (w *world) score(a id.ID, score float32) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, searchstore.Embeddings{}.PutScore(tx, a, score, "v1")
	}))
}

func str(s string) *string { return &s }

func (w *world) photosIn(user owner.UserID, n int) []assetstoretest.Inserted {
	w.t.Helper()
	out := make([]assetstoretest.Inserted, n)
	for i := range out {
		out[i] = w.ins(user, asset.Photo)
	}
	return out
}

func ids(ins ...assetstoretest.Inserted) []id.ID {
	out := make([]id.ID, len(ins))
	for i, in := range ins {
		out[i] = in.Asset
	}
	return out
}

func byString(a, b id.ID) int { return strings.Compare(a.String(), b.String()) }

// TestLookupPeople: AgentLookupPeople counts the user's active Assets of each
// named cluster of the user, largest first, cut to the limit.
func TestLookupPeople(t *testing.T) {
	w := newWorld(t)
	a := w.photosIn(w.alice, 4)
	ann := w.person(w.alice, str("Ann"), w.faces(w.alice, a[0].Asset, 1)[0], w.faces(w.alice, a[1].Asset, 1)[0])
	gone := w.faces(w.alice, a[3].Asset, 1)
	annabel := w.person(w.alice, str("Annabel"), w.faces(w.alice, a[2].Asset, 1)[0], gone[0])
	w.person(w.alice, nil, w.faces(w.alice, w.ins(w.alice, asset.Photo).Asset, 1)...)
	b := w.ins(w.bob, asset.Photo)
	bobs := w.person(w.bob, str("Ann of Bob"), w.faces(w.bob, b.Asset, 1)...)
	w.trash(a[3])

	sc := owner.Of(w.alice)
	got := view(w, compose.LookupPeople(sc, nil, 20))
	if len(got) != 2 || got[0].Person != int64(ann) || *got[0].Name != "Ann" || got[0].AssetCount != 2 ||
		got[1].Person != int64(annabel) || got[1].AssetCount != 1 {
		t.Fatalf("people: %+v", got)
	}
	if got := view(w, compose.LookupPeople(sc, str("bel"), 20)); len(got) != 1 || got[0].Person != int64(annabel) {
		t.Fatalf("query: %+v", got)
	}
	if got := view(w, compose.LookupPeople(sc, nil, 1)); len(got) != 1 || got[0].Person != int64(ann) {
		t.Fatalf("limit: %+v", got)
	}
	if got := view(w, compose.LookupPeople(owner.Of(w.bob), str("Ann"), 20)); len(got) != 1 || got[0].Person != int64(bobs) {
		t.Fatalf("bob: %+v", got)
	}
	if _, err := look(w, compose.LookupPeople(owner.Everyone(), nil, 20)); !errors.Is(err, compose.ErrScope) {
		t.Fatalf("everyone: %v", err)
	}
}

// TestPersonAssets: GetAssetIDsByPersonIDs is the user's active Assets with a
// face of any of the clusters, newest capture first, then id descending, cut
// to the limit.
func TestPersonAssets(t *testing.T) {
	w := newWorld(t)
	day := w.now.Add(-48 * time.Hour)
	old := w.insAt(w.alice, asset.Photo, day)
	newer := w.insAt(w.alice, asset.Photo, day.Add(time.Hour))
	tieA, tieB := w.insAt(w.alice, asset.Photo, day.Add(-time.Hour)), w.insAt(w.alice, asset.Photo, day.Add(-time.Hour))
	gone := w.insAt(w.alice, asset.Photo, day.Add(2*time.Hour))
	other := w.ins(w.alice, asset.Photo)
	face := func(in assetstoretest.Inserted) people.FaceID { return w.faces(w.alice, in.Asset, 1)[0] }
	ann := w.person(w.alice, str("Ann"), face(old), face(tieA), face(gone))
	bea := w.person(w.alice, str("Bea"), face(newer), face(tieB))
	w.person(w.alice, str("Cy"), face(other))
	bobs := w.insAt(w.bob, asset.Photo, day.Add(3*time.Hour))
	bob := w.person(w.bob, str("Bob"), w.faces(w.bob, bobs.Asset, 1)...)
	w.trash(gone)

	ties := []id.ID{tieA.Asset, tieB.Asset}
	slices.SortFunc(ties, byString)
	want := []id.ID{newer.Asset, old.Asset, ties[1], ties[0]}
	who := []int32{int32(ann), int32(bea)}
	if got := view(w, compose.PersonAssets(owner.Of(w.alice), who, 100)); !sameIDs(got, want) {
		t.Fatalf("assets: %v want %v", got, want)
	}
	if got := view(w, compose.PersonAssets(owner.Of(w.alice), who, 2)); !sameIDs(got, want[:2]) {
		t.Fatalf("limit: %v", got)
	}
	// Bob's person named in alice's scope finds none of his Assets.
	if got := view(w, compose.PersonAssets(owner.Of(w.alice), []int32{int32(bob)}, 100)); len(got) != 0 {
		t.Fatalf("bob's person in alice's scope: %v", got)
	}
	if got := view(w, compose.PersonAssets(owner.Of(w.bob), []int32{int32(bob), int32(ann)}, 100)); !sameIDs(got, []id.ID{bobs.Asset}) {
		t.Fatalf("bob: %v", got)
	}
}

// TestLookupEvents: AgentLookupEvents is the user's active Events with
// members whose title override matches, newest start first then id
// descending, with their media counts, cut to the limit.
func TestLookupEvents(t *testing.T) {
	w := newWorld(t)
	a := w.photosIn(w.alice, 5)
	b := w.ins(w.bob, asset.Photo)
	at := func(h int) time.Time { return w.now.Add(time.Duration(h) * time.Hour) }
	ev := func(n uint64, start time.Time, title *string, items ...assetstoretest.Inserted) eventstore.PublishedEvent {
		e := eventstore.PublishedEvent{ID: id.Nth(n), Start: start, End: start.Add(time.Hour), Timezone: "UTC", TitleOverride: title}
		for _, in := range items {
			e.Members = append(e.Members, in.MediaItem)
		}
		e.GeneratedCover = e.Members[0]
		return e
	}
	trip := ev(501, at(1), str("Beach trip"), a[0], a[1])
	later := ev(502, at(2), str("City"), a[2])
	sameStart := ev(503, at(2), nil, a[3])
	retired := ev(504, at(3), str("Beach"), a[4])
	publish := func(user owner.UserID, evs ...eventstore.PublishedEvent) {
		must(w, eventstore.Events{}.Publish(owner.Of(user), user, eventstore.Publication{Events: evs}))
	}
	publish(w.alice, trip, later, sameStart, retired)
	publish(w.alice, trip, later, sameStart) // the second publish retires 504
	publish(w.bob, ev(506, at(5), str("Beach"), b))

	sc := owner.Of(w.alice)
	got := view(w, compose.LookupEvents(sc, nil, 20))
	gotIDs := make([]string, len(got))
	for i, e := range got {
		gotIDs[i] = e.Event
	}
	first, second := later.ID.String(), sameStart.ID.String()
	if first < second {
		first, second = second, first
	}
	if !slices.Equal(gotIDs, []string{first, second, trip.ID.String()}) {
		t.Fatalf("events: %v", gotIDs)
	}
	if got[2].MediaCount != 2 || got[2].StartAt != at(1).UnixMicro() || *got[2].TitleOverride != "Beach trip" {
		t.Fatalf("trip: %+v", got[2])
	}
	if got := view(w, compose.LookupEvents(sc, str("each"), 20)); len(got) != 1 || got[0].Event != trip.ID.String() {
		t.Fatalf("query: %+v", got)
	}
	if got := view(w, compose.LookupEvents(sc, nil, 1)); len(got) != 1 || got[0].Event != first {
		t.Fatalf("limit: %+v", got)
	}
	if got := view(w, compose.LookupEvents(owner.Of(w.bob), nil, 20)); len(got) != 1 || got[0].Event != id.Nth(506).String() {
		t.Fatalf("bob: %+v", got)
	}
}

func (w *world) playlist(user owner.UserID, title string) music.Playlist {
	w.t.Helper()
	return must(w, musicstore.Playlists{}.Create(owner.Of(user), title, ""))
}

// TestLookupMusicPlaylists: LookupAgentMusicPlaylists is the user's playlists
// whose title contains the query, by lower-cased title then id, at most 20.
func TestLookupMusicPlaylists(t *testing.T) {
	w := newWorld(t)
	b := w.playlist(w.alice, "b mix")
	a := w.playlist(w.alice, "A mix")
	w.playlist(w.alice, "other")
	w.playlist(w.bob, "a mix of bob")
	sc := owner.Of(w.alice)
	got := view(w, compose.LookupMusicPlaylists(sc, "mix"))
	if len(got) != 2 || got[0].Playlist != a.ID || got[1].Playlist != b.ID || got[0].Revision != a.Revision {
		t.Fatalf("playlists: %+v", got)
	}
	for i := range 25 {
		w.playlist(w.alice, fmt.Sprintf("z %02d", i))
	}
	if got := view(w, compose.LookupMusicPlaylists(sc, "")); len(got) != 20 || got[0].Playlist != a.ID {
		t.Fatalf("limit: %d %+v", len(got), got)
	}
	if got := view(w, compose.LookupMusicPlaylists(owner.Of(w.bob), "mix")); len(got) != 1 || got[0].Title != "a mix of bob" {
		t.Fatalf("bob: %+v", got)
	}
}

// TestAestheticScores: AgentAssetAestheticScores answers the scored members
// that are the user's active Assets.
func TestAestheticScores(t *testing.T) {
	w := newWorld(t)
	scored, unscored, gone := w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo)
	bobs := w.ins(w.bob, asset.Photo)
	w.score(scored.Asset, 6.5)
	w.score(gone.Asset, 7)
	w.score(bobs.Asset, 8)
	w.trash(gone)
	got := view(w, compose.AestheticScores(owner.Of(w.alice), ids(scored, unscored, gone, bobs)))
	if len(got) != 1 || got[0].Asset != scored.Asset || got[0].Score != 6.5 {
		t.Fatalf("scores: %+v", got)
	}
}

// TestInspectAssets: AgentInspectAssets answers each active member of the
// user's with its type and stored metadata.
func TestInspectAssets(t *testing.T) {
	w := newWorld(t)
	photo, video, gone := w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Video), w.ins(w.alice, asset.Photo)
	bobs := w.ins(w.bob, asset.Photo)
	w.meta(photo.Asset, assetstoretest.Metadata{Specific: json.RawMessage(`{"camera_model":"X100"}`)})
	w.trash(gone)
	got := view(w, compose.InspectAssets(owner.Of(w.alice), ids(photo, video, gone, bobs)))
	byID := map[id.ID]compose.Inspection{}
	for _, in := range got {
		byID[in.Asset] = in
	}
	if len(got) != 2 || byID[video.Asset].Type != string(asset.Video) {
		t.Fatalf("inspections: %+v", got)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(byID[photo.Asset].Metadata), &m); err != nil || m["camera_model"] != "X100" {
		t.Fatalf("metadata: %q %v", byID[photo.Asset].Metadata, err)
	}
}

// TestReadOCRDocuments: AgentReadOCRDocuments answers one row per region in
// recognition order, one empty row for a member without a result or without
// regions, the members by id, the user's active ones only.
func TestReadOCRDocuments(t *testing.T) {
	w := newWorld(t)
	text, none, empty, gone := w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo)
	bobs := w.ins(w.bob, asset.Photo)
	result := func(a id.ID, regions ...string) {
		items := make([]search.OCRItem, len(regions))
		for i, r := range regions {
			items[i] = search.OCRItem{Text: r, Confidence: 0.9, Box: db.JSON(`{}`), Length: int64(len(r))}
		}
		must(w, searchstore.OCRResults{}.ApplyWrite(a, "m", 0, items))
	}
	result(text.Asset, "first", "second")
	result(empty.Asset)
	result(gone.Asset, "x")
	result(bobs.Asset, "y")
	w.trash(gone)
	got := view(w, compose.ReadOCRDocuments(owner.Of(w.alice), ids(text, none, empty, gone, bobs)))
	members := []id.ID{text.Asset, none.Asset, empty.Asset}
	slices.SortFunc(members, byString)
	var order []id.ID
	rows := map[id.ID][]agent.OCRRow{}
	for _, r := range got {
		if len(order) == 0 || order[len(order)-1] != r.Asset {
			order = append(order, r.Asset)
		}
		rows[r.Asset] = append(rows[r.Asset], r)
	}
	if !sameIDs(order, members) || len(got) != 4 {
		t.Fatalf("rows: %+v", got)
	}
	if tr := rows[text.Asset]; tr[0].Text != "first" || tr[1].Text != "second" || !tr[0].HasResult || tr[0].RegionCount != 2 {
		t.Fatalf("regions: %+v", tr)
	}
	if nr := rows[none.Asset]; nr[0].HasResult || nr[0].Text != "" || nr[0].RegionCount != 0 {
		t.Fatalf("no result: %+v", nr)
	}
	if er := rows[empty.Asset]; !er[0].HasResult || er[0].Text != "" || er[0].RegionCount != 0 {
		t.Fatalf("no regions: %+v", er)
	}
}

// TestPeekAssets: AgentPeekAssets answers each active member of the user's
// with its capture instant, rating, liked, named place and the distinct named
// people of the user's clusters.
func TestPeekAssets(t *testing.T) {
	w := newWorld(t)
	taken := time.Date(2025, 3, 4, 5, 6, 7, 0, time.UTC)
	a, plain, gone := w.insAt(w.alice, asset.Photo, taken), w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo)
	bobs := w.ins(w.bob, asset.Photo)
	w.rate(a.Asset, 4, true)
	lisbon := located{lat: 38.7223, lon: -9.1393, city: "Lisbon"}
	w.meta(a.Asset, assetstoretest.Metadata{Taken: &taken, Latitude: &lisbon.lat, Longitude: &lisbon.lon})
	w.resolvePlaces([]located{lisbon}, w.alice)
	fs := w.faces(w.alice, a.Asset, 3)
	w.person(w.alice, str("Ann"), fs[0], fs[1])
	w.person(w.alice, nil, fs[2])
	w.trash(gone)
	got := view(w, compose.PeekAssets(owner.Of(w.alice), ids(a, plain, gone, bobs)))
	byID := map[id.ID]compose.Peek{}
	for _, p := range got {
		byID[p.Asset] = p
	}
	if len(got) != 2 {
		t.Fatalf("peeks: %+v", got)
	}
	p := byID[a.Asset]
	if !p.CapturedAt.Equal(taken) || p.Rating == nil || *p.Rating != 4 || !p.Liked || p.Place != "Lisbon" || p.People != `["Ann"]` {
		t.Fatalf("peek: %+v", p)
	}
	q := byID[plain.Asset]
	if !q.CapturedAt.Equal(w.now) || q.Liked || q.Place != "" || q.People != "[]" {
		t.Fatalf("plain: %+v", q)
	}
	// Bob's photo is peeked in his scope, with his person.
	w.person(w.bob, str("Bob"), w.faces(w.bob, bobs.Asset, 1)...)
	if got := view(w, compose.PeekAssets(owner.Of(w.bob), ids(bobs))); len(got) != 1 || got[0].People != `["Bob"]` {
		t.Fatalf("bob's peek: %+v", got)
	}
}

// TestRankByTime: AgentRankAssetIDsByTime orders the user's active members
// oldest first, then by id.
func TestRankByTime(t *testing.T) {
	w := newWorld(t)
	day := w.now.Add(-48 * time.Hour)
	late, early := w.insAt(w.alice, asset.Photo, day.Add(time.Hour)), w.insAt(w.alice, asset.Photo, day)
	tieA, tieB := w.insAt(w.alice, asset.Photo, day.Add(30*time.Minute)), w.insAt(w.alice, asset.Photo, day.Add(30*time.Minute))
	uploaded := w.ins(w.alice, asset.Photo)
	gone := w.insAt(w.alice, asset.Photo, day)
	bobs := w.insAt(w.bob, asset.Photo, day)
	w.trash(gone)
	ties := []id.ID{tieA.Asset, tieB.Asset}
	slices.SortFunc(ties, byString)
	want := []id.ID{early.Asset, ties[0], ties[1], late.Asset, uploaded.Asset}
	if got := view(w, compose.RankByTime(owner.Of(w.alice), ids(uploaded, late, tieB, early, tieA, gone, bobs))); !sameIDs(got, want) {
		t.Fatalf("rank: %v want %v", got, want)
	}
}

// TestRankByQuality: RankAssetIDsByQuality orders the user's active members
// lowest first: the score, else 1 + the rating, liked and resolution terms.
func TestRankByQuality(t *testing.T) {
	w := newWorld(t)
	high, low := w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo)
	heuristic := w.ins(w.alice, asset.Photo) // 1 + 0.45*5/5 + 0.20 = 1.65
	bare := w.ins(w.alice, asset.Photo)      // 1.0
	gone, bobs := w.ins(w.alice, asset.Photo), w.ins(w.bob, asset.Photo)
	w.score(high.Asset, 9)
	w.score(low.Asset, 1.5)
	w.rate(heuristic.Asset, 5, true)
	w.trash(gone)
	want := []id.ID{bare.Asset, low.Asset, heuristic.Asset, high.Asset}
	if got := view(w, compose.RankByQuality(owner.Of(w.alice), ids(high, heuristic, low, bare, gone, bobs))); !sameIDs(got, want) {
		t.Fatalf("rank: %v want %v", got, want)
	}
}

// TestPHashEmbeddings: the set is authorized first, then
// GetPHashEmbeddingsByAssetIDs answers each photo's primary phash.
func TestPHashEmbeddings(t *testing.T) {
	w := newWorld(t)
	taken := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	p := w.insAt(w.alice, asset.Photo, taken)
	video, unhashed, secondary := w.ins(w.alice, asset.Video), w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo)
	emb := func(a id.ID, typ search.EmbeddingType, primary bool) {
		must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
			return struct{}{}, searchstore.Embeddings{}.Put(tx, a, typ, "m", []float32{1, 0, 1, 0}, primary)
		}))
	}
	emb(p.Asset, search.EmbeddingPHash, true)
	emb(video.Asset, search.EmbeddingPHash, true)
	emb(secondary.Asset, search.EmbeddingPHash, false)
	emb(unhashed.Asset, search.EmbeddingFace, true)
	w.rate(p.Asset, 3, false)
	got := view(w, compose.PHashEmbeddings(owner.Of(w.alice), ids(p, video, unhashed, secondary)))
	if len(got) != 1 || got[0].Asset != p.Asset || got[0].FileSize != 1000 || got[0].Taken == nil || !got[0].Taken.Equal(taken) ||
		!got[0].Upload.Equal(w.now) || got[0].Rating == nil || *got[0].Rating != 3 || len(got[0].Vector) != 4 {
		t.Fatalf("hashes: %+v", got)
	}
	if _, err := look(w, compose.PHashEmbeddings(owner.Of(w.alice), ids(p, w.ins(w.bob, asset.Photo)))); !errors.Is(err, agent.ErrUnauthorized) {
		t.Fatalf("a set with bob's Asset: %v", err)
	}
}

type trackFixture struct {
	title, artist, album, genre string
}

// track makes an audio Asset of user, whose bind makes its music track, and
// sets the track's tags through music/store.
func (w *world) track(user owner.UserID, f trackFixture) assetstoretest.Inserted {
	w.t.Helper()
	in := w.ins(user, asset.Audio)
	tr := view(w, musicstore.Tracks{}.Get(owner.Of(user), in.Asset))
	must(w, musicstore.Tracks{}.Update(owner.Of(user), in.Asset, music.TrackPatch{
		Title: &f.title, ArtistName: &f.artist, AlbumTitle: &f.album, Genre: &f.genre}, tr.Revision))
	return in
}

// TestSearchMusic: SearchAgentMusic answers the user's live audio tracks that
// match every condition, by lower-cased title then id.
func TestSearchMusic(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	b := w.track(w.alice, trackFixture{title: "b song", artist: "Ann", album: "Live", genre: "Jazz"})
	a := w.track(w.alice, trackFixture{title: "A song", artist: "Bea", album: "Studio", genre: "Rock"})
	c := w.track(w.alice, trackFixture{title: "c tune", artist: "Ann & Bea", album: "Songs", genre: "Jazz fusion"})
	gone := w.track(w.alice, trackFixture{title: "a gone song"})
	bobs := w.track(w.bob, trackFixture{title: "a bob song"})
	w.trash(gone)
	w.rate(a.Asset, 4, true)
	w.rate(c.Asset, 2, false)
	must(w, pipelinestore.Thumbnails{}.Write(pipelinestore.Thumbnail{Asset: b.Asset, Size: pipeline.Medium, Fence: b.Content,
		Version: "v", Name: "n.webp", MimeType: "image/webp"}))
	must(w, musicstore.Tracks{}.SetLyrics(sc, c.Asset, "la la", 0))
	must(w, musicstore.Tracks{}.SetLyrics(sc, a.Asset, "   ", 0))
	find := func(f compose.MusicFilter, scope []id.ID) []id.ID {
		t.Helper()
		rows := view(w, compose.SearchMusic(sc, f, scope))
		out := make([]id.ID, len(rows))
		for i, r := range rows {
			out[i] = r.ID
		}
		return out
	}
	for name, tc := range map[string]struct {
		f    compose.MusicFilter
		want []id.ID
	}{
		"all":            {compose.MusicFilter{}, ids(a, b, c)},
		"query album":    {compose.MusicFilter{Query: "song"}, ids(a, b, c)},
		"query artist":   {compose.MusicFilter{Query: "Bea"}, ids(a, c)},
		"artist":         {compose.MusicFilter{Artist: "Ann"}, ids(b, c)},
		"exclude artist": {compose.MusicFilter{ExcludeArtist: "Bea"}, ids(b)},
		"genre":          {compose.MusicFilter{Genre: "jazz"}, ids(b, c)},
		"liked":          {compose.MusicFilter{LikedOnly: true}, ids(a)},
		"min rating":     {compose.MusicFilter{MinRating: 2}, ids(a, c)},
		"missing cover":  {compose.MusicFilter{MissingCover: true}, ids(a, c)},
		"missing lyrics": {compose.MusicFilter{MissingLyrics: true}, ids(a, b)},
	} {
		if got := find(tc.f, nil); !sameIDs(got, tc.want) {
			t.Fatalf("%s: %v want %v", name, got, tc.want)
		}
	}
	if got := find(compose.MusicFilter{}, ids(c, a)); !sameIDs(got, ids(a, c)) {
		t.Fatalf("scope: %v", got)
	}
	if _, err := look(w, compose.SearchMusic(sc, compose.MusicFilter{}, ids(a, bobs))); !errors.Is(err, agent.ErrUnauthorized) {
		t.Fatalf("a scope with bob's track: %v", err)
	}
}

// TestSearchMusicLimit: the statement answers at most 2001 tracks, one more
// than a search keeps, so a cut is seen.
func TestSearchMusicLimit(t *testing.T) {
	w := newWorld(t)
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		for i := range compose.MusicSearchLimit + 1 {
			if _, err := assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: w.alice, Repository: w.repo[w.alice],
				Name: fmt.Sprintf("t%04d.mp3", i), Type: asset.Audio}); err != nil {
				return struct{}{}, err
			}
		}
		return struct{}{}, nil
	}))
	if got := view(w, compose.SearchMusic(owner.Of(w.alice), compose.MusicFilter{}, nil)); len(got) != compose.MusicSearchLimit {
		t.Fatalf("tracks: %d", len(got))
	}
}

// TestMusicTracks: the selection's tracks in its order; a member that is not
// a live track of the user is agent.ErrNotFound, a selection over the bound
// agent.ErrInvalid.
func TestMusicTracks(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a := w.track(w.alice, trackFixture{title: "a"})
	b := w.track(w.alice, trackFixture{title: "b", artist: "Ann", album: "Live", genre: "Jazz"})
	got := view(w, compose.MusicTracks(sc, ids(b, a)))
	if len(got) != 2 || got[0].ID != b.Asset || got[1].ID != a.Asset {
		t.Fatalf("order: %+v", got)
	}
	if g := got[0]; g.Title != "b" || g.ArtistName != "Ann" || g.AlbumTitle != "Live" || g.Genre != "Jazz" || g.MimeType != "audio/mpeg" {
		t.Fatalf("track: %+v", g)
	}
	photo := w.ins(w.alice, asset.Photo)
	if _, err := look(w, compose.MusicTracks(sc, ids(a, photo))); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("a photo in the selection: %v", err)
	}
	if _, err := look(w, compose.MusicTracks(sc, make([]id.ID, agent.MaxMusicSelection+1))); !errors.Is(err, agent.ErrInvalid) {
		t.Fatalf("a selection over the bound: %v", err)
	}
}

// TestSaveTarget: the selection's tracks and the named playlist in one
// snapshot; another user's playlist fails the read.
func TestSaveTarget(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a := w.track(w.alice, trackFixture{title: "a"})
	mine, bobs := w.playlist(w.alice, "Mine"), w.playlist(w.bob, "Bob's")
	got := view(w, compose.SaveTarget(sc, ids(a), id.ID{}))
	if len(got.Tracks) != 1 || got.Tracks[0].ID != a.Asset || got.Playlist != nil {
		t.Fatalf("no playlist: %+v", got)
	}
	got = view(w, compose.SaveTarget(sc, ids(a), mine.ID))
	if got.Playlist == nil || got.Playlist.Title != "Mine" || got.Playlist.Revision != mine.Revision {
		t.Fatalf("playlist: %+v", got.Playlist)
	}
	if _, err := look(w, compose.SaveTarget(sc, ids(a), bobs.ID)); err == nil {
		t.Fatal("bob's playlist was read")
	}
}

// TestFacetBlocks: the histogram (01), places (03), people (04), cameras
// (05), focal lengths (06), lenses (07) and quality (09) blocks over an
// authorized set: their groups, their order and their top-N cuts.
func TestFacetBlocks(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	day := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	takenAt := func(i int) time.Time { return day.Add(time.Duration(i%3)*24*time.Hour + time.Hour) }
	var set []assetstoretest.Inserted
	for i := range 10 {
		set = append(set, w.insAt(w.alice, asset.Photo, takenAt(i)))
	}
	outside := w.insAt(w.alice, asset.Photo, day)
	// Places: six names over nine Assets (3, 2, 1, 1, 1, 1) and one place
	// with no name.
	lisbon := located{38.7223, -9.1393, "Lisbon"}
	where := []located{lisbon, lisbon, lisbon, {41.1579, -8.6291, "Porto"}, {41.1579, -8.6291, "Porto"},
		{37.0194, -7.9304, "Faro"}, {41.5454, -8.4265, "Braga"}, {38.5714, -7.9135, "Evora"}, {38.8029, -9.3817, "Sintra"},
		{40.2033, -8.4103, ""}}
	// Cameras, focal lengths and lenses.
	specific := []string{
		`{"camera_model":"A","focal_length":35.4,"lens_model":"L1"}`,
		`{"camera_model":"A","focal_length":35,"lens_model":"L1"}`,
		`{"camera_model":"A","focal_length":50,"lens_model":"L2"}`,
		`{"camera_model":"B","focal_length":0,"lens_model":""}`,
		`{"camera_model":"B","focal_length":"35","lens_model":"L3"}`,
		`{"camera_model":"C","focal_length":24}`,
		`{"camera_model":"D","focal_length":85}`,
		`{"camera_model":"","focal_length":105}`,
		`{}`, `{}`,
	}
	for i, in := range set {
		taken := takenAt(i)
		w.meta(in.Asset, assetstoretest.Metadata{Taken: &taken, Latitude: &where[i].lat, Longitude: &where[i].lon,
			Specific: json.RawMessage(specific[i])})
	}
	w.meta(outside.Asset, assetstoretest.Metadata{Taken: &day, Latitude: &lisbon.lat, Longitude: &lisbon.lon,
		Specific: json.RawMessage(`{"camera_model":"A"}`)})
	w.resolvePlaces(where, w.alice)
	// People: Ann on three Assets (two faces on one), Bea on one, and an
	// unnamed person.
	face := func(in assetstoretest.Inserted, n int) []people.FaceID { return w.faces(w.alice, in.Asset, n) }
	two := face(set[0], 2)
	w.person(w.alice, str("Ann"), append(two, face(set[1], 1)[0], face(set[2], 1)[0], face(outside, 1)[0])...)
	w.person(w.alice, str("Bea"), face(set[3], 1)...)
	w.person(w.alice, nil, face(set[4], 1)...)
	// Quality: four scores over the set, one outside.
	for i, s := range []float32{2, 4, 6, 8} {
		w.score(set[i].Asset, s)
	}
	w.score(outside.Asset, 10)

	f := view(w, compose.Facets(sc, ids(set...)))
	rows := func(fc compose.Facet) string {
		t.Helper()
		if !fc.OK {
			t.Fatal("a facet block failed")
		}
		parts := make([]string, len(fc.Rows))
		for i, r := range fc.Rows {
			parts[i] = fmt.Sprintf("%s=%d", r.Name, r.Count)
		}
		return strings.Join(parts, " ")
	}
	if f.Granularity != "day" || rows(f.Histogram) != "2025-06-01=4 2025-06-02=3 2025-06-03=3" {
		t.Fatalf("histogram %s: %s", f.Granularity, rows(f.Histogram))
	}
	if got := rows(f.Places); len(f.Places.Rows) != 5 || !strings.HasPrefix(got, "Lisbon=3 Porto=2 ") {
		t.Fatalf("places: %s", got)
	}
	if got := rows(f.People); got != "Ann=3 Bea=1" {
		t.Fatalf("people: %s", got)
	}
	if got := rows(f.Cameras); len(f.Cameras.Rows) != 3 || !strings.HasPrefix(got, "A=3 B=2 ") {
		t.Fatalf("cameras: %s", got)
	}
	// Six lengths cut to five. The old statement's `t.name <> '0mm'` never
	// matches, as round() answers a real ("0.0mm"); the text answers it as is.
	if got := rows(f.FocalLengths); !strings.HasPrefix(got, "35.0mm=2 ") || len(f.FocalLengths.Rows) != 5 {
		t.Fatalf("focal lengths: %s", got)
	}
	if got := rows(f.Lenses); got != "L1=2 L2=1 L3=1" && got != "L1=2 L3=1 L2=1" {
		t.Fatalf("lenses: %s", got)
	}
	if q := f.Quality; !q.OK || q.Scored != 4 || q.P25 != 2 || q.P50 != 4 || q.P75 != 6 || q.P90 != 8 {
		t.Fatalf("quality: %+v", q)
	}
}

// TestFilterOrder: GetMediaItemRefsUnified orders by the capture instant (the
// upload instant when none), newest first, then the media item's id
// descending.
func TestFilterOrder(t *testing.T) {
	w := newWorld(t)
	day := w.now.Add(-48 * time.Hour)
	old := w.insAt(w.alice, asset.Photo, day)
	tieA, tieB := w.insAt(w.alice, asset.Photo, day.Add(time.Hour)), w.insAt(w.alice, asset.Photo, day.Add(time.Hour))
	uploaded := w.ins(w.alice, asset.Photo)
	future := w.insAt(w.alice, asset.Photo, w.now.Add(time.Hour))
	ties := []assetstoretest.Inserted{tieA, tieB}
	slices.SortFunc(ties, func(a, b assetstoretest.Inserted) int { return byString(b.MediaItem, a.MediaItem) })
	want := ids(future, uploaded, ties[0], ties[1], old)
	if got := view(w, compose.Filter(owner.Of(w.alice), compose.AssetFilter{Limit: 100})); !sameIDs(got, want) {
		t.Fatalf("order: %v want %v", got, want)
	}
}
