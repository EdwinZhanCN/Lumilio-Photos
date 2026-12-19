package compose_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/agent/compose"
	agentstore "lumilio.dev/server/internal/agent/store"
	"lumilio.dev/server/internal/album"
	albumstore "lumilio.dev/server/internal/album/store"
	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	authstore "lumilio.dev/server/internal/auth/store"
	"lumilio.dev/server/internal/catalog/catalogtest"
	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	musicstore "lumilio.dev/server/internal/music/store"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	placestore "lumilio.dev/server/internal/place/store"
	receiptstore "lumilio.dev/server/internal/receipt/store"
	searchstore "lumilio.dev/server/internal/search/store"
	sharestore "lumilio.dev/server/internal/share/store"
	speciesstore "lumilio.dev/server/internal/species/store"
	stackstore "lumilio.dev/server/internal/stack/store"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
)

// world is a catalog with two users, each with a Repository, and every
// schema the agent's compositions read.
type world struct {
	t          *testing.T
	d          *catalogtest.DB
	alice, bob owner.UserID
	repo       map[owner.UserID]id.ID
	now        time.Time
	n          int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	d := catalogtest.Open(t, authstore.Schema, storagestore.Schema, receiptstore.Schema, assetstore.Schema, searchstore.Schema,
		eventstore.Schema, placestore.Schema, peoplestore.Schema, pipelinestore.Schema, stackstore.Schema, speciesstore.Schema,
		albumstore.Schema, sharestore.Schema, musicstore.Schema, agentstore.Schema)
	w := &world{t: t, d: d, now: time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC), repo: map[owner.UserID]id.ID{}}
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
		path := fmt.Sprintf("/data/r%d", i+1)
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

func do[T any](w *world, x db.Write[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Write(w.t, w.d, x)
}

func must[T any](w *world, x db.Write[T]) T {
	w.t.Helper()
	v, err := do(w, x)
	if err != nil {
		w.t.Fatalf("write: %v", err)
	}
	return v
}

func look[T any](w *world, x db.Read[T]) (T, error) {
	w.t.Helper()
	return catalogtest.Read(w.t, w.d, x)
}

func view[T any](w *world, x db.Read[T]) T {
	w.t.Helper()
	v, err := look(w, x)
	if err != nil {
		w.t.Fatalf("read: %v", err)
	}
	return v
}

func (w *world) ins(user owner.UserID, typ asset.Type) assetstoretest.Inserted {
	w.t.Helper()
	w.n++
	var in assetstoretest.Inserted
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		var err error
		in, err = assetstoretest.Insert(tx, assetstoretest.Fixture{Owner: user, Repository: w.repo[user], Name: fmt.Sprintf("f%d.jpg", w.n), Type: typ})
		if err != nil {
			return struct{}{}, err
		}
		return struct{}{}, analyze(tx, in)
	}))
	return in
}

// analyze marks the analysis of the Asset applied, as the pipeline does: its
// media item is listed.
func analyze(tx db.Tx, in assetstoretest.Inserted) error {
	if err := pipelinestore.RequestStages(tx, pipelinestore.Request{
		Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Analyze}, Version: pipeline.Version, Class: pipeline.Background,
	}); err != nil {
		return err
	}
	_, err := pipelinestore.Acknowledge(tx, pipelinestore.Ack{Identity: pipelinestore.Identity{
		Asset: in.Asset, Fence: in.Content, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: 1,
	}})
	return err
}

func (w *world) like(a id.ID, rating *int64) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		return struct{}{}, assetstore.Assets{}.SetRatingAndLiked(tx, a, rating, true)
	}))
}

func (w *world) photos(user owner.UserID, n int) []id.ID {
	w.t.Helper()
	out := make([]id.ID, n)
	for i := range out {
		out[i] = w.ins(user, asset.Photo).Asset
	}
	return out
}

func (w *world) trash(in assetstoretest.Inserted) {
	w.t.Helper()
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := assetstoretest.Trash(tx, in)
		return struct{}{}, err
	}))
}

func filterPlan(t *testing.T) agent.Plan {
	t.Helper()
	b, err := json.Marshal(map[string]any{"limit": 10})
	if err != nil {
		t.Fatal(err)
	}
	return agent.Plan{Op: "filter_assets", Payload: b}
}

func sameIDs(a, b []id.ID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestChat: the chat transaction writes the thread, each ref in request order
// and the run; a live pin's replay instant is written on the pin.
func TestChat(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	ids := w.photos(w.alice, 3)
	// A first chat makes the ref a pin copies.
	first := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "Photos", Summary: "three", IDs: ids},
	}}))
	if len(first.Refs) != 1 || first.Run.ID.IsZero() || first.Thread.ID != "t1" {
		t.Fatalf("first chat: %+v", first)
	}
	pin := must(w, agentstore.Pins{}.Create(sc, agentstore.NewPin{Thread: "t1", Ref: first.Refs[0].ID, Mode: "live", Now: w.now}))
	if !pin.LastRefresh.IsZero() {
		t.Fatalf("a new pin has a refresh: %+v", pin)
	}
	must(w, agentstore.Runs{}.Finish(sc, "t1", first.Run.ID, agent.RunCompleted, agent.FinishStream))

	at := w.now.Add(time.Minute)
	got := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "A", Summary: "first two", IDs: ids[:2]},
		{Plan: filterPlan(t), Hint: "B", Summary: "pin", IDs: ids[2:], Pin: pin.ID, Refreshed: at},
	}}))
	if len(got.Refs) != 2 || !sameIDs(got.Refs[0].AssetIDs, ids[:2]) || !sameIDs(got.Refs[1].AssetIDs, ids[2:]) {
		t.Fatalf("refs out of request order: %+v", got.Refs)
	}
	if got.Run.ID == first.Run.ID {
		t.Fatalf("no new run: %+v", got.Run)
	}
	if p := view(w, agentstore.Pins{}.Get(sc, pin.ID)); !p.LastRefresh.Equal(at) {
		t.Fatalf("refresh not written: %v want %v", p.LastRefresh, at)
	}
	listed := view(w, agentstore.Refs{}.List(sc, "t1", w.now))
	if len(listed) != 3 {
		t.Fatalf("refs listed: %d", len(listed))
	}
}

// TestChatAtomic: a ref the store refuses leaves no thread and no run.
func TestChatAtomic(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	bobs := w.photos(w.bob, 1)
	if _, err := do(w, compose.Chat(sc, compose.ChatWrite{Thread: "t9", Mode: "free", Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "x", Summary: "x", IDs: bobs},
	}})); err == nil {
		t.Fatal("a ref of another user's Assets was written")
	}
	if _, err := look(w, agentstore.Threads{}.Get(sc, "t9")); err == nil {
		t.Fatal("the thread of a refused chat was kept")
	}
	if _, err := do(w, compose.Chat(owner.Everyone(), compose.ChatWrite{Thread: "t9", Mode: "free"})); !errors.Is(err, agentstore.ErrScope) && !errors.Is(err, compose.ErrScope) {
		t.Fatalf("a chat in no user's scope: %v", err)
	}
}

// TestPinSet: the snapshot is served whole while every member is the user's
// active Asset, and not at all once one is gone.
func TestPinSet(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a, b := w.ins(w.alice, asset.Photo), w.ins(w.alice, asset.Photo)
	begun := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "h", Summary: "s", IDs: []id.ID{b.Asset, a.Asset}},
	}}))
	pin := must(w, agentstore.Pins{}.Create(sc, agentstore.NewPin{Thread: "t1", Ref: begun.Refs[0].ID, Now: w.now}))
	got := view(w, compose.PinSet(sc, pin.ID))
	if !got.FrozenOK || !sameIDs(got.Frozen, []id.ID{b.Asset, a.Asset}) {
		t.Fatalf("frozen: %+v", got)
	}
	w.trash(a)
	got = view(w, compose.PinSet(sc, pin.ID))
	if got.FrozenOK || got.Frozen != nil {
		t.Fatalf("a snapshot with a trashed member was served: %+v", got)
	}
	if _, err := look(w, compose.PinSet(owner.Of(w.bob), pin.ID)); err == nil {
		t.Fatal("bob read alice's pin")
	}
}

// TestAssets: the rows in the order given; a set with another user's member
// is refused whole.
func TestAssets(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	ids := w.photos(w.alice, 3)
	order := []id.ID{ids[2], ids[0], ids[1]}
	rows := view(w, compose.Assets(sc, order))
	got := make([]id.ID, len(rows))
	for i, r := range rows {
		got[i] = r.ID
	}
	if !sameIDs(got, order) {
		t.Fatalf("order: %v want %v", got, order)
	}
	bobs := w.photos(w.bob, 1)
	if _, err := look(w, compose.Assets(sc, append(order, bobs...))); err == nil {
		t.Fatal("a set with bob's Asset was read")
	}
	if rows := view(w, compose.Assets(sc, nil)); rows == nil || len(rows) != 0 {
		t.Fatalf("empty set: %#v", rows)
	}
}

// TestFilter: the type, liked and limit conditions; another user's album is
// agent.ErrNotFound.
func TestFilter(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	photos := w.photos(w.alice, 3)
	video := w.ins(w.alice, asset.Video).Asset
	w.like(photos[1], nil)

	all := view(w, compose.Filter(sc, compose.AssetFilter{Limit: 100}))
	if len(all) != 4 {
		t.Fatalf("all: %v", all)
	}
	typ := string(asset.Video)
	if got := view(w, compose.Filter(sc, compose.AssetFilter{AssetType: &typ, Limit: 100})); !sameIDs(got, []id.ID{video}) {
		t.Fatalf("videos: %v", got)
	}
	liked := true
	if got := view(w, compose.Filter(sc, compose.AssetFilter{Liked: &liked, Limit: 100})); !sameIDs(got, []id.ID{photos[1]}) {
		t.Fatalf("liked: %v", got)
	}
	if got := view(w, compose.Filter(sc, compose.AssetFilter{Limit: 2})); len(got) != 2 {
		t.Fatalf("limit: %v", got)
	}
	bobAlbum := must(w, albumstore.Albums{}.Create(owner.Of(w.bob), album.NewAlbum{Name: "Bob's"}))
	aid := int32(bobAlbum.ID)
	if _, err := look(w, compose.Filter(sc, compose.AssetFilter{AlbumID: &aid, Limit: 100})); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob's album: %v", err)
	}
}

// TestFacets: the overview counts the set; a set with another user's member
// is refused.
func TestFacets(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	ids := w.photos(w.alice, 2)
	ids = append(ids, w.ins(w.alice, asset.Video).Asset)
	four := int64(4)
	w.like(ids[0], &four)
	f := view(w, compose.Facets(sc, ids))
	if f.Total != 3 || f.Liked != 1 {
		t.Fatalf("overview: %+v", f)
	}
	types := map[string]int64{}
	for _, r := range f.Types.Rows {
		types[r.Name] = r.Count
	}
	if !f.Types.OK || types[string(asset.Photo)] != 2 || types[string(asset.Video)] != 1 {
		t.Fatalf("types: %+v", f.Types)
	}
	ratings := map[string]int64{}
	for _, r := range f.Ratings.Rows {
		ratings[r.Name] = r.Count
	}
	if !f.Ratings.OK || ratings["4"] != 1 {
		t.Fatalf("ratings: %+v", f.Ratings)
	}
	if _, err := look(w, compose.Facets(sc, append(ids, w.photos(w.bob, 1)...))); err == nil {
		t.Fatal("a set with bob's Asset was aggregated")
	}
}

// TestOwnerScope: each read answers the scope's user's rows only, and a scope
// that names no user is refused.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	alices := w.photos(w.alice, 2)
	bobs := w.photos(w.bob, 3)
	if got := view(w, compose.Filter(owner.Of(w.alice), compose.AssetFilter{Limit: 100})); len(got) != 2 || !sameIDs(got, alices) && !sameIDs(got, []id.ID{alices[1], alices[0]}) {
		t.Fatalf("alice's filter: %v", got)
	}
	if got := view(w, compose.Filter(owner.Of(w.bob), compose.AssetFilter{Limit: 100})); len(got) != len(bobs) {
		t.Fatalf("bob's filter: %v", got)
	}
	must(w, albumstore.Albums{}.Create(owner.Of(w.alice), album.NewAlbum{Name: "Trip"}))
	must(w, albumstore.Albums{}.Create(owner.Of(w.bob), album.NewAlbum{Name: "Trip too"}))
	q := "trip"
	if got := view(w, compose.LookupAlbums(owner.Of(w.alice), &q, 10)); len(got) != 1 || got[0].Title != "Trip" {
		t.Fatalf("alice's albums: %+v", got)
	}
	if got := view(w, compose.LookupAlbums(owner.Of(w.bob), &q, 10)); len(got) != 1 || got[0].Title != "Trip too" {
		t.Fatalf("bob's albums: %+v", got)
	}
	if got := view(w, compose.CapturedTimes(owner.Of(w.bob), alices)); len(got) != 0 {
		t.Fatalf("bob read alice's capture times: %v", got)
	}
	if _, err := look(w, compose.Filter(owner.Everyone(), compose.AssetFilter{Limit: 100})); !errors.Is(err, compose.ErrScope) {
		t.Fatalf("everyone's filter: %v", err)
	}
	if _, err := look(w, compose.LookupAlbums(owner.Everyone(), &q, 10)); !errors.Is(err, compose.ErrScope) {
		t.Fatalf("everyone's albums: %v", err)
	}
}

// TestChatFloor: the chat numbers its refs from the floor it was given, the
// floor moving to each created ref's sequence; unseeded (0) the first takes
// one more than the largest stored (DESIGN 6.4 "Agent ref counters",
// amendment 553).
func TestChatFloor(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	ids := w.photos(w.alice, 2)
	first := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "a", Summary: "a", IDs: ids[:1]},
	}}))
	if first.Refs[0].ID != "r1_a" {
		t.Fatalf("unseeded first ref: %s", first.Refs[0].ID)
	}
	must(w, agentstore.Runs{}.Finish(sc, "t1", first.Run.ID, agent.RunCompleted, agent.FinishStream))
	got := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Floor: 5, Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "b", Summary: "b", IDs: ids[:1]},
		{Plan: filterPlan(t), Hint: "c", Summary: "c", IDs: ids[1:]},
	}}))
	if got.Refs[0].ID != "r6_b" || got.Refs[1].ID != "r7_c" {
		t.Fatalf("seeded refs: %s %s", got.Refs[0].ID, got.Refs[1].ID)
	}
}

// TestChatRefusedPinMention: a pin mention's ref whose members are no longer
// the user's is dropped inside the transaction: a zero entry at its place,
// no number taken, its touch written, the thread, the other refs and the run
// written (amendment 554; legacy: inject.go:104-110). A context item's
// refused ref still fails the chat (TestChatAtomic).
func TestChatRefusedPinMention(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	gone := w.ins(w.alice, asset.Photo)
	kept := w.photos(w.alice, 1)
	seed := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "p", Summary: "p", IDs: []id.ID{gone.Asset}},
	}}))
	pin := must(w, agentstore.Pins{}.Create(sc, agentstore.NewPin{Thread: "t1", Ref: seed.Refs[0].ID, Mode: "live", Now: w.now}))
	must(w, agentstore.Runs{}.Finish(sc, "t1", seed.Run.ID, agent.RunCompleted, agent.FinishStream))
	w.trash(gone)

	at := w.now.Add(time.Minute)
	got, err := do(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Floor: 1, Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "x", Summary: "x", IDs: kept},
		{Plan: filterPlan(t), Hint: "pin", Summary: "pin", IDs: []id.ID{gone.Asset}, Pin: pin.ID, Refreshed: at},
		{Plan: filterPlan(t), Hint: "y", Summary: "y", IDs: kept},
	}}))
	if err != nil {
		t.Fatalf("a refused pin mention failed the chat: %v", err)
	}
	if len(got.Refs) != 3 || got.Refs[0].ID != "r2_x" || got.Refs[1].ID != "" || got.Refs[2].ID != "r3_y" {
		t.Fatalf("refs: %+v", got.Refs)
	}
	if got.Run.ID.IsZero() {
		t.Fatal("no run")
	}
	if p := view(w, agentstore.Pins{}.Get(sc, pin.ID)); !p.LastRefresh.Equal(at) {
		t.Fatalf("the dropped mention's touch: %v want %v", p.LastRefresh, at)
	}

	// A frozen pin mention (no touch) is dropped alike.
	must(w, agentstore.Runs{}.Finish(sc, "t1", got.Run.ID, agent.RunCompleted, agent.FinishStream))
	frozen, err := do(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Floor: 3, Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "pin", Summary: "pin", IDs: []id.ID{gone.Asset}, Pin: pin.ID},
	}}))
	if err != nil || len(frozen.Refs) != 1 || frozen.Refs[0].ID != "" {
		t.Fatalf("frozen pin mention: %+v %v", frozen.Refs, err)
	}
}

// TestRefOf: a visible ref with its members' authorization; a missing one is
// not found (amendment 553).
func TestRefOf(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	gone := w.ins(w.alice, asset.Photo)
	b := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "a", Summary: "a", IDs: []id.ID{gone.Asset}},
	}}))
	if r := view(w, compose.RefOf(sc, "t1", b.Refs[0].ID, w.now)); !r.Authorized || r.Ref.Sequence != 1 {
		t.Fatalf("ref: %+v", r)
	}
	w.trash(gone)
	if r := view(w, compose.RefOf(sc, "t1", b.Refs[0].ID, w.now)); r.Authorized || r.Ref.ID != b.Refs[0].ID {
		t.Fatalf("a ref of a trashed member: %+v", r)
	}
	if _, err := look(w, compose.RefOf(sc, "t1", "r9", w.now)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("a missing ref: %v", err)
	}
	if _, err := look(w, compose.RefOf(owner.Of(w.bob), "t1", b.Refs[0].ID, w.now)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("another user's ref: %v", err)
	}
}

// TestPinFromRef: the pin with the copied ref's sequence; a missing ref is
// the create's not found.
func TestPinFromRef(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	ids := w.photos(w.alice, 1)
	b := must(w, compose.Chat(sc, compose.ChatWrite{Thread: "t1", Mode: "free", Floor: 6, Refs: []compose.NewRef{
		{Plan: filterPlan(t), Hint: "a", Summary: "a", IDs: ids},
	}}))
	made := must(w, compose.PinFromRef(sc, agentstore.NewPin{Thread: "t1", Ref: b.Refs[0].ID, Now: w.now}))
	if made.Seq != 7 || made.Pin.ID.IsZero() {
		t.Fatalf("made: %+v", made)
	}
	if _, err := do(w, compose.PinFromRef(sc, agentstore.NewPin{Thread: "t1", Ref: "r1", Now: w.now})); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("a missing ref: %v", err)
	}
}
