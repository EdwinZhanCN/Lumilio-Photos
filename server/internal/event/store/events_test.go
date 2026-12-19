package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func TestPublishFirst(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2), w.media(w.alice, "c.jpg", 3)
	e1, e2 := w.pub(a, b), w.pub(c)
	e2.CoverOverride = c
	got := w.publish(w.alice, e1, e2)
	if got.Events != 2 || got.Members != 3 || got.Retired != 0 || got.Redirected != 0 {
		t.Fatalf("published %+v", got)
	}
	if w.status(w.alice, e1.ID) != event.StatusActive || w.status(w.alice, e2.ID) != event.StatusActive {
		t.Fatal("published events are active")
	}
	if ms := w.members(w.alice, e1.ID); len(ms) != 2 || ms[0] != a || ms[1] != b {
		t.Errorf("members %v", ms)
	}
	row := view(w, events.Get(owner.Of(w.alice), w.alice, e2.ID))
	if row.GeneratedCover != c || row.CoverOverride != c || row.Algorithm != event.AlgorithmVersion {
		t.Errorf("row %+v", row)
	}
	// The owner row was created by the publish (init-by-publish) and is published.
	st := view(w, state.Get(owner.Of(w.alice), w.alice))
	if st == nil || st.Paused || st.PublishedRevision != 0 || st.Revision != 1 {
		t.Errorf("owner state %+v", st)
	}
	for _, m := range view(w, events.Members(owner.Of(w.alice), w.alice, e1.ID)) {
		if m.Source != event.SourceAutomatic || m.Evidence != "{}" {
			t.Errorf("member %+v", m)
		}
	}
}

// A second publish keeps the identity of an event it assigns again, retires
// one with no partition and redirects one that overlaps a new event, and
// leaves every redirect direct (INV-24).
func TestPublishReconciles(t *testing.T) {
	w := newWorld(t)
	m := make([]id.ID, 5)
	for i := range m {
		m[i] = w.media(w.alice, string(rune('a'+i))+".jpg", i)
	}
	keep, gone, merged := w.pub(m[0]), w.pub(m[1]), w.pub(m[2])
	w.publish(w.alice, keep, gone, merged)
	fresh := w.pub(m[2], m[3], m[4])
	keep2 := keep
	keep2.Members, keep2.GeneratedCover = []id.ID{m[0], m[1]}, m[0]
	got, err := do(w, events.Publish(owner.Of(w.alice), w.alice, store.Publication{
		Events:    []store.PublishedEvent{keep2, fresh},
		Redirects: []event.Redirect{{Old: merged.ID, New: fresh.ID}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got.Events != 2 || got.Retired != 2 || got.Redirected != 1 {
		t.Fatalf("published %+v", got)
	}
	if w.status(w.alice, keep.ID) != event.StatusActive || w.status(w.alice, gone.ID) != event.StatusRetired || w.status(w.alice, merged.ID) != event.StatusRedirected {
		t.Fatal("statuses after the second publish")
	}
	r := view(w, events.RedirectOf(owner.Of(w.alice), w.alice, merged.ID))
	if r == nil || r.New != fresh.ID || r.Reason != event.ReasonAutomatic {
		t.Fatalf("redirect %+v", r)
	}
	if view(w, events.RedirectOf(owner.Of(w.alice), w.alice, gone.ID)) != nil {
		t.Error("a retired event with no overlap has no redirect")
	}
	res := view(w, events.Resolve(owner.Of(w.alice), w.alice, merged.ID, read))
	if res.Event != fresh.ID || res.From != merged.ID {
		t.Errorf("resolve %+v", res)
	}
	for _, ev := range []id.ID{gone.ID, merged.ID} {
		if n := w.count(`SELECT count(*) FROM event_media_items WHERE event_id = ?1`, ev.String()); n != 0 {
			t.Errorf("inactive event %s holds %d members", ev, n)
		}
		if _, err := catalogRead(w, events.Resolve(owner.Of(w.alice), w.alice, gone.ID, read)); !errors.Is(err, event.ErrNotFound) {
			t.Errorf("a retired event resolves to %v", err)
		}
	}
	// A third publish makes `fresh` redirected too: the row that pointed at it
	// is not re-pointed (amendment 436), so resolving the old id is not found.
	third := w.pub(m[0], m[1], m[2], m[3], m[4])
	if _, err := do(w, events.Publish(owner.Of(w.alice), w.alice, store.Publication{
		Events: []store.PublishedEvent{third}, Redirects: []event.Redirect{{Old: fresh.ID, New: third.ID}},
	})); err != nil {
		t.Fatal(err)
	}
	r = view(w, events.RedirectOf(owner.Of(w.alice), w.alice, merged.ID))
	if r == nil || r.New != fresh.ID {
		t.Fatalf("the redirect was re-pointed: %+v", r)
	}
	if _, err := catalogRead(w, events.Resolve(owner.Of(w.alice), w.alice, merged.ID, read)); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("the first absorbed id after a second redirect: %v", err)
	}
	if res := view(w, events.Resolve(owner.Of(w.alice), w.alice, fresh.ID, read)); res.Event != third.ID || res.From != fresh.ID {
		t.Errorf("the second absorbed id: %+v", res)
	}
}

func TestPublishRefusals(t *testing.T) {
	w := newWorld(t)
	a, b := w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2)
	first := w.pub(a)
	w.publish(w.alice, first)
	sc := owner.Of(w.alice)

	// A publish prepared at an older revision is refused and writes nothing (INV-22).
	must(w, store.MarkFactsChanged(sc, w.alice, "test"))
	must(w, store.MarkFactsChanged(sc, w.alice, "test"))
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{Expected: 1, Events: []store.PublishedEvent{w.pub(a, b)}})); !errors.Is(err, event.ErrStaleRevision) {
		t.Fatalf("stale publish: %v", err)
	}
	if ms := w.members(w.alice, first.ID); len(ms) != 1 {
		t.Errorf("a refused publish changed the members: %v", ms)
	}
	// At the current revision it is taken and published_revision follows.
	cur := view(w, state.Get(sc, w.alice))
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{Expected: cur.SourceRevision, Events: []store.PublishedEvent{first}})); err != nil {
		t.Fatal(err)
	}
	if after := view(w, state.Get(sc, w.alice)); after.PublishedRevision != cur.SourceRevision || after.Pending() {
		t.Errorf("after publish %+v", after)
	}
	// A paused owner's publish is refused (event-rebuild-pause publish-attempt).
	must(w, state.SetPaused(sc, w.alice, true))
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{Events: []store.PublishedEvent{first}})); !errors.Is(err, event.ErrPaused) || !refusal(err) {
		t.Errorf("paused publish: %v", err)
	}
	must(w, state.SetPaused(sc, w.alice, false))
	// A cover that is not a member, a redirect of an active event and a
	// repeated identity are refused whole.
	bad := w.pub(a)
	bad.CoverOverride = b
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{Events: []store.PublishedEvent{bad}})); !errors.Is(err, event.ErrCoverNotMember) {
		t.Errorf("cover not a member: %v", err)
	}
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{Events: []store.PublishedEvent{first, first}})); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("a repeated identity: %v", err)
	}
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{
		Events: []store.PublishedEvent{first}, Redirects: []event.Redirect{{Old: first.ID, New: first.ID}},
	})); err == nil {
		t.Error("a redirect of an assigned event was accepted")
	}
	if w.status(w.alice, first.ID) != event.StatusActive || len(w.members(w.alice, first.ID)) != 1 {
		t.Error("a refused publish left the event changed")
	}
	// An id another owner holds cannot be published.
	bm := w.media(w.bob, "bob.jpg", 1)
	bobEv := w.pub(bm)
	w.publish(w.bob, bobEv)
	steal := first
	steal.ID = bobEv.ID
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{Events: []store.PublishedEvent{steal}})); !errors.Is(err, event.ErrInvalid) {
		t.Errorf("another owner's id: %v", err)
	}
	// A media item of another owner cannot be a member (composite key).
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{Events: []store.PublishedEvent{w.pub(bm)}})); err == nil {
		t.Error("another owner's media item was accepted as a member")
	}
}

// A publish completes the queued runs it reaches (event-rebuild-run
// publish-success) and nothing else.
func TestPublishCompletesRuns(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a := w.media(w.alice, "a.jpg", 1)
	req := must(w, runs.Request(sc, w.alice))
	if !req.Created || req.RequestedRevision != 1 {
		t.Fatalf("request %+v", req)
	}
	again := must(w, runs.Request(sc, w.alice))
	if again.Created || again.Run != req.Run {
		t.Errorf("a second request reuses the queued run: %+v", again)
	}
	must(w, store.MarkFactsChanged(sc, w.alice, "later")) // source 2
	later := must(w, runs.Request(sc, w.alice))
	if later.Run != req.Run {
		t.Errorf("a queued run is reused whatever its revision")
	}
	must(w, events.Publish(sc, w.alice, store.Publication{Expected: 2, Events: []store.PublishedEvent{w.pub(a)}}))
	run := view(w, runs.Get(sc, w.alice, req.Run))
	if run.State != event.RunSucceeded || run.PublishedRevision != 2 || run.EventCount != 1 || run.MemberCount != 1 {
		t.Errorf("run %+v", run)
	}
	// A succeeded run is untouched by a request, which inserts a new one.
	next := must(w, runs.Request(sc, w.alice))
	if !next.Created || next.Run == req.Run {
		t.Errorf("a request after success: %+v", next)
	}
	if view(w, runs.Get(sc, w.alice, req.Run)).State != event.RunSucceeded {
		t.Error("the succeeded run changed")
	}
}

func TestMerge(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	m := []id.ID{w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2), w.media(w.alice, "c.jpg", 3), w.media(w.alice, "d.jpg", 4)}
	e1, e2, e3 := w.pub(m[0], m[1]), w.pub(m[2]), w.pub(m[3])
	w.publish(w.alice, e1, e2, e3)
	got, err := do(w, events.Merge(sc, w.alice, []id.ID{e1.ID, e2.ID}, e1.ID))
	if err != nil || got != e1.ID {
		t.Fatalf("merge: %v %v", got, err)
	}
	if ms := w.members(w.alice, e1.ID); len(ms) != 3 || ms[2] != m[2] {
		t.Errorf("survivor members %v", ms)
	}
	if w.status(w.alice, e2.ID) != event.StatusRedirected {
		t.Error("the source is redirected")
	}
	if r := view(w, events.RedirectOf(sc, w.alice, e2.ID)); r == nil || r.New != e1.ID || r.Reason != event.ReasonManualMerge {
		t.Errorf("redirect %+v", r)
	}
	if n := w.count(`SELECT count(*) FROM event_constraints WHERE kind = 'include' AND event_id = ?1`, e1.ID.String()); n != 3 {
		t.Errorf("%d includes on the survivor", n)
	}
	if n := w.count(`SELECT count(*) FROM event_constraints WHERE kind = 'must_link'`); n != 1 {
		t.Errorf("%d must_link rows bridging the sources", n)
	}
	// The correction advanced the revision (INV-22) and requested the projection.
	if st := view(w, state.Get(sc, w.alice)); !st.Pending() {
		t.Errorf("state %+v", st)
	}
	if row := view(w, events.Get(sc, w.alice, e1.ID)); row.GeneratedCover != m[0] {
		t.Errorf("survivor cover %v", row.GeneratedCover)
	}
	// Recording events-merge-redirect: the row of a redirected survivor is not
	// re-pointed; its old id no longer resolves, the new one does.
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e1.ID, e3.ID}, e3.ID)); err != nil {
		t.Fatal(err)
	}
	if r := view(w, events.RedirectOf(sc, w.alice, e2.ID)); r == nil || r.New != e1.ID {
		t.Fatalf("redirect re-pointed: %+v", r)
	}
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, e2.ID, read)); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("resolve of the first absorbed id: %v", err)
	}
	if res := view(w, events.Resolve(sc, w.alice, e1.ID, read)); res.Event != e3.ID {
		t.Errorf("resolve of the second absorbed id: %+v", res)
	}
	// Refusals.
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e3.ID}, e3.ID)); !errors.Is(err, event.ErrConstraintConflict) {
		t.Errorf("one event: %v", err)
	}
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e3.ID, e2.ID}, e3.ID)); !errors.Is(err, event.ErrAbsorbed) {
		t.Errorf("a redirected source: %v", err)
	}
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e3.ID, w.nid()}, e3.ID)); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("an absent source: %v", err)
	}
	// A redirected survivor, with members to move and without.
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e3.ID, e2.ID}, e2.ID)); !errors.Is(err, event.ErrAbsorbed) {
		t.Errorf("a redirected survivor with members to move: %v", err)
	}
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e1.ID, e2.ID}, e2.ID)); !errors.Is(err, event.ErrAbsorbed) {
		t.Errorf("a redirected survivor, no members to move: %v", err)
	}
	// [s, s] with s redirected.
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e2.ID, e2.ID}, e2.ID)); !errors.Is(err, event.ErrAbsorbed) {
		t.Errorf("[s, s] with s redirected: %v", err)
	}
	// Precedence of the old walk: the 404 of an unknown id comes first when
	// the survivor precedes every other id; the survivor's 500 when a real
	// source precedes the unknown id.
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e2.ID, w.nid()}, e2.ID)); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("[s(redirected), unknown]: %v", err)
	}
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e3.ID, e2.ID, w.nid()}, e2.ID)); !errors.Is(err, event.ErrAbsorbed) {
		t.Errorf("[a, s(redirected), unknown]: %v", err)
	}
	// An absent survivor after a source is the table's 404.
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e3.ID, w.nid()}, w.nid())); err == nil {
		t.Error("a survivor outside ids was accepted")
	}
	gone := w.nid()
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{e3.ID, gone}, gone)); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("[a, s(unknown)]: %v", err)
	}
}

func TestMergeRetiredAndEmpty(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	m := []id.ID{w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2)}
	keep, gone := w.pub(m[0]), w.pub(m[1])
	w.publish(w.alice, keep, gone)
	w.publish(w.alice, keep) // gone is retired
	if w.status(w.alice, gone.ID) != event.StatusRetired {
		t.Fatal("setup: not retired")
	}
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{keep.ID, gone.ID}, gone.ID)); !errors.Is(err, event.ErrConstraintConflict) {
		t.Errorf("a retired survivor with members to move: %v", err)
	}
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{gone.ID, gone.ID}, gone.ID)); !errors.Is(err, event.ErrConstraintConflict) {
		t.Errorf("a retired survivor, no members to move: %v", err)
	}
	if w.status(w.alice, keep.ID) != event.StatusActive || len(w.members(w.alice, keep.ID)) != 1 {
		t.Error("a refused merge wrote something")
	}
}

func TestSplit(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	m := []id.ID{w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2), w.media(w.alice, "c.jpg", 3)}
	e := w.pub(m...)
	w.publish(w.alice, e)
	fresh, err := do(w, events.Split(sc, w.alice, e.ID, m[1]))
	if err != nil {
		t.Fatal(err)
	}
	if ms := w.members(w.alice, e.ID); len(ms) != 1 || ms[0] != m[0] {
		t.Errorf("head %v", ms)
	}
	if ms := w.members(w.alice, fresh); len(ms) != 2 || ms[0] != m[1] || ms[1] != m[2] {
		t.Errorf("tail %v", ms)
	}
	if w.status(w.alice, fresh) != event.StatusActive {
		t.Error("the new event is active")
	}
	if n := w.count(`SELECT count(*) FROM event_constraints WHERE kind = 'cannot_link'`); n != 1 {
		t.Errorf("%d cannot_link rows", n)
	}
	if row := view(w, events.Get(sc, w.alice, fresh)); row.GeneratedCover != m[1] {
		t.Errorf("tail cover %v", row.GeneratedCover)
	}
	for _, c := range []struct {
		name   string
		ev, at id.ID
	}{
		{"first member", fresh, m[1]}, {"not a member", fresh, m[0]}, {"absent event", w.nid(), m[1]}, {"single member", e.ID, m[0]},
	} {
		if _, err := do(w, events.Split(sc, w.alice, c.ev, c.at)); !errors.Is(err, event.ErrConstraintConflict) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

func TestRemoveAndAddMembers(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	m := []id.ID{w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2), w.media(w.alice, "c.jpg", 3), w.media(w.alice, "d.jpg", 4)}
	song := w.ins(w.alice, "s.mp3", 5, asset.Audio).MediaItem
	bob := w.media(w.bob, "bob.jpg", 1)
	e1, e2 := w.pub(m[0], m[1]), w.pub(m[2], m[3])
	w.publish(w.alice, e1, e2)

	if _, err := do(w, events.RemoveMember(sc, w.alice, e1.ID, m[2])); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("a media item that is not a member: %v", err)
	}
	if _, err := do(w, events.RemoveMember(sc, w.alice, e1.ID, m[1])); err != nil {
		t.Fatal(err)
	}
	if _, err := do(w, events.RemoveMember(sc, w.alice, e1.ID, m[0])); !errors.Is(err, event.ErrWouldBeEmpty) {
		t.Errorf("the last member: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM event_constraints WHERE kind = 'exclude' AND event_id = ?1 AND left_media_item_id = ?2`, e1.ID.String(), m[1].String()); n != 1 {
		t.Errorf("%d excludes", n)
	}
	// Back in: the exclude is replaced by an include.
	if _, err := do(w, events.AddMembers(sc, w.alice, e1.ID, []id.ID{m[1]})); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM event_constraints WHERE kind = 'exclude'`); n != 0 {
		t.Errorf("%d excludes after the member came back", n)
	}
	// A move from another event that keeps a member.
	if _, err := do(w, events.AddMembers(sc, w.alice, e1.ID, []id.ID{m[2]})); err != nil {
		t.Fatal(err)
	}
	if ms := w.members(w.alice, e1.ID); len(ms) != 3 || ms[2] != m[2] {
		t.Errorf("e1 members %v", ms)
	}
	if ms := w.members(w.alice, e2.ID); len(ms) != 1 || ms[0] != m[3] {
		t.Errorf("e2 members %v", ms)
	}
	for _, mem := range view(w, events.Members(sc, w.alice, e1.ID)) {
		if mem.Media == m[2] && mem.Source != event.SourceUser {
			t.Errorf("a moved member is a user's: %+v", mem)
		}
	}
	// A move that would empty its event is refused whole, whatever came first.
	before := w.members(w.alice, e1.ID)
	if _, err := do(w, events.AddMembers(sc, w.alice, e1.ID, []id.ID{m[3]})); !errors.Is(err, event.ErrWouldBeEmpty) {
		t.Errorf("emptying move: %v", err)
	}
	if got := w.members(w.alice, e1.ID); len(got) != len(before) {
		t.Errorf("a refused move changed the members: %v", got)
	}
	// Refusals of the target and of the media.
	bad := map[string]struct {
		ev    id.ID
		media []id.ID
		want  error
	}{
		"audio":         {e1.ID, []id.ID{song}, event.ErrNotFound},
		"another owner": {e1.ID, []id.ID{bob}, event.ErrNotFound},
		"absent target": {w.nid(), []id.ID{m[0]}, event.ErrNotFound},
		"none":          {e1.ID, nil, event.ErrConstraintConflict},
	}
	for name, c := range bad {
		if _, err := do(w, events.AddMembers(sc, w.alice, c.ev, c.media)); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An inactive target is refused as not found (INV-24, event-status add-members).
	w.publish(w.alice, e1)
	if _, err := do(w, events.AddMembers(sc, w.alice, e2.ID, []id.ID{m[0]})); !errors.Is(err, event.ErrNotFound) || !refusal(err) {
		t.Errorf("a retired target: %v", err)
	}
}

func TestPatchUserState(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a, b := w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2)
	e := w.pub(a, b)
	w.publish(w.alice, e)
	before := view(w, state.Get(sc, w.alice))
	title := "Trip"
	if _, err := do(w, events.PatchUserState(sc, w.alice, e.ID, store.UserState{Title: &title, Cover: b, Hidden: true})); err != nil {
		t.Fatal(err)
	}
	row := view(w, events.Get(sc, w.alice, e.ID))
	if row.TitleOverride == nil || *row.TitleOverride != "Trip" || row.CoverOverride != b || !row.Hidden {
		t.Errorf("row %+v", row)
	}
	// INV-22: the edit moved the source revision in its own transaction.
	if after := view(w, state.Get(sc, w.alice)); after.SourceRevision != before.SourceRevision+1 {
		t.Errorf("source %d -> %d", before.SourceRevision, after.SourceRevision)
	}
	other := w.media(w.alice, "c.jpg", 3)
	if _, err := do(w, events.PatchUserState(sc, w.alice, e.ID, store.UserState{Cover: other})); !errors.Is(err, event.ErrConstraintConflict) {
		t.Errorf("a cover that is not a member: %v", err)
	}
	if _, err := do(w, events.PatchUserState(sc, w.alice, w.nid(), store.UserState{})); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("an absent event: %v", err)
	}
	// A retired event cannot be edited, and the refusal moves no revision.
	w.publish(w.alice, w.pub(a, b))
	rev := view(w, state.Get(sc, w.alice)).SourceRevision
	if _, err := do(w, events.PatchUserState(sc, w.alice, e.ID, store.UserState{})); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("a retired event: %v", err)
	}
	if view(w, state.Get(sc, w.alice)).SourceRevision != rev {
		t.Error("a refused edit moved the source revision")
	}
}

func TestMergeEmptySurvivor(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a, b, c := w.pub(), w.pub(), w.pub()
	w.publish(w.alice, a, b, c)
	if _, err := do(w, events.Merge(sc, w.alice, []id.ID{a.ID, b.ID, c.ID}, a.ID)); !errors.Is(err, event.ErrMergeEmpty) {
		t.Fatalf("a merge of three empty events: %v", err)
	}
	for _, e := range []id.ID{a.ID, b.ID, c.ID} {
		if w.status(w.alice, e) != event.StatusActive {
			t.Errorf("event %s changed", e)
		}
	}
	if n := w.count(`SELECT count(*) FROM event_redirects`); n != 0 {
		t.Errorf("%d redirects written", n)
	}
}

func TestResolveNeedsVisibleMember(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	song := w.ins(w.alice, "s.mp3", 9, "AUDIO").MediaItem
	m := w.media(w.alice, "a.jpg", 1)
	empty, audio, full := w.pub(), w.pub(), w.pub(m)
	w.publish(w.alice, empty, audio, full)
	w.must(func(tx db.Tx) error {
		_, err := tx.Exec(`INSERT INTO event_media_items (event_id, owner_id, media_item_id, position, source, evidence, created_at)
			VALUES (?1, ?2, ?3, 0, 'automatic', '{}', ?4)`, audio.ID.String(), int64(w.alice), song.String(), tx.Now().UnixMicro())
		return err
	})
	for name, ev := range map[string]id.ID{"zero members": empty.ID, "audio only": audio.ID} {
		if _, err := catalogRead(w, events.Resolve(sc, w.alice, ev, read)); !errors.Is(err, event.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if res := view(w, events.Resolve(sc, w.alice, full.ID, read)); res.Event != full.ID {
		t.Errorf("an event with a photo: %+v", res)
	}
}

// The read's refusals are the cell's, in the old order (amendment 545): no
// displayable member (404) before a repository_id that is not a UUID (400),
// that before a Repository the Event has no member in (404); and so on a
// redirect's target.
func TestResolveRefusalsInOrder(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	m := w.media(w.alice, "a.jpg", 1)
	empty, full := w.pub(), w.pub(m)
	w.publish(w.alice, empty, full)
	lookup := func(repo string) store.Lookup { return store.Lookup{On: event.StatusOnRead, Repository: repo} }
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, empty.ID, lookup("bad"))); !errors.Is(err, event.ErrNotFound) || !refusal(err) || errors.Is(err, event.ErrInvalid) {
		t.Errorf("no member and a bad repository_id: %v", err)
	}
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, full.ID, lookup("bad"))); !errors.Is(err, event.ErrRepositoryInvalid) || !refusal(err) {
		t.Errorf("a bad repository_id: %v", err)
	}
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, full.ID, lookup(w.repo[w.bob].String()))); !errors.Is(err, event.ErrNotFound) || !refusal(err) {
		t.Errorf("a Repository the Event has no member in: %v", err)
	}
	res := view(w, events.Resolve(sc, w.alice, full.ID, lookup(" "+w.repo[w.alice].String()+" ")))
	if res.Event != full.ID || res.Repository != w.repo[w.alice] || !res.From.IsZero() {
		t.Errorf("a Repository with a member: %+v", res)
	}
	// The share takes the resolution's refusal only, and no repository_id.
	share := store.Lookup{On: event.StatusOnShare}
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, empty.ID, share)); !errors.Is(err, event.ErrNotFound) || !refusal(err) {
		t.Errorf("the share of an Event with no member: %v", err)
	}
	if res := view(w, events.Resolve(sc, w.alice, full.ID, share)); res.Event != full.ID {
		t.Errorf("the share: %+v", res)
	}
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, full.ID, store.Lookup{On: event.StatusOnShare, Repository: "x"})); !errors.Is(err, event.ErrTarget) {
		t.Errorf("a share with a repository_id: %v", err)
	}
	// A redirect to the full Event: the target's member decides.
	next := w.pub(m)
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{
		Events: []store.PublishedEvent{next}, Redirects: []event.Redirect{{Old: full.ID, New: next.ID}},
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, full.ID, lookup("bad"))); !errors.Is(err, event.ErrRepositoryInvalid) || !refusal(err) {
		t.Errorf("a redirect and a bad repository_id: %v", err)
	}
	if _, err := catalogRead(w, events.Resolve(sc, w.alice, full.ID, lookup(w.repo[w.bob].String()))); !errors.Is(err, event.ErrNotFound) || !refusal(err) {
		t.Errorf("a redirect and a Repository its target has no member in: %v", err)
	}
	if res := view(w, events.Resolve(sc, w.alice, full.ID, lookup(w.repo[w.alice].String()))); res.Event != next.ID || res.From != full.ID {
		t.Errorf("a redirect: %+v", res)
	}
	if res := view(w, events.Resolve(sc, w.alice, full.ID, share)); res.Event != next.ID || res.From != full.ID {
		t.Errorf("the share of a redirect: %+v", res)
	}
}

// PATCH /events/{id}: the resolution's 404 before a blank title (400) before a
// cover that is not a UUID (400), all from the cell (amendment 545); a
// redirected id patches its target; fields the request leaves are kept.
func TestPatchRefusalsInOrder(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	a, b := w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2)
	empty, e := w.pub(), w.pub(a, b)
	w.publish(w.alice, empty, e)
	str := func(s string) *string { return &s }
	rev := view(w, state.Get(sc, w.alice)).SourceRevision
	if _, err := do(w, events.Patch(sc, w.alice, empty.ID, event.Patch{Title: str(" "), Cover: str("bad")})); !errors.Is(err, event.ErrNotFound) || !refusal(err) || errors.Is(err, event.ErrInvalid) {
		t.Errorf("no member before a blank title: %v", err)
	}
	if _, err := do(w, events.PatchUserState(sc, w.alice, empty.ID, store.UserState{Hidden: true})); !errors.Is(err, event.ErrNotFound) || !refusal(err) {
		t.Errorf("the whole state on an Event with no member: %v", err)
	}
	if _, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Title: str(" "), Cover: str("bad")})); !errors.Is(err, event.ErrBlankTitle) || !refusal(err) {
		t.Errorf("a blank title before a bad cover: %v", err)
	}
	if _, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Title: str("x"), Cover: str("bad")})); !errors.Is(err, event.ErrCoverInvalid) || !refusal(err) {
		t.Errorf("a bad cover: %v", err)
	}
	if view(w, state.Get(sc, w.alice)).SourceRevision != rev {
		t.Error("a refused patch moved the source revision")
	}
	if _, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Title: str(" Trip "), Cover: str(b.String())})); err != nil {
		t.Fatal(err)
	}
	hide := true
	next := w.pub(a, b)
	if _, err := do(w, events.Publish(sc, w.alice, store.Publication{
		Events: []store.PublishedEvent{next}, Redirects: []event.Redirect{{Old: e.ID, New: next.ID}},
	})); err != nil {
		t.Fatal(err)
	}
	if _, err := do(w, events.Patch(sc, w.alice, next.ID, event.Patch{Title: str("Trip"), Cover: str(b.String())})); err != nil {
		t.Fatal(err)
	}
	res, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Hidden: &hide}))
	if err != nil || res.Event != next.ID || res.From != e.ID {
		t.Fatalf("a redirected id: %+v, %v", res, err)
	}
	row := view(w, events.Get(sc, w.alice, next.ID))
	if row.TitleOverride == nil || *row.TitleOverride != "Trip" || row.CoverOverride != b || !row.Hidden {
		t.Errorf("the target kept the fields the patch left: %+v", row)
	}
	if _, err := do(w, events.PatchUserState(sc, w.alice, e.ID, store.UserState{Hidden: true})); !errors.Is(err, event.ErrNotFound) || !refusal(err) {
		t.Errorf("the whole state on a redirected row: %v", err)
	}
}

// PATCH /events/{id} keeps the resolver's cover where the request leaves it:
// an override on a member of kind photo, video or live_photo is kept, one on
// another kind is written NULL (legacy: events.go:398, resolver.go:160-177);
// a nil-UUID cover is a 409 that writes nothing (commands.go:84-88).
func TestPatchKeepsOnlyAnEligibleCover(t *testing.T) {
	w := newWorld(t)
	sc := owner.Of(w.alice)
	photo := w.media(w.alice, "a.jpg", 1)
	sound := w.media(w.alice, "b.jpg", 2)
	e := w.pub(photo, sound)
	w.publish(w.alice, e)
	// A member whose kind is no longer eligible: no route adds an audio
	// member (INV-21), so the fixture changes the kind of one in place.
	w.must(func(tx db.Tx) error { return assetstore.MediaItems{}.SetKind(tx, sound, asset.KindAudio) })
	str := func(s string) *string { return &s }
	for _, c := range []struct {
		cover, want id.ID
	}{{photo, photo}, {sound, id.ID{}}} {
		if _, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Cover: str(c.cover.String())})); err != nil {
			t.Fatal(err)
		}
		if _, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Title: str("Trip")})); err != nil {
			t.Fatal(err)
		}
		if got := view(w, events.Get(sc, w.alice, e.ID)).CoverOverride; got != c.want {
			t.Errorf("override %v after a title-only patch: %v, want %v", c.cover, got, c.want)
		}
	}
	if _, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Cover: str(photo.String())})); err != nil {
		t.Fatal(err)
	}
	rev := view(w, state.Get(sc, w.alice)).SourceRevision
	if _, err := do(w, events.Patch(sc, w.alice, e.ID, event.Patch{Cover: str("00000000-0000-0000-0000-000000000000")})); !errors.Is(err, event.ErrConstraintConflict) {
		t.Errorf("a nil-UUID cover: %v", err)
	}
	if got := view(w, events.Get(sc, w.alice, e.ID)).CoverOverride; got != photo || view(w, state.Get(sc, w.alice)).SourceRevision != rev {
		t.Errorf("a refused nil-UUID cover wrote: cover %v", got)
	}
}
