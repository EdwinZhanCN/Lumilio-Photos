package ffmpeg

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"lumilio.dev/server/internal/kernel/wait"
)

// formatTimestamp is HH:MM:SS.mmm of ms; a negative instant is zero (legacy:
// video_semantic_frames.go formatFFmpegTimestamp).
func formatTimestamp(ms int32) string {
	if ms < 0 {
		ms = 0
	}
	total := int(ms)
	h := total / 3_600_000
	total %= 3_600_000
	m := total / 60_000
	total %= 60_000
	return fmt.Sprintf("%02d:%02d:%02d.%03d", h, m, total/1000, total%1000)
}

// SemanticFrameArgs extracts one JPEG frame at ms: the old extractFrameAt
// arguments, with no hardware acceleration and no scaling (legacy:
// processors/video_semantic_frames.go:160-176).
func (o Options) SemanticFrameArgs(in, out string, ms int32) ([]string, error) {
	if err := checkPaths(in, out); err != nil {
		return nil, err
	}
	args := []string{"-ss", formatTimestamp(ms), "-i", in, "-frames:v", "1", "-q:v", "2", "-f", "image2", "-y"}
	args = append(args, o.threadsArg()...)
	return append(args, out), nil
}

// SemanticFrame runs SemanticFrameArgs; the file at out is the caller's to read.
func SemanticFrame(dl wait.Deadline, t *Tools, in, out string, ms int32) error {
	args, err := t.opts.SemanticFrameArgs(in, out, ms)
	if err != nil {
		return err
	}
	_, err = runFFmpeg(dl, t, args, anyOutput)
	return err
}

// SceneArgs is the scene-detection run: the frames whose scene score passes
// threshold, listed by showinfo on standard error (legacy:
// video_semantic_frames.go:209-222).
func SceneArgs(in string, threshold float64) ([]string, error) {
	if err := checkPaths(in); err != nil {
		return nil, err
	}
	if math.IsNaN(threshold) || math.IsInf(threshold, 0) {
		return nil, fmt.Errorf("%w: scene threshold %v", ErrBadRequest, threshold)
	}
	filter := fmt.Sprintf("select='gt(scene,%g)',showinfo", threshold)
	return []string{"-i", in, "-vf", filter, "-vsync", "vfr", "-f", "null", "-"}, nil
}

// ParseShowinfo reads every "pts_time:" of ffmpeg's standard error as
// milliseconds (rounded), drops those past round(durationSec*1000) when that
// is positive, and returns them sorted without repeats (legacy:
// video_semantic_frames.go:207-275).
func ParseShowinfo(stderr []byte, durationSec float64) []int32 {
	var out []int32
	for _, line := range strings.Split(string(stderr), "\n") {
		_, rest, ok := strings.Cut(line, "pts_time:")
		if !ok {
			continue
		}
		rest = strings.TrimLeft(rest, " \t")
		end := 0
		for end < len(rest) {
			c := rest[end]
			if (c < '0' || c > '9') && c != '.' && c != '-' && c != 'e' && c != 'E' && c != '+' {
				break
			}
			end++
		}
		if end == 0 {
			continue
		}
		sec, err := strconv.ParseFloat(rest[:end], 64)
		if err != nil || sec < 0 || sec*1000 > math.MaxInt32 {
			continue
		}
		out = append(out, int32(math.Round(sec*1000)))
	}
	if maxMs := int32(math.Max(0, math.Round(durationSec*1000))); maxMs > 0 && durationSec*1000 < math.MaxInt32 {
		out = slices.DeleteFunc(out, func(ts int32) bool { return ts > maxMs })
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// SceneCuts runs SceneArgs and returns the cut instants (ParseShowinfo). A run
// that ends in any error but the deadline's or a cancellation answers no cuts
// and no error, the old `_ = cmd.Run()`.
//
// TODO(port): the old parsed a failed run's standard error too (a non-zero
// exit "can still leave usable output"); proc.Run returns no output with an
// error, so a failed run's cuts are lost.
func SceneCuts(dl wait.Deadline, t *Tools, in string, threshold, durationSec float64) ([]int32, error) {
	args, err := SceneArgs(in, threshold)
	if err != nil {
		return nil, err
	}
	res, err := runFFmpeg(dl, t, args, anyOutput)
	if err != nil {
		if errors.Is(err, wait.ErrTimeout) || errors.Is(err, wait.ErrCancelled) {
			return nil, err
		}
		return nil, nil
	}
	return ParseShowinfo(res.Stderr, durationSec), nil
}
