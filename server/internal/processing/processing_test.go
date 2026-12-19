package processing

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/kernel/table/tabletest"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/work/states"
)

// The table is compared with its machine file, cell by cell (DESIGN 5.3).
func TestTableConformsToMachineFile(t *testing.T) {
	tabletest.Conform(t, StatusTable)
}

func TestDeriveFirstMatchWins(t *testing.T) {
	cases := []struct {
		c    Counts
		want Status
	}{
		{Counts{}, StatusIdle},
		{Counts{Queued: 3}, StatusWaiting},
		{Counts{Queued: 3, Retrying: 1}, StatusRetrying},
		{Counts{Queued: 3, Retrying: 1, Running: 1}, StatusWorking},
		{Counts{Queued: 3, Retrying: 1, Running: 1, Failed: 1}, StatusAttention},
		{Counts{Failed: 1}, StatusAttention},
		{Counts{Running: 2}, StatusWorking},
	}
	for _, c := range cases {
		if got := Derive(c.c); got != c.want {
			t.Errorf("Derive(%+v) = %s, want %s", c.c, got, c.want)
		}
	}
}

// world is the facts one stage's status is derived from, counted by instance
// (amendment 520): failed rows or receipts, pending rows (for a per-file stage
// cooling of them are inside their cooldown), running deliveries and, for a
// stage with no asset stage, retryable deliveries.
type world struct {
	asset                                       bool
	failed, pending, cooling, running, retrying int64
}

func (w world) String() string {
	kind := "catalog"
	if w.asset {
		kind = "per-file"
	}
	return fmt.Sprintf("%s{failed %d pending %d cooling %d running %d retryable %d}", kind, w.failed, w.pending, w.cooling, w.running, w.retrying)
}

// card is the stage card Summarize gives for the world: metadata stands for
// a per-file stage, events for one with no asset stage.
func (w world) card(t *testing.T) StageSummary {
	t.Helper()
	sid, group := StageEvents, states.GroupFacts{Kind: "rebuild_projection_batch", Group: "event", Running: w.running, Retryable: w.retrying}
	f := StageFacts{Pending: w.pending, Failed: w.failed}
	if w.asset {
		sid, group = StageMetadata, states.GroupFacts{Kind: "analyze_asset", Running: w.running}
		f.Retrying = w.cooling
	}
	return stageOf(t, Summarize(Facts{Stages: map[StageID]StageFacts{sid: f}}, states.LedgerFacts{Groups: []states.GroupFacts{group}}), sid)
}

// after lists every world the event can leave: each moves the facts of one
// instance, or of one retry's batch for E2, and leaves the others as they were
// (the note of the machine file's table). An event that cannot happen in w
// gives none; E2 with nothing failed writes nothing and gives w.
func (w world) after(ev StatusEvent) []world {
	var out []world
	add := func(ok bool, f func(n *world)) {
		if ok {
			n := w
			f(&n)
			out = append(out, n)
		}
	}
	switch ev {
	case EventFailureRecorded:
		add(true, func(n *world) { n.failed++ })
		add(w.pending > w.cooling, func(n *world) { n.pending--; n.failed++ })
		add(w.cooling > 0, func(n *world) { n.pending--; n.cooling--; n.failed++ })
		add(w.running > 0, func(n *world) { n.running--; n.failed++ })
	case EventFailuresCleared:
		add(w.failed == 0, func(*world) {})
		for k := int64(1); k <= w.failed; k++ {
			// A retry re-requests k rows and leaves the rest failed; an
			// import failure ages out of the window and nothing is pending.
			add(true, func(n *world) { n.failed -= k; n.pending += k })
			add(true, func(n *world) { n.failed -= k })
		}
	case EventDeliveryRunning:
		add(true, func(n *world) { n.running++ })
	case EventDeliveryStops:
		add(w.running > 0, func(n *world) { n.running-- })
		add(w.running > 0 && w.pending > w.cooling, func(n *world) { n.running--; n.pending-- })
	case EventCooldownStarts:
		if w.asset {
			add(w.pending > w.cooling, func(n *world) { n.cooling++ })
			add(w.pending > w.cooling && w.running > 0, func(n *world) { n.cooling++; n.running-- })
		} else {
			add(w.running > 0, func(n *world) { n.running--; n.retrying++ })
		}
	case EventCooldownEnds:
		if w.asset {
			add(w.cooling > 0, func(n *world) { n.cooling-- })
		} else {
			add(w.retrying > 0, func(n *world) { n.retrying--; n.running++ })
		}
	case EventWorkRequested:
		add(true, func(n *world) { n.pending++ })
	case EventWorkDrained:
		add(w.pending == 1, func(n *world) { n.pending, n.cooling = 0, 0 })
	}
	return out
}

type step struct {
	from Status
	ev   StatusEvent
	to   Status
}

// Property: for every world in range and every event, the status Summarize
// gives after the event is an outcome of the cell of the status it gave
// before. This ties the derivation to the table, with the counts that stay
// above zero (amendment 520) as well as the ones that reach it.
func TestEveryEventOfEveryWorldLandsInItsCell(t *testing.T) {
	seen := map[step]bool{}
	for _, asset := range []bool{true, false} {
		for f := int64(0); f < 3; f++ {
			for p := int64(0); p < 3; p++ {
				for r := int64(0); r < 3; r++ {
					for y := int64(0); y < 3; y++ {
						w := world{asset: asset, failed: f, pending: p, running: r}
						if asset {
							if y > p {
								continue
							}
							w.cooling = y
						} else {
							w.retrying = y
						}
						from := w.card(t).Status
						for _, ev := range statusTableEvents {
							for _, n := range w.after(ev) {
								c := n.card(t)
								to, err := Next(from, ev, Counts{Failed: c.Failed, Running: c.Running, Retrying: c.Retrying, Queued: c.Queued})
								if err != nil {
									t.Errorf("%s (%s) %s -> %s: %v", w, from, ev, n, err)
									continue
								}
								if to != c.Status {
									t.Errorf("%s %s: Next gives %s, the card %s", w, ev, to, c.Status)
								}
								seen[step{from, ev, to}] = true
							}
						}
					}
				}
			}
		}
	}
	// The outcomes amendment 520 added, each where a count stays above zero.
	for _, s := range []step{
		{StatusAttention, EventFailuresCleared, StatusAttention},
		{StatusWorking, EventDeliveryStops, StatusWorking},
		{StatusWorking, EventCooldownStarts, StatusRetrying},
		{StatusRetrying, EventCooldownEnds, StatusRetrying},
		{StatusRetrying, EventWorkDrained, StatusRetrying},
		{StatusRetrying, EventWorkDrained, StatusIdle},
	} {
		if !seen[s] {
			t.Errorf("no world reaches %s x %s -> %s", s.from, s.ev, s.to)
		}
	}
	// Every outcome of every cell is reached but these. In each but the last
	// the before-state holds no instance the event moves: retrying, waiting
	// and idle run no delivery to stop, waiting and idle have nothing in
	// cooldown to end, idle has no running delivery or uncooled pending row to
	// cool down and nothing pending to drain. The last, retrying x E6 -> idle:
	// a per-file row whose cooldown ends is still pending (queued), and a
	// fetched delivery is running, so no one instance's move gives idle.
	unreached := map[step]bool{
		{StatusRetrying, EventDeliveryStops, StatusRetrying}: true,
		{StatusWaiting, EventDeliveryStops, StatusWaiting}:   true,
		{StatusIdle, EventDeliveryStops, StatusIdle}:         true,
		{StatusWaiting, EventCooldownEnds, StatusWaiting}:    true,
		{StatusIdle, EventCooldownEnds, StatusIdle}:          true,
		{StatusIdle, EventCooldownStarts, StatusRetrying}:    true,
		{StatusIdle, EventWorkDrained, StatusIdle}:           true,
		{StatusRetrying, EventCooldownEnds, StatusIdle}:      true,
	}
	for s := range unreached {
		if seen[s] {
			t.Errorf("%s x %s -> %s is listed as unreached but a world reaches it", s.from, s.ev, s.to)
		}
	}
	for _, from := range statusTableStates {
		for _, ev := range statusTableEvents {
			outcomes, _ := StatusTable.Step(from, ev)
			for _, o := range outcomes {
				s := step{from, ev, o.State}
				if !seen[s] && !unreached[s] {
					t.Errorf("no world reaches %s x %s -> %s", from, ev, o.State)
				}
			}
		}
	}
}

func TestNextRefusesAStatusTheCellDoesNotName(t *testing.T) {
	if _, err := Next(StatusIdle, EventWorkRequested, Counts{}); err == nil {
		t.Error("idle after work_requested with nothing queued is not in the cell")
	}
	got, err := Next(StatusIdle, EventWorkRequested, Counts{Queued: 1})
	if err != nil || got != StatusWaiting {
		t.Errorf("got %s, %v", got, err)
	}
}

func TestStageCatalogIsClosedAndOrdered(t *testing.T) {
	var ids []StageID
	for _, s := range Stages {
		ids = append(ids, s.ID)
	}
	want := []StageID{StageImport, StageScan, StageMetadata, StageThumbnails, StageVideo, StageAnalysis, StageEvents, StagePlaces, StageTextSearch, StageBackup}
	if !slices.Equal(ids, want) {
		t.Fatalf("stages = %v", ids)
	}
	retryable := map[StageID]bool{}
	for _, s := range Stages {
		retryable[s.ID] = s.Retryable
		if (s.AssetStage != "") != (s.Group == GroupMedia && s.Unit == UnitFiles && s.ID != StageImport) {
			t.Errorf("%s: asset stage %q does not follow its group", s.ID, s.AssetStage)
		}
	}
	for _, id := range []StageID{StageImport, StageScan, StageBackup} {
		if retryable[id] {
			t.Errorf("%s must not be retryable", id)
		}
	}
	for _, id := range []StageID{StageMetadata, StageThumbnails, StageVideo, StageAnalysis, StageEvents, StagePlaces, StageTextSearch} {
		if !retryable[id] {
			t.Errorf("%s must be retryable", id)
		}
	}
	wantAsset := map[StageID]pipeline.Stage{StageMetadata: pipeline.Analyze, StageThumbnails: pipeline.Derivatives, StageVideo: pipeline.Transcode, StageAnalysis: pipeline.Enrich}
	for id, st := range wantAsset {
		if s, _ := Lookup(id); s.AssetStage != st {
			t.Errorf("%s reads asset stage %q, want %q", id, s.AssetStage, st)
		}
	}
	if _, ok := Lookup("nope"); ok {
		t.Error("an unknown id is found")
	}
}

func TestEveryRoutedDeliveryBelongsToOneStage(t *testing.T) {
	for _, kind := range states.Kinds {
		groups := []string{""}
		if kind == "rebuild_projection_batch" {
			groups = states.ProjectionGroups
		}
		for _, g := range groups {
			id, ok := StageOfDelivery(kind, g)
			if g == "asset_sidecar" {
				if ok {
					t.Errorf("the sidecar projection belongs to %s", id)
				}
				continue
			}
			if !ok {
				t.Errorf("(%s, %q) belongs to no stage", kind, g)
			}
		}
	}
	for _, c := range []struct {
		kind, group string
		want        StageID
	}{
		{"enrich_asset", "", StageAnalysis}, {"rebuild_projection_batch", "asset_reindex", StageAnalysis},
		{"rebuild_projection_batch", "location", StagePlaces}, {"rebuild_projection_batch", "location_resolution", StagePlaces},
		{"rebuild_projection_batch", "ocr", StageTextSearch}, {"rebuild_projection_batch", "event", StageEvents},
		{"backup_catalog", "", StageBackup}, {"ingest_asset", "", StageImport}, {"scan_repository_batch", "", StageScan},
	} {
		if got, _ := StageOfDelivery(c.kind, c.group); got != c.want {
			t.Errorf("(%s, %q) = %s, want %s", c.kind, c.group, got, c.want)
		}
	}
}

func TestDecideRetry(t *testing.T) {
	for _, c := range []struct {
		id  StageID
		err error
	}{
		{"nope", ErrUnknownStage}, {"", ErrUnknownStage}, {StageImport, ErrNotRetryable}, {StageScan, ErrNotRetryable},
		{StageBackup, ErrNotRetryable}, {StageMetadata, nil}, {StageEvents, nil}, {StageTextSearch, nil},
	} {
		spec, err := DecideRetry(c.id)
		if !errors.Is(err, c.err) || (c.err == nil && spec.ID != c.id) {
			t.Errorf("DecideRetry(%q) = %v, %v", c.id, spec.ID, err)
		}
	}
}

func ptr[T any](v T) *T { return &v }

func at(sec int) *time.Time { t := time.Unix(int64(sec), 0).UTC(); return &t }

func stageOf(t *testing.T, s Summary, id StageID) StageSummary {
	t.Helper()
	for _, st := range s.Stages {
		if st.ID == id {
			return st
		}
	}
	t.Fatalf("no stage %s", id)
	return StageSummary{}
}

func TestSummarizeEmptyFactsAreAllIdleInCatalogOrder(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	s := Summarize(Facts{Now: now}, states.LedgerFacts{})
	if !s.GeneratedAt.Equal(now) || len(s.Stages) != len(Stages) {
		t.Fatalf("summary = %+v", s)
	}
	for i, st := range s.Stages {
		if st.ID != Stages[i].ID || st.Status != StatusIdle || st.Remaining != 0 || st.Retryable != Stages[i].Retryable {
			t.Errorf("stage %d = %+v", i, st)
		}
	}
	if s.Overview != (Overview{}) {
		t.Errorf("overview = %+v", s.Overview)
	}
}

func TestSummarizeReadsEveryStageFromItsCountsAndDeliveries(t *testing.T) {
	l := states.LedgerFacts{Groups: []states.GroupFacts{
		{Kind: "analyze_asset", Running: 1, LastActivity: at(10)},
		{Kind: "enrich_asset", Running: 1, LastActivity: at(20)},
		{Kind: "rebuild_projection_batch", Group: "asset_reindex", Running: 2, LastActivity: at(30)},
		{Kind: "rebuild_projection_batch", Group: "location", Retryable: 1, LastActivity: at(40)},
		{Kind: "rebuild_projection_batch", Group: "location_resolution", Retryable: 2, LastActivity: at(35)},
		{Kind: "rebuild_projection_batch", Group: "asset_sidecar", Running: 9, LastActivity: at(99)},
		{Kind: "backup_catalog", Running: 1},
		{Kind: "unknown_kind", Running: 7},
	}}
	f := Facts{Now: time.Unix(100, 0), Media: MediaFacts{Total: 10, InProgress: 3, Failed: 2}, Stages: map[StageID]StageFacts{
		StageMetadata:   {Pending: 5, Retrying: 2, Done: ptr(int64(4)), Oldest: at(1), Sources: map[string]int64{"ingest": 3}},
		StageThumbnails: {Pending: 1, Failed: 2, Done: ptr(int64(0))},
		StageAnalysis:   {Pending: 1, Retrying: 4, Done: ptr(int64(0))},
		StageEvents:     {Pending: 3},
		StagePlaces:     {Pending: 2},
		StageBackup:     {Pending: 1},
	}}
	s := Summarize(f, l)

	m := stageOf(t, s, StageMetadata)
	// 5 pending, 1 running, 2 cooling down: 2 queued.
	if m.Running != 1 || m.Retrying != 2 || m.Queued != 2 || m.Remaining != 5 || m.Status != StatusWorking || *m.Done != 4 || m.Sources["ingest"] != 3 || !m.OldestQueuedAt.Equal(*at(1)) {
		t.Errorf("metadata = %+v", m)
	}
	th := stageOf(t, s, StageThumbnails)
	if th.Failed != 2 || th.Status != StatusAttention || th.Queued != 1 {
		t.Errorf("thumbnails = %+v", th)
	}
	// Analysis reads the enrich deliveries and the reindex projection; its
	// queued count never goes below zero.
	an := stageOf(t, s, StageAnalysis)
	if an.Running != 3 || an.Queued != 0 || an.Retrying != 4 || an.LastActivityAt == nil || !an.LastActivityAt.Equal(*at(30)) {
		t.Errorf("analysis = %+v", an)
	}
	// A catalog stage's retrying is its retryable deliveries, whatever the counts say.
	if pl := stageOf(t, s, StagePlaces); pl.Retrying != 3 || pl.Queued != 0 || pl.Remaining != 3 || pl.Status != StatusRetrying || !pl.LastActivityAt.Equal(*at(40)) {
		t.Errorf("places = %+v", pl)
	}
	if ev := stageOf(t, s, StageEvents); ev.Status != StatusWaiting || ev.Queued != 3 || ev.Done != nil || ev.Sources != nil {
		t.Errorf("events = %+v", ev)
	}
	if b := stageOf(t, s, StageBackup); b.Running != 1 || b.Queued != 0 || b.Status != StatusWorking || b.LastActivityAt != nil {
		t.Errorf("backup = %+v", b)
	}
	o := s.Overview
	if o.MediaTotal != 10 || o.MediaInProgress != 3 || o.FailedMedia != 2 {
		t.Errorf("overview media = %+v", o)
	}
	// Running: metadata 1, analysis 3, backup 1; the sidecar projection and an unknown kind count nowhere.
	if o.Running != 5 {
		t.Errorf("overview running = %d", o.Running)
	}
	// Catalog pending: events 3, places 3, backup 1.
	if o.CatalogPending != 7 {
		t.Errorf("overview catalog pending = %d", o.CatalogPending)
	}
	if o.LastActivityAt == nil || !o.LastActivityAt.Equal(*at(40)) {
		t.Errorf("overview last activity = %v", o.LastActivityAt)
	}
}

// Property: a card's numbers agree for any counts in range: queued is never
// negative, remaining is the sum of its three parts and the status is Derive
// of the card.
func TestSummarizeCardsAreConsistent(t *testing.T) {
	for pending := int64(0); pending < 5; pending++ {
		for failed := int64(0); failed < 3; failed++ {
			for retrying := int64(0); retrying < 5; retrying++ {
				for running := int64(0); running < 4; running++ {
					l := states.LedgerFacts{Groups: []states.GroupFacts{{Kind: "analyze_asset", Running: running}}}
					f := Facts{Stages: map[StageID]StageFacts{StageMetadata: {Pending: pending, Failed: failed, Retrying: retrying}}}
					st := stageOf(t, Summarize(f, l), StageMetadata)
					if st.Queued < 0 || st.Remaining != st.Queued+st.Running+st.Retrying ||
						st.Status != Derive(Counts{st.Failed, st.Running, st.Retrying, st.Queued}) {
						t.Fatalf("%d/%d/%d/%d: %+v", pending, failed, retrying, running, st)
					}
				}
			}
		}
	}
}

func TestClamps(t *testing.T) {
	for _, c := range []struct{ in, want int }{{-1, 50}, {0, 50}, {1, 1}, {50, 50}, {51, 50}, {500, 50}} {
		if got := ClampLimit(c.in); got != c.want {
			t.Errorf("ClampLimit(%d) = %d", c.in, got)
		}
	}
	for _, c := range []struct{ in, want int }{{-1, 5}, {-100, 5}, {0, 0}, {3, 3}, {20, 20}, {21, 20}, {99, 20}} {
		if got := ClampErrorSamples(c.in); got != c.want {
			t.Errorf("ClampErrorSamples(%d) = %d", c.in, got)
		}
	}
}

func TestReasonOf(t *testing.T) {
	if ReasonOf(nil) != nil {
		t.Error("no terminal error has no reason")
	}
	for in, want := range map[string]string{
		"unsupported_media": "unsupported_media", "processing_retry_exhausted": "processing_retry_exhausted",
		"": "processing_failed", "decode failed: /secret/path": "processing_failed", "processing_failed": "processing_failed",
	} {
		if got := ReasonOf(&in); got == nil || *got != want {
			t.Errorf("ReasonOf(%q) = %v, want %s", in, got, want)
		}
	}
}

func TestCursorRoundTripsAndGarbageIsNoCursor(t *testing.T) {
	item := Item{SubjectID: "repo:7", UpdatedAt: time.UnixMicro(1700000000123456).UTC()}
	c, ok := ParseCursor(FormatCursor(item))
	if !ok || c.Micros != 1700000000123456 || c.Subject != "repo:7" {
		t.Errorf("cursor = %+v %v", c, ok)
	}
	for _, bad := range []string{"", "garbage", "x:y", ":a", "1.5:a"} {
		if _, ok := ParseCursor(bad); ok {
			t.Errorf("ParseCursor(%q) parsed", bad)
		}
	}
}

func TestPageOfCutsAtTheLimit(t *testing.T) {
	mk := func(n int) []Item {
		var out []Item
		for i := 0; i < n; i++ {
			out = append(out, Item{SubjectID: fmt.Sprint("s", i), UpdatedAt: time.UnixMicro(int64(1000 + i)).UTC()})
		}
		return out
	}
	for n := 0; n <= 4; n++ {
		p := PageOf(mk(n), 3)
		switch {
		case n <= 3 && (len(p.Items) != n || p.NextCursor != ""):
			t.Errorf("n=%d: %+v", n, p)
		case n == 4 && (len(p.Items) != 3 || p.NextCursor != "1002:s2"):
			t.Errorf("n=4: %+v", p)
		}
		if p.Items == nil {
			t.Errorf("n=%d: items must be a non-nil list", n)
		}
	}
}

func TestDeliveriesOf(t *testing.T) {
	lat, run := 1499*time.Microsecond+500, 20*time.Millisecond
	l := states.LedgerFacts{
		Available: 1, Scheduled: 2, Running: 3, Retryable: 4, Completed: 5, Cancelled: 6, Discarded: 7,
		Queues: []states.QueueFacts{{
			Name: "catalog_macro", Total: 9, Processed: 5, Remaining: 4, Running: 3, Attention: 2,
			AverageLatency: &lat, AverageRuntime: &run, OldestRemaining: at(5), LatestActivity: at(6),
			Samples: []states.ErrorSample{
				{ID: 3, Kind: "a", State: states.JobRetryable, Attempt: 1, MaxAttempts: 8, LastError: "x", CreatedAt: *at(1), ScheduledAt: *at(2), AttemptedAt: at(3)},
				{ID: 2, Kind: "b", State: states.JobDiscarded, Attempt: 8, MaxAttempts: 8, CreatedAt: *at(1), ScheduledAt: *at(2), FinalizedAt: at(4)},
				{ID: 1, Kind: "c", State: states.JobCancelled},
			},
		}},
	}
	d := DeliveriesOf(l, 2)
	if d.Available != 1 || d.Discarded != 7 || len(d.Queues) != 1 {
		t.Fatalf("d = %+v", d)
	}
	q := d.Queues[0]
	if q.Name != "catalog_macro" || q.TotalJobs != 9 || q.AttentionJobs != 2 || *q.AverageLatencyMs != 1 || *q.AverageRuntimeMs != 20 {
		t.Errorf("queue = %+v", q)
	}
	if len(q.ErrorSamples) != 2 || q.ErrorSamples[0].JobID != 3 || q.ErrorSamples[0].State != "retryable" || q.ErrorSamples[1].State != "discarded" {
		t.Errorf("samples = %+v", q.ErrorSamples)
	}
	if got := DeliveriesOf(l, 0); got.Queues[0].ErrorSamples != nil {
		t.Errorf("no samples asked: %+v", got.Queues[0].ErrorSamples)
	}
	if got := DeliveriesOf(states.LedgerFacts{}, 5); got.Queues == nil || len(got.Queues) != 0 {
		t.Errorf("queues must be a non-nil empty list: %+v", got.Queues)
	}
}
