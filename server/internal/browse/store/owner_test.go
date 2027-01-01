package store_test

import (
	"testing"

	"lumilio.dev/server/internal/browse"
	"lumilio.dev/server/internal/browse/store"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
	"lumilio.dev/server/internal/share"
	sharestore "lumilio.dev/server/internal/share/store"
)

// TestOwnerScope reads as two owners, as the administrator and as nobody: an
// Of scope sees only its user's Assets whatever owner the request names, an
// Everyone scope sees them all and honors the owner a request names, and the
// invalid scope sees nothing (INV-07).
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	w.library()
	w.add(photo{name: "bob-trip/b.jpg", user: w.bob, taken: day(4), lat: ptr(1.0), lon: ptr(1.0), tags: []string{"bobtag"}, liked: true, rating: ptr(int64(5)),
		specific: `{"camera_model":"Bob Cam","focal_length":35}`})
	alice, bob, everyone, nobody := owner.Of(w.alice), owner.Of(w.bob), owner.Everyone(), owner.Scope{}

	count := func(sc owner.Scope, f func(p *browse.Params)) int { return len(w.items(sc, params(f)).Items) }
	for _, c := range []struct {
		sc   owner.Scope
		want int
	}{{alice, 6}, {bob, 2}, {everyone, 8}, {owner.System(), 8}, {nobody, 0}} {
		if got := count(c.sc, nil); got != c.want {
			t.Errorf("items as %v = %d, want %d", c.sc, got, c.want)
		}
	}
	// A request that names another owner does not reach it: the scope wins for a user.
	if got := count(alice, func(p *browse.Params) { b := int64(w.bob); p.Owner = &b }); got != 6 {
		t.Errorf("alice asking for bob's = %d", got)
	}
	if got := count(everyone, func(p *browse.Params) { b := int64(w.bob); p.Owner = &b }); got != 2 {
		t.Errorf("everyone asking for bob's = %d", got)
	}
	// The same through every other read.
	for _, c := range []struct {
		sc                                    owner.Scope
		timeline, rated, liked, points, tags  int
		folders, cameras, years, hours, media int
	}{
		{alice, 6, 2, 1, 2, 2, 0, 2, 2, 7, 6},
		{bob, 2, 1, 2, 1, 2, 1, 1, 1, 2, 2},
		{everyone, 8, 3, 3, 3, 3, 1, 3, 2, 9, 8},
		{nobody, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
	} {
		if got := len(view(w, browser.Timeline(c.sc, params(nil), nil))); got != c.timeline {
			t.Errorf("timeline as %v = %d, want %d", c.sc, got, c.timeline)
		}
		if got := len(view(w, browser.Rated(c.sc, 5, 100, 0))); got != c.rated {
			t.Errorf("rated as %v = %d, want %d", c.sc, got, c.rated)
		}
		if got := len(view(w, browser.Liked(c.sc, 100, 0))); got != c.liked {
			t.Errorf("liked as %v = %d, want %d", c.sc, got, c.liked)
		}
		if got := view(w, browser.MapPoints(c.sc, store.MapQuery{Limit: 100})); len(got.Points) != c.points || int(got.Total) != c.points {
			t.Errorf("map points as %v = %d of %d, want %d", c.sc, len(got.Points), got.Total, c.points)
		}
		if got := len(view(w, browser.TagSummaries(c.sc, store.TagQuery{Limit: 100}))); got != c.tags {
			t.Errorf("tag summaries as %v = %d, want %d", c.sc, got, c.tags)
		}
		if got := len(view(w, browser.Folders(c.sc, nil, ""))); got != c.folders {
			t.Errorf("folders as %v = %d, want %d", c.sc, got, c.folders)
		}
		if got := len(view(w, browser.FilterOptions(c.sc)).CameraModels); got != c.cameras {
			t.Errorf("cameras as %v = %d, want %d", c.sc, got, c.cameras)
		}
		if got := view(w, browser.FolderSummary(c.sc, w.r1, "bob-trip")).AssetCount; (c.sc.Sees(w.bob) && got != 1) || (!c.sc.Sees(w.bob) && got != 0) {
			t.Errorf("folder summary as %v = %d", c.sc, got)
		}
		if got := len(view(w, browser.Media(c.sc, params(nil)))); got != c.media {
			t.Errorf("media as %v = %d, want %d", c.sc, got, c.media)
		}
		if got := len(view(w, stats.AvailableYears(c.sc, nil))); got != c.years {
			t.Errorf("years as %v = %d, want %d", c.sc, got, c.years)
		}
		var buckets int64
		for _, h := range view(w, stats.Hourly(c.sc, nil)) {
			buckets += h.Count
		}
		if int(buckets) != c.hours {
			t.Errorf("hourly as %v counts %d, want %d", c.sc, buckets, c.hours)
		}
	}
	// An Event's Assets are read in the scope's own user only, and nowhere for the others.
	bobItem := w.add(photo{name: "bob-event.jpg", user: w.bob, taken: day(5)})
	w.publishEvents(w.bob, w.evt(7001, bobItem))
	for _, c := range []struct {
		sc   owner.Scope
		want int
	}{{alice, 0}, {bob, 1}, {everyone, 0}, {nobody, 0}} {
		if got := len(view(w, browser.EventAssets(c.sc, id.Nth(7001).String()))); got != c.want {
			t.Errorf("event assets as %v = %d, want %d", c.sc, got, c.want)
		}
	}
	sharedPages(t, w)
}

// sharedPages is the token's read: the Assets a link names, whatever their
// owner, and no others (amendment 478).
func sharedPages(t *testing.T, w *world) {
	t.Helper()
	a1 := w.add(photo{name: "s-a1.jpg", user: w.alice, taken: day(20)})
	a2 := w.add(photo{name: "s-a2.jpg", user: w.alice, taken: day(21)})
	w.add(photo{name: "s-a3-unnamed.jpg", user: w.alice, taken: day(22)})
	b1 := w.add(photo{name: "s-b1.jpg", user: w.bob, taken: day(23)})
	hashes := 0
	grant := func(assets ...made) sharestore.Grant {
		hashes++
		hash := []byte{byte(hashes), 0xAB}
		var ids []id.ID
		for _, m := range assets {
			ids = append(ids, m.Asset)
		}
		must(w, sharestore.Links{}.Create(owner.Of(w.alice), sharestore.NewLink{
			TokenHash: hash, TokenSeed: []byte("seed"), Title: "t", SourceKind: share.SourceAssetSnapshot, AssetIDs: ids, ExpiresInDays: 30,
		}))
		return view(w, sharestore.Links{}.Resolve(hash, w.clock))
	}
	shared := func(g sharestore.Grant, limit, offset int) store.ItemsPage {
		return view(w, browser.Shared(g, limit, offset))
	}

	g := grant(a1, b1)
	page := shared(g, 100, 0)
	if got, want := names(page), []string{"s-b1.jpg", "s-a1.jpg"}; !equal(got, want) {
		t.Errorf("shared names = %v, want %v (both owners', date_captured newest first)", got, want)
	}
	if page.TotalMediaItems != 2 || page.TotalVisible != 2 || page.TotalFiles != 2 {
		t.Errorf("shared totals = %d/%d/%d, want only the named: 2/2/2", page.TotalMediaItems, page.TotalVisible, page.TotalFiles)
	}

	// A zero grant is the empty page, as is a link that names nothing resolvable.
	if got := shared(sharestore.Grant{}, 100, 0); got.Items == nil || len(got.Items) != 0 || got.TotalMediaItems != 0 {
		t.Errorf("zero grant = %+v, want the empty page", got)
	}

	// limit and offset page in date-captured order.
	g3 := grant(a1, a2, b1)
	for _, c := range []struct {
		limit, offset int
		want          []string
	}{
		{2, 0, []string{"s-b1.jpg", "s-a2.jpg"}},
		{2, 1, []string{"s-a2.jpg", "s-a1.jpg"}},
		{1, 2, []string{"s-a1.jpg"}},
		{5, 3, []string{}},
	} {
		got := shared(g3, c.limit, c.offset)
		if !equal(names(got), c.want) {
			t.Errorf("shared limit %d offset %d = %v, want %v", c.limit, c.offset, names(got), c.want)
		}
		if got.TotalMediaItems != 3 {
			t.Errorf("shared total at offset %d = %d, want 3", c.offset, got.TotalMediaItems)
		}
	}

	// A trashed named Asset is listed exactly as Items lists it in its owner's scope.
	w.trash(a2)
	inOwners := false
	for _, n := range names(w.items(owner.Of(w.alice), params(nil))) {
		inOwners = inOwners || n == "s-a2.jpg"
	}
	inShared := false
	for _, n := range names(shared(g3, 100, 0)) {
		inShared = inShared || n == "s-a2.jpg"
	}
	if inShared != inOwners {
		t.Errorf("trashed named Asset listed in share = %v, in its owner's Items = %v", inShared, inOwners)
	}
}
