package ops_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
	"testing/quick"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/clock"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/lumen"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/native/vips"
	"lumilio.dev/server/internal/people"
	peoplestore "lumilio.dev/server/internal/people/store"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/pipeline/ops"
	pipelinestore "lumilio.dev/server/internal/pipeline/store"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/search"
	"lumilio.dev/server/internal/settings"
	"lumilio.dev/server/internal/species"
	storagestore "lumilio.dev/server/internal/storage/store"
	"lumilio.dev/server/internal/work"
	"lumilio.dev/server/internal/work/states"
)

// ---- the arguments of a delivery ----

func TestKeyRoundTripsAndRefusesWhatIsNotAnIdentity(t *testing.T) {
	err := quick.Check(func(a, f uint64, desired uint16) bool {
		i := compose.Identity{Asset: id.Nth(a%1000 + 1), Fence: id.Nth(f%1000 + 1), Stage: pipeline.Enrich, Version: pipeline.Version, Desired: int64(desired) + 1}
		got, err := ops.ParseKey(pipeline.Enrich, ops.Key(i))
		return err == nil && got == i
	}, nil)
	if err != nil {
		t.Error(err)
	}
	good := ops.Key(compose.Identity{Asset: assetID, Fence: fence, Version: pipeline.Version, Desired: 3})
	for name, key := range map[string]string{
		"empty": "", "three parts": assetID.String() + ":" + fence.String() + ":3", "bad asset": "x:" + fence.String() + ":asset-v1:3",
		"bad fence": assetID.String() + ":x:asset-v1:3", "no version": assetID.String() + ":" + fence.String() + "::3",
		"generation zero": assetID.String() + ":" + fence.String() + ":asset-v1:0", "generation text": assetID.String() + ":" + fence.String() + ":asset-v1:n",
		"five parts": good + ":x", "nil asset": id.ID{}.String() + ":" + fence.String() + ":asset-v1:3",
	} {
		if _, err := ops.ParseKey(pipeline.Analyze, key); !errors.Is(err, ops.ErrKey) {
			t.Errorf("%s: %v, want ErrKey", name, err)
		}
	}
}

func TestEveryStageHasItsOwnKind(t *testing.T) {
	seen := map[string]bool{}
	for _, s := range pipeline.Stages {
		k, ok := ops.Kinds[s]
		if !ok || !states.KnownRoute(k, "") || seen[k] {
			t.Errorf("stage %s: kind %q known=%v repeated=%v", s, k, ok, seen[k])
		}
		seen[k] = true
	}
}

func TestRegistrationsAreTheFourRoutesWithTheirBudgets(t *testing.T) {
	w := newWorld(t)
	want := map[string]string{ops.KindAnalyze: "DeliveryAnalyze", ops.KindDerivatives: "DeliveryDerivatives", ops.KindTranscode: "DeliveryTranscode", ops.KindEnrich: "DeliveryEnrich"}
	regs := w.svc.Registrations()
	if len(regs) != 4 {
		t.Fatalf("%d registrations", len(regs))
	}
	for _, r := range regs {
		if r.Group != "" || r.Handler == nil || want[r.Kind] != r.Budget.Name() {
			t.Errorf("route %s/%q: budget %s", r.Kind, r.Group, r.Budget.Name())
		}
		delete(want, r.Kind)
	}
	if len(want) != 0 {
		t.Errorf("routes missing: %v", want)
	}
}

func TestPlanOfAsksForTheStagesInTheirClassAndRank(t *testing.T) {
	soon := baseNow.Add(time.Minute)
	got := ops.PlanOf(pipelinestore.DuePlan{
		Stages: []pipelinestore.DueStage{
			{Identity: pipelinestore.Identity{Asset: assetID, Fence: fence, Stage: pipeline.Analyze, Version: pipeline.Version, Desired: 1}, Class: pipeline.Interactive, Rank: 0},
			{Identity: pipelinestore.Identity{Asset: assetID, Fence: fence, Stage: pipeline.Transcode, Version: pipeline.Version, Desired: 2}, Class: pipeline.Maintenance, Rank: 1},
		},
		Next: soon,
	})
	if len(got.Due) != 2 || got.Next != soon {
		t.Fatalf("plan %+v", got)
	}
	a, b := got.Due[0], got.Due[1]
	if a.Kind != ops.KindAnalyze || a.Priority != states.Interactive || a.Rank != 0 || b.Kind != ops.KindTranscode || b.Priority != states.Maintenance || b.Rank != 1 {
		t.Errorf("inserts %+v %+v", a, b)
	}
	if i, err := ops.ParseKey(pipeline.Transcode, b.Key); err != nil || i.Desired != 2 {
		t.Errorf("key %q: %+v, %v", b.Key, i, err)
	}
}

// ---- the gate and the end of a delivery ----

func TestTheGateDecidesWhatADeliveryDoes(t *testing.T) {
	retry := baseNow.Add(15 * time.Second)
	for _, tc := range []struct {
		name string
		gate compose.Gated
		want work.Outcome
	}{
		{"not executable", compose.Gated{Execution: pipelinestore.Execution{Gate: pipeline.Skip}}, work.Stale()},
		{"backing off", compose.Gated{Execution: pipelinestore.Execution{Gate: pipeline.Wait, RetryAfter: retry}}, work.Snooze(15 * time.Second)},
		{"cooldown already over", compose.Gated{Execution: pipelinestore.Execution{Gate: pipeline.Wait, RetryAfter: baseNow.Add(-time.Second)}}, work.Snooze(0)},
	} {
		w := newWorld(t)
		w.cat.gate = tc.gate
		w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
		if got := w.deliver(pipeline.Analyze, compose.Identity{Asset: assetID, Fence: fence, Version: pipeline.Version, Desired: 1}); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
		if len(w.cat.analysed) != 0 || len(w.gov.steps) != 0 {
			t.Errorf("%s: the work ran", tc.name)
		}
	}
	w := newWorld(t)
	reg := w.svc.Registrations()[0]
	if got := reg.Handler(reg.Budget.Start(w.clk), work.Delivery{Kind: reg.Kind, Key: "nonsense"}); got == work.Done() || got == work.Stale() || w.cat.gates != 0 {
		t.Errorf("a delivery with no identity: %v after %d gates; it must be cancelled before any read", got, w.cat.gates)
	}
}

func TestAFailureOfTheWorkIsRecordedAndTheDeliveryIsComplete(t *testing.T) {
	w := newWorld(t)
	w.cat.gate.Failures = 2
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.cat.ml = settings.ML{SemanticEnabled: true}
	got := w.deliver(pipeline.Enrich, i) // a photo with no medium derivative yet: not ready
	if got != work.Done() {
		t.Fatalf("outcome %v, want done (a recorded failure completes the delivery)", got)
	}
	if len(w.cat.failed) != 1 {
		t.Fatalf("%d failures recorded", len(w.cat.failed))
	}
	f := w.cat.failed[0]
	if f.Asset != assetID || f.Stage != pipeline.Enrich || f.Previous != 2 || f.Unsupported || f.Desired != 1 {
		t.Errorf("failure %+v: the count the gate read must come back (compare-and-swap)", f)
	}

	// unsupported media is terminal
	w = newWorld(t)
	i = w.put("a.bin", "note.txt", asset.Type("DOCUMENT"), "text/plain")
	if got := w.deliver(pipeline.Analyze, i); got != work.Done() || len(w.cat.failed) != 1 || !w.cat.failed[0].Unsupported {
		t.Errorf("an unsupported type: %v, failed %+v", got, w.cat.failed)
	}

	// a failure that cannot be recorded is retried, with both errors
	w = newWorld(t)
	w.cat.failedErr = errors.New("catalog down")
	i = w.put("a.bin", "note.txt", asset.Type("DOCUMENT"), "text/plain")
	if got := w.deliver(pipeline.Analyze, i); got == work.Done() || got == work.Stale() {
		t.Errorf("an unrecordable failure: %v, want a retry", got)
	}
}

func TestAnEndedGenerationIsRetriedWithoutAFailure(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.bin", "note.txt", asset.Type("DOCUMENT"), "text/plain")
	i.Stage = pipeline.Analyze
	reg := w.svc.Registrations()[0]
	got := reg.Handler(wait.Deadline{}, work.Delivery{Kind: reg.Kind, Key: ops.Key(i)})
	if got == work.Done() || got == work.Stale() || len(w.cat.failed) != 0 {
		t.Errorf("a delivery past its deadline: %v, failures %d; a cancelled run is no failure of the Asset", got, len(w.cat.failed))
	}
}

func TestAStaleSourceEndsTheDeliveryWithoutAFailure(t *testing.T) {
	w := newWorld(t)
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.cat.srcErr = compose.ErrStale
	for _, s := range []pipeline.Stage{pipeline.Analyze, pipeline.Derivatives, pipeline.Transcode, pipeline.Enrich} {
		if got := w.deliver(s, i); got != work.Stale() {
			t.Errorf("%s: %v, want stale", s, got)
		}
	}
	if len(w.cat.failed) != 0 {
		t.Errorf("a stale source recorded %d failures", len(w.cat.failed))
	}

	// the file is no longer the content the scan bound
	w = newWorld(t)
	i = w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.cat.src.Size++
	// not a stale outcome: the deriver cannot see the file's size, so it would derive the same delivery again
	// at once; the delivery waits the deriver's idle interval and writes nothing (K4 of DESIGN 7.3)
	if got := w.deliver(pipeline.Derivatives, i); got != work.Snooze(30*time.Second) || len(w.cat.derivedOut) != 0 || len(w.cat.failed) != 0 || len(w.cat.commitDepth) != 0 {
		t.Errorf("a changed file: %v", got)
	}
}

// busyReads is a Repository under a barrier; the time it takes to refuse is
// the time the work took before it met the refusal.
type busyReads struct {
	ops.Files
	clk  *clock.Fake
	took time.Duration
}

func (b busyReads) ReadAll(repofs.Repo, repofs.Path, int64) ([]byte, error) {
	b.clk.Advance(b.took)
	return nil, repofs.ErrBusy
}

func (b busyReads) WithStream(repofs.Repo, repofs.Path, func(f io.ReadSeeker, size, mtimeNs int64) error) error {
	b.clk.Advance(b.took)
	return repofs.ErrBusy
}

// The snooze is the BusySnooze budget, whatever the work did before it met the
// barrier (legacy: ingest/queue/repository_busy.go:16,24; DESIGN 7.4).
func TestABusyRepositorySnoozesWithoutSpendingAnAttempt(t *testing.T) {
	var clk *clock.Fake
	w := newWorld(t, func(c *ops.Config) {
		clk = c.Clock.(*clock.Fake)
		c.Reads = busyReads{Files: c.Reads, clk: clk, took: 3 * time.Second}
	})
	i := w.put("a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	if got := w.deliver(pipeline.Derivatives, i); got != work.Snooze(5*time.Second) {
		t.Errorf("a busy Repository: %v, want a snooze of the BusySnooze budget, not that and the 3 s the work took", got)
	}
	if len(w.cat.failed) != 0 {
		t.Error("a busy Repository is no failure of the Asset")
	}
}

// ---- analyze ----

func TestAnalyzeAPhotoReadsItsMetadata(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	if got := w.deliver(pipeline.Analyze, i); got != work.Done() {
		t.Fatalf("outcome %v (failures %+v)", got, w.cat.failed)
	}
	if len(w.cat.analysed) != 1 {
		t.Fatalf("%d analyses committed", len(w.cat.analysed))
	}
	x := w.cat.analysed[0].Extracted
	if x.Asset != assetID || x.Width == nil || *x.Width <= 0 || x.Height == nil || *x.Height <= 0 {
		t.Errorf("extracted %+v: a JPEG has its size", x)
	}
	if !json.Valid(x.SpecificMetadata) || !json.Valid(x.ExifRaw) {
		t.Errorf("documents: %s | %s", x.SpecificMetadata, x.ExifRaw)
	}
	if x.TakenTime == nil || x.ComponentRelation != asset.Relation("jpeg_original") {
		t.Errorf("taken %v, relation %q", x.TakenTime, x.ComponentRelation)
	}
	if w.cat.analysed[0].Stage != pipeline.Analyze {
		t.Errorf("identity %+v", w.cat.analysed[0].Identity)
	}
	if len(w.gov.steps) != 2 || w.gov.steps[0].Class != states.ClassBackground || w.gov.steps[1].Class != states.ClassBackground {
		t.Errorf("governor steps %+v: the colours and the metadata, in the background", w.gov.steps)
	}
}

func TestAnalyzeAVideoTakesTheStreamFromFFprobe(t *testing.T) {
	w := newWorld(t)
	i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	if got := w.deliver(pipeline.Analyze, i); got != work.Done() || len(w.cat.analysed) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	x := w.cat.analysed[0].Extracted
	if x.Width == nil || x.Height == nil || *x.Width < 1 || *x.Duration <= 0 {
		t.Errorf("extracted %+v: ffprobe is the authority for the size and the duration", x)
	}
	var doc map[string]any
	if err := json.Unmarshal(x.SpecificMetadata, &doc); err != nil || doc["codec"] == nil {
		t.Errorf("document %s: %v", x.SpecificMetadata, err)
	}
}

func TestAnalyzeAnAudioTakesTheStreamFromFFprobe(t *testing.T) {
	w := newWorld(t)
	i := w.put("track-03.mp3", "track-03.mp3", asset.Audio, "audio/mpeg")
	if got := w.deliver(pipeline.Analyze, i); got != work.Done() || len(w.cat.analysed) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	x := w.cat.analysed[0].Extracted
	var doc map[string]any
	if err := json.Unmarshal(x.SpecificMetadata, &doc); err != nil || doc["codec"] == nil || x.Duration == nil || *x.Duration <= 0 {
		t.Errorf("document %s, duration %v: %v", x.SpecificMetadata, x.Duration, err)
	}
}

// ---- derivatives ----

func TestDerivativesOfAPhotoPublishThreeSizes(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	if len(w.cat.derivedOut) != 1 || len(w.cat.derivedOut[0].Artifacts) != 3 {
		t.Fatalf("committed %+v", w.cat.derivedOut)
	}
	edge := map[pipeline.ThumbnailSize]int{pipeline.Small: 400, pipeline.Medium: 800, pipeline.Large: 1920}
	for _, a := range w.cat.derivedOut[0].Artifacts {
		data := w.published("derivatives", a.Name)
		width, height, err := vips.Dimensions(data)
		if err != nil || max(width, height) > edge[a.Size] || a.MimeType != "image/webp" || a.Repository != w.fx.Repo.ID {
			t.Errorf("%s: %dx%d (%v), artifact %+v", a.Size, width, height, err, a)
		}
	}
	got := []states.Step{}
	for _, d := range w.gov.steps {
		for _, step := range []states.Step{states.StepDerivativesComputeThumb, states.StepDerivativesPublish} {
			if r, _ := w.gov.Demands().Demand(step, states.MediaPhoto); r == d.Resources {
				got = append(got, step)
			}
		}
	}
	if len(got) != 2 {
		t.Errorf("governor steps %+v: a compute and a publish", w.gov.steps)
	}
}

func TestDerivativesOfAVideoTakeAFrame(t *testing.T) {
	w := newWorld(t)
	i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() || len(w.cat.derivedOut) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	if n := len(w.cat.derivedOut[0].Artifacts); n != 3 {
		t.Errorf("%d artifacts, want the three sizes", n)
	}
	if _, _, err := vips.Dimensions(w.published("derivatives", "medium.webp")); err != nil {
		t.Errorf("the medium frame: %v", err)
	}
}

func TestDerivativesOfAnAudioPublishTheWaveform(t *testing.T) {
	w := newWorld(t)
	i := w.put("track-03.mp3", "track-03.mp3", asset.Audio, "audio/mpeg")
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() || len(w.cat.derivedOut) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	var wave bool
	for _, a := range w.cat.derivedOut[0].Artifacts {
		if a.Size == pipeline.Waveform {
			wave = a.Name == "waveform.png" && a.MimeType == "image/png" && bytes.HasPrefix(w.published("derivatives", "waveform.png"), []byte("\x89PNG"))
		}
	}
	if !wave {
		t.Errorf("artifacts %+v: an audio has a waveform", w.cat.derivedOut[0].Artifacts)
	}
}

// A 0-byte photo fails its thumbnails, as any image that does not decode, and
// the failure is retryable; only an audio with no embedded picture skips the
// sizes (legacy: thumbnail_task.go:79-86, 108-112; imaging/process.go:183-185).
func TestAnEmptyPhotoFailsItsDerivativesAndAnAudioWithoutArtworkSkipsTheSizes(t *testing.T) {
	w := newWorld(t)
	i := w.putBytes("empty.jpg", nil, asset.Photo, "image/jpeg")
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() || len(w.cat.failed) != 1 || len(w.cat.derivedOut) != 0 {
		t.Fatalf("an empty photo: outcome %v, failures %+v, commits %+v; want one recorded failure and no commit", got, w.cat.failed, w.cat.derivedOut)
	}
	if f := w.cat.failed[0]; f.Unsupported || f.Stage != pipeline.Derivatives {
		t.Errorf("failure %+v: an empty photo is a retryable failure of derivatives", f)
	}

	w = newWorld(t)
	i = w.put("track-03.mp3", "track-03.mp3", asset.Audio, "audio/mpeg")
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() || len(w.cat.failed) != 0 || len(w.cat.derivedOut) != 1 {
		t.Fatalf("an audio with no artwork: outcome %v, failures %+v", got, w.cat.failed)
	}
	if a := w.cat.derivedOut[0].Artifacts; len(a) != 1 || a[0].Size != pipeline.Waveform {
		t.Errorf("artifacts %+v: an audio with no artwork has the waveform only", a)
	}
}

// A scratch area that cannot be made is a failed attempt of the stage, never a
// commit (hostfs.Scratch has no nil case).
func TestAScratchAreaThatCannotBeMadeFailsItsStage(t *testing.T) {
	w := newWorld(t, func(c *ops.Config) { c.Scratch = hostfs.Scratch{Dir: "/nonexistent/lumilio-scratch"} })
	i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	if got := w.deliver(pipeline.Derivatives, i); got != work.Done() || len(w.cat.failed) != 1 || len(w.cat.derivedOut) != 0 {
		t.Errorf("outcome %v, failures %d, commits %d", got, len(w.cat.failed), len(w.cat.derivedOut))
	}
}

// ---- transcode ----

func TestWhichFilesAreTheirOwnWebVersion(t *testing.T) {
	v := func(w, h int, format, codec string) ffmpeg.VideoInfo {
		return ffmpeg.VideoInfo{Width: w, Height: h, Format: format, Codec: codec}
	}
	for _, tc := range []struct {
		info ffmpeg.VideoInfo
		want bool
	}{
		// the long side is at most 1080 (so a 1080p frame, whose long side is 1920, is transcoded, as the old test was)
		{v(1080, 720, "mp4", "h264"), true}, {v(320, 240, "MP4", "H264"), true}, {v(1080, 1080, "mp4", "libx264 h264"), true},
		{v(1920, 1080, "mp4", "h264"), false}, {v(720, 1080, "mp4", "h264"), false}, {v(3840, 2160, "mp4", "h264"), false},
		{v(320, 240, "mov", "h264"), false}, {v(320, 240, "mp4", "hevc"), false}, {v(1081, 640, "mp4", "h264"), false},
	} {
		if got := ops.CopyVideo(tc.info); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.info, got, tc.want)
		}
	}
	for _, tc := range []struct {
		info ffmpeg.AudioInfo
		want bool
	}{
		{ffmpeg.AudioInfo{Format: "mp3", Bitrate: 128000}, true}, {ffmpeg.AudioInfo{Format: "MP3", Bitrate: 320000}, true},
		{ffmpeg.AudioInfo{Format: "mp3", Bitrate: 127999}, false}, {ffmpeg.AudioInfo{Format: "mp3", Bitrate: 320001}, false},
		{ffmpeg.AudioInfo{Format: "flac", Bitrate: 200000}, false},
	} {
		if got := ops.CopyAudio(tc.info); got != tc.want {
			t.Errorf("%+v: %v, want %v", tc.info, got, tc.want)
		}
	}
}

func TestTheScaleOfATranscode(t *testing.T) {
	for _, tc := range []struct {
		w, h   int
		filter string
		ow, oh int
	}{
		{1920, 1080, "scale=-2:1080", 1920, 1080}, {3840, 2160, "scale=-2:1080", 1920, 1080},
		{2160, 3840, "scale=1080:-2", 1080, 1920}, {640, 480, "scale=-2:480", 640, 480}, {480, 640, "scale=480:-2", 480, 640},
	} {
		f, w, h := ops.ScaleOf(ffmpeg.VideoInfo{Width: tc.w, Height: tc.h})
		if f != tc.filter || w != tc.ow || h != tc.oh {
			t.Errorf("%dx%d: %s %dx%d, want %s %dx%d", tc.w, tc.h, f, w, h, tc.filter, tc.ow, tc.oh)
		}
	}
}

func TestTranscodePublishesTheWebVersionAndAcknowledges(t *testing.T) {
	w := newWorld(t)
	i := w.put("track-02.flac", "track-02.flac", asset.Audio, "audio/flac")
	if got := w.deliver(pipeline.Transcode, i); got != work.Done() || len(w.cat.transcoded) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	if mp3 := w.published("transcode", "web.mp3"); len(mp3) < 100 {
		t.Errorf("web.mp3 has %d bytes", len(mp3))
	}
	if w.cat.transcoded[0].Stage != pipeline.Transcode {
		t.Errorf("identity %+v", w.cat.transcoded[0])
	}

	// an MP3 is published as a web version too, whether it is copied or transcoded
	w = newWorld(t)
	i = w.put("track-03.mp3", "track-03.mp3", asset.Audio, "audio/mpeg")
	if got := w.deliver(pipeline.Transcode, i); got != work.Done() || len(w.published("transcode", "web.mp3")) < 100 {
		t.Errorf("outcome %v, failures %+v", got, w.cat.failed)
	}
}

func TestTranscodeOfAVideoThatIsTheWebVersionCopiesIt(t *testing.T) {
	w := newWorld(t)
	i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	if got := w.deliver(pipeline.Transcode, i); got != work.Done() || len(w.cat.transcoded) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	if len(w.published("transcode", "web.mp4")) < 100 {
		t.Error("no web.mp4")
	}
}

func TestTranscodeOfAPhotoHasNothingToDo(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	if got := w.deliver(pipeline.Transcode, i); got != work.Done() || len(w.cat.transcoded) != 1 || len(w.gov.steps) != 0 {
		t.Errorf("outcome %v, steps %d", got, len(w.gov.steps))
	}
}

// ---- enrich ----

// withMedium publishes the medium derivative the enrichment loads and makes the
// fake catalog answer for it.
func (w *world) withMedium(t *testing.T, size pipeline.ThumbnailSize) []byte {
	t.Helper()
	src := fixture(t, "photo-a.jpg")
	data, err := vips.Thumbnail(src, size.MaxEdge(), size.MaxEdge())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.fx.Gen.Artifacts.Publish(w.fx.Repo, repofs.ArtifactID{SourceFence: fence.String(), Stage: "derivatives", PipelineVersion: pipeline.Version, Name: size.FileName()}, data); err != nil {
		t.Fatal(err)
	}
	w.cat.derived[size] = compose.Derived{
		Thumbnail:  pipelinestore.Thumbnail{Asset: assetID, Size: size, Fence: fence, Version: pipeline.Version, Name: size.FileName(), MimeType: "image/webp", Repository: w.fx.Repo.ID},
		Repository: storagestore.Repo{Repository: w.cat.src.Places[0].Repository.Repository},
	}
	return data
}

// withDerivatives publishes the small and the medium derivative, which the
// perceptual hash and the inference parts load, and returns the medium.
func (w *world) withDerivatives(t *testing.T) []byte {
	t.Helper()
	w.withMedium(t, pipeline.Small)
	return w.withMedium(t, pipeline.Medium)
}

func allOn() settings.ML {
	return settings.ML{SemanticEnabled: true, BioCLIPEnabled: true, OCREnabled: true, FaceEnabled: true, VideoSemanticEnabled: true}
}

func TestEnrichSendsTheMediumDerivativeAndKeepsEachPartApart(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	medium := w.withDerivatives(t)
	w.cat.ml = allOn()
	w.cat.inBio = true
	w.lum.embed = lumen.Embedding{Vector: []float32{1, 0, 0}, Space: "siglip", Model: lumen.ModelRef{ID: "m1"}, Scores: map[string]float32{lumen.AestheticScoreName: 6.5}}
	w.lum.species = lumen.Classification{Labels: []lumen.Label{{Label: "robin", Score: 0.9}, {Label: "wren", Score: 0.1}}}
	w.lum.ocr = lumen.TextRegions{Model: lumen.ModelRef{ID: "ocr1"}, Regions: []lumen.TextRegion{{Text: "hi", Confidence: 0.5, Polygon: [][2]float32{{0, 0}, {1, 0}, {1, 1}}}}}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	e := w.cat.enriched[0]
	if e.Semantic == nil || e.Semantic.Type != search.EmbeddingSemantic || e.Semantic.Model != "siglip" || !e.Semantic.Primary {
		t.Errorf("semantic %+v", e.Semantic)
	}
	if e.Aesthetic == nil || e.Aesthetic.Score != 6.5 || e.Aesthetic.Model != "m1" {
		t.Errorf("aesthetic %+v", e.Aesthetic)
	}
	if e.Species == nil || len(*e.Species) != 2 || (*e.Species)[0] != (species.Prediction{Label: "robin", Score: 0.9}) {
		t.Errorf("species %+v", e.Species)
	}
	if e.OCR == nil || e.OCR.Model != "ocr1" || len(e.OCR.Regions) != 1 || e.OCR.Regions[0].Text != "hi" {
		t.Errorf("ocr %+v", e.OCR)
	}
	if e.PHash == nil || e.PHash.Type != search.EmbeddingPHash || e.PHash.Model != ops.PHashModel || len(e.PHash.Vector) != 64 {
		t.Errorf("phash %+v: every photo has one", e.PHash)
	}
	if e.Faces == nil || len(e.Faces.Faces) != 0 || e.Tags != nil || e.Frames != nil {
		t.Errorf("faces %+v (no face found), tags %v (no classifier registered), frames %v", e.Faces, e.Tags, e.Frames)
	}
	for _, img := range w.lum.images {
		if !bytes.Equal(img, medium) {
			t.Error("the node was sent something other than the medium derivative")
		}
	}
}

func TestSpeciesPartFollowsTheBioAlbumAndTheSwitch(t *testing.T) {
	for _, tc := range []struct {
		name        string
		inBio, bio  bool
		wantPart    bool
		wantEmpty   bool
		wantSpecies bool // the node was asked
	}{
		{"in a bio album, BioCLIP on", true, true, true, false, true},
		{"in a bio album, BioCLIP off: no species part", true, false, false, false, false},
		{"in no bio album: an empty part, which clears", false, true, true, true, false},
		{"in no bio album, BioCLIP off: still clears", false, false, true, true, false},
	} {
		w := newWorld(t)
		i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
		w.withDerivatives(t)
		w.cat.ml = settings.ML{BioCLIPEnabled: tc.bio}
		w.cat.inBio = tc.inBio
		w.lum.species = lumen.Classification{Labels: []lumen.Label{{Label: "robin", Score: 0.9}}}
		if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 {
			t.Fatalf("%s: outcome %v, failures %+v", tc.name, got, w.cat.failed)
		}
		sp := w.cat.enriched[0].Species
		if (sp != nil) != tc.wantPart || (sp != nil && (len(*sp) == 0) != tc.wantEmpty) {
			t.Errorf("%s: species part %v", tc.name, sp)
		}
		asked := false
		for _, c := range w.lum.calls {
			asked = asked || c == "species"
		}
		if asked != tc.wantSpecies {
			t.Errorf("%s: the node asked = %v", tc.name, asked)
		}
	}
}

func TestEnrichSwitchesDecideWhichStepsRun(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.inBio = true // a bio album with BioCLIP off has no species part
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 {
		t.Fatalf("outcome %v", got)
	}
	e := w.cat.enriched[0]
	if e.PHash == nil { // the perceptual hash is no setting's
		t.Error("a photo has its perceptual hash whatever the switches")
	}
	if e.Semantic != nil || e.OCR != nil || e.Species != nil || len(w.lum.calls) != 0 {
		t.Errorf("everything is off: %+v, calls %v", e, w.lum.calls)
	}
	// the stage is acknowledged all the same
	if e.Stage != pipeline.Enrich || e.Desired != 1 {
		t.Errorf("identity %+v", e.Identity)
	}
}

func TestEnrichBeforeTheMediumDerivativeIsNotReady(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.cat.ml = allOn()
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.failed) != 1 || len(w.cat.enriched) != 0 {
		t.Errorf("outcome %v, failures %d, commits %d: a missing derivative is a failed attempt, as before", got, len(w.cat.failed), len(w.cat.enriched))
	}
}

func TestAnInferenceErrorFailsTheStage(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.ml = settings.ML{SemanticEnabled: true}
	w.lum.embedErr = errors.New("node gone")
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.failed) != 1 || len(w.cat.enriched) != 0 {
		t.Errorf("outcome %v, failures %d, commits %d", got, len(w.cat.failed), len(w.cat.enriched))
	}
	// an empty vector is refused too
	w = newWorld(t)
	i = w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.ml = settings.ML{SemanticEnabled: true}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.failed) != 1 {
		t.Errorf("an empty embedding: %v, failures %d", got, len(w.cat.failed))
	}
}

func TestAnEnrichmentNoNodeCanDoWaitsWithoutAFailure(t *testing.T) {
	deliver := func(set func(w *world)) (*world, work.Outcome) {
		w := newWorld(t)
		i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
		w.withDerivatives(t)
		w.cat.ml = settings.ML{SemanticEnabled: true, OCREnabled: true}
		w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "siglip"}
		set(w)
		return w, w.deliver(pipeline.Enrich, i)
	}
	waits := work.Snooze(30 * time.Second)

	w, got := deliver(func(w *world) { w.lum.away = lumen.Tasks })
	if got != waits || len(w.cat.failed)+len(w.cat.enriched)+len(w.lum.calls) != 0 {
		t.Errorf("no node: outcome %v, failures %d, commits %d, calls %v", got, len(w.cat.failed), len(w.cat.enriched), w.lum.calls)
	}

	// The last node goes while it is asked.
	w, got = deliver(func(w *world) { w.lum.leaves, w.lum.embedErr = lumen.TaskSemanticImageEmbed, errors.New("node gone") })
	if got != waits || len(w.cat.failed)+len(w.cat.enriched) != 0 {
		t.Errorf("the node went: outcome %v, failures %d, commits %d", got, len(w.cat.failed), len(w.cat.enriched))
	}

	// A node that lacks one part, or is still loading its model: nothing is left out.
	w, got = deliver(func(w *world) { w.lum.away = []string{lumen.TaskOCR} })
	if got != waits || len(w.cat.failed)+len(w.cat.enriched)+len(w.lum.calls) != 0 {
		t.Errorf("no node for OCR: outcome %v, failures %d, commits %d, calls %v", got, len(w.cat.failed), len(w.cat.enriched), w.lum.calls)
	}

	// What is turned off is not waited for.
	w, got = deliver(func(w *world) { w.cat.ml.OCREnabled, w.lum.away = false, []string{lumen.TaskOCR} })
	if got != work.Done() || len(w.cat.enriched) != 1 || w.cat.enriched[0].Semantic == nil {
		t.Errorf("OCR off: outcome %v, failures %+v, commits %+v", got, w.cat.failed, w.cat.enriched)
	}

	// With everything off there is nothing to wait for.
	w, got = deliver(func(w *world) { w.cat.ml, w.lum.away = settings.ML{}, lumen.Tasks })
	if got != work.Done() || len(w.cat.enriched) != 1 {
		t.Errorf("everything off: outcome %v, commits %d", got, len(w.cat.enriched))
	}
}

type fixedClassifier struct{ seen []float32 }

func (c *fixedClassifier) Classify(_ wait.Deadline, v []float32, _ string) ([]search.AITag, error) {
	c.seen = v
	return []search.AITag{{Name: "dog", Confidence: 0.8, Source: "zeroshot"}}, nil
}

// recImaging is libvips that remembers the boxes it was asked to crop.
type recImaging struct {
	ops.Vips
	boxes []people.Box
}

func (r *recImaging) Crop(src []byte, b people.Box) ([]byte, error) {
	r.boxes = append(r.boxes, b)
	return r.Vips.Crop(src, b)
}

func TestEnrichRunsTheOptionalPartsItIsGiven(t *testing.T) {
	cls, img := &fixedClassifier{}, &recImaging{}
	w := newWorld(t, func(c *ops.Config) { c.Imaging = img })
	if err := w.svc.RegisterClassifier(cls); err != nil {
		t.Fatal(err)
	}
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.ml = allOn()
	w.cat.inBio = false
	w.lum.embed = lumen.Embedding{Vector: []float32{0.5, 0.5}, Space: "siglip", Model: lumen.ModelRef{ID: "m1"}}
	w.lum.faces = lumen.Faces{Model: lumen.ModelRef{ID: "scrfd"}, Space: "arcface", Faces: []lumen.Face{
		{Box: lumen.Box{X: 10, Y: 20, Width: 30, Height: 40}, Confidence: 0.9, Embedding: []float32{1, 2}, Landmarks: [][2]float32{{1, 2}, {3, 4}}},
	}}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	e := w.cat.enriched[0]
	if e.PHash == nil || e.PHash.Type != search.EmbeddingPHash || len(e.PHash.Vector) != 64 || !e.PHash.Primary || e.PHash.Model != "dct-phash-v1" {
		t.Errorf("phash %+v", e.PHash)
	}
	if e.Tags == nil || len(*e.Tags) != 1 || (*e.Tags)[0].Name != "dog" || len(cls.seen) != 2 {
		t.Errorf("tags %+v from %v: the classifier takes the semantic vector", e.Tags, cls.seen)
	}
	if e.Faces == nil || len(e.Faces.Faces) != 1 || e.Faces.Space != "arcface" || e.Faces.Model != "scrfd" || e.Faces.Repository != w.fx.Repo.ID {
		t.Fatalf("faces %+v", e.Faces)
	}
	f := e.Faces.Faces[0]
	if f.Box != (people.Box{X1: 10, Y1: 20, X2: 40, Y2: 60}) || len(f.Landmarks) != 4 || f.Crop.Version != ops.FaceCropVersion || f.Crop.Fence != fence.String() || f.Crop.Name == "" {
		t.Errorf("face %+v", f)
	}
	p, _ := repofs.ArtifactPath(repofs.ArtifactID{SourceFence: f.Crop.Fence, Stage: "faces", PipelineVersion: f.Crop.Version, Name: f.Crop.Name})
	data, err := w.fx.Reads.ReadAll(w.fx.Repo, p, 0)
	if err != nil {
		t.Fatalf("the crop is not published: %v", err)
	}
	// 30 x 40 padded by 0.12 on each side: x 6.4 to 43.6, y 15.2 to 64.8; floor and ceil: 6 to 44, 15 to 65.
	if cw, ch, err := vips.Dimensions(data); err != nil || cw != 38 || ch != 50 {
		t.Errorf("the crop is %dx%d (%v), want 38x50", cw, ch, err)
	}
	if len(img.boxes) != 1 {
		t.Errorf("%d crops asked", len(img.boxes))
	}
}

// Without a classifier registered the zero-shot step is skipped and the tags
// are not part of the result (the Asset's tags stay as they were).
func TestEnrichWithoutAClassifierLeavesTheTagsAlone(t *testing.T) {
	w := newWorld(t)
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.ml = allOn()
	w.cat.inBio = false
	w.lum.embed = lumen.Embedding{Vector: []float32{0.5}, Space: "siglip", Model: lumen.ModelRef{ID: "m1"}}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 || w.cat.enriched[0].Tags != nil {
		t.Errorf("outcome %v, tags %v", got, w.cat.enriched)
	}
}

func TestTheClassifierIsRegisteredOnceAndNotNil(t *testing.T) {
	w := newWorld(t)
	if err := w.svc.RegisterClassifier(nil); !errors.Is(err, ops.ErrClassifier) {
		t.Errorf("nil: %v", err)
	}
	if err := w.svc.RegisterClassifier(&fixedClassifier{}); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.RegisterClassifier(&fixedClassifier{}); !errors.Is(err, ops.ErrClassifier) {
		t.Errorf("a second registration: %v", err)
	}
}

// rebuildEnds is a people rebuild whose answer is fn's at the moment it is
// asked.
type rebuildEnds struct{ fn func() []people.Fence }

func (r rebuildEnds) Ended() []people.Fence { return r.fn() }

func endsOf(fs ...people.Fence) rebuildEnds {
	return rebuildEnds{func() []people.Fence { return fs }}
}

// enrichOneFace delivers an enrichment of a photo with one face and returns
// the face result it submitted.
func enrichOneFace(t *testing.T, w *world) *peoplestore.FaceResult {
	t.Helper()
	return enrichOneFaceWith(t, w, settings.ML{FaceEnabled: true})
}

// enrichOneFaceWith is enrichOneFace under the ML switches ml (faces on).
func enrichOneFaceWith(t *testing.T, w *world, ml settings.ML) *peoplestore.FaceResult {
	t.Helper()
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.ml = ml
	w.cat.inBio = true
	w.lum.faces = lumen.Faces{Model: lumen.ModelRef{ID: "scrfd"}, Space: "arcface", Faces: []lumen.Face{
		{Box: lumen.Box{X: 10, Y: 20, Width: 30, Height: 40}, Confidence: 0.9, Embedding: []float32{1, 2}},
	}}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 || w.cat.enriched[0].Faces == nil {
		t.Fatalf("outcome %v, failures %+v, commits %d", got, w.cat.failed, len(w.cat.enriched))
	}
	return w.cat.enriched[0].Faces
}

// The people rebuild is registered once and not nil, and the first
// registration is the one the enrichment reads (DESIGN 8.2, amendment 564).
func TestThePeopleRebuildIsRegisteredOnceAndNotNil(t *testing.T) {
	w := newWorld(t)
	first, second := people.Fence{Rebuild: id.Nth(1)}, people.Fence{Rebuild: id.Nth(2)}
	if err := w.svc.RegisterRebuildEnds(nil); !errors.Is(err, ops.ErrRebuildEnds) {
		t.Errorf("nil: %v", err)
	}
	if err := w.svc.RegisterRebuildEnds(endsOf(first)); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.RegisterRebuildEnds(endsOf(second)); !errors.Is(err, ops.ErrRebuildEnds) {
		t.Errorf("a second registration: %v", err)
	}
	if got := enrichOneFace(t, w).Ended; !slices.Equal(got, []people.Fence{first}) {
		t.Errorf("submitted %v, want the first registration's %v", got, first)
	}
}

// The ended rebuilds are read in the publish step, right before the apply is
// submitted: an answer that changed after the faces were computed is the one
// submitted (DESIGN 8.2, amendment 564). The answer changes only once the
// governor has started the publish step, so a read in the faces step, after
// the zero-shot step, or anywhere else before the publish step submits the
// earlier answer.
func TestAFaceApplySubmitsTheRebuildsEndedAtSubmitTime(t *testing.T) {
	w := newWorld(t)
	if err := w.svc.RegisterClassifier(&fixedClassifier{}); err != nil {
		t.Fatal(err)
	}
	w.lum.embed = lumen.Embedding{Vector: []float32{0.5, 0.5}, Space: "siglip", Model: lumen.ModelRef{ID: "m1"}}
	publish, err := w.gov.Demands().Demand(states.StepEnrichPublish, states.MediaUnknown)
	if err != nil {
		t.Fatal(err)
	}
	earlier, later := people.Fence{Rebuild: id.Nth(3)}, people.Fence{Rebuild: id.Nth(4)}
	ends := rebuildEnds{func() []people.Fence {
		if n := len(w.gov.steps); w.gov.depth > 0 && n > 0 && w.gov.steps[n-1].Resources == publish {
			return []people.Fence{earlier, later}
		}
		return []people.Fence{earlier}
	}}
	if err := w.svc.RegisterRebuildEnds(ends); err != nil {
		t.Fatal(err)
	}
	got := enrichOneFaceWith(t, w, settings.ML{FaceEnabled: true, SemanticEnabled: true})
	if tags := w.cat.enriched[0].Tags; tags == nil || len(*tags) != 1 {
		t.Fatalf("tags %v: the zero-shot step did not run after the faces", tags)
	}
	if !slices.Equal(got.Ended, []people.Fence{earlier, later}) {
		t.Errorf("submitted %v, want the answer at submit time", got.Ended)
	}
}

// With no people rebuild registered (a build without people-svc) the apply
// submits no ended rebuild.
func TestAFaceApplyWithNoRebuildRegisteredSubmitsNone(t *testing.T) {
	w := newWorld(t)
	if got := enrichOneFace(t, w).Ended; got != nil {
		t.Errorf("submitted %v, want nil", got)
	}
}

func TestAFaceWithNoAreaFailsTheStageBeforeAnythingIsPublished(t *testing.T) {
	img := &recImaging{}
	w := newWorld(t, func(c *ops.Config) { c.Imaging = img })
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.withDerivatives(t)
	w.cat.ml = settings.ML{FaceEnabled: true}
	w.cat.inBio = true
	w.lum.faces = lumen.Faces{Faces: []lumen.Face{{Box: lumen.Box{X: 1, Y: 1, Width: 0, Height: 5}}}}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.failed) != 1 || len(img.boxes) != 0 || len(w.cat.enriched) != 0 {
		t.Errorf("outcome %v, failures %d, crops %d, commits %d", got, len(w.cat.failed), len(img.boxes), len(w.cat.enriched))
	}
}

func TestThePaddingOfAFaceCrop(t *testing.T) {
	for _, tc := range []struct {
		box           people.Box
		w, h          int
		l, tp, cw, ch int
	}{
		{people.Box{X1: 10, Y1: 20, X2: 40, Y2: 60}, 800, 600, 6, 15, 38, 50},
		{people.Box{X1: 0, Y1: 0, X2: 10, Y2: 10}, 800, 600, 0, 0, 12, 12},           // clamped at the near edge
		{people.Box{X1: 790, Y1: 590, X2: 800, Y2: 600}, 800, 600, 788, 588, 12, 12}, // and at the far one
	} {
		r := ops.FaceRegion(tc.box, tc.w, tc.h)
		if r.Left != tc.l || r.Top != tc.tp || r.Width != tc.cw || r.Height != tc.ch {
			t.Errorf("%+v in %dx%d: %+v, want %d,%d %dx%d", tc.box, tc.w, tc.h, r, tc.l, tc.tp, tc.cw, tc.ch)
		}
	}
	if _, err := (ops.Vips{}).Crop([]byte("x"), people.Box{X1: 5, Y1: 5, X2: 5, Y2: 9}); err == nil {
		t.Error("a box with no area was cropped")
	}
}

func TestThePerceptualHashIsTheOldVector(t *testing.T) {
	if err := vips.Start(nil); err != nil {
		t.Fatal(err)
	}
	small, err := vips.Thumbnail(fixture(t, "photo-a.jpg"), 400, 400)
	if err != nil {
		t.Fatal(err)
	}
	v, err := ops.PerceptualHash(small)
	if err != nil || len(v) != 64 {
		t.Fatalf("%d floats, %v", len(v), err)
	}
	ones := 0
	for _, x := range v {
		if x != 0 && x != 1 {
			t.Fatalf("%v: a bit is 0 or 1", x)
		}
		ones += int(x)
	}
	again, _ := ops.PerceptualHash(small)
	other, _ := vips.Thumbnail(fixture(t, "photo-b.jpg"), 400, 400)
	ov, _ := ops.PerceptualHash(other)
	if !slices.Equal(v, again) || slices.Equal(v, ov) || ones == 0 || ones == 64 {
		t.Errorf("the hash is stable for one image (%v) and differs between two (%v); %d bits set", slices.Equal(v, again), slices.Equal(v, ov), ones)
	}
	if _, err := ops.PerceptualHash([]byte("not an image")); err == nil {
		t.Error("garbage was hashed")
	}
}

func TestEnrichAVideoEmbedsItsFramesInOneSpace(t *testing.T) {
	w := newWorld(t)
	i := w.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	dur := 8.0
	w.cat.src.Duration = &dur
	long := w.longClip(t)
	w.cat.ml = settings.ML{SemanticEnabled: true, VideoSemanticEnabled: true, VideoMaxFrames: 3}
	w.lum.embed = lumen.Embedding{Vector: []float32{1}, Space: "siglip"}
	// the transcode stage published the web version
	if _, err := w.fx.Gen.Artifacts.Publish(w.fx.Repo, repofs.ArtifactID{SourceFence: fence.String(), Stage: "transcode", PipelineVersion: pipeline.Version, Name: "web.mp4"}, long); err != nil {
		t.Fatal(err)
	}
	if got := w.deliver(pipeline.Enrich, i); got != work.Done() || len(w.cat.enriched) != 1 {
		t.Fatalf("outcome %v, failures %+v", got, w.cat.failed)
	}
	f := w.cat.enriched[0].Frames
	if f == nil || f.Model != "siglip" || len(f.Frames) != 3 {
		t.Fatalf("frames %+v", f)
	}
	if w.lum.spaces[0] != "" || w.lum.spaces[1] != "siglip" || w.lum.spaces[2] != "siglip" {
		t.Errorf("spaces asked %v: the first frame fixes the space, the rest are pinned to it", w.lum.spaces)
	}
	for k := 1; k < len(f.Frames); k++ {
		if f.Frames[k].TsMs <= f.Frames[k-1].TsMs {
			t.Errorf("frames out of order: %+v", f.Frames)
		}
	}
	// a video with the video switch off is not sampled
	w2 := newWorld(t)
	i = w2.put("clip-a.mp4", "clip-a.mp4", asset.Video, "video/mp4")
	w2.cat.ml = settings.ML{SemanticEnabled: true}
	if got := w2.deliver(pipeline.Enrich, i); got != work.Done() || len(w2.cat.enriched) != 1 || w2.cat.enriched[0].Frames != nil || len(w2.lum.calls) != 0 {
		t.Errorf("video switch off: %v %+v", got, w2.cat.enriched)
	}
}

func TestEveryDeliveryIsBoundedByItsOwnStepsClass(t *testing.T) {
	w := newWorld(t)
	w.cat.gate.Class = pipeline.Interactive
	i := w.put("photo-a.jpg", "photo-a.jpg", asset.Photo, "image/jpeg")
	w.deliver(pipeline.Analyze, i)
	if len(w.gov.steps) == 0 || w.gov.steps[0].Class != states.ClassInteractive {
		t.Errorf("steps %+v: the class of the stage's request", w.gov.steps)
	}
	_ = fmt.Sprint
}
