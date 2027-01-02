package store_test

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/store"
)

// E1: a first request makes a pending row at generation 1, applied 0, at the
// request's class, and the Asset is processing.
func TestRequestMakesStagesPending(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze, pipeline.Enrich, pipeline.Analyze)
	for _, s := range []pipeline.Stage{pipeline.Analyze, pipeline.Enrich} {
		f := view(w, stages.Facts(in.Asset, s, w.now))
		if f.Row == nil || f.Row.Desired != 1 || f.Row.Applied != 0 || f.Row.Priority != pipeline.Background || f.Row.Fence != in.Content ||
			f.Row.Version != pipeline.Version || f.Row.Terminal != "" || !f.Row.UpdatedAt.Equal(w.now) {
			t.Errorf("%s: %+v", s, f.Row)
		}
		if w.state(in, s) != pipeline.StagePending {
			t.Errorf("%s is %s", s, w.state(in, s))
		}
	}
	if w.state(in, pipeline.Derivatives) != pipeline.StageAbsent {
		t.Error("a stage nobody asked for has no row")
	}
	if w.status(in) != "processing" {
		t.Errorf("status %s", w.status(in))
	}
}

// E1 on every other state: the generation rises, the terminal error and the
// cooldown no longer count, the priority is the lower of the two while the
// stage is unfinished and the new one once it is applied.
func TestRequestFromEveryState(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	a := pipeline.Analyze
	w.request(in, pipeline.Maintenance, id.ID{}, a)
	w.request(in, pipeline.Interactive, id.ID{}, a)
	if f := view(w, stages.Facts(in.Asset, a, w.now)); f.Row.Desired != 2 || f.Row.Priority != pipeline.Interactive {
		t.Errorf("pending x E1: %+v", f.Row)
	}
	w.request(in, pipeline.Background, id.ID{}, a)
	if f := view(w, stages.Facts(in.Asset, a, w.now)); f.Row.Priority != pipeline.Interactive {
		t.Errorf("a lower urgency does not lower an unfinished stage: %+v", f.Row)
	}
	// backing_off
	if got := w.fail(store.Failed{Identity: w.identity(in, a)}); got != pipeline.Applied || w.state(in, a) != pipeline.StageBackingOff {
		t.Fatalf("failure: %s, %s", got, w.state(in, a))
	}
	w.request(in, pipeline.Background, id.ID{}, a)
	f := view(w, stages.Facts(in.Asset, a, w.now))
	if f.Row.Desired != 4 || w.state(in, a) != pipeline.StagePending || f.Failures() != 0 {
		t.Errorf("backing_off x E1: %+v state %s failures %d", f.Row, w.state(in, a), f.Failures())
	}
	// applied: the new priority replaces the old
	w.ack(store.Ack{Identity: w.identity(in, a)})
	w.request(in, pipeline.Maintenance, id.ID{}, a)
	if f := view(w, stages.Facts(in.Asset, a, w.now)); f.Row.Desired != 5 || f.Row.Priority != pipeline.Maintenance || w.state(in, a) != pipeline.StagePending {
		t.Errorf("applied x E1: %+v", f.Row)
	}
	// terminal
	w.fail(store.Failed{Identity: w.identity(in, a), Unsupported: true})
	if w.state(in, a) != pipeline.StageTerminal {
		t.Fatalf("not terminal: %s", w.state(in, a))
	}
	w.request(in, pipeline.Background, id.ID{}, a)
	if f := view(w, stages.Facts(in.Asset, a, w.now)); f.Row.Terminal != "" || f.Row.Desired != 6 || w.state(in, a) != pipeline.StagePending {
		t.Errorf("terminal x E1: %+v", f.Row)
	}
}

// E1 moves the source on: a request for new content replaces the row's.
func TestRequestMovesTheSourceOn(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze)
	w.run(func(tx db.Tx) error {
		next, err := assetstoretest.Rebind(tx, in, assetstoretest.Fixture{Owner: w.alice, Seed: "other"})
		in = next
		return err
	})
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze)
	if f := view(w, stages.Facts(in.Asset, pipeline.Analyze, w.now)); f.Row.Fence != in.Content || f.Row.Desired != 2 {
		t.Errorf("%+v", f.Row)
	}
}

// A request whose values the old function refused writes nothing.
func TestRequestRefusals(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	good := store.Request{Asset: in.Asset, Content: in.Content, Stages: []pipeline.Stage{pipeline.Analyze}, Version: pipeline.Version, Class: pipeline.Background}
	for name, mut := range map[string]func(*store.Request){
		"no asset":      func(r *store.Request) { r.Asset = id.ID{} },
		"no content":    func(r *store.Request) { r.Content = id.ID{} },
		"no version":    func(r *store.Request) { r.Version = "" },
		"class 0":       func(r *store.Request) { r.Class = 0 },
		"class 4":       func(r *store.Request) { r.Class = 4 },
		"no stage":      func(r *store.Request) { r.Stages = nil },
		"unknown stage": func(r *store.Request) { r.Stages = []pipeline.Stage{pipeline.Analyze, "ingest"} },
	} {
		r := good
		mut(&r)
		before := w.snapshot()
		if _, err := do(w, stages.Request(r)); !errors.Is(err, pipeline.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
		if w.snapshot() != before {
			t.Errorf("%s wrote", name)
		}
	}
}

// The status a request leaves is processing, even when another stage of the
// Asset has ended (legacy: UPDATE assets SET status at every request).
func TestRequestLeavesTheAssetProcessing(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze, pipeline.Derivatives)
	w.fail(store.Failed{Identity: w.identity(in, pipeline.Analyze), Unsupported: true})
	if w.status(in) != "failed" {
		t.Fatalf("status %s", w.status(in))
	}
	w.request(in, pipeline.Background, id.ID{}, pipeline.Enrich)
	if w.status(in) != "processing" {
		t.Errorf("status %s", w.status(in))
	}
}

// E2: the success applies, a stale outcome writes nothing, a replay is a
// duplicate and writes nothing.
func TestAcknowledgeSuccess(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze, pipeline.Derivatives)
	a := w.identity(in, pipeline.Analyze)

	wrong := map[string]store.Identity{}
	for name, mut := range map[string]func(*store.Identity){
		"source":  func(i *store.Identity) { i.Fence = id.Nth(77) },
		"version": func(i *store.Identity) { i.Version = "asset-v0" },
		"desired": func(i *store.Identity) { i.Desired++ },
		"asset":   func(i *store.Identity) { i.Asset = id.Nth(78) },
	} {
		x := a
		mut(&x)
		wrong[name] = x
	}
	for name, x := range wrong {
		if got := unchanged(w, name, stages.Acknowledge(store.Ack{Identity: x})); got != pipeline.Stale {
			t.Errorf("%s: %s", name, got)
		}
	}

	w.tick(time.Minute)
	if got := w.ack(store.Ack{Identity: a}); got != pipeline.Applied {
		t.Fatalf("%s", got)
	}
	f := view(w, stages.Facts(in.Asset, pipeline.Analyze, w.now))
	if f.Row.Applied != f.Row.Desired || f.Row.Terminal != "" || !f.Row.UpdatedAt.Equal(w.now) || w.state(in, pipeline.Analyze) != pipeline.StageApplied {
		t.Errorf("%+v", f.Row)
	}
	if w.status(in) != "processing" {
		t.Errorf("one stage is still pending: %s", w.status(in))
	}
	if got := unchanged(w, "replay", stages.Acknowledge(store.Ack{Identity: a})); got != pipeline.Duplicate {
		t.Errorf("replay: %s", got)
	}
	if got := w.ack(store.Ack{Identity: w.identity(in, pipeline.Derivatives)}); got != pipeline.Applied || w.status(in) != "completed" {
		t.Errorf("last stage: %s, status %s", got, w.status(in))
	}
	if got := w.ack(store.Ack{Identity: store.Identity{Asset: in.Asset, Fence: in.Content, Stage: pipeline.Transcode, Version: pipeline.Version, Desired: 1}}); got != pipeline.Stale {
		t.Errorf("no row: %s", got)
	}
}

// E2 x terminal: a job in flight when the stage ended is accepted and clears
// the error (CH:703).
func TestSuccessAfterTerminalIsAccepted(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze)
	a := w.identity(in, pipeline.Analyze)
	w.fail(store.Failed{Identity: a, Unsupported: true})
	if w.state(in, pipeline.Analyze) != pipeline.StageTerminal || w.status(in) != "failed" {
		t.Fatalf("%s %s", w.state(in, pipeline.Analyze), w.status(in))
	}
	if got := w.ack(store.Ack{Identity: a}); got != pipeline.Applied {
		t.Fatalf("%s", got)
	}
	if f := view(w, stages.Facts(in.Asset, pipeline.Analyze, w.now)); f.Row.Terminal != "" || w.state(in, pipeline.Analyze) != pipeline.StageApplied || w.status(in) != "completed" {
		t.Errorf("%+v %s", f.Row, w.status(in))
	}
}

// E3 to E5: the failures of a generation; the cooldown doubles from 15s, the
// fifth ends the stage, a replay spends nothing, and a request starts over.
func TestFailureBudget(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Enrich)
	a := w.identity(in, pipeline.Enrich)
	delays := []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute}
	for n, delay := range delays {
		ex := view(w, stages.Execution(a, w.now))
		if ex.Gate != pipeline.Run || ex.Failures != n {
			t.Fatalf("before failure %d: %+v", n+1, ex)
		}
		if got := w.fail(store.Failed{Identity: a, Previous: n}); got != pipeline.Applied {
			t.Fatalf("failure %d: %s", n+1, got)
		}
		f := view(w, stages.Facts(in.Asset, pipeline.Enrich, w.now))
		if f.Failure == nil || f.Failure.Count != n+1 || !f.Failure.RetryAfter.Equal(w.now.Add(delay)) || f.Failure.Code != pipeline.CodeRetryPending {
			t.Fatalf("failure row %d: %+v", n+1, f.Failure)
		}
		if w.state(in, pipeline.Enrich) != pipeline.StageBackingOff {
			t.Fatalf("state %s", w.state(in, pipeline.Enrich))
		}
		// A replay of the same acknowledgement spends no attempt.
		if got := unchanged(w, "replay", stages.FailWrite(store.Failed{Identity: a, Previous: n})); got != pipeline.Duplicate {
			t.Errorf("replay: %s", got)
		}
		ex = view(w, stages.Execution(a, w.now))
		if ex.Gate != pipeline.Wait || ex.Failures != n+1 || !ex.RetryAfter.Equal(w.now.Add(delay)) {
			t.Errorf("backing off: %+v", ex)
		}
		if view(w, stages.State(in.Asset, pipeline.Enrich, w.now.Add(delay-time.Microsecond))) != pipeline.StageBackingOff ||
			view(w, stages.State(in.Asset, pipeline.Enrich, w.now.Add(delay))) != pipeline.StagePending {
			t.Errorf("the cooldown ends at retry_after")
		}
		w.tick(delay)
	}
	if got := w.fail(store.Failed{Identity: a, Previous: 4}); got != pipeline.Applied {
		t.Fatalf("fifth failure: %s", got)
	}
	f := view(w, stages.Facts(in.Asset, pipeline.Enrich, w.now))
	if w.state(in, pipeline.Enrich) != pipeline.StageTerminal || f.Row.Terminal != pipeline.CodeRetryExhausted || f.Failure.Count != 5 || f.Failure.Code != pipeline.CodeRetryExhausted {
		t.Errorf("%+v %+v", f.Row, f.Failure)
	}
	if w.status(in) != "failed" {
		t.Errorf("status %s", w.status(in))
	}
	// A failure of an ended stage is stale.
	if got := unchanged(w, "after the end", stages.FailWrite(store.Failed{Identity: a, Previous: 0})); got != pipeline.Stale {
		t.Errorf("after the end: %s", got)
	}
	// A request starts the budget over: the failure row is another generation's.
	w.request(in, pipeline.Interactive, id.ID{}, pipeline.Enrich)
	a2 := w.identity(in, pipeline.Enrich)
	if ex := view(w, stages.Execution(a2, w.now)); ex.Gate != pipeline.Run || ex.Failures != 0 {
		t.Errorf("after the request: %+v", ex)
	}
	if got := unchanged(w, "the old generation", stages.FailWrite(store.Failed{Identity: a, Previous: 0})); got != pipeline.Stale {
		t.Errorf("the old generation: %s", got)
	}
	if got := w.fail(store.Failed{Identity: a2, Previous: 0}); got != pipeline.Applied {
		t.Errorf("first failure of the new generation: %s", got)
	}
	if f := view(w, stages.Facts(in.Asset, pipeline.Enrich, w.now)); f.Failure.Count != 1 {
		t.Errorf("%+v", f.Failure)
	}
}

// E4: unsupported media ends the stage at once, whatever the count; a count the
// worker could not have read is refused.
func TestUnsupportedMediaEndsAtOnce(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze)
	a := w.identity(in, pipeline.Analyze)
	for _, bad := range []int{-1, 5, 9} {
		if _, err := do(w, stages.FailWrite(store.Failed{Identity: a, Previous: bad})); !errors.Is(err, pipeline.ErrInvalid) {
			t.Errorf("previous %d: %v", bad, err)
		}
	}
	if got := w.fail(store.Failed{Identity: a, Unsupported: true}); got != pipeline.Applied {
		t.Fatalf("%s", got)
	}
	f := view(w, stages.Facts(in.Asset, pipeline.Analyze, w.now))
	if f.Row.Terminal != pipeline.CodeUnsupportedMedia || f.Failure.Count != 1 || f.Failure.Code != pipeline.CodeUnsupportedMedia || w.state(in, pipeline.Analyze) != pipeline.StageTerminal {
		t.Errorf("%+v %+v", f.Row, f.Failure)
	}
}

// E8: a failure of an Asset that is no longer active, or that holds other
// content, is stale and the worker's pre-check skips it.
func TestInactiveOrChangedAssetIsNotExecutable(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Analyze)
	a := w.identity(in, pipeline.Analyze)
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
	if ex := view(w, stages.Execution(a, w.now)); ex.Gate != pipeline.Skip || ex.State != pipeline.StagePending {
		t.Errorf("trashed: %+v", ex)
	}
	if got := unchanged(w, "trashed", stages.FailWrite(store.Failed{Identity: a})); got != pipeline.Stale {
		t.Errorf("trashed failure: %s", got)
	}

	other := w.asset("b.jpg", asset.Photo)
	w.request(other, pipeline.Background, id.ID{}, pipeline.Analyze)
	b := w.identity(other, pipeline.Analyze)
	w.run(func(tx db.Tx) error {
		_, err := assetstoretest.Rebind(tx, other, assetstoretest.Fixture{Owner: w.alice, Seed: "b-new"})
		return err
	})
	if ex := view(w, stages.Execution(b, w.now)); ex.Gate != pipeline.Skip {
		t.Errorf("rebound: %+v", ex)
	}
	if got := unchanged(w, "rebound", stages.FailWrite(store.Failed{Identity: b})); got != pipeline.Stale {
		t.Errorf("rebound failure: %s", got)
	}
	// The outcome of that generation is not the row's source any more either:
	// the row keeps the old source until the next request moves it.
	if got := w.ack(store.Ack{Identity: b}); got != pipeline.Applied {
		t.Errorf("an outcome is compared with the row, not the Asset: %s", got)
	}
}

// E10: the enrich stage waits for the prerequisites of the same generation, by
// type; an unready stage is skipped and leaves its row as it is.
func TestEnrichWaitsForItsPrerequisites(t *testing.T) {
	w := newWorld(t)
	photo := w.asset("a.jpg", asset.Photo)
	video := w.asset("v.mp4", asset.Video)
	w.request(photo, pipeline.Background, id.ID{}, pipeline.Analyze, pipeline.Derivatives, pipeline.Enrich)
	w.request(video, pipeline.Background, id.ID{}, pipeline.Analyze, pipeline.Derivatives, pipeline.Transcode, pipeline.Enrich)
	gate := func(in assetstoretest.Inserted) pipeline.Gate {
		w.t.Helper()
		return view(w, stages.Execution(w.identity(in, pipeline.Enrich), w.now)).Gate
	}
	before := w.snapshot()
	if gate(photo) != pipeline.Skip || gate(video) != pipeline.Skip {
		t.Error("enrich runs before its prerequisites")
	}
	if w.snapshot() != before {
		t.Error("a pre-check wrote")
	}
	w.ack(store.Ack{Identity: w.identity(photo, pipeline.Derivatives)})
	w.ack(store.Ack{Identity: w.identity(video, pipeline.Derivatives)})
	if gate(photo) != pipeline.Run {
		t.Error("a photo needs only its derivatives")
	}
	if gate(video) != pipeline.Skip {
		t.Error("a video needs its transcode too")
	}
	w.fail(store.Failed{Identity: w.identity(video, pipeline.Transcode), Unsupported: true})
	if gate(video) != pipeline.Skip {
		t.Error("a terminal prerequisite blocks and nothing re-requests the enrich")
	}
	if w.state(video, pipeline.Enrich) != pipeline.StagePending {
		t.Errorf("the blocked enrich stays pending: %s", w.state(video, pipeline.Enrich))
	}
	w.request(video, pipeline.Background, id.ID{}, pipeline.Transcode)
	w.ack(store.Ack{Identity: w.identity(video, pipeline.Transcode)})
	if gate(video) != pipeline.Run {
		t.Error("the retried prerequisite releases it")
	}
}

// Due lists the stages the deriver asks for, first analyses first (INV-71),
// without stages cooling down, ended, applied, behind a prerequisite or of an
// Asset that is not active.
func TestDueOrderAndFilter(t *testing.T) {
	w := newWorld(t)
	old := w.asset("old.jpg", asset.Photo)
	w.request(old, pipeline.Background, id.ID{}, pipeline.Analyze, pipeline.Derivatives, pipeline.Enrich)
	w.ack(store.Ack{Identity: w.identity(old, pipeline.Analyze)})
	w.tick(time.Second)
	fresh := w.asset("fresh.jpg", asset.Photo)
	w.request(fresh, pipeline.Background, id.ID{}, pipeline.Analyze, pipeline.Derivatives, pipeline.Enrich)
	w.tick(time.Second)
	gone := w.asset("gone.jpg", asset.Photo)
	w.request(gone, pipeline.Background, id.ID{}, pipeline.Analyze)
	w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, gone); return err })
	cooling := w.asset("cool.jpg", asset.Photo)
	w.request(cooling, pipeline.Background, id.ID{}, pipeline.Analyze)
	w.fail(store.Failed{Identity: w.identity(cooling, pipeline.Analyze)})
	ended := w.asset("end.jpg", asset.Photo)
	w.request(ended, pipeline.Background, id.ID{}, pipeline.Analyze)
	w.fail(store.Failed{Identity: w.identity(ended, pipeline.Analyze), Unsupported: true})

	type key struct {
		asset id.ID
		stage pipeline.Stage
	}
	got := view(w, stages.Due(w.now, 50, pipeline.Hold{})).Stages
	var order []key
	for _, d := range got {
		order = append(order, key{d.Identity.Asset, d.Identity.Stage})
		if d.Class != pipeline.Background || d.Rank != pipeline.Priority(d.Identity.Stage, 0) {
			t.Errorf("%+v", d)
		}
	}
	want := []key{
		{fresh.Asset, pipeline.Analyze}, // the only first analysis left that is due
		{old.Asset, pipeline.Derivatives},
		{fresh.Asset, pipeline.Derivatives},
	}
	// enrich of old waits for old's derivatives, enrich of fresh for its own;
	// the Assets that are gone, cooling or ended are not listed.
	if len(order) != len(want) {
		t.Fatalf("due %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("due %v, want %v", order, want)
		}
	}
	if got := view(w, stages.Due(w.now, 2, pipeline.Hold{})).Stages; len(got) != 2 || got[0].Rank != 0 || got[1].Rank != 1 {
		t.Errorf("limit: %+v", got)
	}
	if got := view(w, stages.Due(w.now, 0, pipeline.Hold{})).Stages; len(got) != 0 {
		t.Errorf("limit 0: %+v", got)
	}
	// The cooldown ends and the stage is due again; its derivation is the same
	// pure predicate.
	w.tick(15 * time.Second)
	if got := view(w, stages.Due(w.now, 50, pipeline.Hold{})).Stages; len(got) != 4 {
		t.Errorf("after the cooldown: %d due", len(got))
	}
	// Applying the prerequisite releases the enrich.
	w.ack(store.Ack{Identity: w.identity(old, pipeline.Derivatives)})
	found := false
	for _, d := range view(w, stages.Due(w.now, 50, pipeline.Hold{})).Stages {
		found = found || d.Identity.Asset == old.Asset && d.Identity.Stage == pipeline.Enrich
	}
	if !found {
		t.Error("enrich of old is due once its derivatives applied")
	}
}

// However many enrichments wait for a Lumi node, they take no room in the batch.
func TestDuePassesOverTheEnrichmentsThatAreHeld(t *testing.T) {
	w := newWorld(t)
	due := func(hold pipeline.Hold) (out []pipeline.Stage) {
		for _, d := range view(w, stages.Due(w.now, 2, hold)).Stages {
			out = append(out, d.Identity.Stage)
		}
		return out
	}
	for _, typ := range []asset.Type{asset.Photo, asset.Video} {
		in := w.asset(string(typ)+".bin", typ)
		w.request(in, pipeline.Background, id.ID{}, pipeline.Enrich)
		w.tick(time.Second)
	}
	late := w.asset("late.jpg", asset.Photo)
	w.request(late, pipeline.Background, id.ID{}, pipeline.Derivatives)
	for _, tc := range []struct {
		hold pipeline.Hold
		want []pipeline.Stage
	}{
		{pipeline.Hold{}, []pipeline.Stage{pipeline.Enrich, pipeline.Enrich}},
		{pipeline.Hold{Photos: true}, []pipeline.Stage{pipeline.Enrich, pipeline.Derivatives}},
		{pipeline.Hold{Photos: true, Videos: true}, []pipeline.Stage{pipeline.Derivatives}},
	} {
		if got := due(tc.hold); !slices.Equal(got, tc.want) {
			t.Errorf("%+v: due %v, want %v", tc.hold, got, tc.want)
		}
	}
}

// Property: Due is the pure predicate pipeline.DueOf over every stage row, in
// pipeline.Before order, for random catalogs.
func TestDueIsTheModelPredicate(t *testing.T) {
	w := newWorld(t)
	types := []asset.Type{asset.Photo, asset.Video, asset.Audio}
	var ins []assetstoretest.Inserted
	for i := range 7 {
		name := string(rune('a'+i)) + ".bin"
		in := w.asset(name, types[i%3])
		ins = append(ins, in)
		w.tick(time.Second)
		w.request(in, pipeline.Class(1+i%3), id.ID{}, pipeline.ForAsset(types[i%3])...)
		switch i {
		case 1:
			w.ack(store.Ack{Identity: w.identity(in, pipeline.Derivatives)})
		case 2:
			w.ack(store.Ack{Identity: w.identity(in, pipeline.Analyze)})
			w.fail(store.Failed{Identity: w.identity(in, pipeline.Derivatives)})
		case 3:
			w.fail(store.Failed{Identity: w.identity(in, pipeline.Derivatives), Unsupported: true})
		case 4:
			w.ack(store.Ack{Identity: w.identity(in, pipeline.Analyze)})
			w.run(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, in); return err })
		case 5:
			// The file's content changed after a failure: the rows name the old
			// content, which the Asset no longer holds.
			w.fail(store.Failed{Identity: w.identity(in, pipeline.Analyze)})
			w.run(func(tx db.Tx) error {
				_, err := assetstoretest.Rebind(tx, in, assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: name, Seed: "new-" + name, Type: types[i%3]})
				return err
			})
		}
	}
	var want []pipeline.Row
	for _, in := range ins {
		facts := view(w, stages.ForAsset(in.Asset, w.now))
		a := view(w, db.Read[assetstore.Asset](func(q db.Query) (assetstore.Asset, error) { return assetstore.Assets{}.ByID(q, in.Asset) }))
		var rows []pipeline.Row
		for _, f := range facts {
			rows = append(rows, *f.Row)
		}
		for _, f := range facts {
			if pipeline.DueOf(f, a.Type, a.Lifecycle == asset.LifecycleActive, true, a.ContentID, rows) {
				want = append(want, *f.Row)
			}
		}
	}
	for i := range want {
		for j := i + 1; j < len(want); j++ {
			if pipeline.Before(want[j], want[i]) {
				want[i], want[j] = want[j], want[i]
			}
		}
	}
	got := view(w, stages.Due(w.now, 100, pipeline.Hold{})).Stages
	if len(got) != len(want) || len(want) == 0 {
		t.Fatalf("due %d, model %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Identity.Asset != want[i].Asset || got[i].Identity.Stage != want[i].Stage || got[i].Class != want[i].Priority {
			t.Errorf("%d: %+v, model %+v", i, got[i], want[i])
		}
	}
}

// An Asset rebound to new content is not due for the stages of the old
// generation, and a failure row of that generation neither cools nor hides the
// stages requested again for the new content (DESIGN 7.3, amendment 440).
func TestDueSkipsAStageOfOldContent(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Interactive, id.ID{}, pipeline.Analyze)
	w.fail(store.Failed{Identity: w.identity(in, pipeline.Analyze)})
	w.tick(time.Minute)
	if got := view(w, stages.Due(w.now, 10, pipeline.Hold{})).Stages; len(got) != 1 {
		t.Fatalf("before the rebind: %+v", got)
	}
	var re assetstoretest.Inserted
	w.run(func(tx db.Tx) error {
		var err error
		re, err = assetstoretest.Rebind(tx, in, assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "other"})
		return err
	})
	if re.Asset != in.Asset || re.Content == in.Content {
		t.Fatalf("rebind %+v -> %+v", in, re)
	}
	if got := view(w, stages.Due(w.now, 10, pipeline.Hold{})); len(got.Stages) != 0 || !got.Next.IsZero() {
		t.Errorf("the old generation is due: %+v", got)
	}
	w.request(re, pipeline.Interactive, id.ID{}, pipeline.Analyze)
	got := view(w, stages.Due(w.now, 10, pipeline.Hold{})).Stages
	if len(got) != 1 || got[0].Identity.Fence != re.Content {
		t.Errorf("the new generation: %+v", got)
	}
}

// The plan names the earliest cooldown end without the clock moving, and none
// when nothing is cooling (legacy: repository_scan_index.sql:515-516).
func TestDueReportsTheNextRetry(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Interactive, id.ID{}, pipeline.Analyze)
	if got := view(w, stages.Due(w.now, 10, pipeline.Hold{})); len(got.Stages) != 1 || !got.Next.IsZero() {
		t.Fatalf("nothing is cooling: %+v", got)
	}
	w.fail(store.Failed{Identity: w.identity(in, pipeline.Analyze)})
	got := view(w, stages.Due(w.now, 10, pipeline.Hold{}))
	if len(got.Stages) != 0 || !got.Next.Equal(w.now.Add(15*time.Second)) {
		t.Fatalf("one failure: %+v, want next %v", got, w.now.Add(15*time.Second))
	}
	w.tick(15 * time.Second)
	if got := view(w, stages.Due(w.now, 10, pipeline.Hold{})); len(got.Stages) != 1 || !got.Next.IsZero() {
		t.Errorf("cooled: %+v", got)
	}
}

// E7: a purge of an Asset takes its stage rows, failure rows, receipt links and
// thumbnails with it, whichever store deletes the Asset; the receipt stays.
func TestPurgeTakesTheRowsOfTheAsset(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	keep := w.asset("b.jpg", asset.Photo)
	rid := w.receipt("reprocess")
	w.request(in, pipeline.Background, rid, pipeline.Analyze, pipeline.Enrich)
	w.request(keep, pipeline.Background, id.ID{}, pipeline.Analyze)
	w.fail(store.Failed{Identity: w.identity(in, pipeline.Analyze)})
	must(w, thumbnails.Write(store.Thumbnail{Asset: in.Asset, Size: pipeline.Small, Fence: in.Content, Version: pipeline.Version, Name: "small.webp", MimeType: "image/webp"}))
	must(w, thumbnails.Write(store.Thumbnail{Asset: keep.Asset, Size: pipeline.Small, Fence: keep.Content, Version: pipeline.Version, Name: "small.webp", MimeType: "image/webp"}))
	if w.count(`SELECT COUNT(*) FROM asset_pipeline_receipt_stages`) != 2 {
		t.Fatal("two links")
	}
	w.run(func(tx db.Tx) error {
		if _, err := assetstoretest.Trash(tx, in); err != nil {
			return err
		}
		_, err := assetstoretest.Delete(tx, assetstore.PurgeSet{Entries: []id.ID{in.Entry}})
		return err
	})
	for _, table := range []string{"asset_pipeline_state", "asset_pipeline_failures", "asset_pipeline_receipt_stages", "thumbnails"} {
		if n := w.count(`SELECT COUNT(*) FROM `+table+` WHERE asset_id = ?1`, in.Asset.String()); n != 0 {
			t.Errorf("%s keeps %d rows of the purged Asset", table, n)
		}
	}
	if w.state(in, pipeline.Analyze) != pipeline.StageAbsent {
		t.Error("a purged stage is none")
	}
	if w.count(`SELECT COUNT(*) FROM asset_pipeline_state WHERE asset_id = ?1`, keep.Asset.String()) != 1 ||
		w.count(`SELECT COUNT(*) FROM thumbnails WHERE asset_id = ?1`, keep.Asset.String()) != 1 {
		t.Error("another Asset lost rows")
	}
	if st, _ := w.receiptState(rid); st != "pending" {
		t.Errorf("a purge settles no receipt: %s", st)
	}
	if got := unchanged(w, "late outcome", stages.Acknowledge(store.Ack{Identity: store.Identity{Asset: in.Asset, Fence: in.Content, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: 1}})); got != pipeline.Stale {
		t.Errorf("late outcome: %s", got)
	}
}

// The foreign keys of the schema are the actions followers.tsv declares.
func TestForeignKeyActions(t *testing.T) {
	w := newWorld(t)
	type fk struct{ table, parent, from string }
	got := map[fk]string{}
	for _, table := range []string{"asset_pipeline_state", "asset_pipeline_failures", "asset_pipeline_receipt_stages", "thumbnails"} {
		view(w, db.Read[int](func(q db.Query) (int, error) {
			rows := q.Rows(`SELECT "table", "from", on_delete FROM pragma_foreign_key_list(?1)`, table)
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var parent, from, action string
				if err := rows.Scan(&parent, &from, &action); err != nil {
					return 0, err
				}
				got[fk{table, parent, from}] = action
			}
			return 0, rows.Err()
		}))
	}
	want := map[fk]string{
		{"asset_pipeline_state", "assets", "asset_id"}:                                "CASCADE",
		{"asset_pipeline_state", "content_objects", "source_content_id"}:              "NO ACTION",
		{"asset_pipeline_failures", "assets", "asset_id"}:                             "CASCADE",
		{"asset_pipeline_receipt_stages", "catalog_operation_receipts", "receipt_id"}: "CASCADE",
		{"asset_pipeline_receipt_stages", "asset_pipeline_state", "asset_id"}:         "CASCADE",
		{"asset_pipeline_receipt_stages", "asset_pipeline_state", "stage"}:            "CASCADE",
		{"thumbnails", "assets", "asset_id"}:                                          "CASCADE",
		{"thumbnails", "repositories", "repository_id"}:                               "CASCADE",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%v: %q, want %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("foreign keys %v", got)
	}
}

// K3 (DESIGN 7.3, amendment 462): an active Asset whose only file entry is
// pending_hash has no due stage; once the entry is present its stages are due.
func TestDueNeedsAPresentFile(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Interactive, id.ID{}, pipeline.Analyze)
	stat := asset.Stat{Size: 1000, MtimeNS: 1_700_000_000_000_000_001, CheckedNS: 1_700_000_000_000_000_001}
	w.run(func(tx db.Tx) error {
		_, err := assetstore.Entries{}.Observe(tx, in.Entry, 0, asset.EntryOnA2TupleChanged, assetstore.Observation{Stat: stat})
		return err
	})
	if got := view(w, stages.Due(w.now, 10, pipeline.Hold{})).Stages; len(got) != 0 {
		t.Fatalf("pending_hash entry: due %+v", got)
	}
	if n := w.count(`SELECT COUNT(*) FROM repository_entries WHERE asset_id = ?1 AND state = 'pending_hash'`, in.Asset.String()); n != 1 {
		t.Fatalf("the entry is not pending_hash (%d)", n)
	}
	// The hash pass binds the same content again: the entry is present.
	w.run(func(tx db.Tx) error {
		e, err := assetstore.Entries{}.Get(tx, in.Entry)
		if err != nil {
			return err
		}
		_, err = assetstore.Bind(tx, assetstore.Binding{
			Owner: w.alice, Content: assetstore.Content{FullHash: assetstoretest.Hash("a.jpg"), Size: 1000}, Type: asset.Photo,
			MimeType: "image/jpeg", OriginalFilename: "a.jpg",
			Existing: &assetstore.ExistingEntry{ID: e.ID, Revision: e.Revision, Stat: stat},
		})
		return err
	})
	got := view(w, stages.Due(w.now, 10, pipeline.Hold{})).Stages
	if len(got) != 1 || got[0].Identity.Stage != pipeline.Analyze {
		t.Fatalf("present entry: due %+v", got)
	}
}

// Due reads a candidate's generation and its failure row in their own fields:
// a stage that failed twice at generation 1 (its failure row: desired 1, count
// 2, still cooling) and was requested again is due at once at generation 2,
// since the failure is of another generation. A candidate that took the count
// for the failure's generation, or the applied version for the desired one,
// would see it backing off or name generation 1.
func TestDueReadsTheGenerationOfAFailedStage(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	w.request(in, pipeline.Background, id.ID{}, pipeline.Derivatives)
	first := w.identity(in, pipeline.Derivatives)
	for n := range 2 {
		if got := w.fail(store.Failed{Identity: first, Previous: n}); got != pipeline.Applied {
			t.Fatalf("failure %d: %s", n+1, got)
		}
	}
	if f := view(w, stages.Facts(in.Asset, pipeline.Derivatives, w.now)); f.Failure == nil || f.Failure.Desired != 1 || f.Failure.Count != 2 ||
		!f.Failure.RetryAfter.After(w.now) {
		t.Fatalf("failure row: %+v", f.Failure)
	}
	if got := view(w, stages.Due(w.now, 10, pipeline.Hold{})).Stages; len(got) != 0 {
		t.Fatalf("a cooling stage is due: %+v", got)
	}
	w.request(in, pipeline.Background, id.ID{}, pipeline.Derivatives)
	got := view(w, stages.Due(w.now, 10, pipeline.Hold{})).Stages
	if len(got) != 1 || got[0].Identity != w.identity(in, pipeline.Derivatives) || got[0].Identity.Desired != 2 {
		t.Errorf("due after the new request: %+v", got)
	}
}

// Due pages past candidates it passes over: 64 enrich stages behind a
// terminal prerequisite (derivatives ended as unsupported media) fill the first
// page of the prefilter (they are older), and the
// three derivatives stages after them are found on the second, each once
// (legacy: scheduler.derive pages until the limit is met; a page is LIMIT and
// OFFSET in their own parameters).
func TestDuePagesPastPassedOverCandidates(t *testing.T) {
	w := newWorld(t)
	for i := range 64 {
		in := w.asset(fmt.Sprintf("blocked-%02d.jpg", i), asset.Photo)
		w.request(in, pipeline.Background, id.ID{}, pipeline.Derivatives, pipeline.Enrich)
		w.fail(store.Failed{Identity: w.identity(in, pipeline.Derivatives), Unsupported: true})
	}
	if got := view(w, stages.Due(w.now, 3, pipeline.Hold{})).Stages; len(got) != 0 {
		t.Fatalf("a blocked enrich is due: %+v", got)
	}
	w.tick(time.Second)
	var want []store.Identity
	for i := range 3 {
		in := w.asset(fmt.Sprintf("due-%d.jpg", i), asset.Photo)
		w.request(in, pipeline.Background, id.ID{}, pipeline.Derivatives)
		want = append(want, w.identity(in, pipeline.Derivatives))
	}
	got := view(w, stages.Due(w.now, 3, pipeline.Hold{})).Stages
	if len(got) != len(want) {
		t.Fatalf("due %d stages, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].Identity != want[i] {
			t.Errorf("due %d: %+v, want %+v", i, got[i].Identity, want[i])
		}
	}
}
