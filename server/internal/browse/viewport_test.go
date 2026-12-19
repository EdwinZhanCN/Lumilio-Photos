package browse

import (
	"errors"
	"testing"
	"time"
)

func TestViewport(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	ok := []Viewport{
		{}, {South: f(-90), North: f(90), West: f(-180), East: f(180)}, {South: f(48), North: f(49), West: f(2), East: f(3)},
		{South: f(-90), North: f(90), West: f(100), East: f(-170)}, {South: f(5), North: f(5), West: f(0), East: f(0)},
	}
	for i, v := range ok {
		if err := v.Validate(); err != nil {
			t.Errorf("ok %d: %v", i, err)
		}
	}
	bad := map[string]Viewport{
		"partial":       {South: f(48), North: f(49)},
		"three of four": {South: f(48), North: f(49), West: f(2)},
		"inverted":      {South: f(49), North: f(48), West: f(2), East: f(3)},
		"south range":   {South: f(-91), North: f(0), West: f(0), East: f(0)},
		"north range":   {South: f(0), North: f(91), West: f(0), East: f(0)},
		"west range":    {South: f(0), North: f(1), West: f(-181), East: f(3)},
		"east range":    {South: f(0), North: f(1), West: f(0), East: f(181)},
	}
	for name, v := range bad {
		if err := v.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestHeatmapRange(t *testing.T) {
	loc := time.FixedZone("x", 3600)
	now := time.Date(2026, 5, 17, 10, 0, 0, 0, loc)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, loc) }
	s, e, err := HeatmapRange(HeatmapInput{}, now)
	if err != nil || !s.Equal(day(2026, 1, 1)) || !e.Equal(day(2027, 1, 1).Add(-time.Nanosecond)) {
		t.Errorf("default = %v %v %v", s, e, err)
	}
	s, e, err = HeatmapRange(HeatmapInput{Year: 2024}, now)
	if err != nil || !s.Equal(day(2024, 1, 1)) || !e.Equal(day(2025, 1, 1).Add(-time.Nanosecond)) {
		t.Errorf("year = %v %v %v", s, e, err)
	}
	s, e, err = HeatmapRange(HeatmapInput{StartDate: "2025-02-27", EndDate: " 2025-03-01 "}, now)
	if err != nil || !s.Equal(day(2025, 2, 27)) || !e.Equal(day(2025, 3, 2).Add(-time.Nanosecond)) {
		t.Errorf("range = %v %v %v", s, e, err)
	}
	s, e, err = HeatmapRange(HeatmapInput{StartDate: "2025-02-27", EndDate: "2025-02-27"}, now)
	if err != nil || e.Sub(s) != 24*time.Hour-time.Nanosecond {
		t.Errorf("one day = %v %v %v", s, e, err)
	}
	s, e, err = HeatmapRange(HeatmapInput{Days: 30}, now)
	if err != nil || !e.Equal(now) || !s.Equal(now.AddDate(0, 0, -30)) {
		t.Errorf("days = %v %v %v", s, e, err)
	}
	// A year wins over the days; the days are read only when nothing else is given.
	if s, _, _ = HeatmapRange(HeatmapInput{Year: 2020, Days: 3}, now); !s.Equal(day(2020, 1, 1)) {
		t.Errorf("year with days = %v", s)
	}
	if s, _, _ = HeatmapRange(HeatmapInput{StartDate: "2025-01-01", EndDate: "2025-01-02", Days: 3}, now); !s.Equal(day(2025, 1, 1)) {
		t.Errorf("range with days = %v", s)
	}
	for name, in := range map[string]HeatmapInput{
		"year with start":      {Year: 2024, StartDate: "2024-01-01"},
		"year with end":        {Year: 2024, EndDate: "2024-01-01"},
		"start alone":          {StartDate: "2024-01-01"},
		"end alone":            {EndDate: "2024-01-01"},
		"bad start":            {StartDate: "01/01/2024", EndDate: "2024-01-02"},
		"bad end":              {StartDate: "2024-01-01", EndDate: "tomorrow"},
		"end before start":     {StartDate: "2024-01-02", EndDate: "2024-01-01"},
		"year with both dates": {Year: 2024, StartDate: "2024-01-01", EndDate: "2024-01-02"},
	} {
		if _, _, err := HeatmapRange(in, now); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
