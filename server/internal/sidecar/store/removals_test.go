package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/store"
)

func (w *world) queueRemoval(path string) time.Time {
	w.t.Helper()
	w.exec(`INSERT INTO asset_sidecar_removals (repository_id, path, entry_id, updated_at) VALUES (?1, ?2, NULL, ?3)
		ON CONFLICT (repository_id, path) DO UPDATE SET updated_at = excluded.updated_at, retry_after = NULL`,
		w.r1.String(), path, db.TimeOf(w.now))
	return w.now
}

// asset-sidecar-removal: every cell of E3 and E4 against the state it is read
// in, with the updated_at fence of amendment 441.
func TestRemovalCompleteAndDefer(t *testing.T) {
	w := newWorld(t)
	state := func() sidecar.RemovalState { return view(w, removals.State(w.r1, "a.jpg", w.now)) }
	comp := func(at time.Time) db.Write[bool] {
		return func(tx db.Tx) (bool, error) { return removals.Complete(tx, w.r1, "a.jpg", at) }
	}
	def := func(at, retry time.Time) db.Write[bool] {
		return func(tx db.Tx) (bool, error) { return removals.Defer(tx, w.r1, "a.jpg", at, retry) }
	}

	// (none) x E3, E4: refused
	if state() != sidecar.RemovalAbsent {
		t.Fatal(state())
	}
	if got := unchanged(w, "complete of a row that is not", comp(w.now)); got {
		t.Error("completed")
	}
	if got := unchanged(w, "defer of a row that is not", def(w.now, w.now.Add(time.Second))); got {
		t.Error("deferred")
	}

	read := w.queueRemoval("a.jpg")
	if state() != sidecar.RemovalQueued {
		t.Fatal(state())
	}
	// queued x E3 with a path queued again since the read: the row stays
	w.tick(time.Second)
	w.queueRemoval("a.jpg")
	if got := unchanged(w, "complete of a path queued again", comp(read)); got {
		t.Error("completed")
	}
	if got := unchanged(w, "defer of a path queued again", def(read, w.now.Add(time.Minute))); got {
		t.Error("deferred")
	}
	read = w.now
	// queued x E4 -> deferred
	retry := w.now.Add(5 * time.Second)
	if !must(w, def(read, retry)) || state() != sidecar.RemovalDeferred {
		t.Fatal(state())
	}
	if row := view(w, removals.Row(w.r1, "a.jpg")); !row.RetryAfter.Equal(retry) {
		t.Fatalf("%+v", row)
	}
	if rows := view(w, removals.Due(w.now, 10)).Rows; len(rows) != 0 {
		t.Fatalf("a deferred removal is due: %+v", rows)
	}
	// deferred x E4 -> deferred, a new time; E5: the time passes -> queued
	must(w, def(read, w.now.Add(time.Minute)))
	w.tick(2 * time.Minute)
	if state() != sidecar.RemovalQueued {
		t.Fatal(state())
	}
	// deferred x E1: queued again clears the time
	must(w, def(read, w.now.Add(time.Hour)))
	w.tick(time.Second)
	w.queueRemoval("a.jpg")
	if state() != sidecar.RemovalQueued {
		t.Fatal(state())
	}
	// parked: the Repository is not active, so it is not listed; the drain's
	// complete and defer have no reachability guard (amendment 442)
	read = w.now
	w.offline(w.r1)
	if state() != sidecar.RemovalParked {
		t.Fatal(state())
	}
	if rows := view(w, removals.Due(w.now, 10)).Rows; len(rows) != 0 {
		t.Fatalf("a parked removal is due: %+v", rows)
	}
	missed := read.Add(-time.Second)
	// parked x E3 and E4 with the fence missed: parked, nothing written
	if got := unchanged(w, "complete of a parked removal, fence missed", comp(missed)); got {
		t.Error("completed")
	}
	if got := unchanged(w, "defer of a parked removal, fence missed", def(missed, w.now.Add(time.Minute))); got {
		t.Error("deferred")
	}
	// parked x E4 under the fence: retry_after is written, the row stays parked
	retry = w.now.Add(time.Minute)
	if !must(w, def(read, retry)) || state() != sidecar.RemovalParked {
		t.Fatal(state())
	}
	if row := view(w, removals.Row(w.r1, "a.jpg")); !row.RetryAfter.Equal(retry) {
		t.Fatalf("%+v", row)
	}
	// parked x E6 -> deferred while retry_after is in the future
	w.online(w.r1)
	if state() != sidecar.RemovalDeferred {
		t.Fatal(state())
	}
	// ... and queued once it has passed
	w.tick(2 * time.Minute)
	if state() != sidecar.RemovalQueued {
		t.Fatal(state())
	}
	// parked x E3 under the fence: a removal the drain finished before its
	// Repository left active is forgotten
	w.offline(w.r1)
	if state() != sidecar.RemovalParked {
		t.Fatal(state())
	}
	if !must(w, comp(read)) || state() != sidecar.RemovalAbsent {
		t.Fatal(state())
	}
	w.online(w.r1)
	// queued x E3 -> (none)
	read = w.queueRemoval("a.jpg")
	if !must(w, comp(read)) || state() != sidecar.RemovalAbsent {
		t.Fatal(state())
	}
}

// E7 of asset-sidecar-removal (a removed Repository takes its removals) is the
// foreign key of asset_sidecar_removals, held by rule fk-action and by the
// storage test of storage/compose.RemoveRepository, the one caller of
// storage/store.DeleteRepository (DESIGN 6.3).

func TestRemovalDueIsOrderedAndPaged(t *testing.T) {
	w := newWorld(t)
	for _, p := range []string{"c.jpg", "a.jpg", "b.jpg"} {
		w.queueRemoval(p)
	}
	page := view(w, removals.Due(w.now, 2))
	if len(page.Rows) != 2 || !page.More || page.Rows[0].Path != "a.jpg" || page.Rows[1].Path != "b.jpg" {
		t.Fatalf("%+v", page)
	}
	if page := view(w, removals.Due(w.now, 3)); len(page.Rows) != 3 || page.More {
		t.Fatalf("%+v", page)
	}
	if page := view(w, removals.Due(w.now, 0)); len(page.Rows) != 0 {
		t.Fatalf("%+v", page)
	}
}

// A removal whose entry has been published to again since it gave the sidecar
// up leaves the file alone.
func TestRemovalSupersededByARecord(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.exec(`INSERT INTO asset_sidecar_removals (repository_id, path, entry_id, updated_at) VALUES (?1, 'a.jpg', ?2, ?3)`,
		w.r1.String(), a.Entry.String(), db.TimeOf(w.now))
	if rows := view(w, removals.Due(w.now, 10)).Rows; len(rows) != 1 || rows[0].Superseded || rows[0].Entry != a.Entry {
		t.Fatalf("%+v", rows)
	}
	w.rate(a.Asset, 1)
	w.brought(a.Asset, 1)
	if rows := view(w, removals.Due(w.now, 10)).Rows; len(rows) != 1 || !rows[0].Superseded {
		t.Fatalf("%+v", rows)
	}
}

func TestHolders(t *testing.T) {
	w := newWorld(t)
	a := w.photo("dir/a.jpg")
	none := id.Nth(0)
	other := w.photo("dir/other.jpg")
	read := func(path string, exceptOwn bool) store.Holders {
		ex := other.Entry
		if exceptOwn {
			ex = a.Entry
		}
		return view(w, removals.Holders(w.r1, "dir", path, ex))
	}
	// the only holder is the excepted entry: nobody else
	if h := read("dir/a.jpg", true); h.Occupied || h.Held {
		t.Fatalf("%+v", h)
	}
	// a present entry of an Asset never queued has no sidecar of its own
	if h := read("dir/a.jpg", false); !h.Occupied || h.Held {
		t.Fatalf("%+v", h)
	}
	// a present entry whose Asset the drain publishes holds it
	w.rate(a.Asset, 1)
	if h := read("dir/a.jpg", false); !h.Occupied || !h.Held {
		t.Fatalf("%+v", h)
	}
	// a missing entry leaves the path alone
	w.vanish(a.Entry)
	if h := read("dir/a.jpg", false); h.Occupied || h.Held {
		t.Fatalf("%+v", h)
	}
	// a trashed entry holds its sidecar until purge
	w.trashEntry(a)
	if h := read("dir/a.jpg", false); !h.Occupied || !h.Held {
		t.Fatalf("%+v", h)
	}
	// the path of another Repository is another path
	if h := view(w, removals.Holders(w.r2, "dir", "dir/a.jpg", none)); h.Occupied {
		t.Fatalf("%+v", h)
	}
}
