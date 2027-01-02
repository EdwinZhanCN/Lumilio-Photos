package store_test

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/processing"
)

func TestRetryRefusesWhatIsNotRetryableAndWritesNothing(t *testing.T) {
	w := newWorld(t)
	before := w.count(`SELECT COUNT(*) FROM catalog_operation_receipts`)
	for _, c := range []struct {
		stage processing.StageID
		err   error
	}{
		{"nope", processing.ErrUnknownStage}, {processing.StageImport, processing.ErrNotRetryable},
		{processing.StageScan, processing.ErrNotRetryable}, {processing.StageBackup, processing.ErrNotRetryable},
	} {
		if _, err := write(w, monitor.Retry(c.stage)); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.stage, err)
		}
	}
	if after := w.count(`SELECT COUNT(*) FROM catalog_operation_receipts`); after != before {
		t.Errorf("receipts %d -> %d", before, after)
	}
}

func TestRetryWithNothingFailedRequestsNothing(t *testing.T) {
	w := newWorld(t)
	a := w.asset(w.alice, "a.jpg")
	w.request(a, id.ID{}, pipeline.Analyze)
	for _, spec := range processing.Stages {
		if !spec.Retryable {
			continue
		}
		got, err := write(w, monitor.Retry(spec.ID))
		if err != nil || got != (processing.RetryResult{}) {
			t.Errorf("%s: %+v, %v", spec.ID, got, err)
		}
	}
	if n := w.count(`SELECT COUNT(*) FROM catalog_operation_receipts`); n != 0 {
		t.Errorf("%d receipts", n)
	}
	if n := w.count(`SELECT desired_version FROM asset_pipeline_state`); n != 1 {
		t.Errorf("desired = %d: a pending stage must not be requested again", n)
	}
}

func TestRetryAssetStageRequestsFailedAssetsUnderOneReceipt(t *testing.T) {
	w := newWorld(t)
	a, b, c := w.asset(w.alice, "a.jpg"), w.asset(w.bob, "b.jpg"), w.asset(w.alice, "c.jpg")
	w.request(a, id.ID{}, pipeline.Analyze, pipeline.Derivatives)
	w.request(b, id.ID{}, pipeline.Analyze)
	w.request(c, id.ID{}, pipeline.Analyze)
	w.failTerminal(a, pipeline.Analyze)
	w.failTerminal(b, pipeline.Analyze)
	w.failTerminal(a, pipeline.Derivatives)
	w.apply(c, pipeline.Analyze)
	w.trash(b)

	got := must(w, monitor.Retry(processing.StageMetadata))
	// b is trashed, so only a is requested; thumbnails and the done stage are not touched.
	if got.Accepted != 1 || got.Remaining != 0 || got.ReceiptID == "" {
		t.Fatalf("result = %+v", got)
	}
	rid, err := id.Parse(got.ReceiptID)
	if err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT COUNT(*) FROM catalog_operation_receipts WHERE receipt_id = ?1 AND kind = 'retry' AND subject_id = 'stage:metadata' AND state = 'pending' AND desired_version = 1`, rid.String()); n != 1 {
		t.Errorf("retry receipt rows = %d", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM asset_pipeline_receipt_stages WHERE receipt_id = ?1 AND asset_id = ?2 AND stage = 'analyze'`, rid.String(), a.Asset.String()); n != 1 {
		t.Errorf("stage bound to the receipt = %d", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM asset_pipeline_state WHERE terminal_error IS NOT NULL`); n != 2 {
		t.Errorf("terminal rows = %d, want b's analyze and a's derivatives", n)
	}
	if n := w.count(`SELECT desired_version FROM asset_pipeline_state WHERE asset_id = ?1 AND stage = 'analyze'`, a.Asset.String()); n != 2 {
		t.Errorf("desired generation = %d, want 2", n)
	}
	if n := w.count(`SELECT priority FROM asset_pipeline_state WHERE asset_id = ?1 AND stage = 'analyze'`, a.Asset.String()); n != int64(pipeline.Interactive) {
		t.Errorf("priority = %d, want interactive", n)
	}
	// The retried stage is pending again and visible as a source of the card.
	f := view(w, monitor.Facts(w.now, pipeline.Hold{})).Stages[processing.StageMetadata]
	if f.Pending != 1 || f.Failed != 0 || f.Sources["retry"] != 1 {
		t.Errorf("metadata facts = %+v", f)
	}
}

func TestRetryAssetStageIsBoundedAndSaysWhatRemains(t *testing.T) {
	w := newWorld(t)
	const total = processing.MaxRetryBatch + 3
	for i := 0; i < total; i++ {
		in := w.asset(w.alice, fmt.Sprintf("f%d.jpg", i))
		w.request(in, id.ID{}, pipeline.Analyze)
		w.failTerminal(in, pipeline.Analyze)
		w.tick(time.Millisecond)
	}
	got := must(w, monitor.Retry(processing.StageMetadata))
	if got.Accepted != processing.MaxRetryBatch || got.Remaining != 3 {
		t.Errorf("result = %+v", got)
	}
	// The oldest failures go first.
	if n := w.count(`SELECT COUNT(*) FROM asset_pipeline_state s JOIN assets a ON a.asset_id = s.asset_id WHERE s.terminal_error IS NOT NULL AND a.original_filename IN ('f500.jpg', 'f501.jpg', 'f502.jpg')`); n != 3 {
		t.Errorf("the three newest failures remain: %d", n)
	}
}

func TestRetryEventsPlacesAndTextSearchClearTheirTerminalErrors(t *testing.T) {
	w := newWorld(t)
	w.eventRequest(w.alice, 3)
	w.eventFail(w.alice, 3, "bad")
	w.eventRequest(w.bob, 3)
	a, _ := w.asset(w.alice, "a.jpg"), w.asset(w.bob, "b.jpg")
	w.placeFail(w.alice, "bad")
	w.resolutionRequest(2)
	w.resolutionFail(2, "bad")
	w.ocrPending(a)
	w.ocrFail("bad")

	if got := must(w, monitor.Retry(processing.StageEvents)); got != (processing.RetryResult{Accepted: 1}) {
		t.Errorf("events = %+v", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM event_projection_pipeline_state WHERE terminal_error IS NOT NULL`); n != 0 {
		t.Errorf("event failures left = %d", n)
	}
	// The row is requested again at its own revision: still behind, so the scheduler derives it.
	if n := w.count(`SELECT COUNT(*) FROM event_projection_pipeline_state WHERE source_revision > applied_revision`); n != 2 {
		t.Errorf("event rows pending = %d", n)
	}
	// One location row and the resolution row.
	if got := must(w, monitor.Retry(processing.StagePlaces)); got != (processing.RetryResult{Accepted: 2}) {
		t.Errorf("places = %+v", got)
	}
	if n := w.count(`SELECT (SELECT COUNT(*) FROM location_projection_state WHERE terminal_error IS NOT NULL) + (SELECT COUNT(*) FROM location_resolution_pipeline_state WHERE terminal_error IS NOT NULL)`); n != 0 {
		t.Errorf("place failures left = %d", n)
	}
	if got := must(w, monitor.Retry(processing.StageTextSearch)); got != (processing.RetryResult{Accepted: 1}) {
		t.Errorf("text_search = %+v", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM ocr_projection_pipeline_state WHERE terminal_error IS NOT NULL`); n != 0 {
		t.Errorf("ocr failures left = %d", n)
	}
	// A second retry has nothing left.
	for _, s := range []processing.StageID{processing.StageEvents, processing.StagePlaces, processing.StageTextSearch} {
		if got := must(w, monitor.Retry(s)); got != (processing.RetryResult{}) {
			t.Errorf("%s again = %+v", s, got)
		}
	}
}

func TestRetryEventsIsBoundedAndTakesTheLowestOwnersFirst(t *testing.T) {
	w := newWorld(t)
	const total = processing.MaxRetryBatch + 1
	users := make([]owner.UserID, total)
	for i := range users {
		users[i] = w.user(fmt.Sprintf("u%d", i))
	}
	last := users[0]
	for _, u := range users {
		if u > last {
			last = u
		}
	}
	for _, u := range users {
		w.eventRequest(u, 3)
		w.eventFail(u, 3, "bad")
	}
	got := must(w, monitor.Retry(processing.StageEvents))
	if got != (processing.RetryResult{Accepted: processing.MaxRetryBatch, Remaining: 0}) {
		t.Fatalf("result = %+v", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM catalog_operation_receipts WHERE kind = 'retry'`); n != 0 {
		t.Errorf("%d receipts", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM event_projection_pipeline_state WHERE terminal_error IS NULL`); n != processing.MaxRetryBatch {
		t.Errorf("pending rows = %d", n)
	}
	if n := w.count(`SELECT COUNT(*) FROM event_projection_pipeline_state WHERE terminal_error IS NOT NULL AND owner_id = ?1`, int64(last)); n != 1 {
		t.Errorf("the highest owner is not still failed")
	}
	if got := must(w, monitor.Retry(processing.StageEvents)); got != (processing.RetryResult{Accepted: 1}) {
		t.Errorf("second retry = %+v", got)
	}
}
