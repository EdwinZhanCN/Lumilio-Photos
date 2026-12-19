package ops

import (
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/ffmpeg"
	"lumilio.dev/server/internal/native/hostfs"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/repofs"
	"lumilio.dev/server/internal/work/states"
)

// The web versions the transcode publishes (legacy: saveVideoVersion,
// saveAudioVersion with the version "web").
const (
	webVideo = "web.mp4"
	webAudio = "web.mp3"
)

// CopyVideo is whether a video is already the web version: at most 1080 on its
// long side, landscape or square, an MP4 container with H.264 (legacy:
// ComputeTranscodeTask).
func CopyVideo(info ffmpeg.VideoInfo) bool {
	long := max(info.Width, info.Height)
	return long <= 1080 && info.Width >= info.Height && strings.EqualFold(info.Format, "mp4") &&
		strings.Contains(strings.ToLower(info.Codec), "h264")
}

// CopyAudio is whether an audio is already the web version: an MP3 between 128
// and 320 kbit/s.
func CopyAudio(info ffmpeg.AudioInfo) bool {
	return strings.EqualFold(info.Format, "mp3") && info.Bitrate >= 128000 && info.Bitrate <= 320000
}

// ScaleOf is the scale filter of a video's transcode and the size it makes,
// which the rate limits are estimated from: a long side over 1080 is brought
// to 1080, anything else keeps its size.
func ScaleOf(info ffmpeg.VideoInfo) (filter string, w, h int) {
	w, h = info.Width, info.Height
	if max(w, h) <= 1080 {
		return ffmpeg.ScaleFilter(w, h, w, h), w, h
	}
	if w >= h {
		return "scale=-2:1080", int(float64(1080) * float64(w) / float64(h)), 1080
	}
	return "scale=1080:-2", 1080, int(float64(1080) * float64(h) / float64(w))
}

// transcode is the transcode_media delivery, in the steps of the old demand
// catalogue (legacy: pipeline_runtime.go transcode, processors/transcode_task.go):
// the load (the source is still the file the scan bound), the compute (the
// probe, and the ffmpeg transcode into a scratch file unless the original is
// already the web version), and the publish step, which publishes the web
// version as an immutable artifact (the scratch file, or the original itself
// copied from disk) and acknowledges the stage. A photo has nothing to
// transcode. A web version already at the name is adopted whatever its bytes
// (amendment 463).
func (s *Service) transcode(dl wait.Deadline, r run) error {
	located, err := s.cfg.Catalog.Locate(s.cfg.Stamper, dl, r.Identity)
	if err != nil {
		return err
	}
	src := located.Value
	if src.Type != asset.Video && src.Type != asset.Audio {
		if src.Type == asset.Photo {
			_, err := s.cfg.Catalog.Transcoded(dl, r.Identity)
			return committed(err)
		}
		return fmt.Errorf("%w for transcode: %s", pipeline.ErrUnsupportedMedia, src.Type)
	}
	media := mediaOf(src.Type)
	var repo repofs.Repo
	var path repofs.Path
	if err := s.step(dl, r, states.StepTranscodeLoad, media, func() error {
		var err error
		repo, path, err = s.source(src, located.Cutover)
		return err
	}); err != nil {
		return err
	}
	name, ext := webVideo, ".mp4"
	if src.Type == asset.Audio {
		name, ext = webAudio, ".mp3"
	}
	return s.cfg.Scratch.With(ext, func(out hostfs.File) error {
		var copied bool
		if err := s.step(dl, r, states.StepTranscodeCompute, media, func() error {
			var err error
			if src.Type == asset.Video {
				copied, err = s.webVideo(dl, repo, path, out)
			} else {
				copied, err = s.webAudio(dl, repo, path, out)
			}
			return err
		}); err != nil {
			return err
		}
		return s.step(dl, r, states.StepTranscodePublish, media, func() error {
			art := repofs.ArtifactID{SourceFence: r.Fence.String(), Stage: transcodeDir, PipelineVersion: r.Version, Name: name}
			var err error
			if copied {
				_, err = s.cfg.Artifacts.PublishCopy(repo, art, path, src.Size)
			} else {
				_, err = s.cfg.Artifacts.PublishFile(repo, art, out)
			}
			if err != nil {
				return fmt.Errorf("publish %s: %w", name, err)
			}
			_, err = s.cfg.Catalog.Transcoded(dl, r.Identity)
			return committed(err)
		})
	})
}

// webVideo makes the web version of a video into out, or reports that the
// original is the web version (copied).
func (s *Service) webVideo(dl wait.Deadline, repo repofs.Repo, path repofs.Path, out hostfs.File) (copied bool, err error) {
	info, err := s.probeVideo(dl, repo, path)
	if err != nil {
		return false, err
	}
	if CopyVideo(info) {
		return true, nil
	}
	filter, w, h := ScaleOf(info)
	tools, accel, dst := s.cfg.FFmpeg, s.cfg.Accel, out.Path()
	if err := s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
		return ffmpeg.TranscodeVideo(dl, tools, abs, dst, filter, w, h, accel)
	}); err != nil {
		return false, fmt.Errorf("transcode video: %w", err)
	}
	return false, producedOutput(out)
}

// webAudio makes the web version of an audio into out, or reports that the
// original is the web version (copied).
func (s *Service) webAudio(dl wait.Deadline, repo repofs.Repo, path repofs.Path, out hostfs.File) (copied bool, err error) {
	info, err := s.probeAudio(dl, repo, path)
	if err != nil {
		return false, err
	}
	if CopyAudio(info) {
		return true, nil
	}
	tools, dst, bitrate, channels := s.cfg.FFmpeg, out.Path(), info.Bitrate, info.Channels
	if err := s.cfg.Reads.WithPinned(repo, path, func(abs string) error {
		return ffmpeg.TranscodeAudio(dl, tools, abs, dst, bitrate, channels)
	}); err != nil {
		return false, fmt.Errorf("transcode audio: %w", err)
	}
	return false, producedOutput(out)
}

// producedOutput is the check that ffmpeg wrote something: a file of at least
// one byte. It reads one byte more than it needs at most.
func producedOutput(f hostfs.File) error {
	b, err := f.ReadAll(1)
	if errors.Is(err, hostfs.ErrScratchTooLarge) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("transcode compute produced no output: %w", err)
	}
	if len(b) == 0 {
		return errors.New("transcode compute produced no output")
	}
	return nil
}
