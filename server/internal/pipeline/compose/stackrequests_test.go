package compose_test

import (
	"testing"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
)

func (w *world) items() int64 {
	return w.count(`SELECT COUNT(DISTINCT media_item_id) FROM media_item_assets`)
}
func (w *world) requests() int64 {
	return w.count(`SELECT COUNT(*) FROM pipeline_stack_requests`)
}

// threeWithTheLastOutstanding makes a RAW and its JPEG, which the detection
// merges, and a third Asset, and applies the first two reads while the third is
// outstanding: two applies defer, leaving one request and no stack.
func (w *world) threeWithTheLastOutstanding() (third assetstoretest.Inserted, thirdID compose.Identity) {
	w.t.Helper()
	_, raw := w.asset("IMG_1.cr2", asset.Photo)
	_, jpg := w.asset("IMG_1.jpg", asset.Photo)
	third, thirdID = w.asset("IMG_9.jpg", asset.Photo)
	for _, i := range []compose.Identity{raw, jpg} {
		got := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: i, Extracted: extracted(i, w.now)}}))
		if !got.Stack.Deferred || got.Outcome != pipeline.Applied {
			w.t.Fatalf("the read of %s: %+v, want applied and deferred", i.Asset, got)
		}
	}
	if w.items() != 3 || w.requests() != 1 {
		w.t.Fatalf("after two deferred reads: %d media items (want 3: no stack), %d request rows (want 1 for two requests)", w.items(), w.requests())
	}
	return third, thirdID
}

func (w *world) repair() { must(w, compose.DetectRequestedStacks()) }

// The third Asset's first read ends terminally: nothing applies for it, the
// debt is paid by the repair, once, and cleared (amendment 462 point 7).
func TestADeferredDetectionIsPaidWhenTheLastReadEndsTerminal(t *testing.T) {
	w := newWorld(t)
	_, thirdID := w.threeWithTheLastOutstanding()
	w.repair() // a first read is still outstanding: left as it is
	if w.items() != 3 || w.requests() != 1 {
		t.Fatalf("the repair ran the detection with a read outstanding: %d items, %d requests", w.items(), w.requests())
	}
	out := must(w, stages.FailWrite(pipelinestore.Failed{Identity: thirdID, Previous: 0, Unsupported: true}))
	if out != pipeline.Applied || w.state(assetFor(w, thirdID), pipeline.Analyze) != pipeline.StageTerminal {
		t.Fatalf("setup: the third read did not end terminal (%s)", out)
	}
	w.repair()
	if w.items() != 2 || w.requests() != 0 {
		t.Errorf("after the terminal: %d media items (want 2: the RAW and JPEG merged), %d requests", w.items(), w.requests())
	}
	before := w.digest() + w.text(`SELECT group_concat(media_item_id, '|') FROM media_item_assets`)
	w.repair()
	if w.digest()+w.text(`SELECT group_concat(media_item_id, '|') FROM media_item_assets`) != before || w.requests() != 0 {
		t.Error("a pass with no request wrote something")
	}
}

func assetFor(w *world, i compose.Identity) assetstoretest.Inserted {
	return assetstoretest.Inserted{Asset: i.Asset, Content: i.Fence}
}

func TestADeferredDetectionIsPaidWhenTheLastReadsAssetIsTrashed(t *testing.T) {
	w := newWorld(t)
	third, _ := w.threeWithTheLastOutstanding()
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Trash(tx, third)
		return err
	})
	w.repair()
	if w.items() != 2 || w.requests() != 0 {
		t.Errorf("after the Asset was trashed: %d media items, %d requests", w.items(), w.requests())
	}
}

// A request of a Repository that is gone is cleared, and detects nothing.
func TestARequestOfADeletedRepositoryIsCleared(t *testing.T) {
	w := newWorld(t)
	gone := id.Nth(7777)
	w.run(func(tx db.Tx) error { return pipelinestore.RequestStackDetection(tx, gone) })
	if w.requests() != 1 {
		t.Fatal("setup")
	}
	w.repair()
	if w.requests() != 0 {
		t.Error("the request of a Repository that is gone stayed")
	}
}

// The apply that finds no first read outstanding detects and clears the
// request an earlier one left.
func TestTheApplyThatDetectsClearsTheRequest(t *testing.T) {
	w := newWorld(t)
	_, raw := w.asset("IMG_1.cr2", asset.Photo)
	_, jpg := w.asset("IMG_1.jpg", asset.Photo)
	must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: raw, Extracted: extracted(raw, w.now)}}))
	if w.requests() != 1 {
		t.Fatalf("%d requests after a deferral", w.requests())
	}
	last := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: jpg, Extracted: extracted(jpg, w.now)}}))
	if last.Stack.Deferred || w.requests() != 0 || w.items() != 1 {
		t.Errorf("last %+v, %d requests, %d items", last.Stack, w.requests(), w.items())
	}
}

// K4: acknowledged without metadata (amendment 462 point 8).
func TestAnalyzeOfAChangedSourceAcknowledgesWithoutMetadataOrStack(t *testing.T) {
	w := newWorld(t)
	in, id := w.asset("a.jpg", asset.Photo)
	_, other := w.asset("b.jpg", asset.Photo)
	out := must(w, compose.AnalyzeSourceChanged(id))
	if out != pipeline.Applied || w.state(in, pipeline.Analyze) != pipeline.StageApplied {
		t.Fatalf("outcome %s, stage %s", out, w.state(in, pipeline.Analyze))
	}
	if n := w.count(`SELECT COUNT(*) FROM assets WHERE asset_id = ?1 AND taken_time IS NOT NULL`, in.Asset.String()); n != 0 {
		t.Error("metadata was written for a changed source")
	}
	if w.requests() != 0 {
		t.Error("a stack request was written without the stack apply")
	}
	// a result of another generation is stale and acknowledges nothing
	old := other
	old.Version = "asset-v0"
	if got := must(w, compose.AnalyzeSourceChanged(old)); got != pipeline.Stale {
		t.Errorf("another generation: %s", got)
	}
}

func (w *world) relation(a id.ID) asset.Relation {
	w.t.Helper()
	return asset.Relation(w.text(`SELECT relation FROM media_item_assets WHERE asset_id = ?1`, a.String()))
}

// A deferring commit still reconciles every component relation of the
// Repository, also that of the Asset whose first read is outstanding, and
// merges nothing (amendment 549; the judge's processing-undecodable-files:
// empty.jpg's read retries while garbage.jpg's applies).
func TestADeferringCommitReconcilesTheRelationsAndMergesNothing(t *testing.T) {
	for _, failedOnce := range []bool{false, true} {
		w := newWorld(t)
		empty, emptyID := w.asset("empty.jpg", asset.Photo)
		w.run(func(tx db.Tx) error { return assetstore.MediaItems{}.SetRelation(tx, empty.Asset, asset.RelOriginal) })
		if failedOnce {
			out := must(w, stages.FailWrite(pipelinestore.Failed{Identity: emptyID, Previous: 0}))
			if out != pipeline.Applied || w.state(empty, pipeline.Analyze) != pipeline.StageBackingOff {
				t.Fatalf("setup: the failure gave %s, stage %s", out, w.state(empty, pipeline.Analyze))
			}
		}
		_, raw := w.asset("IMG_1.cr2", asset.Photo)
		_, jpg := w.asset("IMG_1.jpg", asset.Photo)
		if w.relation(empty.Asset) != asset.RelOriginal || w.items() != 3 {
			t.Fatalf("setup: relation %s, %d items", w.relation(empty.Asset), w.items())
		}
		for _, i := range []compose.Identity{raw, jpg} {
			got := must(w, compose.Analyze(compose.Analysis{Metadata: compose.Metadata{Identity: i, Extracted: extracted(i, w.now)}}))
			if !got.Stack.Deferred || got.Outcome != pipeline.Applied || got.Stack.Created != 0 {
				t.Errorf("failed once %v: the read of %s: %+v, want applied and deferred", failedOnce, i.Asset, got)
			}
			if r := w.relation(empty.Asset); r != asset.RelJPEGOriginal {
				t.Errorf("failed once %v: after the read of %s the outstanding Asset's relation is %s, want jpeg_original", failedOnce, i.Asset, r)
			}
			if w.items() != 3 || w.requests() != 1 {
				t.Errorf("failed once %v: %d media items (want 3: nothing merged), %d requests (want 1)", failedOnce, w.items(), w.requests())
			}
		}
	}
}
