package store_test

import (
	"errors"
	"testing"

	"lumilio.dev/server/internal/asset"
	"lumilio.dev/server/internal/kernel/id"
	"lumilio.dev/server/internal/pipeline"
	"lumilio.dev/server/internal/pipeline/store"
)

func TestThumbnails(t *testing.T) {
	w := newWorld(t)
	in := w.asset("a.jpg", asset.Photo)
	small := store.Thumbnail{Asset: in.Asset, Size: pipeline.Small, Fence: in.Content, Version: pipeline.Version, Name: pipeline.Small.FileName(), MimeType: pipeline.Small.MimeType(), Repository: w.r1}
	must(w, thumbnails.Write(small))
	large := small
	large.Size, large.Name, large.Repository = pipeline.Large, pipeline.Large.FileName(), id.ID{}
	must(w, thumbnails.Write(large))
	got := view(w, thumbnails.ForAsset(in.Asset))
	if len(got) != 2 || got[0] != large || got[1] != small {
		t.Errorf("%+v", got)
	}
	if g := view(w, thumbnails.Get(in.Asset, pipeline.Small)); !g.Found || g.Thumbnail != small {
		t.Errorf("%+v", g)
	}
	if g := view(w, thumbnails.Get(in.Asset, pipeline.Medium)); g.Found {
		t.Errorf("%+v", g)
	}
	// A size is moved to the new artifact, never added to.
	later := small
	later.Fence, later.Version, later.Repository = id.Nth(5), "asset-v2", w.r2
	must(w, thumbnails.Write(later))
	if g := view(w, thumbnails.Get(in.Asset, pipeline.Small)); g.Thumbnail != later || w.count(`SELECT COUNT(*) FROM thumbnails`) != 2 {
		t.Errorf("%+v", g)
	}
	for name, mut := range map[string]func(*store.Thumbnail){
		"no asset":  func(t *store.Thumbnail) { t.Asset = id.ID{} },
		"size":      func(t *store.Thumbnail) { t.Size = "huge" },
		"no source": func(t *store.Thumbnail) { t.Fence = id.ID{} },
		"no name":   func(t *store.Thumbnail) { t.Name = "" },
		"no mime":   func(t *store.Thumbnail) { t.MimeType = "" },
		"version":   func(t *store.Thumbnail) { t.Version = "" },
	} {
		x := small
		mut(&x)
		if _, err := do(w, thumbnails.Write(x)); !errors.Is(err, pipeline.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
