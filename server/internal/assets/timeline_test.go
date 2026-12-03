package assets

import (
	"testing"
	"time"

	"server/internal/catalog"
)

func TestBucketTimelineTimestampsRespectsCaptureOffsetAndOffsets(t *testing.T) {
	tokyoOffset := int32(9 * 60)
	utcMinus5 := int32(-5 * 60)

	rows := []catalog.TimelineTimestampRow{
		// 2026-08-31 20:00 UTC + 9h = 2026-09-01 05:00 -> 2026-09 (offset 0)
		{SortTimeMicros: time.Date(2026, 8, 31, 20, 0, 0, 0, time.UTC).UnixMicro(), CaptureOffsetMinutes: &tokyoOffset},
		// 2026-08-15 12:00 UTC -> 2026-08 (offset 1)
		{SortTimeMicros: time.Date(2026, 8, 15, 12, 0, 0, 0, time.UTC).UnixMicro()},
		// 2026-08-01 02:00 UTC - 5h = 2026-07-31 21:00 -> 2026-07 (offset 2)
		{SortTimeMicros: time.Date(2026, 8, 1, 2, 0, 0, 0, time.UTC).UnixMicro(), CaptureOffsetMinutes: &utcMinus5},
		// 2026-07-10 08:00 UTC -> 2026-07 (count 2, offset stays 2)
		{SortTimeMicros: time.Date(2026, 7, 10, 8, 0, 0, 0, time.UTC).UnixMicro()},
	}

	got := bucketTimelineTimestamps(rows, "date_captured", "UTC")
	if got.TotalVisible != 4 {
		t.Fatalf("total_visible=%d, want 4", got.TotalVisible)
	}
	want := []TimelineBucket{
		{Month: "2026-09", Count: 1, Offset: 0},
		{Month: "2026-08", Count: 1, Offset: 1},
		{Month: "2026-07", Count: 2, Offset: 2},
	}
	if len(got.Buckets) != len(want) {
		t.Fatalf("buckets=%+v, want %+v", got.Buckets, want)
	}
	for i := range want {
		if got.Buckets[i] != want[i] {
			t.Fatalf("bucket[%d]=%+v, want %+v", i, got.Buckets[i], want[i])
		}
	}
}

func TestBucketTimelineTimestampsUsesViewerTimezoneForRecentlyAdded(t *testing.T) {
	tokyoOffset := int32(9 * 60)
	rows := []catalog.TimelineTimestampRow{
		// In recently_added mode, capture_offset_minutes is ignored and viewer_timezone applies:
		// 2026-08-31 20:00 UTC in America/New_York (-04:00) -> 2026-08-31 16:00 -> 2026-08.
		{SortTimeMicros: time.Date(2026, 8, 31, 20, 0, 0, 0, time.UTC).UnixMicro(), CaptureOffsetMinutes: &tokyoOffset},
	}

	got := bucketTimelineTimestamps(rows, "recently_added", "America/New_York")
	if len(got.Buckets) != 1 || got.Buckets[0].Month != "2026-08" || got.Buckets[0].Count != 1 || got.Buckets[0].Offset != 0 {
		t.Fatalf("buckets=%+v, want [{2026-08 1 0}]", got.Buckets)
	}
}
