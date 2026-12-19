package browse

import (
	"errors"
	"testing"
	"time"
)

func ptr[T any](v T) *T { return &v }

func TestNormalizePagination(t *testing.T) {
	cases := []struct{ limit, offset, wantLimit, wantOffset int }{
		{0, 0, 20, 0}, {-1, -1, 20, 0}, {1, 0, 1, 0}, {100, 7, 100, 7}, {101, 7, 20, 7}, {5, -4, 5, 0}, {20, 50, 20, 50},
	}
	for _, c := range cases {
		l, o := NormalizePagination(c.limit, c.offset)
		if l != c.wantLimit || o != c.wantOffset {
			t.Errorf("NormalizePagination(%d, %d) = %d, %d; want %d, %d", c.limit, c.offset, l, o, c.wantLimit, c.wantOffset)
		}
	}
	// The liked and rated reads have no upper bound.
	for _, c := range []struct{ limit, offset, wantLimit, wantOffset int }{{0, -3, 20, 0}, {101, 2, 101, 2}, {-5, 0, 20, 0}, {1, 1, 1, 1}} {
		l, o := ClampPage(c.limit, c.offset)
		if l != c.wantLimit || o != c.wantOffset {
			t.Errorf("ClampPage(%d, %d) = %d, %d; want %d, %d", c.limit, c.offset, l, o, c.wantLimit, c.wantOffset)
		}
	}
}

// Whatever page a client sends, the normalized page is inside the bounds, and
// normalizing twice changes nothing.
func TestNormalizePaginationInvariants(t *testing.T) {
	for limit := -3; limit < 130; limit++ {
		for _, offset := range []int{-100, -1, 0, 1, 99, 100000} {
			l, o := NormalizePagination(limit, offset)
			if l < 1 || l > MaxListLimit || o < 0 {
				t.Fatalf("(%d, %d) -> (%d, %d) is out of bounds", limit, offset, l, o)
			}
			if l2, o2 := NormalizePagination(l, o); l2 != l || o2 != o {
				t.Fatalf("(%d, %d) is not stable: (%d, %d)", l, o, l2, o2)
			}
		}
	}
}

func TestValidators(t *testing.T) {
	type check struct {
		name string
		f    func(string) error
		ok   []string
		bad  []string
	}
	for _, c := range []check{
		{"search type", ValidateSearchType, []string{"", "filename", "semantic"}, []string{"psychic", "FILENAME", " filename"}},
		{"sort", ValidateSortBy, []string{"", "recently_added", "date_captured", " Recently_Added ", "DATE_CAPTURED"}, []string{"random", "date"}},
		{"stack mode", ValidateStackMode, []string{"", "collapsed", "EXPANDED", " collapsed "}, []string{"pile", "none"}},
	} {
		for _, s := range c.ok {
			if err := c.f(s); err != nil {
				t.Errorf("%s %q: %v", c.name, s, err)
			}
		}
		for _, s := range c.bad {
			if err := c.f(s); !errors.Is(err, ErrInvalid) {
				t.Errorf("%s %q: %v, want ErrInvalid", c.name, s, err)
			}
		}
	}
}

func TestNormalizers(t *testing.T) {
	for in, want := range map[string]string{"": SortDateCaptured, "random": SortDateCaptured, "Recently_Added": SortRecentlyAdded, " recently_added ": SortRecentlyAdded, "date_captured": SortDateCaptured} {
		if got := NormalizeSortBy(in); got != want {
			t.Errorf("NormalizeSortBy(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"": StackCollapsed, "expanded": StackExpanded, " expanded ": StackExpanded, "EXPANDED": StackCollapsed, "pile": StackCollapsed} {
		if got := NormalizeStackMode(in); got != want {
			t.Errorf("NormalizeStackMode(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{
		"": "contains", "contains": "contains", "matches": "matches", "STARTS_WITH": "starts_with", "startswith": "starts_with",
		"ends_with": "ends_with", " EndsWith ": "ends_with", "sounds_like": "contains",
	} {
		if got := NormalizeFilenameOperator(in); got != want {
			t.Errorf("NormalizeFilenameOperator(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlanDates(t *testing.T) {
	day := time.Date(2022, 1, 20, 0, 0, 0, 0, time.UTC)
	tokyo := time.FixedZone("", 9*3600)
	cases := []struct {
		name       string
		date       DateRange
		zone       string
		wantFrom   time.Time
		wantTo     time.Time
		noTo, noFr bool
	}{
		{name: "a day, utc", date: DateRange{From: &day, FromDateOnly: true}, wantFrom: day, wantTo: time.Date(2022, 1, 20, 23, 59, 59, 999999999, time.UTC)},
		{name: "a day, tokyo", date: DateRange{From: &day, FromDateOnly: true}, zone: "Asia/Tokyo",
			wantFrom: time.Date(2022, 1, 20, 0, 0, 0, 0, tokyo), wantTo: time.Date(2022, 1, 20, 23, 59, 59, 999999999, tokyo)},
		{name: "unknown zone is utc", date: DateRange{From: &day, FromDateOnly: true}, zone: "Mars/Olympus", wantFrom: day, wantTo: time.Date(2022, 1, 20, 23, 59, 59, 999999999, time.UTC)},
		{name: "an instant stays exact", date: DateRange{From: &day}, zone: "Asia/Tokyo", wantFrom: day, noTo: true},
		{name: "a day to", date: DateRange{To: &day, ToDateOnly: true}, wantTo: time.Date(2022, 1, 20, 23, 59, 59, 999999999, time.UTC), noFr: true},
		{name: "day range", date: DateRange{From: &day, FromDateOnly: true, To: &day, ToDateOnly: true}, wantFrom: day, wantTo: time.Date(2022, 1, 20, 23, 59, 59, 999999999, time.UTC)},
	}
	for _, c := range cases {
		p, err := Plan(Request{Filter: Filter{Date: &c.date}, ViewerTimezone: c.zone})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if c.noFr != (p.DateFrom == nil) || (!c.noFr && !p.DateFrom.Equal(c.wantFrom)) {
			t.Errorf("%s: from = %v, want %v", c.name, p.DateFrom, c.wantFrom)
		}
		if c.noTo != (p.DateTo == nil) || (!c.noTo && !p.DateTo.Equal(c.wantTo)) {
			t.Errorf("%s: to = %v, want %v", c.name, p.DateTo, c.wantTo)
		}
	}
}

func TestPlanDefaultsAndFilters(t *testing.T) {
	p, err := Plan(Request{})
	if err != nil {
		t.Fatal(err)
	}
	if p.SearchType != SearchFilename || p.SortBy != SortDateCaptured || p.StackMode != "" {
		t.Errorf("defaults: %+v", p)
	}
	p, err = Plan(Request{
		Query: "x", SearchType: "semantic", SortBy: " Recently_Added", StackMode: "EXPANDED",
		Filter: Filter{
			Composition: ptr("jpeg_raw"), StackKinds: []string{" Burst ", "", "manual"}, StackMembership: ptr("stacked"),
			Filename: &Filename{Value: "  clip  ", Operator: "EndsWith"}, FolderPath: ptr("\\inbox//2026/"),
			Location: &BBox{North: 1, South: 2, East: 3, West: 4},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.SearchType != "semantic" || p.SortBy != SortRecentlyAdded || p.StackMode != "expanded" || p.Composition != "jpeg_raw" || p.StackMembership != "stacked" {
		t.Errorf("params: %+v", p)
	}
	if len(p.StackKinds) != 2 || p.StackKinds[0] != "burst" || p.StackKinds[1] != "manual" {
		t.Errorf("kinds: %v", p.StackKinds)
	}
	if p.FilenameValue == nil || *p.FilenameValue != "clip" || *p.FilenameOperator != "ends_with" {
		t.Errorf("filename: %v %v", p.FilenameValue, p.FilenameOperator)
	}
	if p.FolderPath == nil || *p.FolderPath != "inbox/2026" {
		t.Errorf("folder: %v", p.FolderPath)
	}
	if p.North == nil || *p.North != 1 || *p.South != 2 || *p.East != 3 || *p.West != 4 {
		t.Errorf("box: %v %v %v %v", p.North, p.South, p.East, p.West)
	}
	// A blank filename value is no filter.
	p, _ = Plan(Request{Filter: Filter{Filename: &Filename{Value: "   ", Operator: "contains"}}})
	if p.FilenameValue != nil || p.FilenameOperator != nil {
		t.Errorf("a blank filename filters: %v", p.FilenameValue)
	}
}

func TestPlanRefusals(t *testing.T) {
	cases := map[string]Request{
		"search type":              {SearchType: "psychic"},
		"sort":                     {SortBy: "random"},
		"stack mode":               {StackMode: "pile"},
		"composition":              {Filter: Filter{Composition: ptr("panorama")}},
		"membership":               {Filter: Filter{StackMembership: ptr("some")}},
		"kind":                     {Filter: Filter{StackKinds: []string{"pile"}}},
		"unstacked with kinds":     {Filter: Filter{StackMembership: ptr("unstacked"), StackKinds: []string{"burst"}}},
		"uppercase composition":    {Filter: Filter{Composition: ptr("NO_RAW")}},
		"uppercase membership":     {Filter: Filter{StackMembership: ptr("Stacked")}},
		"unstacked with kind case": {Filter: Filter{StackMembership: ptr("unstacked"), StackKinds: []string{" BURST "}}},
	}
	for name, req := range cases {
		if _, err := Plan(req); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v, want ErrInvalid", name, err)
		}
	}
	// Blank kinds are none, so unstacked is fine.
	if _, err := Plan(Request{Filter: Filter{StackMembership: ptr("unstacked"), StackKinds: []string{" ", ""}}}); err != nil {
		t.Errorf("blank kinds: %v", err)
	}
	// The search type is checked before the filter, as the old handler did.
	if _, err := Plan(Request{SearchType: "x", Filter: Filter{Composition: ptr("y")}}); err == nil {
		t.Error("two faults, no refusal")
	}
	p := Params{StackMembership: MembershipUnstacked, StackKinds: []string{"burst"}}
	if err := p.CheckCombination(); !errors.Is(err, ErrFilterCombination) || !errors.Is(err, ErrInvalid) {
		t.Errorf("CheckCombination = %v", err)
	}
	if err := (Params{StackMembership: MembershipStacked, StackKinds: []string{"burst"}}).CheckCombination(); err != nil {
		t.Errorf("stacked with kinds: %v", err)
	}
}
