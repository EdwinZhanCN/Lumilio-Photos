package catalog

import (
	"testing"
)

func TestQueryTimelineTimestampsMatchesCollapsedAndExpandedCounts(t *testing.T) {
	f := newBrowseFixture(t, []fixtureItem{
		{name: "solo-a", relations: []string{"original"}},
		{name: "solo-b", relations: []string{"jpeg_original", "raw_original"}},
		{name: "burst-1", relations: []string{"original"}, stack: "burst", stackKind: "burst", cover: true},
		{name: "burst-2", relations: []string{"original"}, stack: "burst", stackKind: "burst"},
	})

	collapsed, err := QueryTimelineTimestamps(f.ctx, f.db.Reader, TimelineFilterParams{
		OwnerID: &f.ownerID,
	}, false)
	if err != nil {
		t.Fatalf("collapsed timeline query failed: %v", err)
	}
	// Two solo media items + one collapsed burst stack = 3 visible rows.
	if len(collapsed) != 3 {
		t.Fatalf("collapsed len=%d, want 3", len(collapsed))
	}

	expanded, err := QueryTimelineTimestamps(f.ctx, f.db.Reader, TimelineFilterParams{
		OwnerID: &f.ownerID,
	}, true)
	if err != nil {
		t.Fatalf("expanded timeline query failed: %v", err)
	}
	// Four logical media items in expanded mode.
	if len(expanded) != 4 {
		t.Fatalf("expanded len=%d, want 4", len(expanded))
	}
	for i := 1; i < len(expanded); i++ {
		if expanded[i].SortTimeMicros > expanded[i-1].SortTimeMicros {
			t.Fatalf("timestamps not sorted descending: [%d]=%d > [%d]=%d", i, expanded[i].SortTimeMicros, i-1, expanded[i-1].SortTimeMicros)
		}
	}
}
