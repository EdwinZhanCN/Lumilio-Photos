// Package ffmpeg builds the argument lists of ffmpeg and ffprobe and parses
// ffprobe's JSON (DESIGN 12). The programs and their paths come from the
// manifest (amendment 420); a media file is given as a path (`-i <path>`),
// never on standard input, and proc refuses a standard input for them
// (amendment 421). Paths are pinned by the caller (WithPinned) and arrive
// here as strings.
package ffmpeg

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"lumilio.dev/server/internal/kernel/wait"
	"lumilio.dev/server/internal/native/proc"
)

// Options are what the manifest hands ffmpeg: ffmpeg_threads and
// ffmpeg_software_preset (DESIGN 8, the old execution.ToolSession). Zero
// threads mean 1 and an empty preset "veryfast".
type Options struct {
	Threads        int
	SoftwarePreset string
}

var (
	// ErrBadRequest: a path or filter that cannot be passed to the program.
	ErrBadRequest = errors.New("ffmpeg: bad request")
	// ErrNotProgram: a program of proc.Programs other than the one expected.
	ErrNotProgram = errors.New("ffmpeg: wrong program")
)

// Tools holds the ffmpeg and ffprobe programs and the options of a run. Its
// runs are the package functions below, not methods (amendment 462): a
// WithPinned literal calls package functions and passes the value as an argument.
type Tools struct {
	ffmpeg, ffprobe proc.Program
	opts            Options
}

// New makes Tools over the ffmpeg and ffprobe programs of proc.Programs.
func New(ffmpeg, ffprobe proc.Program, o Options) (*Tools, error) {
	if ffmpeg.Name() != "ffmpeg" {
		return nil, fmt.Errorf("%w: %q for ffmpeg", ErrNotProgram, ffmpeg.Name())
	}
	if ffprobe.Name() != "ffprobe" {
		return nil, fmt.Errorf("%w: %q for ffprobe", ErrNotProgram, ffprobe.Name())
	}
	return &Tools{ffmpeg: ffmpeg, ffprobe: ffprobe, opts: o}, nil
}

// checkPaths refuses an empty path, a NUL byte (proc refuses it too) and a
// path that would be read as an option. The input follows "-i", so only the
// output position needs the dash rule, but one rule for both is the
// conservative reading.
func checkPaths(paths ...string) error {
	for _, p := range paths {
		if p == "" {
			return fmt.Errorf("%w: empty path", ErrBadRequest)
		}
		if strings.HasPrefix(p, "-") {
			return fmt.Errorf("%w: path %q starts with a dash", ErrBadRequest, p)
		}
	}
	return nil
}

func anyOutput([]byte) error { return nil }

func runFFmpeg(dl wait.Deadline, t *Tools, args []string, validate func([]byte) error) (proc.Result, error) {
	res, err := proc.Run(dl, proc.Cmd{Program: t.ffmpeg, Args: args}, validate)
	if err != nil {
		return proc.Result{}, fmt.Errorf("ffmpeg: %w", err)
	}
	return res, nil
}

// TranscodeVideo runs the transcode of TranscodeVideoArgs. Success means
// ffmpeg exited 0; the file at out is the caller's to open and check.
func TranscodeVideo(dl wait.Deadline, t *Tools, in, out, scale string, w, h int, accel Accel) error {
	args, err := t.opts.TranscodeVideoArgs(in, out, scale, w, h, accel)
	if err != nil {
		return err
	}
	_, err = runFFmpeg(dl, t, args, anyOutput)
	return err
}

// VideoFrame runs VideoFrameArgs.
func VideoFrame(dl wait.Deadline, t *Tools, in, out, at string, accel Accel) error {
	args, err := t.opts.VideoFrameArgs(in, out, at, accel)
	if err != nil {
		return err
	}
	_, err = runFFmpeg(dl, t, args, anyOutput)
	return err
}

// TranscodeAudio runs AudioTranscodeArgs.
func TranscodeAudio(dl wait.Deadline, t *Tools, in, out string, sourceBitrate, sourceChannels int) error {
	args, err := t.opts.AudioTranscodeArgs(in, out, sourceBitrate, sourceChannels)
	if err != nil {
		return err
	}
	_, err = runFFmpeg(dl, t, args, anyOutput)
	return err
}

// Waveform runs WaveformArgs. The old server ignored its failure (the
// waveform is optional); that decision is the caller's, the error is returned.
func Waveform(dl wait.Deadline, t *Tools, in, out string) error {
	args, err := WaveformArgs(in, out)
	if err != nil {
		return err
	}
	_, err = runFFmpeg(dl, t, args, anyOutput)
	return err
}

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

// Artwork returns the embedded picture of the audio at in as a PNG, or nil
// when the file has none. A file without a picture makes ffmpeg exit non-zero
// ("Output file does not contain any stream"); like the old server
// (audio_helpers.go:269-288) any ffmpeg failure is "no artwork", since the
// file still publishes its waveform and stays playable. Only deadline and
// cancellation errors, start errors and bad requests come back. Output that
// is not a PNG fails the run.
func Artwork(dl wait.Deadline, t *Tools, in string) ([]byte, error) {
	args, err := t.opts.ArtworkArgs(in)
	if err != nil {
		return nil, err
	}
	res, err := runFFmpeg(dl, t, args, func(b []byte) error {
		if len(b) != 0 && !bytes.HasPrefix(b, pngSignature) {
			return errors.New("artwork is not a PNG")
		}
		return nil
	})
	if errors.Is(err, proc.ErrExit) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(res.Stdout) == 0 {
		return nil, nil
	}
	return res.Stdout, nil
}

func probe(dl wait.Deadline, t *Tools, path, stream string) ([]byte, error) {
	args, err := ProbeArgs(path, stream)
	if err != nil {
		return nil, err
	}
	res, err := proc.Run(dl, proc.Cmd{Program: t.ffprobe, Args: args}, func(b []byte) error {
		_, err := decodeProbe(b)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("ffprobe: %w", err)
	}
	return res.Stdout, nil
}

// ProbeVideo reads the dimensions, codec, frame rate, duration and bit rate
// of the first video stream of the file at path.
func ProbeVideo(dl wait.Deadline, t *Tools, path string) (VideoInfo, error) {
	out, err := probe(dl, t, path, "v:0")
	if err != nil {
		return VideoInfo{}, err
	}
	return ParseVideoProbe(out)
}

// ProbeAudio reads the sample rate, channels, codec, duration and bit rate of
// the first audio stream of the file at path.
func ProbeAudio(dl wait.Deadline, t *Tools, path string) (AudioInfo, error) {
	out, err := probe(dl, t, path, "a:0")
	if err != nil {
		return AudioInfo{}, err
	}
	return ParseAudioProbe(out)
}
