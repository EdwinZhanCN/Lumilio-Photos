package store_test

import (
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	assetstore "lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

func day(d int) time.Time { return time.Date(2025, 6, d, 12, 0, 0, 0, time.UTC) }

// library is alice's files, newest first by capture: plain.png (no capture
// time, so it sorts by its upload, which is now), paris-1, paris-2, tokyo,
// clip.mp4 and song.mp3; bob has one file; pending.jpg is not analyzed.
type library struct {
	plain, paris1, paris2, tokyo, clip, song, bob, pending made
}

func (w *world) library() library {
	var l library
	l.paris1 = w.add(photo{name: "paris-1.jpg", taken: day(10), lat: ptr(48.85), lon: ptr(2.35), rating: ptr(int64(5)), liked: true,
		tags: []string{"paris", "holiday"}, specific: `{"camera_model":"Canon EOS R5","lens_model":"RF 50","focal_length":50}`})
	l.paris2 = w.add(photo{name: "paris-2.jpg", taken: day(9), rating: ptr(int64(3)), tags: []string{"paris"},
		specific: `{"camera_model":"Canon EOS R5","lens_model":"RF 24","focal_length":24}`})
	l.tokyo = w.add(photo{name: "tokyo.jpg", taken: day(8), lat: ptr(35.68), lon: ptr(139.69), rating: ptr(int64(5)),
		specific: `{"camera_model":"Sony A7","lens_model":"FE 50","focal_length":50}`})
	l.clip = w.add(photo{name: "clip.mp4", typ: asset.Video, taken: day(7)})
	l.song = w.add(photo{name: "song.mp3", typ: asset.Audio, taken: day(6)})
	l.plain = w.add(photo{name: "plain.png"})
	l.bob = w.add(photo{name: "bob.jpg", user: w.bob, taken: day(5), tags: []string{"paris"}, liked: true})
	l.pending = w.add(photo{name: "pending.jpg", taken: day(11), pending: true})
	return l
}

func TestItemsNewestFirstAndListed(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	page := w.items(owner.Everyone(), params(nil))
	want := []string{"plain.png", "paris-1.jpg", "paris-2.jpg", "tokyo.jpg", "clip.mp4", "song.mp3", "bob.jpg"}
	if !equal(names(page), want) {
		t.Fatalf("items = %v, want %v", names(page), want)
	}
	if page.TotalVisible != 7 || page.TotalMediaItems != 7 || page.TotalFiles != 7 {
		t.Errorf("totals = %d %d %d", page.TotalVisible, page.TotalMediaItems, page.TotalFiles)
	}
	// The item joins the wall when its analysis has run, and not before.
	w.analyzeNow(l.pending)
	if got := names(w.items(owner.Everyone(), params(nil))); got[1] != "pending.jpg" || len(got) != 8 {
		t.Errorf("after the analysis = %v", got)
	}
}

func TestItemsSortsAndPages(t *testing.T) {
	w := newWorld(t)
	w.library()
	all := owner.Everyone()
	page := w.items(all, params(func(p *browse.Params) { p.Limit, p.Offset = 2, 1 }))
	if want := []string{"paris-1.jpg", "paris-2.jpg"}; !equal(names(page), want) {
		t.Errorf("page = %v, want %v", names(page), want)
	}
	if page.TotalVisible != 7 {
		t.Errorf("the total is the whole set, not the page: %d", page.TotalVisible)
	}
	if page := w.items(all, params(func(p *browse.Params) { p.Offset = 50 })); len(page.Items) != 0 || page.TotalVisible != 7 {
		t.Errorf("past the end = %v %d", names(page), page.TotalVisible)
	}
	// By upload time, the later insert comes first.
	page = w.items(all, params(func(p *browse.Params) { p.SortBy = browse.SortRecentlyAdded }))
	if want := []string{"bob.jpg", "plain.png", "song.mp3", "clip.mp4", "tokyo.jpg", "paris-2.jpg", "paris-1.jpg"}; !equal(names(page), want) {
		t.Errorf("recently added = %v, want %v", names(page), want)
	}
}

func TestItemsFilters(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	aliceAlbum := int64(w.album(w.alice, "Trip", l.paris1, l.clip).ID)
	all := owner.Everyone()
	cases := []struct {
		name string
		set  func(p *browse.Params)
		want []string
	}{
		{"type photo", func(p *browse.Params) { p.AssetType = ptr("PHOTO") }, []string{"plain.png", "paris-1.jpg", "paris-2.jpg", "tokyo.jpg", "bob.jpg"}},
		{"type video", func(p *browse.Params) { p.AssetType = ptr("VIDEO") }, []string{"clip.mp4"}},
		{"types", func(p *browse.Params) { p.AssetTypes = []string{"VIDEO", "AUDIO"} }, []string{"clip.mp4", "song.mp3"}},
		{"type unknown", func(p *browse.Params) { p.AssetType = ptr("DOCUMENT") }, []string{}},
		{"rating 5", func(p *browse.Params) { p.Rating = ptr(int64(5)) }, []string{"paris-1.jpg", "tokyo.jpg"}},
		{"rating 0 is unrated", func(p *browse.Params) { p.Rating = ptr(int64(0)) }, []string{"plain.png", "clip.mp4", "song.mp3", "bob.jpg"}},
		{"rating 6", func(p *browse.Params) { p.Rating = ptr(int64(6)) }, []string{}},
		{"liked", func(p *browse.Params) { p.Liked = ptr(true) }, []string{"paris-1.jpg", "bob.jpg"}},
		{"not liked", func(p *browse.Params) { p.Liked = ptr(false) }, []string{"plain.png", "paris-2.jpg", "tokyo.jpg", "clip.mp4", "song.mp3"}},
		{"camera", func(p *browse.Params) { p.CameraModel = ptr("Canon EOS R5") }, []string{"paris-1.jpg", "paris-2.jpg"}},
		{"camera unknown", func(p *browse.Params) { p.CameraModel = ptr("Nokia 3310") }, []string{}},
		{"lens", func(p *browse.Params) { p.LensModel = ptr("FE 50") }, []string{"tokyo.jpg"}},
		{"tag", func(p *browse.Params) { p.TagName = ptr("paris") }, []string{"paris-1.jpg", "paris-2.jpg", "bob.jpg"}},
		{"tag and source", func(p *browse.Params) { p.TagName, p.TagSource = ptr("paris"), ptr("user") }, []string{"paris-1.jpg", "paris-2.jpg", "bob.jpg"}},
		{"tag other source", func(p *browse.Params) { p.TagName, p.TagSource = ptr("paris"), ptr("zeroshot") }, []string{}},
		{"tag names all", func(p *browse.Params) { p.TagNames = []string{"paris", "holiday"} }, []string{"paris-1.jpg"}},
		{"tag names unknown", func(p *browse.Params) { p.TagNames = []string{"paris", "nothing"} }, []string{}},
		{"filename contains", func(p *browse.Params) { p.FilenameValue, p.FilenameOperator = ptr("aris"), ptr("contains") }, []string{"paris-1.jpg", "paris-2.jpg"}},
		{"filename starts", func(p *browse.Params) { p.FilenameValue, p.FilenameOperator = ptr("to"), ptr("starts_with") }, []string{"tokyo.jpg"}},
		{"filename ends", func(p *browse.Params) { p.FilenameValue, p.FilenameOperator = ptr(".mp4"), ptr("ends_with") }, []string{"clip.mp4"}},
		{"filename matches", func(p *browse.Params) { p.FilenameValue, p.FilenameOperator = ptr("paris-_.jpg"), ptr("matches") }, []string{"paris-1.jpg", "paris-2.jpg"}},
		{"query", func(p *browse.Params) { p.Query = "PARIS" }, []string{"paris-1.jpg", "paris-2.jpg"}},
		{"date range", func(p *browse.Params) { f, to := day(8), day(9).Add(time.Hour); p.DateFrom, p.DateTo = &f, &to }, []string{"paris-2.jpg", "tokyo.jpg"}},
		{"date from", func(p *browse.Params) { f := day(9); p.DateFrom = &f }, []string{"plain.png", "paris-1.jpg", "paris-2.jpg"}},
		{"date reversed", func(p *browse.Params) { f, to := day(10), day(6); p.DateFrom, p.DateTo = &f, &to }, []string{}},
		{"box Paris", func(p *browse.Params) { p.North, p.South, p.East, p.West = ptr(49.0), ptr(48.0), ptr(3.0), ptr(2.0) }, []string{"paris-1.jpg"}},
		{"box Tokyo", func(p *browse.Params) {
			p.North, p.South, p.East, p.West = ptr(36.0), ptr(35.0), ptr(140.0), ptr(139.0)
		}, []string{"tokyo.jpg"}},
		{"box across the antimeridian", func(p *browse.Params) {
			p.North, p.South, p.East, p.West = ptr(90.0), ptr(-90.0), ptr(-170.0), ptr(100.0)
		}, []string{"tokyo.jpg"}},
		{"repository one", func(p *browse.Params) { p.Repository = ptr(w.r1.String()) }, []string{"plain.png", "paris-1.jpg", "paris-2.jpg", "tokyo.jpg", "clip.mp4", "song.mp3", "bob.jpg"}},
		{"repository two", func(p *browse.Params) { p.Repository = ptr(w.r2.String()) }, []string{}},
		{"album", func(p *browse.Params) { p.Album = &aliceAlbum }, []string{"paris-1.jpg", "clip.mp4"}},
		{"album unknown", func(p *browse.Params) { p.Album = ptr(int64(9999)) }, []string{}},
		{"owner alice", func(p *browse.Params) { p.Owner = ptr(int64(w.alice)) }, []string{"plain.png", "paris-1.jpg", "paris-2.jpg", "tokyo.jpg", "clip.mp4", "song.mp3"}},
		{"owner nobody", func(p *browse.Params) { p.Owner = ptr(int64(99)) }, []string{}},
		{"composition no raw", func(p *browse.Params) { p.Composition = browse.CompositionNoRAW }, []string{"plain.png", "paris-1.jpg", "paris-2.jpg", "tokyo.jpg", "clip.mp4", "song.mp3", "bob.jpg"}},
		{"composition contains raw", func(p *browse.Params) { p.Composition = browse.CompositionContainsRAW }, []string{}},
		{"composition live photo", func(p *browse.Params) { p.Composition = browse.CompositionLivePhoto }, []string{}},
		{"unstacked", func(p *browse.Params) { p.StackMembership = browse.MembershipUnstacked }, []string{"plain.png", "paris-1.jpg", "paris-2.jpg", "tokyo.jpg", "clip.mp4", "song.mp3", "bob.jpg"}},
		{"stacked", func(p *browse.Params) { p.StackMembership = browse.MembershipStacked }, []string{}},
		{"stack kinds", func(p *browse.Params) { p.StackKinds = []string{"burst"} }, []string{}},
		{"lifecycle trashed", func(p *browse.Params) { p.Lifecycle = ptr("trashed") }, []string{}},
		{"lifecycle unknown", func(p *browse.Params) { p.Lifecycle = ptr("deleted") }, []string{}},
		{"combined", func(p *browse.Params) {
			p.AssetType = ptr("PHOTO")
			p.TagName = ptr("paris")
			p.Rating = ptr(int64(5))
			p.Liked = ptr(true)
		}, []string{"paris-1.jpg"}},
	}
	for _, c := range cases {
		page := w.items(all, params(c.set))
		if !equal(names(page), c.want) {
			t.Errorf("%s: %v, want %v", c.name, names(page), c.want)
		}
		if int(page.TotalMediaItems) != len(c.want) || int(page.TotalVisible) != len(c.want) {
			t.Errorf("%s: totals %d %d, want %d", c.name, page.TotalVisible, page.TotalMediaItems, len(c.want))
		}
	}
}

// The asset set of a place or an event limits the media items to those with a
// component in it.
func TestItemsAssetSet(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	// An Asset carries its colours into every list once they are read.
	colors := asset.Colors{Average: "#102030", Top: "#405060", Bottom: "#708090"}
	w.run(func(tx db.Tx) error { return assetstore.Assets{}.SetColors(tx, l.tokyo.Asset, colors) })
	for _, a := range view(w, browser.Rated(owner.Everyone(), 5, 20, 0)) {
		if has := a.Colors != nil && *a.Colors == colors; has != (a.ID == l.tokyo.Asset) {
			t.Errorf("rated %s has the colours %+v", a.OriginalFilename, a.Colors)
		}
	}
	got := view(w, browser.Items(owner.Everyone(), params(nil), []id.ID{l.tokyo.Asset, l.song.Asset}))
	for _, it := range got.Items {
		if a := it.Media.Primary; (a.Colors != nil && *a.Colors == colors) != (a.ID == l.tokyo.Asset) {
			t.Errorf("listed %s has the colours %+v", a.OriginalFilename, a.Colors)
		}
	}
	if want := []string{"tokyo.jpg", "song.mp3"}; !equal(names(got), want) {
		t.Errorf("asset set = %v, want %v", names(got), want)
	}
	// An empty set holds nothing; no set is no limit.
	if got := view(w, browser.Items(owner.Everyone(), params(nil), []id.ID{})); len(got.Items) != 0 || got.TotalMediaItems != 0 {
		t.Errorf("an empty set = %v", names(got))
	}
	if got := view(w, browser.Items(owner.Everyone(), params(nil), nil)); len(got.Items) != 7 {
		t.Errorf("no set = %v", names(got))
	}
}

func TestItemsLifecycle(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	w.trash(l.paris2)
	all := owner.Everyone()
	if got := names(w.items(all, params(nil))); len(got) != 6 || got[2] != "tokyo.jpg" {
		t.Errorf("active = %v", got)
	}
	got := w.items(all, params(func(p *browse.Params) { p.Lifecycle = ptr("trashed") }))
	if !equal(names(got), []string{"paris-2.jpg"}) {
		t.Errorf("trashed = %v", names(got))
	}
	// A trashed item is listed whatever its analysis says.
	w.trash(l.tokyo)
	if got := w.items(all, params(func(p *browse.Params) { p.Lifecycle = ptr("trashed") })); len(got.Items) != 2 {
		t.Errorf("trashed = %v", names(got))
	}
	// The repository filter follows the entries of the lifecycle asked for.
	got = w.items(all, params(func(p *browse.Params) { p.Lifecycle = ptr("trashed"); p.Repository = ptr(w.r1.String()) }))
	if len(got.Items) != 2 {
		t.Errorf("trashed in the repository = %v", names(got))
	}
}

func TestItemsFolders(t *testing.T) {
	w := newWorld(t)
	w.add(photo{name: "root.jpg", taken: day(10)})
	w.add(photo{name: "trips/paris/a.jpg", taken: day(9)})
	w.add(photo{name: "trips/paris/b.jpg", taken: day(8)})
	w.add(photo{name: "trips/tokyo/c.jpg", taken: day(7)})
	all := owner.Everyone()
	folder := func(path string, recursive *bool) []string {
		return names(w.items(all, params(func(p *browse.Params) { p.FolderPath, p.FolderRecursive = &path, recursive })))
	}
	if got := folder("trips", nil); !equal(got, []string{"a.jpg", "b.jpg", "c.jpg"}) {
		t.Errorf("trips = %v", got)
	}
	if got := folder("trips", ptr(false)); len(got) != 0 {
		t.Errorf("trips, direct only = %v", got)
	}
	if got := folder("trips/paris", ptr(false)); !equal(got, []string{"a.jpg", "b.jpg"}) {
		t.Errorf("trips/paris = %v", got)
	}
	if got := folder("", ptr(false)); !equal(got, []string{"root.jpg"}) {
		t.Errorf("root, direct only = %v", got)
	}
	if got := folder("", nil); len(got) != 4 {
		t.Errorf("root = %v", got)
	}
	if got := folder("trips/nowhere", nil); len(got) != 0 {
		t.Errorf("nowhere = %v", got)
	}
}

func TestItemsStacks(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	sc := owner.Of(w.alice)
	info := w.stack(sc, l.paris1, l.paris2)
	_ = info
	// Collapsed: the stack stands in the place of its cover, and is one row.
	page := w.items(sc, params(func(p *browse.Params) { p.StackMode = browse.StackCollapsed }))
	if want := []string{"plain.png", "stack(paris-1.jpg)", "tokyo.jpg", "clip.mp4", "song.mp3"}; !equal(names(page), want) {
		t.Fatalf("collapsed = %v, want %v", names(page), want)
	}
	if page.TotalVisible != 5 || page.TotalMediaItems != 6 || page.TotalFiles != 6 {
		t.Errorf("totals = %d %d %d", page.TotalVisible, page.TotalMediaItems, page.TotalFiles)
	}
	s := page.Items[1].Stack
	if s.Kind != "manual" || s.ID.IsZero() || s.Cover.Stack != s.ID || s.Cover.StackKind != "manual" {
		t.Errorf("stack = %+v", s)
	}
	if len(s.Members) != 2 || s.Members[0].PrimaryAsset != l.paris1.Asset || s.Members[1].PrimaryAsset != l.paris2.Asset {
		t.Errorf("members = %+v", s.Members)
	}
	if len(s.Matched) != 2 {
		t.Errorf("matched = %+v", s.Matched)
	}
	// Expanded: both members, each with its stack.
	page = w.items(sc, params(nil))
	if page.TotalVisible != 6 || len(page.Items) != 6 {
		t.Errorf("expanded = %v %d", names(page), page.TotalVisible)
	}
	if m := page.Items[1].Media; m.Stack.IsZero() || m.StackKind != "manual" {
		t.Errorf("expanded member = %+v", m)
	}
	// A query that one member matches: the stack is there, with that member matched, and all of them listed.
	page = w.items(sc, params(func(p *browse.Params) { p.StackMode = browse.StackCollapsed; p.Query = "paris-2" }))
	if want := []string{"stack(paris-1.jpg)"}; !equal(names(page), want) {
		t.Fatalf("collapsed query = %v", names(page))
	}
	if s := page.Items[0].Stack; len(s.Members) != 2 || len(s.Matched) != 1 || s.Matched[0].PrimaryAsset != l.paris2.Asset {
		t.Errorf("collapsed query stack = %+v", s)
	}
	// The kinds filter.
	if got := w.items(sc, params(func(p *browse.Params) { p.StackKinds = []string{"manual"} })); len(got.Items) != 2 {
		t.Errorf("manual = %v", names(got))
	}
	if got := w.items(sc, params(func(p *browse.Params) { p.StackKinds = []string{"burst"} })); len(got.Items) != 0 {
		t.Errorf("burst = %v", names(got))
	}
	if got := w.items(sc, params(func(p *browse.Params) { p.StackMembership = browse.MembershipStacked })); len(got.Items) != 2 {
		t.Errorf("stacked = %v", names(got))
	}
	// A member that is trashed leaves the stack's visible members; the cover moves on.
	w.trash(l.paris1)
	page = w.items(sc, params(func(p *browse.Params) { p.StackMode = browse.StackCollapsed }))
	if want := []string{"plain.png", "stack(paris-2.jpg)", "tokyo.jpg", "clip.mp4", "song.mp3"}; !equal(names(page), want) {
		t.Errorf("after the cover is trashed = %v, want %v", names(page), want)
	}
}

func TestTimelineMatchesTheList(t *testing.T) {
	w := newWorld(t)
	l := w.library()
	sc := owner.Of(w.alice)
	w.stack(sc, l.paris1, l.paris2)
	for _, mode := range []string{browse.StackExpanded, browse.StackCollapsed} {
		for _, sortBy := range []string{browse.SortDateCaptured, browse.SortRecentlyAdded} {
			p := params(func(p *browse.Params) { p.StackMode, p.SortBy = mode, sortBy })
			page := w.items(sc, p)
			rows := view(w, browser.Timeline(sc, p, nil))
			if int64(len(rows)) != page.TotalVisible {
				t.Fatalf("%s/%s: %d rows for %d visible", mode, sortBy, len(rows), page.TotalVisible)
			}
			for i := 1; i < len(rows); i++ {
				if rows[i-1].SortMicros < rows[i].SortMicros {
					t.Fatalf("%s/%s: rows are not newest first at %d", mode, sortBy, i)
				}
			}
			for i, it := range page.Items {
				var got time.Time
				if it.Media != nil {
					got = sortInstant(it.Media.Primary, sortBy)
				} else {
					got = sortInstant(it.Stack.Cover.Primary, sortBy)
				}
				if rows[i].SortMicros != got.UnixMicro() {
					t.Fatalf("%s/%s: row %d is %d, the list's item is %d", mode, sortBy, i, rows[i].SortMicros, got.UnixMicro())
				}
			}
		}
	}
}

func sortInstant(a assetstore.Asset, sortBy string) time.Time {
	if sortBy == browse.SortRecentlyAdded || a.TakenTime == nil {
		return a.UploadTime
	}
	return *a.TakenTime
}
