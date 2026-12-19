package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/sidecar"
	"lumilio.dev/server/internal/sidecar/store"
)

func ack(a id.ID, rev int64) db.Write[bool] {
	return func(tx db.Tx) (bool, error) { return outbox.Ack(tx, a, rev) }
}

func deferAsset(a id.ID, rev int64, after time.Time) db.Write[bool] {
	return func(tx db.Tx) (bool, error) { return outbox.Defer(tx, a, rev, after) }
}

func (w *world) outboxRow(a id.ID) *sidecar.OutboxRow { return view(w, outbox.Row(a)) }

func (w *world) outboxState(a id.ID) sidecar.OutboxState {
	return view(w, outbox.State(a, w.now))
}

// E1 (asset-sidecar-outbox): a change of rating, liked or user tags queues the
// Asset in the statement that changes it, whichever store changes it.
func TestFactsQueueTheAsset(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	if w.outboxRow(a) != nil || w.outboxState(a) != sidecar.OutboxAbsent {
		t.Fatal("an Asset nobody changed is queued")
	}
	// (none) x E1 -> due, revision 1 applied 0
	w.rate(a, 4)
	row := w.outboxRow(a)
	if row == nil || row.Revision != 1 || row.Applied != 0 || !row.UpdatedAt.Equal(w.now) || !row.RetryAfter.IsZero() || row.Restored != 0 {
		t.Fatalf("after the first change: %+v", row)
	}
	if got := w.outboxState(a); got != sidecar.OutboxDue {
		t.Fatalf("state %v", got)
	}
	// the same value is no change
	w.tick(time.Second)
	w.rate(a, 4)
	if got := w.outboxRow(a); got.Revision != 1 {
		t.Fatalf("a rating written again queued: %+v", got)
	}
	// due x E1 -> due
	w.like(a, true)
	if got := w.outboxRow(a); got.Revision != 2 || !got.UpdatedAt.Equal(w.now) {
		t.Fatalf("liked: %+v", got)
	}
	// clearing a rating is a change
	w.run(func(tx db.Tx) error { return assets.SetRating(tx, a, nil) })
	if got := w.outboxRow(a); got.Revision != 3 {
		t.Fatalf("rating cleared: %+v", got)
	}
}

func TestUserTagsQueueTheAssetAndOtherTagsDoNot(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	// AI, system, BioCLIP and zero-shot tags are derived data
	for _, source := range []string{"ai", "system", "bioclip_classify", "zeroshot"} {
		w.run(func(tx db.Tx) error {
			tag, err := tags.GetOrCreate(tx, "derived-"+source, "", true)
			if err != nil {
				return err
			}
			return tags.Add(tx, a, tag.ID, 0.9, source)
		})
	}
	if w.outboxRow(a) != nil {
		t.Fatal("a derived tag queued the Asset")
	}
	tag := w.userTag(a, "holiday")
	if got := w.outboxRow(a); got == nil || got.Revision != 1 {
		t.Fatalf("user tag insert: %+v", got)
	}
	// asset_sidecar_tag_rename and the delete of a whole tag have no store of
	// this server to run them through and no contract operation (DESIGN 6.3):
	// the two followers are held by the structure rules only.
	b := w.photo("b.jpg").Asset
	w.run(func(tx db.Tx) error {
		tg, err := tags.GetOrCreate(tx, "scene", "", true)
		if err != nil {
			return err
		}
		return tags.Add(tx, b, tg.ID, 0.5, "ai")
	})
	// a source that turns an AI tag into a user's queues; and back
	w.run(func(tx db.Tx) error {
		tg, _, err := tags.ByName(tx, "scene")
		if err != nil {
			return err
		}
		return tags.Add(tx, b, tg.ID, 1, "user")
	})
	if got := w.outboxRow(b); got == nil || got.Revision != 1 {
		t.Fatalf("a tag turned into the user's: %+v", got)
	}
	w.run(func(tx db.Tx) error {
		tg, _, err := tags.ByName(tx, "scene")
		if err != nil {
			return err
		}
		return tags.Add(tx, b, tg.ID, 0.5, "ai")
	})
	if got := w.outboxRow(b); got.Revision != 2 {
		t.Fatalf("a tag turned out of the user's: %+v", got)
	}
	// removal
	w.run(func(tx db.Tx) error { return tags.Remove(tx, a, tag.ID) })
	if got := w.outboxRow(a); got.Revision != 2 {
		t.Fatalf("user tag delete: %+v", got)
	}
}

// A purge deletes the Asset row before the cascade reaches its tags; a purged
// Asset stays unqueued and its rows go with it (E8).
func TestPurgeLeavesNoOutboxRow(t *testing.T) {
	w := newWorld(t)
	in := w.photo("a.jpg")
	w.userTag(in.Asset, "t")
	w.rate(in.Asset, 3)
	w.purge(in)
	if n := w.count(`SELECT count(*) FROM asset_sidecar_outbox`); n != 0 {
		t.Fatalf("%d outbox rows survive the purge", n)
	}
	if n := w.count(`SELECT count(*) FROM asset_sidecar_entries`); n != 0 {
		t.Fatalf("%d entry records survive the purge", n)
	}
}

// E2: an entry that appears or changes bumps the Asset's existing row and
// queues nothing for an Asset never queued.
func TestEntryFollowersBumpAnExistingRowOnly(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.duplicate(a, w.r1, "copy.jpg", "a.jpg")
	if w.outboxRow(a.Asset) != nil {
		t.Fatal("an entry queued an Asset never queued")
	}
	w.rate(a.Asset, 2)
	w.tick(time.Hour)
	w.duplicate(a, w.r2, "elsewhere.jpg", "a.jpg")
	row := w.outboxRow(a.Asset)
	if row.Revision != 2 || row.UpdatedAt.Equal(w.now) {
		t.Fatalf("an entry inserted: %+v (updated_at is the facts' time, not now %v)", row, w.now)
	}
}

// E2: an entry that goes missing and returns at another path bumps the revision
// at each step, and a restore's mark follows the revision while it is current.
func TestEntryChangeFollowsTheRestoreMark(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 2)
	w.run(func(tx db.Tx) error { _, err := outbox.MarkRestored(tx, a.Asset, w.now.Add(-time.Hour)); return err })
	if got := w.outboxRow(a.Asset); got.Restored != got.Revision || got.Revision != 1 {
		t.Fatalf("restore mark: %+v", got)
	}
	// present -> missing -> present at another path: two bumps, both carry the mark
	w.rename(a.Entry, "renamed.jpg")
	if got := w.outboxRow(a.Asset); got.Revision != 3 || got.Restored != 3 || !got.UpdatedAt.Equal(w.now.Add(-time.Hour)) {
		t.Fatalf("a rename must carry the restored revision with it and leave the facts' time: %+v", got)
	}
	// a revision that is not the restored one is left alone
	w.rate(a.Asset, 5)
	w.rename(a.Entry, "again.jpg")
	if got := w.outboxRow(a.Asset); got.Revision != 6 || got.Restored != 3 {
		t.Fatalf("a restore mark that is not current moved: %+v", got)
	}
}

// E3 (asset-sidecar-outbox): the acknowledgement, every cell of its column.
func TestAcknowledge(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	b := w.photo("b.jpg").Asset

	// (none) x E3: refused, nothing written
	if got := unchanged(w, "ack of a row that is not", ack(b, 1)); got {
		t.Error("a row that is not was acknowledged")
	}

	w.rate(a.Asset, 3)
	// due x E3, an entry with no record: stays due
	if got := unchanged(w, "ack before the entries hold the revision", ack(a.Asset, 1)); got {
		t.Error("acknowledged with an entry never recorded")
	}
	if w.outboxState(a.Asset) != sidecar.OutboxDue {
		t.Fatal("state moved")
	}
	// the drain writes the entry; a change lands while it ran
	w.brought(a.Asset, 1)
	w.like(a.Asset, true)
	if got := unchanged(w, "ack of a revision overtaken", ack(a.Asset, 1)); got {
		t.Error("an overtaken revision was acknowledged")
	}
	// due x E3 -> published
	w.brought(a.Asset, 2)
	w.exec(`UPDATE asset_sidecar_outbox SET retry_after = ?1`, db.TimeOf(w.now.Add(-time.Second)))
	if got := must(w, ack(a.Asset, 2)); !got {
		t.Fatal("not acknowledged")
	}
	row := w.outboxRow(a.Asset)
	if row.Applied != 2 || !row.RetryAfter.IsZero() {
		t.Fatalf("%+v", row)
	}
	if w.outboxState(a.Asset) != sidecar.OutboxPublished {
		t.Fatal("not published")
	}
	// published x E3: refused
	if got := unchanged(w, "ack of a published row", ack(a.Asset, 2)); got {
		t.Error("a published row was acknowledged")
	}
	// published x E1 -> due again, applied stays
	w.rate(a.Asset, 1)
	if row := w.outboxRow(a.Asset); row.Revision != 3 || row.Applied != 2 || w.outboxState(a.Asset) != sidecar.OutboxDue {
		t.Fatalf("%+v", row)
	}
}

// deferred x E3 -> published; a skipped record counts as holding the revision.
func TestAcknowledgeDeferredWaitingAndSkipped(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 3)
	row := w.outboxRow(a.Asset)
	w.run(func(tx db.Tx) error {
		_, err := entries.Record(tx, store.Recording{Entry: a.Entry, Asset: a.Asset, Path: "a.jpg", Revision: row.Revision, Skip: sidecar.SkipNameTooLong})
		return err
	})
	must(w, deferAsset(a.Asset, row.Revision, w.now.Add(time.Minute)))
	if w.outboxState(a.Asset) != sidecar.OutboxDeferred {
		t.Fatalf("state %v", w.outboxState(a.Asset))
	}
	if !must(w, ack(a.Asset, row.Revision)) {
		t.Fatal("deferred x E3 must publish")
	}
	if got := w.outboxRow(a.Asset); got.Applied != row.Revision || !got.RetryAfter.IsZero() {
		t.Fatalf("%+v", got)
	}

	// waiting: the only entry sits in a Repository that is not active
	b := w.insertIn(w.r2, "b.jpg", "")
	w.rate(b.Asset, 1)
	w.offline(w.r2)
	if got := w.outboxState(b.Asset); got != sidecar.OutboxWaiting {
		t.Fatalf("state %v", got)
	}
	// waiting x E3: the statement matches nothing, the row stays waiting
	if got := unchanged(w, "ack of a waiting row", ack(b.Asset, 1)); got {
		t.Error("a waiting row was acknowledged")
	}
	if got := w.outboxState(b.Asset); got != sidecar.OutboxWaiting {
		t.Fatalf("state %v", got)
	}
	// waiting x E4: no reachability guard, the row is deferred under the fence
	retry := w.now.Add(time.Minute)
	if got := unchanged(w, "defer of a waiting row, fence missed", deferAsset(b.Asset, 9, retry)); got {
		t.Error("deferred a revision the row does not hold")
	}
	if !must(w, deferAsset(b.Asset, 1, retry)) {
		t.Fatal("waiting x E4 must write retry_after")
	}
	if got := w.outboxState(b.Asset); got != sidecar.OutboxDeferred {
		t.Fatalf("state %v", got)
	}
	// once the time passes the row is derived again: waiting
	w.tick(2 * time.Minute)
	if got := w.outboxState(b.Asset); got != sidecar.OutboxWaiting {
		t.Fatalf("state %v", got)
	}
	w.online(w.r2)
	if got := w.outboxState(b.Asset); got != sidecar.OutboxDue {
		t.Fatalf("state %v", got)
	}
}

// A row due by the third case (every entry holds the revision and the row is
// not acknowledged: the drain's records are written, its acknowledgement is
// next) is published by the acknowledgement that follows the records in the
// same transaction; Due does not list it (amendment 442).
func TestAcknowledgeAfterTheBatchsRecords(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 3)
	w.brought(a.Asset, 1)
	if got := w.outboxState(a.Asset); got != sidecar.OutboxDue {
		t.Fatalf("state %v", got)
	}
	if page := view(w, outbox.Due(w.now, 10)); len(page.Assets) != 0 {
		t.Fatalf("a row due by the third case is listed: %+v", page)
	}
	if !must(w, ack(a.Asset, 1)) || w.outboxState(a.Asset) != sidecar.OutboxPublished {
		t.Fatalf("state %v", w.outboxState(a.Asset))
	}
}

// E4: the deferral, every cell of its column.
func TestDefer(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	retry := w.now.Add(5 * time.Second)

	if got := unchanged(w, "defer of a row that is not", deferAsset(a.Asset, 1, retry)); got {
		t.Error("deferred a row that is not")
	}
	w.rate(a.Asset, 3)
	// a change written since the drain read the Asset is due at once
	if got := unchanged(w, "defer at an old revision", deferAsset(a.Asset, 7, retry)); got {
		t.Error("deferred a revision the row does not hold")
	}
	// due x E4 -> deferred
	if !must(w, deferAsset(a.Asset, 1, retry)) {
		t.Fatal("not deferred")
	}
	if got := w.outboxRow(a.Asset); !got.RetryAfter.Equal(retry) || w.outboxState(a.Asset) != sidecar.OutboxDeferred {
		t.Fatalf("%+v", got)
	}
	// deferred x E4 -> deferred, a new time
	later := w.now.Add(time.Minute)
	must(w, deferAsset(a.Asset, 1, later))
	if got := w.outboxRow(a.Asset); !got.RetryAfter.Equal(later) {
		t.Fatalf("%+v", got)
	}
	// deferred x E5: the time passes; due again with no write
	w.tick(2 * time.Minute)
	if w.outboxState(a.Asset) != sidecar.OutboxDue {
		t.Fatalf("state %v", w.outboxState(a.Asset))
	}
	// deferred x E1: a new change clears the time
	must(w, deferAsset(a.Asset, 1, w.now.Add(time.Hour)))
	w.like(a.Asset, true)
	if got := w.outboxRow(a.Asset); !got.RetryAfter.IsZero() || w.outboxState(a.Asset) != sidecar.OutboxDue {
		t.Fatalf("%+v", got)
	}
	// deferred x E2 keeps the time
	must(w, deferAsset(a.Asset, 2, w.now.Add(time.Hour)))
	w.duplicate(a, w.r2, "dup.jpg", "a.jpg")
	if got := w.outboxRow(a.Asset); got.Revision != 3 || got.RetryAfter.IsZero() || w.outboxState(a.Asset) != sidecar.OutboxDeferred {
		t.Fatalf("%+v", got)
	}
	// deferred x E3 with the fence missed: the revision the drain read was
	// overtaken by an entry change, which keeps retry_after, so the row stays
	// deferred (amendment 442).
	w.brought(a.Asset, 2)
	if got := unchanged(w, "ack of an overtaken deferred row", ack(a.Asset, 2)); got {
		t.Error("overtaken")
	}
	// published x E4: refused
	w.exec(`UPDATE asset_sidecar_outbox SET applied_revision = revision, retry_after = NULL`)
	if got := unchanged(w, "defer of a published row", deferAsset(a.Asset, 3, retry)); got {
		t.Error("deferred a published row")
	}
}

// E10: a restart writes nothing; the retry time is persisted.
func TestRetryTimeIsPersisted(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	w.rate(a.Asset, 3)
	must(w, deferAsset(a.Asset, 1, w.now.Add(time.Minute)))
	page := view(w, outbox.Due(w.now, 10))
	if len(page.Assets) != 0 {
		t.Fatalf("a deferred Asset is due: %+v", page)
	}
	page = view(w, outbox.Due(w.now.Add(time.Minute), 10))
	if len(page.Assets) != 1 || page.Assets[0].Asset != a.Asset {
		t.Fatalf("an Asset past its retry is not due: %+v", page)
	}
}

func TestDueListsWhatTheDrainPublishes(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")
	b := w.photo("b.jpg")
	c := w.insertIn(w.r2, "c.jpg", "")
	w.rate(a.Asset, 4)
	w.like(a.Asset, true)
	w.userTag(a.Asset, "zeta")
	w.userTag(a.Asset, "alpha")
	w.run(func(tx db.Tx) error {
		tg, err := tags.GetOrCreate(tx, "derived", "", true)
		if err != nil {
			return err
		}
		return tags.Add(tx, a.Asset, tg.ID, 0.9, "ai")
	})
	w.like(b.Asset, true)
	w.like(c.Asset, true)
	w.offline(w.r2) // c waits: every entry of it sits in a Repository that is not active

	page := view(w, outbox.Due(w.now, 10))
	if len(page.Assets) != 2 || page.More {
		t.Fatalf("%+v", page)
	}
	first := page.Assets[0]
	if first.Asset.String() > page.Assets[1].Asset.String() {
		t.Error("not in id order")
	}
	for _, d := range page.Assets {
		if d.Asset == c.Asset {
			t.Error("a waiting Asset is listed")
		}
		if d.Asset == a.Asset {
			if d.Revision != 4 || d.Facts.Rating == nil || *d.Facts.Rating != 4 || !d.Facts.Liked || len(d.Facts.Tags) != 2 || !d.UpdatedAt.Equal(w.now) {
				t.Errorf("facts of a: %+v", d)
			}
		}
	}
	// a page of one says more are left
	page = view(w, outbox.Due(w.now, 1))
	if len(page.Assets) != 1 || !page.More {
		t.Fatalf("%+v", page)
	}
	// once every entry holds the revision the Asset is no longer listed
	w.brought(a.Asset, 4)
	w.brought(b.Asset, 1)
	for _, d := range view(w, outbox.Due(w.now, 10)).Assets {
		t.Errorf("still listed: %+v", d)
	}
	// an Asset with no present or missing entry at all is due
	w.exec(`DELETE FROM asset_sidecar_entries`)
	w.unsupported(b.Entry)
	found := false
	for _, d := range view(w, outbox.Due(w.now, 10)).Assets {
		found = found || d.Asset == b.Asset
	}
	if !found {
		t.Error("an Asset without an entry is not due")
	}
}

// E6 and E7: a scan's restore and requeue.
func TestRestoreGateMarkAndRequeue(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg")

	g := view(w, outbox.RestoreGate(a.Asset))
	if !g.Found || g.HasFacts || g.Queued {
		t.Fatalf("%+v", g)
	}
	if gone := view(w, outbox.RestoreGate(id.Nth(77))); gone.Found {
		t.Fatalf("%+v", gone)
	}
	// (none) x E6: no row, nothing to mark; (none) x E7 refused
	if got := unchanged(w, "mark of an Asset never queued", func(tx db.Tx) (bool, error) {
		return outbox.MarkRestored(tx, a.Asset, w.now)
	}); got {
		t.Error("marked a row that is not")
	}
	if got := unchanged(w, "requeue of an Asset never queued", func(tx db.Tx) (bool, error) { return outbox.Requeue(tx, a.Asset) }); got {
		t.Error("requeued a row that is not")
	}

	// the restore: the facts update queues the Asset, the mark carries the
	// sidecar's time and the revision
	sidecarTime := w.now.Add(-48 * time.Hour)
	w.rate(a.Asset, 5)
	if !must(w, func(tx db.Tx) (bool, error) { return outbox.MarkRestored(tx, a.Asset, sidecarTime) }) {
		t.Fatal("not marked")
	}
	row := w.outboxRow(a.Asset)
	if !row.UpdatedAt.Equal(sidecarTime) || row.Restored != row.Revision || row.Revision != 1 {
		t.Fatalf("%+v", row)
	}
	g = view(w, outbox.RestoreGate(a.Asset))
	if !g.HasFacts || !g.Queued || g.Revision != 1 || g.Restored != 1 || !g.UpdatedAt.Equal(sidecarTime) {
		t.Fatalf("%+v", g)
	}

	// requeue: the facts did not change, so updated_at stays; the restore's
	// mark follows the revision
	must(w, func(tx db.Tx) (bool, error) { return outbox.Requeue(tx, a.Asset) })
	row = w.outboxRow(a.Asset)
	if row.Revision != 2 || row.Restored != 2 || !row.UpdatedAt.Equal(sidecarTime) {
		t.Fatalf("%+v", row)
	}
	// a mark that is not the current revision does not follow it
	w.like(a.Asset, true)
	must(w, func(tx db.Tx) (bool, error) { return outbox.Requeue(tx, a.Asset) })
	if row = w.outboxRow(a.Asset); row.Revision != 4 || row.Restored != 2 {
		t.Fatalf("%+v", row)
	}
	// published x E7 -> due
	w.brought(a.Asset, 4)
	must(w, ack(a.Asset, 4))
	must(w, func(tx db.Tx) (bool, error) { return outbox.Requeue(tx, a.Asset) })
	if w.outboxState(a.Asset) != sidecar.OutboxDue {
		t.Fatal("a published row requeued is not due")
	}
	// published x E6 -> due (accepted open item, QUESTIONS E)
	w.brought(a.Asset, 5)
	must(w, ack(a.Asset, 5))
	must(w, func(tx db.Tx) (bool, error) { return outbox.MarkRestored(tx, a.Asset, sidecarTime) })
	if row = w.outboxRow(a.Asset); row.Revision != 6 || row.Restored != 6 || w.outboxState(a.Asset) != sidecar.OutboxDue {
		t.Fatalf("%+v", row)
	}
	// published x E6 -> waiting: the row is re-queued and every entry of the
	// Asset sits in a Repository that is not active (amendment 493)
	w.brought(a.Asset, 6)
	must(w, ack(a.Asset, 6))
	w.offline(w.r1)
	if w.outboxState(a.Asset) != sidecar.OutboxPublished {
		t.Fatal("a published row is not published while its Repository is offline")
	}
	must(w, func(tx db.Tx) (bool, error) { return outbox.MarkRestored(tx, a.Asset, sidecarTime) })
	if row = w.outboxRow(a.Asset); row.Revision != 7 || row.Restored != 7 || row.Applied != 6 || !row.UpdatedAt.Equal(sidecarTime) {
		t.Fatalf("%+v", row)
	}
	if got := w.outboxState(a.Asset); got != sidecar.OutboxWaiting {
		t.Fatalf("published x E6 with no active entry: %v, want waiting", got)
	}
	if page := view(w, outbox.Due(w.now, 10)); len(page.Assets) != 0 {
		t.Fatalf("a waiting row is listed due: %+v", page)
	}
	w.online(w.r1)
	if got := w.outboxState(a.Asset); got != sidecar.OutboxDue {
		t.Fatalf("waiting row with its Repository active again: %v, want due", got)
	}

	// an Asset with a user tag has facts
	b := w.photo("b.jpg").Asset
	w.userTag(b, "x")
	if g := view(w, outbox.RestoreGate(b)); !g.HasFacts {
		t.Fatalf("%+v", g)
	}
}

// E6 and E7 decide over the facts the store reads, entries_active and
// entries_inactive among them, and the decision must be the state read back
// after the write: the bump's derivation (amendments 442, 493). A Repository
// in maintenance is not active.
func TestRestoreAndRequeueDecideTheStateWritten(t *testing.T) {
	w := newWorld(t)
	a := w.photo("a.jpg").Asset
	w.rate(a, 5)

	// decided runs write and holds its decision over the facts read before it
	// to the state read after it, and to want.
	decided := func(name string, decide func(sidecar.OutboxFacts) (sidecar.OutboxState, error), write db.Write[bool], want sidecar.OutboxState) {
		t.Helper()
		f := view(w, store.Facts(a, w.now))
		decision, err := decide(f)
		if err != nil {
			t.Fatalf("%s: %+v: %v", name, f, err)
		}
		must(w, write)
		got := sidecar.OutboxOf(view(w, store.Facts(a, w.now)))
		if decision != got || got != want {
			t.Fatalf("%s: decided %v over %+v, read back %v, want %v", name, decision, f, got, want)
		}
	}
	publish := func() {
		t.Helper()
		rev := w.outboxRow(a).Revision
		w.brought(a, rev)
		must(w, ack(a, rev))
		if got := w.outboxState(a); got != sidecar.OutboxPublished {
			t.Fatalf("not published: %v", got)
		}
	}
	restore := func(tx db.Tx) (bool, error) { return outbox.MarkRestored(tx, a, w.now.Add(-time.Hour)) }
	requeue := func(tx db.Tx) (bool, error) { return outbox.Requeue(tx, a) }

	for _, ev := range []struct {
		name   string
		decide func(sidecar.OutboxFacts) (sidecar.OutboxState, error)
		write  db.Write[bool]
	}{
		{"E6", sidecar.DecideRestored, restore},
		{"E7", sidecar.DecideRequeue, requeue},
	} {
		// published, its one entry's Repository in maintenance: waiting
		publish()
		w.offline(w.r1)
		decided(ev.name+" published, offline", ev.decide, ev.write, sidecar.OutboxWaiting)
		w.online(w.r1)
		// published, its Repository active: due
		publish()
		decided(ev.name+" published, active", ev.decide, ev.write, sidecar.OutboxDue)
	}

	// due x E7: every record holds the revision, not yet acknowledged, and
	// the Repository goes into maintenance: the bump leaves the row waiting
	w.brought(a, w.outboxRow(a).Revision)
	w.offline(w.r1)
	if got := w.outboxState(a); got != sidecar.OutboxDue {
		t.Fatalf("records up to date, not acknowledged: %v, want due", got)
	}
	decided("E7 due, offline", sidecar.DecideRequeue, requeue, sidecar.OutboxWaiting)
	w.online(w.r1)

	// waiting x E7: the entry in the active Repository is up to date, the one
	// in maintenance is not; after the bump the active one is behind: due
	b1 := w.insertIn(w.r1, "b.jpg", "b")
	w.duplicate(b1, w.r2, "b-copy.jpg", "b")
	a = b1.Asset
	w.rate(a, 4)
	rev := w.outboxRow(a).Revision
	for _, tg := range view(w, entries.ForAsset(a)) {
		if tg.Entry != b1.Entry {
			continue
		}
		w.run(func(tx db.Tx) error {
			_, err := entries.Record(tx, store.Recording{Entry: tg.Entry, Asset: a, Path: tg.Path, Revision: rev})
			return err
		})
	}
	w.offline(w.r2)
	if got := w.outboxState(a); got != sidecar.OutboxWaiting {
		t.Fatalf("an entry in maintenance behind: %v, want waiting", got)
	}
	decided("E7 waiting, an active entry", sidecar.DecideRequeue, requeue, sidecar.OutboxDue)
}
