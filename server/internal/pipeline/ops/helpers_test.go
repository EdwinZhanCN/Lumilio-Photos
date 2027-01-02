package ops_test

import (
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/native/exiftool"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/native/proc"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/pipeline/ops"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/repofs/repofstest"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/storage"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

var (
	assetID = id.Nth(10)
	fence   = id.Nth(20)
	baseNow = time.Date(2026, 3, 4, 5, 6, 7, 800_000_000, time.UTC)
)

// fakeCatalog scripts what the operations read and records what they write.
type fakeCatalog struct {
	gate    compose.Gated
	gateErr error
	src     compose.Located
	srcErr  error
	derived map[pipeline.ThumbnailSize]compose.Derived
	ml      settings.ML
	inBio   bool

	analysed   []compose.Analysis
	derivedOut []compose.Derivatives
	transcoded []compose.Identity
	enriched   []compose.Enrichment
	unread     []compose.Identity
	failed     []pipelinestore.Failed
	failedErr  error
	gates      int

	// commitErr is what every commit answers; commitDepth is whether each
	// commit ran inside a step of the governor (the old server committed in the
	// publish step), in the order of the commits.
	commitErr   error
	thumbErr    error
	staleSmall  bool
	gov         *governor
	commitDepth []bool
}

func staleIf(b bool) error {
	if b {
		return compose.ErrStale
	}
	return nil
}

func (c *fakeCatalog) committed() {
	c.commitDepth = append(c.commitDepth, c.gov != nil && c.gov.depth > 0)
}

func (c *fakeCatalog) Gate(wait.Deadline, compose.Identity, time.Time) (compose.Gated, error) {
	c.gates++
	return c.gate, c.gateErr
}

func (c *fakeCatalog) Locate(access.Stamper, wait.Deadline, compose.Identity) (access.Stamped[compose.Located], error) {
	if c.srcErr != nil {
		return access.Stamped[compose.Located]{}, c.srcErr
	}
	return access.Stamped[compose.Located]{Value: c.src}, nil
}

func (c *fakeCatalog) Thumbnail(_ access.Stamper, _ wait.Deadline, _ compose.Identity, size pipeline.ThumbnailSize) (access.Stamped[compose.Derived], error) {
	if c.thumbErr != nil || (c.staleSmall && size == pipeline.Small) {
		return access.Stamped[compose.Derived]{}, errors.Join(c.thumbErr, staleIf(c.staleSmall && size == pipeline.Small))
	}
	d, ok := c.derived[size]
	if !ok {
		return access.Stamped[compose.Derived]{}, compose.ErrNotReady
	}
	return access.Stamped[compose.Derived]{Value: d}, nil
}

func (c *fakeCatalog) ML(wait.Deadline) (settings.ML, error) { return c.ml, nil }

func (c *fakeCatalog) InBioAlbum(wait.Deadline, compose.Identity) (bool, error) { return c.inBio, nil }

func (c *fakeCatalog) Analyzed(_ wait.Deadline, a compose.Analysis) (compose.Analyzed, error) {
	c.committed()
	if c.commitErr != nil {
		return compose.Analyzed{}, c.commitErr
	}
	c.analysed = append(c.analysed, a)
	return compose.Analyzed{Outcome: pipeline.Applied}, nil
}

func (c *fakeCatalog) AnalyzeSourceChanged(_ wait.Deadline, i compose.Identity) (pipeline.Outcome, error) {
	c.committed()
	if c.commitErr != nil {
		return 0, c.commitErr
	}
	c.unread = append(c.unread, i)
	return pipeline.Applied, nil
}

func (c *fakeCatalog) Derived(_ wait.Deadline, d compose.Derivatives) (pipeline.Outcome, error) {
	c.committed()
	if c.commitErr != nil {
		return 0, c.commitErr
	}
	c.derivedOut = append(c.derivedOut, d)
	return pipeline.Applied, nil
}

func (c *fakeCatalog) Transcoded(_ wait.Deadline, i compose.Identity) (pipeline.Outcome, error) {
	c.committed()
	if c.commitErr != nil {
		return 0, c.commitErr
	}
	c.transcoded = append(c.transcoded, i)
	return pipeline.Applied, nil
}

func (c *fakeCatalog) Enriched(_ wait.Deadline, e compose.Enrichment) (pipeline.Outcome, error) {
	c.committed()
	if c.commitErr != nil {
		return 0, c.commitErr
	}
	c.enriched = append(c.enriched, e)
	return pipeline.Applied, nil
}

func (c *fakeCatalog) Failed(_ wait.Deadline, f pipelinestore.Failed) (pipeline.Outcome, error) {
	c.failed = append(c.failed, f)
	return pipeline.Applied, c.failedErr
}

// governor records the steps a delivery asked for and runs them.
type governor struct {
	steps []work.Demand
	depth int
}

func (g *governor) Demands() states.DemandCatalog {
	return states.NewDemandCatalog(states.ToolSession{Threads: 2})
}

func (g *governor) Run(_ wait.Deadline, d work.Demand, fn func() error) error {
	g.steps = append(g.steps, d)
	g.depth++
	defer func() { g.depth-- }()
	return fn()
}

// fakeLumen answers every inference call with a script and counts them. A node
// offers every task but those away.
type fakeLumen struct {
	lumenops.Disabled
	embed    lumen.Embedding
	embedErr error
	species  lumen.Classification
	ocr      lumen.TextRegions
	faces    lumen.Faces
	calls    []string
	images   [][]byte
	spaces   []string
	away     []string
	// leaves is the task no node offers any more once it has been called.
	leaves string
}

func (l *fakeLumen) Available(task string) bool { return !slices.Contains(l.away, task) }

func (l *fakeLumen) EmbedImage(_ wait.Deadline, img lumen.EncodedImage, space string) (lumen.Embedding, error) {
	l.calls = append(l.calls, "embed")
	l.images = append(l.images, img.Bytes())
	l.spaces = append(l.spaces, space)
	if l.leaves != "" {
		l.away = append(l.away, l.leaves)
	}
	return l.embed, l.embedErr
}

func (l *fakeLumen) ClassifySpecies(_ wait.Deadline, img lumen.EncodedImage, topK int) (lumen.Classification, error) {
	l.calls = append(l.calls, "species")
	return l.species, nil
}

func (l *fakeLumen) OCR(_ wait.Deadline, _ lumen.EncodedImage) (lumen.TextRegions, error) {
	l.calls = append(l.calls, "ocr")
	return l.ocr, nil
}

func (l *fakeLumen) RecognizeFaces(_ wait.Deadline, _ lumen.EncodedImage) (lumen.Faces, error) {
	l.calls = append(l.calls, "faces")
	return l.faces, nil
}

// world is a Repository tree, the programs, and a service over a fake catalog.
type world struct {
	t            *testing.T
	fx           *repofstest.Fixture
	clk          *clock.Fake
	cat          *fakeCatalog
	gov          *governor
	svc          *ops.Service
	cfg          ops.Config
	lum          *fakeLumen
	fixtureBytes []byte
	// progs are the three programs the world's tools were made over.
	progs proc.Programs
}

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	return b
}

func newWorld(t *testing.T, mut ...func(*ops.Config)) *world {
	t.Helper()
	return newWorldOn(t, nil, mut...)
}

// newWorldOn is newWorld over a fixture made with opts (a real admitter, say).
func newWorldOn(t *testing.T, opts []repofstest.Option, mut ...func(*ops.Config)) *world {
	t.Helper()
	if err := vips.Start(nil); err != nil {
		t.Fatal(err)
	}
	fx := repofstest.New(t, "", "", opts...)
	clk := clock.NewFake(baseNow)
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: "exiftool", FFmpeg: "ffmpeg", FFprobe: "ffprobe"})
	if err != nil {
		t.Fatal(err)
	}
	ex := func(o exiftool.Options) *exiftool.Extractor {
		e, err := exiftool.New(progs.Exiftool, o)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	w := &world{t: t, progs: progs, fx: fx, clk: clk, cat: &fakeCatalog{gate: compose.Gated{Class: pipeline.Background}}, gov: &governor{}, lum: &fakeLumen{}}
	w.cat.gate.Gate = pipeline.Run
	w.cat.derived = map[pipeline.ThumbnailSize]compose.Derived{}
	w.cat.gov = w.gov
	tools, err := ffmpeg.New(progs.FFmpeg, progs.FFprobe, ffmpeg.Options{Threads: 2, SoftwarePreset: "ultrafast"})
	if err != nil {
		t.Fatal(err)
	}
	w.cfg = ops.Config{
		Catalog: w.cat, Clock: clk, Reads: fx.Reads, Artifacts: fx.Gen.Artifacts, Admission: w.gov,
		FFmpeg: tools, Accel: ffmpeg.AccelNone,
		Metadata: ops.MetadataTools{
			Photo: ex(exiftool.Options{IncludeRaw: true}),
			Video: ex(exiftool.Options{FastMode: true, IncludeRaw: true}),
			Audio: ex(exiftool.Options{FastMode: true, IncludeRaw: true}),
		},
		Imaging: ops.Vips{}, Scratch: hostfs.Scratch{Dir: t.TempDir()}, Lumen: w.lum,
	}
	w.cfg.Log = slog.New(slog.NewTextHandler(testWriter{t}, nil))
	for _, m := range mut {
		m(&w.cfg)
	}
	w.svc = ops.New(w.cfg)
	return w
}

// put writes a fixture into the tree and makes it the source of the delivery.
func (w *world) put(name, fixtureName string, typ asset.Type, mime string) compose.Identity {
	w.t.Helper()
	return w.putBytes(name, fixture(w.t, fixtureName), typ, mime)
}

// putBytes is put with the bytes themselves; they stay in fixtureBytes.
func (w *world) putBytes(name string, data []byte, typ asset.Type, mime string) compose.Identity {
	w.t.Helper()
	w.fixtureBytes = data
	w.fx.Write(w.t, name, string(data), 0o644)
	w.cat.src = compose.Located{
		Asset: assetID, Owner: 2, Type: typ, OriginalFilename: name, MimeType: mime, Content: fence, Size: int64(len(data)),
		Places: []compose.Place{{Entry: id.Nth(11), Path: name, Repository: storagestore.Repo{Repository: storage.Repository{
			ID: w.fx.Repo.ID, Path: w.fx.Dir, Location: w.fx.Repo.Location, Rules: storage.VolumeRules{Case: "sensitive", Norm: "none"},
			Reachability: storage.ReachActive,
		}}}},
	}
	return compose.Identity{Asset: assetID, Fence: fence, Version: pipeline.Version, Desired: 1}
}

func (w *world) deliver(stage pipeline.Stage, i compose.Identity) work.Outcome {
	w.t.Helper()
	i.Stage = stage
	var reg *work.Registration
	for _, r := range w.svc.Registrations() {
		if r.Kind == ops.Kinds[stage] {
			r := r
			reg = &r
		}
	}
	if reg == nil {
		w.t.Fatalf("no route for %s", stage)
	}
	return reg.Handler(reg.Budget.Start(w.clk), work.Delivery{Kind: reg.Kind, Key: ops.Key(i), Attempt: 1})
}

// published reads an artifact back from the tree.
func (w *world) published(stage, name string) []byte {
	w.t.Helper()
	p, err := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: fence.String(), Stage: stage, PipelineVersion: pipeline.Version, Name: name})
	if err != nil {
		w.t.Fatal(err)
	}
	data, err := w.fx.Reads.ReadAll(w.fx.Repo, p, 0)
	if err != nil {
		w.t.Fatalf("artifact %s/%s: %v", stage, name, err)
	}
	return data
}

// testWriter sends the service's log to the test's, so a failure it recorded
// shows why.
type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) { w.t.Log(string(p)); return len(p), nil }

// longClip is the fixture clip repeated to eight seconds, made by ffmpeg.
func (w *world) longClip(t *testing.T) []byte {
	t.Helper()
	in, err := filepath.Abs(filepath.Join("testdata", "clip-a.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(t.TempDir(), "long.mp4")
	if _, err := proc.Run(wait.DeliveryTranscode.Start(w.clk), proc.Cmd{Program: w.progs.FFmpeg,
		Args: []string{"-stream_loop", "3", "-i", in, "-c", "copy", "-y", out}}, func([]byte) error { return nil }); err != nil {
		t.Fatalf("make the long clip: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
