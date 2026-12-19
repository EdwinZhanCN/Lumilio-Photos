package browse

import (
	"sort"
	"testing"
	"time"
)

func micros(y int, m time.Month, d, h int) int64 {
	return time.Date(y, m, d, h, 0, 0, 0, time.UTC).UnixMicro()
}

func TestBucketTimelineEmpty(t *testing.T) {
	tl := BucketTimeline(nil, "", "")
	if tl.Buckets == nil || len(tl.Buckets) != 0 || tl.TotalVisible != 0 {
		t.Errorf("empty = %+v", tl)
	}
}

func TestBucketTimeline(t *testing.T) {
	off := func(v int64) *int64 { return &v }
	rows := []TimelineRow{
		{SortMicros: micros(2025, 12, 31, 20)},
		{SortMicros: micros(2025, 12, 1, 0)},
		{SortMicros: micros(2025, 11, 30, 23)},
		{SortMicros: micros(2025, 11, 2, 0)},
		{SortMicros: micros(2025, 10, 31, 23), CaptureOffsetMinutes: off(120)}, // 01:00 on November 1st where it was taken
		{SortMicros: micros(2025, 10, 1, 0)},
	}
	utc := BucketTimeline(rows, SortDateCaptured, "")
	want := []TimelineBucket{{"2025-12", 2, 0}, {"2025-11", 3, 2}, {"2025-10", 1, 5}}
	if utc.TotalVisible != 6 || len(utc.Buckets) != len(want) {
		t.Fatalf("utc = %+v", utc)
	}
	for i, b := range want {
		if utc.Buckets[i] != b {
			t.Errorf("utc bucket %d = %+v, want %+v", i, utc.Buckets[i], b)
		}
	}
	// By upload time the capture offset is not read, and the viewer's zone places the row.
	added := BucketTimeline(rows, SortRecentlyAdded, "")
	if added.Buckets[1].Count != 2 || added.Buckets[2].Count != 2 {
		t.Errorf("recently added = %+v", added)
	}
	tokyo := BucketTimeline(rows[:1], SortRecentlyAdded, "Asia/Tokyo") // 2026-01-01 05:00 there
	if tokyo.Buckets[0].Month != "2026-01" {
		t.Errorf("tokyo = %+v", tokyo)
	}
	if got := BucketTimeline(rows[:1], SortRecentlyAdded, "Mars/Olympus"); got.Buckets[0].Month != "2025-12" {
		t.Errorf("unknown zone = %+v", got)
	}
}

// Over rows in gallery order (newest first), the buckets partition the rows:
// the counts add up, the offsets are the indexes of each month's first row and
// strictly increase as the months get older, and the months are newest first.
func TestBucketTimelineInvariants(t *testing.T) {
	rng := newRng(11)
	for round := 0; round < 200; round++ {
		n := rng.Intn(60)
		rows := make([]TimelineRow, n)
		for i := range rows {
			rows[i].SortMicros = time.Date(2020+rng.Intn(5), time.Month(1+rng.Intn(12)), 1+rng.Intn(28), rng.Intn(24), 0, 0, 0, time.UTC).UnixMicro()
			if rng.Intn(3) == 0 {
				v := int64(rng.Intn(1681) - 840)
				rows[i].CaptureOffsetMinutes = &v
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].SortMicros > rows[j].SortMicros })
		for _, sortBy := range []string{SortDateCaptured, SortRecentlyAdded} {
			tl := BucketTimeline(rows, sortBy, "Europe/Paris")
			if tl.TotalVisible != n {
				t.Fatalf("total %d of %d rows", tl.TotalVisible, n)
			}
			sum := 0
			for i, b := range tl.Buckets {
				sum += b.Count
				if b.Count < 1 || b.Offset < 0 || b.Offset >= n {
					t.Fatalf("bucket %+v of %d rows", b, n)
				}
				if i > 0 && tl.Buckets[i-1].Month <= b.Month {
					t.Fatalf("months are not newest first: %v", tl.Buckets)
				}
			}
			if sum != n {
				t.Fatalf("counts add up to %d of %d rows", sum, n)
			}
			// Without a zone shift a month is a run of the ordered rows, so its offset is where the count before it ends.
			if sortBy == SortRecentlyAdded {
				at := 0
				for _, b := range tl.Buckets {
					if b.Offset != at {
						t.Fatalf("offsets of a sorted list: %v", tl.Buckets)
					}
					at += b.Count
				}
			}
		}
	}
}
