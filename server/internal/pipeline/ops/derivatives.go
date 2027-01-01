package ops

import (
	"errors"
	"fmt"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/native/raw"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/compose"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/work/states"
)

// StageName is the stage directory of the artifacts of a stage under
// cache/artifacts (contract/repository-format.md 4.4).
const (
	derivativesDir = "derivatives"
	transcodeDir   = "transcode"
)

// thumbnailSizes are the three image sizes of a photo, a video and an audio's
// artwork, in the order they are published.
var thumbnailSizes = []pipeline.ThumbnailSize{pipeline.Small, pipeline.Medium, pipeline.Large}

// derivatives is the generate_asset_derivatives delivery, in the steps of the
// old demand catalogue (legacy: pipeline_runtime.go derivatives): the load
// (the source is still the file the scan bound), the codec step that makes the
// source image of the Asset (the photo itself with its RAW preview, a frame of
// the video, the artwork of the audio and its waveform; a photo's codec step
// is its three sizes too), the scale step of a video and an audio (the three
// sizes), and the publish step that publishes every artifact as an immutable
// artifact and commits them with the acknowledgement of the stage
// (processors/thumbnail_task.go).
func (s *Service) derivatives(dl wait.Deadline, r run) error {
	located, err := s.cfg.Catalog.Locate(s.cfg.Stamper, dl, r.Identity)
	if err != nil {
		return err
	}
	src := located.Value
	media := mediaOf(src.Type)
	if media == states.MediaUnknown {
		return fmt.Errorf("%w for thumbnails: %s", pipeline.ErrUnsupportedMedia, src.Type)
	}
	var repo repofs.Repo
	var path repofs.Path
	if err := s.step(dl, r, states.StepDerivativesLoad, states.MediaUnknown, func() error {
		var err error
		repo, path, err = s.source(src, located.Cutover)
		return err
	}); err != nil {
		return err
	}
	outputs := map[pipeline.ThumbnailSize][]byte{}
	var image []byte
	if src.Type == asset.Photo {
		if err := s.step(dl, r, states.StepDerivativesComputeThumb, states.MediaPhoto, func() error {
			var err error
			if image, err = s.photoImage(src, repo, path); err != nil {
				return err
			}
			return s.scale(image, outputs)
		}); err != nil {
			return err
		}
	} else {
		if err := s.step(dl, r, states.StepDerivativesComputeVideoFrame, media, func() error {
			var err error
			image, err = s.sourceImage(dl, src.Type, repo, path, outputs)
			return err
		}); err != nil {
			return err
		}
		if err := s.step(dl, r, states.StepDerivativesComputeScale, media, func() error {
			if len(image) == 0 {
				// An audio with no embedded picture has the waveform only
				// (legacy: thumbnail_task.go ComputeThumbnailScale).
				return nil
			}
			return s.scale(image, outputs)
		}); err != nil {
			return err
		}
	}
	return s.step(dl, r, states.StepDerivativesPublish, media, func() error {
		var artifacts []compose.Artifact
		for _, size := range []pipeline.ThumbnailSize{pipeline.Small, pipeline.Medium, pipeline.Large, pipeline.Waveform} {
			data, ok := outputs[size]
			if !ok {
				continue
			}
			art := repofs.ArtifactID{SourceFence: r.Fence.String(), Stage: derivativesDir, PipelineVersion: r.Version, Name: size.FileName()}
			if _, err := s.cfg.Artifacts.Publish(repo, art, data); err != nil {
				return fmt.Errorf("publish thumbnail %s: %w", size, err)
			}
			artifacts = append(artifacts, compose.Artifact{Size: size, Name: size.FileName(), MimeType: size.MimeType(), Repository: repo.ID})
		}
		in := compose.Derivatives{Identity: r.Identity, Artifacts: artifacts}
		if small := outputs[pipeline.Small]; len(small) > 0 {
			// As in analyze, a picture that gives no colours fails nothing.
			if c, err := s.cfg.Imaging.ColorsOf(small); err == nil {
				in.Colors = &c
			}
		}
		_, err := s.cfg.Catalog.Derived(dl, in)
		return committed(err)
	})
}

func mediaOf(t asset.Type) states.MediaType {
	switch t {
	case asset.Photo:
		return states.MediaPhoto
	case asset.Video:
		return states.MediaVideo
	case asset.Audio:
		return states.MediaAudio
	}
	return states.MediaUnknown
}

// sourceImage is the encoded image of a video or an audio the three sizes are
// cut from: a frame of the video; the artwork of the audio, with the waveform
// put into out as its own output. Nil for an audio with no embedded picture.
func (s *Service) sourceImage(dl wait.Deadline, t asset.Type, repo repofs.Repo, path repofs.Path, out map[pipeline.ThumbnailSize][]byte) ([]byte, error) {
	switch t {
	case asset.Video:
		return s.videoFrame(dl, repo, path)
	case asset.Audio:
		// The waveform is optional (the old server ignored its failure): the
		// file still plays without it. The deadline and the end of the
		// generation are not that failure.
		wave, werr := s.waveform(dl, repo, path)
		if werr != nil && dl.Err() != nil {
			return nil, werr
		}
		if werr == nil && len(wave) > 0 {
			out[pipeline.Waveform] = wave
		}
		return s.artwork(dl, repo, path)
	case asset.Photo:
		return nil, nil
	}
	return nil, fmt.Errorf("%w for thumbnails: %s", pipeline.ErrUnsupportedMedia, t)
}

// errEmptyImage is a source image with no bytes: a 0-byte photo fails its
// thumbnails like any image that does not decode, and is retried (legacy:
// imaging/process.go StreamThumbnails, thumbnail_task.go thumbnailBuffers).
var errEmptyImage = errors.New("empty source image")

// scale cuts the three sizes of image into out.
func (s *Service) scale(image []byte, out map[pipeline.ThumbnailSize][]byte) error {
	if len(image) == 0 {
		return fmt.Errorf("generate thumbnails: %w", errEmptyImage)
	}
	if s.cfg.Imaging == nil {
		return fmt.Errorf("%w: no imaging", errUnconfigured)
	}
	for _, size := range thumbnailSizes {
		edge := size.MaxEdge()
		data, err := s.cfg.Imaging.Thumbnail(image, edge, edge)
		if err != nil {
			return fmt.Errorf("generate thumbnails: %w", err)
		}
		if len(data) > 0 {
			out[size] = data
		}
	}
	return nil
}

// photoImage is the bytes a photo's thumbnails are cut from: the file itself,
// or for a RAW file its embedded preview, else the full render (legacy:
// imagesource.OpenPhoto).
func (s *Service) photoImage(src compose.Located, repo repofs.Repo, path repofs.Path) ([]byte, error) {
	if raw.IsRAW(src.OriginalFilename) {
		var jpeg []byte
		name := src.OriginalFilename
		err := s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
			p, err := raw.MakePreview(raw.Libraw{}, abs, name, raw.DefaultOptions())
			if err != nil {
				return fmt.Errorf("process RAW: %w", err)
			}
			jpeg = p.JPEG
			return nil
		})
		return jpeg, err
	}
	data, err := s.cfg.Reads.ReadAll(repo, path, src.Size)
	if err != nil {
		return nil, fmt.Errorf("open photo: %w", err)
	}
	if int64(len(data)) != src.Size {
		return nil, errSourceChanged
	}
	return data, nil
}

// videoFrame is the representative frame of a video: one JPEG at the position
// ThumbnailTime names (legacy: extractVideoThumbnailFrame).
func (s *Service) videoFrame(dl wait.Deadline, repo repofs.Repo, path repofs.Path) ([]byte, error) {
	info, err := s.probeVideo(dl, repo, path)
	if err != nil {
		return nil, err
	}
	tools, accel, at := s.cfg.FFmpeg, s.cfg.Accel, ffmpeg.ThumbnailTime(info.Duration)
	var frame []byte
	err = s.cfg.Scratch.With(".jpg", func(f hostfs.File) error {
		out := f.Path()
		if err := s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
			return ffmpeg.VideoFrame(dl, tools, abs, out, at, accel)
		}); err != nil {
			return fmt.Errorf("ffmpeg extract frame: %w", err)
		}
		var err error
		frame, err = f.ReadAll(MaxImageBytes)
		return err
	})
	if err == nil && len(frame) == 0 {
		err = errors.New("extracted video frame is empty")
	}
	return frame, err
}

// waveform draws the waveform of an audio as a PNG.
func (s *Service) waveform(dl wait.Deadline, repo repofs.Repo, path repofs.Path) ([]byte, error) {
	tools, err := s.tools()
	if err != nil {
		return nil, err
	}
	var png []byte
	err = s.cfg.Scratch.With(".png", func(f hostfs.File) error {
		out := f.Path()
		if err := s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
			return ffmpeg.Waveform(dl, tools, abs, out)
		}); err != nil {
			return fmt.Errorf("ffmpeg waveform: %w", err)
		}
		var err error
		png, err = f.ReadAll(MaxImageBytes)
		return err
	})
	return png, err
}

// artwork is the embedded picture of an audio as a PNG, nil when it has none
// (any ffmpeg failure is "no artwork": legacy audio_helpers.go:269-288).
func (s *Service) artwork(dl wait.Deadline, repo repofs.Repo, path repofs.Path) ([]byte, error) {
	tools, err := s.tools()
	if err != nil {
		return nil, err
	}
	var png []byte
	err = s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
		var err error
		png, err = ffmpeg.Artwork(dl, tools, abs)
		return err
	})
	return png, err
}
