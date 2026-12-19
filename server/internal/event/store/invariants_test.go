package store_test

import (
	"errors"
	"math/rand/v2"
	"testing"

	"lumilio.dev/server/internal/event"
	"lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

// Invariant (INV-07): an owner's reads and writes do not reach another owner's
// events; a scope that does not see the owner reaches nothing, whatever it
// names, and a refused call changes nothing.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	a, b := w.media(w.alice, "a.jpg", 1), w.media(w.alice, "b.jpg", 2)
	e1, e2 := w.pub(a), w.pub(b)
	w.publish(w.alice, e1, e2)
	must(w, store.MarkFactsChanged(owner.Of(w.alice), w.alice, "setup"))
	run := must(w, runs.Request(owner.Of(w.alice), w.alice)).Run
	before := w.count(`SELECT count(*) FROM events`) + w.count(`SELECT count(*) FROM event_media_items`) + w.count(`SELECT count(*) FROM event_constraints`)
	srcBefore := view(w, state.Get(owner.Of(w.alice), w.alice)).SourceRevision

	for _, sc := range []owner.Scope{owner.Of(w.bob), {}} {
		denied := map[string]error{
			"get":         func() error { _, e := catalogRead(w, events.Get(sc, w.alice, e1.ID)); return e }(),
			"members":     func() error { _, e := catalogRead(w, events.Members(sc, w.alice, e1.ID)); return e }(),
			"resolve":     func() error { _, e := catalogRead(w, events.Resolve(sc, w.alice, e1.ID, read)); return e }(),
			"redirect":    func() error { _, e := catalogRead(w, events.RedirectOf(sc, w.alice, e1.ID)); return e }(),
			"constraints": func() error { _, e := catalogRead(w, events.Constraints(sc, w.alice)); return e }(),
			"publish": func() error {
				_, e := do(w, events.Publish(sc, w.alice, store.Publication{Events: []store.PublishedEvent{e1}}))
				return e
			}(),
			"merge":  func() error { _, e := do(w, events.Merge(sc, w.alice, []id.ID{e1.ID, e2.ID}, e1.ID)); return e }(),
			"split":  func() error { _, e := do(w, events.Split(sc, w.alice, e1.ID, a)); return e }(),
			"remove": func() error { _, e := do(w, events.RemoveMember(sc, w.alice, e1.ID, a)); return e }(),
			"add":    func() error { _, e := do(w, events.AddMembers(sc, w.alice, e1.ID, []id.ID{b})); return e }(),
			"patch": func() error {
				_, e := do(w, events.PatchUserState(sc, w.alice, e1.ID, store.UserState{Hidden: true}))
				return e
			}(),
			"mark":     func() error { _, e := do(w, store.MarkFactsChanged(sc, w.alice, "x")); return e }(),
			"state":    func() error { _, e := catalogRead(w, state.Get(sc, w.alice)); return e }(),
			"status":   func() error { _, e := catalogRead(w, state.Status(sc, w.alice)); return e }(),
			"pause":    func() error { _, e := do(w, state.SetPaused(sc, w.alice, true)); return e }(),
			"pipeline": func() error { _, e := catalogRead(w, pipe.Get(sc, w.alice)); return e }(),
			"request":  func() error { _, e := do(w, pipe.Request(sc, w.alice, event.PipeOnFactChanged, 1)); return e }(),
			"commit":   func() error { _, e := do(w, pipe.Commit(sc, w.alice, 1, 1)); return e }(),
			"failure":  func() error { _, e := do(w, pipe.TerminalFailure(sc, w.alice, 1, 1, "x")); return e }(),
			"rebuild":  func() error { _, e := do(w, runs.Request(sc, w.alice)); return e }(),
			"run":      func() error { _, e := catalogRead(w, runs.Get(sc, w.alice, run)); return e }(),
			"commit pub": func() error {
				_, e := do(w, pipe.CommitPublication(sc, w.alice, 1, 1, store.Publication{}))
				return e
			}(),
		}
		for name, err := range denied {
			if !errors.Is(err, store.ErrAccessDenied) {
				t.Errorf("%s as %v: %v", name, sc, err)
			}
		}
	}
	// The listing functions that take no owner only see the scope's rows.
	if got := view(w, pipe.Pending(owner.Of(w.bob))); len(got) != 0 {
		t.Errorf("bob sees %d pending rows", len(got))
	}
	if got := view(w, pipe.Pending(owner.Scope{})); len(got) != 0 {
		t.Errorf("the invalid scope sees %d pending rows", len(got))
	}
	if n := must(w, pipe.RetryFailed(owner.Scope{}, 1)); n != 0 {
		t.Errorf("the invalid scope retried %d", n)
	}
	if n := must(w, runs.Recover(owner.Scope{})); n != 0 {
		t.Errorf("the invalid scope recovered %d", n)
	}
	if got := must(w, state.InitializeBackfill(owner.Scope{})); len(got) != 0 {
		t.Errorf("the invalid scope initialized %v", got)
	}
	// Bob acting for himself on alice's event ids finds nothing and writes nothing.
	bs := owner.Of(w.bob)
	if got := view(w, events.Get(bs, w.bob, e1.ID)); got != nil {
		t.Errorf("bob reads alice's event: %+v", got)
	}
	if _, err := catalogRead(w, events.Resolve(bs, w.bob, e1.ID, read)); !errors.Is(err, event.ErrNotFound) {
		t.Errorf("bob resolves alice's event: %v", err)
	}
	for name, err := range map[string]error{
		"merge":  func() error { _, e := do(w, events.Merge(bs, w.bob, []id.ID{e1.ID, e2.ID}, e1.ID)); return e }(),
		"split":  func() error { _, e := do(w, events.Split(bs, w.bob, e1.ID, a)); return e }(),
		"remove": func() error { _, e := do(w, events.RemoveMember(bs, w.bob, e1.ID, a)); return e }(),
		"add":    func() error { _, e := do(w, events.AddMembers(bs, w.bob, e1.ID, []id.ID{b})); return e }(),
		"patch":  func() error { _, e := do(w, events.PatchUserState(bs, w.bob, e1.ID, store.UserState{})); return e }(),
	} {
		if err == nil {
			t.Errorf("bob's %s of alice's event was accepted", name)
		}
	}
	after := w.count(`SELECT count(*) FROM events`) + w.count(`SELECT count(*) FROM event_media_items`) + w.count(`SELECT count(*) FROM event_constraints`)
	if before != after {
		t.Errorf("rows %d -> %d after refused calls", before, after)
	}
	if got := view(w, state.Get(owner.Of(w.alice), w.alice)).SourceRevision; got != srcBefore {
		t.Errorf("a refused call moved the revision %d -> %d", srcBefore, got)
	}
	if view(w, state.Get(bs, w.bob)) != nil {
		t.Error("a refused call created bob's state")
	}
	// Everyone and System see every owner (the places that need it are marked).
	if got := view(w, events.Get(owner.Everyone(), w.alice, e1.ID)); got == nil {
		t.Error("everyone does not see alice's event")
	}
}

// checkIntegrity is INV-20 and INV-24 as queries over the whole catalog: it
// returns the first violation.
func checkIntegrity(w *world) string {
	for name, q := range map[string]string{
		"a member of an event that is not active": `SELECT count(*) FROM event_media_items m JOIN events e ON e.event_id = m.event_id WHERE e.status <> 'active'`,
		"a cover on an event that is not active":  `SELECT count(*) FROM events WHERE status <> 'active' AND (generated_cover_media_item_id IS NOT NULL OR cover_override_media_item_id IS NOT NULL)`,
		"a generated cover that is not a member": `SELECT count(*) FROM events e WHERE generated_cover_media_item_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM event_media_items m WHERE m.event_id = e.event_id AND m.media_item_id = e.generated_cover_media_item_id)`,
		"a cover override that is not a member": `SELECT count(*) FROM events e WHERE cover_override_media_item_id IS NOT NULL AND NOT EXISTS (
			SELECT 1 FROM event_media_items m WHERE m.event_id = e.event_id AND m.media_item_id = e.cover_override_media_item_id)`,
		"a redirect whose source is not redirected": `SELECT count(*) FROM event_redirects r JOIN events e ON e.event_id = r.old_event_id WHERE e.status <> 'redirected'`,
		"a redirected event with no redirect":       `SELECT count(*) FROM events e WHERE status = 'redirected' AND NOT EXISTS (SELECT 1 FROM event_redirects r WHERE r.old_event_id = e.event_id)`,
		// A target is active when the row is written (event.DecideRedirect); a later
		// publish may retire it, and the old server's resolver then answers not
		// found for the old id, which Events.Resolve keeps. A row is never
		// re-pointed (amendment 436), so a target may later be redirected itself.
		"a redirect across owners":               `SELECT count(*) FROM event_redirects r JOIN events o ON o.event_id = r.old_event_id JOIN events n ON n.event_id = r.new_event_id WHERE o.owner_id <> n.owner_id`,
		"an audio member":                        `SELECT count(*) FROM event_media_items m JOIN media_items i ON i.media_item_id = m.media_item_id WHERE i.media_kind = 'audio'`,
		"a member of another owner":              `SELECT count(*) FROM event_media_items m JOIN media_items i ON i.media_item_id = m.media_item_id WHERE i.owner_id <> m.owner_id`,
		"a published revision beyond the source": `SELECT count(*) FROM event_owner_state WHERE published_revision > source_revision`,
	} {
		if n := w.count(q); n != 0 {
			return name
		}
	}
	return ""
}

// Property (INV-20, INV-21, INV-22, INV-24): over any sequence of publishes
// and corrections, whether accepted or refused, the integrity predicates of
// the old triggers hold after every step, no audio is ever a member, an
// accepted correction moves the source revision and a refused one does not.
func TestIntegrityHoldsOverRandomHistories(t *testing.T) {
	for seed := uint64(1); seed <= 6; seed++ {
		rng := rand.New(rand.NewPCG(seed, 99))
		w := newWorld(t)
		sc := owner.Of(w.alice)
		var media []id.ID
		for i := 0; i < 8; i++ {
			media = append(media, w.media(w.alice, string(rune('a'+i))+".jpg", i))
		}
		media = append(media, w.media(w.bob, "bob.jpg", 1))
		song := w.ins(w.alice, "s.mp3", 9, "AUDIO").MediaItem
		media = append(media, song)
		var known []id.ID // every event id ever published, any status
		pick := func() id.ID {
			if len(known) == 0 || rng.IntN(8) == 0 {
				return w.nid()
			}
			return known[rng.IntN(len(known))]
		}
		someMedia := func(n int) []id.ID {
			var out []id.ID
			for _, i := range rng.Perm(len(media))[:n] {
				out = append(out, media[i])
			}
			return out
		}
		for step := 0; step < 60; step++ {
			rev := event.OwnerState{}
			if cur := view(w, state.Get(sc, w.alice)); cur != nil {
				rev = *cur
			}
			var (
				err        error
				correction bool
			)
			op := rng.IntN(7)
			switch op {
			case 0: // a publish of a random partition of the eligible media
				var evs []store.PublishedEvent
				ms := someMedia(1 + rng.IntN(6))
				for len(ms) > 0 {
					n := 1 + rng.IntN(len(ms))
					e := w.pub(ms[:n]...)
					if len(known) > 0 && rng.IntN(2) == 0 {
						e.ID = known[rng.IntN(len(known))]
						dup := false
						for _, o := range evs {
							dup = dup || o.ID == e.ID
						}
						if dup {
							e.ID = w.nid()
						}
					}
					if rng.IntN(3) == 0 {
						e.CoverOverride = ms[rng.IntN(n)]
					}
					evs = append(evs, e)
					ms = ms[n:]
				}
				var reds []event.Redirect
				if rng.IntN(2) == 0 && len(known) > 0 && len(evs) > 0 {
					reds = append(reds, event.Redirect{Old: known[rng.IntN(len(known))], New: evs[rng.IntN(len(evs))].ID})
				}
				var pub store.Published
				pub, err = do(w, events.Publish(sc, w.alice, store.Publication{Events: evs, Redirects: reds}))
				if err == nil {
					for _, e := range evs {
						known = append(known, e.ID)
					}
					if pub.Events != len(evs) {
						t.Fatalf("seed %d step %d: published %d of %d", seed, step, pub.Events, len(evs))
					}
				}
			case 1:
				a, b := pick(), pick()
				_, err = do(w, events.Merge(sc, w.alice, []id.ID{a, b}, a))
				correction = true
			case 2:
				_, err = do(w, events.Split(sc, w.alice, pick(), media[rng.IntN(len(media))]))
				correction = true
			case 3:
				_, err = do(w, events.RemoveMember(sc, w.alice, pick(), media[rng.IntN(len(media))]))
				correction = true
			case 4:
				_, err = do(w, events.AddMembers(sc, w.alice, pick(), someMedia(1+rng.IntN(2))))
				correction = true
			case 5:
				_, err = do(w, events.PatchUserState(sc, w.alice, pick(), store.UserState{Cover: media[rng.IntN(len(media))], Hidden: rng.IntN(2) == 0}))
				correction = true
			case 6:
				must(w, store.MarkFactsChanged(sc, w.alice, "tick"))
			}
			if bad := checkIntegrity(w); bad != "" {
				t.Fatalf("seed %d step %d op %d (err %v): %s", seed, step, op, err, bad)
			}
			after := view(w, state.Get(sc, w.alice))
			if after == nil {
				after = &event.OwnerState{}
			}
			if correction && err != nil && after.SourceRevision != rev.SourceRevision {
				t.Fatalf("seed %d step %d: a refused correction moved the revision (%v)", seed, step, err)
			}
			if correction && err == nil && after.SourceRevision <= rev.SourceRevision {
				t.Fatalf("seed %d step %d: an accepted correction did not move the revision", seed, step)
			}
		}
	}
}
