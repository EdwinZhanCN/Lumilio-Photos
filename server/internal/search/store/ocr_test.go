package store_test

import (
	"strings"
	"testing"

	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/search"
)

func (w *world) outboxState(a id.ID) search.OutboxState { return view(w, outbox.State(a)) }

// E1: an OCR result saved from every state of the outbox machine.
func TestOutboxSavedEveryCell(t *testing.T) {
	w := newWorld(t)
	in := w.photo(w.alice, "a.jpg")
	a := in.Asset
	if w.outboxState(a) != search.OutboxNoRow {
		t.Fatalf("a fresh Asset is %v", w.outboxState(a))
	}
	// (no row) x E1 -> pending at revision 1.
	if rev := w.saveOCR(a, "hello"); rev != 1 || w.outboxState(a) != search.OutboxPending {
		t.Fatalf("first save: revision %d, %v", rev, w.outboxState(a))
	}
	// pending x E1 -> pending, revision + 1; the row is overwritten with it.
	if rev := w.saveOCR(a, "hello again"); rev != 2 || w.outboxState(a) != search.OutboxPending {
		t.Fatalf("second save: revision %d, %v", rev, w.outboxState(a))
	}
	if n := w.count(`SELECT count(*) FROM ocr_index_outbox WHERE asset_id = ?1 AND revision = 2`, a.String()); n != 1 {
		t.Errorf("outbox rows at revision 2: %d", n)
	}
	// clean x E1 -> pending.
	must(w, db.Write[int](func(tx db.Tx) (int, error) {
		return outbox.Acknowledge(tx, []search.OutboxEntry{{Asset: a, Revision: 2}})
	}))
	if w.outboxState(a) != search.OutboxClean {
		t.Fatalf("after the acknowledgement: %v", w.outboxState(a))
	}
	if rev := w.saveOCR(a, "third"); rev != 3 || w.outboxState(a) != search.OutboxPending {
		t.Fatalf("third save: revision %d, %v", rev, w.outboxState(a))
	}
}

// E3: the acknowledgement deletes the row only while it holds the revision.
func TestOutboxAcknowledgeEveryCell(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	b := w.photo(w.alice, "b.jpg").Asset
	ack := func(entries ...search.OutboxEntry) int {
		t.Helper()
		return must(w, db.Write[int](func(tx db.Tx) (int, error) { return outbox.Acknowledge(tx, entries) }))
	}
	w.saveOCR(a, "x")
	w.saveOCR(a, "y") // revision 2

	// pending x E3, the row is newer than the entry: it stays pending.
	before := w.snapshot()
	if n := ack(search.OutboxEntry{Asset: a, Revision: 1}); n != 0 || w.outboxState(a) != search.OutboxPending {
		t.Errorf("stale acknowledgement: %d, %v", n, w.outboxState(a))
	}
	if w.snapshot() != before {
		t.Error("a stale acknowledgement changed the catalog")
	}
	// pending x E3, same revision: clean; the metadata row stays.
	if n := ack(search.OutboxEntry{Asset: a, Revision: 2}); n != 1 || w.outboxState(a) != search.OutboxClean {
		t.Errorf("acknowledgement: %d, %v", n, w.outboxState(a))
	}
	if rev := view(w, outbox.Revision(a)); rev != 2 {
		t.Errorf("metadata revision %d", rev)
	}
	// clean x E3 and (no row) x E3: refused, a duplicate acknowledgement is a no-op.
	before = w.snapshot()
	if n := ack(search.OutboxEntry{Asset: a, Revision: 2}, search.OutboxEntry{Asset: b, Revision: 1}); n != 0 {
		t.Errorf("duplicate acknowledgements deleted %d", n)
	}
	if w.snapshot() != before {
		t.Error("a duplicate acknowledgement changed the catalog")
	}
	// An entry that names nothing is refused whole.
	refuses(w, "no asset", db.Write[int](func(tx db.Tx) (int, error) { return outbox.Acknowledge(tx, []search.OutboxEntry{{Revision: 1}}) }), is(search.ErrIncomplete))
	refuses(w, "no revision", db.Write[int](func(tx db.Tx) (int, error) { return outbox.Acknowledge(tx, []search.OutboxEntry{{Asset: a}}) }), is(search.ErrIncomplete))
}

// E4: the rebuild clears what it read, and no more.
func TestOutboxRebuiltEveryCell(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset // read, unchanged since
	b := w.photo(w.alice, "b.jpg").Asset // saved again after the read
	c := w.photo(w.alice, "c.jpg").Asset // clean
	d := w.photo(w.alice, "d.jpg").Asset // never had OCR
	e := w.photo(w.alice, "e.jpg").Asset // not read by the rebuild
	w.saveOCR(a, "a")
	w.saveOCR(b, "b")
	w.saveOCR(c, "c")
	w.saveOCR(e, "e")
	must(w, db.Write[int](func(tx db.Tx) (int, error) {
		return outbox.Acknowledge(tx, []search.OutboxEntry{{Asset: c, Revision: 1}})
	}))
	w.saveOCR(b, "b2") // revision 2, after the rebuild read revision 1

	before := w.snapshot()
	cleared := must(w, outbox.Rebuilt([]search.OutboxEntry{{Asset: a, Revision: 1}, {Asset: b, Revision: 1}, {Asset: c, Revision: 1}, {Asset: d, Revision: 1}}))
	if cleared != 1 {
		t.Errorf("cleared %d rows", cleared)
	}
	for asset, want := range map[id.ID]search.OutboxState{a: search.OutboxClean, b: search.OutboxPending, c: search.OutboxClean, d: search.OutboxNoRow, e: search.OutboxPending} {
		if got := w.outboxState(asset); got != want {
			t.Errorf("%v: %v, want %v", asset, got, want)
		}
	}
	if w.snapshot() == before {
		t.Error("the rebuild cleared nothing")
	}
	// Doing it again clears nothing: clean x E4 -> clean, (no row) x E4 refused.
	unchanged(w, "again", outbox.Rebuilt([]search.OutboxEntry{{Asset: a, Revision: 1}, {Asset: d, Revision: 1}}))
	refuses(w, "bad fence", outbox.Rebuilt([]search.OutboxEntry{{Asset: a}}), is(search.ErrIncomplete))
}

// E2: a lifecycle change re-publishes the Asset's OCR document, from every
// state; an Asset with no OCR result stays out (the follower of `assets`).
func TestOutboxFollowsLifecycle(t *testing.T) {
	w := newWorld(t)
	pending := w.photo(w.alice, "pending.jpg")
	clean := w.photo(w.alice, "clean.jpg")
	none := w.photo(w.alice, "none.jpg")
	w.saveOCR(pending.Asset, "p")
	w.saveOCR(clean.Asset, "c")
	must(w, db.Write[int](func(tx db.Tx) (int, error) {
		return outbox.Acknowledge(tx, []search.OutboxEntry{{Asset: clean.Asset, Revision: 1}})
	}))
	w.tick(5_000_000)
	w.trash(pending)
	w.trash(clean)
	w.trash(none)
	// pending x E2 -> pending, revision + 1.
	if st, rev := w.outboxState(pending.Asset), view(w, outbox.Revision(pending.Asset)); st != search.OutboxPending || rev != 2 {
		t.Errorf("pending: %v at %d", st, rev)
	}
	// clean x E2 -> pending (an OCR result exists).
	if st, rev := w.outboxState(clean.Asset), view(w, outbox.Revision(clean.Asset)); st != search.OutboxPending || rev != 2 {
		t.Errorf("clean: %v at %d", st, rev)
	}
	// (no row) x E2 -> (no row): there is no OCR result.
	if st := w.outboxState(none.Asset); st != search.OutboxNoRow {
		t.Errorf("(no row): %v", st)
	}
	if n := w.count(`SELECT count(*) FROM ocr_index_outbox WHERE asset_id = ?1`, none.Asset.String()); n != 0 {
		t.Errorf("outbox rows of an Asset with no result: %d", n)
	}
	// The row carries the instant of the change.
	if n := w.count(`SELECT count(*) FROM ocr_index_outbox WHERE asset_id = ?1 AND updated_at = ?2`, pending.Asset.String(), db.TimeOf(w.now)); n != 1 {
		t.Errorf("updated_at is not the transaction's instant")
	}
}

// E7: a purged Asset's document is withdrawn: its metadata revision moves on
// and the outbox row is queued, from every state that has a metadata row; both
// rows outlive the Asset.
func TestOutboxFollowsPurge(t *testing.T) {
	w := newWorld(t)
	pending := w.photo(w.alice, "pending.jpg")
	clean := w.photo(w.alice, "clean.jpg")
	none := w.photo(w.alice, "none.jpg")
	w.saveOCR(pending.Asset, "p")
	w.saveOCR(clean.Asset, "c")
	must(w, db.Write[int](func(tx db.Tx) (int, error) {
		return outbox.Acknowledge(tx, []search.OutboxEntry{{Asset: clean.Asset, Revision: 1}})
	}))
	w.purge(pending)
	w.purge(clean)
	w.purge(none)
	for name, a := range map[string]id.ID{"pending": pending.Asset, "clean": clean.Asset} {
		st, rev := w.outboxState(a), view(w, outbox.Revision(a))
		// The purge trashes first (a lifecycle change, +1) and deletes (+1).
		if st != search.OutboxPending || rev != 3 {
			t.Errorf("%s: %v at %d", name, st, rev)
		}
	}
	if st := w.outboxState(none.Asset); st != search.OutboxNoRow {
		t.Errorf("no result: %v", st)
	}
	// The OCR result went with the Asset (a cascade), the withdrawal stays.
	if n := w.count(`SELECT count(*) FROM ocr_results`); n != 0 {
		t.Errorf("results left: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM ocr_text_items`); n != 0 {
		t.Errorf("items left: %d", n)
	}
	page := view(w, outbox.Batch(10))
	if len(page.Entries) != 2 || page.More {
		t.Errorf("outbox %+v", page)
	}
}

func TestOutboxBatchOrder(t *testing.T) {
	w := newWorld(t)
	var ids []id.ID
	for _, name := range []string{"a.jpg", "b.jpg", "c.jpg"} {
		a := w.photo(w.alice, name).Asset
		ids = append(ids, a)
		w.tick(1_000_000)
		w.saveOCR(a, name)
	}
	page := view(w, outbox.Batch(2))
	if len(page.Entries) != 2 || !page.More || page.Entries[0].Asset != ids[0] || page.Entries[1].Asset != ids[1] {
		t.Errorf("page %+v", page)
	}
	if got := view(w, outbox.Batch(3)); len(got.Entries) != 3 || got.More {
		t.Errorf("full page %+v", got)
	}
	if got := view(w, outbox.Batch(0)); len(got.Entries) != 0 {
		t.Errorf("limit 0 %+v", got)
	}
	// Saving again moves the row to the end.
	w.tick(1_000_000)
	w.saveOCR(ids[0], "again")
	if got := view(w, outbox.Batch(3)); got.Entries[2].Asset != ids[0] || got.Entries[2].Revision != 2 {
		t.Errorf("order after a save %+v", got)
	}
	if view(w, outbox.Count()) != 3 {
		t.Error("count")
	}
}

// The result is replaced whole, in recognition order, with the count kept by
// the follower of its items.
func TestOCRResultsApply(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	if got := view(w, ocr.Get(sys, a)); got != nil {
		t.Fatalf("a result before any: %+v", got)
	}
	items := []search.OCRItem{
		{Text: "zeta", Confidence: 0.5, Box: db.JSON(`[{"x":1,"y":2}]`), Length: 4, Area: 6},
		{Text: "alpha", Confidence: 0.9, Box: db.JSON(`[]`), Length: 5},
		{Text: "mu", Confidence: 1, Box: db.JSON(`[]`), Length: 2},
	}
	must(w, ocr.ApplyWrite(a, "m1", 33, items))
	got := view(w, ocr.Get(sys, a))
	if got == nil || got.Model != "m1" || got.ProcessingMs == nil || *got.ProcessingMs != 33 || len(got.Items) != 3 {
		t.Fatalf("result %+v", got)
	}
	var texts []string
	for _, it := range got.Items {
		texts = append(texts, it.Text)
	}
	if !same(texts, []string{"zeta", "alpha", "mu"}) {
		t.Errorf("recognition order: %v", texts)
	}
	if string(got.Items[0].Box) != `[{"x":1,"y":2}]` || got.Items[0].Area == nil || *got.Items[0].Area != 6 {
		t.Errorf("item %+v", got.Items[0])
	}
	if n := w.count(`SELECT total_count FROM ocr_results WHERE asset_id = ?1`, a.String()); n != 3 {
		t.Errorf("total_count %d", n)
	}
	// Replacing writes the new items only.
	must(w, ocr.ApplyWrite(a, "m2", 5, items[:1]))
	got = view(w, ocr.Get(sys, a))
	if got.Model != "m2" || len(got.Items) != 1 || w.count(`SELECT total_count FROM ocr_results WHERE asset_id = ?1`, a.String()) != 1 {
		t.Errorf("replaced %+v", got)
	}
	// A result with no regions is a result: the Asset has been read.
	must(w, ocr.ApplyWrite(a, "m3", 1, nil))
	if got := view(w, ocr.Get(sys, a)); got == nil || len(got.Items) != 0 || w.outboxState(a) != search.OutboxPending {
		t.Errorf("empty result %+v, %v", got, w.outboxState(a))
	}
	refuses(w, "no asset", ocr.ApplyWrite(id.ID{}, "m", 1, nil), is(search.ErrIncomplete))
	// An Asset that does not exist is the schema's refusal and leaves nothing.
	before := w.snapshot()
	if _, err := do(w, ocr.ApplyWrite(id.Nth(31337), "m", 1, items)); err == nil {
		t.Error("a result for an unknown Asset")
	}
	if w.snapshot() != before {
		t.Error("a failed save left rows behind")
	}
}

func TestOCRDocuments(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg")
	b := w.photo(w.bob, "b.jpg")
	c := w.photo(w.alice, "c.jpg")
	w.saveOCR(a.Asset, "one", "two 22")
	w.saveOCR(b.Asset, "three")
	w.saveOCR(b.Asset, "three again", "more")
	w.tick(1)
	docs := view(w, ocr.Documents(sys, []id.ID{a.Asset, b.Asset, c.Asset}))
	if len(docs) != 2 {
		t.Fatalf("documents %+v", docs)
	}
	da := docs[a.Asset]
	if da.Owner != int64(w.alice) || da.Repository != w.repo[w.alice].String() || da.AssetType != "PHOTO" || da.LifecycleState != "active" || da.Revision != 1 || !same(da.TextItems, []string{"one", "two 22"}) {
		t.Errorf("a: %+v", da)
	}
	if db := docs[b.Asset]; db.Revision != 2 || !same(db.TextItems, []string{"three again", "more"}) {
		t.Errorf("b: %+v", db)
	}
	// A trashed Asset has no active occurrence: no Repository, its state shows.
	w.trash(a)
	if da := view(w, ocr.Documents(sys, []id.ID{a.Asset}))[a.Asset]; da.Repository != "" || da.LifecycleState != "trashed" || da.Revision != 2 {
		t.Errorf("trashed: %+v", da)
	}
	if got := view(w, ocr.Documents(sys, nil)); len(got) != 0 {
		t.Errorf("no ids: %+v", got)
	}
}

func TestOCRDocumentsAfter(t *testing.T) {
	w := newWorld(t)
	var all []id.ID
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		u := w.alice
		if n == "c" {
			u = w.bob
		}
		a := w.photo(u, n+".jpg").Asset
		all = append(all, a)
		w.saveOCR(a, n)
	}
	w.photo(w.alice, "none.jpg") // no result
	var seen []id.ID
	after := id.ID{}
	for step := 0; step < 10; step++ {
		batch := view(w, ocr.DocumentsAfter(sys, after, 2))
		if len(batch) == 0 {
			break
		}
		if len(batch) > 2 {
			t.Fatalf("batch of %d", len(batch))
		}
		for _, d := range batch {
			seen = append(seen, d.Asset)
			if len(d.TextItems) != 1 {
				t.Errorf("document %+v", d)
			}
		}
		after = batch[len(batch)-1].Asset
	}
	if len(seen) != 5 {
		t.Fatalf("saw %d documents", len(seen))
	}
	for i := 1; i < len(seen); i++ {
		if seen[i-1].String() >= seen[i].String() {
			t.Errorf("not in id order: %v", seen)
		}
	}
	if got := view(w, ocr.DocumentsAfter(sys, id.ID{}, 0)); len(got) != 0 {
		t.Errorf("batch 0: %+v", got)
	}
	_ = all
}

func TestOCRPassOpenEveryCell(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	open := func() bool { return must(w, pass.Open()) }

	// (none) x E1, no rows: stays (none), nothing written.
	if unchanged(w, "no rows", pass.Open()) || view(w, pass.State()) != search.PassAbsent {
		t.Fatal("a pass opened with an empty outbox")
	}
	// (none) x E1, rows: running at 1/1/0.
	w.saveOCR(a, "x")
	w.tick(1_000_000)
	if !open() {
		t.Fatal("no pass opened")
	}
	if row := view(w, pass.Row()); row == nil || *row != (search.PassRow{Source: 1, Version: 1}) || view(w, pass.State()) != search.PassRunning {
		t.Fatalf("row %+v", row)
	}
	// running x E1: left alone, even with more rows.
	w.saveOCR(a, "y")
	if unchanged(w, "running", pass.Open()) {
		t.Error("a running pass was reopened")
	}
	// idle x E1, no rows: stays idle.
	must(w, pass.Commit(search.PassClaim{Source: 1, Version: 1, Complete: true}, []search.OutboxEntry{{Asset: a, Revision: 2}}))
	if view(w, pass.State()) != search.PassIdle || view(w, outbox.Count()) != 0 {
		t.Fatalf("after the complete batch: %v, %d outbox rows", view(w, pass.State()), view(w, outbox.Count()))
	}
	if unchanged(w, "idle, no rows", pass.Open()) {
		t.Error("an idle pass opened with an empty outbox")
	}
	// idle x E1, rows: both numbers are the version + 1; the applied revision stays.
	w.saveOCR(a, "z")
	if !open() {
		t.Fatal("no second pass")
	}
	if row := view(w, pass.Row()); *row != (search.PassRow{Source: 2, Version: 2, Applied: 1}) {
		t.Fatalf("second pass %+v", *row)
	}
	// failed x E1: left alone.
	must(w, pass.Fail(2, 2, "boom"))
	w.saveOCR(a, "w")
	if unchanged(w, "failed", pass.Open()) {
		t.Error("a failed pass was reopened")
	}
}

// I-6: the pass counter is the row's own. An Asset saved many times has an
// outbox revision far ahead of the pass, and the pass still opens at the
// version + 1.
func TestOCRPassCounterIsNotAnOutboxRevision(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	for i := 0; i < 7; i++ {
		w.saveOCR(a, "x")
	}
	must(w, pass.Open())
	if row := view(w, pass.Row()); row.Version != 1 || row.Source != 1 {
		t.Fatalf("first pass %+v; outbox revision is %d", row, view(w, outbox.Revision(a)))
	}
	// A save that lands while the pass runs, then the pass completes with the
	// entries it read (revision 7): the newer row stays, the next pass is 2.
	w.saveOCR(a, "late") // revision 8
	res := must(w, pass.Commit(search.PassClaim{Source: 1, Version: 1, Complete: true}, []search.OutboxEntry{{Asset: a, Revision: 7}}))
	if res.Outcome != search.CommitApplied || view(w, outbox.Count()) != 1 {
		t.Fatalf("commit %+v, %d outbox rows", res, view(w, outbox.Count()))
	}
	must(w, pass.Open())
	if row := view(w, pass.Row()); row.Version != 2 || row.Source != 2 || row.Applied != 1 {
		t.Fatalf("second pass %+v", row)
	}
}

// E2 to E5: every cell an OCR batch commit reaches.
func TestOCRPassCommitEveryCell(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	b := w.photo(w.alice, "b.jpg").Asset
	w.saveOCR(a, "a")
	w.saveOCR(b, "b")
	entries := []search.OutboxEntry{{Asset: a, Revision: 1}}
	claim := func(source, version uint64, complete bool) search.PassClaim {
		return search.PassClaim{Source: source, Version: version, Complete: complete}
	}

	// (none) x E2, E3, E4, E5: stale.
	before := w.snapshot()
	for _, c := range []search.PassClaim{claim(1, 1, false), claim(1, 1, true), claim(5, 5, true)} {
		if r := must(w, pass.Commit(c, entries)); r.Outcome != search.CommitStale {
			t.Errorf("(none) %+v: %+v", c, r)
		}
	}
	if w.snapshot() != before {
		t.Error("a batch of no pass changed the catalog")
	}

	must(w, pass.Open())
	// running x E4: another source revision or version is stale and acknowledges nothing.
	before = w.snapshot()
	for _, c := range []search.PassClaim{claim(2, 1, false), claim(1, 2, true)} {
		if r := must(w, pass.Commit(c, entries)); r.Outcome != search.CommitStale || r.Event != string(search.PassE4StaleBatch) {
			t.Errorf("running %+v: %+v", c, r)
		}
	}
	if w.snapshot() != before || view(w, outbox.Count()) != 2 {
		t.Error("a stale batch changed the catalog")
	}
	// running x E2: the entries are acknowledged; the pass goes on.
	r := must(w, pass.Commit(claim(1, 1, false), entries))
	if r.Outcome != search.CommitApplied || r.Event != string(search.PassE2BatchAppliedMore) || view(w, pass.State()) != search.PassRunning || view(w, outbox.Count()) != 1 {
		t.Fatalf("E2: %+v, %v, %d rows", r, view(w, pass.State()), view(w, outbox.Count()))
	}
	// failed x E2: the entries are acknowledged, the error stays.
	must(w, pass.Fail(1, 1, "boom"))
	r = must(w, pass.Commit(claim(1, 1, false), []search.OutboxEntry{{Asset: b, Revision: 1}}))
	if r.Outcome != search.CommitApplied || view(w, pass.State()) != search.PassFailed || view(w, outbox.Count()) != 0 {
		t.Fatalf("failed x E2: %+v, %v, %d", r, view(w, pass.State()), view(w, outbox.Count()))
	}
	if row := view(w, pass.Row()); row.TerminalError != "boom" {
		t.Errorf("the error was touched: %+v", row)
	}
	// failed x E4: stale.
	if r := must(w, pass.Commit(claim(9, 1, true), nil)); r.Outcome != search.CommitStale {
		t.Errorf("failed x E4: %+v", r)
	}
	// failed x E3: the pass completes and the error is cleared.
	r = must(w, pass.Commit(claim(1, 1, true), nil))
	if r.Outcome != search.CommitApplied || r.Event != string(search.PassE3BatchAppliedComplete) || view(w, pass.State()) != search.PassIdle {
		t.Fatalf("failed x E3: %+v, %v", r, view(w, pass.State()))
	}
	if row := view(w, pass.Row()); row.TerminalError != "" || row.Applied != 1 {
		t.Errorf("after completion: %+v", row)
	}
	// idle x E2, E3, E5: duplicates. idle x E4: stale.
	before = w.snapshot()
	for _, c := range []search.PassClaim{claim(1, 1, false), claim(1, 1, true)} {
		if r := must(w, pass.Commit(c, entries)); r.Outcome != search.CommitDuplicate || r.Event != string(search.PassE5DuplicateBatch) {
			t.Errorf("idle %+v: %+v", c, r)
		}
	}
	if r := must(w, pass.Commit(claim(4, 4, true), entries)); r.Outcome != search.CommitStale {
		t.Errorf("idle x E4: %+v", r)
	}
	if w.snapshot() != before {
		t.Error("a duplicate batch changed the catalog")
	}
	// running x E3: a pass that completes in one batch.
	w.saveOCR(a, "again")
	must(w, pass.Open())
	rev := view(w, outbox.Revision(a))
	r = must(w, pass.Commit(claim(2, 2, true), []search.OutboxEntry{{Asset: a, Revision: rev}}))
	if r.Outcome != search.CommitApplied || view(w, pass.State()) != search.PassIdle || view(w, outbox.Count()) != 0 {
		t.Errorf("running x E3: %+v, %v", r, view(w, pass.State()))
	}
	// A claim with no revision, and an entry with no asset, are refused whole.
	refuses(w, "no revision", pass.Commit(search.PassClaim{}, nil), is(search.ErrIncomplete))
	w.saveOCR(a, "once more")
	must(w, pass.Open())
	refuses(w, "bad entry", pass.Commit(claim(3, 3, false), []search.OutboxEntry{{Revision: 1}}), is(search.ErrIncomplete))
}

// E6 and E7: the failure and the retry.
func TestOCRPassFailAndRetryEveryCell(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset

	// (none) x E6: nothing to do. (none) x E7: nothing accepted.
	if unchanged(w, "(none) x E6", pass.Fail(1, 1, "boom")) {
		t.Error("a failure was recorded on no pass")
	}
	if n := unchanged(w, "(none) x E7", pass.Retry()); n != 0 {
		t.Errorf("retry accepted %d", n)
	}
	w.saveOCR(a, "x")
	must(w, pass.Open())
	// running x E7: nothing accepted (no row has a terminal error).
	if n := unchanged(w, "running x E7", pass.Retry()); n != 0 {
		t.Errorf("retry of a running pass accepted %d", n)
	}
	// running x E6 with another revision: matches nothing.
	if unchanged(w, "another pass", pass.Fail(7, 7, "boom")) {
		t.Error("a failure of another pass was recorded")
	}
	// running x E6 -> failed; the scheduler no longer derives it.
	if !must(w, pass.Fail(1, 1, "boom")) || view(w, pass.State()) != search.PassFailed {
		t.Fatalf("E6: %v", view(w, pass.State()))
	}
	if plan := view(w, pass.Derive()); len(plan.Due) != 0 {
		t.Errorf("a failed pass is derived: %+v", plan)
	}
	// failed x E6 overwrites the error.
	if !must(w, pass.Fail(1, 1, "worse")) {
		t.Error("failed x E6")
	}
	if row := view(w, pass.Row()); row.TerminalError != "worse" {
		t.Errorf("error %q", row.TerminalError)
	}
	// failed x E7 -> running again, derived again.
	if n := must(w, pass.Retry()); n != 1 || view(w, pass.State()) != search.PassRunning {
		t.Fatalf("retry accepted %d, %v", n, view(w, pass.State()))
	}
	if plan := view(w, pass.Derive()); len(plan.Due) != 1 {
		t.Errorf("a retried pass is not derived: %+v", plan)
	}
	// idle x E6 is refused; idle x E7 accepts nothing.
	must(w, pass.Commit(search.PassClaim{Source: 1, Version: 1, Complete: true}, []search.OutboxEntry{{Asset: a, Revision: 1}}))
	refuses(w, "idle x E6", pass.Fail(1, 1, "boom"), tableRefusal)
	if n := unchanged(w, "idle x E7", pass.Retry()); n != 0 {
		t.Errorf("retry of an idle pass accepted %d", n)
	}
	refuses(w, "no message", pass.Fail(1, 1, " "), is(search.ErrIncomplete))
}

// running x E6 and failed x E6 for a delivery of an earlier pass: the row went
// idle and E1 opened the next pass, so the failure finds the row moved on,
// keeps its state and writes nothing (OutcomeDuplicate, amendment 495).
func TestOCRPassFailMovedRow(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	w.saveOCR(a, "x")
	must(w, pass.Open())
	derived := view(w, pass.Row())
	must(w, pass.Commit(search.PassClaim{Source: derived.Source, Version: derived.Version, Complete: true}, []search.OutboxEntry{{Asset: a, Revision: 1}}))
	w.saveOCR(a, "y")
	if !must(w, pass.Open()) {
		t.Fatal("no next pass")
	}
	before := *view(w, pass.Row())
	if before.Version == derived.Version || view(w, pass.State()) != search.PassRunning {
		t.Fatalf("next pass %+v", before)
	}
	if unchanged(w, "running, an earlier pass", pass.Fail(derived.Source, derived.Version, "boom")) {
		t.Error("the failure of an earlier pass was recorded")
	}
	if after := *view(w, pass.Row()); after != before || after.TerminalError != "" || view(w, pass.State()) != search.PassRunning {
		t.Errorf("before %+v, after %+v", before, after)
	}
	// failed: the error of the current pass stays; an earlier one writes nothing.
	must(w, pass.Fail(before.Source, before.Version, "current"))
	if unchanged(w, "failed, an earlier pass", pass.Fail(derived.Source, derived.Version, "earlier")) {
		t.Error("the failure of an earlier pass was recorded on a failed pass")
	}
	if row := view(w, pass.Row()); row.TerminalError != "current" || view(w, pass.State()) != search.PassFailed {
		t.Errorf("after %+v", row)
	}
}

func TestOCRPassDerive(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, "a.jpg").Asset
	if plan := view(w, pass.Derive()); len(plan.Due) != 0 {
		t.Errorf("(none): %+v", plan)
	}
	w.saveOCR(a, "x")
	w.saveOCR(a, "y")
	must(w, pass.Open())
	plan := view(w, pass.Derive())
	if len(plan.Due) != 1 || plan.Due[0].Kind != search.Kind || plan.Due[0].Group != search.GroupOCR || plan.Due[0].Key != "all:1:1" {
		t.Fatalf("plan %+v", plan)
	}
	if k, err := search.ParseOCRKey(plan.Due[0].Key); err != nil || k != (search.OCRKey{Source: 1, Version: 1}) {
		t.Errorf("key %v, %v", k, err)
	}
	// The pass completes: nothing is due until the next open.
	must(w, pass.Commit(search.PassClaim{Source: 1, Version: 1, Complete: true}, []search.OutboxEntry{{Asset: a, Revision: 2}}))
	if plan := view(w, pass.Derive()); len(plan.Due) != 0 {
		t.Errorf("idle: %+v", plan)
	}
}

// The OCR tables follow Assets by the schema: an Asset's result is gone with
// it, its items with the result.
func TestOCRSchemaFollowers(t *testing.T) {
	w := newWorld(t)
	for table, want := range map[string]map[string]string{
		"ocr_results":          {"assets": "CASCADE"},
		"ocr_text_items":       {"ocr_results": "CASCADE"},
		"search_embeddings":    {"assets": "CASCADE", "embedding_spaces": "RESTRICT"},
		"embeddings":           {"assets": "CASCADE", "embedding_spaces": "RESTRICT"},
		"asset_quality_scores": {"assets": "CASCADE"},
		// The index rows have no reference: they outlive the Asset.
		"ocr_index_metadata": {},
		"ocr_index_outbox":   {},
	} {
		if got := foreignKeys(w, table); !same(got, want) {
			t.Errorf("%s: %v, want %v", table, got, want)
		}
	}
	// The filename projection follows the Assets (a trigram index of the names).
	w.photo(w.alice, "holiday-beach.jpg")
	if n := w.count(`SELECT count(*) FROM asset_search_fts WHERE asset_search_fts MATCH ?1`, "beach"); n != 1 {
		t.Errorf("fts matches %d", n)
	}
	if n := w.count(`SELECT count(*) FROM asset_search_fts WHERE asset_search_fts MATCH ?1`, strings.Repeat("z", 5)); n != 0 {
		t.Errorf("fts matches %d", n)
	}
}

var _ = owner.System
