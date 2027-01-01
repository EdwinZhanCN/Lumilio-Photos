package store_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/asset/store"
	"lumilio.dev/server/internal/asset/store/assetstoretest"
	"lumilio.dev/server/internal/kernel/db"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/kernel/owner"
)

var (
	tags    = store.Tags{}
	avatars = store.Avatars{}
)

// A purge removes entries and then the Assets that have none left (INV-33);
// an Asset with an entry elsewhere stays and is recomputed. D1 takes only
// trashed and missing entries.
func TestPurgeEntries(t *testing.T) {
	w := newWorld(t)
	a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "s"})
	b := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "b.jpg", Seed: "s"})
	solo := w.photo(w.alice, w.r1, "solo.jpg")
	var res store.PurgeResult

	// A present entry is not purged by entry id.
	if err := w.write(func(tx db.Tx) error {
		_, err := assetstoretest.Delete(tx, store.PurgeSet{Entries: []id.ID{a.Entry}})
		return err
	}); !errors.Is(err, asset.ErrRefused) {
		t.Fatalf("D1 on a present entry: %v", err)
	}
	if w.count("SELECT COUNT(*) FROM repository_entries") != 3 {
		t.Fatal("a refused purge removed rows")
	}

	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, a); return err })
	w.must(func(tx db.Tx) error {
		var err error
		res, err = assetstoretest.Delete(tx, store.PurgeSet{Entries: []id.ID{a.Entry}})
		return err
	})
	if res.Entries != 1 || len(res.Assets) != 0 {
		t.Errorf("purged = %+v: the Asset has an entry in the other repository", res)
	}
	if !w.assetExists(a.Asset) || w.lifecycle(a.Asset) != asset.LifecycleActive {
		t.Error("the shared Asset survives and stays active")
	}
	_ = b

	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, solo); return err })
	w.must(func(tx db.Tx) error {
		var err error
		res, err = assetstoretest.Delete(tx, store.PurgeSet{Entries: []id.ID{solo.Entry}})
		return err
	})
	if len(res.Assets) != 1 || res.Assets[0] != solo.Asset || w.assetExists(solo.Asset) {
		t.Errorf("purged = %+v", res)
	}
	if n := w.count("SELECT COUNT(*) FROM media_items WHERE media_item_id = ?1", solo.MediaItem.String()); n != 0 {
		t.Errorf("the media item of a purged Asset is dissolved: %d", n)
	}
	if n := w.count("SELECT COUNT(*) FROM media_item_assets WHERE asset_id = ?1", solo.Asset.String()); n != 0 {
		t.Errorf("components = %d", n)
	}
}

// D2: a Repository's purge takes every entry whatever its state; Assets with
// an entry in another Repository survive with their lifecycle recomputed.
func TestPurgeRepository(t *testing.T) {
	w := newWorld(t)
	shared1 := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "s1.jpg", Seed: "shared"})
	shared2 := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "s2.jpg", Seed: "shared"})
	only := w.photo(w.alice, w.r1, "only.jpg")
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, shared2); return err })
	if w.lifecycle(shared1.Asset) != asset.LifecycleActive {
		t.Fatal("setup")
	}
	var res store.PurgeResult
	w.must(func(tx db.Tx) error {
		var err error
		res, err = assetstoretest.Delete(tx, store.PurgeSet{Repository: w.r1})
		return err
	})
	if res.Entries != 2 || len(res.Assets) != 1 || res.Assets[0] != only.Asset {
		t.Errorf("purged = %+v", res)
	}
	if got := w.lifecycle(shared1.Asset); got != asset.LifecycleTrashed {
		t.Errorf("the survivor has only a trashed entry left: %s", got)
	}
	if err := w.write(func(tx db.Tx) error { _, err := store.Purge(tx, store.PurgeSet{}); return err }); err != nil {
		t.Errorf("an empty purge: %v", err)
	}
	if err := w.write(func(tx db.Tx) error {
		_, err := store.Purge(tx, store.PurgeSet{Entries: []id.ID{only.Entry}, Repository: w.r1})
		return err
	}); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("entries and a repository: %v", err)
	}
}

// The primary of a media item follows its components' lifecycle in the same
// transaction (the old trigger asset_lifecycle_state_changed).
func TestMediaItemPrimaryFollowsLifecycle(t *testing.T) {
	w := newWorld(t)
	raw := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "x.dng", Seed: "raw"})
	jpg := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "x.jpg", Seed: "jpg"})
	w.must(func(tx db.Tx) error { return items.Attach(tx, raw.MediaItem, raw.Asset, asset.RelRawOriginal, 0) })
	w.must(func(tx db.Tx) error { return items.Attach(tx, raw.MediaItem, jpg.Asset, asset.RelJPEGOriginal, 1) })
	if n := w.count("SELECT COUNT(*) FROM media_items WHERE media_item_id = ?1", jpg.MediaItem.String()); n != 0 {
		t.Errorf("the emptied media item of the moved Asset is dissolved: %d", n)
	}
	primary := func() id.ID {
		return read(w, func(q db.Query) (id.ID, error) {
			m, err := items.ByID(q, raw.MediaItem)
			return m.Primary, err
		})
	}
	if got := primary(); got != jpg.Asset {
		t.Fatalf("primary after attach = %v, want the jpeg original", got)
	}
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, jpg); return err })
	if got := primary(); got != raw.Asset {
		t.Errorf("the jpeg is trashed, the raw is active: primary = %v", got)
	}
	w.must(func(tx db.Tx) error {
		_, err := entries.Restore(tx, store.RestoreCommit{Entry: jpg.Entry, Path: "x.jpg", PathKey: "x.jpg", Stat: asset.Stat{Size: 1000, MtimeNS: 1_700_000_000_000_000_000, CheckedNS: 5}})
		return err
	})
	if got := primary(); got != jpg.Asset {
		t.Errorf("the jpeg returns: primary = %v", got)
	}
	// Detaching the primary re-picks; detaching the last component dissolves the item.
	w.must(func(tx db.Tx) error { return items.Detach(tx, jpg.Asset) })
	if got := primary(); got != raw.Asset {
		t.Errorf("after detach: %v", got)
	}
	w.must(func(tx db.Tx) error { return items.Detach(tx, raw.Asset) })
	if n := w.count("SELECT COUNT(*) FROM media_items"); n != 0 {
		t.Errorf("media items = %d", n)
	}
	if err := w.write(func(tx db.Tx) error { return items.SetRelation(tx, id.Nth(1), "bogus") }); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("a relation outside the set: %v", err)
	}
}

// ReconcileRelation never overwrites a relation stack or live-photo matching assigned.
func TestReconcileRelation(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1, "a.jpg")
	rel := func() string {
		return read(w, func(q db.Query) (string, error) {
			var s string
			err := q.Row("SELECT relation FROM media_item_assets WHERE asset_id = ?1", a.Asset.String()).Scan(&s)
			return s, err
		})
	}
	w.must(func(tx db.Tx) error { return items.ReconcileRelation(tx, a.Asset, asset.RelPreview) })
	if rel() != "preview" {
		t.Errorf("relation = %s", rel())
	}
	w.must(func(tx db.Tx) error { return items.SetRelation(tx, a.Asset, asset.RelLivePhotoStill) })
	w.must(func(tx db.Tx) error { return items.ReconcileRelation(tx, a.Asset, asset.RelOriginal) })
	if rel() != "live_photo_still" {
		t.Errorf("an assigned relation was overwritten: %s", rel())
	}
}

// Repository removal's first step: a media item whose component has a present
// file in another Repository is re-homed there.
func TestRehomeMediaItems(t *testing.T) {
	w := newWorld(t)
	a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "s"})
	w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r2, Name: "copy.jpg", Seed: "s"})
	only := w.photo(w.alice, w.r1, "only.jpg")
	var n int64
	w.must(func(tx db.Tx) error {
		var err error
		n, err = items.RehomeMediaItems(tx, w.r1)
		return err
	})
	repo := func(m id.ID) id.ID {
		return read(w, func(q db.Query) (id.ID, error) { mi, err := items.ByID(q, m); return mi.Repository, err })
	}
	if n != 1 || repo(a.MediaItem) != w.r2 || repo(only.MediaItem) != w.r1 {
		t.Errorf("rehomed %d: %v %v", n, repo(a.MediaItem), repo(only.MediaItem))
	}
}

func TestTags(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1, "a.jpg")
	b := w.photo(w.alice, w.r1, "b.jpg")
	var sunset store.Tag
	w.must(func(tx db.Tx) error {
		var err error
		sunset, err = tags.AddManual(tx, a.Asset, "  sunset ")
		return err
	})
	if sunset.Name != "sunset" || sunset.IsAIMade {
		t.Errorf("tag = %+v", sunset)
	}
	var cat store.Tag
	w.must(func(tx db.Tx) error {
		var err error
		cat, err = tags.GetOrCreate(tx, "cat", "animal", true)
		if err != nil {
			return err
		}
		if err := tags.Add(tx, a.Asset, cat.ID, 0.4, store.SourceAI); err != nil {
			return err
		}
		return tags.Add(tx, b.Asset, cat.ID, 0.9, store.SourceAI)
	})
	// A merge keeps the higher confidence and prefers the user's source.
	w.must(func(tx db.Tx) error { return tags.Merge(tx, b.Asset, a.Asset) })
	got := read(w, func(q db.Query) ([]store.TagOn, error) { return tags.ForAsset(q, a.Asset) })
	if len(got) != 2 || got[0].Tag.Name != "cat" || got[0].Confidence != 0.9 || got[0].Source != "ai" || got[1].Source != "user" {
		t.Errorf("tags of a = %+v", got)
	}
	// CopyUser carries user tags only.
	c := w.photo(w.alice, w.r1, "c.jpg")
	w.must(func(tx db.Tx) error { return tags.CopyUser(tx, a.Asset, c.Asset) })
	got = read(w, func(q db.Query) ([]store.TagOn, error) { return tags.ForAsset(q, c.Asset) })
	if len(got) != 1 || got[0].Tag.Name != "sunset" {
		t.Errorf("tags of c = %+v", got)
	}
	w.must(func(tx db.Tx) error { return tags.RemoveBySources(tx, a.Asset, []string{store.SourceAI}) })
	got = read(w, func(q db.Query) ([]store.TagOn, error) { return tags.ForAsset(q, a.Asset) })
	if len(got) != 1 {
		t.Errorf("tags of a after removing ai = %+v", got)
	}
	found := read(w, func(q db.Query) ([]store.Tag, error) { return tags.Search(q, "SUN", 0) })
	if len(found) != 1 || found[0].Name != "sunset" {
		t.Errorf("search = %+v", found)
	}
	for _, bad := range []func(tx db.Tx) error{
		func(tx db.Tx) error { return tags.Add(tx, a.Asset, cat.ID, 1.5, store.SourceUser) },
		func(tx db.Tx) error { return tags.Add(tx, a.Asset, cat.ID, 1, "nope") },
		func(tx db.Tx) error { _, err := tags.GetOrCreate(tx, "  ", "", false); return err },
		func(tx db.Tx) error { return tags.RemoveBySources(tx, a.Asset, []string{"nope"}) },
	} {
		if err := w.write(bad); !errors.Is(err, store.ErrInvalid) {
			t.Errorf("invalid tag write: %v", err)
		}
	}
	// A purged Asset takes its tag links, not the tag.
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, c); return err })
	w.must(func(tx db.Tx) error {
		_, err := assetstoretest.Delete(tx, store.PurgeSet{Entries: []id.ID{c.Entry}})
		return err
	})
	if n := w.count("SELECT COUNT(*) FROM asset_tags WHERE asset_id = ?1", c.Asset.String()); n != 0 {
		t.Errorf("links of a purged Asset: %d", n)
	}
	if n := w.count("SELECT COUNT(*) FROM tags"); n != 2 {
		t.Errorf("tags = %d", n)
	}
}

func TestAvatars(t *testing.T) {
	w := newWorld(t)
	p := w.photo(w.alice, w.r1, "me.jpg")
	v := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "clip.mp4", Type: asset.Video})
	if err := w.write(func(tx db.Tx) error { return avatars.Set(tx, w.alice, v.Asset) }); !errors.Is(err, store.ErrAvatarNotPhoto) {
		t.Errorf("a video: %v", err)
	}
	if err := w.write(func(tx db.Tx) error { return avatars.Set(tx, w.alice, id.Nth(404)) }); !errors.Is(err, store.ErrAvatarInvalid) {
		t.Errorf("no such Asset: %v", err)
	}
	w.must(func(tx db.Tx) error { return avatars.Set(tx, w.bob, p.Asset) }) // as the old PATCH: whose it is, is not looked at
	get := func() (id.ID, bool) {
		var out id.ID
		var ok bool
		read(w, func(q db.Query) (struct{}, error) {
			var err error
			out, ok, err = avatars.Of(q, w.bob)
			return struct{}{}, err
		})
		return out, ok
	}
	if got, ok := get(); !ok || got != p.Asset {
		t.Errorf("avatar = %v %v", got, ok)
	}
	// A trashed Asset is not a valid avatar; a purged avatar Asset removes the row.
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, p); return err })
	if err := w.write(func(tx db.Tx) error { return avatars.Set(tx, w.alice, p.Asset) }); !errors.Is(err, store.ErrAvatarInvalid) {
		t.Errorf("a trashed Asset: %v", err)
	}
	w.must(func(tx db.Tx) error {
		_, err := assetstoretest.Delete(tx, store.PurgeSet{Entries: []id.ID{p.Entry}})
		return err
	})
	if _, ok := get(); ok {
		t.Error("a purged avatar Asset leaves its row")
	}
	w.must(func(tx db.Tx) error { return avatars.Clear(tx, w.bob) })
}

func TestUserFacts(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1, "a.jpg")
	four := int64(4)
	w.must(func(tx db.Tx) error { return assets.SetRatingAndLiked(tx, a.Asset, &four, true) })
	w.must(func(tx db.Tx) error { return assets.SetDescription(tx, a.Asset, "my words") })
	got := w.asset(a.Asset)
	if got.Rating == nil || *got.Rating != 4 || !got.Liked || !strings.Contains(got.SpecificMetadata, `"description_edited":true`) {
		t.Errorf("asset = %+v", got)
	}
	// A new Asset inherits the user's facts.
	b := w.photo(w.alice, w.r1, "b.jpg")
	w.must(func(tx db.Tx) error { return assets.CopyUserMetadata(tx, a.Asset, b.Asset) })
	if got := w.asset(b.Asset); got.Rating == nil || *got.Rating != 4 || !got.Liked || !strings.Contains(got.SpecificMetadata, "my words") {
		t.Errorf("copy = %+v", got)
	}
	six := int64(6)
	if err := w.write(func(tx db.Tx) error { return assets.SetRating(tx, a.Asset, &six) }); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("rating 6: %v", err)
	}
	if err := w.write(func(tx db.Tx) error { return assets.SetLiked(tx, id.Nth(404), true) }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no such Asset: %v", err)
	}
	// Bulk like touches active Assets only.
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, b); return err })
	var n int64
	w.must(func(tx db.Tx) error {
		var err error
		n, err = assets.BulkSetLiked(tx, []id.ID{a.Asset, b.Asset}, false)
		return err
	})
	if n != 1 || w.asset(a.Asset).Liked {
		t.Errorf("bulk like wrote %d", n)
	}
	w.must(func(tx db.Tx) error { return assets.SetDimensions(tx, a.Asset, 640, 480) })
	w.must(func(tx db.Tx) error { return assets.SetDuration(tx, a.Asset, 1.5) })
	if g := w.asset(a.Asset); g.Width == nil || *g.Width != 640 || g.Duration == nil || *g.Duration != 1.5 {
		t.Errorf("dimensions = %+v", g)
	}
	if err := w.write(func(tx db.Tx) error { return assets.SetSpecificMetadata(tx, a.Asset, json.RawMessage("{")) }); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("invalid JSON: %v", err)
	}
	if got := read(w, func(q db.Query) (int64, error) { return assets.CountActiveInRepository(q, w.r1) }); got != 1 {
		t.Errorf("active in repository = %d", got)
	}
}

func TestSetStatus(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1, "a.jpg")
	w.d.SetNow(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	w.must(func(tx db.Tx) error { return store.SetStatus(tx, a.Asset, asset.StatusCompleted) })
	got := w.asset(a.Asset)
	if got.Status != `{"state":"completed"}` || got.UpdatedAt.Year() != 2027 {
		t.Errorf("asset = %+v", got)
	}
	if err := w.write(func(tx db.Tx) error { return store.SetStatus(tx, a.Asset, "done") }); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("an unknown status: %v", err)
	}
	if err := w.write(func(tx db.Tx) error { return store.SetStatus(tx, id.Nth(404), asset.StatusFailed) }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("no such Asset: %v", err)
	}
}

func TestApplyExtractedMetadata(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1, "a.jpg")
	w.must(func(tx db.Tx) error { return assets.SetDescription(tx, a.Asset, "mine") })
	lat, lng, width := 57.64911, 10.40744, int64(4000)
	taken := time.Date(2020, 5, 6, 7, 8, 9, 0, time.UTC)
	var first store.Applied
	w.must(func(tx db.Tx) error {
		var err error
		first, err = assetstoretest.ApplyMetadata(tx, a.Asset, assetstoretest.Metadata{
			Taken: &taken, Latitude: &lat, Longitude: &lng, Width: &width, Keywords: []string{"alps", " ", "alps"},
			Specific: json.RawMessage(`{"description":"from file","camera":"x"}`),
		})
		return err
	})
	if !first.FirstExtraction || first.Owner != w.alice || first.Type != asset.Photo {
		t.Errorf("applied = %+v", first)
	}
	got := w.asset(a.Asset)
	if got.TakenTime == nil || !got.TakenTime.Equal(taken) || got.Width == nil || *got.Width != 4000 || got.GPSGeohash5 == nil || *got.GPSGeohash5 != "u4pru" ||
		got.GPSGeohash7 == nil || *got.GPSGeohash7 != "u4pruyd" {
		t.Errorf("asset = %+v", got)
	}
	if !strings.Contains(got.SpecificMetadata, `"description":"mine"`) || !strings.Contains(got.SpecificMetadata, `"camera":"x"`) {
		t.Errorf("an edited description survives: %s", got.SpecificMetadata)
	}
	if raw, err := read2(w, a.Asset); err != nil || !strings.Contains(raw, "fixture") {
		t.Errorf("exif raw = %q %v", raw, err)
	}
	if on := read(w, func(q db.Query) ([]store.TagOn, error) { return tags.ForAsset(q, a.Asset) }); len(on) != 1 || on[0].Source != "system" {
		t.Errorf("keywords imported once as system tags: %+v", on)
	}
	// A second read imports nothing, keeps the taken time when the file has none,
	// and drops a GPS pair outside the globe.
	bad := 300.0
	var second store.Applied
	w.must(func(tx db.Tx) error {
		var err error
		second, err = assetstoretest.ApplyMetadata(tx, a.Asset, assetstoretest.Metadata{Latitude: &bad, Longitude: &lng, Keywords: []string{"new"}})
		return err
	})
	if second.FirstExtraction {
		t.Error("the second extraction is not the first")
	}
	got = w.asset(a.Asset)
	if got.TakenTime == nil || !got.TakenTime.Equal(taken) || got.GPSGeohash5 != nil || got.GPSLatitude != nil {
		t.Errorf("asset after second read = %+v", got)
	}
	if on := read(w, func(q db.Query) ([]store.TagOn, error) { return tags.ForAsset(q, a.Asset) }); len(on) != 1 {
		t.Errorf("a re-read imports no keywords: %+v", on)
	}
	// Only an active Asset takes a read.
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, a); return err })
	if err := w.write(func(tx db.Tx) error {
		_, err := assetstoretest.ApplyMetadata(tx, a.Asset, assetstoretest.Metadata{})
		return err
	}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a trashed Asset: %v", err)
	}
}

func read2(w *world, aid id.ID) (string, error) {
	return read(w, func(q db.Query) (struct {
		s string
		e error
	}, error) {
		s, e := assets.ExifRaw(q, aid)
		return struct {
			s string
			e error
		}{s, e}, nil
	}).s, nil
}

// The first rating a file embeds becomes the Asset's, once.
func TestFirstEmbeddedRating(t *testing.T) {
	w := newWorld(t)
	a := w.photo(w.alice, w.r1, "a.jpg")
	w.must(func(tx db.Tx) error {
		_, err := store.ApplyExtractedMetadata(tx, store.Extracted{Asset: a.Asset, SpecificMetadata: json.RawMessage(`{}`), ExifRaw: json.RawMessage(`{"r":1}`), Rating: ptr(int64(3))})
		return err
	})
	if got := w.asset(a.Asset); got.Rating == nil || *got.Rating != 3 {
		t.Errorf("rating = %v", got.Rating)
	}
	w.must(func(tx db.Tx) error {
		_, err := store.ApplyExtractedMetadata(tx, store.Extracted{Asset: a.Asset, SpecificMetadata: json.RawMessage(`{}`), ExifRaw: json.RawMessage(`{"r":2}`), Rating: ptr(int64(5))})
		return err
	})
	if got := w.asset(a.Asset); *got.Rating != 3 {
		t.Errorf("a re-read replaced the rating: %d", *got.Rating)
	}
	// The colours read with the metadata are stored; a read that gives none
	// keeps them, as the thumbnail may have given them meanwhile.
	colors := asset.Colors{Average: "#102030", Top: "#405060", Bottom: "#708090"}
	for _, x := range []*asset.Colors{&colors, nil} {
		w.must(func(tx db.Tx) error {
			_, err := store.ApplyExtractedMetadata(tx, store.Extracted{Asset: a.Asset, SpecificMetadata: json.RawMessage(`{}`), ExifRaw: json.RawMessage(`{}`), Colors: x})
			return err
		})
		if got := w.asset(a.Asset).Colors; got == nil || *got != colors {
			t.Errorf("colours = %+v after reading %+v", got, x)
		}
	}
	if err := w.write(func(tx db.Tx) error {
		_, err := store.ApplyExtractedMetadata(tx, store.Extracted{Asset: a.Asset, SpecificMetadata: json.RawMessage(`{`)})
		return err
	}); !errors.Is(err, store.ErrInvalid) {
		t.Errorf("invalid JSON: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

// Invariant (INV-07): an owner's reads and writes do not reach another owner's
// Assets. Two owners hold the same bytes as two Assets, and a list of ids an
// owner is authorised for is the owner's own, active, only.
func TestOwnerScope(t *testing.T) {
	w := newWorld(t)
	a := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "a.jpg", Seed: "same"})
	b := w.insert(assetstoretest.Fixture{Owner: w.bob, Repository: w.r1, Name: "b.jpg", Seed: "same"})
	if a.Asset == b.Asset {
		t.Fatal("two owners share an Asset")
	}
	asAlice := read(w, func(q db.Query) ([]id.ID, error) {
		return assets.AuthorizedActive(q, w.alice, []id.ID{a.Asset, b.Asset})
	})
	asBob := read(w, func(q db.Query) ([]id.ID, error) { return assets.AuthorizedActive(q, w.bob, []id.ID{a.Asset, b.Asset}) })
	if len(asAlice) != 1 || asAlice[0] != a.Asset || len(asBob) != 1 || asBob[0] != b.Asset {
		t.Errorf("authorized: alice %v bob %v", asAlice, asBob)
	}
	got := read(w, func(q db.Query) (store.Asset, error) {
		x, ok, err := assets.ByOwnerContent(q, w.bob, w.asset(a.Asset).ContentID)
		if !ok && err == nil {
			t.Error("bob has no Asset of the content")
		}
		return x, err
	})
	if got.ID != b.Asset || got.Owner != w.bob {
		t.Errorf("by owner and content = %+v", got)
	}
	if got := read(w, func(q db.Query) ([]id.ID, error) { return assets.AuthorizedActive(q, 0, []id.ID{a.Asset}) }); len(got) != 0 {
		t.Errorf("the invalid owner is authorised for %v", got)
	}
	// A trashed Asset is not active for its owner.
	w.must(func(tx db.Tx) error { _, err := assetstoretest.Trash(tx, a); return err })
	if got := read(w, func(q db.Query) ([]id.ID, error) { return assets.AuthorizedActive(q, w.alice, []id.ID{a.Asset}) }); len(got) != 0 {
		t.Errorf("a trashed Asset is authorised: %v", got)
	}
	// OwnerOf returns each Asset's own owner, and only that.
	ownerOf := func(aid id.ID, anyState bool) (owner.UserID, error) {
		var got owner.UserID
		var err error
		w.must(func(tx db.Tx) error { got, err = assets.OwnerOf(aid, anyState)(tx); return nil })
		return got, err
	}
	if got, err := ownerOf(b.Asset, false); err != nil || got != w.bob {
		t.Errorf("owner of bob's Asset = %v, %v", got, err)
	}
	if got, err := ownerOf(a.Asset, true); err != nil || got != w.alice {
		t.Errorf("owner of alice's trashed Asset, any state = %v, %v", got, err)
	}
	if _, err := ownerOf(a.Asset, false); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("owner of a trashed Asset, active only: %v", err)
	}
	// A missing Asset (its only entry vanished) and an active one.
	c := w.insert(assetstoretest.Fixture{Owner: w.alice, Repository: w.r1, Name: "c.jpg", Seed: "missing"})
	w.must(func(tx db.Tx) error {
		_, err := vanish(tx, c.Entry, 0, asset.EntryOnA6VanishedSoleCopy)
		return err
	})
	if got := w.lifecycle(c.Asset); got != asset.LifecycleMissing {
		t.Fatalf("lifecycle after the entry vanished = %v", got)
	}
	if got, err := ownerOf(c.Asset, true); err != nil || got != w.alice {
		t.Errorf("owner of a missing Asset, any state = %v, %v", got, err)
	}
	if _, err := ownerOf(c.Asset, false); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("owner of a missing Asset, active only: %v", err)
	}
	if got, err := ownerOf(b.Asset, true); err != nil || got != w.bob {
		t.Errorf("owner of an active Asset, any state = %v, %v", got, err)
	}
	if _, err := ownerOf(id.ID{}, true); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("owner of an absent Asset, any state: %v", err)
	}
	if _, err := ownerOf(id.ID{}, false); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("owner of an absent Asset, active only: %v", err)
	}
	// The media item of an Asset has its Asset's owner.
	if m := read(w, func(q db.Query) (store.MediaItem, error) { return items.ByID(q, b.MediaItem) }); m.Owner != w.bob {
		t.Errorf("media item owner = %v", m.Owner)
	}
}

// INV-14: the one fragment says an item is listable once its primary Asset's
// analyze stage applied, stopped with a terminal error, or failed at least
// once. The pipeline tables belong to a later unit, so the facts are given as
// common table expressions of the same names.
func TestListableFragment(t *testing.T) {
	w := newWorld(t)
	query := `WITH asset_pipeline_state (asset_id, stage, applied_version, terminal_error) AS (VALUES
			('applied', 'analyze', 1, NULL), ('terminal', 'analyze', 0, 'boom'), ('waiting', 'analyze', 0, NULL),
			('derivatives-only', 'derivatives', 3, NULL)),
		asset_pipeline_failures (asset_id, stage) AS (VALUES ('failed', 'analyze'), ('other-stage', 'enrich'))
		SELECT item.id, ` + store.Listable("item.prim") + ` FROM (SELECT column1 AS id, column2 AS prim FROM (VALUES ('applied', 'applied'), ('terminal', 'terminal'),
			('waiting', 'waiting'), ('derivatives-only', 'derivatives-only'), ('failed', 'failed'), ('other-stage', 'other-stage'),
			('nothing', 'nothing'))) AS item ORDER BY item.id`
	type row struct {
		id       string
		listable int64
	}
	got := read(w, func(q db.Query) ([]row, error) {
		rows := q.Rows(query)
		defer func() { _ = rows.Close() }()
		var out []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.listable); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, rows.Err()
	})
	want := map[string]int64{"applied": 1, "terminal": 1, "failed": 1, "waiting": 0, "derivatives-only": 0, "other-stage": 0, "nothing": 0}
	if len(got) != len(want) {
		t.Fatalf("rows = %v", got)
	}
	for _, r := range got {
		if want[r.id] != r.listable {
			t.Errorf("%s listable = %d, want %d", r.id, r.listable, want[r.id])
		}
	}
	// A media item whose primary Asset is not active is listed whatever its facts.
	where := store.ListedWhere("p", "lc")
	if !strings.Contains(where, " OR lc <> 'active')") || strings.Count(where, "(") != strings.Count(where, ")") {
		t.Errorf("listed predicate = %s", where)
	}
}
