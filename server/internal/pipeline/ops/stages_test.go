package ops_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/proc"
	"lumilio.dev/server/internal/people"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/pipeline/ops"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// ---- a failed catalog commit ----

// A commit that fails (a writer's refusal, a transaction error, the settle
// mismatch) is not a failure of the Asset's stage: the delivery is retried and
// no failure is recorded (legacy: app/pipeline_failure.go:37-38,
// ingest/commit/typed_catalog.go:12-31).
func TestAFailedCatalogCommitIsRetriedAndRecordsNoFailure(t *testing.T) {
	for _, tc := range []struct {
		name  string
		stage pipeline.Stage
		put   func(w *world) compose.Identity
	}{
		{"analyze", pipeline.Analyze, func(w *world) compose.Identity { return w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg") }},
		{"analyze of a changed file", pipeline.Analyze, func(w *world) compose.Identity {
			i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
			w.cat.src.Size++
			return i
		}},
		{"derivatives", pipeline.Derivatives, func(w *world) compose.Identity { return w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg") }},
		{"transcode", pipeline.Transcode, func(w *world) compose.Identity {
			return w.put("track-03.mp3", "track-03.mp3", asset.Audio, "audio/mpeg")
		}},
		{"transcode of a photo", pipeline.Transcode, func(w *world) compose.Identity { return w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg") }},
		{"enrich", pipeline.Enrich, func(w *world) compose.Identity {
			i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
			w.withDerivatives(t)
			return i
		}},
	} {
		w := newWorld(t)
		i := tc.put(w)
		w.cat.commitErr = errors.New("the writer refused")
		got := w.deliver(tc.stage, i)
		// Outcome's fields are private: compare it field by field with a Retry,
		// whose error is the commit failure (so it is not comparable by ==).
		if !isRetry(got) {
			t.Errorf("%s: %+v, want work.Retry", tc.name, got)
		}
		if len(w.cat.failed) != 0 {
			t.Errorf("%s: a failed commit recorded %d failures of the Asset", tc.name, len(w.cat.failed))
		}
		if len(w.cat.commitDepth) == 0 {
			t.Errorf("%s: no commit was tried", tc.name)
		}
	}
}

// A face apply the fence of a running people rebuild refuses is no commit
// failure: the delivery snoozes BusySnooze without spending an attempt, and no
// failure is recorded (DESIGN 6.6; amendment 004: "refused and snoozed (5 s,
// again and again)"; queue-job E6).
func TestAFaceApplyRefusedByARebuildFenceSnoozesAndRecordsNoFailure(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.commitErr = fmt.Errorf("store face result: %w", people.ErrRebuildRunning)
	if got := w.deliver(pipeline.Enrich, i); got != work.Snooze(5*time.Second) {
		t.Errorf("a fenced face apply: %+v, want a snooze of the BusySnooze budget", got)
	}
	if len(w.cat.failed) != 0 {
		t.Errorf("a fenced face apply recorded %d failures of the Asset", len(w.cat.failed))
	}
	if len(w.cat.commitDepth) == 0 {
		t.Error("no commit was tried")
	}
}

// A face result whose Asset has no file any more is of a source that has gone:
// the delivery ends stale, with no retry and no failure of the Asset.
func TestAFaceApplyOfAnAssetWithNoFileLeftIsStale(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.commitErr = fmt.Errorf("store face result: %w", people.ErrNoActiveLocation)
	if got := w.deliver(pipeline.Enrich, i); got != work.Stale() {
		t.Errorf("a face apply with no file left: %+v, want stale", got)
	}
	if len(w.cat.failed) != 0 || len(w.cat.commitDepth) == 0 {
		t.Errorf("%d failures recorded, %d commits tried", len(w.cat.failed), len(w.cat.commitDepth))
	}
}

// isRetry is whether o is exactly work.Retry(err) for some error: the result,
// delay and continuation flag of a Retry, and an error.
func isRetry(o work.Outcome) bool {
	want := reflect.ValueOf(work.Retry(errors.New("x")))
	got := reflect.ValueOf(o)
	if got.FieldByName("result").Uint() != want.FieldByName("result").Uint() ||
		got.FieldByName("delay").Int() != want.FieldByName("delay").Int() ||
		got.FieldByName("more").Bool() != want.FieldByName("more").Bool() {
		return false
	}
	return !got.FieldByName("err").IsNil()
}

// ---- analyze ----

// failReads refuses to read a file whole: the original is streamed to exiftool,
// whatever its kind and size.
type failReads struct {
	ops.Files
	t *testing.T
}

func (f failReads) ReadAll(_ repofs.Repo, p repofs.Path, _ int64) ([]byte, error) {
	f.t.Errorf("the original %v was read whole", p)
	return nil, errors.New("read whole")
}

func TestAnalyzeStreamsTheOriginalOfEveryKind(t *testing.T) {
	w := newWorld(t, func(c *ops.Config) { c.Reads = failReads{c.Reads, t} })
	for _, tc := range []struct {
		name, fixture string
		typ           asset.Type
		mime          string
	}{
		{"a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg"},
		{"c.mp4", "clip-a.mp4", asset.Video, "video/mp4"},
		{"t.mp3", "track-03.mp3", asset.Audio, "audio/mpeg"},
	} {
		w.cat.analysed = nil
		i := w.put(tc.name, tc.fixture, tc.typ, tc.mime)
		if got := w.deliver(pipeline.Analyze, i); got != work.Done() || len(w.cat.analysed) != 1 {
			t.Errorf("%s: %v, failures %+v", tc.name, got, w.cat.failed)
		}
	}
}

// A photo has its colours when its metadata is read, before any thumbnail; a
// video and an artwork have theirs with the thumbnail; a file that gives none
// still succeeds.
func TestColoursComeWithTheMetadataOfAPhotoAndTheThumbnailOfAVideo(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	if got := w.deliver(pipeline.Analyze, i); got != work.Done() || len(w.cat.analysed) != 1 {
		t.Fatalf("analyze: %v", got)
	}
	early := w.cat.analysed[0].Extracted.Colors
	if early == nil {
		t.Fatal("a photo has no colours")
	}
	if column := early.Column(); asset.ParseColors(&column) == nil {
		t.Errorf("a photo's colours do not read back: %+v", early)
	}
	w.cat.derivedOut = nil
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() || len(w.cat.derivedOut) != 1 || w.cat.derivedOut[0].Colors == nil {
		t.Errorf("a photo's derivatives: %v %+v", got, w.cat.derivedOut)
	}

	w = newWorld(t)
	i = w.put("c.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	if got := w.deliver(pipeline.Analyze, i); got != work.Done() || w.cat.analysed[0].Extracted.Colors != nil {
		t.Errorf("a video's metadata: %v %+v", got, w.cat.analysed)
	}
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() || len(w.cat.derivedOut) != 1 || w.cat.derivedOut[0].Colors == nil {
		t.Errorf("a video's derivatives: %v %+v", got, w.cat.derivedOut)
	}

	// The name says RAW, the file is none: no preview to read, no failure.
	w = newWorld(t)
	i = w.put("a.cr2", "photo-a.jpg", asset.Photo, "image/x-canon-cr2")
	if got := w.deliver(pipeline.Analyze, i); got != work.Done() || len(w.cat.analysed) != 1 {
		t.Errorf("a RAW file with no preview: %v, failures %+v", got, w.cat.failed)
	}
}

// K4: the original is not the size of its content. The stage is acknowledged
// without metadata and without the stack apply (legacy: pipeline_runtime.go:272-291).
func TestAnalyzeOfAChangedFileAcknowledgesWithoutMetadata(t *testing.T) {
	for _, tc := range []struct {
		name  string
		delta int64
	}{{"larger content", 1}, {"smaller content", -1}} {
		w := newWorld(t)
		i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
		w.cat.src.Size += tc.delta
		if got := w.deliver(pipeline.Analyze, i); got != work.Done() {
			t.Fatalf("%s: %v", tc.name, got)
		}
		if len(w.cat.unread) != 1 || w.cat.unread[0].Stage != pipeline.Analyze || len(w.cat.analysed) != 0 || len(w.cat.failed) != 0 {
			t.Errorf("%s: acknowledged %v, metadata %d, failures %d", tc.name, w.cat.unread, len(w.cat.analysed), len(w.cat.failed))
		}
	}
}

// ---- derivatives and transcode: K4 snoozes ----

func TestAChangedFileSnoozesTheDeriverIdleIntervalInDerivativesAndTranscode(t *testing.T) {
	for _, tc := range []struct {
		stage pipeline.Stage
		name  string
		fx    string
		typ   asset.Type
	}{
		{pipeline.Derivatives, "a.jpg", "photo-a.jpg", asset.Photo},
		{pipeline.Derivatives, "c.mp4", "clip-a.mp4", asset.Video},
		{pipeline.Transcode, "c.mp4", "clip-a.mp4", asset.Video},
		{pipeline.Transcode, "t.mp3", "track-03.mp3", asset.Audio},
	} {
		w := newWorld(t)
		i := w.put(tc.name, tc.fx, tc.typ, "x/y")
		w.cat.src.Size++
		if got := w.deliver(tc.stage, i); got != work.Snooze(30*time.Second) {
			t.Errorf("%s %s: %v, want the DeriverIdle snooze", tc.stage, tc.name, got)
		}
		if len(w.cat.failed)+len(w.cat.derivedOut)+len(w.cat.transcoded)+len(w.cat.commitDepth) != 0 {
			t.Errorf("%s %s: wrote something", tc.stage, tc.name)
		}
	}
}

// ---- transcode: a name already taken is adopted whatever its bytes (amendment 463) ----

func TestATranscodeAdoptsAWebVersionOfOtherBytes(t *testing.T) {
	for _, tc := range []struct {
		name, fx, art string
		typ           asset.Type
	}{
		{"c.mp4", "clip-a.mp4", "web.mp4", asset.Video},     // the original is the web version: PublishCopy
		{"t.flac", "track-02.flac", "web.mp3", asset.Audio}, // an ffmpeg output: PublishFile
	} {
		w := newWorld(t)
		var i compose.Identity
		if tc.fx == "" {
			i = w.putBytes(tc.name, w.webMP3(t), tc.typ, "x/y")
		} else {
			i = w.put(tc.name, tc.fx, tc.typ, "x/y")
		}
		other := []byte("a leftover of a run that crashed, other bytes")
		id := repofs.ArtifactID{SourceFence: fence.String(), Stage: "transcode", PipelineVersion: pipeline.Version, Name: tc.art}
		if _, err := w.fx.Gen.Artifacts.Publish(w.fx.Repo, id, other); err != nil {
			t.Fatal(err)
		}
		if got := w.deliver(pipeline.Transcode, i); got != work.Done() || len(w.cat.transcoded) != 1 || len(w.cat.failed) != 0 {
			t.Errorf("%s: %v, failures %+v: the taken name is adopted and the stage acknowledged", tc.art, got, w.cat.failed)
		}
		if got := w.published("transcode", tc.art); !bytes.Equal(got, other) {
			t.Errorf("%s: the file at the identity changed (%d bytes)", tc.art, len(got))
		}
	}
}

// webMP3 is an MP3 at 192 kbit/s, which is its own web version.
func (w *world) webMP3(t *testing.T) []byte {
	t.Helper()
	out := filepath.Join(t.TempDir(), "w.mp3")
	if _, err := proc.Run(wait.DeliveryTranscode.Start(w.clk), proc.Cmd{Program: w.progs.FFmpeg,
		Args: []string{"-f", "lavfi", "-i", "sine=frequency=440:duration=2", "-b:a", "192k", "-y", out}}, func([]byte) error { return nil }); err != nil {
		t.Fatalf("make the mp3: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A copied original is the original's bytes, published from disk.
func TestATranscodeOfAWebAudioPublishesTheOriginalsBytes(t *testing.T) {
	w := newWorld(t)
	i := w.putBytes("w.mp3", w.webMP3(t), asset.Audio, "audio/mpeg")
	orig := w.fixtureBytes
	if got := w.deliver(pipeline.Transcode, i); got != work.Done() {
		t.Fatalf("%v, failures %+v", got, w.cat.failed)
	}
	if got := w.published("transcode", "web.mp3"); !bytes.Equal(got, orig) {
		t.Errorf("web.mp3 is not the original: %d bytes, want %d", len(got), len(orig))
	}
}

// ---- enrich: K5 ----

// A derivative row of another identity is not read: the part has no result and
// the stage is acknowledged with the parts it has (legacy: enrichmentDependencyError).
func TestEnrichSkipsAPartWhoseDerivativeIsOfAnotherIdentity(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.thumbErr = compose.ErrStale
	w.cat.ml = allOn()
	w.cat.inBio = true
	w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "s"}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 || len(w.cat.failed) != 0 {
		t.Fatalf("%v, failures %+v, commits %d", got, w.cat.failed, len(w.cat.enriched))
	}
	e := w.cat.enriched[0]
	if e.PHash != nil || e.Semantic != nil || e.OCR != nil || e.Faces != nil || e.Tags != nil || len(w.lum.calls) != 0 {
		t.Errorf("parts of a derivative that is not the stage's: %+v, node calls %v", e, w.lum.calls)
	}
	// A skipped BioCLIP part clears the predictions as the old runner did
	// (output.Species = &SpeciesResult{Predictions: nil}, a non-nil part).
	if e.Species == nil || len(*e.Species) != 0 {
		t.Errorf("species %v: a skipped BioCLIP part is an empty, non-nil part", e.Species)
	}
}

// The row of the small thumbnail is another content's: no perceptual hash, and
// the parts that read the medium one run (amendment 462 point 8, K5).
func TestEnrichWithoutASmallDerivativeOfItsIdentityHasNoPHash(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.staleSmall = true
	w.cat.ml = settings.ML{SemanticEnabled: true}
	w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "s"}
	w.cat.inBio = true
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 || len(w.cat.failed) != 0 {
		t.Fatalf("%v, failures %+v", got, w.cat.failed)
	}
	if e := w.cat.enriched[0]; e.PHash != nil || e.Semantic == nil {
		t.Errorf("phash %+v, semantic %+v", e.PHash, e.Semantic)
	}
}

// repofs.ErrSourceChanged (the original changed between the verify and the
// copy) is K4 as well.
type changingArtifacts struct{ ops.Artifacts }

func (changingArtifacts) PublishCopy(repofs.Repo, repofs.ArtifactID, repofs.Path, int64) (bool, error) {
	return false, repofs.ErrSourceChanged
}

func TestACopyOfAChangedOriginalSnoozesLikeAChangedFile(t *testing.T) {
	w := newWorld(t, func(c *ops.Config) { c.Artifacts = changingArtifacts{c.Artifacts} })
	i := w.putBytes("w.mp3", w.webMP3(t), asset.Audio, "audio/mpeg")
	if got := w.deliver(pipeline.Transcode, i); got != work.Snooze(30*time.Second) || len(w.cat.failed) != 0 || len(w.cat.transcoded) != 0 {
		t.Errorf("%v, failures %d, commits %d", got, len(w.cat.failed), len(w.cat.transcoded))
	}
}

// ---- enrich: a video ----

func (w *world) publishWebVideo(t *testing.T) {
	t.Helper()
	long := w.longClip(t)
	if _, err := w.fx.Gen.Artifacts.Publish(w.fx.Repo, repofs.ArtifactID{SourceFence: fence.String(), Stage: "transcode", PipelineVersion: pipeline.Version, Name: "web.mp4"}, long); err != nil {
		t.Fatal(err)
	}
}

// A catalog with no duration for the video: the web version is probed for it
// and the frames are taken (legacy: processors/video_frames_task.go:125-134).
func TestEnrichAVideoWithNoDurationProbesTheWebVersion(t *testing.T) {
	for name, dur := range map[string]*float64{"nil": nil, "zero": new(float64)} {
		w := newWorld(t)
		i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
		w.cat.src.Duration = dur
		w.publishWebVideo(t)
		w.cat.ml = settings.ML{SemanticEnabled: true, VideoSemanticEnabled: true, VideoMaxFrames: 3}
		w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "siglip"}
		if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 || len(w.cat.failed) != 0 {
			t.Fatalf("%s: %v, failures %+v", name, got, w.cat.failed)
		}
		if f := w.cat.enriched[0].Frames; f == nil || len(f.Frames) == 0 || len(f.Frames) > 3 {
			t.Errorf("%s: frames %+v", name, f)
		}
	}
}

// spyFFmpeg is an ffmpeg that logs its arguments and answers a scene detection
// with the given showinfo lines, and is the real one for everything else.
func spyFFmpeg(t *testing.T, accel ffmpeg.Accel, showinfo string) (func(*ops.Config), string) {
	t.Helper()
	dir := t.TempDir()
	log, script, info := filepath.Join(dir, "calls"), filepath.Join(dir, "ffmpeg"), filepath.Join(dir, "showinfo")
	if err := os.WriteFile(info, []byte(showinfo), 0o644); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$*\" >> %q\ncase \"$*\" in *showinfo*) cat %q >&2; exit 0;; esac\nexec ffmpeg \"$@\"\n", log, info)
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	progs, err := proc.NewPrograms(proc.Commands{Exiftool: "exiftool", FFmpeg: script, FFprobe: "ffprobe"})
	if err != nil {
		t.Fatal(err)
	}
	tools, err := ffmpeg.New(progs.FFmpeg, progs.FFprobe, ffmpeg.Options{Threads: 2, SoftwarePreset: "ultrafast"})
	if err != nil {
		t.Fatal(err)
	}
	return func(c *ops.Config) { c.FFmpeg, c.Accel = tools, accel }, log
}

func spyCalls(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// The semantic frames are ffmpeg.SemanticFrame (no hardware acceleration, no
// scale; legacy: video_semantic_frames.go:160-176) at the scene cuts the
// detector found (:209-275).
func TestSemanticFramesAreTheOldFramesAtTheSceneCuts(t *testing.T) {
	mut, log := spyFFmpeg(t, ffmpeg.AccelVAAPI, "[Parsed_showinfo_1 @ 0x1] n:0 pts:1 pts_time:2.0 pos:1\n[Parsed_showinfo_1 @ 0x1] n:1 pts:2 pts_time:5.25 pos:2")
	w := newWorld(t, mut)
	i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	dur := 8.0
	w.cat.src.Duration = &dur
	w.publishWebVideo(t)
	w.cat.ml = settings.ML{SemanticEnabled: true, VideoSemanticEnabled: true, VideoMaxFrames: 3}
	w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "siglip"}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 {
		t.Fatalf("%v, failures %+v", got, w.cat.failed)
	}
	f := w.cat.enriched[0].Frames
	if f == nil || len(f.Frames) != 2 || f.Frames[0].TsMs != 2000 || f.Frames[1].TsMs != 5250 {
		t.Fatalf("frames %+v, want the two cuts", f)
	}
	var scene, frames int
	for _, c := range spyCalls(t, log) {
		switch {
		case strings.Contains(c, "showinfo"):
			scene++
			if !strings.Contains(c, "select='gt(scene,") {
				t.Errorf("scene run: %s", c)
			}
		case strings.Contains(c, "-frames:v 1"):
			frames++
			if strings.Contains(c, "hwaccel") || strings.Contains(c, "scale") || strings.Contains(c, "vaapi") || !strings.Contains(c, "-ss 00:00:0") || !strings.Contains(c, "-q:v 2 -f image2 -y -threads 2") {
				t.Errorf("a semantic frame is the old one: %s", c)
			}
		}
	}
	if scene != 1 || frames != 2 {
		t.Errorf("%d scene runs, %d frames", scene, frames)
	}
}

// No cuts (an empty list, as well as a nil one) is the evenly spaced frames.
func TestSceneDetectionThatFindsNoCutIsTheEvenFrames(t *testing.T) {
	mut, _ := spyFFmpeg(t, ffmpeg.AccelNone, "")
	w := newWorld(t, mut)
	i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	dur := 8.0
	w.cat.src.Duration = &dur
	w.publishWebVideo(t)
	w.cat.ml = settings.ML{SemanticEnabled: true, VideoSemanticEnabled: true, VideoMaxFrames: 3}
	w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "siglip"}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 {
		t.Fatalf("%v, failures %+v", got, w.cat.failed)
	}
	f := w.cat.enriched[0].Frames
	if f == nil || len(f.Frames) != 3 || f.Frames[0].TsMs != 1333 || f.Frames[1].TsMs != 4000 || f.Frames[2].TsMs != 6667 {
		t.Errorf("frames %+v, want three evenly spaced", f)
	}
}

// ---- the steps of the old demand catalogue ----

func (w *world) demand(step states.Step, media states.MediaType) states.Resources {
	w.t.Helper()
	r, err := w.gov.Demands().Demand(step, media)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

func (w *world) wantSteps(name string, want ...states.Resources) {
	w.t.Helper()
	var got []states.Resources
	for _, s := range w.gov.steps {
		got = append(got, s.Resources)
	}
	if len(got) != len(want) {
		w.t.Errorf("%s: %d steps %+v, want %d", name, len(got), got, len(want))
		return
	}
	for k := range want {
		if got[k] != want[k] {
			w.t.Errorf("%s: step %d is %+v, want %+v", name, k, got[k], want[k])
		}
	}
}

// OCR and faces run on the semantic demand, the zero-shot tags on the OCR
// demand (legacy: pipeline_runtime.go:140-153).
func TestTheStepsOfAnEnrichmentAreTheOldDemands(t *testing.T) {
	w := newWorld(t)
	if err := w.svc.RegisterClassifier(&fixedClassifier{}); err != nil {
		t.Fatal(err)
	}
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.ml = allOn()
	w.cat.inBio = true
	w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "s"}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() {
		t.Fatalf("%v, failures %+v", got, w.cat.failed)
	}
	sem := w.demand(states.StepEnrichComputeSemantic, states.MediaPhoto)
	w.wantSteps("enrich", w.demand(states.StepEnrichComputePHash, states.MediaPhoto), sem,
		w.demand(states.StepEnrichComputeBioClip, states.MediaPhoto), sem /* OCR */, sem /* faces */, w.demand(states.StepEnrichComputeOCR, states.MediaPhoto), /* zero-shot */
		w.demand(states.StepEnrichPublish, states.MediaUnknown))
	if sem == w.demand(states.StepEnrichComputeOCR, states.MediaPhoto) {
		t.Error("the two demands are one: the test tells nothing")
	}
	if w.cat.commitDepth[0] != true {
		t.Error("the enrichment's commit runs in its publish step")
	}
}

func TestTheStepsOfTheOtherStagesAreTheOldDemands(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.deliver(pipeline.Analyze, i)
	w.wantSteps("analyze of a photo", w.demand(states.StepAnalyzeColors, states.MediaPhoto), w.demand(states.StepAnalyzeCompute, states.MediaUnknown))

	w = newWorld(t)
	i = w.put("c.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	w.deliver(pipeline.Analyze, i)
	w.wantSteps("analyze of a video", w.demand(states.StepAnalyzeCompute, states.MediaUnknown))

	w = newWorld(t)
	i = w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.deliver(pipeline.Derivatives, i)
	w.wantSteps("derivatives of a photo", w.demand(states.StepDerivativesLoad, states.MediaUnknown),
		w.demand(states.StepDerivativesComputeThumb, states.MediaPhoto), w.demand(states.StepDerivativesPublish, states.MediaPhoto))

	w = newWorld(t)
	i = w.put("c.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	w.deliver(pipeline.Derivatives, i)
	w.wantSteps("derivatives of a video", w.demand(states.StepDerivativesLoad, states.MediaUnknown),
		w.demand(states.StepDerivativesComputeVideoFrame, states.MediaVideo), w.demand(states.StepDerivativesComputeScale, states.MediaVideo),
		w.demand(states.StepDerivativesPublish, states.MediaVideo))

	w = newWorld(t)
	i = w.put("t.mp3", "track-03.mp3", asset.Audio, "audio/mpeg")
	w.deliver(pipeline.Derivatives, i)
	w.wantSteps("derivatives of an audio", w.demand(states.StepDerivativesLoad, states.MediaUnknown),
		w.demand(states.StepDerivativesComputeVideoFrame, states.MediaAudio), w.demand(states.StepDerivativesComputeScale, states.MediaAudio),
		w.demand(states.StepDerivativesPublish, states.MediaAudio))

	w = newWorld(t)
	i = w.put("c.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	w.deliver(pipeline.Transcode, i)
	w.wantSteps("transcode", w.demand(states.StepTranscodeLoad, states.MediaVideo), w.demand(states.StepTranscodeCompute, states.MediaVideo),
		w.demand(states.StepTranscodePublish, states.MediaVideo))
}

// The commits of analyze, derivatives and transcode run inside a step, as the
// old server ran them.
func TestTheCommitsRunInsideAStep(t *testing.T) {
	for _, tc := range []struct {
		stage pipeline.Stage
		name  string
		fx    string
		typ   asset.Type
	}{
		{pipeline.Analyze, "a.jpg", "photo-a.jpg", asset.Photo}, {pipeline.Derivatives, "a.jpg", "photo-a.jpg", asset.Photo},
		{pipeline.Transcode, "t.mp3", "track-03.mp3", asset.Audio},
	} {
		w := newWorld(t)
		i := w.put(tc.name, tc.fx, tc.typ, "x/y")
		if got := w.deliver(tc.stage, i); got != work.Done() || len(w.cat.commitDepth) != 1 || !w.cat.commitDepth[0] {
			t.Errorf("%s: %v, commits in a step: %v", tc.stage, got, w.cat.commitDepth)
		}
	}
}

var _ = wait.Deadline{}
