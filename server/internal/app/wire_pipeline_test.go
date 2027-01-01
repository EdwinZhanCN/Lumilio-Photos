package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"lumilio.dev/server/internal/catalog"
	"lumilio.dev/server/internal/config"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/wait"
	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/native/exiftool"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/native/proc"
	"lumilio.dev/server/internal/native/proc/proctest"
	"lumilio.dev/server/internal/pipeline/ops"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/repofs/access"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// The pipeline service unit is wired at its batch, after the lumen wiring
// whose inference client it takes (amendment 454), and its schema is
// pipeline-core's, registered at batch 11.
func TestPipelineIsWiredAtItsBatch(t *testing.T) {
	requireSchema(t, "pipeline", 11, "asset_pipeline_state", "asset_pipeline_failures", "thumbnails")
	var pipeline, lumen = -1, -1
	for _, w := range sortedWirings() {
		switch w.Unit {
		case "pipeline-svc":
			pipeline = w.Batch
		case "lumen":
			lumen = w.Batch
		}
	}
	if pipeline != 20 || lumen < 0 || lumen >= pipeline {
		t.Errorf("pipeline-svc at batch %d, lumen at %d: the pipeline is wired at 20, after lumen", pipeline, lumen)
	}
}

func TestPipelineWiringNeedsTheInferenceClient(t *testing.T) {
	err := wirePipeline(&Gen{})
	if err == nil || !strings.Contains(err.Error(), "nothing provides ops.Client") {
		t.Fatalf("wirePipeline with no inference client = %v", err)
	}
}

// The wiring registers the four stage deliveries with the dispatcher and the
// one deriver source: a second registration of each route is refused, and the
// source is the unit's.
func TestPipelineWiringRegistersItsDeliveriesAndSource(t *testing.T) {
	clk := clock.NewFake(clock.System().Now())
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: "exiftool", FFmpeg: "ffmpeg", FFprobe: "ffprobe"})
	if err != nil {
		t.Fatal(err)
	}
	g := &Gen{
		Clock: clk, Programs: progs, Catalog: &catalog.Catalog{}, FS: &repofs.Generation{},
		Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: work.NewLedger(clk), Workers: 1}),
	}
	if err := Provide[lumenops.Client](g, lumenops.Disabled{Clock: clk}); err != nil {
		t.Fatal(err)
	}
	if err := wirePipeline(g); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{ops.KindAnalyze, ops.KindDerivatives, ops.KindTranscode, ops.KindEnrich} {
		if err := g.Dispatcher.Register(work.Registration{Kind: kind, Handler: func(_ wait.Deadline, _ work.Delivery) work.Outcome { return work.Done() }}); err == nil {
			t.Errorf("%s was not registered by the wiring", kind)
		}
	}
	if len(g.sources) != 1 || g.sources[0].Name != "asset-stages" || g.sources[0].Read == nil {
		t.Errorf("sources = %+v, want the one stage source", g.sources)
	}
	if len(g.loops) != 0 || len(g.steps) != 0 {
		t.Errorf("the unit adds no loop and no startup step: %d, %d", len(g.loops), len(g.steps))
	}
	if len(g.repairs) != 1 || g.repairs[0].Name != "stack-detection" || g.repairs[0].Write == nil {
		t.Errorf("repairs = %+v, want the one stack-detection repair", g.repairs)
	}
}

type fixedClassifier struct{}

func (fixedClassifier) Classify(wait.Deadline, []float32, string) ([]search.AITag, error) {
	return nil, nil
}

// fakePrograms are three scripts that write their arguments to <script>.args
// and print what the test gave them.
func fakePrograms(t *testing.T, exiftoolOut string) (proc.Programs, map[string]string) {
	t.Helper()
	dir := t.TempDir()
	paths, commands := map[string]string{}, map[string]string{}
	body := map[string]string{"exiftool": "cat >/dev/null; printf '%s' '" + exiftoolOut + "'", "ffmpeg": "", "ffprobe": ""}
	for name, b := range body {
		paths[name] = filepath.Join(dir, name)
		commands[name] = proctest.Script(t, paths[name], "printf '%s\\n' \"$@\" > \"$0.args\"\n"+b)
	}
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: commands["exiftool"], FFmpeg: commands["ffmpeg"], FFprobe: commands["ffprobe"]})
	if err != nil {
		t.Fatal(err)
	}
	return progs, paths
}

func argsOf(t *testing.T, script string) string {
	t.Helper()
	b, err := os.ReadFile(script + ".args")
	if err != nil {
		t.Fatalf("the program was not run: %v", err)
	}
	return strings.ReplaceAll(strings.TrimSpace(string(b)), "\n", " ")
}

// The configuration the wiring hands the operations is the generation's and
// the manifest's: a value passed through wrongly is a test failure, not a
// silent loss of behaviour.
func TestPipelineWiringPassesTheGenerationsValuesThrough(t *testing.T) {
	clk := clock.NewFake(clock.System().Now())
	progs, paths := fakePrograms(t, `[{"SourceFile":"-","ImageWidth":8,"ImageHeight":8,"Duration":"1.5 s","SampleRate":"44100"}]`)
	coord := access.New(clk)
	gov, err := work.NewGovernor(clk, states.Budget{Capacity: states.Resources{CPU: 2, MemoryBytes: 1 << 30}, MacroWorkers: 1, MaxWaiting: 4, Tools: states.ToolSession{Threads: 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := &Gen{
		Clock: clk, Programs: progs, Catalog: &catalog.Catalog{}, FS: &repofs.Generation{}, Coordinator: coord, Governor: gov,
		Accel:  ffmpeg.AccelNVENC,
		Config: config.Config{Execution: config.ExecutionConfig{FFmpegThreads: 5, FFmpegSoftwarePreset: "slow"}},
	}
	cfg, err := pipelineConfig(g, lumenops.Disabled{Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Admission != ops.Admission(gov) {
		t.Error("the admission is not the generation's governor")
	}
	if cfg.Clock != g.Clock || cfg.Reads != ops.Files(g.Reads) || cfg.Artifacts != ops.Artifacts(g.FS.Artifacts) {
		t.Error("the clock, the reads or the artifact writer is not the generation's")
	}
	if cfg.Stamper == (access.Stamper{}) || cfg.Stamper != coord.Stamper() || cfg.Stamper == access.New(clk).Stamper() {
		t.Error("the stamper is not the generation's coordinator's")
	}
	if cfg.Accel != ffmpeg.AccelNVENC {
		t.Errorf("accel %q, want the generation's", cfg.Accel)
	}
	if cfg.Scratch != (hostfs.Scratch{}) || cfg.Imaging == nil || cfg.Lumen == nil || cfg.Catalog == nil {
		t.Errorf("scratch %+v, imaging %v, lumen %v, catalog %v", cfg.Scratch, cfg.Imaging, cfg.Lumen, cfg.Catalog)
	}

	// ffmpeg: the manifest's threads and preset
	dl := wait.DeliveryTranscode.Start(clk)
	if err := ffmpeg.SemanticFrame(dl, cfg.FFmpeg, "in.mp4", "out.jpg", 0); err != nil {
		t.Fatal(err)
	}
	if got := argsOf(t, paths["ffmpeg"]); !strings.Contains(got, "-threads 5") {
		t.Errorf("ffmpeg threads: %s", got)
	}
	if err := ffmpeg.TranscodeVideo(dl, cfg.FFmpeg, "in.mp4", "out.mp4", "scale=-2:480", 640, 480, ffmpeg.AccelNone); err != nil {
		t.Fatal(err)
	}
	if got := argsOf(t, paths["ffmpeg"]); !strings.Contains(got, "-preset slow") || !strings.Contains(got, "-threads 5") {
		t.Errorf("ffmpeg preset and threads: %s", got)
	}

	// exiftool: the three extractors' modes, limits and raw output
	const gib = int64(1) << 30
	data := filepath.Join(t.TempDir(), "f.bin")
	if err := os.WriteFile(data, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		e     *exiftool.Extractor
		kind  exiftool.Kind
		fast  bool
		limit int64
	}{
		{"photo", cfg.Metadata.Photo, exiftool.KindPhoto, false, 2 * gib},
		{"video", cfg.Metadata.Video, exiftool.KindVideo, true, 20 * gib},
		{"audio", cfg.Metadata.Audio, exiftool.KindAudio, true, 2 * gib},
	} {
		args, err := tc.e.Args(tc.kind)
		if err != nil {
			t.Fatal(err)
		}
		if fast := strings.Contains(strings.Join(args, " "), "-fast"); fast != tc.fast {
			t.Errorf("%s: fast mode %v, want %v", tc.name, fast, tc.fast)
		}
		if _, err := tc.e.Extract(wait.DeliveryAnalyze.Start(clk), strings.NewReader(""), tc.kind, tc.limit+1, clk.Now()); !errors.Is(err, exiftool.ErrBadRequest) {
			t.Errorf("%s: a source of %d bytes is within the limit (%v), want the limit %d", tc.name, tc.limit+1, err, tc.limit)
		}
		if _, err := tc.e.Extract(wait.DeliveryAnalyze.Start(clk), strings.NewReader(""), tc.kind, tc.limit, clk.Now()); errors.Is(err, exiftool.ErrBadRequest) {
			t.Errorf("%s: a source of exactly the limit is refused: %v", tc.name, err)
		}
		res, err := exiftool.ExtractFile(wait.DeliveryAnalyze.Start(clk), tc.e, data, 1, tc.kind, clk.Now())
		if err != nil || len(res.Raw) == 0 {
			t.Errorf("%s: raw %q, %v: the extractor keeps the raw document", tc.name, res.Raw, err)
		}
	}
}

// The wiring provides its service for the classifier unit and registers the
// stack-detection repair; the service takes one classifier.
func TestPipelineWiringProvidesItsServiceForTheClassifier(t *testing.T) {
	clk := clock.NewFake(clock.System().Now())
	progs, _ := fakePrograms(t, "[]")
	gov, err := work.NewGovernor(clk, states.Budget{Capacity: states.Resources{CPU: 2, MemoryBytes: 1 << 30}, MacroWorkers: 1, MaxWaiting: 4, Tools: states.ToolSession{Threads: 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := &Gen{
		Clock: clk, Programs: progs, Catalog: &catalog.Catalog{}, FS: &repofs.Generation{}, Coordinator: access.New(clk), Governor: gov,
		Dispatcher: work.NewDispatcher(work.DispatcherConfig{Clock: clk, Ledger: work.NewLedger(clk), Workers: 1}),
	}
	if err := Provide[lumenops.Client](g, lumenops.Disabled{Clock: clk}); err != nil {
		t.Fatal(err)
	}
	if err := wirePipeline(g); err != nil {
		t.Fatal(err)
	}
	svc, err := Provided[*ops.Service](g)
	if err != nil || svc == nil {
		t.Fatalf("the classifier wiring finds %v, %v", svc, err)
	}
	if err := svc.RegisterClassifier(fixedClassifier{}); err != nil {
		t.Errorf("the classifier registration: %v", err)
	}
	if err := svc.RegisterClassifier(fixedClassifier{}); err == nil {
		t.Error("a second classifier was accepted")
	}
	if len(g.repairs) != 1 || g.repairs[0].Name != "stack-detection" {
		t.Errorf("repairs %+v", g.repairs)
	}
	if err := wirePipeline(g); err == nil {
		t.Error("a second wiring provided the service twice")
	}
}
