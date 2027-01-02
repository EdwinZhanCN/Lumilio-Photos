package ops_test

import (
	"errors"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/processing"
	"lumilio.dev/server/internal/processing/ops"
	"lumilio.dev/server/internal/work/states"
)

// fakeCatalog records what the operations asked and answers from its fields.
type fakeCatalog struct {
	facts      processing.Facts
	done       map[pipeline.Stage]int64
	items      []processing.Item
	retry      processing.RetryResult
	err        error
	factsCalls int
	doneCalls  int
	of         []owner.UserID
	itemCalls  []itemCall
	retryCalls []processing.StageID
	holds      []pipeline.Hold
}

type itemCall struct {
	id     processing.StageID
	state  processing.ItemState
	limit  int
	cursor *processing.Cursor
	now    time.Time
}

func (f *fakeCatalog) Facts(_ *catalog.Reader, _ wait.Deadline, now time.Time) (processing.Facts, error) {
	f.factsCalls++
	out := f.facts
	out.Now = now
	out.Stages = map[processing.StageID]processing.StageFacts{}
	for k, v := range f.facts.Stages {
		out.Stages[k] = v
	}
	return out, f.err
}

func (f *fakeCatalog) Of(_ *catalog.Reader, _ wait.Deadline, user owner.UserID) (processing.MediaFacts, error) {
	f.of = append(f.of, user)
	return f.facts.Media, f.err
}

func (f *fakeCatalog) AwaitingNode(_ *catalog.Reader, _ wait.Deadline, hold pipeline.Hold, _ owner.UserID) (int64, error) {
	f.holds = append(f.holds, hold)
	return 3, f.err
}

func (f *fakeCatalog) Done(*catalog.Reader, wait.Deadline) (map[pipeline.Stage]int64, error) {
	f.doneCalls++
	return f.done, f.err
}

func (f *fakeCatalog) Items(_ *catalog.Reader, _ wait.Deadline, id processing.StageID, st processing.ItemState, limit int, c *processing.Cursor, now time.Time) ([]processing.Item, error) {
	f.itemCalls = append(f.itemCalls, itemCall{id, st, limit, c, now})
	return f.items, f.err
}

func (f *fakeCatalog) Retry(_ wait.Deadline, id processing.StageID) (processing.RetryResult, error) {
	f.retryCalls = append(f.retryCalls, id)
	return f.retry, f.err
}

type fakeLedger struct {
	facts states.LedgerFacts
	calls int
}

func (l *fakeLedger) Snapshot() states.LedgerFacts { l.calls++; return l.facts }

type rig struct {
	svc *ops.Service
	rd  *ops.Reads
	cat *fakeCatalog
	// hold is which Assets wait for a Lumi node.
	hold pipeline.Hold
	led  *fakeLedger
	clk  *clock.Fake
	dl   wait.Deadline
}

func newRig() *rig {
	clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	r := &rig{cat: &fakeCatalog{}, led: &fakeLedger{}, clk: clk}
	r.rd = ops.NewReads(ops.ReadsConfig{Catalog: r.cat, Hold: func(*catalog.Reader, wait.Deadline) (pipeline.Hold, error) { return r.hold, nil }, Ledger: r.led.Snapshot, Clock: clk})
	r.svc = ops.New(ops.Config{Catalog: r.cat})
	r.dl = wait.ReadSnapshot.Start(clk)
	return r
}

func stage(t *testing.T, s processing.Summary, id processing.StageID) processing.StageSummary {
	t.Helper()
	for _, st := range s.Stages {
		if st.ID == id {
			return st
		}
	}
	t.Fatalf("no stage %s", id)
	return processing.StageSummary{}
}

func TestSummaryCountsTheAssetsThatWaitForANode(t *testing.T) {
	r := newRig()
	if s, err := r.rd.Summary(nil, r.dl); err != nil || s.Overview.AwaitingNode != 0 || len(r.cat.holds) != 0 {
		t.Errorf("nothing held: %+v, %v, counted %v", s.Overview, err, r.cat.holds)
	}
	r.hold = pipeline.Hold{Photos: true}
	if s, err := r.rd.Summary(nil, r.dl); err != nil || s.Overview.AwaitingNode != 3 || len(r.cat.holds) != 1 || r.cat.holds[0] != r.hold {
		t.Errorf("photos held: %+v, %v, counted %v", s.Overview, err, r.cat.holds)
	}
	// A person's own files that only wait for a node are not being processed.
	r.cat.facts.Media = processing.MediaFacts{InProgress: 5}
	if m, err := r.rd.Of(nil, r.dl, 7); err != nil || m.InProgress != 2 {
		t.Errorf("their own: %+v, %v", m, err)
	}
}

func TestSummaryFoldsTheCatalogFactsAndTheLedger(t *testing.T) {
	r := newRig()
	r.cat.facts = processing.Facts{Stages: map[processing.StageID]processing.StageFacts{processing.StageMetadata: {Pending: 2}}}
	r.cat.done = map[pipeline.Stage]int64{pipeline.Analyze: 7}
	r.led.facts = states.LedgerFacts{Groups: []states.GroupFacts{{Kind: "analyze_asset", Running: 1}}}
	s, err := r.rd.Summary(nil, r.dl)
	if err != nil {
		t.Fatal(err)
	}
	if !s.GeneratedAt.Equal(r.clk.Now()) {
		t.Errorf("generated at %v", s.GeneratedAt)
	}
	m := stage(t, s, processing.StageMetadata)
	if m.Running != 1 || m.Queued != 1 || m.Status != processing.StatusWorking || m.Done == nil || *m.Done != 7 {
		t.Errorf("metadata = %+v", m)
	}
	// A per-file stage with no row has a done count of zero; a catalog stage has none.
	if v := stage(t, s, processing.StageVideo); v.Done == nil || *v.Done != 0 {
		t.Errorf("video done = %v", v.Done)
	}
	if e := stage(t, s, processing.StageEvents); e.Done != nil {
		t.Errorf("events done = %v", e.Done)
	}
}

func TestDoneCountsAreRecomputedOnceAMinute(t *testing.T) {
	r := newRig()
	r.cat.done = map[pipeline.Stage]int64{pipeline.Analyze: 1}
	read := func() int64 {
		s, err := r.rd.Summary(nil, r.dl)
		if err != nil {
			t.Fatal(err)
		}
		return *stage(t, s, processing.StageMetadata).Done
	}
	if read() != 1 || r.cat.doneCalls != 1 {
		t.Fatalf("first read: %d calls", r.cat.doneCalls)
	}
	r.cat.done = map[pipeline.Stage]int64{pipeline.Analyze: 2}
	r.clk.Advance(processing.DoneRefreshInterval - time.Nanosecond)
	if read() != 1 || r.cat.doneCalls != 1 {
		t.Errorf("under a minute: the cached count is shown (calls %d)", r.cat.doneCalls)
	}
	// The catalog facts are read every time.
	if r.cat.factsCalls != 2 {
		t.Errorf("facts calls = %d", r.cat.factsCalls)
	}
	r.clk.Advance(time.Nanosecond)
	if read() != 2 || r.cat.doneCalls != 2 {
		t.Errorf("at a minute: recomputed (calls %d)", r.cat.doneCalls)
	}
}

func TestSummaryFailureIsNotCached(t *testing.T) {
	r := newRig()
	r.cat.err = errors.New("boom")
	if _, err := r.rd.Summary(nil, r.dl); err == nil {
		t.Fatal("a failed read is an error")
	}
	r.cat.err = nil
	r.cat.done = map[pipeline.Stage]int64{pipeline.Analyze: 3}
	s, err := r.rd.Summary(nil, r.dl)
	if err != nil || *stage(t, s, processing.StageMetadata).Done != 3 {
		t.Errorf("after the failure: %v %v", s, err)
	}
}

func TestDeliveriesClampTheErrorSamples(t *testing.T) {
	r := newRig()
	var samples []states.ErrorSample
	for i := 1; i <= 30; i++ {
		samples = append(samples, states.ErrorSample{ID: int64(i), State: states.JobRetryable})
	}
	r.led.facts = states.LedgerFacts{Queues: []states.QueueFacts{{Name: "catalog_macro", Samples: samples}}}
	for _, c := range []struct{ asked, want int }{{-1, 5}, {0, 0}, {3, 3}, {20, 20}, {99, 20}} {
		d := r.rd.Deliveries(c.asked)
		if got := len(d.Queues[0].ErrorSamples); got != c.want {
			t.Errorf("asked %d: %d samples, want %d", c.asked, got, c.want)
		}
	}
}

func TestItemsRefuseAnUnknownStageBeforeReading(t *testing.T) {
	r := newRig()
	if _, err := r.rd.Items(nil, r.dl, "nope", processing.ItemsFailed, 10, ""); !errors.Is(err, processing.ErrUnknownStage) {
		t.Errorf("err = %v", err)
	}
	if len(r.cat.itemCalls) != 0 {
		t.Error("the catalog was read")
	}
}

func TestItemsClampTheLimitReadACursorAndCutThePage(t *testing.T) {
	r := newRig()
	mk := func(n int) []processing.Item {
		var out []processing.Item
		for i := 0; i < n; i++ {
			out = append(out, processing.Item{SubjectID: string(rune('a' + i)), UpdatedAt: time.UnixMicro(int64(100 + i)).UTC()})
		}
		return out
	}
	r.cat.items = mk(3)
	p, err := r.rd.Items(nil, r.dl, processing.StageMetadata, processing.ItemsQueued, 2, "55:x")
	if err != nil {
		t.Fatal(err)
	}
	c := r.cat.itemCalls[0]
	// One row beyond the limit is read, to know whether there is a next page.
	if c.id != processing.StageMetadata || c.state != processing.ItemsQueued || c.limit != 2 || c.cursor == nil || c.cursor.Micros != 55 || c.cursor.Subject != "x" || !c.now.Equal(r.clk.Now()) {
		t.Errorf("call = %+v", c)
	}
	if len(p.Items) != 2 || p.NextCursor != "101:b" {
		t.Errorf("page = %+v", p)
	}
	for _, asked := range []int{0, -3, 51, 500} {
		if _, err := r.rd.Items(nil, r.dl, processing.StageMetadata, processing.ItemsFailed, asked, "garbage"); err != nil {
			t.Fatal(err)
		}
		if c := r.cat.itemCalls[len(r.cat.itemCalls)-1]; c.limit != 50 || c.cursor != nil {
			t.Errorf("asked %d: %+v", asked, c)
		}
	}
	r.cat.err = errors.New("boom")
	if _, err := r.rd.Items(nil, r.dl, processing.StageMetadata, processing.ItemsFailed, 1, ""); err == nil {
		t.Error("a failed read is an error")
	}
}

func TestRetryRefusesBeforeTheWriterAndPassesTheResult(t *testing.T) {
	r := newRig()
	for _, c := range []struct {
		id  processing.StageID
		err error
	}{{"nope", processing.ErrUnknownStage}, {processing.StageImport, processing.ErrNotRetryable}, {processing.StageScan, processing.ErrNotRetryable}, {processing.StageBackup, processing.ErrNotRetryable}} {
		if _, err := r.svc.Retry(r.dl, c.id); !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.id, err)
		}
	}
	if len(r.cat.retryCalls) != 0 {
		t.Errorf("the writer was asked: %v", r.cat.retryCalls)
	}
	r.cat.retry = processing.RetryResult{Accepted: 2, Remaining: 1, ReceiptID: "r"}
	got, err := r.svc.Retry(r.dl, processing.StageMetadata)
	if err != nil || got != r.cat.retry || len(r.cat.retryCalls) != 1 || r.cat.retryCalls[0] != processing.StageMetadata {
		t.Errorf("got %+v, %v, calls %v", got, err, r.cat.retryCalls)
	}
}
