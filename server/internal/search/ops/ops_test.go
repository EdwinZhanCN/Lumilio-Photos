package ops

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/browse"
	browsestore "lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/place"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/search/compose"
	searchstore "lumilio.dev/server/internal/search/store"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/work"
)

var day = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// fakeCatalog answers from what a test set and records the methods called.
type fakeCatalog struct {
	fused     compose.Fused
	batch     searchstore.OutboxPage
	batchErr  error
	docs      map[id.ID]search.OCRSource
	commit    searchstore.CommitResult
	planned   compose.Planned
	decision  search.PageDecision
	sources   []search.OCRSource
	rebuilt   []search.OutboxEntry
	requested []search.ReindexRequest
	calls     []string
	// The search reads: the Event's and the place's sets, the Assets the
	// post-filter admits (nil admits every one), the pages it was asked
	// about, and the queries the fused, visual and list reads were given.
	events, placed []id.ID
	region         []id.ID
	admit          map[id.ID]bool
	admitted       [][]id.ID
	text           *compose.TextQuery
	visual         *compose.VisualQuery
	list           *compose.ListQuery
	// The vector-index loop: the row it reads, the training it gets, and the
	// trainings it hands the policy step.
	vectorRow  search.VectorRow
	training   search.Training
	trainErr   error
	maintained []search.Training
}

func (f *fakeCatalog) OCRBatch(wait.Deadline, int) (searchstore.OutboxPage, error) {
	f.calls = append(f.calls, "OCRBatch")
	return f.batch, f.batchErr
}

func (f *fakeCatalog) OCRDocuments(_ wait.Deadline, assets []id.ID) (map[id.ID]search.OCRSource, error) {
	f.calls = append(f.calls, "OCRDocuments")
	out := map[id.ID]search.OCRSource{}
	for _, a := range assets {
		if d, ok := f.docs[a]; ok {
			out[a] = d
		}
	}
	return out, nil
}

func (f *fakeCatalog) OCRCommit(wait.Deadline, search.PassClaim, []search.OutboxEntry) (searchstore.CommitResult, error) {
	f.calls = append(f.calls, "OCRCommit")
	return f.commit, nil
}

func (f *fakeCatalog) PlanPage(wait.Deadline, id.ID, uint64, search.ML) (compose.Planned, error) {
	f.calls = append(f.calls, "PlanPage")
	return f.planned, nil
}

func (f *fakeCatalog) ReindexPage(wait.Deadline, compose.Page) (search.PageDecision, error) {
	f.calls = append(f.calls, "ReindexPage")
	return f.decision, nil
}

func (f *fakeCatalog) DocumentsAfter(_ wait.Deadline, after id.ID, batch int) ([]search.OCRSource, error) {
	f.calls = append(f.calls, "DocumentsAfter")
	var out []search.OCRSource
	for _, s := range f.sources {
		if s.Asset.String() > after.String() && len(out) < batch {
			out = append(out, s)
		}
	}
	return out, nil
}

func (f *fakeCatalog) Rebuilt(_ wait.Deadline, read []search.OutboxEntry) (int, error) {
	f.calls = append(f.calls, "Rebuilt")
	f.rebuilt = read
	return len(read), nil
}

func (f *fakeCatalog) Reconcile(wait.Deadline) (search.Reconcile, error) {
	f.calls = append(f.calls, "Reconcile")
	return search.Reconcile{}, nil
}

func (f *fakeCatalog) VectorRow(wait.Deadline) (search.VectorRow, error) {
	f.calls = append(f.calls, "VectorRow")
	return f.vectorRow, nil
}

func (f *fakeCatalog) TrainVectors(wait.Deadline, int) (search.Training, error) {
	f.calls = append(f.calls, "TrainVectors")
	return f.training, f.trainErr
}

func (f *fakeCatalog) MaintainVectors(_ wait.Deadline, t search.Training) (search.Maintenance, error) {
	f.calls = append(f.calls, "MaintainVectors")
	f.maintained = append(f.maintained, t)
	return search.Maintenance{}, nil
}

func (f *fakeCatalog) Request(_ wait.Deadline, req search.ReindexRequest) (id.ID, error) {
	f.calls = append(f.calls, "Request")
	f.requested = append(f.requested, req)
	return id.Nth(77), nil
}

func (f *fakeCatalog) DefaultSpace(*catalog.Reader, wait.Deadline) (*search.Space, error) {
	return nil, nil
}

func (f *fakeCatalog) QueryAsset(*catalog.Reader, wait.Deadline, id.ID) (owner.UserID, error) {
	return 0, nil
}

func (f *fakeCatalog) RegionAssets(*catalog.Reader, wait.Deadline, owner.Scope, string) ([]id.ID, error) {
	return f.region, nil
}

func (f *fakeCatalog) EventAssets(*catalog.Reader, wait.Deadline, owner.Scope, string) ([]id.ID, error) {
	return f.events, nil
}

func (f *fakeCatalog) PlaceAssets(*catalog.Reader, wait.Deadline, owner.Scope, *string, place.Key) ([]id.ID, error) {
	return f.placed, nil
}

func (f *fakeCatalog) Admitted(_ *catalog.Reader, _ wait.Deadline, _ compose.Filter, assets []id.ID) (map[id.ID]bool, error) {
	f.admitted = append(f.admitted, slices.Clone(assets))
	out := map[id.ID]bool{}
	for _, a := range assets {
		if f.admit == nil || f.admit[a] {
			out[a] = true
		}
	}
	return out, nil
}

func (f *fakeCatalog) Items(*catalog.Reader, wait.Deadline, owner.Scope, browse.Params, []id.ID) (browsestore.ItemsPage, error) {
	return browsestore.ItemsPage{}, nil
}

func (f *fakeCatalog) Text(_ *catalog.Reader, _ wait.Deadline, q compose.TextQuery) (compose.Fused, error) {
	f.text = &q
	return f.fused, nil
}

func (f *fakeCatalog) Visual(_ *catalog.Reader, _ wait.Deadline, q compose.VisualQuery) ([]compose.Ref, error) {
	f.visual = &q
	return nil, nil
}

func (f *fakeCatalog) List(_ *catalog.Reader, _ wait.Deadline, q compose.ListQuery) (browsestore.ItemsPage, error) {
	f.list = &q
	return browsestore.ItemsPage{}, nil
}

type fakeSettings struct {
	ml    settings.ML
	reads int
}

func (s *fakeSettings) ML(*catalog.Reader, wait.Deadline) (settings.ML, error) {
	s.reads++
	return s.ml, nil
}

func dl() wait.Deadline { return wait.DeliveryProjection.Start(clock.NewFake(day)) }

func service(t *testing.T, f *fakeCatalog, st *fakeSettings, restored bool) *Service {
	t.Helper()
	if st == nil {
		st = &fakeSettings{}
	}
	return New(Config{
		Catalog: f, Settings: st, IndexPath: filepath.Join(t.TempDir(), "indexes", "bleve", IndexDirectory),
		PostRestore: restored, Clock: clock.NewFake(day),
	})
}

func source(n uint64, rev int64, text ...string) search.OCRSource {
	return search.OCRSource{Asset: id.Nth(n), Owner: 2, AssetType: "PHOTO", LifecycleState: "active", Revision: rev, TextItems: text}
}

func ocrDelivery(key string) work.Delivery {
	return work.Delivery{Kind: search.Kind, Group: search.GroupOCR, Key: key, Attempt: 1}
}

// The OCR delivery, cell by cell: a bad key is cancelled; a page with rows
// beyond it continues; the last page is done when its commit applied and
// stale otherwise; a closed index refuses the batch before the commit.
func TestOCRDeliveryOutcomes(t *testing.T) {
	key := search.OCRKey{Source: 3, Version: 1}.String()
	entry := []search.OutboxEntry{{Asset: id.Nth(1), Revision: 1}}
	cases := []struct {
		name   string
		key    string
		batch  searchstore.OutboxPage
		commit search.CommitOutcome
		closed bool
		want   work.Outcome
		calls  []string
	}{
		{"bad key", "all:0:1", searchstore.OutboxPage{}, search.CommitApplied, false, work.Outcome{}, nil},
		{"more", key, searchstore.OutboxPage{Entries: entry, More: true}, search.CommitApplied, false, work.More(0), []string{"OCRBatch", "OCRDocuments", "OCRCommit"}},
		{"last applied", key, searchstore.OutboxPage{Entries: entry}, search.CommitApplied, false, work.Done(), []string{"OCRBatch", "OCRDocuments", "OCRCommit"}},
		{"last stale", key, searchstore.OutboxPage{Entries: entry}, search.CommitStale, false, work.Stale(), []string{"OCRBatch", "OCRDocuments", "OCRCommit"}},
		{"closed index", key, searchstore.OutboxPage{Entries: entry}, search.CommitApplied, true, work.Retry(ErrClosed), []string{"OCRBatch", "OCRDocuments"}},
	}
	for _, c := range cases {
		f := &fakeCatalog{batch: c.batch, commit: searchstore.CommitResult{Outcome: c.commit},
			docs: map[id.ID]search.OCRSource{id.Nth(1): source(1, 1, "harbour sunset")}}
		s := service(t, f, nil, false)
		if !c.closed {
			if err := s.OpenStores(dl()); err != nil {
				t.Fatalf("%s: open: %v", c.name, err)
			}
			f.calls = nil
		}
		got := s.OCR(dl(), ocrDelivery(c.key))
		if c.name == "bad key" {
			if got == work.Done() || got == work.Stale() || len(f.calls) != 0 {
				t.Errorf("%s: outcome %+v, calls %v", c.name, got, f.calls)
			}
			_ = s.CloseStores(dl())
			continue
		}
		if got != c.want {
			t.Errorf("%s: outcome %+v, want %+v", c.name, got, c.want)
		}
		if !slices.Equal(f.calls, c.calls) {
			t.Errorf("%s: calls %v, want %v", c.name, f.calls, c.calls)
		}
		_ = s.CloseStores(dl())
	}
}

// The batch's documents reach the index before the commit; an Asset without a
// document is removed from it.
func TestOCRDeliveryWritesTheIndex(t *testing.T) {
	f := &fakeCatalog{
		batch:  searchstore.OutboxPage{Entries: []search.OutboxEntry{{Asset: id.Nth(1), Revision: 1}, {Asset: id.Nth(2), Revision: 1}}},
		commit: searchstore.CommitResult{Outcome: search.CommitApplied},
		docs:   map[id.ID]search.OCRSource{id.Nth(1): source(1, 1, "harbour sunset"), id.Nth(2): source(2, 1, "harbour lights")},
	}
	s := service(t, f, nil, false)
	if err := s.OpenStores(dl()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.CloseStores(dl()) }()
	if out := s.OCR(dl(), ocrDelivery(search.OCRKey{Source: 1, Version: 1}.String())); out != work.Done() {
		t.Fatalf("outcome %+v", out)
	}
	if got := matched(t, s, "harbour"); !slices.Equal(got, []id.ID{id.Nth(1), id.Nth(2)}) {
		t.Errorf("harbour matched %v", got)
	}
	// Asset 2's document is gone: the next batch removes it.
	delete(f.docs, id.Nth(2))
	f.batch = searchstore.OutboxPage{Entries: []search.OutboxEntry{{Asset: id.Nth(2), Revision: 2}}}
	if out := s.OCR(dl(), ocrDelivery(search.OCRKey{Source: 2, Version: 1}.String())); out != work.Done() {
		t.Fatalf("outcome %+v", out)
	}
	if got := matched(t, s, "harbour"); !slices.Equal(got, []id.ID{id.Nth(1)}) {
		t.Errorf("harbour matched %v after the removal", got)
	}
}

func matched(t *testing.T, s *Service, q string) []id.ID {
	t.Helper()
	cands, err := s.cfg.Index.Matches(q, Filters{}, 100, nil)
	if err != nil {
		t.Fatalf("matches %q: %v", q, err)
	}
	var out []id.ID
	for _, c := range cands {
		out = append(out, c.Asset)
	}
	slices.SortFunc(out, func(a, b id.ID) int {
		switch {
		case a.String() < b.String():
			return -1
		case a.String() > b.String():
			return 1
		}
		return 0
	})
	return out
}

// The reindex delivery, cell by cell.
func TestReindexDeliveryOutcomes(t *testing.T) {
	key := search.ReindexKey{Receipt: id.Nth(9), Revision: 1}.String()
	applied := search.PageDecision{Outcome: search.CommitApplied}
	cases := []struct {
		name     string
		planned  compose.Planned
		decision search.PageDecision
		want     work.Outcome
		calls    []string
	}{
		{"moved on", compose.Planned{}, applied, work.Stale(), []string{"PlanPage"}},
		{"stale commit", compose.Planned{OK: true}, search.PageDecision{Outcome: search.CommitStale}, work.Stale(), []string{"PlanPage", "ReindexPage"}},
		{"more pages", compose.Planned{OK: true, Page: compose.Page{More: true}}, applied, work.More(0), []string{"PlanPage", "ReindexPage"}},
		{"last page", compose.Planned{OK: true}, applied, work.Done(), []string{"PlanPage", "ReindexPage"}},
	}
	for _, c := range cases {
		f := &fakeCatalog{planned: c.planned, decision: c.decision}
		s := service(t, f, nil, false)
		got := s.Reindex(dl(), work.Delivery{Kind: search.Kind, Group: search.GroupReindex, Key: key, Attempt: 1})
		if got != c.want || !slices.Equal(f.calls, c.calls) {
			t.Errorf("%s: outcome %+v calls %v, want %+v %v", c.name, got, f.calls, c.want, c.calls)
		}
	}
	f := &fakeCatalog{}
	s := service(t, f, nil, false)
	got := s.Reindex(dl(), work.Delivery{Kind: search.Kind, Group: search.GroupReindex, Key: "nonsense", Attempt: 1})
	if got == work.Done() || got == work.Stale() || len(f.calls) != 0 {
		t.Errorf("bad key: outcome %+v calls %v", got, f.calls)
	}
}

// The rebuild request's refusals come in the old order: the Repository's
// text, then a semantic reset of one Repository before the configuration is
// read; a request whose every task is off writes nothing.
func TestRebuildRefusalOrder(t *testing.T) {
	f := &fakeCatalog{}
	st := &fakeSettings{ml: settings.ML{OCREnabled: true}}
	s := service(t, f, st, false)
	if _, err := s.Rebuild(dl(), RebuildRequest{Repository: "not-a-uuid", ResetSemantic: true}); !errors.Is(err, search.ErrInvalid) {
		t.Errorf("bad repository: %v", err)
	}
	if _, err := s.Rebuild(dl(), RebuildRequest{Repository: id.Nth(4).String(), ResetSemantic: true}); !errors.Is(err, search.ErrResetNeedsGlobalScope) {
		t.Errorf("reset of one repository: %v", err)
	}
	if st.reads != 0 || len(f.calls) != 0 {
		t.Errorf("a refusal read the settings %d times, called %v", st.reads, f.calls)
	}
	out, err := s.Rebuild(dl(), RebuildRequest{Tasks: []search.Task{search.TaskFace}})
	if err != nil || !out.Receipt.IsZero() || len(f.requested) != 0 {
		t.Errorf("every task off: %+v %v, requested %v", out, err, f.requested)
	}
	out, err = s.Rebuild(dl(), RebuildRequest{Tasks: []search.Task{search.TaskOCR}})
	if err != nil || out.Receipt != id.Nth(77) || len(f.requested) != 1 {
		t.Fatalf("ocr on: %+v %v, requested %v", out, err, f.requested)
	}
	if !slices.Equal(f.requested[0].Tasks, []search.Task{search.TaskOCR}) {
		t.Errorf("requested tasks %v", f.requested[0].Tasks)
	}
}

// Step 7.2: a missing index is rebuilt from the catalog's documents and the
// outbox rows read are cleared; a healthy one is opened as it is unless the
// catalog was restored; a closed index refuses writes.
func TestOpenStoresRebuildsAndCloseRefuses(t *testing.T) {
	f := &fakeCatalog{sources: []search.OCRSource{source(1, 3, "quay"), source(2, 0, "quay side")}}
	s := service(t, f, nil, false)
	path := s.cfg.IndexPath
	if err := s.OpenStores(dl()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.rebuilt, []search.OutboxEntry{{Asset: id.Nth(1), Revision: 3}}) {
		t.Errorf("cleared %v", f.rebuilt)
	}
	if got := matched(t, s, "quay"); len(got) != 2 {
		t.Errorf("quay matched %v", got)
	}
	if err := s.CloseStores(dl()); err != nil {
		t.Fatal(err)
	}
	if err := s.cfg.Index.Apply([]Mutation{{Asset: id.Nth(3)}}); !errors.Is(err, ErrClosed) {
		t.Errorf("a write after close: %v", err)
	}

	again := &fakeCatalog{}
	s2 := New(Config{Catalog: again, Settings: &fakeSettings{}, IndexPath: path, Clock: clock.NewFake(day)})
	if err := s2.OpenStores(dl()); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(again.calls, "DocumentsAfter") {
		t.Errorf("a healthy index was rebuilt: %v", again.calls)
	}
	if got := matched(t, s2, "quay"); len(got) != 2 {
		t.Errorf("reopened index matched %v", got)
	}
	_ = s2.CloseStores(dl())

	restored := &fakeCatalog{sources: []search.OCRSource{source(5, 1, "pier")}}
	s3 := New(Config{Catalog: restored, Settings: &fakeSettings{}, IndexPath: path, PostRestore: true, Clock: clock.NewFake(day)})
	if err := s3.OpenStores(dl()); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s3.CloseStores(dl()) }()
	if got := matched(t, s3, "quay"); len(got) != 0 {
		t.Errorf("a restored catalog kept the old index: %v", got)
	}
	if got := matched(t, s3, "pier"); !slices.Equal(got, []id.ID{id.Nth(5)}) {
		t.Errorf("pier matched %v", got)
	}
}

func TestNormalizers(t *testing.T) {
	for _, c := range []struct{ in, want int }{{0, 200}, {-1, 200}, {201, 200}, {1, 1}, {200, 200}} {
		if got := NormalizeTopResults(c.in); got != c.want {
			t.Errorf("NormalizeTopResults(%d) = %d", c.in, got)
		}
	}
	for in, want := range map[string]string{"": ModeAuto, " OFF ": ModeOff, "Only": ModeOnly, "auto": ModeAuto, "weird": ModeAuto} {
		if got := NormalizeEnhancementMode(in); got != want {
			t.Errorf("NormalizeEnhancementMode(%q) = %q", in, got)
		}
	}
	if ValidateEnhancementMode("weird") == nil || ValidateEnhancementMode(" Only ") != nil {
		t.Error("ValidateEnhancementMode")
	}
}

// PageBySort orders by capture time (upload time without one), newest first,
// ties by the primary's id descending; recently_added orders by upload time.
func TestPageBySort(t *testing.T) {
	at := func(h int) *time.Time { v := day.Add(time.Duration(h) * time.Hour); return &v }
	ref := func(n uint64, taken *time.Time, upload int) compose.Ref {
		var r compose.Ref
		r.Item.Primary.ID = id.Nth(n)
		r.Item.Primary.TakenTime = taken
		r.Item.Primary.UploadTime = *at(upload)
		return r
	}
	refs := []compose.Ref{ref(1, at(1), 9), ref(2, nil, 5), ref(3, at(1), 1), ref(4, at(3), 0)}
	ids := func(rs []compose.Ref) []uint64 {
		var out []uint64
		for _, r := range rs {
			for n := uint64(1); n <= 4; n++ {
				if r.Item.Primary.ID == id.Nth(n) {
					out = append(out, n)
				}
			}
		}
		return out
	}
	if got := ids(PageBySort(refs, browse.SortDateCaptured, 10, 0)); !slices.Equal(got, []uint64{2, 4, 3, 1}) {
		t.Errorf("captured order %v", got)
	}
	if got := ids(PageBySort(refs, browse.SortRecentlyAdded, 10, 0)); !slices.Equal(got, []uint64{1, 2, 3, 4}) {
		t.Errorf("recently added order %v", got)
	}
	if got := ids(PageBySort(refs, browse.SortDateCaptured, 2, 1)); !slices.Equal(got, []uint64{4, 3}) {
		t.Errorf("page %v", got)
	}
	if got := PageBySort(refs, browse.SortDateCaptured, 2, 9); got == nil || len(got) != 0 {
		t.Errorf("a page past the end = %v", got)
	}
}
