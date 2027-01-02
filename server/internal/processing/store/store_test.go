package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/catalog/catalogtest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/processing"
	"lumilio.dev/server/internal/receipt"
	receiptstore "lumilio.dev/server/internal/receipt/store"
)

func TestFactsOfAnEmptyCatalogAreZero(t *testing.T) {
	w := newWorld(t)
	f := view(w, monitor.Facts(w.now, pipeline.Hold{}))
	if !f.Now.Equal(w.now) || f.Media != (processing.MediaFacts{}) {
		t.Errorf("facts = %+v", f)
	}
	for _, spec := range processing.Stages {
		c := f.Stages[spec.ID]
		if c.Pending != 0 || c.Failed != 0 || c.Retrying != 0 || c.Oldest != nil || c.Done != nil || c.Sources != nil {
			t.Errorf("%s = %+v", spec.ID, c)
		}
	}
	if done := view(w, monitor.Done()); len(done) != 0 {
		t.Errorf("done = %v", done)
	}
}

func TestFactsCountPendingFailedAndCoolingAssetStages(t *testing.T) {
	w := newWorld(t)
	a, b, c, d := w.asset(w.alice, "a.jpg"), w.asset(w.alice, "b.jpg"), w.asset(w.bob, "c.jpg"), w.asset(w.bob, "d.jpg")
	w.request(a, id.ID{}, pipeline.Analyze, pipeline.Derivatives)
	w.tick(time.Second)
	w.request(b, id.ID{}, pipeline.Analyze)
	w.request(c, id.ID{}, pipeline.Analyze)
	w.request(d, id.ID{}, pipeline.Analyze)
	w.failTerminal(b, pipeline.Analyze) // terminal
	w.backOff(c, pipeline.Analyze)      // cooling down
	w.apply(d, pipeline.Analyze)        // done
	w.trash(d)

	f := view(w, monitor.Facts(w.now, pipeline.Hold{}))
	m := f.Stages[processing.StageMetadata]
	// a pending, c pending in cooldown; b failed; d is trashed so it counts nowhere.
	if m.Pending != 2 || m.Failed != 1 || m.Retrying != 1 {
		t.Errorf("metadata = %+v", m)
	}
	if m.Oldest == nil || !m.Oldest.Equal(w.now.Add(-time.Second)) {
		t.Errorf("metadata oldest = %v", m.Oldest)
	}
	if th := f.Stages[processing.StageThumbnails]; th.Pending != 1 || th.Failed != 0 {
		t.Errorf("thumbnails = %+v", th)
	}
	// Assets with something pending and no failed stage are in progress; the one with a failed stage is failed.
	if f.Media.Total != 3 || f.Media.InProgress != 2 || f.Media.Failed != 1 {
		t.Errorf("media = %+v", f.Media)
	}
	// Each person's own: nothing of the other's is counted.
	if m := view(w, monitor.Of(w.alice, pipeline.Hold{})); m != (processing.MediaFacts{InProgress: 1, Failed: 1}) {
		t.Errorf("alice's = %+v", m)
	}
	if m := view(w, monitor.Of(w.bob, pipeline.Hold{})); m != (processing.MediaFacts{InProgress: 1}) {
		t.Errorf("bob's = %+v", m)
	}
	// After the cooldown the row waits again.
	w.tick(24 * time.Hour)
	if m := view(w, monitor.Facts(w.now, pipeline.Hold{})).Stages[processing.StageMetadata]; m.Retrying != 0 || m.Pending != 2 {
		t.Errorf("metadata after the cooldown = %+v", m)
	}
}

func TestAwaitingNodeCountsThePendingEnrichmentsThatAreHeld(t *testing.T) {
	w := newWorld(t)
	waiting, failed, read, trashed, early := w.asset(w.alice, "a.jpg"), w.asset(w.alice, "b.jpg"), w.asset(w.bob, "c.jpg"), w.asset(w.bob, "d.jpg"), w.asset(w.bob, "e.jpg")
	for _, a := range []assetstoretest.Inserted{waiting, failed, read, trashed, early} {
		w.request(a, id.ID{}, pipeline.Analyze, pipeline.Enrich)
		if a != early { // which has other work to do first
			w.apply(a, pipeline.Analyze)
		}
	}
	w.failTerminal(failed, pipeline.Enrich)
	w.apply(read, pipeline.Enrich)
	w.trash(trashed)
	for hold, want := range map[pipeline.Hold]int64{{}: 0, {Videos: true}: 0, {Photos: true}: 1, {Photos: true, Videos: true}: 1} {
		if got := view(w, monitor.Facts(w.now, hold)).Media.AwaitingNode; got != want {
			t.Errorf("%+v: %d assets wait, want %d", hold, got, want)
		}
		if got := view(w, monitor.Of(w.bob, hold)).AwaitingNode; got != 0 {
			t.Errorf("%+v: %d of bob's assets wait, want none", hold, got)
		}
		if got := view(w, monitor.Of(w.alice, hold)).AwaitingNode; got != want {
			t.Errorf("%+v: %d of alice's assets wait, want %d", hold, got, want)
		}
	}
}

func TestDoneCountsAppliedRowsOfActiveAssetsOnly(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.asset(w.alice, "a.jpg"), w.asset(w.alice, "b.jpg"), w.asset(w.alice, "c.jpg")
	w.request(a, id.ID{}, pipeline.Analyze, pipeline.Derivatives)
	w.request(b, id.ID{}, pipeline.Analyze)
	w.request(c, id.ID{}, pipeline.Analyze)
	w.apply(a, pipeline.Analyze)
	w.apply(a, pipeline.Derivatives)
	w.apply(b, pipeline.Analyze)
	w.apply(c, pipeline.Analyze)
	w.trash(c)
	got := view(w, monitor.Done())
	if got[pipeline.Analyze] != 2 || got[pipeline.Derivatives] != 1 || got[pipeline.Transcode] != 0 {
		t.Errorf("done = %v", got)
	}
}

func TestFactsCountEachCatalogStage(t *testing.T) {
	w := newWorld(t)
	t0 := w.now
	// import: one pending, one failed inside the window, one failed outside it, one completed.
	w.at(t0.Add(-8 * 24 * time.Hour))
	w.ingest("boom")
	w.at(t0.Add(-50 * time.Second))
	w.ingest("")
	w.at(t0.Add(-40 * time.Second))
	w.ingest("boom")
	w.at(t0)
	// backup: the latest receipt of each subject decides.
	w.at(t0.Add(-100 * time.Second))
	w.receipt(receipt.KindBackup, "b1")
	w.at(t0.Add(-60 * time.Second))
	w.receipt(receipt.KindBackup, "b1")
	w.at(t0.Add(-70 * time.Second))
	b2 := w.receipt(receipt.KindBackup, "b2")
	must(w, db.Write[struct{}](func(tx db.Tx) (struct{}, error) {
		_, err := receiptstore.SettleBackup(tx, b2, receipt.KindBackup, "")
		return struct{}{}, err
	}))
	// events, places, text search.
	w.at(t0.Add(-5 * time.Second))
	w.eventRequest(w.alice, 3)
	w.eventRequest(w.bob, 3)
	w.eventFail(w.bob, 3, "bad")
	w.at(t0.Add(-7 * time.Second))
	a1, a2 := w.asset(w.alice, "a.jpg"), w.asset(w.bob, "b.jpg")
	w.placeFail(w.bob, "bad")
	w.at(t0.Add(-6 * time.Second))
	w.resolutionRequest(2)
	w.at(t0.Add(-3 * time.Second))
	w.ocrPending(a1)
	_ = a2
	w.at(t0)

	f := view(w, monitor.Facts(w.now, pipeline.Hold{}))
	at := func(d time.Duration) *time.Time { v := t0.Add(d); return &v }
	want := map[processing.StageID]processing.StageFacts{
		processing.StageImport:     {Pending: 1, Failed: 1, Oldest: at(-50 * time.Second)},
		processing.StageBackup:     {Pending: 1, Oldest: at(-60 * time.Second)},
		processing.StageEvents:     {Pending: 1, Failed: 1, Oldest: at(-5 * time.Second)},
		processing.StagePlaces:     {Pending: 2, Failed: 1, Oldest: at(-7 * time.Second)},
		processing.StageTextSearch: {Pending: 1, Oldest: at(-3 * time.Second)},
		processing.StageScan:       {},
	}
	for id, w := range want {
		got := f.Stages[id]
		if got.Pending != w.Pending || got.Failed != w.Failed || (got.Oldest == nil) != (w.Oldest == nil) || (w.Oldest != nil && !got.Oldest.Equal(*w.Oldest)) {
			t.Errorf("%s = %+v (oldest %v), want %+v (oldest %v)", id, got, got.Oldest, w, w.Oldest)
		}
	}
}

func TestFactsCountScansThroughTheRepositoryView(t *testing.T) {
	w := newWorld(t)
	w.scanQueued()
	f := view(w, monitor.Facts(w.now, pipeline.Hold{}))
	if s := f.Stages[processing.StageScan]; s.Pending != 1 || s.Failed != 0 || s.Oldest == nil {
		t.Errorf("scan = %+v", s)
	}
}

func TestFactsSourcesCountAssetsByReceiptKind(t *testing.T) {
	w := newWorld(t)
	a, b := w.asset(w.alice, "a.jpg"), w.asset(w.alice, "b.jpg")
	rid := w.receipt(receipt.KindReprocess, "s")
	w.request(a, rid, pipeline.Analyze)
	w.request(b, id.ID{}, pipeline.Analyze)
	got := view(w, monitor.Facts(w.now, pipeline.Hold{})).Stages[processing.StageMetadata]
	if got.Pending != 2 || len(got.Sources) != 1 || got.Sources["reprocess"] != 1 {
		t.Errorf("metadata = %+v", got)
	}
}

func items(t *testing.T, w *world, stage processing.StageID, state processing.ItemState, limit int, cur *processing.Cursor) processing.ItemsPage {
	t.Helper()
	rows := view(w, monitor.Items(stage, state, limit, cur, w.now))
	return processing.PageOf(rows, limit)
}

func TestItemsOfAnUnknownStageOrStateAreRefused(t *testing.T) {
	w := newWorld(t)
	for _, c := range []struct {
		stage processing.StageID
		state processing.ItemState
	}{{"nope", processing.ItemsFailed}, {processing.StageMetadata, "done"}} {
		_, err := catalogtest.Read(t, w.d, monitor.Items(c.stage, c.state, 10, nil, w.now))
		if !errors.Is(err, processing.ErrUnknownStage) {
			t.Errorf("%v: %v", c, err)
		}
	}
}

func TestItemsEveryStageListsEmptyOnAnEmptyCatalog(t *testing.T) {
	w := newWorld(t)
	for _, spec := range processing.Stages {
		for _, st := range []processing.ItemState{processing.ItemsFailed, processing.ItemsQueued} {
			if p := items(t, w, spec.ID, st, 50, nil); len(p.Items) != 0 || p.NextCursor != "" {
				t.Errorf("%s %s: %+v", spec.ID, st, p)
			}
		}
	}
}

func TestAssetStageItemsCarryReasonAttemptsAndOrder(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.asset(w.alice, "a.jpg"), w.asset(w.alice, "b.jpg"), w.asset(w.alice, "c.jpg")
	w.request(a, id.ID{}, pipeline.Analyze)
	w.tick(time.Second)
	w.request(b, id.ID{}, pipeline.Analyze)
	w.tick(time.Second)
	w.request(c, id.ID{}, pipeline.Analyze)
	w.backOff(c, pipeline.Analyze)
	w.tick(time.Second)
	w.failTerminal(a, pipeline.Analyze)
	w.tick(time.Second)
	w.failTerminal(b, pipeline.Analyze)

	failed := items(t, w, processing.StageMetadata, processing.ItemsFailed, 50, nil)
	// Newest first.
	if len(failed.Items) != 2 || failed.Items[0].Label != "b.jpg" || failed.Items[1].Label != "a.jpg" {
		t.Fatalf("failed = %+v", failed.Items)
	}
	f0 := failed.Items[0]
	if f0.AssetID == nil || *f0.AssetID != b.Asset.String() || f0.SubjectID != b.Asset.String() || f0.ReasonCode == nil || *f0.ReasonCode != processing.ReasonUnsupportedMedia {
		t.Errorf("failed item = %+v", f0)
	}
	queued := items(t, w, processing.StageMetadata, processing.ItemsQueued, 50, nil)
	if len(queued.Items) != 1 || queued.Items[0].Label != "c.jpg" || queued.Items[0].ReasonCode != nil || queued.Items[0].Attempts == nil || *queued.Items[0].Attempts != 1 {
		t.Errorf("queued = %+v", queued.Items)
	}
	// Another asset stage lists none of these.
	if p := items(t, w, processing.StageThumbnails, processing.ItemsFailed, 50, nil); len(p.Items) != 0 {
		t.Errorf("thumbnails = %+v", p)
	}
}

func TestItemsPageThroughACursorInBothDirections(t *testing.T) {
	w := newWorld(t)
	var ins []assetstoretest.Inserted
	for i := 0; i < 5; i++ {
		in := w.asset(w.alice, fmt.Sprintf("f%d.jpg", i))
		w.request(in, id.ID{}, pipeline.Analyze)
		w.tick(time.Second)
		ins = append(ins, in)
	}
	for i := 0; i < 5; i++ {
		w.failTerminal(ins[i], pipeline.Analyze)
	}
	walk := func(state processing.ItemState) []string {
		var got []string
		var cur *processing.Cursor
		for pages := 0; pages < 10; pages++ {
			p := items(t, w, processing.StageMetadata, state, 2, cur)
			for _, it := range p.Items {
				got = append(got, it.Label)
			}
			if p.NextCursor == "" {
				return got
			}
			c, ok := processing.ParseCursor(p.NextCursor)
			if !ok {
				t.Fatalf("cursor %q", p.NextCursor)
			}
			cur = &c
		}
		t.Fatal("never ended")
		return nil
	}
	if got := walk(processing.ItemsFailed); !slices.Equal(got, []string{"f4.jpg", "f3.jpg", "f2.jpg", "f1.jpg", "f0.jpg"}) {
		t.Errorf("failed walk = %v", got)
	}
	// Re-request them all: they queue, oldest first.
	for i := 0; i < 5; i++ {
		w.tick(time.Second)
		w.request(ins[i], id.ID{}, pipeline.Analyze)
	}
	if got := walk(processing.ItemsQueued); !slices.Equal(got, []string{"f0.jpg", "f1.jpg", "f2.jpg", "f3.jpg", "f4.jpg"}) {
		t.Errorf("queued walk = %v", got)
	}
}

func TestCatalogStageItems(t *testing.T) {
	w := newWorld(t)
	t0 := w.now
	// import: a failure outside the window is not listed; a terminal error that is not a code stays private.
	w.at(t0.Add(-8 * 24 * time.Hour))
	w.ingest(processing.ReasonRetriesExhausted)
	w.at(t0)
	w.ingest("something private")
	w.tick(time.Second)
	w.ingest("")
	w.tick(time.Second)
	w.receipt(receipt.KindBackup, "bk")
	w.tick(time.Second)
	w.eventRequest(w.alice, 3)
	w.eventFail(w.alice, 3, "bad")
	w.eventRequest(w.bob, 3)
	w.tick(time.Second)
	a1 := w.asset(w.alice, "a.jpg")
	w.placeFail(w.alice, "bad")
	w.asset(w.bob, "b.jpg")
	w.resolutionRequest(2)
	w.resolutionFail(2, "bad")
	w.ocrPending(a1)

	subjects := func(p processing.ItemsPage) []string {
		var out []string
		for _, it := range p.Items {
			out = append(out, it.Label)
		}
		return out
	}
	failed := items(t, w, processing.StageImport, processing.ItemsFailed, 50, nil)
	if len(failed.Items) != 1 || *failed.Items[0].ReasonCode != processing.ReasonProcessingFailed || failed.Items[0].AssetID != nil || failed.Items[0].Attempts != nil {
		t.Errorf("import failed = %+v", failed.Items)
	}
	if q := items(t, w, processing.StageImport, processing.ItemsQueued, 50, nil); len(q.Items) != 1 || q.Items[0].ReasonCode != nil {
		t.Errorf("import queued = %+v", q.Items)
	}
	if got := subjects(items(t, w, processing.StageBackup, processing.ItemsQueued, 50, nil)); !slices.Equal(got, []string{"bk"}) {
		t.Errorf("backup queued = %v", got)
	}
	// events are labelled by user name.
	if got := subjects(items(t, w, processing.StageEvents, processing.ItemsFailed, 50, nil)); !slices.Equal(got, []string{"alice"}) {
		t.Errorf("events failed = %v", got)
	}
	if got := subjects(items(t, w, processing.StageEvents, processing.ItemsQueued, 50, nil)); !slices.Equal(got, []string{"bob"}) {
		t.Errorf("events queued = %v", got)
	}
	// places: the projection row by Repository name, the resolution row by its own name.
	q := items(t, w, processing.StagePlaces, processing.ItemsQueued, 50, nil)
	if !slices.Equal(subjects(q), []string{"primary"}) || q.Items[0].SubjectID != w.repo.String()+":"+fmt.Sprint(int64(w.bob)) {
		t.Errorf("places queued = %+v", q.Items)
	}
	f := items(t, w, processing.StagePlaces, processing.ItemsFailed, 50, nil)
	if len(f.Items) != 2 || f.Items[0].SubjectID != "resolution" && f.Items[1].SubjectID != "resolution" {
		t.Errorf("places failed = %+v", f.Items)
	}
	if got := subjects(items(t, w, processing.StageTextSearch, processing.ItemsQueued, 50, nil)); !slices.Equal(got, []string{"all"}) {
		t.Errorf("text_search queued = %v", got)
	}
	w.ocrFail("bad")
	if got := items(t, w, processing.StageTextSearch, processing.ItemsFailed, 50, nil); len(got.Items) != 1 || got.Items[0].SubjectID != "all" || *got.Items[0].ReasonCode != processing.ReasonProcessingFailed {
		t.Errorf("text_search failed = %+v", got.Items)
	}
}

func TestScanItemsComeFromTheRepositoryView(t *testing.T) {
	w := newWorld(t)
	w.scanQueued()
	p := items(t, w, processing.StageScan, processing.ItemsQueued, 50, nil)
	if len(p.Items) != 1 || p.Items[0].Label != "primary" || p.Items[0].SubjectID != w.repo.String() {
		t.Errorf("scan queued = %+v", p.Items)
	}
	if p := items(t, w, processing.StageScan, processing.ItemsFailed, 50, nil); len(p.Items) != 0 {
		t.Errorf("scan failed = %+v", p.Items)
	}
	// The scan ends in failure: the Repository is a failed item, with the scan's error as its reason.
	w.tick(time.Second)
	w.scanFailed(processing.ReasonUnsupportedMedia)
	p = items(t, w, processing.StageScan, processing.ItemsFailed, 50, nil)
	if len(p.Items) != 1 || p.Items[0].Label != "primary" || *p.Items[0].ReasonCode != processing.ReasonUnsupportedMedia {
		t.Errorf("scan failed = %+v", p.Items)
	}
	if f := view(w, monitor.Facts(w.now, pipeline.Hold{})).Stages[processing.StageScan]; f.Pending != 0 || f.Failed != 1 {
		t.Errorf("scan facts = %+v", f)
	}
}
