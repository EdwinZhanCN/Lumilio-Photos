package app

import (
	"errors"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	pipelineops "lumilio.dev/server/internal/pipeline/ops"
	"lumilio.dev/server/internal/search"
)

// classifierGen is a generation whose earlier wirings provided the inference
// client and the pipeline service as asked.
func classifierGen(t *testing.T, lumen, pipeline bool) (*Gen, *pipelineops.Service) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))
	g := &Gen{Catalog: &catalog.Catalog{}, Clock: clk}
	var p *pipelineops.Service
	if lumen {
		if err := Provide[lumenops.Client](g, lumenops.Disabled{Clock: clk}); err != nil {
			t.Fatal(err)
		}
	}
	if pipeline {
		p = pipelineops.New(pipelineops.Config{Clock: clk})
		if err := Provide(g, p); err != nil {
			t.Fatal(err)
		}
	}
	return g, p
}

func TestClassifierWiredAtItsBatch(t *testing.T) {
	found := false
	for _, w := range sortedWirings() {
		if w.Unit == "classifier" {
			found = w.Batch == 30
		}
	}
	if !found {
		t.Error("classifier is not wired at batch 30")
	}
}

// The schema is registered once, at the unit's batch.
func TestClassifierSchemaRegistered(t *testing.T) {
	n := 0
	for _, e := range schemaTable {
		if e.name == "classifier" {
			n++
			if e.batch != 30 {
				t.Errorf("batch %d", e.batch)
			}
		}
	}
	if n != 1 {
		t.Errorf("%d classifier schemas", n)
	}
}

// The wiring needs the inference client and the pipeline service of earlier
// wirings: without one it fails with the Provided error.
func TestClassifierWiringNeedsLumenAndPipeline(t *testing.T) {
	g, _ := classifierGen(t, false, true)
	_, want := Provided[lumenops.Client](g)
	if err := wireClassifier(g); err == nil || want == nil || err.Error() != want.Error() {
		t.Errorf("no inference client: %v, want %v", err, want)
	}
	g, _ = classifierGen(t, true, false)
	_, want = Provided[*pipelineops.Service](g)
	if err := wireClassifier(g); err == nil || want == nil || err.Error() != want.Error() {
		t.Errorf("no pipeline service: %v, want %v", err, want)
	}
}

// After the classifier wiring the zero-shot classifier is registered on the
// provided pipeline service, so a further RegisterClassifier is refused
// (DESIGN 8.2, amendment 462); the generation's loops include
// classifier-prototypes, with the integration off as well (amendment 565);
// the one route is registered.
func TestClassifierWiringAddsItsParts(t *testing.T) {
	for _, discovery := range []bool{false, true} {
		g, p := classifierGen(t, true, true)
		g.Config.Lumen.DiscoveryEnabled = discovery
		if err := wireClassifier(g); err != nil {
			t.Fatal(err)
		}
		if err := p.RegisterClassifier(fakeClassifier{}); !errors.Is(err, pipelineops.ErrClassifier) {
			t.Errorf("a second registration: %v, want ErrClassifier", err)
		}
		if !slices.ContainsFunc(g.loops, func(l loop) bool { return l.name == "classifier-prototypes" }) || len(g.loops) != 1 {
			t.Errorf("discovery %v: loops %v", discovery, g.loops)
		}
		if len(g.steps) != 0 || len(g.registrations) != 1 {
			t.Errorf("steps %v, %d registrations", g.steps, len(g.registrations))
		}
	}
}

type fakeClassifier struct{}

func (fakeClassifier) Classify(wait.Deadline, []float32, string) ([]search.AITag, error) {
	return nil, nil
}
