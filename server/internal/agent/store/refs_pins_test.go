package store_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/agent"
	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func TestMembershipIsAllOrNothingAndOrdered(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	mine := w.photos(w.alice, 3)
	theirs := w.photos(w.bob, 1)
	got := view(w, membership.Authorized(sc, []id.ID{mine[2], mine[0]}))
	if len(got) != 2 || got[0] != mine[2] || got[1] != mine[0] {
		t.Fatalf("order: %v", got)
	}
	for name, ids := range map[string][]id.ID{
		"foreign":   {mine[0], theirs[0]},
		"unknown":   {mine[0], id.Nth(99)},
		"duplicate": {mine[0], mine[0]},
	} {
		if _, err := look(w, membership.Authorized(sc, ids)); !errors.Is(err, agent.ErrUnauthorized) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := view(w, membership.Authorized(sc, nil)); len(got) != 0 {
		t.Fatalf("empty: %v", got)
	}
}

func TestRefsAreScopedNumberedAndVisible(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	a := must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "Beach Day!!", "two", ps, true))
	b := must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "search_text"}, "", "none", nil, false))
	if a.Ref.ID != "r1_beach_day" || b.Ref.ID != "r2" || a.Ref.Plan.SchemaVersion != agent.PlanSchemaVersion || a.Ref.Plan.AuthorizationScope.UserID != int64(w.alice) {
		t.Fatalf("refs: %+v %+v", a.Ref, b.Ref)
	}
	got := view(w, refs.Get(sc, "t1", "r1_beach_day", w.now))
	if len(got.AssetIDs) != 2 || got.AssetIDs[0] != ps[0] || !got.Truncated || got.Summary != "two" || got.Sequence != 1 {
		t.Fatalf("ref: %+v", got)
	}
	if list := view(w, refs.List(sc, "t1", w.now)); len(list) != 2 || list[0].ID != "r1_beach_day" || list[1].ID != "r2" {
		t.Fatalf("list: %+v", list)
	}
	// Another user, another thread and an unknown handle all answer alike.
	for _, c := range []struct {
		user   owner.UserID
		thread string
		ref    string
	}{{w.bob, "t1", "r1_beach_day"}, {w.alice, "t2", "r1_beach_day"}, {w.alice, "t1", "r9"}} {
		if _, err := look(w, refs.Get(owner.Of(c.user), c.thread, c.ref, w.now)); !errors.Is(err, agent.ErrNotFound) {
			t.Errorf("%+v: %v", c, err)
		}
	}
	// A member that is not the owner's refuses the whole ref.
	if _, err := do(w, refs.Create(sc, "t1", 0, agent.Plan{}, "", "x", append(ps, w.photos(w.bob, 1)...), false)); !errors.Is(err, agent.ErrUnauthorized) {
		t.Fatalf("foreign member: %v", err)
	}
	// A plan of another owner is refused.
	other := agent.Plan{SchemaVersion: 1, ToolVersion: agent.PlanToolVersion, Op: "x", AuthorizationScope: agent.PlanAuthScope{UserID: 99}, CreationPolicyVersion: 1}
	if _, err := do(w, refs.Create(sc, "t1", 0, other, "", "x", ps, false)); !errors.Is(err, agent.ErrInvalid) {
		t.Fatalf("foreign plan: %v", err)
	}
}

func TestRefVisibilityFollowsExpiryAndTheThread(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 1)
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "one", ps, false))
	late := w.now.Add(agent.RefTTL + time.Minute)
	// A live thread keeps its refs visible past their expiry (agent.sql:132-141).
	if _, err := look(w, refs.Get(sc, "t1", "r1", late)); err != nil {
		t.Fatalf("live thread: %v", err)
	}
	w.tick(time.Minute)
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("x")))
	finish(w, w.alice, "t1", run.ID, agent.RunCompleted, agent.FinishStream)
	if _, err := look(w, refs.Get(sc, "t1", "r1", w.now.Add(time.Minute))); err != nil {
		t.Fatalf("released ref: %v", err)
	}
	late = w.now.Add(agent.RefTTL + time.Minute)
	if _, err := look(w, refs.Get(sc, "t1", "r1", late)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("expired ref: %v", err)
	}
	if list := view(w, refs.List(sc, "t1", late)); len(list) != 0 {
		t.Fatalf("expired list: %+v", list)
	}
	// The sweep removes it, and only for the system scope.
	if _, err := do(w, refs.Sweep(sc, late)); !errors.Is(err, store_ErrScope) {
		t.Fatalf("user sweep: %v", err)
	}
	if n := must(w, refs.Sweep(owner.System(), late)); n != 1 {
		t.Fatalf("swept %d", n)
	}
	if w.count(`SELECT COUNT(*) FROM agent_refs`) != 0 {
		t.Fatal("ref kept")
	}
}

func TestRefsAreTrimmedToTheThreadCap(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 1)
	var last store_Created
	for i := 0; i < agent.MaxRefsPerThread+3; i++ {
		w.tick(time.Second)
		last = must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "n", ps, false))
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_refs`); n != agent.MaxRefsPerThread {
		t.Fatalf("refs %d", n)
	}
	if len(last.Trimmed) != 1 || last.Trimmed[0] != "r3" {
		t.Fatalf("trimmed %v", last.Trimmed)
	}
	if _, err := look(w, refs.Get(sc, "t1", "r1", w.now)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("the oldest survived: %v", err)
	}
}

func TestCheckpointsAreTheirOwnersAndFinishDeletesThem(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	key := agent.CheckpointKey(int64(w.alice), "t1")
	if _, err := look(w, checkpoints.Get(sc, key)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("absent: %v", err)
	}
	must(w, checkpoints.Put(sc, key, []byte("one")))
	must(w, checkpoints.Put(sc, key, []byte("two")))
	if got := view(w, checkpoints.Get(sc, key)); string(got) != "two" {
		t.Fatalf("overwrite: %q", got)
	}
	if _, err := look(w, checkpoints.Get(owner.Of(w.bob), key)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob read alice's checkpoint: %v", err)
	}
	if _, err := do(w, checkpoints.Put(owner.Of(w.bob), key, []byte("x"))); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob wrote alice's checkpoint: %v", err)
	}
	// A checkpoint goes only in the finish transaction (agent-checkpoint D).
	run := w.chat(w.alice, "t1")
	finish(w, w.alice, "t1", run.ID, agent.RunCompleted, agent.FinishStream)
	if _, err := look(w, checkpoints.Get(sc, key)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("kept: %v", err)
	}
}

func replayable(user owner.UserID, op string) agent.Plan {
	return agent.Plan{SchemaVersion: 1, ToolVersion: agent.PlanToolVersion, Op: op, AuthorizationScope: agent.PlanAuthScope{UserID: int64(user)}, CreationPolicyVersion: 1}
}

func TestPinsFreezeOrGoLiveAndKeepTheirSnapshot(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	must(w, refs.Create(sc, "t1", 0, replayable(w.alice, "filter_assets"), "", "two", ps, false))
	must(w, refs.Create(sc, "t1", 0, replayable(w.alice, "combine"), "", "two", ps, false))
	n := store_NewPin{Thread: "t1", Ref: "r1", Title: "Best", Mode: "live", Now: w.now}
	live := must(w, pins.Create(sc, n))
	if live.Mode != agent.PinLive || live.Widget != agent.WidgetCoverCard || live.Layout != (agent.Layout{W: 4, H: 4}) || len(live.AssetIDs) != 2 || live.Summary != "two" {
		t.Fatalf("live: %+v", live)
	}
	n.Ref = "r2"
	if p := must(w, pins.Create(sc, n)); p.Mode != agent.PinFrozen {
		t.Fatalf("a non-replayable plan went live: %+v", p)
	}
	n.Ref, n.Mode = "r1", ""
	if p := must(w, pins.Create(sc, n)); p.Mode != agent.PinFrozen {
		t.Fatalf("an empty mode is frozen: %+v", p)
	}
	if list := view(w, pins.List(sc)); len(list) != 3 || list[0].ID != live.ID {
		t.Fatalf("list: %+v", list)
	}
	n.Ref = "r9"
	if _, err := do(w, pins.Create(sc, n)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("unknown ref: %v", err)
	}
	if _, err := do(w, pins.Create(owner.Of(w.bob), store_NewPin{Thread: "t1", Ref: "r1", Now: w.now})); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob pinned alice's ref: %v", err)
	}
}

func TestPinUpdatesAreOwnedAndMissingRowsAreNoError(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 1)
	must(w, refs.Create(sc, "t1", 0, replayable(w.alice, "filter_assets"), "", "one", ps, false))
	p := must(w, pins.Create(sc, store_NewPin{Thread: "t1", Ref: "r1", Mode: "live", Now: w.now}))
	w.tick(time.Second)
	must(w, pins.UpdateTitle(sc, p.ID, "Renamed"))
	must(w, pins.UpdateLayout(sc, p.ID, agent.Layout{X: 1, Y: 2, W: 3, H: 5}))
	must(w, pins.UpdateWidget(sc, p.ID, agent.WidgetMosaicCard))
	if _, err := do(w, pins.UpdateWidget(sc, p.ID, "kaleidoscope")); !errors.Is(err, agent.ErrInvalid) {
		t.Fatalf("unknown widget: %v", err)
	}
	must(w, pins.Refreshed(sc, p.ID, w.now))
	got := view(w, pins.Get(sc, p.ID))
	if got.Title != "Renamed" || got.Widget != agent.WidgetMosaicCard || got.Layout != (agent.Layout{X: 1, Y: 2, W: 3, H: 5}) ||
		got.Mode != agent.PinLive || got.LastRefresh.IsZero() || !got.UpdatedAt.After(p.UpdatedAt) {
		t.Fatalf("pin: %+v", got)
	}
	// Bob's updates and deletes match no row and are no error.
	bob := owner.Of(w.bob)
	must(w, pins.UpdateTitle(bob, p.ID, "Mine now"))
	must(w, pins.Delete(bob, p.ID))
	must(w, pins.Delete(sc, id.Nth(404)))
	if got := view(w, pins.Get(sc, p.ID)); got.Title != "Renamed" {
		t.Fatalf("bob's update landed: %+v", got)
	}
	if _, err := look(w, pins.Get(bob, p.ID)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("bob read: %v", err)
	}
	must(w, pins.Delete(sc, p.ID))
	if _, err := look(w, pins.Get(sc, p.ID)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}

func TestPurgingAnAssetRemovesThePinsThatNameIt(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	w.chat(w.alice, "t1")
	keep := w.ins(w.alice, "keep.jpg", asset.Photo)
	gone := w.ins(w.alice, "gone.jpg", asset.Photo)
	must(w, refs.Create(sc, "t1", 0, replayable(w.alice, "filter_assets"), "", "both", []id.ID{keep.Asset, gone.Asset}, false))
	must(w, refs.Create(sc, "t1", 0, replayable(w.alice, "filter_assets"), "", "kept", []id.ID{keep.Asset}, false))
	both := must(w, pins.Create(sc, store_NewPin{Thread: "t1", Ref: "r1", Now: w.now}))
	only := must(w, pins.Create(sc, store_NewPin{Thread: "t1", Ref: "r2", Now: w.now}))
	w.purge(gone)
	if _, err := look(w, pins.Get(sc, both.ID)); !errors.Is(err, agent.ErrNotFound) {
		t.Fatalf("the pin naming the purged asset stayed: %v", err)
	}
	if _, err := look(w, pins.Get(sc, only.ID)); err != nil {
		t.Fatalf("an unrelated pin went: %v", err)
	}
}

func TestCreateOnAFinalThreadPurgesItsExpiredRefsFirst(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	run := w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "old one", ps[:1], false))
	must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "", "old two", ps, false))
	must(w, checkpoints.Put(sc, agent.CheckpointKey(int64(w.alice), "t1"), []byte("x")))
	finish(w, w.alice, "t1", run.ID, agent.RunCompleted, agent.FinishStream)
	// Only one row is past its expiry: the other is kept and numbered past.
	w.tick(agent.RefTTL + time.Minute)
	w.exec(`UPDATE agent_refs SET expires_at = ? WHERE ref_id = 'r2'`, db.TimeOf(w.now.Add(time.Hour)))
	got := must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "search_text"}, "", "new", ps[1:], false))
	if got.Ref.ID != "r3" || got.Ref.Sequence != 3 {
		t.Fatalf("after a visible row: %+v", got.Ref)
	}
	if w.count(`SELECT COUNT(*) FROM agent_refs WHERE ref_id = 'r1'`) != 0 {
		t.Fatal("the expired row was kept")
	}
	// With every older row expired the next handle is the first again, a new row.
	w.exec(`UPDATE agent_refs SET expires_at = ?`, db.TimeOf(w.now))
	w.tick(time.Second)
	got = must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "search_text"}, "", "fresh", ps[:1], false))
	if got.Ref.ID != "r1" || got.Ref.Sequence != 1 || got.Ref.Summary != "fresh" {
		t.Fatalf("after every row expired: %+v", got.Ref)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_refs`); n != 1 {
		t.Fatalf("rows %d", n)
	}
	// Inside a bound run nothing is invisible, so nothing is purged.
	w.exec(`UPDATE agent_refs SET expires_at = ?`, db.TimeOf(w.now))
	w.tick(time.Second)
	w.chat(w.alice, "t1")
	got = must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "search_text"}, "", "in run", ps[:1], false))
	if got.Ref.ID != "r2" || w.count(`SELECT COUNT(*) FROM agent_refs`) != 2 {
		t.Fatalf("inside a run: %+v", got.Ref)
	}
}

// A seeded create numbers from its floor whatever the stored rows say; a
// sequence that meets a row with another hint is a second row of that number,
// listed by ref id; with the same hint it is the old upsert, which replaces the
// row's plan, members, summary, truncation, access and expiry and keeps its
// created_at and sequence. An unseeded create goes on after the largest row
// (DESIGN 6.4; amendment 553).
func TestSeededCreateNumbersFromTheFloorAndUpsertsACollision(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	w.chat(w.alice, "t1")
	ps := w.photos(w.alice, 2)
	a := must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "filter_assets"}, "selected", "one", ps[:1], false))
	w.tick(time.Second)
	b := must(w, refs.Create(sc, "t1", 1, agent.Plan{Op: "search_text"}, "viewing", "two", ps, true))
	w.tick(time.Second)
	c := must(w, refs.Create(sc, "t1", 5, agent.Plan{Op: "search_text"}, "", "far", ps[:1], false))
	if a.Ref.ID != "r1_selected" || b.Ref.ID != "r2_viewing" || b.Ref.Sequence != 2 || c.Ref.ID != "r6" || c.Ref.Sequence != 6 {
		t.Fatalf("seeded numbers: %+v %+v %+v", a.Ref, b.Ref, c.Ref)
	}
	// Another hint: a second row of sequence 2.
	w.tick(time.Second)
	d := must(w, refs.Create(sc, "t1", 1, agent.Plan{Op: "search_text"}, "other", "beside", ps[1:], false))
	if d.Ref.ID != "r2_other" || d.Ref.Sequence != 2 {
		t.Fatalf("beside: %+v", d.Ref)
	}
	list := view(w, refs.List(sc, "t1", w.now))
	var ids []string
	for _, r := range list {
		ids = append(ids, r.ID)
	}
	if len(ids) != 4 || ids[0] != "r1_selected" || ids[1] != "r2_other" || ids[2] != "r2_viewing" || ids[3] != "r6" {
		t.Fatalf("list order: %v", ids)
	}
	// The same hint: the upsert.
	w.tick(time.Minute)
	e := must(w, refs.Create(sc, "t1", 1, agent.Plan{Op: "filter_assets"}, "viewing", "replaced", ps[:1], false))
	if e.Ref.ID != "r2_viewing" || e.Ref.Sequence != 2 || e.Ref.Summary != "replaced" || !e.Ref.CreatedAt.Equal(w.now) {
		t.Fatalf("upsert answered: %+v", e.Ref)
	}
	got := view(w, refs.Get(sc, "t1", "r2_viewing", w.now))
	if got.Sequence != 2 || got.Summary != "replaced" || got.Plan.Op != "filter_assets" || got.Truncated ||
		len(got.AssetIDs) != 1 || got.AssetIDs[0] != ps[0] || !got.CreatedAt.Equal(b.Ref.CreatedAt) || !got.LastAccess.Equal(w.now) {
		t.Fatalf("upserted row: %+v (created %v)", got, b.Ref.CreatedAt)
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_refs WHERE ref_id = 'r2_viewing' AND expires_at = ?`, db.TimeOf(agent.RefExpiry(w.now))); n != 1 {
		t.Fatal("the upsert kept the old expiry")
	}
	if n := w.count(`SELECT COUNT(*) FROM agent_refs`); n != 4 {
		t.Fatalf("rows %d", n)
	}
	// Unseeded: one more than the largest row.
	f := must(w, refs.Create(sc, "t1", 0, agent.Plan{Op: "search_text"}, "", "next", ps[:1], false))
	if f.Ref.ID != "r7" || f.Ref.Sequence != 7 {
		t.Fatalf("unseeded after seeded: %+v", f.Ref)
	}
}
