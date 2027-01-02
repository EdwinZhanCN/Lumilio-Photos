package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/receipt"
	"lumilio.dev/server/internal/search"
	searchstore "lumilio.dev/server/internal/search/store"
)

// A request whose correlation id names a reprocess, retry or reindex receipt
// binds it to the generation requested; any other id binds nothing.
func TestRequestBindsTheReceipt(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	reprocess, ingest := w.receipt(receipt.KindReprocess), w.receipt(receipt.KindIngest)
	w.request(in, pipeline.Interactive, reprocess, pipeline.Analyze, pipeline.Enrich)
	w.request(in, pipeline.Interactive, ingest, pipeline.Derivatives)
	w.request(in, pipeline.Interactive, id.Nth(999), pipeline.Transcode)
	if n := w.count(`SELECT COUNT(*) FROM asset_pipeline_receipt_stages WHERE receipt_id = ?1`, reprocess.String()); n != 2 {
		t.Errorf("reprocess links %d", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM asset_pipeline_receipt_stages`); n != 2 {
		t.Errorf("links %d: an ingest receipt or a stranger's id was bound", n)
	}
	// A later request with the same receipt moves the link to the new generation.
	w.request(in, pipeline.Interactive, reprocess, pipeline.Analyze)
	if v := w.count(`SELECT desired_version FROM asset_pipeline_receipt_stages WHERE receipt_id = ?1 AND stage = 'analyze'`, reprocess.String()); v != 2 {
		t.Errorf("link generation %d", v)
	}
}

// E11: the receipt completes with the last linked stage, and only then; a
// replay of an applied stage settles it again to no effect.
func TestAcknowledgeCompletesTheReceipt(t *testing.T) {
	w := newWorld(t)
	a, b := w.asset("a.jpg", asset.Photo), w.asset("b.jpg", asset.Photo)
	rid := w.receipt(receipt.KindRetry)
	w.request(a, pipeline.Interactive, rid, pipeline.Analyze, pipeline.Enrich)
	w.request(b, pipeline.Interactive, rid, pipeline.Analyze)
	w.request(a, pipeline.Interactive, id.ID{}, pipeline.Derivatives) // a stage the receipt does not wait for
	w.ack(store.Ack{Identity: w.identity(a, pipeline.Analyze)})
	w.ack(store.Ack{Identity: w.identity(a, pipeline.Enrich)})
	w.tick(time.Second)
	if st, _ := w.receiptState(rid); st != "pending" {
		t.Fatalf("the other Asset is outstanding: %s", st)
	}
	w.ack(store.Ack{Identity: w.identity(b, pipeline.Analyze)})
	if st, code := w.receiptState(rid); st != "completed" || code != "" {
		t.Errorf("%s %q", st, code)
	}
	if v := w.count(`SELECT applied_version FROM catalog_operation_receipts WHERE receipt_id = ?1`, rid.String()); v != 1 {
		t.Errorf("applied_version %d", v)
	}
	// The unrelated stage stays pending: the receipt did not wait for it.
	if w.state(a, pipeline.Derivatives) != pipeline.StagePending {
		t.Error("derivatives")
	}
	unchanged(w, "replay", stages.Acknowledge(store.Ack{Identity: w.identity(b, pipeline.Analyze)}))
}

// E10: a linked stage that ended fails the receipt with the code of the stage
// that ended last; a failed receipt is never completed afterwards.
func TestTerminalStageFailsTheReceipt(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	rid := w.receipt(receipt.KindReprocess)
	w.request(in, pipeline.Interactive, rid, pipeline.Analyze, pipeline.Derivatives)
	w.fail(store.Failed{Identity: w.identity(in, pipeline.Analyze), Unsupported: true})
	if st, code := w.receiptState(rid); st != "failed" || code != pipeline.CodeUnsupportedMedia {
		t.Fatalf("%s %q", st, code)
	}
	w.tick(time.Second)
	w.ack(store.Ack{Identity: w.identity(in, pipeline.Derivatives)})
	w.ack(store.Ack{Identity: w.identity(in, pipeline.Analyze)})
	if st, _ := w.receiptState(rid); st != "failed" {
		t.Errorf("a failed receipt is never completed: %s", st)
	}
}

// E11 with the reindex clause (legacy: catalog_handlers.go:755-761): while the
// request pages, the receipt stays pending whatever its linked stages did; the
// last page lets the next settling acknowledgement complete it. The request
// table is written only through search/store.Reindex.
func TestReindexReceiptWaitsForItsPages(t *testing.T) {
	w := newWorld(t)
	a, b := w.asset("a.jpg", asset.Photo), w.asset("b.jpg", asset.Photo)
	rid := w.reindexReceipt()
	w.request(a, pipeline.Background, rid, pipeline.Analyze)
	w.request(b, pipeline.Background, rid, pipeline.Analyze)
	if d := must(w, searchstore.Reindex{}.ApplyWrite(rid, search.PageClaim{Revision: 1, More: true}, "cursor")); d.Outcome != search.CommitApplied {
		t.Fatalf("page 1: %+v", d)
	}
	if view(w, searchstore.Reindex{}.State(rid)) != search.ReindexPaging {
		t.Fatal("the request still pages")
	}
	w.ack(store.Ack{Identity: w.identity(a, pipeline.Analyze)})
	w.ack(store.Ack{Identity: w.identity(b, pipeline.Analyze)})
	if st, _ := w.receiptState(rid); st != "pending" {
		t.Fatalf("a page is still to come: %s", st)
	}
	if d := must(w, searchstore.Reindex{}.ApplyWrite(rid, search.PageClaim{Revision: 2}, "")); d.Outcome != search.CommitApplied || d.To != search.ReindexFinished {
		t.Fatalf("last page: %+v", d)
	}
	if st, _ := w.receiptState(rid); st != "pending" {
		t.Fatalf("applying the page does not touch the receipt: %s", st)
	}
	w.ack(store.Ack{Identity: w.identity(b, pipeline.Analyze)}) // replay of an applied linked stage settles
	if st, code := w.receiptState(rid); st != "completed" || code != "" {
		t.Errorf("%s %q", st, code)
	}
}

// A reindex receipt without a request row completes with its last stage, as
// a retry does (the old NOT EXISTS holds).
func TestReindexReceiptWithoutRequestCompletes(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	rid := w.receipt(receipt.KindReindex)
	w.request(in, pipeline.Background, rid, pipeline.Analyze)
	w.ack(store.Ack{Identity: w.identity(in, pipeline.Analyze)})
	if st, _ := w.receiptState(rid); st != "completed" {
		t.Errorf("%s", st)
	}
}

// E10 does not read the request: a linked stage that ended fails the receipt
// even while its request pages.
func TestReindexReceiptFailsWhilePaging(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	rid := w.reindexReceipt()
	w.request(in, pipeline.Background, rid, pipeline.Analyze)
	if view(w, searchstore.Reindex{}.State(rid)) != search.ReindexPaging {
		t.Fatal("the request pages")
	}
	w.fail(store.Failed{Identity: w.identity(in, pipeline.Analyze), Unsupported: true})
	if st, code := w.receiptState(rid); st != "failed" || code != pipeline.CodeUnsupportedMedia {
		t.Errorf("%s %q", st, code)
	}
}

// Amendment 499 (applied x E2): a success of an older generation reaching a
// stage applied at a newer one is stale, tested before the duplicate, and
// settles no receipt; a success of the row's own generation is the duplicate
// and settles the receipts again (legacy: catalog_handlers.go:675-677, :698-702).
// The receipt is bound to the applied generation by the link row directly,
// since a request that binds it before the success would complete it there.
func TestStaleSuccessOfAnAppliedStageLeavesTheReceipt(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Interactive, id.ID{}, pipeline.Derivatives)
	old := w.identity(in, pipeline.Derivatives)
	w.request(in, pipeline.Interactive, id.ID{}, pipeline.Derivatives)
	cur := w.identity(in, pipeline.Derivatives)
	if old.Desired != 1 || cur.Desired != 2 {
		t.Fatalf("generations %d, %d", old.Desired, cur.Desired)
	}
	if out := w.ack(store.Ack{Identity: cur}); out != pipeline.Applied {
		t.Fatalf("apply 2: %s", out)
	}
	rid := w.receipt(receipt.KindReprocess)
	w.exec(`INSERT INTO asset_pipeline_receipt_stages (receipt_id, asset_id, stage, desired_version) VALUES (?1, ?2, ?3, 2)`,
		rid.String(), in.Asset.String(), string(pipeline.Derivatives))
	updated := w.count(`SELECT updated_at FROM catalog_operation_receipts WHERE receipt_id = ?1`, rid.String())
	w.tick(time.Second)

	if out := unchanged(w, "stale success", stages.Acknowledge(store.Ack{Identity: old})); out != pipeline.Stale {
		t.Errorf("success of generation 1 on a row applied at 2: %s, want stale", out)
	}
	if st, _ := w.receiptState(rid); st != "pending" {
		t.Errorf("a stale success settled the receipt: %s", st)
	}
	if u := w.count(`SELECT updated_at FROM catalog_operation_receipts WHERE receipt_id = ?1`, rid.String()); u != updated {
		t.Errorf("receipt updated_at %d, was %d", u, updated)
	}

	if out := w.ack(store.Ack{Identity: cur}); out != pipeline.Duplicate {
		t.Errorf("success of generation 2 on a row applied at 2: %s, want duplicate", out)
	}
	if st, code := w.receiptState(rid); st != "completed" || code != "" {
		t.Errorf("the duplicate settles the receipt: %s %q", st, code)
	}
}

// A linked stage that will never run keeps no receipt open: that of an Asset in
// the trash, and an enrichment whose derivatives ended without a result.
func TestReceiptDoesNotWaitForWhatNeverComes(t *testing.T) {
	w := newWorld(t)
	good, broken, gone := w.asset("a.jpg", asset.Photo), w.asset("b.jpg", asset.Photo), w.asset("c.jpg", asset.Photo)
	rid := w.receipt(receipt.KindRetry)
	w.request(broken, pipeline.Background, id.ID{}, pipeline.Derivatives)
	w.fail(store.Failed{Identity: w.identity(broken, pipeline.Derivatives), Unsupported: true})
	for _, in := range []assetstoretest.Inserted{good, broken, gone} {
		w.request(in, pipeline.Maintenance, rid, pipeline.Enrich)
	}
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, gone); return err })
	w.ack(store.Ack{Identity: w.identity(good, pipeline.Enrich)})
	if st, _ := w.receiptState(rid); st != "completed" {
		t.Errorf("the receipt is %s", st)
	}
}
