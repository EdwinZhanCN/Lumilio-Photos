package store_test

import (
	"testing"
	"time"

	eventstore "lumilio.dev/server/internal/event/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func (w *world) evt(n uint64, members ...made) eventstore.PublishedEvent {
	ms := make([]id.ID, 0, len(members))
	for _, m := range members {
		ms = append(ms, m.MediaItem)
	}
	return eventstore.PublishedEvent{
		ID: id.Nth(n), Start: time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC), End: time.Date(2026, 1, 1, 11, 0, 0, 0, time.UTC),
		Timezone: "UTC", Members: ms, GeneratedCover: ms[0],
	}
}

func (w *world) publishEvents(user owner.UserID, evs ...eventstore.PublishedEvent) {
	w.t.Helper()
	must(w, eventstore.Events{}.Publish(owner.Of(user), user, eventstore.Publication{Events: evs}))
}

func ids(ms ...made) []id.ID {
	out := []id.ID{}
	for _, m := range ms {
		out = append(out, m.Asset)
	}
	return out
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

// TestEventAssets reads an Event's Assets as the old resolver did: the members
// in position order, a redirect followed one hop, and everything unknown,
// foreign or invalid the empty set.
func TestEventAssets(t *testing.T) {
	w := newWorld(t)
	a := w.add(photo{name: "a.jpg", taken: day(1)})
	b := w.add(photo{name: "b.jpg", taken: day(2)})
	c := w.add(photo{name: "c.jpg", taken: day(3)})
	gone := w.add(photo{name: "gone.jpg", taken: day(4)})
	bob := w.add(photo{name: "bob.jpg", user: w.bob, taken: day(5)})
	w.trash(gone)

	d := w.add(photo{name: "d.jpg", taken: day(6)})
	e := w.add(photo{name: "e.jpg", taken: day(7)})
	main, withGone, absorbed := w.evt(0xabc1, c, a, b), w.evt(5002, gone), w.evt(5003, d, e)
	w.publishEvents(w.alice, main, withGone, absorbed)
	bobEv := w.evt(5004, bob)
	w.publishEvents(w.bob, bobEv)
	alice := owner.Of(w.alice)
	if got := view(w, browser.EventAssets(alice, main.ID.String())); !sameIDs(got, ids(c, a, b)) {
		t.Errorf("members = %v, want %v", got, ids(c, a, b))
	}
	// A member whose only Asset is trashed contributes nothing.
	if got := view(w, browser.EventAssets(alice, withGone.ID.String())); len(got) != 0 {
		t.Errorf("event with a trashed member = %v", got)
	}
	// Not read: an unknown id, an upper-case id, another owner's Event, and the scopes that name no user.
	for name, c := range map[string]struct {
		sc    owner.Scope
		event string
	}{
		"unknown":    {alice, id.Nth(9999).String()},
		"upper case": {alice, upper(main.ID.String())},
		"foreign":    {alice, bobEv.ID.String()},
		"malformed":  {alice, "not an id"},
		"blank":      {alice, ""},
		"everyone":   {owner.Everyone(), main.ID.String()},
		"invalid":    {owner.Scope{}, main.ID.String()},
	} {
		if got := view(w, browser.EventAssets(c.sc, c.event)); len(got) != 0 || got == nil {
			t.Errorf("%s = %v, want the empty set", name, got)
		}
	}
	if got := view(w, browser.EventAssets(owner.Of(w.bob), bobEv.ID.String())); !sameIDs(got, ids(bob)) {
		t.Errorf("bob's event = %v", got)
	}
	// A merged Event is read through its old id, one hop to the survivor.
	must(w, eventstore.Events{}.Merge(alice, w.alice, []id.ID{main.ID, absorbed.ID}, main.ID))
	want := ids(c, a, b, d, e)
	if got := view(w, browser.EventAssets(alice, absorbed.ID.String())); !sameIDs(got, want) {
		t.Errorf("redirected event = %v, want %v", got, want)
	}
	if got := view(w, browser.EventAssets(alice, main.ID.String())); !sameIDs(got, want) {
		t.Errorf("survivor = %v, want %v", got, want)
	}
}

func upper(s string) string {
	out := []byte(s)
	for i, ch := range out {
		if ch >= 'a' && ch <= 'f' {
			out[i] = ch - 32
		}
	}
	return string(out)
}
