package browse

import (
	"errors"
	"strings"
	"time"
)

// YearCount is how many photos one year has.
type YearCount struct {
	Year  int
	Count int64
}

// HeatmapInput is the days a daily-activity request names: a calendar year, an
// inclusive date range, or the last days; zero is absent.
type HeatmapInput struct {
	Year      int
	StartDate string
	EndDate   string
	Days      int
}

const heatmapDateLayout = "2006-01-02"

// HeatmapRange resolves the heatmap's days in now's zone. A year wins over a
// range, a range over the deprecated days, and none is the current year
// (legacy: api/assets heatmapRange). A refusal is ErrInvalid.
func HeatmapRange(in HeatmapInput, now time.Time) (start, end time.Time, err error) {
	loc := now.Location()
	startRaw, endRaw := strings.TrimSpace(in.StartDate), strings.TrimSpace(in.EndDate)
	if in.Year != 0 {
		if startRaw != "" || endRaw != "" {
			return time.Time{}, time.Time{}, invalidf("%v", errors.New("year cannot be combined with start_date/end_date"))
		}
		start, end = calendarYear(in.Year, loc)
		return start, end, nil
	}
	if startRaw != "" || endRaw != "" {
		if startRaw == "" || endRaw == "" {
			return time.Time{}, time.Time{}, invalidf("%v", errors.New("start_date and end_date must be provided together"))
		}
		s, err := time.ParseInLocation(heatmapDateLayout, startRaw, loc)
		if err != nil {
			return time.Time{}, time.Time{}, invalidf("%v", errors.New("invalid start_date format. Expected YYYY-MM-DD"))
		}
		e, err := time.ParseInLocation(heatmapDateLayout, endRaw, loc)
		if err != nil {
			return time.Time{}, time.Time{}, invalidf("%v", errors.New("invalid end_date format. Expected YYYY-MM-DD"))
		}
		if e.Before(s) {
			return time.Time{}, time.Time{}, invalidf("%v", errors.New("end_date must be on or after start_date"))
		}
		return s, e.AddDate(0, 0, 1).Add(-time.Nanosecond), nil
	}
	if in.Days != 0 {
		return now.AddDate(0, 0, -in.Days), now, nil
	}
	start, end = calendarYear(now.Year(), loc)
	return start, end, nil
}

func calendarYear(year int, loc *time.Location) (time.Time, time.Time) {
	start := time.Date(year, time.January, 1, 0, 0, 0, 0, loc)
	end := time.Date(year+1, time.January, 1, 0, 0, 0, 0, loc).Add(-time.Nanosecond)
	return start, end
}
