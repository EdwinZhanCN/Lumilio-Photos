package ffmpeg

import (
	"fmt"
	"strconv"
	"strings"
)

// Accel names a hardware encoder family. Anything else, "none" and "" among
// them, is software.
type Accel string

const (
	AccelNone         Accel = "none"
	AccelVAAPI        Accel = "vaapi"
	AccelNVENC        Accel = "nvenc"
	AccelQSV          Accel = "qsv"
	AccelVideoToolbox Accel = "videotoolbox"
)

// vaapiDevice is the render node the old server hard-coded for VAAPI.
const vaapiDevice = "/dev/dri/renderD128"

// ResolveAccel turns the configured mode into the backend to use. "auto"
// picks VideoToolbox on macOS, VAAPI when the render node exists and none
// otherwise; the host facts are the caller's to read (legacy:
// processors/video_helpers.go:140-152). Other modes are returned lowered and
// trimmed.
func ResolveAccel(mode string, goos string, hasRenderNode bool) Accel {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m != "auto" {
		return Accel(m)
	}
	if goos == "darwin" {
		return AccelVideoToolbox
	}
	if hasRenderNode {
		return AccelVAAPI
	}
	return AccelNone
}

// known maps an unrecognised accelerator, the empty one included, to software.
func known(a Accel) Accel {
	switch a {
	case AccelVAAPI, AccelNVENC, AccelQSV, AccelVideoToolbox:
		return a
	case AccelNone:
	}
	return AccelNone
}

// ScaleFilter is the ffmpeg scale expression that constrains the long side's
// opposite: landscape (and square) by height, portrait by width, the other
// dimension -2 so ffmpeg keeps the aspect ratio and an even size (legacy:
// video_helpers.go:100-108).
func ScaleFilter(srcW, srcH, targetW, targetH int) string {
	if srcW >= srcH {
		return fmt.Sprintf("scale=-2:%d", targetH)
	}
	return fmt.Sprintf("scale=%d:-2", targetW)
}

// Bitrates is maxrate and bufsize for an output of w x h: one kbit/s per 300
// pixels, at least 2000k, the buffer twice that (video_helpers.go:111-118).
func Bitrates(w, h int) (maxrate, bufsize string) {
	rate := w * h / 300
	if rate < 2000 {
		rate = 2000
	}
	return fmt.Sprintf("%dk", rate), fmt.Sprintf("%dk", rate*2)
}

func (o Options) threadsArg() []string {
	t := o.Threads
	if t <= 0 {
		t = 1
	}
	return []string{"-threads", strconv.Itoa(t)}
}

func (o Options) presetArg() []string {
	p := o.SoftwarePreset
	if p == "" {
		p = "veryfast"
	}
	return []string{"-preset", p}
}

// TranscodeVideoArgs is the argument list that makes an H.264/AAC MP4 of the
// video at in, written to out, scaled by scale ("scale=-2:1080"). w and h
// estimate the output size for the rate limits. Five encoders: VAAPI, NVENC,
// QSV, VideoToolbox, and libx264 for everything else (legacy:
// video_helpers.go:156-278).
func (o Options) TranscodeVideoArgs(in, out, scale string, w, h int, accel Accel) ([]string, error) {
	if err := checkPaths(in, out); err != nil {
		return nil, err
	}
	const prefix = "scale="
	if len(scale) < len(prefix) || scale[:len(prefix)] != prefix {
		return nil, fmt.Errorf("%w: scale filter %q", ErrBadRequest, scale)
	}
	scaleExpr := scale[len(prefix):]
	maxrate, bufsize := Bitrates(w, h)
	accel = known(accel)
	tail := []string{"-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", "-avoid_negative_ts", "make_zero"}
	finish := func(a []string) []string { return append(a, "-f", "mp4", "-y", out) }
	maps := []string{"-map", "0:v:0", "-map", "0:a?"}
	rates := []string{"-maxrate", maxrate, "-bufsize", bufsize}
	accel = known(accel)
	var args []string
	switch accel {
	case AccelVAAPI:
		args = append(args, "-vaapi_device", vaapiDevice, "-hwaccel", "vaapi", "-hwaccel_output_format", "vaapi", "-i", in)
		args = append(args, maps...)
		args = append(args, "-vf", "scale_vaapi="+scaleExpr, "-c:v", "h264_vaapi", "-qp", "23")
		args = append(args, rates...)
		args = append(args, tail...)
		return finish(args), nil
	case AccelNVENC:
		args = append(args, "-i", in)
		args = append(args, maps...)
		args = append(args, "-c:v", "h264_nvenc", "-preset", "p4", "-qp", "23")
		args = append(args, rates...)
		args = append(args, "-vf", scale)
		args = append(args, tail...)
		return finish(args), nil
	case AccelQSV:
		args = append(args, "-i", in)
		args = append(args, maps...)
		args = append(args, "-c:v", "h264_qsv", "-global_quality", "23")
		args = append(args, rates...)
		args = append(args, "-vf", scale)
		args = append(args, tail...)
		return finish(args), nil
	case AccelVideoToolbox:
		args = append(args, "-i", in)
		args = append(args, maps...)
		args = append(args, "-c:v", "h264_videotoolbox", "-realtime", "0")
		args = append(args, rates...)
		args = append(args, "-vf", scale)
		args = append(args, tail...)
		return finish(args), nil
	case AccelNone:
		args = append(args, "-i", in)
		args = append(args, maps...)
		args = append(args, "-c:v", "libx264")
		args = append(args, o.presetArg()...)
		args = append(args, "-crf", "23")
		args = append(args, rates...)
		args = append(args, "-vf", scale)
		args = append(args, tail...)
		args = append(args, o.threadsArg()...)
		return finish(args), nil
	}
	return nil, fmt.Errorf("%w: unreachable", ErrBadRequest)
}

// ThumbnailTime is the seek position of a video's representative frame: one
// second in, and for a clip under ten seconds a tenth of its length truncated
// to whole seconds (video_helpers.go:306-312).
func ThumbnailTime(durationSeconds float64) string {
	if durationSeconds > 0 && durationSeconds < 10 {
		return fmt.Sprintf("00:00:%02d", int(durationSeconds*0.1))
	}
	return "00:00:01"
}

// VideoFrameArgs extracts one JPEG frame at the seek position at, fitted
// inside 1920x1080 and never enlarged.
func (o Options) VideoFrameArgs(in, out, at string, accel Accel) ([]string, error) {
	if err := checkPaths(in, out); err != nil {
		return nil, err
	}
	var args []string
	switch accel {
	case AccelVAAPI:
		args = append(args, "-hwaccel", "vaapi", "-vaapi_device", vaapiDevice)
	case AccelVideoToolbox:
		args = append(args, "-hwaccel", "videotoolbox")
	case AccelNVENC:
		args = append(args, "-hwaccel", "cuda")
	case AccelQSV:
		args = append(args, "-hwaccel", "qsv")
	case AccelNone:
	}
	args = append(args,
		"-ss", at,
		"-i", in,
		"-vframes", "1",
		"-q:v", "2",
		"-vf", "scale='min(1920,iw)':'min(1080,ih)':force_original_aspect_ratio=decrease",
	)
	args = append(args, o.threadsArg()...)
	return append(args, "-f", "mjpeg", "-y", out), nil
}

// AudioTranscodeArgs makes an MP3 of the audio at in. The target bitrate is
// 128k for a source below 192 kbit/s and 192k otherwise (including unknown);
// the output is stereo unless the source has one channel (legacy:
// audio_helpers.go:96-141).
func (o Options) AudioTranscodeArgs(in, out string, sourceBitrate, sourceChannels int) ([]string, error) {
	if err := checkPaths(in, out); err != nil {
		return nil, err
	}
	bitrate := "192k"
	if sourceBitrate > 0 && sourceBitrate < 192000 {
		bitrate = "128k"
	}
	channels := "2"
	if sourceChannels == 1 {
		channels = "1"
	}
	args := []string{"-i", in, "-c:a", "libmp3lame", "-b:a", bitrate, "-q:a", "2", "-ar", "44100", "-ac", channels}
	args = append(args, o.threadsArg()...)
	return append(args, "-f", "mp3", "-y", out), nil
}

// WaveformArgs draws the waveform of the audio at in as one 1200x200 PNG.
func WaveformArgs(in, out string) ([]string, error) {
	if err := checkPaths(in, out); err != nil {
		return nil, err
	}
	return []string{
		"-i", in,
		"-filter_complex", "showwavespic=s=1200x200:colors=0x3b82f6[v]",
		"-map", "[v]", "-frames:v", "1", "-f", "image2", "-y", out,
	}, nil
}

// ArtworkArgs writes the first embedded picture of the audio at in, fitted
// inside 1024x1024, as a PNG to standard output. A file with no picture
// produces no output and exits 0.
func (o Options) ArtworkArgs(in string) ([]string, error) {
	if err := checkPaths(in, "x"); err != nil {
		return nil, err
	}
	args := append([]string{"-v", "error", "-nostdin"}, o.threadsArg()...)
	args = append(args, "-i", in,
		"-map", "0:v:0?", "-an", "-frames:v", "1",
		"-vf", "scale=1024:1024:force_original_aspect_ratio=decrease")
	args = append(args, o.threadsArg()...)
	return append(args, "-f", "image2pipe", "-c:v", "png", "pipe:1"), nil
}

// ProbeArgs is ffprobe's argument list for the first stream of the type
// ("v:0" or "a:0"): the format and the streams, as JSON.
func ProbeArgs(path, stream string) ([]string, error) {
	if err := checkPaths(path, "x"); err != nil {
		return nil, err
	}
	return []string{
		"-v", "quiet", "-print_format", "json",
		"-show_format", "-show_streams", "-select_streams", stream,
		path,
	}, nil
}
