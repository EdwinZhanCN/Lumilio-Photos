package ops

import (
	"bytes"
	"errors"
	"log/slog"
	"testing"
	"time"

	"lumilio.dev/server/internal/classifier"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/search"
)

var start = time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

// embedCall is one EmbedText the fake answered.
type embedCall struct {
	text, space string
	at          time.Duration // since start
}

// fakeLumen is the inference client of the tests: the task is available from
// availableAt on (never when negative), every text embeds as vector (or its
// own entry of vectors), in space model; a text of fail fails while the clock
// is before failUntil.
type fakeLumen struct {
	lumenops.Disabled
	clk         *clock.Fake
	availableAt time.Duration
	model       string
	models      map[string]string
	vector      []float32
	vectors     map[string][]float32
	fail        map[string]bool
	failUntil   time.Duration
	checks      []time.Duration
	embeds      []embedCall
}

func (f *fakeLumen) since() time.Duration { return f.clk.Now().Sub(start) }

func (f *fakeLumen) Available(task string) bool {
	f.checks = append(f.checks, f.since())
	return task == lumen.TaskSemanticTextEmbed && f.availableAt >= 0 && f.since() >= f.availableAt
}

var errEmbed = errors.New("embed failed")

func (f *fakeLumen) EmbedText(_ wait.Deadline, text, space string) (lumen.Embedding, error) {
	f.embeds = append(f.embeds, embedCall{text, space, f.since()})
	if f.fail[text] && (f.failUntil == 0 || f.since() < f.failUntil) {
		return lumen.Embedding{}, errEmbed
	}
	v := f.vector
	if w, ok := f.vectors[text]; ok {
		v = w
	}
	m := f.model
	if mm, ok := f.models[text]; ok {
		m = mm
	}
	return lumen.Embedding{Vector: v, Space: m}, nil
}

func (f *fakeLumen) embedded(text string) int {
	n := 0
	for _, e := range f.embeds {
		if e.text == text {
			n++
		}
	}
	return n
}

// save is one SavePrototypes the fake catalog took.
type save struct {
	def           int64
	positive, neg []float32
	model         string
}

// fakeCatalog answers from what a test set and records what it was asked.
type fakeCatalog struct {
	enabled    []classifier.Definition
	scored     []classifier.Definition
	enabledErr error
	saveErr    map[int64]error
	space      *search.Space
	frames     []classifier.Frame
	saves      []save
	calls      []string
	scope      owner.Scope
}

func (f *fakeCatalog) Enabled(wait.Deadline) ([]classifier.Definition, error) {
	f.calls = append(f.calls, "Enabled")
	return f.enabled, f.enabledErr
}

func (f *fakeCatalog) Scored(wait.Deadline) ([]classifier.Definition, error) {
	f.calls = append(f.calls, "Scored")
	return f.scored, nil
}

func (f *fakeCatalog) SavePrototypes(_ wait.Deadline, def int64, positive, negative []float32, model string) error {
	f.calls = append(f.calls, "SavePrototypes")
	if err := f.saveErr[def]; err != nil {
		return err
	}
	f.saves = append(f.saves, save{def, positive, negative, model})
	return nil
}

func (f *fakeCatalog) DefaultSpace(wait.Deadline) (*search.Space, error) {
	f.calls = append(f.calls, "DefaultSpace")
	return f.space, nil
}

func (f *fakeCatalog) Frames(_ wait.Deadline, sc owner.Scope, space int64) ([]classifier.Frame, error) {
	f.calls = append(f.calls, "Frames")
	f.scope = sc
	return f.frames, nil
}

func (f *fakeCatalog) count(name string) int {
	n := 0
	for _, c := range f.calls {
		if c == name {
			n++
		}
	}
	return n
}

type fixture struct {
	clk  *clock.Fake
	lum  *fakeLumen
	cat  *fakeCatalog
	svc  *Service
	logs *bytes.Buffer
}

func newFixture(t *testing.T, enabled bool) *fixture {
	t.Helper()
	clk := clock.NewFake(start)
	f := &fixture{
		clk:  clk,
		lum:  &fakeLumen{Disabled: lumenops.Disabled{Clock: clk}, clk: clk, model: "m", vector: []float32{1, 0}},
		cat:  &fakeCatalog{},
		logs: &bytes.Buffer{},
	}
	f.svc = New(Config{Enabled: enabled, Catalog: f.cat, Lumen: f.lum, Clock: clk, Log: slog.New(slog.NewTextHandler(f.logs, nil))})
	return f
}
