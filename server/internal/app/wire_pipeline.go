package app

import (
	"fmt"

	lumenops "lumilio.dev/server/internal/lumen/ops"
	"lumilio.dev/server/internal/native/exiftool"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/pipeline/ops"
	"lumilio.dev/server/internal/work"
)

// The pipeline service unit (manifest batch 20) registers the four deliveries
// that run an Asset's stages (analyze_asset, generate_asset_derivatives,
// transcode_media, enrich_asset; DESIGN 7.2, 7.4) and the one deriver source
// that asks for them. Its schema is registered by pipeline-core
// (schema_pipeline.go). It adds no loop and no startup step: what a restart
// leaves is in the catalog, and the deriver asks the store again
// (asset-pipeline-stage E9). It takes the inference client the lumen wiring
// provided (amendment 454), so it is built after it.
//
// The tools are the manifest's: the three exiftool extractors differ as the old
// server's did (a photo read in full with a 2 GiB limit, a video and an audio
// in fast mode with 20 GiB and 2 GiB), and ffmpeg takes the manifest's threads
// and preset and the accelerator the generation resolved.
func init() {
	Register(Wiring{Unit: "pipeline-svc", Batch: 20, Wire: wirePipeline})
}

func wirePipeline(g *Gen) error {
	client, err := Provided[lumenops.Client](g)
	if err != nil {
		return err
	}
	cfg, err := pipelineConfig(g, client)
	if err != nil {
		return err
	}
	svc := ops.New(cfg)
	// The classifier unit registers its zero-shot step on this service (8.2,
	// amendment 462); wirings run before any delivery.
	if err := Provide(g, svc); err != nil {
		return err
	}
	for _, r := range svc.Registrations() {
		if err := g.Deliver(r); err != nil {
			return err
		}
	}
	for _, s := range svc.Sources() {
		g.Source(s)
	}
	// A stack detection a first read deferred is paid by the pass that follows
	// the commit that ended the wait (DESIGN 7.3, 12).
	g.Repair(work.Repair{Name: "stack-detection", Write: compose.DetectRequestedStacks()})
	return nil
}

// pipelineConfig is the operations' configuration of one generation: the
// generation's own parts and the manifest's tools.
func pipelineConfig(g *Gen, client lumenops.Client) (ops.Config, error) {
	photo, err := exiftool.New(g.Programs.Exiftool, exiftool.Options{IncludeRaw: true, MaxFileSize: photoMetadataLimit})
	if err != nil {
		return ops.Config{}, fmt.Errorf("photo metadata: %w", err)
	}
	video, err := exiftool.New(g.Programs.Exiftool, exiftool.Options{FastMode: true, IncludeRaw: true, MaxFileSize: videoMetadataLimit})
	if err != nil {
		return ops.Config{}, fmt.Errorf("video metadata: %w", err)
	}
	audio, err := exiftool.New(g.Programs.Exiftool, exiftool.Options{FastMode: true, IncludeRaw: true, MaxFileSize: audioMetadataLimit})
	if err != nil {
		return ops.Config{}, fmt.Errorf("audio metadata: %w", err)
	}
	tools, err := ffmpeg.New(g.Programs.FFmpeg, g.Programs.FFprobe,
		ffmpeg.Options{Threads: g.Config.Execution.FFmpegThreads, SoftwarePreset: g.Config.Execution.FFmpegSoftwarePreset})
	if err != nil {
		return ops.Config{}, fmt.Errorf("ffmpeg: %w", err)
	}
	return ops.Config{
		Catalog:   ops.NewCatalog(g.Catalog.Reader, g.Background),
		Clock:     g.Clock,
		Reads:     g.Reads,
		Artifacts: g.FS.Artifacts,
		Admission: g.Governor,
		Stamper:   g.Coordinator.Stamper(),
		FFmpeg:    tools,
		Accel:     g.Accel,
		Metadata:  ops.MetadataTools{Photo: photo, Video: video, Audio: audio},
		Imaging:   ops.Vips{},
		Scratch:   hostfs.Scratch{},
		Lumen:     client,
		Log:       g.Logs.Named("pipeline"),
	}, nil
}

// The limits of the three metadata extractors (legacy: processors/photo_helpers.go,
// video_helpers.go:45, audio_helpers.go): a video is read up to 20 GiB, the
// others up to 2 GiB.
const (
	photoMetadataLimit int64 = 2 << 30
	videoMetadataLimit int64 = 20 << 30
	audioMetadataLimit int64 = 2 << 30
)
