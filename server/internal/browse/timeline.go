package browse

import (
	"fmt"
	"sort"
	"time"
)

// TimelineRow is the ordering instant (Unix microseconds) of one visible
// browse row and the UTC offset its capture carried, in minutes.
type TimelineRow struct {
	SortMicros           int64
	CaptureOffsetMinutes *int64
}

// TimelineBucket is one calendar month with the 0-based list offset of its
// first visible row.
type TimelineBucket struct {
	Month  string
	Count  int
	Offset int
}

// Timeline is the monthly buckets, newest first, and the number of visible
// rows.
type Timeline struct {
	Buckets      []TimelineBucket
	TotalVisible int
}

// BucketTimeline groups the rows of the gallery, in gallery order, by month. A
// capture-sorted row with a capture offset is placed by the clock of its
// place; every other row by the viewer's zone (legacy:
// assets.bucketTimelineTimestamps). An offset is the index of the month's
// first row, so it is the offset of the list page that starts the month.
func BucketTimeline(rows []TimelineRow, sortBy, viewerTimezone string) Timeline {
	if len(rows) == 0 {
		return Timeline{Buckets: []TimelineBucket{}}
	}
	loc := ViewerLocation(viewerTimezone)
	useCaptureOffset := sortBy != SortRecentlyAdded

	byMonth := make(map[string]*TimelineBucket, 32)
	for index, row := range rows {
		ts := time.UnixMicro(row.SortMicros).UTC()
		var year int
		var month time.Month
		if useCaptureOffset && row.CaptureOffsetMinutes != nil {
			shifted := ts.Add(time.Duration(*row.CaptureOffsetMinutes) * time.Minute)
			year, month = shifted.Year(), shifted.Month()
		} else {
			local := ts.In(loc)
			year, month = local.Year(), local.Month()
		}
		key := fmt.Sprintf("%04d-%02d", year, int(month))
		b, ok := byMonth[key]
		if !ok {
			b = &TimelineBucket{Month: key, Offset: index}
			byMonth[key] = b
		}
		b.Count++
	}
	buckets := make([]TimelineBucket, 0, len(byMonth))
	for _, b := range byMonth {
		buckets = append(buckets, *b)
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].Month > buckets[j].Month })
	return Timeline{Buckets: buckets, TotalVisible: len(rows)}
}
