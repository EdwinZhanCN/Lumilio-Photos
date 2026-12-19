package ops_test

import (
	"slices"
	"testing"
	"testing/quick"

	"lumilio.dev/server/internal/pipeline/ops"
)

func TestTheStrategyFollowsTheLengthOfTheVideo(t *testing.T) {
	for _, tc := range []struct {
		duration float64
		long     int
		want     ops.Strategy
	}{
		{0, 120, ops.StrategyMidpoint}, {3.99, 120, ops.StrategyMidpoint}, {4, 120, ops.StrategyScene}, {119.9, 120, ops.StrategyScene},
		{120, 120, ops.StrategyInterval}, {3600, 120, ops.StrategyInterval}, {4, 4, ops.StrategyInterval},
	} {
		if got := ops.ChooseStrategy(tc.duration, tc.long); got != tc.want {
			t.Errorf("%.2fs with long threshold %d: %d, want %d", tc.duration, tc.long, got, tc.want)
		}
	}
}

func TestTimestampsAreSortedDistinctAndInsideTheVideo(t *testing.T) {
	err := quick.Check(func(tenths uint16, maxN uint8, long uint8) bool {
		duration := float64(tenths) / 10
		n, threshold := int(maxN%16)+1, int(long)+1
		ts := ops.Timestamps(duration, n, threshold, nil)
		if len(ts) == 0 || len(ts) > max(n, 1) || !slices.IsSorted(ts) {
			return false
		}
		for i, v := range ts {
			if v < 0 || float64(v) > duration*1000+1 || (i > 0 && v == ts[i-1]) {
				return false
			}
		}
		return true
	}, nil)
	if err != nil {
		t.Error(err)
	}
}

func TestTimestampsOfTheThreeLengths(t *testing.T) {
	if got := ops.Timestamps(2, 8, 120, []int32{5}); !slices.Equal(got, []int32{1000}) {
		t.Errorf("a short video: %v, want its middle", got)
	}
	if got := ops.Timestamps(10, 4, 120, nil); !slices.Equal(got, []int32{1250, 3750, 6250, 8750}) {
		t.Errorf("a scene-length video with no cuts falls back to even spacing: %v", got)
	}
	// len(cuts) == 0, not cuts == nil, is "no cuts" (legacy: video_semantic_frames.go:137)
	if got := ops.Timestamps(10, 4, 120, []int32{}); !slices.Equal(got, []int32{1250, 3750, 6250, 8750}) {
		t.Errorf("an empty list of cuts is no cuts: %v", got)
	}
	if got := ops.Timestamps(10, 4, 120, []int32{2000, 4000, 4500, 5000, 6000, 7000, 9000}); !slices.Equal(got, []int32{2000, 4500, 6000, 9000}) {
		t.Errorf("scene cuts, at most four of them spread over the list: %v", got)
	}
	if got := ops.Timestamps(10, 4, 120, []int32{3000}); !slices.Equal(got, []int32{3000}) {
		t.Errorf("fewer cuts than frames are all kept: %v", got)
	}
	if got := ops.Timestamps(600, 3, 120, []int32{1, 2, 3}); !slices.Equal(got, []int32{100000, 300000, 500000}) {
		t.Errorf("a long video: %v", got)
	}
	if got := ops.Timestamps(0, 8, 120, nil); !slices.Equal(got, []int32{0}) {
		t.Errorf("no duration: %v", got)
	}
}

func TestSubsampleKeepsTheEndsAndTheBound(t *testing.T) {
	ts := []int32{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}
	if got := ops.Subsample(ts, 4); !slices.Equal(got, []int32{1, 4, 7, 10}) {
		t.Errorf("%v", got)
	}
	if got := ops.Subsample(ts, 1); !slices.Equal(got, []int32{6}) {
		t.Errorf("one: %v", got)
	}
	if got := ops.Subsample(ts, 20); !slices.Equal(got, ts) {
		t.Errorf("more than there are: %v", got)
	}
	if got := ops.Subsample(ts, 0); !slices.Equal(got, ts) {
		t.Errorf("no bound: %v", got)
	}
}
