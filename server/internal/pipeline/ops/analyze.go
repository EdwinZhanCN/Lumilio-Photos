package ops

import (
	"encoding/json"
	"fmt"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/exiftool"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/raw"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/stack"
	"lumilio.dev/server/internal/work/states"
)

// analyze is the analyze_asset delivery: read the colours of a photo, then
// read the metadata of the original,
// then commit it with the stack detection and the acknowledgement of the stage,
// the read and the commit in the one compute step as the old server ran them
// (legacy: pipeline_runtime.go analyze, processors/metadata_task.go). An
// original that is not the size of its content is acknowledged without
// metadata and without the stack apply (K4 of DESIGN 7.3).
func (s *Service) analyze(dl wait.Deadline, r run) error {
	located, err := s.cfg.Catalog.Locate(s.cfg.Stamper, dl, r.Identity)
	if err != nil {
		return err
	}
	src := located.Value
	colors := s.colors(dl, r, src, located.Cutover)
	return s.step(dl, r, states.StepAnalyzeCompute, states.MediaUnknown, func() error {
		x, err := s.extract(dl, src, located.Cutover)
		if sourceChanged(err) {
			_, err := s.cfg.Catalog.AnalyzeSourceChanged(dl, r.Identity)
			return committed(err)
		}
		if err != nil {
			return err
		}
		x.Colors = colors
		_, err = s.cfg.Catalog.Analyzed(dl, compose.Analysis{Metadata: compose.Metadata{Identity: r.Identity, Extracted: x}})
		return committed(err)
	})
}

// tools is the ffmpeg and ffprobe of the service; a service built without them
// has none to run.
func (s *Service) tools() (*ffmpeg.Tools, error) {
	if s.cfg.FFmpeg == nil {
		return nil, fmt.Errorf("%w: no ffmpeg", errUnconfigured)
	}
	return s.cfg.FFmpeg, nil
}

// extract reads the metadata of the Asset's original: exiftool for the
// document and the common facts of every type, streamed from the pinned file
// (exiftool.ExtractFile, whose extractor carries the limit of the kind: 2 GiB
// for a photo, 20 GiB for a video, 2 GiB for an audio), and for a video or an
// audio ffprobe's streams on top (legacy: ComputeMetadataTask). cutover is
// that of the access.View that read src.
func (s *Service) extract(dl wait.Deadline, src compose.Located, cutover repofs.Cutover) (assetstore.Extracted, error) {
	kind, err := kindOf(src.Type)
	if err != nil {
		return assetstore.Extracted{}, err
	}
	extractor, err := s.cfg.Metadata.For(kind)
	if err != nil {
		return assetstore.Extracted{}, err
	}
	// The file the scan bound is the one read (K4), before ffprobe is asked
	// about a file that may be another.
	repo, path, err := s.source(src, cutover)
	if err != nil {
		return assetstore.Extracted{}, err
	}
	var probe probed
	switch src.Type {
	case asset.Video:
		if probe.video, err = s.probeVideo(dl, repo, path); err != nil {
			return assetstore.Extracted{}, err
		}
	case asset.Audio:
		if probe.audio, err = s.probeAudio(dl, repo, path); err != nil {
			return assetstore.Extracted{}, err
		}
	case asset.Photo:
	}
	now := s.cfg.Clock.Now()
	size := src.Size
	var res exiftool.Result
	err = s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
		var err error
		res, err = exiftool.ExtractFile(dl, extractor, abs, size, kind, now)
		return err
	})
	if err != nil {
		return assetstore.Extracted{}, fmt.Errorf("extract metadata: %w", err)
	}
	return extractedOf(src, res, probe, now)
}

// maxColorsSource is the largest photo whose colours are read before its
// thumbnail is made. The codec may hold all of a file, which has to fit the
// memory of the step.
const maxColorsSource = 64 << 20

// colors are the colours a photo is drawn in from now until its thumbnail is
// there. They are a courtesy: a picture that gives none here (a RAW file with
// no embedded preview, a file that does not decode) fails nothing, and gets
// them with its thumbnail. So does a very large one. A video or an audio has no
// picture before that. They are a step of their own, which holds an image
// codec; reading the metadata holds none.
func (s *Service) colors(dl wait.Deadline, r run, src compose.Located, cutover repofs.Cutover) *asset.Colors {
	if src.Type != asset.Photo || s.cfg.Imaging == nil || src.Size > maxColorsSource {
		return nil
	}
	var c asset.Colors
	if err := s.step(dl, r, states.StepAnalyzeColors, states.MediaPhoto, func() error {
		repo, path, err := s.source(src, cutover)
		if err != nil {
			return err
		}
		return s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
			c, err = s.cfg.Imaging.Colors(abs, src.OriginalFilename)
			return err
		})
	}); err != nil {
		return nil
	}
	return &c
}

// probed is what ffprobe said of a video or an audio.
type probed struct {
	video ffmpeg.VideoInfo
	audio ffmpeg.AudioInfo
}

// kindOf is the exiftool kind of an Asset type; any other type is unsupported
// media, which ends the stage at once (legacy: ErrUnsupportedMedia).
func kindOf(t asset.Type) (exiftool.Kind, error) {
	switch t {
	case asset.Photo:
		return exiftool.KindPhoto, nil
	case asset.Video:
		return exiftool.KindVideo, nil
	case asset.Audio:
		return exiftool.KindAudio, nil
	}
	return "", fmt.Errorf("%w for metadata: %s", pipeline.ErrUnsupportedMedia, t)
}

// extractedOf is the metadata apply's input of one read: the type-specific
// document, with the facts ffprobe is the authority on written over those of
// exiftool, and the common facts. A file with no capture time takes the second
// of the read (B23, DESIGN 12).
func extractedOf(src compose.Located, res exiftool.Result, p probed, now time.Time) (assetstore.Extracted, error) {
	common := res.Common
	var doc any
	switch src.Type {
	case asset.Photo:
		photo := *res.Photo
		photo.IsRAW = raw.IsRAW(src.OriginalFilename)
		doc = photo
	case asset.Video:
		v := *res.Video
		if p.video.Codec != "" {
			v.Codec = p.video.Codec
		}
		if p.video.Bitrate > 0 {
			v.Bitrate = p.video.Bitrate
		}
		if p.video.FrameRate > 0 {
			v.FrameRate = p.video.FrameRate
		}
		if p.video.Width > 0 && p.video.Height > 0 {
			w, h := int32(p.video.Width), int32(p.video.Height)
			common.Width, common.Height = &w, &h
		}
		if p.video.Duration > 0 {
			d := p.video.Duration
			common.Duration = &d
		}
		doc = v
	case asset.Audio:
		a := *res.Audio
		if p.audio.Codec != "" {
			a.Codec = p.audio.Codec
		}
		if p.audio.Bitrate > 0 {
			a.Bitrate = p.audio.Bitrate
		}
		if p.audio.SampleRate > 0 {
			a.SampleRate = p.audio.SampleRate
		}
		if p.audio.Channels > 0 {
			a.Channels = p.audio.Channels
		}
		if p.audio.Duration > 0 {
			d := p.audio.Duration
			common.Duration = &d
		}
		doc = a
	}
	specific, err := json.Marshal(doc)
	if err != nil {
		return assetstore.Extracted{}, fmt.Errorf("marshal metadata: %w", err)
	}
	taken := common.TakenTime
	if taken == nil {
		t := now.Truncate(time.Second)
		taken = &t
	}
	x := assetstore.Extracted{
		Asset: src.Asset, SpecificMetadata: specific, ExifRaw: res.Raw,
		TakenTime: taken, GPSLatitude: common.GPSLatitude, GPSLongitude: common.GPSLongitude,
		Duration: common.Duration, Keywords: common.Keywords,
		ComponentRelation: stack.InitialRelation(src.OriginalFilename, src.MimeType),
	}
	if common.CaptureOffsetMinutes != nil {
		v := int64(*common.CaptureOffsetMinutes)
		x.CaptureOffset = &v
	}
	if common.Width != nil {
		v := int64(*common.Width)
		x.Width = &v
	}
	if common.Height != nil {
		v := int64(*common.Height)
		x.Height = &v
	}
	if common.Rating != nil {
		v := int64(*common.Rating)
		x.Rating = &v
	}
	return x, nil
}

// probeVideo runs ffprobe on the pinned original (legacy: getVideoInfo).
func (s *Service) probeVideo(dl wait.Deadline, repo repofs.Repo, path repofs.Path) (info ffmpeg.VideoInfo, err error) {
	tools, err := s.tools()
	if err != nil {
		return info, err
	}
	err = s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
		var err error
		info, err = ffmpeg.ProbeVideo(dl, tools, abs)
		return err
	})
	return info, err
}

// probeAudio runs ffprobe on the pinned original (legacy: getAudioInfo).
func (s *Service) probeAudio(dl wait.Deadline, repo repofs.Repo, path repofs.Path) (info ffmpeg.AudioInfo, err error) {
	tools, err := s.tools()
	if err != nil {
		return info, err
	}
	err = s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
		var err error
		info, err = ffmpeg.ProbeAudio(dl, tools, abs)
		return err
	})
	return info, err
}
