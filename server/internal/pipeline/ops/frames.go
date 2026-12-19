package ops

import (
	"math"
	"sort"
)

// The sampling of a video's semantic frames (legacy:
// processors/video_semantic_frames.go). Pure: the timestamps are a function of
// the duration and the three knobs of the ML settings.

// ShortVideoSeconds is the length under which one frame at the middle is the
// whole sample.
const ShortVideoSeconds = 4.0

// Strategy is how the frames of a video are chosen.
type Strategy int

// The strategies: the middle frame, scene cuts, evenly spaced frames.
const (
	StrategyMidpoint Strategy = iota
	StrategyScene
	StrategyInterval
)

// ChooseStrategy is the strategy of a video of that length: under four seconds
// the middle frame, from the long threshold on evenly spaced frames, between
// the two the scene cuts.
func ChooseStrategy(durationSec float64, longThresholdSec int) Strategy {
	switch {
	case durationSec < ShortVideoSeconds:
		return StrategyMidpoint
	case durationSec >= float64(longThresholdSec):
		return StrategyInterval
	}
	return StrategyScene
}

// MidpointMs is the middle of the video in milliseconds, 0 for none.
func MidpointMs(durationSec float64) int32 {
	if durationSec <= 0 {
		return 0
	}
	return int32(math.Round(durationSec * 500))
}

// UniformMs is maxN timestamps at the middle of maxN equal parts of the video,
// sorted and without repeats.
func UniformMs(durationSec float64, maxN int) []int32 {
	if maxN <= 0 {
		return nil
	}
	if durationSec <= 0 {
		return []int32{0}
	}
	if maxN == 1 {
		return []int32{int32(math.Round(durationSec * 500))}
	}
	interval := durationSec / float64(maxN)
	out := make([]int32, 0, maxN)
	for i := range maxN {
		sec := (float64(i) + 0.5) * interval
		if sec >= durationSec {
			sec = durationSec - 0.001
		}
		out = append(out, int32(math.Round(max(sec, 0)*1000)))
	}
	return dedupeSorted(out)
}

// Subsample is at most maxN of the timestamps, spread evenly over the list.
func Subsample(ts []int32, maxN int) []int32 {
	if maxN <= 0 || len(ts) <= maxN {
		return ts
	}
	if maxN == 1 {
		return []int32{ts[len(ts)/2]}
	}
	out := make([]int32, 0, maxN)
	last := len(ts) - 1
	for i := range maxN {
		out = append(out, ts[int(math.Round(float64(i)*float64(last)/float64(maxN-1)))])
	}
	return dedupeSorted(out)
}

func dedupeSorted(ts []int32) []int32 {
	sort.Slice(ts, func(i, j int) bool { return ts[i] < ts[j] })
	out := make([]int32, 0, len(ts))
	for i, t := range ts {
		if i == 0 || t != out[len(out)-1] {
			out = append(out, t)
		}
	}
	return out
}

// Timestamps are the frames to extract from a video of that length. cuts are
// the scene cuts ffmpeg.SceneCuts found, used by the scene strategy only: none
// (len(cuts) == 0, not only nil) is the fallback the old server took when
// detection found no cut, evenly spaced frames; else at most maxN of the cuts
// (legacy: video_semantic_frames.go:123-146).
func Timestamps(durationSec float64, maxN, longThresholdSec int, cuts []int32) []int32 {
	switch ChooseStrategy(durationSec, longThresholdSec) {
	case StrategyMidpoint:
		return []int32{MidpointMs(durationSec)}
	case StrategyScene:
		if len(cuts) > 0 {
			return Subsample(cuts, maxN)
		}
	case StrategyInterval:
	}
	return UniformMs(durationSec, maxN)
}
