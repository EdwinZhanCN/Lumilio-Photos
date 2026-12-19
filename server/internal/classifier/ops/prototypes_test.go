package ops

import (
	"slices"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/kernel/run"
	"lumilio.dev/server/internal/kernel/wait"
)

// loop starts RunPrototypes on a group of the fixture's clock.
func (f *fixture) loop() *run.Group {
	g := run.NewGroup(f.clk)
	g.Go("classifier-prototypes", f.svc.RunPrototypes)
	return g
}

// tick waits for the loop to arm its wait and moves the clock by d.
func (f *fixture) tick(d time.Duration) {
	f.clk.BlockUntil(1)
	f.clk.Advance(d)
}

func join(t *testing.T, f *fixture, g *run.Group) {
	t.Helper()
	if _, err := g.Wait(wait.Shutdown.Start(f.clk)); err != nil {
		t.Fatalf("join: %v", err)
	}
}

// With the integration off the loop returns at once and never looks for the
// task (APP:1531-1533).
func TestRunPrototypesDisabledReturnsAtOnce(t *testing.T) {
	f := newFixture(t, false)
	f.svc.RunPrototypes(wait.Shutdown.Start(f.clk))
	if len(f.lum.checks) != 0 || len(f.lum.embeds) != 0 || len(f.cat.calls) != 0 {
		t.Errorf("checks %v embeds %v calls %v", f.lum.checks, f.lum.embeds, f.cat.calls)
	}
}

// The task unavailable at the start and available after 20 s: it is looked
// for at 0, 10 and 20 s, and the first pass runs at the third tick; the pass
// succeeds and ends the loop.
func TestRunPrototypesWaitsForTheTask(t *testing.T) {
	f := newFixture(t, true)
	f.lum.availableAt = 20 * time.Second
	g := f.loop()
	f.tick(PrototypeRetry)
	f.tick(PrototypeRetry)
	join(t, f, g)
	if want := []time.Duration{0, 10 * time.Second, 20 * time.Second}; !slices.Equal(f.lum.checks, want) {
		t.Errorf("checks at %v, want %v", f.lum.checks, want)
	}
	if len(f.lum.embeds) == 0 || f.lum.embeds[0].at != 20*time.Second {
		t.Errorf("first embed %+v, want at 20s", f.lum.embeds)
	}
	if f.cat.count("Enabled") != 1 {
		t.Errorf("calls %v", f.cat.calls)
	}
}

// A pass whose background build fails is the pass's error: it is logged and
// retried 10 s later, and the second pass ends the loop.
func TestRunPrototypesRetriesAFailedBackground(t *testing.T) {
	f := newFixture(t, true)
	f.lum.fail = map[string]bool{classifier.BackgroundPrompts[0]: true}
	f.lum.failUntil = PrototypeRetry
	g := f.loop()
	f.tick(PrototypeRetry)
	join(t, f, g)
	var at []time.Duration
	for _, e := range f.lum.embeds {
		if e.text == classifier.BackgroundPrompts[0] {
			at = append(at, e.at)
		}
	}
	if want := []time.Duration{0, PrototypeRetry}; !slices.Equal(at, want) {
		t.Errorf("background embedded at %v, want %v", at, want)
	}
	if f.cat.count("Enabled") != 1 {
		t.Errorf("the failed pass read the definitions: %v", f.cat.calls)
	}
	if !strings.Contains(f.logs.String(), "failed to build classifier prototypes; retrying") {
		t.Errorf("logs: %s", f.logs)
	}
}

// A definitions read that fails is the pass's error too.
func TestRunPrototypesRetriesAFailedRead(t *testing.T) {
	f := newFixture(t, true)
	f.cat.enabledErr = errEmbed
	g := f.loop()
	f.clk.BlockUntil(1)
	f.cat.enabledErr = nil
	f.clk.Advance(PrototypeRetry)
	join(t, f, g)
	if f.cat.count("Enabled") != 2 {
		t.Errorf("calls %v", f.cat.calls)
	}
}

// A definition whose stored model is the background's and which has a
// positive prototype is not embedded again; one of another model is.
func TestPassSkipsACurrentDefinition(t *testing.T) {
	f := newFixture(t, true)
	f.cat.enabled = []classifier.Definition{
		{ID: 1, Slug: "current", PositivePrompts: []string{"p-current"}, Positive: []float32{1, 0}, Model: "m", Dimensions: 2},
		{ID: 2, Slug: "stale", PositivePrompts: []string{"p-stale"}, Positive: []float32{1, 0}, Model: "old", Dimensions: 2},
		{ID: 3, Slug: "new", PositivePrompts: []string{"p-new"}},
	}
	f.svc.RunPrototypes(wait.Shutdown.Start(f.clk))
	if f.lum.embedded("p-current") != 0 || f.lum.embedded("p-stale") != 1 || f.lum.embedded("p-new") != 1 {
		t.Errorf("embeds %+v", f.lum.embeds)
	}
	if len(f.cat.saves) != 2 || f.cat.saves[0].def != 2 || f.cat.saves[1].def != 3 || f.cat.saves[0].model != "m" {
		t.Errorf("saves %+v", f.cat.saves)
	}
	for _, e := range f.lum.embeds {
		if e.space != "" {
			t.Errorf("prompt %q embedded with selector %q", e.text, e.space)
		}
	}
}

// A negative build that fails saves the definition without a negative
// prototype; a positive build that fails skips the definition; a save that
// fails is logged and the pass goes on.
func TestPassBuildFailures(t *testing.T) {
	f := newFixture(t, true)
	f.lum.fail = map[string]bool{"bad-neg": true, "bad-pos": true}
	f.cat.saveErr = map[int64]error{4: errEmbed}
	f.cat.enabled = []classifier.Definition{
		{ID: 1, Slug: "neg-fails", PositivePrompts: []string{"p"}, NegativePrompts: []string{"bad-neg"}},
		{ID: 2, Slug: "pos-fails", PositivePrompts: []string{"bad-pos"}, NegativePrompts: []string{"n"}},
		{ID: 3, Slug: "both", PositivePrompts: []string{"p"}, NegativePrompts: []string{"n"}},
		{ID: 4, Slug: "save-fails", PositivePrompts: []string{"p"}},
	}
	f.svc.RunPrototypes(wait.Shutdown.Start(f.clk))
	if len(f.cat.saves) != 2 || f.cat.saves[0].def != 1 || f.cat.saves[0].neg != nil || f.cat.saves[1].def != 3 || f.cat.saves[1].neg == nil {
		t.Fatalf("saves %+v", f.cat.saves)
	}
	if f.cat.count("SavePrototypes") != 3 {
		t.Errorf("calls %v", f.cat.calls)
	}
	for _, msg := range []string{"build negative prototype failed", "build positive prototype failed", "persist prototype failed"} {
		if !strings.Contains(f.logs.String(), msg) {
			t.Errorf("no %q in %s", msg, f.logs)
		}
	}
	// The negative of the definition whose positive failed is not embedded.
	if f.lum.embedded("n") != 1 {
		t.Errorf("embeds %+v", f.lum.embeds)
	}
}

// Two prompts of one list embedded by different models are the old error:
// the definition is skipped.
func TestPassPromptModelMismatch(t *testing.T) {
	f := newFixture(t, true)
	f.lum.models = map[string]string{"q": "other"}
	f.cat.enabled = []classifier.Definition{{ID: 1, Slug: "mixed", PositivePrompts: []string{"p", "q"}}}
	f.svc.RunPrototypes(wait.Shutdown.Start(f.clk))
	if len(f.cat.saves) != 0 || !strings.Contains(f.logs.String(), "prompt model mismatch") {
		t.Errorf("saves %+v logs %s", f.cat.saves, f.logs)
	}
}

// With the task never available the loop returns at the end of its window,
// 5 minutes after its start, and logs the old timeout.
func TestRunPrototypesEndsWithItsWindow(t *testing.T) {
	f := newFixture(t, true)
	f.lum.availableAt = -1
	g := f.loop()
	for range 30 {
		f.tick(PrototypeRetry)
	}
	join(t, f, g)
	if got := f.clk.Now().Sub(start); got != 5*time.Minute {
		t.Errorf("returned at %v", got)
	}
	if len(f.lum.checks) != 30 || len(f.lum.embeds) != 0 {
		t.Errorf("%d checks, embeds %v", len(f.lum.checks), f.lum.embeds)
	}
	if !strings.Contains(f.logs.String(), "timed out building classifier prototypes") {
		t.Errorf("logs: %s", f.logs)
	}
}

// The stop ends the loop, with no timeout logged.
func TestRunPrototypesEndsWithTheStop(t *testing.T) {
	f := newFixture(t, true)
	f.lum.availableAt = -1
	g := f.loop()
	f.clk.BlockUntil(1)
	g.Stop()
	join(t, f, g)
	if strings.Contains(f.logs.String(), "timed out") || len(f.lum.checks) != 1 {
		t.Errorf("checks %v logs %s", f.lum.checks, f.logs)
	}
}

// A pass keeps the background prototype in the cell and drops the scored
// definitions: before it a definition without a negative scores the plain
// positive dot (1 here, a hit at 0.5); after it, against the background (1 -
// 1 = 0, no hit), read again from the catalog.
func TestPassStoresTheBackgroundAndDropsTheList(t *testing.T) {
	f := newFixture(t, true)
	f.cat.scored = []classifier.Definition{{ID: 1, Slug: "a", TagName: "a", Threshold: 0.5, Positive: []float32{1, 0}, Model: "m", Dimensions: 2}}
	dl := wait.Shutdown.Start(f.clk)
	before, err := f.svc.Classify(dl, []float32{1, 0}, "m")
	if err != nil || len(before) != 1 {
		t.Fatalf("before the pass: %v %v", before, err)
	}
	f.svc.RunPrototypes(dl)
	after, err := f.svc.Classify(dl, []float32{1, 0}, "m")
	if err != nil || len(after) != 0 {
		t.Errorf("after the pass: %v %v", after, err)
	}
	if f.cat.count("Scored") != 2 {
		t.Errorf("the pass did not drop the list: %v", f.cat.calls)
	}
	// A background of another length than the vector is not used.
	f.cat.scored = []classifier.Definition{{ID: 1, Slug: "a", TagName: "a", Threshold: 0.5, Positive: []float32{1, 0, 0}, Model: "m", Dimensions: 3}}
	f.clk.Advance(DefinitionsTTL)
	if got, err := f.svc.Classify(dl, []float32{1, 0, 0}, "m"); err != nil || len(got) != 1 {
		t.Errorf("another length: %v %v", got, err)
	}
}
